# Hướng Dẫn Triển Khai & Vận Hành Docker — ComNhaLaCanh-Backend

Tài liệu này dành cho kỹ sư trực tiếp vận hành server khi đóng gói, triển khai, nâng cấp, sao lưu và rollback backend Go **ComNhaLaCanh-Backend** cho ứng dụng Android **Cơm Nhà Lá Cành**.

Public domain hiện tại: `https://api.hdatuan.dev` (cổng nội bộ mặc định `8080`).

**Nâng cấp đồng bộ Sổ tay:** image mới cần migration `000006_notebook_sync` trước khi khởi động API.
Không cần biến môi trường mới. Backup nhất quán phải gồm cả `notebook_sync_state`,
`notebook_favorites` và `notebook_operations`; receipt phải đi cùng dữ liệu để request gửi lại
không làm sống lại món đã bỏ lưu. Rollback migration 000006 sẽ xóa toàn bộ Sổ tay trên server;
không dùng rollback schema như thao tác quay về binary cũ thông thường. Bản Android cũ vẫn
lưu Sổ tay local; Android mới có thể giữ hàng đợi khi backend chưa nâng cấp và trả 404/503.

---

## 1. Kiến trúc Docker

Hệ thống backend được đóng gói thành **một Docker image duy nhất** (`alpine:3.25`, non-root UID `10001`, không chứa Go compiler hay `.env`) gồm 3 binary tĩnh (`CGO_ENABLED=0`) và dữ liệu cần thiết:

- `/app/api`: HTTP API server (lắng nghe cổng `8080`, hỗ trợ `-healthcheck`, nhận `SIGTERM` để graceful shutdown).
- `/app/migrate`: CLI quản lý schema PostgreSQL có version (`schema_migrations`, advisory lock, hỗ trợ `up`, `version`, `status`, `baseline`, `adopt-legacy`, `force` cho legacy dirty, `down`).
- `/app/import`: CLI nạp dữ liệu idempotent từ `data/seed.json` (hỗ trợ `-dry-run`, `-allow-overwrite`, bảo vệ dữ liệu đang có với `IMPORT_PROTECT_EXISTING=true`).
- `/app/data/seed.json` và `/app/migrations/*.sql`: tài nguyên chỉ đọc bên trong image.

**Lưu ý quan trọng**: Qwen (`Qwen3.8-Flash-Next`) chạy trên hạ tầng riêng bên ngoài. Docker image của backend **không** đóng gói model AI, GPU runtime hay `llama.cpp`; container `api` gọi Qwen qua HTTPS (`QWEN_BASE_URL`).

```text
Internet (Android App)
   │  HTTPS: https://api.hdatuan.dev
   ▼
Reverse Proxy / Cloud Ingress (Nginx / Caddy / Traefik / Cloudflare Tunnel)
   │  HTTP: 127.0.0.1:8080  (hoặc http://api:8080 trên shared Docker network)
   ▼
┌────────────────────────────────────────────────────┐
│ Container: api (non-root 10001, read-only rootfs)  │
│  ├─ GET /healthz (liveness)                        │
│  ├─ GET /readyz  (readiness: kiểm tra PostgreSQL)  │
│  └─ /v1/*        (recommendations, nutrition, chat)│
└───────────┬──────────────────────────┬─────────────┘
            │ db_internal (private)    │ app_egress (HTTPS)
            ▼                          ▼
┌────────────────────────┐   ┌───────────────────────┐
│ PostgreSQL 16 (pgdata) │   │ External Qwen Service │
│ hoặc External Postgres │   │ (HTTPS endpoint)      │
└────────────────────────┘   └───────────────────────┘
```

---

## 2. Yêu cầu môi trường

- **Docker Engine** >= 24.x (hỗ trợ BuildKit) và **Docker Compose v2** (`docker compose version`).
- **Quyền hạn**: user có quyền chạy `docker` và quyền tạo file `.env.production` với `chmod 600`.
- **Mạng**: outbound HTTPS (`443`) từ container `api` tới `QWEN_BASE_URL` (nếu bật `CHAT_MODE=qwen`) và tới external PostgreSQL (nếu dùng Chế độ C).
- **Make (tùy chọn)**: Trên Linux/macOS có thể dùng `make docker-*`; trên Windows PowerShell không cần cài `make`, chỉ cần chạy trực tiếp `docker compose ...`.

---

## 3. Danh sách file cấu hình

| File | Mục đích |
|---|---|
| `Dockerfile` | Multi-stage build (`golang:1.26-alpine3.25` -> `alpine:3.25`), hỗ trợ `linux/amd64` & `linux/arm64`. |
| `.dockerignore` | Loại trừ `.git`, `bin/`, `.env*`, key/cert, backup; giữ lại `data/seed.json` và `migrations/*.sql`. |
| `docker-compose.yml` | Base Compose an toàn (không chứa port dev, không chứa password mặc định). |
| `docker-compose.override.yml` | Chế độ A (Development): tự nạp khi chạy `docker compose` không kèm `-f`. |
| `docker-compose.prod.yml` | Chế độ B (Production + PostgreSQL 16 nội bộ trên mạng `db_internal`). |
| `docker-compose.prod.external-db.yml` | Chế độ C (Production + External PostgreSQL, không chạy container DB). |
| `docker-compose.memory.yml` | Chế độ Demo với `MemoryStore` (`STORAGE_MODE=memory`). |
| `docker-compose.proxy-net.yml` | Overlay gắn `api` vào shared Docker network của reverse proxy/Cloudflare Tunnel. |
| `.env.example` | Mẫu biến môi trường cho development. |
| `.env.production.example` | Mẫu biến môi trường cho production. |
| `scripts/smoke-test.sh` / `.ps1` | Bộ kiểm thử smoke test toàn bộ API endpoint. |
| `scripts/verify-docker-e2e.sh` / `.ps1` | Bộ kiểm thử Docker E2E cô lập (không chạm DB production). |

