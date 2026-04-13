package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"quiz-app/config"
	"quiz-app/models"
	"quiz-app/services"
)

type UserHandler struct {
	DB *gorm.DB
}

type quizLevel struct {
	Index  int  `json:"index"`
	Score  int  `json:"score"`
	Passed bool `json:"passed"`
}

func (h *UserHandler) Me(c *gin.Context) {
	userID := c.MustGet("user_id").(uint)

	var user models.User
	if err := h.DB.First(&user, userID).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "user not found"})
		return
	}

	// Batch-fetch all 5 quiz scores in one query (no N+1)
	var scores []models.Score
	h.DB.Where("user_id = ? AND quiz_index IN (1,2,3,4,5)", userID).Find(&scores)

	scoreMap := make(map[int]int)
	for _, s := range scores {
		scoreMap[s.QuizIndex] = s.Score
	}
	levels := make([]quizLevel, 5)
	for i := 0; i < 5; i++ {
		s := scoreMap[i+1]
		levels[i] = quizLevel{Index: i + 1, Score: s, Passed: s == 100}
	}

	c.JSON(http.StatusOK, gin.H{
		"id":              user.ID,
		"name":            user.Name,
		"location":        user.Location,
		"points":          user.Points,
		"quiz_score":      user.QuizScore,
		"activity_points": user.ActivityPoints,
		"initial_points":  user.InitialPoints,
		"used_points":     user.UsedPoints,
		"quiz_levels":     levels,
	})
}

func (h *UserHandler) QR(c *gin.Context) {
	userID := c.MustGet("user_id").(uint)
	token := services.GenerateActivityQR(userID, config.C.JWTSecret)
	c.JSON(http.StatusOK, gin.H{"token": token, "expires_in": 300})
}

type historyItem struct {
	ID           uint    `json:"id"`
	Type         string  `json:"type"`
	Points       int     `json:"points"`
	Status       string  `json:"status"`
	Note         string  `json:"note"`
	ProductName  *string `json:"product_name"`
	ActivityName *string `json:"activity_name"`
	CreatedAt    string  `json:"created_at"`
}

func (h *UserHandler) History(c *gin.Context) {
	userID := c.MustGet("user_id").(uint)

	var redemptions []models.Redemption
	if err := h.DB.Where("user_id = ?", userID).
		Preload("Product").
		Preload("Activity").
		Order("created_at desc").
		Limit(50).
		Find(&redemptions).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to fetch history"})
		return
	}

	items := make([]historyItem, len(redemptions))
	for i, r := range redemptions {
		item := historyItem{
			ID:        r.ID,
			Type:      r.Type,
			Points:    r.Points,
			Status:    r.Status,
			Note:      r.Note,
			CreatedAt: r.CreatedAt.Format("2006-01-02 15:04:05"),
		}
		if r.Product != nil {
			item.ProductName = &r.Product.Name
		}
		if r.Activity != nil {
			item.ActivityName = &r.Activity.Name
		}
		items[i] = item
	}

	c.JSON(http.StatusOK, gin.H{"history": items})
}
