# TODO backend Go · Tài khoản và đồng bộ dữ liệu

**Mục tiêu đầu tiên** là để người dùng đăng ký bằng email, đăng nhập lại và xem đúng hồ sơ của mình. Khách vẫn có thể tìm món và dùng tủ lạnh khi máy AI tắt.

[TODO Android](https://github.com/4recr-uit/ComNhaLaCanh/blob/feat/android-api-integration/TODO.md) dùng cùng thứ tự triển khai. Các đường dẫn API dưới đây là đề xuất, chưa có trong [router](internal/httpapi/server.go). Chốt hợp đồng trong [OpenAPI](openapi.yaml) trước khi Android nối từng nhóm API.

## P0 · Đăng ký, đăng nhập và quản lý phiên

- [ ] **BE-01 · Hợp đồng API.** Mô tả `POST /v1/auth/register`, `POST /v1/auth/login`, `POST /v1/auth/refresh`, `POST /v1/auth/logout` và `GET /v1/me`. Chốt việc cấp phiên ngay sau đăng ký hay yêu cầu xác minh email. Thêm ví dụ JSON thành công, lỗi theo trường, email trùng, sai thông tin đăng nhập, hết phiên và giới hạn tần suất theo [định dạng lỗi chung](internal/httpapi/response.go).
- [ ] **BE-02 · PostgreSQL.** Thêm migration mới sau phiên bản 1 cho người dùng và phiên. Đặt ràng buộc duy nhất trên email đã chuẩn hóa, lưu thời điểm hết hạn và thu hồi phiên. Kiểm thử trên cả DB mới và DB đã có công thức. Giữ nguyên dữ liệu danh mục.
- [ ] **BE-03 · Đăng ký.** Kiểm tra tên, email và mật khẩu tại server. Băm mật khẩu bằng Argon2id với salt riêng. Thử hai yêu cầu đăng ký cùng email đồng thời và xác nhận chỉ tạo một tài khoản.
- [ ] **BE-04 · Đăng nhập và hồ sơ.** Xác minh mật khẩu, cấp access token và refresh token. Xác thực Bearer trên `/v1/me` và lấy ID người dùng từ phiên. Chỉ trả các trường hồ sơ đã công bố. Giữ nguyên quyền truy cập khách cho các API nấu ăn hiện có.
- [ ] **BE-05 · Làm mới và đăng xuất.** Lưu bản băm của refresh token, thay token trong một giao dịch khi làm mới, xử lý việc dùng lại token cũ. Thu hồi phiên khi đăng xuất. Kiểm thử token hết hạn, token sai và hai lượt làm mới đồng thời.
- [ ] **BE-06 · Vận hành.** Cấu hình khóa ký và thời hạn token qua biến môi trường của service `api`. Bổ sung giá trị mẫu vào tệp cấu hình, giới hạn tần suất đăng nhập và rà soát log để loại mật khẩu, token và mã khôi phục. Cập nhật [hướng dẫn triển khai](DEPLOYMENT.md).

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