---

## 4. Giải thích Environment Variables

### A. Biến truyền vào container (Runtime)

| Biến | Mặc định | Ý nghĩa |
|---|---|---|
| `PORT` | `8080` | Cổng HTTP nội bộ Go server lắng nghe. |
| `STORAGE_MODE` | `auto` | `postgres` (bắt buộc có DB, thiếu là báo lỗi ngay), `memory` (ép dùng MemoryStore), `auto` (dùng Postgres nếu có cấu hình, ngược lại dùng MemoryStore). **Production luôn đặt `postgres`.** |
| `DATABASE_URL` | rỗng | Connection string PostgreSQL đầy đủ (`postgres://user:pass@host:5432/db?sslmode=require`). |
| `POSTGRES_HOST` / `POSTGRES_PORT` / `POSTGRES_USER` / `POSTGRES_PASSWORD` / `POSTGRES_DB` / `POSTGRES_SSLMODE` | - | Cấu hình rời cho PostgreSQL. Backend Go tự động percent-encode ký tự đặc biệt (`@`, `:`, `/`, `?`, `#`, `%`, khoảng trắng...) trong `POSTGRES_PASSWORD`. |
| `SEED_FILE` | `data/seed.json` | Đường dẫn file seed cho `MemoryStore` hoặc CLI `import`. |
| `IMPORT_PROTECT_EXISTING` | `false` (`true` ở prod) | Khi `true`, `import` từ chối ghi đè nếu bảng `ingredients` hoặc `recipes` đã có dữ liệu (trừ khi truyền `-allow-overwrite`). |
| `CHAT_MODE` | `local` | `local` (trả lời deterministic từ dữ liệu Go) hoặc `qwen` (gọi endpoint Qwen). |
| `QWEN_BASE_URL` | rỗng | URL gốc của dịch vụ Qwen (ví dụ `https://qwen.example.com`). **Không** tự thêm `/v1` vì backend Go tự nối `/v1/chat/completions`. |
| `QWEN_API_KEY` | rỗng | Bearer token gửi tới Qwen (không bao giờ được log). |
| `QWEN_MODEL` | `qwen3.8-flash-next` | Dùng cho `IQ3_XXS` và `IQ3_S`. Với `4B`, đặt `qwen3-4b-instruct-2507`. |
| `QWEN_TIMEOUT_SECONDS` | `20` | Timeout gọi Qwen inference. |
| `HTTP_WRITE_TIMEOUT_SECONDS` | `30` | WriteTimeout của Go HTTP server (tự nâng lên tối thiểu `QWEN_TIMEOUT_SECONDS + 10` nếu cần). |
| `RATE_LIMIT_PER_MIN` | `120` | Giới hạn request/phút theo IP (`/healthz` và `/readyz` được miễn trừ). Auth routes có bucket riêng; `/v1/me` được giới hạn riêng theo hash Bearer token để nhiều thiết bị sau cùng reverse proxy không chia một quota profile chung. |
| `DB_CONNECT_RETRIES` | `5` | Số lần thử kết nối lại PostgreSQL khi khởi động. |

Khi đổi model, kiểm tra `QWEN_MODEL` trong shell và `.env.production`. Giá trị trong shell được ưu tiên. Tên phải khớp chính xác với `id` do `GET /v1/models` của gateway AI trả về khi xác thực bằng Bearer token. Sau khi cập nhật cấu hình, chạy lại `up -d api` với cùng tệp Compose và `--env-file` đã dùng khi triển khai.

### B. Biến dùng cho Docker Compose Interpolation (Host)

| Biến | Mặc định | Ý nghĩa |
|---|---|---|
| `IMAGE_NAME` | `comnhalacanh-backend` | Tên Docker image (ví dụ `ghcr.io/org/comnhalacanh-backend`). |
| `IMAGE_TAG` | `latest` / `dev` | Tag version của image (ví dụ `v1.0.0` hoặc Git SHA). |
| `BACKEND_IMAGE_REF` | Rỗng | Tham chiếu image đầy đủ do script deploy đặt, ví dụ `ghcr.io/4recr-uit/comnhalacanh_backend@sha256:<digest>`. Khi có giá trị, Compose dùng nó cho `api`, `migrate` và `import`. |
| `API_BIND_ADDRESS` | `127.0.0.1` | IP host bind cổng API. Giữ `127.0.0.1` khi đứng sau reverse proxy trên host. |
| `API_HOST_PORT` | `8080` | Cổng host ánh xạ vào container `8080`. |
| `POSTGRES_BIND_ADDRESS` / `POSTGRES_HOST_PORT` | `127.0.0.1` / `5432` | Chỉ dùng trong Development (`docker-compose.override.yml`). |
| `PROXY_NETWORK` | `reverse_proxy` | Tên external Docker network khi dùng `docker-compose.proxy-net.yml`. |

