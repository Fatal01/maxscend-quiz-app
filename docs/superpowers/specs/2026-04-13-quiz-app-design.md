# Transphorm Quiz App — Design Spec

**Date:** 2026-04-13  
**Status:** Approved

---

## 1. 项目概述

企业内部互动答题与积分兑换系统，面向 20 周年庆等活动场景。员工通过线上答题和参与线下活动获取积分，在积分商城兑换奖品。

**三个门户：**
- `/app/` — 用户 H5 端（答题进度、积分明细、动态二维码）
- `/admin/` — 管理后台（用户、成绩、商品、活动、配置、数据大屏）
- `/shop/` — 商城扫码端（发活动积分、兑换商品）

---

## 2. 技术栈

| 层 | 技术 |
|----|------|
| 后端语言 | Go 1.23 |
| Web 框架 | github.com/gin-gonic/gin v1.10.x |
| ORM | gorm.io/gorm v1.25.x + gorm.io/driver/mysql v1.5.x |
| 数据库 | MySQL 8.0 |
| 鉴权 | github.com/golang-jwt/jwt/v5 v5.2.x，HS256，7 天有效期 |
| 前端 | 原生 HTML5 + CSS3 + Vanilla JS，无构建工具 |
| QR 解析 | jsQR（浏览器端） |
| 部署 | Docker Compose（app + db 两个服务） |

---

## 3. 目录结构

```
maxscend-quiz-app/
├── docker-compose.yml
├── Dockerfile
├── .env.example
├── backend/
│   ├── main.go
│   ├── config/        # 环境变量加载
│   ├── models/        # GORM 数据模型
│   ├── handlers/      # HTTP 处理器
│   ├── middleware/    # JWT 鉴权中间件
│   ├── services/      # 业务逻辑
│   └── scripts/       # sync_user_points.py
├── frontend/
│   ├── app/           # 用户端（index.html + app.js + app.css）
│   ├── admin/         # 管理后台（index.html + admin.js + admin.css）
│   └── shop/          # 商城扫码端（index.html + shop.js + shop.css）
└── uploads/           # 图片上传目录（Docker volume 挂载）
```

Go 服务路由：
- `/api/*` → Gin 处理
- `/app/`、`/admin/`、`/shop/` → `gin.Static` 托管前端
- `/uploads/` → 静态文件服务

---

## 4. API 路由

所有接口统一使用 POST，唯一例外是问卷星外部回调（GET）。

```
GET  /api/user/quiz/auto-pass           # 问卷星回调，?quiz_index=1-5&employee_id=xxx

POST /api/auth/login

POST /api/user/profile
POST /api/user/scores
POST /api/user/redemptions
POST /api/user/qrcode
POST /api/config/public

POST /api/admin/users/import
POST /api/admin/users
POST /api/admin/users/export
POST /api/admin/users/:id/location
POST /api/admin/scores/import
POST /api/admin/stats
POST /api/admin/leaderboard
POST /api/admin/initial-points
POST /api/admin/products
POST /api/admin/products/create
POST /api/admin/products/:id/update
POST /api/admin/products/:id/delete
POST /api/admin/products/:id/image
POST /api/admin/activities
POST /api/admin/activities/create
POST /api/admin/activities/:id/update
POST /api/admin/activities/:id/delete
POST /api/admin/redemptions
POST /api/admin/redemptions/:id/refund
POST /api/admin/config
POST /api/admin/config/background

POST /api/shop/scan-activity
POST /api/shop/scan-redeem
POST /api/shop/activities
POST /api/shop/products
```

**中间件：**
- `AuthMiddleware`：验证 JWT，注入 userID 到 context
- `AdminMiddleware`：AuthMiddleware + 验证 is_admin=true；覆盖所有 `/api/admin/*` 和 `/api/shop/*`

---

## 5. 数据模型

### User
| 字段 | 类型 | 说明 |
|------|------|------|
| id | uint PK | |
| employee_id | string unique | 工号 |
| name | string | |
| location | string | 办公地点 |
| is_admin | bool | |
| quiz_score | int | 答题奖励积分（0 或 20） |
| activity_points | int | 活动积分总计 |
| initial_points | int | 初始积分 |
| used_points | int | 已消耗积分 |
| points | int | 当前可用积分 |

### Score
| 字段 | 类型 | 说明 |
|------|------|------|
| id | uint PK | |
| user_id | uint FK | |
| quiz_index | int | 1-5 |
| score | int | 100 = 通过 |
| unique(user_id, quiz_index) | | |

### Product
| 字段 | 类型 | 说明 |
|------|------|------|
| id | uint PK | |
| name | string | |
| image_url | string | |
| points_cost | int | 兑换所需积分 |
| stock | int | 库存 |

### Activity
| 字段 | 类型 | 说明 |
|------|------|------|
| id | uint PK | |
| name | string | |
| points_reward | int | 每次扫码奖励积分 |

### Redemption（积分流水，唯一真相来源）
| 字段 | 类型 | 说明 |
|------|------|------|
| id | uint PK | |
| user_id | uint FK | |
| type | string | quiz / activity / redeem / initial |
| points | int | 正=加分，负=扣分 |
| product_id | *uint | type=redeem 时关联 |
| activity_id | *uint | type=activity 时关联 |
| status | string | success / refunded / failed |
| note | string | 备注 |

