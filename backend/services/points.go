package services

import (
	"quiz-app/models"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// quizCount is the number of quiz levels. All must score 100 to earn the bonus.
const quizCount = 5

type pointSum struct {
	Type  string
	Total int
}

// syncUserPoints re-aggregates all Redemption rows for a user and overwrites
// the cached point fields on User. Must be called within an open transaction tx.
func syncUserPoints(tx *gorm.DB, userID uint) error {
	var rows []pointSum
	if err := tx.Model(&models.Redemption{}).
		Select("type, COALESCE(SUM(points), 0) as total").
		Where("user_id = ? AND status = ?", userID, "success").
		Group("type").
		Scan(&rows).Error; err != nil {
		return err
	}

	var quizScore, activityPoints, initialPoints, usedPoints int
	for _, r := range rows {
		switch r.Type {
		case "quiz":
			quizScore = r.Total
		case "activity":
			activityPoints = r.Total
		case "initial":
			initialPoints = r.Total
		case "redeem":
			usedPoints = -r.Total // stored as negative, convert to positive
		}
	}
	points := quizScore + activityPoints + initialPoints - usedPoints

	return tx.Model(&models.User{}).Where("id = ?", userID).Updates(map[string]interface{}{
		"quiz_score":       quizScore,
		"activity_points":  activityPoints,
		"initial_points":   initialPoints,
		"used_points":      usedPoints,
		"points":           points,
	}).Error
}

// SyncUserPointsTx re-aggregates a user's points from the Redemption ledger
// inside its own transaction. Call this after every point-changing operation.
// db must be the root *gorm.DB, not a transaction handle.
func SyncUserPointsTx(db *gorm.DB, userID uint) error {
	return db.Transaction(func(tx *gorm.DB) error {
		return syncUserPoints(tx, userID)
	})
}

// CheckAndGrantQuizBonus grants 20 points if all 5 quizzes scored 100 and the
// bonus has not been granted yet. Uses a pessimistic row lock to prevent
// double-grant under concurrent callbacks.
func CheckAndGrantQuizBonus(db *gorm.DB, userID uint) error {
	return db.Transaction(func(tx *gorm.DB) error {
		// Pessimistic lock to prevent concurrent double-grants
		var user models.User
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&user, userID).Error; err != nil {
			return err
		}

		// Check all 5 quizzes passed with score = 100
		var passCount int64
		if err := tx.Raw(
			"SELECT COUNT(DISTINCT quiz_index) FROM scores WHERE user_id = ? AND score = 100 AND quiz_index IN (1,2,3,4,5) AND deleted_at IS NULL",
			userID,
		).Scan(&passCount).Error; err != nil {
			return err
		}
		if passCount < quizCount {
			return nil // not all quizzes passed yet
		}

		// Idempotency check: bonus already granted?
		// type='quiz' Redemptions are only ever created by this function,
		// so this check reliably identifies a prior bonus grant.
		var existing int64
		if err := tx.Model(&models.Redemption{}).
			Where("user_id = ? AND type = ? AND status = ?", userID, "quiz", "success").
			Count(&existing).Error; err != nil {
			return err
		}
		if existing > 0 {
			return nil // already granted
		}

		// Grant the 20-point quiz completion bonus
		redemption := models.Redemption{
			UserID: userID,
			Type:   "quiz",
			Points: 20,
			Status: "success",
			Note:   "Quiz completion bonus (all 5 levels passed)",
		}
		if err := tx.Create(&redemption).Error; err != nil {
			return err
		}

		return syncUserPoints(tx, userID)
	})
}
