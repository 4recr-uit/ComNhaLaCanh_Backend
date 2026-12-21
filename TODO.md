# TODO backend Go · Tài khoản và đồng bộ dữ liệu

**Cập nhật 21/12/2026:** đã triển khai Sổ tay ở working tree dựa trên backend `adf33b0` và Android `ac6c783`: API theo account, migration 000006, revision và receipt chống gửi lại. Khôi phục mật khẩu cũng đã có. Tiếp theo là phát hành/nghiệm thu Sổ tay, rồi mở rộng khẩu vị/Tủ lạnh và BE-11. Xem [tiến độ và kiểm chứng](https://github.com/4recr-uit/ComNhaLaCanh/blob/main/PROGRESS.md). Chưa truy vấn CI/CD hoặc deploy production trong lượt này.

**Mục tiêu xác thực đầu tiên** đã được triển khai: email/password và Google dùng chung session; người dùng đã xác nhận đăng ký/đăng nhập email và đăng nhập Google thành công trên Android production. Migration 000004 đã chạy trên server.

[TODO Android](https://github.com/4recr-uit/ComNhaLaCanh/blob/main/TODO.md) dùng cùng thứ tự triển khai. Hợp đồng email/password và Google đã chốt trong [OpenAPI](openapi.yaml). Android đã nối cả hai luồng vào SessionManager và người dùng đã kiểm thử thành công trên server production.

**Trạng thái triển khai 20/12/2026:** Backend CI/CD trên `main` thành công; migrations auth 000003–000004 và API mới đã deploy. Production health/readiness trả 200, Google challenge trả 200/no-store; người dùng xác nhận cả email và Google sign-in trên app Android.

## P0 · Đăng ký, đăng nhập và quản lý phiên

- [x] **BE-01 · Hợp đồng API.** Đã chốt đăng ký/đăng nhập email, Google challenge/login, refresh/logout/me. Đăng ký email tạo tài khoản ngay, `emailVerified=false`; email đã được dùng trả 409, không tự liên kết provider.
- [x] **BE-02 · PostgreSQL/AuthStore.** Migration 000004 cho phép tài khoản email chưa xác minh; `CreateEmailUser` lưu user và Argon2id credential trong một transaction. Giữ nguyên migration 1–3 và lịch sử checksum; email chuẩn hóa có UNIQUE.
- [x] **BE-03 · Đăng ký email.** Kiểm tra tên/email/mật khẩu, băm Argon2id, tạo user và phiên trong một transaction. Không gửi email xác nhận; conflict không liên kết provider.
- [x] **BE-04 · Đăng nhập email.** Xác minh mật khẩu; email không tồn tại và sai mật khẩu cùng trả 401. Giữ Bearer `/v1/me` và API nấu ăn công khai.
- [x] **BE-05 · Phiên chung.** Email và Google dùng chung refresh rotation, reuse detection, logout và access validation; giữ giới hạn 10 phiên/user.
- [ ] **BE-06 · Vận hành.** Rate limit 10 yêu cầu/phút theo cặp peer IP/email đã chuẩn hóa, bucket auth theo socket peer và bucket `/v1/me` theo hash Bearer token đã triển khai, có test và đã được ghi nhận chạy production ở đợt trước. Còn rà soát limiter phân tán và proxy tin cậy nếu scale nhiều API instance; hiện limiter lưu trong bộ nhớ từng instance. Đăng ký/đăng nhập không cần gửi email; khôi phục mật khẩu BE-07 dùng Resend riêng.

**Nghiệm thu P0** — Chạy `go test ./...` và `go vet ./...`. Trên PostgreSQL thử nghiệm, kiểm tra email register → login → `/v1/me` → refresh → logout; kiểm tra tài khoản A không đọc hồ sơ B và email trùng không liên kết Google. Chạy lại tìm món/gợi ý khách và Google login.

## P1 · Khôi phục tài khoản và mở rộng xác thực

- [x] **BE-07 · Quên mật khẩu.** Đã có `POST /v1/auth/forgot-password`, `POST /v1/auth/reset-password`, migration `000005_password_reset`, hàng đợi/worker gửi thư Resend và liên kết 30 phút. Forgot-password trả 204 khi nhận yêu cầu hợp lệ, không trả trạng thái tồn tại tài khoản. Có test endpoint/rate limit, token hết hạn/đã dùng, thu hồi phiên cũ và luồng HTTP/PostgreSQL. Triển khai xong trong mã nguồn; chưa xác minh lại gửi thư/mở App Link/đổi mật khẩu trên production trong lần rà soát này.
- [x] **BE-08 · Google.** Đã có challenge/nonce dùng một lần, xác minh ID token phía server, định danh theo Google `sub` và session store dùng chung. Email trùng tài khoản khác provider trả conflict, không tự liên kết.

## P2 · Đồng bộ dữ liệu cá nhân

- [ ] **BE-09 · Hợp đồng đồng bộ.** Sổ tay đã chốt `GET/POST /v1/me/favorites`, snapshot/revision, UUID, bỏ lưu, xung đột và thử lại. Còn `/v1/me/pantry` và `/v1/me/preferences`, gồm biểu diễn lượng chưa biết khác số 0.
- [ ] **BE-10 · Lưu trữ theo tài khoản.** Sổ tay đã có migration 000006 và kiểm tra quyền sở hữu theo session trên từng truy vấn. Còn schema/API cho Tủ lạnh và khẩu vị; giữ nguyên ID nguyên liệu, đơn vị và nhãn khẩu vị đang dùng trong gợi ý.
- [ ] **BE-11 · Nhập dữ liệu khách.** Hỗ trợ gửi lại yêu cầu sau mất mạng mà không cộng đôi số lượng hoặc lưu trùng món. Trả kết quả theo mục để Android giữ lại mục chưa đồng bộ. Kiểm thử hai tài khoản và hai thiết bị cập nhật cùng lúc.

**Bản đầu Sổ tay đã triển khai:** API `/v1/me/favorites` lấy user từ session; snapshot đầy đủ, `saved=false` để bỏ lưu. Request cũ trả 409/current và không tiêu thụ UUID. Transaction ghi thao tác/revision/receipt cùng lúc; receipt gửi lại trả snapshot hiện tại, không phục hồi món đã xóa. Android giữ outbox bền theo account và không tự nhập dữ liệu khách. Hợp đồng ở [OpenAPI](openapi.yaml), fixture dùng chung ở [contracts](contracts/README.md).

- [x] **BE-NB-01 · PostgreSQL.** Migration 000006, khóa ghi theo user, snapshot nhất quán và receipt bền; không có FK tới catalog để giữ món tạm không khả dụng. Giới hạn 5000 bookmark đang lưu.
- [x] **BE-NB-02 · API và kiểm thử.** Required `saved`/`baseRevision` phân biệt false/0 với thiếu/null; không nhận user ID từ body. Có test HTTP/PostgreSQL, gửi lại sau xóa, hai tài khoản, request cạnh tranh, quota/phục hồi, session bị thu hồi và migration/rollback.
- [ ] **BE-NB-03 · Phát hành.** Deploy backend và chạy migration 000006 trước bản Android mới; nghiệm thu bằng tài khoản thử nghiệm trên production. Không có thay đổi production trong lượt này.

## Việc còn lại từ đợt tích hợp API nấu ăn

- [x] **BE-12 · Cô lập kiểm thử Docker.** Hai script đặt DSN test tường minh, kiểm tra cấu hình Compose đã resolve cho `migrate` và `import` trước khi ghi DB; Docker E2E thêm register → login → `/me` → refresh → logout.
- [ ] **BE-13 · Bếp AI.** Khi chủ máy bật lại Qwen, đối chiếu model thực tế với `QWEN_MODEL` rồi kiểm thử `POST /v1/chat` và `turnId`. Khi AI tắt, kiểm thử lỗi 503 bằng mock và xác nhận các API khác vẫn hoạt động.

## Kiểm chứng ngày 21/12/2026

**Bổ sung Sổ tay offline (chưa commit/deploy):**

- [x] **BE-OFF-01 · Metadata.** Recipe detail thêm `offlineScaling` tùy chọn: version 1, số phần gốc, lượng gốc theo ID dòng và dinh dưỡng chưa làm tròn. Không thêm migration hoặc đổi API bookmark; schema vẫn 000006.
- [x] **BE-OFF-02 · Đồng nhất kết quả.** Tính dinh dưỡng từ cùng một basis cho các khẩu phần, làm tròn ở đầu ra; giữ trạng thái partial/insufficient, lượng chưa biết và nguồn dữ liệu. Có fixture 10 công thức × 7 khẩu phần, gồm ca lượng lẻ, được Go/Android kiểm chứng.
- [x] **BE-OFF-03 · Kiểm tra.** Go race test với PostgreSQL, vet/build, Docker E2E/smoke và OpenAPI/fixture đã qua. Smoke test kiểm tra metadata có lượng gốc, không chỉ lượng đã scale cho request hiện tại.
- [ ] **BE-OFF-04 · Phát hành.** Triển khai API mới trước để Android tải basis chính xác; client cũ bỏ qua trường bổ sung, Android mới hỗ trợ server cũ với cảnh báo làm tròn. Chưa thực hiện production trong lượt này.

- `go test -race -count=1 ./...`, `go vet ./...`, `go build ./cmd/...` qua. `TEST_DATABASE_URL` trỏ đến PostgreSQL 16 Docker biệt lập; test tích hợp DB không bị bỏ qua và lượt race test không dùng cache.
- `.venv-contract/Scripts/python.exe scripts/validate_auth_contract.py --android ../ComNhaLaCanh`: OpenAPI hợp lệ, **9 auth + 6 notebook + 70 offline cases** hợp lệ, fixture Android/backend khớp.
- `scripts/verify-docker-e2e.ps1` qua: image Linux mới, migrations 1–6/idempotency, import, API nấu ăn/chat, auth và Sổ tay qua hai session/gửi lại sau xóa. Đã thêm ca Sổ tay vào script Linux và kiểm tra cú pháp shell.
- Android đợt offline có **142/142 unit test** và **68/68 instrumentation qua**, không lỗi/bỏ qua, lint 0 lỗi/30 cảnh báo, build debug/release thành công. Gồm 4 ca offline mới và backend/PostgreSQL thật; chi tiết ở [PROGRESS.md](https://github.com/4recr-uit/ComNhaLaCanh/blob/main/PROGRESS.md).
- Migration mới nhất trong mã nguồn là **000006**. Trạng thái deploy migration 000004/sign-in production ở đầu tài liệu là ghi nhận đợt trước, không xác nhận migration 000005–000006 đã chạy trên production.
