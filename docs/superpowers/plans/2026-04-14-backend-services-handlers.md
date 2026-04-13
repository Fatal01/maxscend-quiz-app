# Backend Services + Handlers Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Implement the services layer (point sync, QR generation/validation) and all core HTTP handlers to expose a fully functional REST API for the quiz+points redemption app.

**Architecture:** Domain-split handlers (one file per endpoint group) receive `*gorm.DB` via struct injection. A `services/` package holds business logic: `SyncUserPointsTx` re-aggregates from the Redemption ledger inside a transaction to keep User cached fields consistent; `CheckAndGrantQuizBonus` uses a pessimistic row lock to prevent double-grant races. Handlers call exported service functions; `syncUserPoints` (unexported) is reused inside transactions.

**Tech Stack:** Go 1.21+, Gin v1.10, GORM v1.25, MySQL 8.0, golang-jwt/v5 v5.2, golang.org/x/crypto/bcrypt

---

## File Map

| Action | Path | Responsibility |
|--------|------|----------------|
| Modify | `backend/models/user.go` | Add `PasswordHash` field |
| Create | `backend/services/qr.go` | HMAC-SHA256 QR token gen/validate |
| Create | `backend/services/qr_test.go` | Unit tests for QR (pure functions, no DB) |
| Modify | `backend/services/points_test.go` | Keep existing placeholder tests (compile check) |
| Create | `backend/services/points.go` | `syncUserPoints`, `SyncUserPointsTx`, `CheckAndGrantQuizBonus` |
| Create | `backend/handlers/auth.go` | `POST /api/auth/login` |
| Create | `backend/handlers/product.go` | `GET /api/products` |
| Create | `backend/handlers/user.go` | `GET /api/user/me`, `/qr`, `/history` |
| Create | `backend/handlers/quiz.go` | `POST /api/quiz/callback` |
| Create | `backend/handlers/activity.go` | `POST /api/activity/scan` |
| Create | `backend/handlers/redeem.go` | `POST /api/redeem/scan` |
| Modify | `backend/main.go` | Wire all routes |

---

## Task 1: Add golang.org/x/crypto dependency

**Files:**
- Modify: `backend/go.mod`, `backend/go.sum`

- [ ] **Step 1: Add dependency**

```bash
cd /home/zhcheng/maxscend-quiz-app/backend && go get golang.org/x/crypto@latest
```

Expected: output ending in `go: added golang.org/x/crypto ...`

- [ ] **Step 2: Verify go.mod contains the entry**

```bash
grep "golang.org/x/crypto" /home/zhcheng/maxscend-quiz-app/backend/go.mod
```

Expected: `golang.org/x/crypto v0.x.x`

- [ ] **Step 3: Commit**

```bash
cd /home/zhcheng/maxscend-quiz-app && git add backend/go.mod backend/go.sum
git commit -m "chore: add golang.org/x/crypto for bcrypt"
```

---

## Task 2: Add PasswordHash to User model

**Files:**
- Modify: `backend/models/user.go`

- [ ] **Step 1: Add the field**

Replace the full contents of `backend/models/user.go` with:

```go
package models

import "gorm.io/gorm"

type User struct {
	gorm.Model
	EmployeeID     string `gorm:"uniqueIndex;not null"`
	Name           string `gorm:"not null"`
	Location       string
	IsAdmin        bool   `gorm:"default:false"`
	PasswordHash   string `gorm:"not null;default:''" json:"-"`
	QuizScore      int    `gorm:"default:0"`
	ActivityPoints int    `gorm:"default:0"`
	InitialPoints  int    `gorm:"default:0"`
	UsedPoints     int    `gorm:"default:0"`
	Points         int    `gorm:"default:0"`
}
```

- [ ] **Step 2: Verify compilation**

```bash
cd /home/zhcheng/maxscend-quiz-app/backend && go build ./models/...
```

Expected: no output (success)

- [ ] **Step 3: Commit**

```bash
cd /home/zhcheng/maxscend-quiz-app && git add backend/models/user.go
git commit -m "feat: add PasswordHash field to User model"
```