> **Xử lý password có ký tự đặc biệt**:
> - Với Chế độ B (`docker-compose.prod.yml`), hãy điền `POSTGRES_USER`, `POSTGRES_PASSWORD`, `POSTGRES_DB` và để trống `DATABASE_URL`. Go sẽ dùng `url.UserPassword` để mã hóa RFC 3986 an toàn.
> - Nếu `POSTGRES_PASSWORD` chứa ký tự `$`, hãy escape thành `$$` trong file `.env.production` để Docker Compose không hiểu nhầm là biến nội suy.
> - Với Chế độ C (`DATABASE_URL`), hãy URL-encode các ký tự đặc biệt trong phần password của URI.

### C. Cấu hình dinh dưỡng (Nutrition MVP)

| Biến | Mặc định | Ý nghĩa |
|---|---|---|
| `NUTRITION_MVP_ENABLED` | `false` | Bật tính năng dinh dưỡng ở trang chi tiết món và Bếp AI. Khi `false`, dinh dưỡng không hiển thị. |
| `NUTRITION_MVP_ALLOW_CANDIDATES` | `false` | Cho phép hiển thị số liệu từ hồ sơ chưa xác minh. Số liệu này luôn kèm nhãn "Ước tính – chưa xác minh". |
| `NUTRITION_MVP_BUNDLE_FILE` | rỗng | Đường dẫn file bundle **bên trong container**. Bật tính năng mà thiếu biến này thì dinh dưỡng bị ẩn. |

**Quy tắc bundle:**
- Bundle là file JSON chỉ đọc, gắn từ bên ngoài image (bind mount `read_only`). Không đưa bundle vào image và không commit bundle vào repo. Đổi bundle không cần build lại image.
- Mỗi phiên bản image chỉ đọc đúng một schema: bản hiện tại chỉ đọc `macro-bundle/v3`; bản cũ chỉ đọc `macro-bundle/v2`. Mỗi image phải đi cùng đúng bundle của nó.
- Nếu không nạp được bundle (sai schema, sai checksum, thiếu file), API vẫn khởi động. Log ghi mức `ERROR` kèm đường dẫn và nguyên nhân (`nutrition MVP bundle failed to load`). Trang chi tiết và Bếp AI trả `insufficient_data`, không hiển thị số liệu.

**Thứ tự đổi bundle:**
1. Đặt file bundle đúng schema của bản image sắp chạy lên host, ngoài thư mục repo. Kiểm tra checksum trước khi dùng.
2. Nếu đổi cả image lẫn bundle, đặt file bundle trên host trước, rồi mới chạy image mới.
3. Nếu đổi tên hoặc đường dẫn file, sửa đường mount và `NUTRITION_MVP_BUNDLE_FILE`, sau đó chạy `up -d api` với cùng tệp Compose và `--env-file` đã dùng khi triển khai.
4. Kiểm tra `/readyz` trả 200, mở thử một món có dinh dưỡng, và xem log không có dòng `nutrition MVP bundle failed to load`.

**Cách quay lại:**
- Cách nhanh nhất: đặt `NUTRITION_MVP_ENABLED=false` rồi chạy `up -d api`. Dinh dưỡng sẽ ẩn, API vẫn chạy.
- Quay về image cũ thì đặt lại bundle cũ tương ứng (v2 với image cũ) trước khi khởi động lại. Không ghép image mới với bundle v2 hoặc image cũ với bundle v3.

---

## 5. Chạy Development bằng Docker (Chế độ A)

`docker compose` tự động nạp `docker-compose.yml` + `docker-compose.override.yml`:

```bash
cp .env.example .env
docker compose build
docker compose up -d postgres
docker compose run --rm migrate up
docker compose run --rm import -dry-run
docker compose run --rm import
docker compose up -d api
```

Trên Windows PowerShell (không cần `make`):
```powershell
Copy-Item .env.example .env
docker compose build
docker compose up -d postgres
docker compose run --rm migrate up
docker compose run --rm import -dry-run
docker compose run --rm import
docker compose up -d api
.\scripts\smoke-test.ps1
```

---

## 6. Chạy Production với PostgreSQL nội bộ (Chế độ B)

Chế độ này luôn chỉ định rõ `-f docker-compose.yml -f docker-compose.prod.yml` để **không** nạp `docker-compose.override.yml`.

```bash
cp .env.production.example .env.production
chmod 600 .env.production
# Chỉnh sửa .env.production: POSTGRES_USER, POSTGRES_PASSWORD, POSTGRES_DB, QWEN_*, IMAGE_TAG

docker compose -f docker-compose.yml -f docker-compose.prod.yml --env-file .env.production up -d postgres
docker compose -f docker-compose.yml -f docker-compose.prod.yml --env-file .env.production run --rm migrate up
# Chỉ import khi khởi tạo DB mới hoàn toàn:
docker compose -f docker-compose.yml -f docker-compose.prod.yml --env-file .env.production run --rm import
docker compose -f docker-compose.yml -f docker-compose.prod.yml --env-file .env.production up -d api
```

Đặc điểm bảo mật:
- Container `postgres` nằm trên mạng `db_internal` (`internal: true`), **không mở port** ra host hay Internet.
- Container `api` bind mặc định vào `127.0.0.1:8080` và gắn thêm mạng `app_egress` để gọi Qwen qua HTTPS.

---

## 7. Chạy Production với External PostgreSQL (Chế độ C)

Dùng khi database là PostgreSQL managed (RDS, Cloud SQL, Supabase, Neon...) hoặc PostgreSQL chạy sẵn bên ngoài Compose:

1. Trong `.env.production`, đặt `STORAGE_MODE=postgres` và điền đầy đủ `DATABASE_URL` kèm `sslmode=require` (hoặc `verify-full`).
2. Khởi chạy (không khởi động container `postgres`):

