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

Với Node.js và npm, chạy các lệnh sau từ thư mục gốc để kiểm tra kiểu, build `apps/web/dist/` và chạy kiểm thử đơn vị.

```bash
cd apps/web
npm ci
npm run typecheck
npm run build
npx vitest run
```

Để chạy web ở chế độ phát triển, dùng `npm run dev` trong `apps/web` khi máy chủ đang chạy.

### Landing

Trang giới thiệu nằm tại `apps/landing/`. Chạy các lệnh sau từ thư mục gốc để kiểm tra kiểu, build `apps/landing/dist/` và chạy kiểm thử.

```bash
cd apps/landing
npm ci
npm run typecheck
npm run build
npx vitest run
```

Để xem cục bộ ở chế độ phát triển, chạy `npm run dev` trong `apps/landing`.

### iOS

Trên macOS, mở `apps/ios/KeBen.xcodeproj` bằng Xcode, chọn scheme `KeBen` và một thiết bị iOS vật lý đang kết nối, sau đó nhấn `⌘B` để build hoặc `⌘R` để chạy. Dự án chỉ chạy kiểm thử iOS trên thiết bị vật lý và không dùng iOS Simulator. Khi không có thiết bị kết nối, kiểm tra tĩnh và build mục tiêu `iphoneos` bằng dòng lệnh:

```bash
IOS_SDK=$(xcrun --sdk iphoneos --show-sdk-path)
xcrun swiftc -typecheck -parse-as-library -sdk "$IOS_SDK" -target arm64-apple-ios17.0 -swift-version 6 $(find apps/ios/KeBen -name '*.swift')
xcodebuild -project apps/ios/KeBen.xcodeproj -scheme KeBen -sdk iphoneos -destination 'generic/platform=iOS' build
```

### Android

Mở `apps/android` bằng Android Studio, chọn thiết bị hoặc trình giả lập Android 8.0 (API 26) trở lên rồi chạy cấu hình `app`. Với JDK 21 và Android SDK, chạy các lệnh sau từ thư mục gốc để kiểm thử, chạy lint và build cả APK debug lẫn release (bật R8):

```bash
cd apps/android
./gradlew testDebugUnitTest lintDebug assembleDebug assembleRelease
```

Dùng `./gradlew installDebug` để cài APK debug lên thiết bị đang kết nối. Bản debug trên Emulator kết nối tới máy chủ cục bộ qua `http://10.0.2.2:8080`; khi cần đổi địa chỉ máy chủ, khai báo `KEBEN_API_HOST` trong `apps/android/local.properties`.

## Lệnh quản trị CLI

Dùng `./keben admin` từ thư mục gốc để quản trị trường học, mã mời và tài khoản (an toàn khi máy chủ đang chạy nhờ SQLite WAL). Chạy `./keben admin --help` để xem toàn bộ cờ dòng lệnh.

```bash
./keben admin school create --name "THPT Nguyễn Du" --level thpt --invite-code NGDU2026
./keben admin school list
./keben admin invite create --school-id <school_id> --max-uses 100 --expires-days 90
./keben admin user create --username admin1 --password-stdin --role admin --name "Quản trị viên"
./keben admin user create --username tvv1 --password-stdin --role counselor --name "Tư vấn viên"
./keben admin counselor assign --user tvv1 --school <school_id>
./keben admin user list --school-id <school_id>
./keben admin user disable --user tvv1
./keben admin user enable --user tvv1
./keben admin user reset-password --user tvv1 --password-stdin
```

## Ghi nhận tài nguyên bên thứ ba

- Âm thanh thông báo và phản hồi giao diện (`apps/web/public/sounds/`, `apps/ios/KeBen/Sounds/`, `apps/android/app/src/main/res/raw/`) được chuyển đổi, cắt gọn khoảng lặng và cân bằng âm lượng từ bộ [Material Design Product Sounds](https://m2.material.io/design/sound/about-sound.html) của Google, phát hành theo giấy phép [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/).
