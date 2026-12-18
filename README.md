# Cơm Nhà Lá Cành · Backend Go

## Nền tảng xác thực email — mốc 1 và 2

Đã có hợp đồng 7 API auth trong `openapi.yaml`, schema PostgreSQL, migration runner,
AuthStore (hồ sơ và credential), validation Unicode/email và Argon2id có giới hạn tài nguyên.
Các handler đăng ký/đăng nhập, gửi email và cấp token thuộc mốc 3–4, **chưa được mở trên server**.
Chi tiết: [kế hoạch](docs/AUTH_EMAIL_PLAN.md), [contract và fixture](contracts/README.md).

Sau khi cấu hình `DATABASE_URL`, chạy migration trước khi dùng các bảng tài khoản:

```powershell
go run ./cmd/migrate
```

Lệnh dùng migration nhúng trong binary, transaction, advisory lock và checksum; hỗ trợ
DB mới lẫn volume đã chạy schema catalog cũ. Không cần xóa volume. Chạy lại không tạo
bảng trùng; sửa migration đã áp dụng sẽ bị từ chối. Schema auth không tự tạo tài khoản mẫu.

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
  api/main.go          # HTTP API server (/healthz, /v1/*)
  import/main.go       # CLI kiểm tra và nạp dữ liệu idempotent từ data/seed.json
data/
  seed.json            # Bộ dữ liệu chuẩn (23 nguyên liệu, 9 món Việt, 2 bộ sưu tập)
migrations/
  000001_init_schema.up.sql
  000001_init_schema.down.sql
internal/
  textnorm/            # Chuẩn hóa tiếng Việt không dấu (đ -> d) khớp Android
  units/               # Quy đổi đơn vị khối lượng, thể tích và theo từng nguyên liệu
  catalog/             # Store interface, MemoryStore và PostgresStore (pgx/v5)
  recommendation/      # Đối sánh tủ lạnh, phân nhóm Nấu ngay / Cần kiểm tra / Cần bổ sung
  nutrition/           # Tính kcal và macro (đạm, carb, chất béo) mỗi phần và cả món
  chat/                # Điều phối Bếp AI (local grounded hoặc Qwen endpoint) và hậu kiểm Go
  httpapi/             # Router net/http, middleware bảo mật, rate-limit và contract tests
openapi.yaml           # Hợp đồng OpenAPI 3.1 đầy đủ ví dụ thành công & lỗi
```

## Khởi chạy nhanh (Chế độ MemoryStore không cần PostgreSQL)

Mặc định nếu để trống `DATABASE_URL`, server tự nạp `data/seed.json` vào `MemoryStore` và dùng `LocalGroundedClient` cho `POST /v1/chat`:

```powershell
go run ./cmd/api
```

Server mặc định lắng nghe tại `http://localhost:8080`.

## Chạy cùng PostgreSQL

1. Khởi động PostgreSQL (schema trong `migrations/000001_init_schema.up.sql` tự động chạy qua `docker-compose.yml`):
   ```powershell
   docker compose up -d
   ```
2. Nạp dữ liệu mẫu idempotent vào PostgreSQL:
   ```powershell
   $env:DATABASE_URL="postgres://comnhalacanh:comnhalacanh_dev_password@localhost:5432/comnhalacanh?sslmode=disable"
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

## Kết nối máy suy luận Qwen4-35B-A3B

Đặt biến môi trường sau (không đưa khóa thật vào Git):

```powershell
$env:CHAT_MODE="qwen"
$env:QWEN_BASE_URL="https://your-gpu-endpoint.example.com"
$env:QWEN_API_KEY="your-token"
$env:QWEN_MODEL="Qwen/Qwen4-35B-A3B"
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
```
