package models

import "gorm.io/gorm"

type Redemption struct {
	gorm.Model
	UserID     uint      `gorm:"not null;index"`
	Type       string    `gorm:"not null"` // quiz / activity / redeem / initial
	Points     int       `gorm:"not null"` // positive=credit, negative=debit
	ProductID  *uint `gorm:"index"`
	ActivityID *uint `gorm:"index"`
	Status     string `gorm:"not null;default:'success'"` // success / refunded / failed
	Note       string
	User       User      `gorm:"foreignKey:UserID"`
	Product    *Product  `gorm:"foreignKey:ProductID"`
	Activity   *Activity `gorm:"foreignKey:ActivityID"`
}