---

## Task 3: Implement services/qr.go (TDD)

**Files:**
- Create: `backend/services/qr_test.go`
- Create: `backend/services/qr.go`

- [ ] **Step 1: Write the failing tests**

Create `backend/services/qr_test.go`:

```go
package services_test

import (
	"strings"
	"testing"

	"quiz-app/services"
)

func TestGenerateActivityQR_Format(t *testing.T) {
	token := services.GenerateActivityQR(42, "secret")
	// token must contain exactly one dot separator
	if strings.Count(token, ".") != 1 {
		t.Errorf("expected token with one dot, got: %q", token)
	}
}

func TestValidateActivityQR_RoundTrip(t *testing.T) {
	secret := "test-secret"
	userID := uint(99)

	token := services.GenerateActivityQR(userID, secret)
	gotID, err := services.ValidateActivityQR(token, secret)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotID != userID {
		t.Errorf("expected userID %d, got %d", userID, gotID)
	}
}

func TestValidateActivityQR_WrongSecret(t *testing.T) {
	token := services.GenerateActivityQR(1, "secret-a")
	_, err := services.ValidateActivityQR(token, "secret-b")
	if err == nil {
		t.Fatal("expected error for wrong secret, got nil")
	}
}

func TestValidateActivityQR_Tampered(t *testing.T) {
	token := services.GenerateActivityQR(1, "secret")
	// Flip a character in the payload part
	parts := strings.SplitN(token, ".", 2)
	tampered := parts[0][:len(parts[0])-1] + "X" + "." + parts[1]
	_, err := services.ValidateActivityQR(tampered, "secret")
	if err == nil {
		t.Fatal("expected error for tampered token, got nil")
	}
}

func TestValidateActivityQR_MalformedToken(t *testing.T) {
	_, err := services.ValidateActivityQR("notavalidtoken", "secret")
	if err == nil {
		t.Fatal("expected error for malformed token, got nil")
	}
}
```

- [ ] **Step 2: Run tests to confirm they fail**

```bash
cd /home/zhcheng/maxscend-quiz-app/backend && go test ./services/... 2>&1 | head -20
```

Expected: compile error — `services.GenerateActivityQR undefined`

- [ ] **Step 3: Implement services/qr.go**

Create `backend/services/qr.go`:

```go
package services

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

const qrTTL = 5 * time.Minute

// GenerateActivityQR returns a signed, time-limited QR token for the given user.
// Format: base64url(payload) + "." + base64url(hmac-sha256 signature)
// where payload = "<userID>:<unix_timestamp>"
func GenerateActivityQR(userID uint, secret string) string {
	payload := fmt.Sprintf("%d:%d", userID, time.Now().Unix())
	sig := qrHMAC(payload, secret)
	return base64.URLEncoding.EncodeToString([]byte(payload)) + "." +
		base64.URLEncoding.EncodeToString(sig)
}

// ValidateActivityQR parses and verifies a QR token, returning the userID.
// Returns an error if the signature is invalid or the token has expired.
func ValidateActivityQR(token string, secret string) (uint, error) {
	parts := strings.SplitN(token, ".", 2)
	if len(parts) != 2 {
		return 0, errors.New("invalid token format")
	}

	payloadBytes, err := base64.URLEncoding.DecodeString(parts[0])
	if err != nil {
		return 0, errors.New("invalid token encoding")
	}
	sigBytes, err := base64.URLEncoding.DecodeString(parts[1])
	if err != nil {
		return 0, errors.New("invalid token encoding")
	}

	payload := string(payloadBytes)
	if !hmac.Equal(sigBytes, qrHMAC(payload, secret)) {
		return 0, errors.New("invalid token signature")
	}

	segs := strings.SplitN(payload, ":", 2)
	if len(segs) != 2 {
		return 0, errors.New("invalid token payload")
	}
	uid, err := strconv.ParseUint(segs[0], 10, 64)
	if err != nil {
		return 0, errors.New("invalid token payload")
	}
	ts, err := strconv.ParseInt(segs[1], 10, 64)
	if err != nil {
		return 0, errors.New("invalid token payload")
	}
	if time.Since(time.Unix(ts, 0)) > qrTTL {
		return 0, errors.New("token expired")
	}

	return uint(uid), nil
}

func qrHMAC(payload string, secret string) []byte {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(payload))
	return mac.Sum(nil)
}
```

