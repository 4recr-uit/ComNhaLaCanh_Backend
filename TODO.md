# TODO backend Go · Tài khoản và đồng bộ dữ liệu

**Mục tiêu xác thực đầu tiên** đã được triển khai: email/password và Google dùng chung session; người dùng đã xác nhận đăng ký/đăng nhập email và đăng nhập Google thành công trên Android production. Migration 000004 đã chạy trên server.

[TODO Android](https://github.com/4recr-uit/ComNhaLaCanh/blob/main/TODO.md) dùng cùng thứ tự triển khai. Hợp đồng email/password và Google đã chốt trong [OpenAPI](openapi.yaml). Android đã nối cả hai luồng vào SessionManager và người dùng đã kiểm thử thành công trên server production.

**Trạng thái triển khai 20/12/2026:** Backend CI/CD trên `main` thành công; migrations auth 000003–000004 và API mới đã deploy. Production health/readiness trả 200, Google challenge trả 200/no-store; người dùng xác nhận cả email và Google sign-in trên app Android.

## P0 · Đăng ký, đăng nhập và quản lý phiên

- [x] **BE-01 · Hợp đồng API.** Đã chốt đăng ký/đăng nhập email, Google challenge/login, refresh/logout/me. Đăng ký email tạo tài khoản ngay, `emailVerified=false`; email đã được dùng trả 409, không tự liên kết provider.
- [x] **BE-02 · PostgreSQL/AuthStore.** Migration 000004 cho phép tài khoản email chưa xác minh; `CreateEmailUser` lưu user và Argon2id credential trong một transaction. Giữ nguyên migration 1–3 và lịch sử checksum; email chuẩn hóa có UNIQUE.
- [x] **BE-03 · Đăng ký email.** Kiểm tra tên/email/mật khẩu, băm Argon2id, tạo user và phiên trong một transaction. Không gửi email xác nhận; conflict không liên kết provider.
- [x] **BE-04 · Đăng nhập email.** Xác minh mật khẩu; email không tồn tại và sai mật khẩu cùng trả 401. Giữ Bearer `/v1/me` và API nấu ăn công khai.
- [x] **BE-05 · Phiên chung.** Email và Google dùng chung refresh rotation, reuse detection, logout và access validation; giữ giới hạn 10 phiên/user.
- [ ] **BE-06 · Vận hành.** Rate limit 10 yêu cầu/phút theo cặp peer IP/email đã chuẩn hóa, bucket auth theo socket peer và bucket `/v1/me` theo hash Bearer token đã triển khai, có test và đang chạy production. Còn rà soát limiter phân tán và proxy tin cậy nếu scale nhiều API instance; hiện limiter lưu trong bộ nhớ từng instance. Không cần mail sender hay OTP secret.

**Nghiệm thu P0** — Chạy `go test ./...` và `go vet ./...`. Trên PostgreSQL thử nghiệm, kiểm tra email register → login → `/v1/me` → refresh → logout; kiểm tra tài khoản A không đọc hồ sơ B và email trùng không liên kết Google. Chạy lại tìm món/gợi ý khách và Google login.

## P1 · Khôi phục tài khoản và mở rộng xác thực

- [ ] **BE-07 · Quên mật khẩu.** Đặc tả và triển khai `POST /v1/auth/forgot-password` và `POST /v1/auth/reset-password`. Trả cùng thông báo cho email có và chưa có tài khoản. Gửi liên kết có thời hạn qua dịch vụ email, kiểm thử mã hết hạn và mã đã dùng, thu hồi phiên cũ khi đổi mật khẩu.
- [x] **BE-08 · Google.** Đã có challenge/nonce dùng một lần, xác minh ID token phía server, định danh theo Google `sub` và session store dùng chung. Email trùng tài khoản khác provider trả conflict, không tự liên kết.

## P2 · Đồng bộ dữ liệu cá nhân

- [ ] **BE-09 · Hợp đồng đồng bộ.** Chốt cùng Android cách đọc, cập nhật và xử lý xung đột cho `/v1/me/pantry`, `/v1/me/favorites` và `/v1/me/preferences`. Quy định phiên bản dữ liệu, cách biểu diễn thao tác xóa và phân biệt lượng chưa biết với số 0.
- [ ] **BE-10 · Lưu trữ theo tài khoản.** Tạo migration riêng và kiểm tra quyền sở hữu trên từng truy vấn. Giữ nguyên ID nguyên liệu, đơn vị và nhãn khẩu vị đang dùng trong gợi ý.
- [ ] **BE-11 · Nhập dữ liệu khách.** Hỗ trợ gửi lại yêu cầu sau mất mạng mà không cộng đôi số lượng hoặc lưu trùng món. Trả kết quả theo mục để Android giữ lại mục chưa đồng bộ. Kiểm thử hai tài khoản và hai thiết bị cập nhật cùng lúc.

## Việc còn lại từ đợt tích hợp API nấu ăn

- [x] **BE-12 · Cô lập kiểm thử Docker.** Hai script đặt DSN test tường minh, kiểm tra cấu hình Compose đã resolve cho `migrate` và `import` trước khi ghi DB; Docker E2E thêm register → login → `/me` → refresh → logout.
- [ ] **BE-13 · Bếp AI.** Khi chủ máy bật lại Qwen, đối chiếu model thực tế với `QWEN_MODEL` rồi kiểm thử `POST /v1/chat` và `turnId`. Khi AI tắt, kiểm thử lỗi 503 bằng mock và xác nhận các API khác vẫn hoạt động.
