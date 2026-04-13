package models

import "gorm.io/gorm"

type User struct {
	gorm.Model
	EmployeeID     string `gorm:"uniqueIndex;not null"`
	Name           string `gorm:"not null"`
	Location       string
	IsAdmin        bool `gorm:"default:false"`
	QuizScore      int  `gorm:"default:0"`
	ActivityPoints int  `gorm:"default:0"`
	InitialPoints  int  `gorm:"default:0"`
	UsedPoints     int  `gorm:"default:0"`
	Points         int  `gorm:"default:0"`
}
