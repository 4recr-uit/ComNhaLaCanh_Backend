# Kế hoạch xác thực email — Go backend và Android

> Kế hoạch OTP bên dưới là tài liệu lịch sử và đã được thay thế. Phạm vi hiện tại giữ đăng nhập
> Google, đồng thời bổ sung đăng ký/đăng nhập email và mật khẩu, không gửi email xác nhận.
> Mốc 1 (contract), mốc 2 (migration/AuthStore) và handler backend mốc 3 đã hoàn tất.
> Android UI và ghép luồng vào app thuộc các mốc tiếp theo. Xem [AUTH_GOOGLE.md](AUTH_GOOGLE.md)
> về Google login và phiên dùng chung hiện có.

Ngày lập kế hoạch ban đầu: 18/12/2026. Phần còn lại dưới đây mô tả thiết kế email/OTP cũ.

## 1. Mục tiêu và phạm vi

Triển khai xác thực do backend Go quản lý. Kết quả của giai đoạn 1 là người dùng có thể đăng ký, xác minh email, đăng nhập, mở lại app với phiên hợp lệ, xem hồ sơ cơ bản và đăng xuất.

Bao gồm:
- Đăng ký bằng họ tên, email, mật khẩu; xác nhận mật khẩu chỉ ở Android.
- Xác minh email bằng mã 6 chữ số, gửi lại mã và xử lý hết hạn.
- Đăng nhập bằng email/mật khẩu; access token, refresh token, thu hồi phiên.
- API hồ sơ hiện tại, trạng thái tài khoản và cách ly dữ liệu cục bộ theo người dùng.
- Kiểm thử PostgreSQL thật, HTTP contract, Android và luồng xuyên suốt.

Mốc tiếp theo: quên/đặt lại mật khẩu, đổi mật khẩu, Google và liên kết tài khoản, đồng bộ tủ lạnh/bookmark/khẩu vị. Bổ sung phục hồi mật khẩu trước khi phát hành rộng rãi. Trong giai đoạn 1, các nút Google/quên mật khẩu chưa hoạt động phải được ẩn hoặc ghi rõ chưa hỗ trợ; bỏ thông báo preview có thể bị hiểu là đã thực hiện thành công.

Giữ chế độ khách và các API công thức/gợi ý công khai. Xác thực không tự động biến các chức năng đang chạy offline thành chức năng đồng bộ server.

## 2. Hiện trạng ban đầu trước mốc 1–2

Android:
- AuthScreen.kt có form và validation, nhưng submit chỉ mở thông báo preview.
- AuthValidation.kt hiện yêu cầu mật khẩu đăng ký tối thiểu 8 ký tự.
- AppRoot.kt dùng showAuth/explored; chưa có nguồn trạng thái phiên chung.
- MainActivity.kt mở duy nhất SharedPreferences guest_kitchen.
- Chưa có HTTP client, repository, auth ViewModel hoặc quyền INTERNET.
- HomeRecipe và dữ liệu công thức vẫn cục bộ; không cần chuyển toàn bộ catalog sang API trong công việc này.

Backend:
- Có net/http router, envelope lỗi, PostgreSQL pool và catalog Store.
- Chưa có bảng tài khoản, credential, phiên hoặc auth middleware.
- Docker Compose chỉ tự chạy migration khởi tạo khi tạo volume DB mới. Cần quy trình chạy migration tăng dần cho database đã tồn tại.
- Rate limiter hiện tin trực tiếp X-Forwarded-For; cần trusted proxy trước khi dùng cho auth.

## 3. Quyết định thiết kế đề xuất

### 3.1 Email, tên và mật khẩu