- [ ] **Step 4: Run tests and confirm they pass**

```bash
cd /home/zhcheng/maxscend-quiz-app/backend && go test ./services/... -v -run TestGenerateActivityQR -run TestValidateActivityQR
```

Expected: all 5 QR tests PASS

- [ ] **Step 5: Commit**

```bash
cd /home/zhcheng/maxscend-quiz-app && git add backend/services/qr.go backend/services/qr_test.go
git commit -m "feat: implement QR token generation and validation service"
```

---

## Task 4: Implement services/points.go

**Files:**
- Create: `backend/services/points.go`

- [ ] **Step 1: Create services/points.go**

Create `backend/services/points.go`:

```go
package services

import (
	"quiz-app/models"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type pointSum struct {
	Type  string
	Total int
}

// syncUserPoints re-aggregates all Redemption rows for a user and overwrites
// the cached point fields on User. Must be called within an open transaction tx.
func syncUserPoints(tx *gorm.DB, userID uint) error {
	var rows []pointSum
	if err := tx.Model(&models.Redemption{}).
		Select("type, COALESCE(SUM(points), 0) as total").
		Where("user_id = ? AND status = ?", userID, "success").
		Group("type").
		Scan(&rows).Error; err != nil {
		return err
	}

	var quizScore, activityPoints, initialPoints, usedPoints int
	for _, r := range rows {
		switch r.Type {
		case "quiz":
			quizScore = r.Total
		case "activity":
			activityPoints = r.Total
		case "initial":
			initialPoints = r.Total
		case "redeem":
			usedPoints = -r.Total // stored as negative, convert to positive
		}
	}
	points := quizScore + activityPoints + initialPoints - usedPoints

	return tx.Model(&models.User{}).Where("id = ?", userID).Updates(map[string]interface{}{
		"quiz_score":       quizScore,
		"activity_points":  activityPoints,
		"initial_points":   initialPoints,
		"used_points":      usedPoints,
		"points":           points,
	}).Error
}

// SyncUserPointsTx re-aggregates a user's points from the Redemption ledger
// inside its own transaction. Call this after every point-changing operation.
func SyncUserPointsTx(db *gorm.DB, userID uint) error {
	return db.Transaction(func(tx *gorm.DB) error {
		return syncUserPoints(tx, userID)
	})
}

// CheckAndGrantQuizBonus grants 20 points if all 5 quizzes scored 100 and the
// bonus has not been granted yet. Uses a pessimistic row lock to prevent
// double-grant under concurrent callbacks.
func CheckAndGrantQuizBonus(db *gorm.DB, userID uint) error {
	return db.Transaction(func(tx *gorm.DB) error {
		// Pessimistic lock to prevent concurrent double-grants
		var user models.User
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&user, userID).Error; err != nil {
			return err
		}

		// Check all 5 quizzes passed with score = 100
		var passCount int64
		if err := tx.Model(&models.Score{}).
			Where("user_id = ? AND score = 100 AND quiz_index IN (1,2,3,4,5)", userID).
			Count(&passCount).Error; err != nil {
			return err
		}
		if passCount < 5 {
			return nil // not all quizzes passed yet
		}

		// Idempotency check: bonus already granted?
		var existing int64
		if err := tx.Model(&models.Redemption{}).
			Where("user_id = ? AND type = ? AND status = ?", userID, "quiz", "success").
			Count(&existing).Error; err != nil {
			return err
		}
		if existing > 0 {
			return nil // already granted
		}

		// Grant the 20-point quiz completion bonus
		redemption := models.Redemption{
			UserID: userID,
			Type:   "quiz",
			Points: 20,
			Status: "success",
			Note:   "Quiz completion bonus (all 5 levels passed)",
		}
		if err := tx.Create(&redemption).Error; err != nil {
			return err
		}

		return syncUserPoints(tx, userID)
	})
}
```

