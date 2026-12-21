# Cơm Nhà Lá Cành · Backend Go

## Quyền khách và Bếp AI

`POST /v1/chat` yêu cầu `Authorization: Bearer <accessToken>` và session tài khoản hợp lệ.
Backend kiểm tra phiên trước khi đọc câu hỏi hoặc gọi mô hình; khách/token không hợp lệ,
hết hạn hoặc bị thu hồi nhận `401 UNAUTHENTICATED`. Không có đường dùng AI ẩn danh khi
dịch vụ auth/DB không sẵn sàng. Response chat dùng `Cache-Control: no-store`.

API nguyên liệu, tìm/lọc món, chi tiết công thức/dinh dưỡng và `POST /v1/recommendations`
vẫn công khai. Sổ tay/tải offline của khách do Android lưu riêng trên thiết bị;
`/v1/me` và `/v1/me/favorites` vẫn yêu cầu tài khoản.

OpenAPI **1.6.0**, không thêm migration. Android cũ không gửi Bearer chat sẽ nhận 401;
cần phát hành Android hỗ trợ token và phối hợp thời điểm áp dụng backend. MemoryStore
không có session store nên không dùng được AI, kể cả `CHAT_MODE=local`. Đợt quyền khách
được đóng gói trên `feat/access-policy`, chưa tạo PR/merge/deploy trong lượt này;
Sổ tay offline trước đó đã commit/push trên `feat/sync`.

## Dữ liệu cho Sổ tay offline

`GET /v1/recipes/{id}` bổ sung trường tùy chọn **`offlineScaling`** cho khách và tài khoản,
gồm `version=1`, `baseServings`, map định lượng gốc theo **ID dòng nguyên liệu** và macro
một phần chưa làm tròn. Android tải công thức/ảnh riêng, rồi đổi khẩu phần từ basis này
để giữ cùng kết quả với API. Lượng chưa biết vẫn không có trong map; dinh dưỡng chưa đủ
dữ liệu không có macro để suy diễn thành số 0. Các client cũ có thể bỏ qua trường mới.

Phép tính dinh dưỡng cộng một basis ổn định trước khi nhân số phần và làm tròn đầu ra,
tránh sai khác do thứ tự tính ở các mức khẩu phần. Fixture dùng chung
[`offline-recipes-v1.json`](contracts/offline-recipes-v1.json) đối chiếu 70 trường hợp Go/Android.
Không có migration mới; schema mới nhất vẫn là 000006. Android vẫn dùng được với server cũ,
nhưng điều chỉnh từ số đã làm tròn sẽ có cảnh báo. Đợt offline đã commit/push đến `ab5cc2f`;
chưa nghiệm thu production trong phiên này.

## Đồng bộ Sổ tay theo tài khoản

Đã triển khai `GET /v1/me/favorites` và `POST /v1/me/favorites`, cần Bearer session hợp lệ,
PostgreSQL và migration **`000006_notebook_sync`**. Chạy migration trước khi nâng cấp API.
Chế độ MemoryStore vẫn phục vụ catalog và gợi ý thường; đồng bộ trả 503 khi không có kho dữ liệu tài khoản.

- GET trả snapshot đầy đủ `{revision, savedIds}`; danh sách của tài khoản mới rỗng.
- POST nhận `{operationId, recipeId, saved, baseRevision}`. `saved=false` là bỏ lưu.
- Revision cũ trả 409 kèm `current`. Mỗi thao tác chỉ thay đổi một món, không ghi đè toàn bộ Sổ tay.
- Gửi lại đúng mã/body trả snapshot hiện tại mà không áp dụng lần nữa, kể cả món đã bị bỏ lưu trên thiết bị khác.
- Mọi truy vấn lấy user từ session; response dùng `no-store`. Giữ ID không còn trong catalog và giới hạn 5000 món đang lưu.
- Các receipt được giữ suốt vòng đời tài khoản. Khi sao lưu/khôi phục DB, giữ cùng các bảng `notebook_sync_state`, `notebook_favorites`, `notebook_operations`; không xóa receipt độc lập.

Hợp đồng chi tiết ở [OpenAPI](openapi.yaml) và [contracts](contracts/README.md).
Android giữ outbox riêng cho từng tài khoản, đồng bộ khi app ở foreground và giữ dữ liệu khách riêng.
Tủ lạnh, khẩu vị và nhập dữ liệu khách chưa thuộc bản đồng bộ này. Thay đổi hiện mới được kiểm thử local/Docker, chưa deploy production.

## Xác thực email/password và Google

