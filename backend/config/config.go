package config

import "os"

type AppConfig struct {
	DBDSN     string
	JWTSecret string
	Port      string
}

var C AppConfig

func Load() {
	C = AppConfig{
		DBDSN:     getEnv("DB_DSN", "root:root@tcp(localhost:3306)/quizapp?charset=utf8mb4&parseTime=True&loc=Local"),
		JWTSecret: getEnv("JWT_SECRET", "dev-secret-change-in-production"),
		Port:      getEnv("APP_PORT", "8080"),
	}
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
