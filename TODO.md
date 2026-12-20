# TODO backend Go · Tài khoản và đồng bộ dữ liệu

**Mục tiêu đầu tiên** là để người dùng đăng ký bằng email, đăng nhập lại và xem đúng hồ sơ của mình. Khách vẫn có thể tìm món và dùng tủ lạnh khi máy AI tắt.

[TODO Android](https://github.com/4recr-uit/ComNhaLaCanh/blob/feat/auth/TODO.md) dùng cùng thứ tự triển khai. Hợp đồng email đã chốt trong [OpenAPI](openapi.yaml) và [kế hoạch](docs/AUTH_EMAIL_PLAN.md). Đã triển khai 7 handler auth trong [router](internal/httpapi/server.go) (bật khi `AUTH_ENABLED=true` và có PostgreSQL/SMTP). Còn chờ kiểm thử tích hợp PostgreSQL thật (`TEST_DATABASE_URL`) và E2E với ứng dụng Android.

## P0 · Đăng ký, đăng nhập và quản lý phiên

- [x] **BE-01 · Hợp đồng API.** Đã chốt register/verify-email/resend-verification/login/refresh/logout/me trong OpenAPI và fixture. Tạo tài khoản sau xác minh email; xác minh xong quay về đăng nhập. Phản hồi đăng ký dùng cùng dạng cho email đã tồn tại.
- [x] **BE-02 · PostgreSQL.** Migration 2, AuthStore và kiểm thử PostgreSQL đã có. CLI và test dùng chung engine checksum; có chuyển đổi tường minh từ lịch sử Docker version/dirty.
- [ ] **BE-03 · Đăng ký.** Đã triển khai `internal/mail`, challenge OTP HMAC, blocklist cục bộ, verify/resend và unit test. Còn cần chạy `TestPostgresAuthLifecycleAndConcurrency` trên PostgreSQL 16 thật và test gửi qua Mailpit.
- [ ] **BE-04 · Đăng nhập và hồ sơ.** Đã triển khai Argon2id timing equalization, opaque token 32 byte, middleware `/v1/me`, giữ nguyên luồng khách. Còn cần kiểm chứng HTTP thật trên PostgreSQL 16.
- [ ] **BE-05 · Làm mới và đăng xuất.** Đã triển khai quay vòng token trong transaction, phát hiện tái sử dụng thu hồi cả phiên và logout idempotent 204. Còn cần kiểm chứng concurrent refresh trên PostgreSQL 16 thật.
- [ ] **BE-06 · Vận hành.** Đã cấu hình `AUTH_ENABLED`, `AUTH_OTP_HMAC_SECRET`, SMTP, TTL, `TRUSTED_PROXIES`, rate limit riêng và cleanup định kỳ trong `cmd/api/main.go`, `.env.example`, `docker-compose.yml`. Còn cần rà soát chạy thật với Docker/Mailpit và cập nhật quy trình staging.

**Nghiệm thu P0** — Chạy `go test ./...` và `go vet ./...`. Trên PostgreSQL thử nghiệm, kiểm tra đăng ký → đọc hồ sơ → làm mới phiên → đăng xuất → từ chối refresh token cũ. Kiểm tra tài khoản A không đọc được hồ sơ B. Chạy lại tìm món và gợi ý ở chế độ khách khi Qwen tắt.

## P1 · Khôi phục tài khoản và đăng nhập Google

- [ ] **BE-07 · Quên mật khẩu.** Đặc tả và triển khai `POST /v1/auth/forgot-password` và `POST /v1/auth/reset-password`. Trả cùng thông báo cho email có và chưa có tài khoản. Gửi liên kết có thời hạn qua dịch vụ email, kiểm thử mã hết hạn và mã đã dùng, thu hồi phiên cũ khi đổi mật khẩu.
- [ ] **BE-08 · Google.** Đặc tả `POST /v1/auth/google`. Xác minh ID token phía server, liên kết bằng định danh Google và thống nhất cách xử lý khi email trùng tài khoản hiện hữu. Kiểm thử token sai ứng dụng và thao tác hủy.

## P2 · Đồng bộ dữ liệu cá nhân

- [ ] **BE-09 · Hợp đồng đồng bộ.** Chốt cùng Android cách đọc, cập nhật và xử lý xung đột cho `/v1/me/pantry`, `/v1/me/favorites` và `/v1/me/preferences`. Quy định phiên bản dữ liệu, cách biểu diễn thao tác xóa và phân biệt lượng chưa biết với số 0.
- [ ] **BE-10 · Lưu trữ theo tài khoản.** Tạo migration riêng và kiểm tra quyền sở hữu trên từng truy vấn. Giữ nguyên ID nguyên liệu, đơn vị và nhãn khẩu vị đang dùng trong gợi ý.
- [ ] **BE-11 · Nhập dữ liệu khách.** Hỗ trợ gửi lại yêu cầu sau mất mạng mà không cộng đôi số lượng hoặc lưu trùng món. Trả kết quả theo mục để Android giữ lại mục chưa đồng bộ. Kiểm thử hai tài khoản và hai thiết bị cập nhật cùng lúc.

## Việc còn lại từ đợt tích hợp API nấu ăn

- [ ] **BE-12 · Cô lập kiểm thử Docker.** Trong hai script `scripts/verify-docker-e2e.*`, cố định đích DB thử nghiệm và kiểm tra đích trước khi chạy migration hoặc import. Dùng URL giả để kiểm tra trường hợp shell hoặc `.env` đã có `DATABASE_URL`.
- [ ] **BE-13 · Bếp AI.** Khi chủ máy bật lại Qwen, đối chiếu model thực tế với `QWEN_MODEL` rồi kiểm thử `POST /v1/chat` và `turnId`. Khi AI tắt, kiểm thử lỗi 503 bằng mock và xác nhận các API khác vẫn hoạt động.