- [ ] **Step 2: Run existing placeholder tests to confirm they compile and pass**

```bash
cd /home/zhcheng/maxscend-quiz-app/backend && go test ./services/... -v
```

Expected: all tests PASS (the placeholder tests just check function references exist)

- [ ] **Step 3: Commit**

```bash
cd /home/zhcheng/maxscend-quiz-app && git add backend/services/points.go
git commit -m "feat: implement SyncUserPointsTx and CheckAndGrantQuizBonus services"
```

---

## Task 5: Implement handlers/auth.go

**Files:**
- Create: `backend/handlers/auth.go`

- [ ] **Step 1: Create handlers/auth.go**

Create `backend/handlers/auth.go`:

```go
package handlers

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
	"quiz-app/config"
	"quiz-app/middleware"
	"quiz-app/models"
)

type AuthHandler struct {
	DB *gorm.DB
}

type loginRequest struct {
	EmployeeID string `json:"employee_id" binding:"required"`
	Password   string `json:"password" binding:"required"`
}

func (h *AuthHandler) Login(c *gin.Context) {
	var req loginRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "employee_id and password are required"})
		return
	}

	var user models.User
	if err := h.DB.Where("employee_id = ?", req.EmployeeID).First(&user).Error; err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid credentials"})
		return
	}

	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(req.Password)); err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid credentials"})
		return
	}

	claims := &middleware.Claims{
		UserID:     user.ID,
		EmployeeID: user.EmployeeID,
		IsAdmin:    user.IsAdmin,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(7 * 24 * time.Hour)),
		},
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	tokenStr, err := token.SignedString([]byte(config.C.JWTSecret))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not generate token"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"token": tokenStr,
		"user": gin.H{
			"id":       user.ID,
			"name":     user.Name,
			"is_admin": user.IsAdmin,
		},
	})
}
```

- [ ] **Step 2: Verify compilation**

```bash
cd /home/zhcheng/maxscend-quiz-app/backend && go build ./handlers/...
```

Expected: no output (success)

- [ ] **Step 3: Commit**

```bash
cd /home/zhcheng/maxscend-quiz-app && git add backend/handlers/auth.go
git commit -m "feat: implement login handler with bcrypt"
```

---

## Task 6: Implement handlers/product.go

**Files:**
- Create: `backend/handlers/product.go`

- [ ] **Step 1: Create handlers/product.go**

Create `backend/handlers/product.go`:

```go
package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"quiz-app/models"
)

type ProductHandler struct {
	DB *gorm.DB
}

func (h *ProductHandler) List(c *gin.Context) {
	var products []models.Product
	if err := h.DB.Where("stock > 0").Order("points_cost asc").Find(&products).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to fetch products"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"products": products})
}
```

- [ ] **Step 2: Verify compilation**

```bash
cd /home/zhcheng/maxscend-quiz-app/backend && go build ./handlers/...
```

Expected: no output (success)

- [ ] **Step 3: Commit**

```bash
cd /home/zhcheng/maxscend-quiz-app && git add backend/handlers/product.go
git commit -m "feat: implement product list handler"
```

---

## Task 7: Implement handlers/user.go

**Files:**
- Create: `backend/handlers/user.go`

- [ ] **Step 1: Create handlers/user.go**

Create `backend/handlers/user.go`:

