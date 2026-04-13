package models

import "gorm.io/gorm"

type Product struct {
	gorm.Model
	Name       string `gorm:"not null"`
	ImageURL   string
	PointsCost int `gorm:"default:0"`
	Stock      int `gorm:"default:0"`
}