```bash
docker compose -f docker-compose.yml -f docker-compose.prod.external-db.yml --env-file .env.production run --rm migrate version
docker compose -f docker-compose.yml -f docker-compose.prod.external-db.yml --env-file .env.production run --rm migrate up
docker compose -f docker-compose.yml -f docker-compose.prod.external-db.yml --env-file .env.production up -d api
```

> **Lưu ý**: Không tự động chạy `import` trên external DB nếu DB đã có dữ liệu sản xuất.

---

## 8. Chạy MemoryStore (Demo / Không cần Database)

MemoryStore chỉ phục vụ catalog/gợi ý thường. `POST /v1/chat` yêu cầu Bearer session
và PostgreSQL để xác thực, kể cả `CHAT_MODE=local`; không có chế độ AI ẩn danh.
Từ OpenAPI 1.6.0, Android cũ không gửi token chat sẽ nhận 401. Phối hợp phát hành
Android hỗ trợ token trước khi áp dụng chính sách backend; thay đổi này không thêm migration.

Chỉ dùng cho demo hoặc kiểm thử nhanh khi muốn chạy rõ ràng không có PostgreSQL:

```bash
docker compose -f docker-compose.yml -f docker-compose.memory.yml up -d
```

---

## 9. Build Docker Image

Build trên máy local hoặc VPS:

```bash
docker build -t comnhalacanh-backend:v1.0.0 .
```

Build đa kiến trúc (`linux/amd64` và `linux/arm64`) bằng Buildx:

```bash
docker buildx build --platform linux/amd64,linux/arm64 -t ghcr.io/<org>/comnhalacanh-backend:v1.0.0 .
```

---

## 10. Tag Image theo Version hoặc Git Commit

Luôn gắn cả tag semantic version và Git commit SHA ngắn để dễ truy vết và rollback:

```bash
GIT_SHA=$(git rev-parse --short HEAD)
docker build \
  -t comnhalacanh-backend:v1.0.0 \
  -t comnhalacanh-backend:${GIT_SHA} \
  .
```

---

## 11. Push Image lên Registry (tùy chọn)

Nếu build ở CI/CD hoặc máy local rồi deploy lên server qua registry (GHCR, Docker Hub, AWS ECR...):

```bash
docker tag comnhalacanh-backend:v1.0.0 ghcr.io/<org>/comnhalacanh-backend:v1.0.0
docker push ghcr.io/<org>/comnhalacanh-backend:v1.0.0
```

Trên server production chỉ cần đặt `IMAGE_NAME=ghcr.io/<org>/comnhalacanh-backend` và `IMAGE_TAG=v1.0.0` trong `.env.production`, sau đó chạy `docker compose ... pull && docker compose ... up -d`.

---

## 12. Deploy Image lên Linux VPS

1. Cài Docker Engine + Docker Compose v2 trên VPS.
2. Tạo thư mục triển khai (ví dụ `/opt/comnhalacanh-backend`), copy `docker-compose.yml`, `docker-compose.prod.yml` (hoặc `.external-db.yml`), `migrations/`, `data/seed.json` (nếu build tại chỗ), và tạo `.env.production` (`chmod 600`).
3. Pull hoặc build image theo `IMAGE_TAG` cố định (tránh dùng `latest` ở production).
4. Chạy `migrate status` / `migrate up`, khởi động `api` và kiểm tra `/healthz` + `/readyz`.
5. Đảm bảo firewall VPS (UFW/Security Group) **chỉ mở** `80/443` cho reverse proxy, **không mở** cổng `8080` hay `5432` ra Internet.

---

### Deploy production bằng GitHub Actions

- [Backend CI](.github/workflows/backend-ci.yml) kiểm tra pull request vào `main` hoặc `develop` và các commit được push vào `develop`.
- [Backend CD](.github/workflows/backend-cd.yml) chạy khi có push vào `main` hoặc khi được chạy thủ công từ `main`. Workflow gọi lại Backend CI để kiểm tra commit sẽ phát hành.
- Job `publish` gắn tag commit SHA trên GHCR và chuyển digest do Buildx trả về cho job `deploy`. Job deploy SSH tới server và chạy [scripts/deploy.sh](scripts/deploy.sh) từ chính commit đang phát hành.

1. Trên server, dùng thư mục của project Compose đang chạy và cập nhật `docker-compose.yml` để hỗ trợ `BACKEND_IMAGE_REF`. Giữ `.env.production` và bộ file Compose production trong thư mục này. User deploy cần Bash, `flock`, Docker Compose v2 và quyền ghi tệp khóa tại đó. Nếu chạy PostgreSQL trong Compose, khởi động service `postgres` trước lần deploy đầu. Nếu package GHCR là private, đăng nhập `ghcr.io` bằng chính user deploy với token có quyền đọc package.
2. Trong GitHub environment `production`, đặt `DEPLOY_HOST`, `DEPLOY_USER`, `DEPLOY_SSH_KEY` và `DEPLOY_KNOWN_HOSTS`. Dùng địa chỉ SSH của server và lấy host key trực tiếp từ server. Nếu thư mục Compose khác `/opt/comnhalacanh-backend`, chạy `pwd -P` tại thư mục đó và dùng kết quả làm environment variable `DEPLOY_DIR`. Với PostgreSQL bên ngoài, đặt `DEPLOY_DB_MODE=external`. Mặc định là `internal`. Workflow build image trên runner Linux x86-64.
3. Khi server đã sẵn sàng, đặt repository variable `DEPLOY_ENABLED=true`, rồi chọn **Actions → Backend CD → Run workflow** và chọn nhánh `main`. Lượt deploy thành công kiểm tra `/healthz` và `/readyz` qua `api.hdatuan.dev` rồi ghi image digest vào phần tổng kết trên GitHub Actions.

