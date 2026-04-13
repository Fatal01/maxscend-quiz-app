package handlers

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"quiz-app/config"
	"quiz-app/models"
	"quiz-app/services"
)

type RedeemHandler struct {
	DB *gorm.DB
}

type redeemScanRequest struct {
	QRToken   string `json:"qr_token" binding:"required"`
	ProductID uint   `json:"product_id" binding:"required"`
}

var errOutOfStock = errors.New("out of stock")

func (h *RedeemHandler) Scan(c *gin.Context) {
	var req redeemScanRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "qr_token and product_id are required"})
		return
	}

	targetUserID, err := services.ValidateActivityQR(req.QRToken, config.C.QRSecret)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid or expired QR code"})
		return
	}

	var product models.Product
	if err := h.DB.First(&product, req.ProductID).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "product not found"})
		return
	}

	var user models.User
	if err := h.DB.First(&user, targetUserID).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "user not found"})
		return
	}

	if user.Points < product.PointsCost {
		c.JSON(http.StatusPaymentRequired, gin.H{"error": "insufficient points"})
		return
	}

	// Atomic: decrement stock + insert redemption record
	txErr := h.DB.Transaction(func(tx *gorm.DB) error {
		result := tx.Model(&models.Product{}).
			Where("id = ? AND stock > 0", req.ProductID).
			UpdateColumn("stock", gorm.Expr("stock - 1"))
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return errOutOfStock
		}
		redemption := models.Redemption{
			UserID:    targetUserID,
			Type:      "redeem",
			Points:    -product.PointsCost,
			ProductID: &req.ProductID,
			Status:    "success",
		}
		return tx.Create(&redemption).Error
	})

	if errors.Is(txErr, errOutOfStock) {
		c.JSON(http.StatusConflict, gin.H{"error": "product out of stock"})
		return
	}
	if txErr != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to process redemption"})
		return
	}

	if err := services.SyncUserPointsTx(h.DB, targetUserID); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to sync points"})
		return
	}

	// Reload user for updated points balance
	if err := h.DB.First(&user, targetUserID).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to reload user"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"ok":              true,
		"points_deducted": product.PointsCost,
		"user":            gin.H{"name": user.Name, "points": user.Points},
	})
}
