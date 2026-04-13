package handlers

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"quiz-app/config"
	"quiz-app/models"
	"quiz-app/services"
)

type ActivityHandler struct {
	DB *gorm.DB
}

type activityScanRequest struct {
	QRToken    string `json:"qr_token" binding:"required"`
	ActivityID uint   `json:"activity_id" binding:"required"`
}

func (h *ActivityHandler) Scan(c *gin.Context) {
	var req activityScanRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "qr_token and activity_id are required"})
		return
	}

	targetUserID, err := services.ValidateActivityQR(req.QRToken, config.C.JWTSecret)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid or expired QR code"})
		return
	}

	var activity models.Activity
	if err := h.DB.First(&activity, req.ActivityID).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "activity not found"})
		return
	}

	// Read per-user activity points limit from Config (default 50)
	limit := 50
	var limitConfig models.Config
	if err := h.DB.Where("`key` = ?", "activity_points_limit").First(&limitConfig).Error; err == nil {
		if v, parseErr := strconv.Atoi(limitConfig.Value); parseErr == nil {
			limit = v
		}
	}

	// Sum existing activity points for this user
	var currentTotal int
	h.DB.Raw(
		"SELECT COALESCE(SUM(points), 0) FROM redemptions WHERE user_id = ? AND type = 'activity' AND status = 'success' AND deleted_at IS NULL",
		targetUserID,
	).Scan(&currentTotal)

	if currentTotal+activity.PointsReward > limit {
		c.JSON(http.StatusConflict, gin.H{"error": "activity points limit exceeded"})
		return
	}

	redemption := models.Redemption{
		UserID:     targetUserID,
		Type:       "activity",
		Points:     activity.PointsReward,
		ActivityID: &req.ActivityID,
		Status:     "success",
	}
	if err := h.DB.Create(&redemption).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to record activity points"})
		return
	}

	if err := services.SyncUserPointsTx(h.DB, targetUserID); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to sync points"})
		return
	}

	var user models.User
	h.DB.First(&user, targetUserID)

	c.JSON(http.StatusOK, gin.H{
		"ok":             true,
		"points_awarded": activity.PointsReward,
		"user":           gin.H{"name": user.Name, "points": user.Points},
	})
}