Để rollback riêng API, chạy lệnh sau trong thư mục Compose trên server với digest từ lượt deploy thành công trước đó và bản script đã được kiểm tra. Nếu dùng PostgreSQL bên ngoài, chạy với `DEPLOY_DB_MODE=external`. Kiểm tra schema hiện tại tương thích với API cũ trước khi rollback.

```bash
bash /path/to/scripts/deploy.sh ghcr.io/4recr-uit/comnhalacanh_backend@sha256:<digest> rollback-api
```

---

## 13. Deploy Image lên Cloud Container Platform

Trên các nền tảng PaaS/Container (Cloud Run, Fly.io, Railway, Render, ECS, App Platform...):

- Chọn image `comnhalacanh-backend:<version>`.
- Cấu hình biến môi trường trực tiếp từ Secret Manager của nền tảng:
  - `PORT=8080` (hoặc cổng nền tảng yêu cầu; Go API đọc `PORT`).
  - `STORAGE_MODE=postgres`
  - `DATABASE_URL` (từ Secret Manager)
  - `CHAT_MODE=qwen`, `QWEN_BASE_URL`, `QWEN_API_KEY`, `QWEN_MODEL`, `QWEN_TIMEOUT_SECONDS=20`, `HTTP_WRITE_TIMEOUT_SECONDS=35`
- Liveness probe: `GET /healthz`
- Readiness probe: `GET /readyz`
- Chạy migration bằng one-off job với entrypoint `/app/migrate` và args `["up"]` trước khi rollout revision mới.

---

## 14. Cấu hình `api.hdatuan.dev` qua Reverse Proxy & Timeout

Giữ nguyên DNS và TLS certificate hiện tại của `api.hdatuan.dev`.

### Phương án 1: Reverse proxy chạy trực tiếp trên host (Nginx / Caddy)
Container `api` đã bind `127.0.0.1:8080`. Proxy trỏ về `http://127.0.0.1:8080`.

Ví dụ **Nginx** (chỉ tham khảo nếu server đang dùng Nginx):
```nginx
location / {
    proxy_pass http://127.0.0.1:8080;
    proxy_http_version 1.1;
    proxy_set_header Host $host;
    proxy_set_header X-Real-IP $remote_addr;
    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    proxy_set_header X-Forwarded-Proto $scheme;

    # Tắt buffer để các sự kiện SSE của /v1/chat được gửi ngay tới app.
    proxy_buffering off;

    # Phải lớn hơn HTTP_WRITE_TIMEOUT_SECONDS (35s) và QWEN_TIMEOUT_SECONDS (20s)
    proxy_connect_timeout 5s;
    proxy_send_timeout    45s;
    proxy_read_timeout    45s;
}
```

Ví dụ **Caddy** (nếu server đang dùng Caddy):
```caddyfile
api.hdatuan.dev {
    reverse_proxy 127.0.0.1:8080 {
        transport http {
            response_header_timeout 45s
        }
    }
}
```

### Phương án 2: Reverse proxy / Cloudflare Tunnel chạy trong Docker
Gắn thêm `docker-compose.proxy-net.yml` (với `PROXY_NETWORK=<tên_network_của_proxy>`) và trỏ upstream về `http://api:8080`.

### Chuỗi Timeout khuyến nghị (không bị cắt kết nối giữa chừng)
`QWEN_TIMEOUT_SECONDS (20s)` < `HTTP_WRITE_TIMEOUT_SECONDS (35s)` < `Reverse Proxy read timeout (45s)` < `Cloud Ingress / Cloudflare (60s–100s)`.

Khi Qwen quá 20s, Go API vẫn kịp trả về HTTP `504 TIMEOUT` đúng chuẩn JSON cho ứng dụng Android xử lý graceful fallback.

---

## 15. Migration Database mới

Khởi tạo database hoàn toàn mới (chưa từng chạy `initdb.d`):

```bash
docker compose -f docker-compose.yml -f docker-compose.prod.yml --env-file .env.production run --rm migrate status
docker compose -f docker-compose.yml -f docker-compose.prod.yml --env-file .env.production run --rm migrate up
docker compose -f docker-compose.yml -f docker-compose.prod.yml --env-file .env.production run --rm migrate version
```

---

## 16. Baseline và Migration Database đã tồn tại

CLI đọc SQL từ đĩa nhưng dùng cùng engine với SQL nhúng trong test. Lịch sử chuẩn là
`schema_migrations(version, name, checksum, applied_at)`, một hàng mỗi migration.
Checksum chuẩn hóa CRLF/LF; không sửa SQL đã áp dụng. Engine lấy cả hai advisory lock
của các runner cũ và dùng một transaction cho SQL cùng lịch sử. Dừng job migration cũ
trước chuyển đổi; sau đó chỉ dùng binary mới.

`migrate status` và `version` không ghi DB. Status hiển thị `format=checksum`,
`format=legacy` hoặc chưa khởi tạo; kiểm tra checksum nếu có lịch sử chuẩn.

### DB mới hoặc catalog cũ chưa có lịch sử

