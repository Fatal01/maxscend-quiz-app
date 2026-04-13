package config

import (
	"log"
	"os"
)

type AppConfig struct {
	DBDSN     string
	JWTSecret string
	QRSecret  string
	Port      string
}

var C AppConfig

func Load() {
	C = AppConfig{
		DBDSN:     getEnv("DB_DSN", "root:root@tcp(localhost:3306)/quizapp?charset=utf8mb4&parseTime=True&loc=Local"),
		JWTSecret: getEnv("JWT_SECRET", "dev-jwt-secret-change-in-production"),
		QRSecret:  getEnv("QR_SECRET", "dev-qr-secret-change-in-production"),
		Port:      getEnv("APP_PORT", "8080"),
	}
	if C.JWTSecret == "dev-jwt-secret-change-in-production" || C.QRSecret == "dev-qr-secret-change-in-production" {
		log.Println("WARNING: using default dev secrets — set JWT_SECRET and QR_SECRET env vars in production")
	}
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
