package models

import "gorm.io/gorm"

type Score struct {
	gorm.Model
	UserID    uint `gorm:"uniqueIndex:idx_user_quiz;not null"`
	QuizIndex int  `gorm:"uniqueIndex:idx_user_quiz;not null"`
	Score     int  `gorm:"default:0"`
}
