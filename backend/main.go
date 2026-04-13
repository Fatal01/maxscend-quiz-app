package main

import (
	"log"

	"github.com/gin-gonic/gin"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"quiz-app/config"
	"quiz-app/handlers"
	"quiz-app/middleware"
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

	authH := &handlers.AuthHandler{DB: DB}
	productH := &handlers.ProductHandler{DB: DB}
	userH := &handlers.UserHandler{DB: DB}
	quizH := &handlers.QuizHandler{DB: DB}
	activityH := &handlers.ActivityHandler{DB: DB}
	redeemH := &handlers.RedeemHandler{DB: DB}

	api := r.Group("/api")

	// Public
	api.POST("/auth/login", authH.Login)
	api.POST("/quiz/callback", quizH.Callback)

	// Authenticated
	auth := api.Group("/", middleware.AuthMiddleware())
	auth.GET("/products", productH.List)
	auth.GET("/user/me", userH.Me)
	auth.GET("/user/qr", userH.QR)
	auth.GET("/user/history", userH.History)

	// Admin only
	admin := auth.Group("/", middleware.AdminMiddleware())
	admin.POST("/activity/scan", activityH.Scan)
	admin.POST("/redeem/scan", redeemH.Scan)

	log.Printf("server starting on :%s", config.C.Port)
	r.Run(":" + config.C.Port)
}
