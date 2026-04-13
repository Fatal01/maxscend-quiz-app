package main

import (
	"log"

	"github.com/gin-gonic/gin"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"quiz-app/config"
	"quiz-app/models"
)

var DB *gorm.DB

func initDB() {
	var err error
	DB, err = gorm.Open(mysql.Open(config.C.DBDSN), &gorm.Config{})
	if err != nil {
		log.Fatalf("failed to connect database: %v", err)
	}

	err = DB.AutoMigrate(
		&models.User{},
		&models.Score{},
		&models.Product{},
		&models.Activity{},
		&models.Redemption{},
		&models.Config{},
	)
	if err != nil {
		log.Fatalf("failed to migrate: %v", err)
	}
	log.Println("database migrated")
}

func main() {
	config.Load()
	initDB()

	r := gin.Default()
	r.GET("/health", func(c *gin.Context) {
		c.JSON(200, gin.H{"status": "ok"})
	})

	log.Printf("server starting on :%s", config.C.Port)
	r.Run(":" + config.C.Port)
}