- DB mới: chạy `migrate up`, sau đó import seed.
- Catalog được Docker init tạo: sao lưu, đối chiếu migration 1 rồi chạy `baseline 1`
  và `up`. Baseline chỉ nhận version 1, yêu cầu đủ bảng catalog và chưa có bảng auth.
  `up` cũng hỗ trợ catalog cũ vì migration 1 idempotent; giữ nguyên dữ liệu catalog.
- DB mốc 1–2 đã có lịch sử checksum: chạy `up` trực tiếp.

### DB từ runner Docker cũ (`version/dirty`)

Runner cũ không lưu checksum nên không thể chứng minh SQL lịch sử khớp repo. Sao lưu
và đối chiếu schema/SQL đã triển khai với migration 1 và 2 trong image trước khi chuyển.
Engine chỉ kiểm tra tập bảng hiện diện, không thay thế kiểm tra cột, constraint và index
của người vận hành.

```bash
docker compose -f docker-compose.yml -f docker-compose.prod.yml --env-file .env.production run --rm migrate status
docker compose -f docker-compose.yml -f docker-compose.prod.yml --env-file .env.production run --rm migrate adopt-legacy
docker compose -f docker-compose.yml -f docker-compose.prod.yml --env-file .env.production run --rm migrate up
```

`adopt-legacy` nhận lịch sử sạch version 0 (bảng rỗng), 1 hoặc 2 với tập bảng phù hợp.
Nó chỉ chuyển metadata sang checksum trong transaction, không chạy lại SQL và không
sửa dữ liệu ứng dụng. Version lạ, nhiều hàng legacy hoặc bảng thiếu/dở dang bị từ chối.
`up` không âm thầm chuyển đổi legacy.

### Phục hồi lỗi

Engine mới rollback DDL và lịch sử nếu migration lỗi: sửa SQL **chưa áp dụng** rồi chạy
`up` lại. Không dùng `force` để bỏ qua checksum.

Chỉ DB legacy `dirty=true` mới hỗ trợ force: trước tiên kiểm tra và sửa schema hoặc
khôi phục backup về đúng trạng thái version N, sau đó xác nhận:

```bash
docker compose -f docker-compose.yml -f docker-compose.prod.yml --env-file .env.production run --rm migrate -confirm-destructive force <N>
```

Lệnh không sửa schema, chỉ ghi nhận trạng thái đã sửa và chuyển lịch sử sang checksum.
N chỉ nhận 0/1/2; N=0 yêu cầu chưa có bảng catalog/auth. Force bị từ chối với lịch sử
checksum hoặc legacy sạch. Nếu trạng thái không rõ ràng, khôi phục backup đã kiểm chứng.

---

## 17. Import Seed Data

- **Kiểm tra hợp lệ dữ liệu (không ghi vào DB)**:
  ```bash
  docker compose -f docker-compose.yml -f docker-compose.prod.yml --env-file .env.production run --rm import -dry-run
  ```
- **Nạp seed cho database mới**:
  ```bash
  docker compose -f docker-compose.yml -f docker-compose.prod.yml --env-file .env.production run --rm import
  ```
- **Cập nhật seed trên database đã có dữ liệu**:
  Trong production, `IMPORT_PROTECT_EXISTING=true` ngăn chặn ghi đè ngoài ý muốn (vì `UpsertDataset` cập nhật lại công thức, nguyên liệu và bước nấu theo `seed.json`). Khi người vận hành chủ động muốn cập nhật seed:
  1. Backup DB trước.
  2. Chạy với cờ `-allow-overwrite`:
     ```bash
     docker compose -f docker-compose.yml -f docker-compose.prod.yml --env-file .env.production run --rm import -allow-overwrite
     ```

---

## 18. Kiểm tra Health & Smoke Test

```bash
curl -fsS http://127.0.0.1:8080/healthz
curl -fsS http://127.0.0.1:8080/readyz
BASE_URL=http://127.0.0.1:8080 sh scripts/smoke-test.sh
```

Kiểm tra trạng thái container:
```bash
docker compose -f docker-compose.yml -f docker-compose.prod.yml --env-file .env.production ps
```

---

## 19. Kiểm tra Docker Logs

Backend ghi structured JSON log ra `stdout` với rotation (`max-size: 10m`, `max-file: 3`):

```bash
docker compose -f docker-compose.yml -f docker-compose.prod.yml --env-file .env.production logs -f --tail=100 api
docker compose -f docker-compose.yml -f docker-compose.prod.yml --env-file .env.production logs --tail=100 postgres
```

---

## 20. Backup PostgreSQL

Luôn tạo backup trước khi migrate hoặc nâng cấp:

```bash
mkdir -p backups
BACKUP_FILE="backups/comnhalacanh_$(date +%Y%m%d_%H%M%S).dump"

docker compose -f docker-compose.yml -f docker-compose.prod.yml --env-file .env.production \
  exec -T postgres sh -c 'pg_dump -U "$POSTGRES_USER" -d "$POSTGRES_DB" -Fc' > "${BACKUP_FILE}"

ls -lh "${BACKUP_FILE}"
```

Với external PostgreSQL (Chế độ C), chạy `pg_dump "$DATABASE_URL" -Fc -f "${BACKUP_FILE}"` từ máy có quyền truy cập DB.

---

## 21. Restore PostgreSQL

Kiểm thử restore vào một database tạm (hoặc khôi phục sau sự cố):

