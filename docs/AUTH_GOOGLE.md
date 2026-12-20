# Đăng nhập Google và phiên ứng dụng

## Phạm vi

Google login và email/password hiện cùng dùng API phiên. Đăng ký email không gửi thư xác nhận
hay OTP; emailVerified=false. Không dùng Firebase.
Migrations 1–3 giữ nguyên checksum; migration 4 cho phép user email chưa xác minh. Migration 3 thêm `auth_identities` và
`google_login_challenges`, tái sử dụng users/auth_sessions/auth_tokens.

## Luồng và contract

1. Android gọi `POST /v1/auth/google/challenge` (không body): nhận
   `{challengeId, nonce, expiresIn: 300}`. DB chỉ lưu hash nonce.
2. Credential Manager `GetSignInWithGoogleOption` nhận Web Client ID và nonce.
3. Android gọi `POST /v1/auth/google` với `{idToken, challengeId}`.
4. Go dùng `google.golang.org/api/idtoken` kiểm tra chữ ký và audience bằng bộ nhớ
   đệm khóa Google; kiểm tra issuer, expiry, issued-at, subject, email_verified và nonce.
   Challenge còn hạn được tiêu thụ trong cùng transaction tạo tài khoản/phiên.
5. Response là `LoginResponse` trong OpenAPI: user, tokenType Bearer, accessToken,
   expiresIn, refreshToken, refreshExpiresAt. ID token Google không dùng để gọi API ứng dụng.
6. `GET /v1/me` nhận `Authorization: Bearer <accessToken>`.
7. `POST /v1/auth/refresh` nhận `{refreshToken}` và trả `TokenResponse`.
8. `POST /v1/auth/logout` nhận `{refreshToken}`, trả 204 kể cả phiên đã thu hồi.

Auth responses, kể cả lỗi/rate limit, có `Cache-Control: no-store`. JSON request
giới hạn 20 KiB, ID token tối đa 16 KiB; từ chối trường không biết và nhiều JSON nối tiếp.
Không log token, body, email, credential hay lỗi raw từ Google.

## Tài khoản và phiên

- Khóa tài khoản ngoài là `(google, sub)`, không phải email. Email trùng một user khác
  trả 409, tuyệt đối không auto-link. Email/tên hồ sơ lưu ở lần đầu tạo; đổi email Google
  không tạo user mới. Chưa có màn cập nhật profile/liên kết tài khoản.
- Google phải trả email_verified=true. Có tên dự phòng nếu Google thiếu tên hợp lệ.
- Tài khoản tạo bằng email/password có `emailVerified=false`; không gửi email xác nhận.
  Email/password và Google dùng chung API phiên. Email trùng tài khoản thuộc provider khác
  trả 409; không tự ghép. Liên kết provider cần một luồng đã xác thực riêng.
- Access token 15 phút; phiên/refresh hết hạn tuyệt đối sau 30 ngày. Token opaque
  ngẫu nhiên 32 byte, base64url; DB chỉ lưu SHA-256 token.
- Refresh tuần tự bằng row lock, xoay cả access/refresh; dùng lại refresh đã tiêu thụ
  thu hồi toàn bộ phiên. Access cũ còn dùng được đến TTL hoặc đến khi phiên bị thu hồi.
- Tối đa 10 phiên hoạt động/user; đăng nhập mới thu hồi phiên cũ nhất khi vượt giới hạn.
- User disabled bị chặn login, refresh và me. Logout thu hồi access lẫn refresh của phiên đó.
- Google login đồng thời cùng sub được serialize trong PostgreSQL, không tạo user trùng.
- Challenge hết hạn được dọn khi tạo challenge; phiên hết hạn được dọn khi user đăng nhập lại.
- Auth có bucket 60 request/phút/socket peer trong mỗi API instance. Sau reverse proxy
  đây là giới hạn dùng chung; không tin X-Forwarded-For cho bucket auth. Khi tăng quy mô,
  thêm giới hạn per-client tại proxy và cấu hình trusted proxy trước khi tăng ngưỡng.

## Android

- `BuildConfig.GOOGLE_WEB_CLIENT_ID` làm serverClientId; SDK Credential Manager stable
  1.6.0, googleid 1.2.0 tương thích Kotlin hiện tại (1.2.1 yêu cầu metadata Kotlin mới hơn).
- `SessionManager` serialize login/refresh/logout, không retry POST auth. Lưu dấu
  refresh-pending trước request; mất response/crash giữa rotation yêu cầu đăng nhập lại,
  tránh replay token cũ. Mất mạng khi `/me` vẫn giữ hồ sơ cache của phiên chưa hết hạn.
- `SecureSessionStore` dùng AES-GCM/Android Keystore + AtomicFile trong noBackupFilesDir.
  Ciphertext gắn với API origin + Web Client ID. Không ghi token vào Bundle/log/backup.
- Logout xóa phiên local trước khi gọi Go, sau đó clearCredentialState. Nếu offline,
  UI nói rõ server chưa xác nhận thu hồi; phiên server vẫn có thể còn đến khi hết hạn.
- Khôi phục phiên lúc mở app; kiểm tra hồ sơ khi quay lại foreground và mỗi phút khi app đang foreground.
- Tủ lạnh/sổ tay/khẩu vị, cache và ViewModels tách theo user ID/guest. Không tự nhập
  dữ liệu khách vào tài khoản, không đồng bộ dữ liệu bếp lên server trong thay đổi này.
- Catalog/chat hiện vẫn là API khách; protected API hiện tại là `/v1/me`.

## Triển khai

1. Cấu hình hai Android OAuth clients (debug/release SHA-1) và Web client trong cùng project.
2. Android dùng `GOOGLE_WEB_CLIENT_ID` trong gradle.properties; backend đặt cùng giá trị
   trong `.env.production`. Không cần Client secret/service account/SMTP.
3. Cập nhật dòng truyền GOOGLE_WEB_CLIENT_ID trong Compose trên server. CD chỉ triển khai
   image, dùng Compose/env có sẵn; không tự sao chép các file cấu hình này.
4. Chạy migration 3 trước API mới bằng quy trình deploy hiện có. Không sửa SQL 1–2
   và không chạy down migration trên production để rollback API (down sẽ mất liên kết Google).
5. Cho container outbound HTTPS tới Google để lấy khóa xác minh; đồng hồ server phải đúng.
6. Probe `/healthz`, `/readyz`, POST `/v1/auth/google/challenge` (200/no-store).
7. Cài APK đã ký đúng client: đăng nhập Google thật, đóng/mở app, kiểm tra Profile,
   logout rồi thử tài khoản khác. Google consent/project audience cần phù hợp người dùng thử.

## Kiểm thử

CI Go chạy unit + PostgreSQL integration với `go test -race -count=1 ./...`:
claim validation, nonce hết hạn/replay, identity/email collision, concurrent login/refresh,
rotation/reuse revocation, logout, disabled user và HTTP lifecycle. External Google exchange
được fake trong integration test; runtime dùng verifier thật, không có chế độ bypass.

Contract JSON Google được mirror sang Android, kiểm tra bằng
`python scripts/validate_auth_contract.py --android ../ComNhaLaCanh`.
Android unit tests kiểm tra wire contract và SessionManager (restore, concurrency, offline,
cancel, crash marker, persistence failure). Instrumentation tests kiểm tra Google-only UI,
Keystore persistence/corruption và tách dữ liệu giữa tài khoản.

Test tự động không đăng nhập tài khoản Google thật hoặc chứng minh cấu hình production đã deploy.