Backend hỗ trợ đăng ký/đăng nhập email và đăng nhập Google. Đăng ký email tạo tài khoản
và phiên ngay, không gửi email xác nhận. Google dùng challenge/nonce dùng một lần,
xác minh ID token bằng thư viện Google, tài khoản theo Google `sub`, access/refresh token,
rotation, thu hồi phiên và `/v1/me`. Cần PostgreSQL và migration `000004_email_password_accounts`;
Google còn cần migration `000003_google_auth` và `GOOGLE_WEB_CLIENT_ID`. Thiếu Web Client ID chỉ tắt Google auth.
Xem [luồng, cấu hình, kiểm thử và giới hạn](docs/AUTH_GOOGLE.md).

Đặt cùng OAuth **Web Client ID** với Android trong `.env` (local Docker) hoặc
`.env.production` (server):

```dotenv
GOOGLE_WEB_CLIENT_ID=867293487666-14fvppmk4a55a2lqj469fqjg9p8tike2.apps.googleusercontent.com
```

Các file `.env.example` và `.env.production.example` đã chứa giá trị này.
Với file môi trường đã tồn tại, chỉ thêm/cập nhật dòng trên, giữ nguyên các cấu hình khác.
`docker-compose.yml` truyền biến vào service `api`; đây là audience (`aud`) mà
Go chấp nhận khi kiểm tra Google ID token. Không lấy audience mong đợi từ request
Android. Client ID là thông tin công khai; luồng này không dùng Google Client secret.

CD dùng Compose và `.env.production` có sẵn trên server, không tự đồng bộ chúng.
Production đã được cấu hình Google Web Client ID; lần deploy auth gần nhất chạy thành công
và `POST /v1/auth/google/challenge` trả 200/no-store. Khi vận hành hoặc dựng server mới,
giữ dòng `GOOGLE_WEB_CLIENT_ID: ${GOOGLE_WEB_CLIENT_ID:-}` dưới `services.api.environment`
và giá trị tương ứng trong `.env.production`. Container phải được tạo lại qua quy trình deploy
để nhận môi trường mới; chỉ restart container không cập nhật biến. Không ghi đè
`.env.production` bằng file example và không commit file môi trường thực tế.

Khi chạy Go trực tiếp, đặt biến môi trường của tiến trình; `go run` không tự đọc `.env`:

```powershell
$env:GOOGLE_WEB_CLIENT_ID="867293487666-14fvppmk4a55a2lqj469fqjg9p8tike2.apps.googleusercontent.com"
go run ./cmd/api
```

## Đăng ký, đăng nhập email và phiên chung

Khôi phục mật khẩu cần migration `000005_password_reset`, `RESEND_API_KEY`, địa chỉ gửi `RESEND_FROM` của domain đã xác minh và `PASSWORD_RESET_URL=https://hdatuan.dev/reset-password`. API forgot-password đưa yêu cầu vào hàng đợi. Worker gửi liên kết cho tài khoản email đang hoạt động. API reset-password tiêu thụ token, thay mật khẩu và thu hồi phiên trong cùng transaction. Khi kiểm thử giao thư, dùng database và hộp thư thử nghiệm riêng.

Contract, migration và handler email đã có trong `openapi.yaml` và `internal/httpapi/auth.go`.
`POST /v1/auth/register` tạo tài khoản chưa xác minh và phiên trong một transaction;
`POST /v1/auth/login` dùng cùng session store với Google. Lỗi email không tồn tại và mật khẩu sai giống nhau.
Chi tiết: [kế hoạch](docs/AUTH_EMAIL_PLAN.md), [contract và fixture](contracts/README.md).

Sau khi cấu hình `DATABASE_URL`, chạy migration trước khi dùng các bảng tài khoản:

```powershell
go run ./cmd/migrate
```

CLI đọc SQL từ `migrations/` (hoặc `-path`/`MIGRATIONS_DIR`), dùng chung engine với
migration nhúng dành cho test. Engine dùng transaction, advisory lock và checksum; hỗ trợ
DB mới lẫn volume đã chạy schema catalog cũ. Không cần xóa volume. Chạy lại không tạo
bảng trùng; sửa migration đã áp dụng sẽ bị từ chối. Schema auth không tự tạo tài khoản mẫu.

