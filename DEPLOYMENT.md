# 部署文档

## 目录

- [前提条件](#前提条件)
- [方式一：Docker Compose 部署（推荐）](#方式一docker-compose-部署推荐)
- [方式二：手动部署](#方式二手动部署)
- [环境变量参考](#环境变量参考)
- [首次初始化](#首次初始化)
- [健康检查](#健康检查)
- [目录结构说明](#目录结构说明)
- [API 路由概览](#api-路由概览)
- [维护操作](#维护操作)
- [安全注意事项](#安全注意事项)

---

## 前提条件

| 方式 | 依赖 |
|------|------|
| Docker Compose | Docker 20.10+、Docker Compose v2 |
| 手动部署 | Go 1.21+、MySQL 8.0+ |

---

## 方式一：Docker Compose 部署（推荐）

### 1. 克隆代码

```bash
git clone <仓库地址>
cd maxscend-quiz-app
```

### 2. 配置环境变量

```bash
cp .env.example .env
```

编辑 `.env`，**必须修改所有密码和密钥**：

```env
DB_ROOT_PASSWORD=<强密码>
DB_NAME=quizapp
DB_USER=quizapp
DB_PASSWORD=<强密码>
JWT_SECRET=<64位以上随机字符串>
QR_SECRET=<64位以上随机字符串>
APP_PORT=8080
```

生成随机密钥示例：

```bash
openssl rand -hex 32   # 生成 64 字符十六进制字符串
```

### 3. 放置前端静态文件

将三个前端门户的构建产物分别放入对应目录：

```
frontend/
├── app/      ← 员工 H5 端（登录、答题、积分、二维码）
├── admin/    ← 管理后台（统计、用户、商品、活动）
└── shop/     ← 扫码核销端（摄像头扫码）
```

> 注意：如前端尚未构建，目录为空，API 功能仍可正常使用。

### 4. 上传目录

`uploads/` 目录已通过 volume 挂载到宿主机 `./uploads`，无需额外操作。

### 5. 启动服务

```bash
docker compose up -d
```

首次启动会自动：
- 拉取 MySQL 8.0 镜像
- 编译 Go 应用（多阶段构建）
- 等待数据库健康检查通过后再启动应用
- 执行 GORM AutoMigrate 建表

### 6. 查看日志

```bash
docker compose logs -f app   # 应用日志
docker compose logs -f db    # 数据库日志
```

### 7. 停止服务

```bash
docker compose down          # 停止并删除容器（数据卷保留）
docker compose down -v       # 停止并删除容器及数据卷（数据清空）
```

---

## 方式二：手动部署

### 1. 安装 MySQL 8.0

```bash
# Ubuntu/Debian
sudo apt install mysql-server
# 创建数据库和用户
mysql -u root -p <<EOF
CREATE DATABASE quizapp CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;
CREATE USER 'quizapp'@'localhost' IDENTIFIED BY '<密码>';
GRANT ALL PRIVILEGES ON quizapp.* TO 'quizapp'@'localhost';
FLUSH PRIVILEGES;
EOF
```

### 2. 编译应用

```bash
cd backend
go build -ldflags="-s -w" -o quiz-app .
```

### 3. 配置环境变量

```bash
export DB_DSN="quizapp:<密码>@tcp(127.0.0.1:3306)/quizapp?charset=utf8mb4&parseTime=True&loc=Local"
export JWT_SECRET="<64位以上随机字符串>"
export QR_SECRET="<64位以上随机字符串>"
export APP_PORT="8080"
```

建议写入 systemd 服务文件（见下方）。

### 4. 将前端文件放到 `frontend/` 目录

同 Docker Compose 方式第 3 步。

### 5. 启动应用

```bash
./quiz-app
```

### 6. 配置 systemd 服务（生产环境）

创建 `/etc/systemd/system/quiz-app.service`：

```ini
[Unit]
Description=Maxscend Quiz App
After=network.target mysql.service

[Service]
Type=simple
User=www-data
WorkingDirectory=/opt/quiz-app
ExecStart=/opt/quiz-app/quiz-app
Restart=always
RestartSec=5

Environment=DB_DSN=quizapp:<密码>@tcp(127.0.0.1:3306)/quizapp?charset=utf8mb4&parseTime=True&loc=Local
Environment=JWT_SECRET=<64位以上随机字符串>
Environment=QR_SECRET=<64位以上随机字符串>
Environment=APP_PORT=8080

[Install]
WantedBy=multi-user.target
```

```bash
sudo systemctl daemon-reload
sudo systemctl enable quiz-app
sudo systemctl start quiz-app
```

### 7. 配置 Nginx 反向代理（可选）

```nginx
server {
    listen 80;
    server_name your-domain.com;

    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    }

    # 上传文件直接由 Nginx 服务（可选优化）
    location /uploads/ {
        alias /opt/quiz-app/uploads/;
        expires 7d;
    }
}
```

---

## 环境变量参考

| 变量 | 必填 | 默认值 | 说明 |
|------|------|--------|------|
| `DB_DSN` | 是 | `root:root@tcp(localhost:3306)/quizapp?...` | MySQL 连接串 |
| `JWT_SECRET` | 是 | `dev-jwt-secret-change-in-production` | JWT 签名密钥，用于用户认证 Token |
| `QR_SECRET` | 是 | `dev-qr-secret-change-in-production` | HMAC-SHA256 动态二维码签名密钥 |
| `APP_PORT` | 否 | `8080` | 监听端口 |
| `DB_ROOT_PASSWORD` | 是* | — | MySQL root 密码（仅 docker-compose） |
| `DB_NAME` | 是* | — | 数据库名（仅 docker-compose） |
| `DB_USER` | 是* | — | 数据库用户（仅 docker-compose） |
| `DB_PASSWORD` | 是* | — | 数据库密码（仅 docker-compose） |

> **警告**：若 `JWT_SECRET` 或 `QR_SECRET` 使用默认值，应用启动时会打印 WARNING 日志。生产环境**必须**设置真实密钥。

---

## 首次初始化

### 数据库表结构

应用启动时自动执行 `AutoMigrate`，无需手动执行 SQL。

### 导入测试用户（开发/测试环境）

```bash
# Docker Compose 方式
docker compose exec app ./quiz-app   # 先确认容器名
# 或在宿主机编译后执行
cd backend && go run ./cmd/seed
```

seed 脚本幂等，重复执行只会跳过已存在用户。

**预置测试账号：**

| employee_id | 密码 | 角色 |
|-------------|------|------|
| E001 | password123 | 普通员工 |
| E002 | password123 | 普通员工 |
| admin | admin123 | 管理员 |

> **生产环境**：通过管理后台或 CSV 批量导入真实员工数据，不要运行 seed 脚本。

### 初始化系统配置（管理后台）

登录管理后台后，在「系统配置」中设置：
- 各级答题链接（问卷星）
- 答题开放时间
- 活动积分上限 (`activity_points_limit`)
- 页面背景图

---

## 健康检查

```bash
curl http://localhost:8080/health
# 正常返回：{"status":"ok"}
```

Docker Compose 已为 MySQL 配置健康检查（`mysqladmin ping`），应用在数据库就绪后才启动。

---

## 目录结构说明

```
maxscend-quiz-app/
├── backend/              # Go 后端源码
│   ├── cmd/seed/         # 测试用户 seed 脚本
│   ├── config/           # 环境变量加载
│   ├── handlers/         # HTTP 处理器
│   ├── middleware/        # JWT 认证、管理员鉴权
│   ├── models/           # GORM 数据模型
│   ├── services/         # 业务逻辑（积分事务、二维码）
│   └── main.go           # 程序入口、路由注册
├── frontend/             # 前端静态文件（Gin 直接 serve）
│   ├── app/              # 员工 H5 端
│   ├── admin/            # 管理后台
│   └── shop/             # 扫码核销端
├── uploads/              # 用户上传文件（容器外持久化）
├── Dockerfile            # 多阶段构建
├── docker-compose.yml    # 一键启动配置
└── .env.example          # 环境变量模板
```

---

## API 路由概览

| 方法 | 路径 | 认证 | 说明 |
|------|------|------|------|
| GET | `/health` | 无 | 健康检查 |
| POST | `/api/auth/login` | 无 | 员工登录，返回 JWT |
| POST | `/api/quiz/callback` | 无 | 问卷星答题结果回调 |
| GET | `/api/products` | JWT | 商品列表 |
| GET | `/api/user/me` | JWT | 当前用户信息及积分 |
| GET | `/api/user/qr` | JWT | 获取动态签名二维码（5 分钟有效） |
| GET | `/api/user/history` | JWT | 积分变动历史 |
| POST | `/api/activity/scan` | JWT + Admin | 扫描员工二维码，发放活动积分 |
| POST | `/api/redeem/scan` | JWT + Admin | 扫描兑换码，扣除积分并减库存 |

---

## 维护操作

### 积分数据修复

若因异常导致用户积分缓存字段与流水表不一致，运行修复脚本：

```bash
# 需要 Python 3 + pymysql
pip install pymysql
python scripts/sync_user_points.py
```

脚本幂等，以 `Redemption` 流水表为唯一数据源重新聚合所有用户积分，可安全重复执行。

### 数据库备份

```bash
# Docker Compose 环境
docker compose exec db mysqldump -u quizapp -p quizapp > backup_$(date +%Y%m%d).sql

# 还原
docker compose exec -T db mysql -u quizapp -p quizapp < backup_20240101.sql
```

### 更新应用

```bash
git pull
docker compose up -d --build app   # 仅重建应用容器，数据库不受影响
```

---

## 安全注意事项

1. **密钥管理**：`JWT_SECRET` 和 `QR_SECRET` 必须使用不同的高熵随机值，泄露后需立即轮换（轮换会使所有在线 Token 和二维码失效）。
2. **数据库访问**：MySQL 不应暴露到公网，仅允许应用容器/本机访问。
3. **HTTPS**：生产环境必须在 Nginx 层配置 TLS，确保 JWT 传输安全。
4. **上传目录**：`uploads/` 不应执行，Nginx 配置中确保该路径无执行权限。
5. **管理员账号**：初始化后立即修改 seed 脚本中的默认密码，或通过管理后台重置。
