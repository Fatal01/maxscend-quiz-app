// seed creates test users in the database for local development and testing.
// Run from the backend directory:
//
//	go run ./cmd/seed
//
// Idempotent: skips users that already exist (matched by employee_id).
package main

import (
	"log"

	"golang.org/x/crypto/bcrypt"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"quiz-app/config"
	"quiz-app/models"
)

type seedUser struct {
	EmployeeID string
	Name       string
	Location   string
	IsAdmin    bool
	Password   string
}

var users = []seedUser{
	{
		EmployeeID: "E001",
		Name:       "张三",
		Location:   "总部",
		IsAdmin:    false,
		Password:   "password123",
	},
	{
		EmployeeID: "E002",
		Name:       "李四",
		Location:   "分公司",
		IsAdmin:    false,
		Password:   "password123",
	},
	{
		EmployeeID: "admin",
		Name:       "系统管理员",
		Location:   "总部",
		IsAdmin:    true,
		Password:   "admin123",
	},
}

func main() {
	config.Load()

	db, err := gorm.Open(mysql.Open(config.C.DBDSN), &gorm.Config{})
	if err != nil {
		log.Fatalf("failed to connect database: %v", err)
	}

	if err := db.AutoMigrate(&models.User{}); err != nil {
		log.Fatalf("failed to migrate: %v", err)
	}

	created, skipped := 0, 0
	for _, u := range users {
		var existing models.User
		if err := db.Where("employee_id = ?", u.EmployeeID).First(&existing).Error; err == nil {
			log.Printf("skip   %-10s (%s) — already exists", u.EmployeeID, u.Name)
			skipped++
			continue
		}

		hash, err := bcrypt.GenerateFromPassword([]byte(u.Password), bcrypt.DefaultCost)
		if err != nil {
			log.Fatalf("bcrypt failed for %s: %v", u.EmployeeID, err)
		}

		user := models.User{
			EmployeeID:   u.EmployeeID,
			Name:         u.Name,
			Location:     u.Location,
			IsAdmin:      u.IsAdmin,
			PasswordHash: string(hash),
		}
		if err := db.Create(&user).Error; err != nil {
			log.Fatalf("failed to create user %s: %v", u.EmployeeID, err)
		}
		log.Printf("create %-10s (%s) admin=%v", u.EmployeeID, u.Name, u.IsAdmin)
		created++
	}

	log.Printf("done: %d created, %d skipped", created, skipped)
	log.Println()
	log.Println("Test credentials:")
	for _, u := range users {
		log.Printf("  employee_id=%-8s  password=%s  admin=%v", u.EmployeeID, u.Password, u.IsAdmin)
	}
}