Engine duy nhất nằm ở `migrations/runner.go`; `internal/migrate` tải file và ủy quyền.
DB mốc 1–2 có lịch sử checksum tiếp tục chạy `up` bình thường. DB dùng runner Docker
cũ với `version/dirty` cần sao lưu, kiểm tra schema/SQL rồi chạy `go run ./cmd/migrate adopt-legacy`
một lần trước `up`. Lệnh chuyển metadata, không chạy lại SQL hoặc sửa dữ liệu ứng dụng.
Legacy dirty bị từ chối; xem Mục 16 trong [DEPLOYMENT.md](DEPLOYMENT.md).
Lỗi migration mới rollback cả DDL và lịch sử, không cần force. Không chạy binary cũ
sau khi chuyển đổi lịch sử.

Chạy kiểm thử tích hợp với **database dành riêng cho test**:

```powershell
$env:TEST_DATABASE_URL="postgres://auth_test:auth_test_local@127.0.0.1:15439/auth_test?sslmode=disable"
go test -count=1 -v ./migrations ./internal/auth
```

Mỗi test tạo schema ngẫu nhiên và chỉ dọn schema đó; kiểm tra upgrade/idempotency,
checksum, rollback và email trùng dưới concurrency. Không có `TEST_DATABASE_URL`
thì các test PostgreSQL được ghi rõ là skipped.

