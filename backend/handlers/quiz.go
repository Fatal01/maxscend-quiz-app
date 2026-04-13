package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"quiz-app/models"
	"quiz-app/services"
)

type QuizHandler struct {
	DB *gorm.DB
}

type quizCallbackRequest struct {
	EmployeeID string `json:"employee_id" binding:"required"`
	QuizIndex  int    `json:"quiz_index" binding:"required,min=1,max=5"`
	Score      int    `json:"score" binding:"min=0,max=100"`
}

func (h *QuizHandler) Callback(c *gin.Context) {
	// Validate shared secret from Config table
	var secretConfig models.Config
	if err := h.DB.Where("`key` = ?", "quiz_callback_secret").First(&secretConfig).Error; err != nil ||
		c.Query("secret") != secretConfig.Value {
		c.JSON(http.StatusForbidden, gin.H{"error": "forbidden"})
		return
	}

	var req quizCallbackRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}

	var user models.User
	if err := h.DB.Where("employee_id = ?", req.EmployeeID).First(&user).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "user not found"})
		return
	}

	// Upsert score: insert or update score for this user+quiz_index
	score := models.Score{
		UserID:    user.ID,
		QuizIndex: req.QuizIndex,
		Score:     req.Score,
	}
	if err := h.DB.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "user_id"}, {Name: "quiz_index"}},
		DoUpdates: clause.AssignmentColumns([]string{"score", "updated_at"}),
	}).Create(&score).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to save score"})
		return
	}

	if err := services.CheckAndGrantQuizBonus(h.DB, user.ID); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to process bonus"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"ok": true})
}
