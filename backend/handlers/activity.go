package handlers

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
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

var errActivityLimitExceeded = errors.New("activity points limit exceeded")

func (h *ActivityHandler) Scan(c *gin.Context) {
	var req activityScanRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "qr_token and activity_id are required"})
		return
	}

	targetUserID, err := services.ValidateActivityQR(req.QRToken, config.C.QRSecret)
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

	// Atomic: lock user row, check limit, insert redemption
	activityID := req.ActivityID
	txErr := h.DB.Transaction(func(tx *gorm.DB) error {
		// Pessimistic lock serializes concurrent scans for the same user
		var u models.User
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&u, targetUserID).Error; err != nil {
			return err
		}

		var currentTotal int
		if err := tx.Raw(
			"SELECT COALESCE(SUM(points), 0) FROM redemptions WHERE user_id = ? AND type = 'activity' AND status = 'success' AND deleted_at IS NULL",
			targetUserID,
		).Scan(&currentTotal).Error; err != nil {
			return err
		}

		if currentTotal+activity.PointsReward > limit {
			return errActivityLimitExceeded
		}

		return tx.Create(&models.Redemption{
			UserID:     targetUserID,
			Type:       "activity",
			Points:     activity.PointsReward,
			ActivityID: &activityID,
			Status:     "success",
		}).Error
	})

	if errors.Is(txErr, errActivityLimitExceeded) {
		c.JSON(http.StatusConflict, gin.H{"error": "activity points limit exceeded"})
		return
	}
	if txErr != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to record activity points"})
		return
	}

	if err := services.SyncUserPointsTx(h.DB, targetUserID); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to sync points"})
		return
	}

	var user models.User
	if err := h.DB.First(&user, targetUserID).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to reload user"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"ok":             true,
		"points_awarded": activity.PointsReward,
		"user":           gin.H{"name": user.Name, "points": user.Points},
	})
}