Validation hợp đồng: `python scripts/validate_auth_contract.py --android ../ComNhaLaCanh`
sau khi cài `scripts/requirements-contract.txt`. Các giá trị TTL, chính sách mật khẩu
và email được chốt trong `internal/auth/policy.go`; Argon2 dùng
[golang.org/x/crypto/argon2](https://pkg.go.dev/golang.org/x/crypto/argon2).

Backend Go phục vụ MVP từ tủ lạnh đến bữa ăn cho ứng dụng Android **Cơm Nhà Lá Cành**, bám sát các đặc tả trong `docs/FRIDGE_MVP_PLAN.md`, `docs/DATA_MODEL.md`, `docs/INTEGRATION_CONTRACTS.md` và `docs/SECURITY_AND_PRIVACY.md`.

## Kiến trúc & Thư mục

```text
cmd/
  api/main.go          # HTTP API server (/healthz, /readyz, /v1/*)
  import/main.go       # CLI kiểm tra và nạp dữ liệu idempotent từ data/seed.json
  migrate/main.go      # CLI quản lý schema PostgreSQL có version (schema_migrations)
data/
  seed.json            # Bộ dữ liệu chuẩn (23 nguyên liệu, 9 món Việt, 2 bộ sưu tập)
migrations/
  000001_init_schema.up.sql
  000001_init_schema.down.sql
internal/
  textnorm/            # Chuẩn hóa tiếng Việt không dấu (đ -> d) khớp Android
  units/               # Quy đổi đơn vị khối lượng, thể tích và theo từng nguyên liệu
  database/            # Phân giải STORAGE_MODE, build DSN an toàn & retry kết nối
  migrate/             # Loader/CLI adapter gọi chung engine migrations/runner.go
  catalog/             # Store interface, MemoryStore và PostgresStore (pgx/v5)
  recommendation/      # Đối sánh tủ lạnh, phân nhóm Nấu ngay / Cần kiểm tra / Cần bổ sung
  nutrition/           # Tính kcal và macro (đạm, carb, chất béo) mỗi phần và cả món
  chat/                # Điều phối Bếp AI (local grounded hoặc Qwen endpoint) và hậu kiểm Go
  httpapi/             # Router net/http, middleware bảo mật, rate-limit và contract tests
Dockerfile             # Multi-stage Docker build (non-root alpine:3.25)
docker-compose*.yml    # Cấu hình Docker Compose cho Dev, Prod (internal/external DB) & MemoryStore
DEPLOYMENT.md          # Tài liệu triển khai, migration, backup, rollback & chuyển đổi lên Docker
openapi.yaml           # Hợp đồng OpenAPI 3.1 đầy đủ ví dụ thành công & lỗi
```

## Khởi chạy nhanh (Chế độ MemoryStore không cần PostgreSQL)

Mặc định nếu để trống `DATABASE_URL`, server tự nạp `data/seed.json` vào `MemoryStore` để phục vụ catalog/gợi ý. AI vẫn yêu cầu tài khoản: MemoryStore không có auth nên khách nhận 401, request có Bearer nhận 503; muốn thử AI local cần PostgreSQL/migration và tài khoản thử nghiệm:

```powershell
go run ./cmd/api
```

Server mặc định lắng nghe tại `http://localhost:8080`.

## Chạy cùng PostgreSQL & Docker

Xem hướng dẫn triển khai production đầy đủ tại [DEPLOYMENT.md](DEPLOYMENT.md).

### Chạy nhanh toàn bộ bằng Docker Compose (Development)

```powershell
Copy-Item .env.example .env
docker compose build
docker compose up -d postgres
docker compose run --rm migrate up
docker compose run --rm import
docker compose up -d api
.\scripts\smoke-test.ps1
```

Smoke test luôn kiểm tra khách nhận 401 khi gọi chat. Để kiểm tra thêm câu trả lời AI,
truyền token của tài khoản thử nghiệm qua biến môi trường `SMOKE_ACCESS_TOKEN` hoặc
tham số PowerShell `-AccessToken`; script không tự tạo tài khoản hoặc in token.
Docker E2E tạo tài khoản trong DB biệt lập và chạy cả nhánh khách lẫn nhánh đăng nhập,
sau đó kiểm tra token đã logout không còn dùng được AI. Script shell dùng cùng biến môi trường.

### Chạy Go trực tiếp trên máy local kết nối PostgreSQL trong Docker

1. Khởi động PostgreSQL trong Docker:
   ```powershell
   docker compose up -d postgres
   ```
2. Chạy migration và nạp dữ liệu mẫu idempotent:
   ```powershell
   $env:DATABASE_URL="postgres://comnhalacanh:comnhalacanh_dev_password@127.0.0.1:5432/comnhalacanh?sslmode=disable"
   go run ./cmd/migrate up
   go run ./cmd/import -file data/seed.json
   ```
3. Chạy API server:
   ```powershell
   go run ./cmd/api
   ```

Để kiểm tra dữ liệu và tính idempotent mà không cần kết nối database:

```powershell
go run ./cmd/import -file data/seed.json -dry-run
```

## Kết nối máy suy luận Qwen3.8-Flash-Next

Gateway dùng `qwen3.8-flash-next` cho `IQ3_XXS` và `IQ3_S`. Nếu máy AI chạy `4B`, đặt `QWEN_MODEL=qwen3-4b-instruct-2507`. Giá trị này phải khớp với `id` mà `GET /v1/models` trả về trên máy AI.

Đặt biến môi trường sau (không đưa khóa thật vào Git):

```powershell
$env:CHAT_MODE="qwen"
$env:QWEN_BASE_URL="https://your-gpu-endpoint.example.com"
$env:QWEN_API_KEY="your-token"
$env:QWEN_MODEL="qwen3.8-flash-next"
$env:QWEN_TIMEOUT_SECONDS="20"
```

Nếu máy suy luận chậm hoặc gián đoạn, `/v1/chat` trả `504 TIMEOUT` hoặc `503 SERVICE_UNAVAILABLE` (`retryable: true`), trong khi tìm kiếm nguyên liệu, gợi ý món, chi tiết công thức và dinh dưỡng vẫn hoạt động bình thường.

## Ví dụ kiểm thử nhanh bằng PowerShell

```powershell
# Tìm nguyên liệu "dau phu" (trả cả Đậu hũ chiên và Đậu hũ trắng)
Invoke-RestMethod "http://localhost:8080/v1/ingredients?q=dau%20phu"

# Chi tiết thịt kho trứng cho 2 phần kèm dinh dưỡng
Invoke-RestMethod "http://localhost:8080/v1/recipes/thit-kho-trung?servings=2"

# Gợi ý món với 300 g thịt ba chỉ cho 4 phần (thiếu 200 g)
$body = @{
  servings = 4
  pantry = @(
    @{ ingredientId = "thit-ba-chi"; quantity = 300; unit = "g" },
    @{ ingredientId = "trung-ga"; quantity = 4; unit = "qua" },
    @{ ingredientId = "nuoc-dua"; quantity = 400; unit = "ml" },
    @{ ingredientId = "hanh-tim"; quantity = 2; unit = "cu" },
    @{ ingredientId = "nuoc-mam"; quantity = 2; unit = "thia-canh" },
    @{ ingredientId = "duong"; quantity = 1; unit = "thia-canh" },
    @{ ingredientId = "tieu" }
  )
} | ConvertTo-Json -Depth 4

Invoke-RestMethod -Method Post -Uri "http://localhost:8080/v1/recommendations" -ContentType "application/json" -Body $body
```

## Kiểm thử & Build

```powershell
go vet ./...
go test -v ./...
go build -o bin/api.exe ./cmd/api
go build -o bin/import.exe ./cmd/import
go build -o bin/migrate.exe ./cmd/migrate
```

## Application category normalization

Recipe API groups are normalized for the existing Android filters while preserving source categories and IDs. No backend schema migration or reimport is needed. See [category rules, compatibility and verification](docs/RECIPE_CATEGORIES.md).