### Config
| key | 说明 |
|-----|------|
| quiz_1_url ~ quiz_5_url | 各关卡问卷链接 |
| quiz_1_open ~ quiz_5_open | 各关卡开放时间（ISO 8601） |
| activity_points_limit | 线下活动积分获取上限 |
| background_url | 背景图路径 |

---

## 6. 前端门户

### 用户端 `/app/`
- 登录页（工号 + 姓名）
- 主页：5 关卡卡片（通过状态 + 跳转问卷链接）+ 当前积分
- 积分明细：流水列表
- 我的二维码：动态 QR，5 分钟有效，倒计时展示
- 办公地点设置

节日活动风格：深色渐变背景（可被后台背景图覆盖）、金色点缀、通关动画。

### 管理后台 `/admin/`
侧边栏导航，模块：
- 数据大屏：参与人数、通关人数、各地点分布、前20排行榜
- 用户管理：列表/搜索/分页、CSV 导入/导出、修改地点
- 成绩管理：按关卡上传 CSV 批量通关
- 积分流水：全量流水、退回操作
- 商品管理：增删改、图片上传、库存
- 活动管理：增删改
- 一键发初始积分：按钮 + 确认弹窗
- 系统配置：关卡链接/时间、活动积分上限、背景图上传

### 商城扫码端 `/shop/`
- 登录页（管理员账号）
- 选择模式：发活动积分 / 兑换商品
- 选择活动或商品后启动摄像头扫码
- 扫码成功：显示用户信息 + 操作结果
- 失败提示：积分不足 / 库存不足 / 二维码过期

### 权限控制（前端）
访问 `/admin/` 或 `/shop/` 时：

| 情况 | 行为 |
|------|------|
| 未登录（无 token） | 提示「请先登录」→ 2 秒后跳转 `/app/` |
| 已登录但非管理员 | 提示「无管理员权限，即将返回」→ 2 秒后跳转 `/app/` |
| 已登录且是管理员 | 正常进入 |

---

## 7. 核心业务逻辑

### 7.1 积分同步（SyncUserPointsTx）
所有积分变动必须在同一数据库事务内：
1. 写入 Redemption 流水
2. 对该用户全量 SUM 聚合 Redemption 表
3. 覆写 User 的 5 个冗余积分字段
4. 提交事务

### 7.2 答题奖励幂等性
5 关全通后触发 `checkAndGrantQuizBonus`：
- 事务内 `FOR UPDATE` 锁定用户行
- 查询是否已有 `type=quiz, status=success` 流水
- 有则跳过，无则写入 20 分奖励

### 7.3 防超卖（乐观锁思想）
```sql
UPDATE products SET stock = stock - 1 WHERE id = ? AND stock > 0
```
`RowsAffected = 0` 则回滚，返回「库存不足」。

### 7.4 动态二维码防重放
```
payload  = JSON{user_id, employee_id, name, timestamp}
signature = HMAC-SHA256(payload, JWT_SECRET)
qr_data  = base64(payload + "." + signature)
```
扫码端验证：签名正确 + `now - timestamp < 300s`。

### 7.5 活动积分上限
扫码加分前查询该用户 `type=activity, status=success` 总积分，达到 `activity_points_limit` 则拒绝。

### 7.6 初始积分幂等
遍历用户时，每人独立事务，查到已有 `type=initial, status=success` 则跳过。

### 7.7 CSV 编码兼容
导入时自动检测 GBK/UTF-8，统一转为 UTF-8 再解析。

### 7.8 N+1 查询优化
成绩列表和排行榜：先收集当前页所有 user_id，一次 IN 查询取成绩，内存组装；排行榜用 Raw SQL 取前 20 名 ID，再走 ORM 加载详情。

---

## 8. Docker Compose

```yaml
services:
  db:
    image: mysql:8.0
    environment:
      MYSQL_ROOT_PASSWORD: ${DB_ROOT_PASSWORD}
      MYSQL_DATABASE: ${DB_NAME}
      MYSQL_USER: ${DB_USER}
      MYSQL_PASSWORD: ${DB_PASSWORD}
    volumes:
      - db_data:/var/lib/mysql
    healthcheck:
      test: ["CMD", "mysqladmin", "ping"]

  app:
    build: .
    ports:
      - "${APP_PORT:-8080}:8080"
    environment:
      - DB_DSN=${DB_USER}:${DB_PASSWORD}@tcp(db:3306)/${DB_NAME}?charset=utf8mb4&parseTime=True
      - JWT_SECRET=${JWT_SECRET}
    volumes:
      - ./uploads:/app/uploads
    depends_on:
      db:
        condition: service_healthy

volumes:
  db_data:
```

**Dockerfile：** 多阶段构建，`golang:1.23-alpine` 编译，`alpine` 运行，前端静态文件 COPY 进镜像。

**启动：**
```bash
cp .env.example .env
# 编辑 .env
docker compose up -d
```

GORM `AutoMigrate` 在启动时自动建表。

---

## 9. 运维脚本

`backend/scripts/sync_user_points.py`：Python 脚本，逻辑与 `SyncUserPointsTx` 一致，扫描所有用户流水记录修复 User 冗余积分字段。幂等，可按需执行。
