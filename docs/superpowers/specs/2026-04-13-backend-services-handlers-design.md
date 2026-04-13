# Backend Services + Handlers Design

**Date:** 2026-04-13
**Scope:** Core services layer and HTTP handlers for the Transphorm Quiz App backend.

---

## Context

The backend already has: Go/Gin/GORM scaffold, MySQL models (User, Score, Product, Activity, Redemption, Config), JWT auth middleware, admin middleware, and config loader.

What is missing: the `services/` package (only a test stub exists) and all of `handlers/`.

This spec covers the implementation of the core business logic and endpoints needed for the three frontend portals (user app, admin dashboard, shop scanner) to function.

---

## Architecture

```
backend/
├── services/
│   ├── points.go        # SyncUserPointsTx, CheckAndGrantQuizBonus
│   └── qr.go            # GenerateActivityQR, ValidateActivityQR
├── handlers/
│   ├── auth.go          # POST /api/auth/login
│   ├── user.go          # GET /api/user/me, /qr, /history
│   ├── quiz.go          # POST /api/quiz/callback
│   ├── activity.go      # POST /api/activity/scan
│   ├── redeem.go        # POST /api/redeem/scan
│   └── product.go       # GET /api/products
└── main.go              # routes wired here
```

Each handler file defines a struct (e.g. `AuthHandler`) with `*gorm.DB` as a field. `main.go` constructs them and registers routes. This keeps the DB dependency explicit and makes handlers independently testable.

---

## Model Change

Add `PasswordHash string \`gorm:"not null" json:"-"\`` to `models/User`. Passwords are hashed with `bcrypt` (cost 12). The `json:"-"` tag ensures the hash is never serialized into API responses.

Dependency: add `golang.org/x/crypto` to `go.mod`.

---

## Services Layer

### `services/points.go`

**`syncUserPoints(tx *gorm.DB, userID uint) error`** (unexported)

The inner re-aggregate logic. Runs inside whatever `tx` is passed:
```sql
SELECT type, SUM(points) FROM redemptions
WHERE user_id = ? AND status = 'success'
GROUP BY type
```
Overwrites the four cached fields on `User`:
- `quiz_score` ← SUM where type='quiz'
- `activity_points` ← SUM where type='activity'
- `initial_points` ← SUM where type='initial'
- `used_points` ← ABS(SUM) where type='redeem' (stored as negatives)
- `points` ← quiz_score + activity_points + initial_points - used_points

**`SyncUserPointsTx(db *gorm.DB, userID uint) error`** (exported)

Wraps `syncUserPoints` in its own `db.Transaction()`. Called by handlers after every point-changing operation.

**`CheckAndGrantQuizBonus(db *gorm.DB, userID uint) error`**

Runs all steps inside a single `db.Transaction()`, calling `syncUserPoints(tx, userID)` directly (not `SyncUserPointsTx`) so everything is atomic:

1. `SELECT * FROM users WHERE id = ? FOR UPDATE` — pessimistic row lock prevents double-grant under concurrency.
2. Check all 5 `Score` records for this user have `score = 100`.
3. Check no `Redemption` of type='quiz' with status='success' exists for this user.
4. If both checks pass: insert a `Redemption{type:"quiz", points:20, status:"success"}`.
5. Call `syncUserPoints(tx, userID)`.

If any step fails, the transaction rolls back.

### `services/qr.go`

**`GenerateActivityQR(userID uint, secret string) string`**

Builds payload: `"<userID>:<unix_timestamp>"`. Signs with HMAC-SHA256 using `secret`. Returns `base64url("<payload>.<signature>")`. Tokens are valid for 5 minutes from the embedded timestamp.

**`ValidateActivityQR(token string, secret string) (userID uint, err error)`**

Decodes the base64url token, splits payload and signature, verifies HMAC, checks `now - timestamp < 5 minutes`. Returns `userID` on success, error on tamper or expiry.

---

## HTTP Handlers

### Route Table

| Method | Path | Auth | Description |
|--------|------|------|-------------|
| POST | `/api/auth/login` | public | Login, returns JWT |
| POST | `/api/quiz/callback` | shared secret | Quiz score webhook |
| GET | `/api/products` | JWT | List available products |
| GET | `/api/user/me` | JWT | Profile + points |
| GET | `/api/user/qr` | JWT | Generate activity QR token |
| GET | `/api/user/history` | JWT | Last 50 redemption rows |
| POST | `/api/activity/scan` | JWT + admin | Award activity points |
| POST | `/api/redeem/scan` | JWT + admin | Redeem product |