- Email: trim khoảng trắng ngoài; MVP hỗ trợ địa chỉ ASCII; lưu cả email hiển thị và email_normalized lowercase với UNIQUE tại DB. Không bỏ dấu chấm hoặc phần +tag, không áp dụng quy tắc riêng của Gmail. Đây là chính sách định danh của ứng dụng.
- Họ tên: trim, 1–100 Unicode code point, không chứa ký tự điều khiển.
- Mật khẩu đăng ký: 15–128 Unicode code point, chấp nhận khoảng trắng và Unicode; không trim, lowercase hay âm thầm cắt ngắn. Không bắt buộc mẫu chữ hoa/số/ký tự đặc biệt. Kiểm tra danh sách mật khẩu phổ biến trên server bằng dữ liệu cục bộ.
- Android và Go dùng cùng cách đếm code point; Kotlin String.length không tương đương Go utf8.RuneCountInString.
- Đăng nhập chỉ kiểm tra dữ liệu bắt buộc và giới hạn đầu vào; không áp lại chính sách tạo mật khẩu để từ chối credential cũ.
- Backend luôn là nơi quyết định validation cuối cùng.
- Băm mật khẩu bằng Argon2id, salt ngẫu nhiên riêng, lưu chuỗi chứa thuật toán/tham số/salt/hash. Điểm khởi đầu m=19 MiB, t=2, p=1; benchmark trên máy chạy thật và điều chỉnh. Giới hạn số phép hash đồng thời để tránh cạn bộ nhớ.
- Không lưu mật khẩu, mã xác minh hoặc token vào log. Không đưa mật khẩu/OTP vào SavedStateHandle hoặc rememberSaveable.