```bash
# Tạo DB tạm để test backup (không ghi đè DB chính)
docker compose -f docker-compose.yml -f docker-compose.prod.yml --env-file .env.production \
  exec -T postgres sh -c 'createdb -U "$POSTGRES_USER" comnhalacanh_restore_check'

docker compose -f docker-compose.yml -f docker-compose.prod.yml --env-file .env.production \
  exec -T postgres sh -c 'pg_restore -U "$POSTGRES_USER" -d comnhalacanh_restore_check --no-owner --no-acl' < "${BACKUP_FILE}"

# Kiểm tra số lượng bản ghi rồi xóa DB tạm
docker compose -f docker-compose.yml -f docker-compose.prod.yml --env-file .env.production \
  exec -T postgres sh -c 'psql -U "$POSTGRES_USER" -d comnhalacanh_restore_check -c "SELECT count(*) FROM recipes;"'

docker compose -f docker-compose.yml -f docker-compose.prod.yml --env-file .env.production \
  exec -T postgres sh -c 'dropdb -U "$POSTGRES_USER" comnhalacanh_restore_check'
```

---

## 22. Update lên phiên bản mới

> **Tuyệt đối KHÔNG chạy `docker compose down -v` khi cập nhật production** (cờ `-v` sẽ xóa volume `pgdata`).

1. Backup PostgreSQL (Mục 20).
2. Cập nhật `IMAGE_TAG=<new_version>` trong `.env.production` (hoặc build/pull image mới).
3. Nếu bản mới có migration mới:
   ```bash
   docker compose -f docker-compose.yml -f docker-compose.prod.yml --env-file .env.production run --rm migrate up
   ```
4. Recreate riêng service `api` (giữ nguyên `postgres` và volume `pgdata`):
   ```bash
   docker compose -f docker-compose.yml -f docker-compose.prod.yml --env-file .env.production up -d --no-deps api
   ```
5. Kiểm tra `/healthz`, `/readyz` và chạy `scripts/smoke-test.sh`.

---

## 23. Rollback về phiên bản trước

**Nguyên tắc quan trọng**: **Rollback application image** và **rollback database schema** là **hai thao tác riêng biệt**. Không tự ý chạy `migrate down` nếu chưa có kế hoạch xử lý dữ liệu phát sinh.

### Rollback Application Image
1. Đổi `IMAGE_TAG=<previous_working_tag>` trong `.env.production`.
2. Khởi chạy lại container `api`:
   ```bash
   docker compose -f docker-compose.yml -f docker-compose.prod.yml --env-file .env.production up -d --no-deps api
   ```
3. Kiểm tra `/healthz`, `/readyz` và `https://api.hdatuan.dev/healthz`.

### Rollback Database Schema (chỉ khi thật sự cần thiết)
- Ưu tiên khôi phục từ bản backup trước nâng cấp (`pg_restore`) hoặc sửa bằng migration tiến (`up`) mới.
- Chỉ dùng `migrate -confirm-destructive down 1` khi bạn hiểu rõ file `.down.sql` sẽ xóa gì (ví dụ `000001_init_schema.down.sql` sẽ `DROP TABLE` toàn bộ bảng!).

---

## 24. Chuyển đổi từ backend đang chạy trực tiếp sang Docker mà không làm mất dữ liệu

Thực hiện tuần tự từng bước dưới đây khi chuyển từ binary/systemd hiện tại sang Docker:

1. **Xác minh kiến trúc đang chạy trên server**:
   - Kiểm tra service/process hiện tại (`systemctl status ...`, `ps aux | grep api`, biến môi trường `DATABASE_URL`, `STORAGE_MODE`, `CHAT_MODE`, `QWEN_BASE_URL`).
   - Xác định backend hiện tại đang dùng `MemoryStore` (`DATABASE_URL` trống), PostgreSQL local trên host, PostgreSQL Docker cũ (kiểm tra `docker volume ls`), hay Managed PostgreSQL bên ngoài.
2. **Xác định chính xác database & volume hiện tại**:
   - Ghi lại tên database, user, host/port, hoặc tên Docker volume (`pgdata`). Không tạo mới hay đổi tên database đè lên dữ liệu cũ.
3. **Sao lưu cấu hình và database**:
   - Backup file cấu hình cũ (`/etc/systemd/system/...`, `.env`, config reverse proxy).
   - Chạy `pg_dump -Fc` xuất toàn bộ database hiện tại ra file `.dump`.
4. **Kiểm tra khả năng khôi phục bản backup**:
   - Restore thử file `.dump` vào một database tạm (như Mục 21) để chắc chắn file backup hợp lệ 100%, sau đó xóa database tạm.
5. **Chuẩn bị cấu hình Docker cho giai đoạn song song (canary)**:
   - Chọn mode Compose phù hợp:
     - Nếu dùng Managed DB / DB có sẵn trên host: dùng `docker-compose.prod.external-db.yml` trỏ về DB đó.
     - Nếu tiếp nhận volume PostgreSQL Docker cũ: đảm bảo tên project Compose và tên volume `pgdata` khớp với volume hiện có (hoặc cấu hình `external: true` nếu cần), và **baseline** migration (`migrate baseline 1`) thay vì khởi tạo DB mới.
   - Build (hoặc pull) image với version tag rõ ràng (ví dụ `v1.0.0`).
6. **Chạy thử container mới trên cổng tạm thời**:
   - Đặt tạm `API_BIND_ADDRESS=127.0.0.1` và `API_HOST_PORT=18080` trong `.env.production` để không đụng cổng `8080` của ứng dụng cũ đang phục vụ khách hàng.
   - Khởi động container mới:
     ```bash
     docker compose -f docker-compose.yml -f docker-compose.prod.external-db.yml --env-file .env.production up -d api
     ```