```go
package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"quiz-app/config"
	"quiz-app/models"
	"quiz-app/services"
)

type UserHandler struct {
	DB *gorm.DB
}

type quizLevel struct {
	Index  int  `json:"index"`
	Score  int  `json:"score"`
	Passed bool `json:"passed"`
}

func (h *UserHandler) Me(c *gin.Context) {
	userID := c.MustGet("user_id").(uint)

	var user models.User
	if err := h.DB.First(&user, userID).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "user not found"})
		return
	}

	// Batch-fetch all 5 quiz scores in one query (no N+1)
	var scores []models.Score
	h.DB.Where("user_id = ? AND quiz_index IN (1,2,3,4,5)", userID).Find(&scores)

	scoreMap := make(map[int]int)
	for _, s := range scores {
		scoreMap[s.QuizIndex] = s.Score
	}
	levels := make([]quizLevel, 5)
	for i := 0; i < 5; i++ {
		s := scoreMap[i+1]
		levels[i] = quizLevel{Index: i + 1, Score: s, Passed: s == 100}
	}

	c.JSON(http.StatusOK, gin.H{
		"id":              user.ID,
		"name":            user.Name,
		"location":        user.Location,
		"points":          user.Points,
		"quiz_score":      user.QuizScore,
		"activity_points": user.ActivityPoints,
		"initial_points":  user.InitialPoints,
		"used_points":     user.UsedPoints,
		"quiz_levels":     levels,
	})
}

func (h *UserHandler) QR(c *gin.Context) {
	userID := c.MustGet("user_id").(uint)
	token := services.GenerateActivityQR(userID, config.C.JWTSecret)
	c.JSON(http.StatusOK, gin.H{"token": token, "expires_in": 300})
}

type historyItem struct {
	ID           uint    `json:"id"`
	Type         string  `json:"type"`
	Points       int     `json:"points"`
	Status       string  `json:"status"`
	Note         string  `json:"note"`
	ProductName  *string `json:"product_name"`
	ActivityName *string `json:"activity_name"`
	CreatedAt    string  `json:"created_at"`
}

func (h *UserHandler) History(c *gin.Context) {
	userID := c.MustGet("user_id").(uint)

	var redemptions []models.Redemption
	if err := h.DB.Where("user_id = ?", userID).
		Preload("Product").
		Preload("Activity").
		Order("created_at desc").
		Limit(50).
		Find(&redemptions).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to fetch history"})
		return
	}

	items := make([]historyItem, len(redemptions))
	for i, r := range redemptions {
		item := historyItem{
			ID:        r.ID,
			Type:      r.Type,
			Points:    r.Points,
			Status:    r.Status,
			Note:      r.Note,
			CreatedAt: r.CreatedAt.Format("2006-01-02 15:04:05"),
		}
		if r.Product != nil {
			item.ProductName = &r.Product.Name
		}
		if r.Activity != nil {
			item.ActivityName = &r.Activity.Name
		}
		items[i] = item
	}

	c.JSON(http.StatusOK, gin.H{"history": items})
}
```

- [ ] **Step 2: Verify compilation**

```bash
cd /home/zhcheng/maxscend-quiz-app/backend && go build ./handlers/...
```

Expected: no output (success)

- [ ] **Step 3: Commit**

```bash
cd /home/zhcheng/maxscend-quiz-app && git add backend/handlers/user.go
git commit -m "feat: implement user me/qr/history handlers"
```

---

## Task 8: Implement handlers/quiz.go

**Files:**
- Create: `backend/handlers/quiz.go`

- [ ] **Step 1: Create handlers/quiz.go**

Create `backend/handlers/quiz.go`:

```go
package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"quiz-app/models"
	"quiz-app/services"
)

type QuizHandler struct {
	DB *gorm.DB
}

type quizCallbackRequest struct {
	EmployeeID string `json:"employee_id" binding:"required"`
	QuizIndex  int    `json:"quiz_index" binding:"required,min=1,max=5"`
	Score      int    `json:"score" binding:"min=0,max=100"`
}

func (h *QuizHandler) Callback(c *gin.Context) {
	// Validate shared secret from Config table
	var secretConfig models.Config
	if err := h.DB.Where("`key` = ?", "quiz_callback_secret").First(&secretConfig).Error; err != nil ||
		c.Query("secret") != secretConfig.Value {
		c.JSON(http.StatusForbidden, gin.H{"error": "forbidden"})
		return
	}

	var req quizCallbackRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}

	var user models.User
	if err := h.DB.Where("employee_id = ?", req.EmployeeID).First(&user).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "user not found"})
		return
	}

	// Upsert score: insert or update score for this user+quiz_index
	score := models.Score{
		UserID:    user.ID,
		QuizIndex: req.QuizIndex,
		Score:     req.Score,
	}
	if err := h.DB.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "user_id"}, {Name: "quiz_index"}},
		DoUpdates: clause.AssignmentColumns([]string{"score", "updated_at"}),
	}).Create(&score).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to save score"})
		return
	}

	if err := services.CheckAndGrantQuizBonus(h.DB, user.ID); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to process bonus"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"ok": true})
}
```