Nguồn tham khảo: [OWASP Authentication](https://cheatsheetseries.owasp.org/cheatsheets/Authentication_Cheat_Sheet.html), [OWASP Password Storage](https://cheatsheetseries.owasp.org/cheatsheets/Password_Storage_Cheat_Sheet.html).

### 3.2 Xác minh email

- Dùng mã 6 chữ số để không cần triển khai deep link/domain ngay ở mốc đầu.
- Mã có hiệu lực 10 phút; tối đa 5 lần thử cho một lượt đăng ký; gửi lại sau ít nhất 60 giây. Các giá trị này là mặc định dự án, có cấu hình.
- Gửi lại sinh mã mới, vô hiệu mã cũ; không reset giới hạn thử sai để vượt khóa. Một lượt đăng ký có thời hạn tuyệt đối và giới hạn gửi lại.
- Lưu HMAC của mã kèm registrationId bằng secret riêng trên server; mã ngắn không được chỉ băm SHA-256 không có khóa. Secret ở cấu hình triển khai, không trong Git.
- Lượt đăng ký giữ tên/email/password hash tạm; chỉ tạo users và email_credentials sau khi xác minh thành công.
- Mã gắn với đúng lượt đăng ký và bộ credential của lượt đó. Không dùng việc xác minh email để kích hoạt mật khẩu mà một lượt đăng ký khác đã cung cấp.
- Một transaction khóa lượt đăng ký, kiểm tra mã/thời hạn/số lần thử, tạo tài khoản và đánh dấu đã dùng. UNIQUE email xử lý cả trường hợp hai yêu cầu đồng thời.
- Không ghi đè tài khoản đã tồn tại. Đăng ký lại email đã dùng có response công khai cùng dạng; email có thể hướng dẫn chủ hộp thư đăng nhập. Không trả mã lỗi riêng làm lộ tồn tại tài khoản.
- Verify thành công đưa Android về đăng nhập với email điền sẵn; chưa tự cấp phiên. Nếu response verify bị mất, trả thành công khi retry đúng lượt/mã đã hoàn tất trong TTL; không tạo tài khoản thứ hai.
- Dọn lượt đăng ký hết hạn, password hash tạm và dữ liệu xác minh theo thời hạn đã định.

### 3.3 Phiên đăng nhập

- Giai đoạn này dùng opaque access token và opaque refresh token: chuỗi ngẫu nhiên 256 bit, server chỉ lưu SHA-256 hash. Không cần dữ liệu người dùng nằm trong token.
- Access token TTL 15 phút; phiên/refresh token hết hạn tuyệt đối sau 30 ngày từ đăng nhập. Refresh không kéo dài mốc tuyệt đối này.
- Mỗi lần đăng nhập tạo một phiên riêng. Refresh quay vòng token trong transaction; lưu dấu token đã dùng để phát hiện tái sử dụng, thu hồi cả phiên khi phát hiện.
- Giữ các access token đã cấp còn hiệu lực đến TTL, nhưng mọi request kiểm tra session chưa bị thu hồi và user vẫn active. Logout vì thế vô hiệu ngay cả access token chưa hết hạn.
- Refresh token mới chỉ trả một lần. Nếu response refresh bị mất sau khi server đã commit, client có thể phải đăng nhập lại; không tự retry refresh vô hạn. Đây là giới hạn được chấp nhận của mốc đầu, cần test và thông báo rõ.
- Logout nhận refresh token, thu hồi phiên tương ứng, trả 204 kể cả khi token đã vô hiệu. Không yêu cầu access token còn hạn để đăng xuất.
- GET /v1/me dùng Authorization: Bearer <accessToken>; response không có hash, refresh token hay thông tin nội bộ.
- Lỗi mạng/5xx không chứng minh phiên vô hiệu: không xóa phiên chỉ vì mất mạng.
- 401 của refresh hoặc session revoked yêu cầu đăng nhập lại. 403 tài khoản bị khóa dừng thao tác có xác thực và đưa về trạng thái tài khoản không khả dụng.
- Auth responses dùng Cache-Control: no-store. HTTPS cho môi trường ngoài máy phát triển.

Tham khảo: [OWASP Session Management](https://cheatsheetseries.owasp.org/cheatsheets/Session_Management_Cheat_Sheet.html). TTL và lựa chọn opaque token là quyết định thiết kế của dự án.

## 4. Thiết kế database

Migration dự kiến: 000002_email_auth.up.sql và .down.sql; bổ sung lệnh migrate dùng được với volume đang có. Down migration chỉ dùng có chủ đích trên dữ liệu phát triển.

| Bảng | Cột/chức năng chính |
|---|---|
| users | id UUID, email, email_normalized UNIQUE, display_name, email_verified_at, status active/disabled, created_at, updated_at |
| email_credentials | user_id PK/FK, password_hash, password_updated_at; cho phép user tương lai chỉ có Google mà không có credential email |
| registration_attempts | id ngẫu nhiên, email_normalized, display_name, pending_password_hash, code_hmac, code_version, code_expires_at, attempt_expires_at, failed_attempts, resend_count, resend_after, completed_at |
| auth_sessions | id, user_id, created_at, expires_at, revoked_at, thông tin thiết bị tối thiểu nếu cần |
| auth_tokens | id, session_id, token_hash UNIQUE, kind access/refresh, expires_at, consumed_at, replaced_by; token cũ giữ đủ lâu để nhận diện reuse |
| auth_rate_limits | khóa băm/HMAC của IP hoặc email theo mục đích, bộ đếm và cửa sổ thời gian; dùng chung giữa các instance |

Ràng buộc: FK, CHECK cho trạng thái/kind, index lookup hash và index expiry để dọn dữ liệu. Không giữ plaintext credential/token. HMAC của OTP và hash token có thuật toán khác nhau vì độ ngẫu nhiên đầu vào khác nhau.

Lưu trữ tài khoản bắt buộc PostgreSQL trong môi trường tích hợp/phát hành. MemoryStore chỉ cho unit test hoặc demo không bật auth; không âm thầm tạo tài khoản trong RAM khi DATABASE_URL thiếu.

## 5. Hợp đồng API

Cập nhật openapi.yaml trước khi viết client. Kế thừa envelope hiện tại: error.code, message, fieldErrors, retryable, requestId.

| Endpoint | Request | Thành công |
|---|---|---|
| POST /v1/auth/register | displayName, email, password | 202: registrationId, expiresIn, resendAfter, thông báo trung tính |
| POST /v1/auth/verify-email | registrationId, code | 200: status=verified; chuyển về đăng nhập |
| POST /v1/auth/resend-verification | registrationId | 202: expiresIn, resendAfter |
| POST /v1/auth/login | email, password | 200: user + token pair + thời hạn |
| POST /v1/auth/refresh | refreshToken | 200: token pair mới + thời hạn |
| POST /v1/auth/logout | refreshToken | 204 |
| GET /v1/me | Bearer access token | 200: id, displayName, email, emailVerified |

Response login dự kiến:

```json
{
  "user": {"id": "uuid", "displayName": "An", "email": "an@example.com", "emailVerified": true},
  "tokenType": "Bearer",
  "accessToken": "opaque-token",
  "expiresIn": 900,
  "refreshToken": "opaque-refresh-token",
  "refreshExpiresAt": "2027-01-17T00:00:00Z"
}
```

Lỗi:
- 400 INVALID_INPUT: fieldErrors cho form; mã xác minh sai/hết hạn có thông báo chung, không tiết lộ tài khoản tồn tại.
- 401 UNAUTHENTICATED: đăng nhập sai dùng cùng thông báo cho email không tồn tại và sai mật khẩu. Thực hiện dummy password hash khi không có user để giảm khác biệt timing.
- 403 FORBIDDEN: tài khoản đã xác thực credential nhưng bị vô hiệu hóa; không tiết lộ trạng thái này cho yêu cầu mật khẩu sai.
- 429 RATE_LIMITED kèm Retry-After: quá số lần thử/gửi mã.
- 503 SERVICE_UNAVAILABLE: DB/mail không khả dụng; retryable=true khi phù hợp.
- Timeout, malformed JSON, body quá lớn, trường thừa và lỗi DB đều có contract test; không trả raw SQL/stack trace.

Mail sender MVP có timeout và giao diện thay thế được. Chỉ báo nhận gửi mã sau khi mail transport chấp nhận; không bảo đảm email đã vào inbox. Khi gửi lỗi, không có tài khoản active được tạo, cho phép người dùng thử lại/gửi lại theo giới hạn. Sau này có thể thêm transactional outbox nếu cần retry nền bền vững.

## 6. Công việc backend

Cấu trúc dự kiến:

```text
internal/auth/
  model.go, policy.go, password.go, tokens.go
  store.go, postgres_store.go
  service.go, registration.go, sessions.go
  *_test.go
internal/mail/
  sender.go, smtp_sender.go
internal/httpapi/
  auth_handlers.go, auth_middleware.go, auth_handlers_test.go
migrations/000002_email_auth.{up,down}.sql
```

- AuthStore riêng với catalog.Store; truyền dependency từ cmd/api/main.go.
- Dùng thư viện crypto Go đã được duy trì cho Argon2id; randomness qua crypto/rand; parse hash có giới hạn tham số, so sánh constant-time.
- Thực hiện transaction cho verify, refresh rotation và revoke; SQL unique constraint là lớp bảo vệ cuối cho email.
- Sửa lấy IP: chỉ đọc forwarded header nếu RemoteAddr là proxy tin cậy. Rate limit riêng cho login/register/resend/verify/refresh, gồm IP và email/challenge; tránh khóa vĩnh viễn theo IP dùng chung.
- Điểm khởi đầu để thử tải: login 5 lỗi/15 phút/email + giới hạn IP; gửi email 3 lần/giờ/email và cooldown 60 giây. Chốt giá trị sau test thực tế; không dùng limiter chung 120 request/phút làm toàn bộ bảo vệ auth.
- Không log request body, Authorization, email thô, OTP, token; log requestId, loại sự kiện, kết quả và userId sau khi đã xác thực khi cần.
- Middleware auth chỉ gắn vào /v1/me và API tài khoản tương lai. Catalog công khai vẫn dùng được ở chế độ khách.
- Thêm cấu hình AUTH_ENABLED, TTL, secret HMAC mã, trusted proxies, SMTP và rate limit vào .env.example với giá trị giả.
- AUTH_ENABLED=true phải kiểm tra DB/schema/config ngay khi khởi động; không fallback sang tài khoản tạm.
- Gửi mail local qua mail catcher; kiểm thử qua fake sender/inbox local, không log mã ra console.
- Thêm cleanup định kỳ cho registration_attempts, token hết hạn, rate-limit buckets; giữ consumed refresh token đến cuối thời hạn phiên để phát hiện reuse.
- Cập nhật README hướng dẫn chạy migration, mail local và thử luồng email.

## 7. Công việc Android

### 7.1 Network và data layer

```text
data/network/ApiClient.kt, ApiError.kt
data/auth/AuthApi.kt, AuthDtos.kt
data/auth/AuthRepository.kt, SessionManager.kt, TokenStore.kt
ui/auth/AuthViewModel.kt, AuthUiState.kt, VerifyEmailScreen.kt
```

- Thêm HTTP client (đề xuất Retrofit + OkHttp), JSON serialization, lifecycle ViewModel/Compose và dependency cần thiết qua version catalog. Chốt phiên bản tương thích khi triển khai.
- Khai báo INTERNET; base URL theo build config. Debug emulator có thể dùng 10.0.2.2; cấu hình cleartext chỉ ở debug và phạm vi cần thiết. Release chỉ HTTPS.
- Map DTO sang domain/UI model; không đưa HTTP response/raw error vào composable.
- AuthRepository cung cấp register/verify/resend/login/refresh/logout/me; không dùng catalog fixture để giả xác thực thành công.
- Một SessionManager làm nguồn trạng thái phiên; dependency injection thủ công qua app container đủ cho phạm vi hiện tại.
- TokenStore giữ refresh token được mã hóa AES-GCM bằng key trong Android Keystore; access token ở RAM. Ciphertext nằm trong app-private storage, loại khỏi backup và device transfer; ghi atomically. Keystore lưu key, không trực tiếp lưu chuỗi token.
- Không lưu mật khẩu vào disk, log, SavedStateHandle hoặc rememberSaveable. Xóa password field sau thành công; khi process chết người dùng nhập lại.
- Khóa Keystore mất/không giải mã được: xóa credential hỏng và yêu cầu đăng nhập lại.

Nguồn: [Android Keystore](https://developer.android.com/privacy-and-security/keystore), [Android architecture recommendations](https://developer.android.com/topic/architecture/recommendations).

### 7.2 State và điều hướng

- Thay showAuth/explored làm nguồn quyết định phiên bằng state rõ ràng: Restoring, Guest, Authenticated, SessionUnavailable; trạng thái form và PendingVerification riêng.
- AuthViewModel expose StateFlow, Compose đọc collectAsStateWithLifecycle; không gọi HTTP trong composable.
- Giữ email/registrationId/thời điểm resend để khôi phục màn nhập mã; không giữ password/OTP qua process death. Khôi phục trạng thái hiển thị mà không tự submit lại.
- Register: validate -> disable submit khi gửi -> verify screen -> nhập mã -> về login với email sẵn và thông báo đã xác minh.
- Login: gửi -> lưu refresh token an toàn -> cập nhật SessionManager -> vào ứng dụng và xóa form khỏi back stack. Nếu không lưu được token, không báo đăng nhập bền vững thành công; thu hồi phiên nếu có thể và báo lỗi.
- Profile hiển thị tên/email thật; thêm logout. Back sau logout không mở lại màn tài khoản cũ.
- Mở app: không có refresh token -> Guest; có token -> thử refresh rồi /me. Mất mạng giữ credential, cho dùng phần offline, có hành động thử lại; không tự coi session đã được server xác minh.
- 401 từ API bảo vệ: chỉ một refresh chạy đồng thời; các request còn lại chờ kết quả; retry tối đa một lần và chỉ replay tự động request an toàn. Auth endpoints không đi qua cơ chế tự refresh của chính nó.
- Dùng session generation/cancellation: kết quả login/refresh cũ không được ghi token sau logout hoặc sau khi đổi tài khoản. Login/refresh dùng client không tự retry POST ngoài ý muốn.
- Logout online: revoke server rồi xóa token/state/cache trong finally. Logout offline: xóa local ngay, nói rõ chưa xác nhận thu hồi trên server; không giữ token để giả có thể revoke sau. Phiên server còn sống đến hết hạn nếu chưa thu hồi.
- Giữ UX bàn phím, autofill/password manager, hiển thị mật khẩu, font lớn, loading và nút retry. Countdown dựa timestamp, không reset khi xoay màn hình.

### 7.3 Dữ liệu khách và nhiều tài khoản

- GuestKitchen hiện dùng một store chung. Đổi factory lưu trữ thành guest và user_<userId>; đổi key của composition theo danh tính để state cũ không xuất hiện sau đổi tài khoản.
- Lần đầu đăng nhập dùng vùng dữ liệu tài khoản riêng, không tự gộp dữ liệu guest. Bản guest được giữ nguyên để không mất dữ liệu.
- Sau logout về guest; dữ liệu tài khoản khác không được hiển thị. Xóa state/cache trong RAM của tài khoản, giữ snapshot tủ lạnh/bookmark/khẩu vị trong vùng user riêng để không làm mất dữ liệu chưa đồng bộ. Chỉ mở lại vùng này sau khi xác thực đúng user; có hành động xóa dữ liệu trên máy riêng khi triển khai quản lý dữ liệu.
- Đồng bộ server và nhập dữ liệu guest cần một luồng riêng ở mốc sau. Không hiển thị thông báo “đã đồng bộ” chỉ vì đăng nhập thành công.
- Cập nhật backup_rules.xml và data_extraction_rules.xml cho token store và các store người dùng.

## 8. Kiểm thử và tiêu chí nghiệm thu

Backend unit/contract:
- Email normalization, Unicode password/code point, password không trim, hash/verify và parse hash lỗi.
- Form không hợp lệ, email trùng với khác hoa/thường, lỗi login chung.
- Register/verify/resend: mã sai, hết hạn, dùng lại, gửi lại, rate limit, mail lỗi, verify retry sau response mất.
- Hai lượt đăng ký cùng email không tạo hai user và không kích hoạt credential của lượt khác.
- Access token hết hạn, sai loại token, refresh rotation, refresh reuse, revoke, user disabled.
- Body malformed/quá lớn, thiếu header, lỗi DB và không có dữ liệu nhạy cảm trong log.

PostgreSQL integration bắt buộc:
- Migration trên DB mới và DB đã có catalog; chạy lại migrate không phá dữ liệu.
- Unique email dưới concurrency; verify và refresh concurrent đúng một kết quả hợp lệ.
- Restart API vẫn đăng nhập/refresh được; rollback transaction không tạo trạng thái nửa chừng.
- Test token cũ sau logout bị từ chối ngay.

Android unit/HTTP fake:
- ViewModel transitions, error mapping, chống submit trùng, 401/403/429/5xx, timeout.
- Nhiều request 401 chỉ refresh một lần; không lặp vô hạn; response cũ không khôi phục phiên đã logout.
- Lưu token hỏng, refresh response mất, process recreation, mất mạng không xóa phiên hợp lệ.
- Dữ liệu user A không hiện cho user B/guest.

Android UI và E2E:
- Điền đăng ký -> nhận mã từ inbox local -> verify -> login -> /me -> Profile đúng -> khởi động lại -> logout.
- Sai mật khẩu, sai mã, mã hết hạn, resend countdown, network retry, chữ lớn/bàn phím.
- Kiểm tra backup exclusion và việc password/OTP không nằm trong saved state.
- Chạy lại 29 unit test và 52 UI test cũ sau khi cập nhật các test preview thành contract mới; luồng guest/tủ lạnh/sổ tay vẫn qua.

Lệnh kiểm tra cuối: go test ./..., go vet ./..., DB integration suite; Android assembleDebug, testDebugUnitTest, lintDebug, connectedDebugAndroidTest. Có pipeline CI cho unit/contract/build/lint, job DB integration với PostgreSQL; emulator test chạy trên môi trường hỗ trợ.

## 9. Thứ tự triển khai và đầu ra từng mốc

| Mốc | Backend | Android | Điều kiện hoàn thành |
|---|---|---|---|
| 1. Chốt contract | OpenAPI, error mapping, schema, policy/TTL | DTO, UI state, validation, thiết kế verify screen | Hai bên dùng chung request/response và test cases |
| 2. Nền tảng tài khoản | Migration runner, AuthStore, Argon2id, test PostgreSQL | Network client, AuthRepository interface, fake server | DB tồn tại nâng cấp được; Android gọi mock contract được |
| 3. Đăng ký và email | Registration challenge, sender, verify/resend, throttling | Register/verify/resend UI và lỗi | Tạo đúng một user qua email trên môi trường local |
| 4. Đăng nhập và phiên | Login, opaque tokens, refresh/reuse, logout, /me | TokenStore, SessionManager, refresh đồng thời | Login/refresh/revoke được kiểm chứng xuyên suốt |
| 5. Ghép vào app | Kiểm tra route public/private | AppRoot/Profile, restore, guest/user isolation | Back/process death/logout/đổi user không lẫn state |
| 6. Nghiệm thu | Load/hash benchmark, failure tests, README/CI | UI regression, build/lint, E2E trên emulator | Các tiêu chí ở mục 8 qua; ghi rõ giới hạn chưa có recovery |

Mỗi mốc nên thành thay đổi review được trong từng repo; không bắt Android chờ hoàn tất toàn bộ backend vì có thể làm với mock từ OpenAPI. Hợp đồng và migration phải đi trước các phần phụ thuộc.

### Kết quả triển khai mốc 1–2 (18/12/2026)

- Backend: OpenAPI và fixture dùng chung, schema tài khoản/credential/phiên, migration runner có checksum và transaction, PostgreSQL AuthStore, Argon2id và validation Unicode.
- Android: DTO/domain/UI state, validation đồng nhất, Retrofit/OkHttp/Moshi, AuthRepository và MockWebServer; HTTP local chỉ cho debug, release cần cấu hình HTTPS thật.
- Go unit/contract và integration trên PostgreSQL thật, vet/build, migration chạy lại và kiểm tra OpenAPI/fixture đều qua.
- Android: 41/41 unit test; build debug/release qua; lint không có lỗi, còn 11 cảnh báo phiên bản dependency/tooling.
- UI: lượt toàn bộ đạt 51/52; một test đăng ký kiểm tra hộp thoại quá sớm. Sau khi bổ sung chờ hiển thị có timeout, chạy lại nhóm Auth đạt 6/6. Chưa chạy lại toàn bộ 52 test sau chỉnh sửa này.
- Container PostgreSQL và emulator tạm đã dừng sau kiểm thử. Chưa áp migration lên database người dùng.
- Chưa bật HTTP handler auth, gửi email, lưu token hoặc nối form vào phiên thật; các phần này tiếp tục ở mốc 3–5.

## 10. Chuẩn bị môi trường khi bắt đầu code

- PostgreSQL local và database riêng cho test; không chạy test migration vào DB người dùng.
- Mail catcher local; khi lên staging chọn SMTP/provider, sender domain và secret qua môi trường.
- URL backend cho emulator/thiết bị thật; HTTPS cho staging/release.
- Secret OTP HMAC, cấu hình TTL/rate-limit và danh sách trusted proxy.
- Không cần cấu hình Google OAuth trong giai đoạn email này.
- Kiểm tra lại phiên bản dependencies tại thời điểm triển khai; kế hoạch này không khóa phiên bản chưa được build xác minh.

## 11. Định nghĩa hoàn thành

Giai đoạn 1 hoàn thành khi một tài khoản email được tạo sau xác minh, đăng nhập vào app thật, khôi phục phiên sau khởi động lại, đăng xuất làm phiên server vô hiệu khi online, và mọi trường hợp lỗi chính có UI xử lý đúng. Tài khoản/phiên sống qua restart backend; credential không nằm trong log/backup; dữ liệu khách và tài khoản không trộn lẫn. Google, phục hồi mật khẩu và đồng bộ dữ liệu được theo dõi ở các mốc tiếp theo, không tính là đã hoàn thành bởi giai đoạn này.

## 12. Điều chỉnh sau merge tích hợp API và Docker

- Giữ phạm vi mốc 3: đăng ký → mã xác minh → đăng nhập; chưa triển khai trong đợt sửa merge.
- Android đã có AppContainer, repositories/ViewModels kitchen/chat và kitchen_cache.
  Auth dùng cùng API_BASE_URL mặc định HTTPS; debug local chọn bằng Gradle property.
  Khi nối phiên cần giữ migration kitchen_v1 → kitchen_v2, tách guest/user và cache theo danh tính.
- Giữ Moshi cho auth, Kotlinx Serialization cho kitchen; dùng chung ApiOrigin,
  còn timeout/retry của auth và chat được cấu hình riêng.
- Engine duy nhất tại migrations/runner.go; CLI và test đều dùng lịch sử checksum.
  Legacy version/dirty chuyển bằng adopt-legacy sau kiểm tra schema. Không sửa SQL 1/2 đã phát hành.
- TODO hai repo đã cập nhật BE-01/BE-02/FE-01; Google, phục hồi và đồng bộ vẫn thuộc các mốc sau.

### Kiểm tra sau sửa merge

- Go test và race test toàn bộ package với PostgreSQL tạm: qua; vet/build qua.
- Kiểm thử engine chung: checksum cũ, legacy sạch version 1/2, dirty/partial/unknown bị từ chối,
  baseline, down/up, rollback và CLI/embedded chạy đồng thời. SQL migration 1/2 không thay đổi.
- Docker build qua; container non-root chạy migrate up/status/up, import và API health/readiness.
  Thử adopt-legacy trên DB tạm giữ nguyên 9 công thức đã import. Chưa chạy trên DB triển khai.
- OpenAPI và 8 fixture auth hợp lệ, bản Android khớp backend.
- Android: 74/74 unit; build debug/release; lint 0 lỗi, 22 cảnh báo.
- UI: lượt đầy đủ 52 ca còn 4 lỗi trước bản sửa cuối. Đã sửa và chạy lại cả ba lớp liên quan:
  18/18 qua. Chưa chạy lại toàn bộ 52 ca trên bản cuối.
- Regression bổ sung: Sổ tay tìm theo nguyên liệu trong IDs đã lưu; không giữ kết quả truy vấn cũ,
  không kẹt loading khi xóa query trả kết quả ngay trên Main.immediate. Test UI chờ trạng thái
  bất đồng bộ và dùng đúng quy tắc tìm từng từ của backend.
- API/PostgreSQL/emulator tạm đã dừng sau kiểm thử; chưa triển khai mốc 3 và chưa commit thay đổi.
