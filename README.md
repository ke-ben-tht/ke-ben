# Kề Bên

Kề Bên là ứng dụng web, iOS và Android giúp học sinh báo cáo bắt nạt học đường và nhận hỗ trợ từ nhà trường.

## Tính năng

- Gửi báo cáo, đính kèm bằng chứng và theo dõi phản hồi.
- Kết bạn, nhắn tin và tự đánh giá sức khỏe tinh thần.
- Tiếp nhận, phân loại và xử lý báo cáo trên giao diện dành cho nhà trường.

## Build và chạy cục bộ

### Máy chủ

Cài Go theo phiên bản trong `go.mod`. Từ thư mục gốc, chạy lệnh sau để build và khởi động máy chủ tại `http://localhost:8080`.

```bash
./keben
```

### Web

Với Node.js và npm, chạy các lệnh sau từ thư mục gốc để tạo bản build trong `apps/web/dist/`.

```bash
cd apps/web
npm ci
npm exec -- vite build
```

Để chạy web ở chế độ phát triển, dùng `npm run dev` trong `apps/web` khi máy chủ đang chạy.

### iOS

Trên macOS, mở `apps/ios/KeBen.xcodeproj` bằng Xcode. Chọn scheme `KeBen` và một iPhone Simulator, sau đó nhấn `⌘B` để build hoặc `⌘R` để chạy. Ứng dụng trên Simulator kết nối với máy chủ cục bộ.

### Android

Mở `apps/android` bằng Android Studio, chọn Android Emulator hoặc thiết bị Android 8.0 (API 26) trở lên rồi chạy cấu hình `app`. Với JDK 17+ và Android SDK, chạy các lệnh sau từ thư mục gốc để tạo APK debug trong `apps/android/app/build/outputs/apk/debug/`.

```bash
cd apps/android
./gradlew assembleDebug
```

Dùng `./gradlew installDebug` để cài lên thiết bị hoặc Emulator đang kết nối. Bản debug trên Emulator kết nối tới máy chủ cục bộ qua `http://10.0.2.2:8080`; khi cần đổi địa chỉ máy chủ, khai báo `KEBEN_API_HOST` trong `apps/android/local.properties`.

## Ghi nhận tài nguyên bên thứ ba

- Âm thanh thông báo và phản hồi giao diện (`apps/web/public/sounds/`, `apps/ios/KeBen/Sounds/`, `apps/android/app/src/main/res/raw/`) được chuyển đổi, cắt gọn khoảng lặng và cân bằng âm lượng từ bộ [Material Design Product Sounds](https://m2.material.io/design/sound/about-sound.html) của Google, phát hành theo giấy phép [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/).