- [ ] **Step 2: Verify compilation**

```bash
cd /home/zhcheng/maxscend-quiz-app/backend && go build ./handlers/...
```

Expected: no output (success)

- [ ] **Step 3: Commit**

```bash
cd /home/zhcheng/maxscend-quiz-app && git add backend/handlers/quiz.go
git commit -m "feat: implement quiz callback handler"
```

---

## Task 9: Implement handlers/activity.go

**Files:**
- Create: `backend/handlers/activity.go`

- [ ] **Step 1: Create handlers/activity.go**

Create `backend/handlers/activity.go`:

```go
package handlers

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"quiz-app/config"
	"quiz-app/models"
	"quiz-app/services"
)

type ActivityHandler struct {
	DB *gorm.DB
}

type activityScanRequest struct {
	QRToken    string `json:"qr_token" binding:"required"`
	ActivityID uint   `json:"activity_id" binding:"required"`
}

func (h *ActivityHandler) Scan(c *gin.Context) {
	var req activityScanRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "qr_token and activity_id are required"})
		return
	}

	targetUserID, err := services.ValidateActivityQR(req.QRToken, config.C.JWTSecret)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid or expired QR code"})
		return
	}

	var activity models.Activity
	if err := h.DB.First(&activity, req.ActivityID).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "activity not found"})
		return
	}

	// Read per-user activity points limit from Config (default 50)
	limit := 50
	var limitConfig models.Config
	if err := h.DB.Where("`key` = ?", "activity_points_limit").First(&limitConfig).Error; err == nil {
		if v, parseErr := strconv.Atoi(limitConfig.Value); parseErr == nil {
			limit = v
		}
	}

	// Sum existing activity points for this user
	var currentTotal int
	h.DB.Raw(
		"SELECT COALESCE(SUM(points), 0) FROM redemptions WHERE user_id = ? AND type = 'activity' AND status = 'success' AND deleted_at IS NULL",
		targetUserID,
	).Scan(&currentTotal)

	if currentTotal+activity.PointsReward > limit {
		c.JSON(http.StatusConflict, gin.H{"error": "activity points limit exceeded"})
		return
	}

	redemption := models.Redemption{
		UserID:     targetUserID,
		Type:       "activity",
		Points:     activity.PointsReward,
		ActivityID: &req.ActivityID,
		Status:     "success",
	}
	if err := h.DB.Create(&redemption).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to record activity points"})
		return
	}

	if err := services.SyncUserPointsTx(h.DB, targetUserID); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to sync points"})
		return
	}

	var user models.User
	h.DB.First(&user, targetUserID)

	c.JSON(http.StatusOK, gin.H{
		"ok":             true,
		"points_awarded": activity.PointsReward,
		"user":           gin.H{"name": user.Name, "points": user.Points},
	})
}
```

- [ ] **Step 2: Verify compilation**

```bash
cd /home/zhcheng/maxscend-quiz-app/backend && go build ./handlers/...
```

Expected: no output (success)

- [ ] **Step 3: Commit**

```bash
cd /home/zhcheng/maxscend-quiz-app && git add backend/handlers/activity.go
git commit -m "feat: implement activity scan handler"
```

---

## Task 10: Implement handlers/redeem.go

**Files:**
- Create: `backend/handlers/redeem.go`

Stock decrement and redemption insert are wrapped in a single transaction for atomicity — if the insert fails, the stock decrement rolls back.

- [ ] **Step 1: Create handlers/redeem.go**

Create `backend/handlers/redeem.go`:

```go
package handlers

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"quiz-app/config"
	"quiz-app/models"
	"quiz-app/services"
)

type RedeemHandler struct {
	DB *gorm.DB
}

type redeemScanRequest struct {
	QRToken   string `json:"qr_token" binding:"required"`
	ProductID uint   `json:"product_id" binding:"required"`
}

var errOutOfStock = errors.New("out of stock")

func (h *RedeemHandler) Scan(c *gin.Context) {
	var req redeemScanRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "qr_token and product_id are required"})
		return
	}

	targetUserID, err := services.ValidateActivityQR(req.QRToken, config.C.JWTSecret)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid or expired QR code"})
		return
	}

	var product models.Product
	if err := h.DB.First(&product, req.ProductID).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "product not found"})
		return
	}

	var user models.User
	if err := h.DB.First(&user, targetUserID).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "user not found"})
		return
	}

	if user.Points < product.PointsCost {
		c.JSON(http.StatusPaymentRequired, gin.H{"error": "insufficient points"})
		return
	}

	// Atomic: decrement stock + insert redemption record
	txErr := h.DB.Transaction(func(tx *gorm.DB) error {
		result := tx.Model(&models.Product{}).
			Where("id = ? AND stock > 0", req.ProductID).
			UpdateColumn("stock", gorm.Expr("stock - 1"))
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return errOutOfStock
		}
		redemption := models.Redemption{
			UserID:    targetUserID,
			Type:      "redeem",
			Points:    -product.PointsCost,
			ProductID: &req.ProductID,
			Status:    "success",
		}
		return tx.Create(&redemption).Error
	})

	if errors.Is(txErr, errOutOfStock) {
		c.JSON(http.StatusConflict, gin.H{"error": "product out of stock"})
		return
	}
	if txErr != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to process redemption"})
		return
	}

	if err := services.SyncUserPointsTx(h.DB, targetUserID); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to sync points"})
		return
	}

	// Reload user for updated points balance
	h.DB.First(&user, targetUserID)

	c.JSON(http.StatusOK, gin.H{
		"ok":              true,
		"points_deducted": product.PointsCost,
		"user":            gin.H{"name": user.Name, "points": user.Points},
	})
}
```

- [ ] **Step 2: Verify compilation**

```bash
cd /home/zhcheng/maxscend-quiz-app/backend && go build ./handlers/...
```

Expected: no output (success)

- [ ] **Step 3: Commit**

```bash
cd /home/zhcheng/maxscend-quiz-app && git add backend/handlers/redeem.go
git commit -m "feat: implement redeem scan handler with atomic stock decrement"
```

---

## Task 11: Wire routes in main.go

**Files:**
- Modify: `backend/main.go`

- [ ] **Step 1: Replace main.go with the routed version**

Replace the full contents of `backend/main.go` with:

```go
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
```

- [ ] **Step 2: Build the full binary**

```bash
cd /home/zhcheng/maxscend-quiz-app/backend && go build .
```

Expected: no output (success), produces a `quiz-app` binary

- [ ] **Step 3: Run all tests**

```bash
cd /home/zhcheng/maxscend-quiz-app/backend && go test ./...
```

Expected: all tests PASS

- [ ] **Step 4: Run go vet**

```bash
cd /home/zhcheng/maxscend-quiz-app/backend && go vet ./...
```

Expected: no output (no issues)

- [ ] **Step 5: Clean up binary**

```bash
cd /home/zhcheng/maxscend-quiz-app/backend && rm -f quiz-app
```

- [ ] **Step 6: Commit**

```bash
cd /home/zhcheng/maxscend-quiz-app && git add backend/main.go
git commit -m "feat: wire all API routes in main.go"
```

---

## Done

At this point the backend exposes:

| Method | Path | Auth |
|--------|------|------|
| POST | `/api/auth/login` | public |
| POST | `/api/quiz/callback?secret=<s>` | shared secret |
| GET | `/api/products` | JWT |
| GET | `/api/user/me` | JWT |
| GET | `/api/user/qr` | JWT |
| GET | `/api/user/history` | JWT |
| POST | `/api/activity/scan` | JWT + admin |
| POST | `/api/redeem/scan` | JWT + admin |

Next step: seed a test user with a bcrypt-hashed password, then build the frontend portals.