7. **Xác minh API container mới trên cổng tạm**:
   ```bash
   BASE_URL=http://127.0.0.1:18080 sh scripts/smoke-test.sh
   ```
   Kiểm tra log của container mới (`docker compose ... logs --tail=50 api`) và test thêm `POST /v1/chat` nếu `CHAT_MODE=qwen`.
8. **Chuyển traffic sang container mới (Cutover)**:
   - Cập nhật upstream trong reverse proxy hiện có từ cổng cũ sang `127.0.0.1:18080` (hoặc dừng process cũ trên `8080` rồi đổi `API_HOST_PORT=8080` và `up -d api`), sau đó reload reverse proxy (`nginx -s reload` / `caddy reload`).
9. **Kiểm tra public endpoint sau khi chuyển**:
   ```bash
   curl -fsS https://api.hdatuan.dev/healthz
   curl -fsS https://api.hdatuan.dev/readyz
   curl -fsS "https://api.hdatuan.dev/v1/recipes/thit-kho-trung?servings=2"
   ```
10. **Giữ phương án quay về (Fallback) & Dừng ứng dụng cũ**:
    - Giữ nguyên cấu hình/binary cũ ở trạng thái sẵn sàng trong thời gian theo dõi ban đầu; nếu phát sinh lỗi, trỏ reverse proxy về cổng cũ ngay lập tức.
    - Chỉ `systemctl stop` / tắt hẳn tiến trình cũ sau khi đã xác minh public endpoint ổn định và operator quyết định hoàn tất chuyển đổi.

---

## 25. Troubleshooting

- **`STORAGE_MODE=postgres requires DATABASE_URL or POSTGRES_*`**: Thiếu biến DB trong `.env.production`. Kiểm tra lại tên biến hoặc cờ `--env-file .env.production`.
- **`/readyz` trả `503 {"status":"not_ready"}`**: PostgreSQL chưa sẵn sàng hoặc chưa chạy `migrate up`. Kiểm tra `docker compose ... logs postgres` và `migrate status`.
- **`database is in dirty state at version X`**: Lần migrate trước bị ngắt giữa chừng. Chỉ áp dụng cho legacy: kiểm tra/sửa schema rồi dùng `migrate -confirm-destructive force N` theo Mục 16; không tự lấy X làm N.
- **`Refusing import ... IMPORT_PROTECT_EXISTING=true`**: DB đã có dữ liệu. Nếu thực sự muốn cập nhật seed, chạy `import -allow-overwrite`.
- **`/v1/chat` trả `401 UNAUTHENTICATED`**: Kiểm tra client gửi Bearer access token của phiên đang hoạt động; đăng nhập lại nếu phiên hết hạn hoặc đã bị thu hồi. Android cũ không gửi token cần được cập nhật. Không mở chat ẩn danh để xử lý lỗi này.
- **`/v1/chat` trả `504 TIMEOUT` hoặc `503 SERVICE_UNAVAILABLE`**: Nếu thông báo liên quan kiểm tra phiên/đăng nhập, kiểm tra PostgreSQL và auth trước; MemoryStore không có auth. Với lỗi suy luận, kiểm tra `QWEN_BASE_URL` (không có `/v1` ở cuối), `QWEN_MODEL`, `QWEN_API_KEY`, outbound HTTPS từ mạng `app_egress`, và đảm bảo `HTTP_WRITE_TIMEOUT_SECONDS >= QWEN_TIMEOUT_SECONDS + 10`.

---

## Checklist Deploy Nhanh (Khi SSH vào Cloud Server)

Email/password: chạy migration `000004_email_password_accounts` trước API mới.
Google login: thêm `GOOGLE_WEB_CLIENT_ID` vào `.env.production`, đồng bộ dòng truyền
biến này trong `services.api.environment` của `docker-compose.yml` trên server.
CD không tự đồng bộ hai file này. Chạy migration `000003_google_auth` và `000004_email_password_accounts` trước API mới;
không sửa migrations 1–2. Cho phép outbound HTTPS tới Google và giữ đồng hồ server đúng.
Sau deploy kiểm tra `POST /v1/auth/google/challenge` trả 200/no-store rồi thử đăng nhập
trên APK có đúng chứng chỉ Google Cloud. Chi tiết: [AUTH_GOOGLE.md](docs/AUTH_GOOGLE.md).

- [ ] `git status` / kiểm tra đúng phiên bản mã nguồn & `migrations/`
- [ ] Tạo `.env.production` từ `.env.production.example` (`chmod 600 .env.production`), đặt `IMAGE_TAG=<version>`, `STORAGE_MODE=postgres`
- [ ] Backup database hiện tại bằng `pg_dump -Fc` trước khi thao tác
- [ ] `docker compose -f docker-compose.yml -f docker-compose.prod.yml --env-file .env.production build` (hoặc `pull`)
- [ ] Kiểm tra migration: `... run --rm migrate status` -> (`baseline 1` nếu DB cũ chưa có `schema_migrations`) -> `... run --rm migrate up`
- [ ] Nếu là DB mới hoàn toàn: `... run --rm import -dry-run` rồi `... run --rm import`
- [ ] Khởi động API: `... up -d api`
- [ ] Kiểm tra `... ps` thấy `healthy`, chạy `BASE_URL=http://127.0.0.1:8080 sh scripts/smoke-test.sh`
- [ ] Kiểm tra public endpoint `https://api.hdatuan.dev/healthz` và `https://api.hdatuan.dev/readyz`