### `POST /api/auth/login`

Request: `{"employee_id": "E001", "password": "..."}`

1. Look up `User` by `employee_id`.
2. `bcrypt.CompareHashAndPassword(user.PasswordHash, password)`.
3. On success: sign JWT (HS256, 7-day expiry) with claims `{user_id, employee_id, is_admin}`.
4. Return `{"token": "...", "user": {id, name, is_admin}}`.

Errors: 400 (missing fields), 401 (wrong credentials).

### `POST /api/quiz/callback`

Request: `{"employee_id": "E001", "quiz_index": 3, "score": 100}`
Query param: `?secret=<quiz_callback_secret>`

1. Validate `?secret` against `Config` key `quiz_callback_secret`.
2. Look up `User` by `employee_id`.
3. Upsert `Score{user_id, quiz_index, score}` (update if exists).
4. Call `CheckAndGrantQuizBonus(db, userID)`.
5. Return 200 `{"ok": true}`.

Errors: 403 (bad secret), 404 (user not found), 500 (DB error).

### `GET /api/products`

Returns all `Product` records where `stock > 0`, ordered by `points_cost` asc.
Response: `{"products": [{id, name, image_url, points_cost, stock}]}`.

### `GET /api/user/me`

Reads `user_id` from JWT context. Returns:
```json
{
  "id": 1, "name": "Zhang San", "location": "HQ",
  "points": 45, "quiz_score": 20, "activity_points": 15,
  "initial_points": 10, "used_points": 0,
  "quiz_levels": [
    {"index": 1, "score": 100, "passed": true},
    ...
  ]
}
```
`quiz_levels` is built from a single `WHERE user_id = ? AND quiz_index IN (1,2,3,4,5)` query (no N+1).

### `GET /api/user/qr`

Reads `user_id` from JWT context. Calls `GenerateActivityQR(userID, config.C.JWTSecret)`.
Response: `{"token": "...", "expires_in": 300}`.

### `GET /api/user/history`

Returns last 50 `Redemption` rows for the user, `ORDER BY created_at DESC`, with `type`, `points`, `status`, `note`, `created_at`. Preloads `Product.Name` and `Activity.Name` where applicable.

### `POST /api/activity/scan`

Request: `{"qr_token": "...", "activity_id": 2}`

1. `ValidateActivityQR` → get `targetUserID`.
2. Look up `Activity`.
3. Check per-user activity point limit: sum existing activity-type Redemptions for this user; if `sum + activity.PointsReward > limit` (from Config `activity_points_limit`), return 409.
4. Insert `Redemption{type:"activity", points: activity.PointsReward, activity_id: ...}`.
5. `SyncUserPointsTx`.
6. Return `{"ok": true, "points_awarded": N, "user": {name, points}}`.

Errors: 400 (bad/expired QR), 404 (activity not found), 409 (limit exceeded), 500.

### `POST /api/redeem/scan`

Request: `{"qr_token": "...", "product_id": 5}`

1. `ValidateActivityQR` → get `targetUserID`.
2. Look up `Product`.
3. Check user has enough points: `user.Points >= product.PointsCost`.
4. Optimistic stock decrement: `UPDATE products SET stock = stock - 1 WHERE id = ? AND stock > 0`. If `RowsAffected == 0`, return 409 (out of stock).
5. Insert `Redemption{type:"redeem", points: -product.PointsCost, product_id: ...}`.
6. `SyncUserPointsTx`.
7. Return `{"ok": true, "points_deducted": N, "user": {name, points}}`.

Errors: 400 (bad/expired QR), 402 (insufficient points), 404 (product not found), 409 (out of stock), 500.

---

## Error Response Format

All errors return:
```json
{"error": "human readable message"}
```

HTTP status codes used: 200, 400, 401, 402, 403, 404, 409, 500. No panics — all DB errors are logged and returned as 500.

---

## Dependencies to Add

- `golang.org/x/crypto` — bcrypt for password hashing

---

## Out of Scope (This Session)

- Admin CRUD (users, products, activities, config)
- CSV import/export
- Initial points batch grant
- Leaderboard
- Frontend portals
