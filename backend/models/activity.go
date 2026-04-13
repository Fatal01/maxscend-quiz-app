package models

import "gorm.io/gorm"

type Activity struct {
	gorm.Model
	Name         string `gorm:"not null"`
	PointsReward int    `gorm:"default:0"`
}
