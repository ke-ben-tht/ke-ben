import type { Locale } from './messages';

export interface SymbolFootnote {
    marker: string;
    text: string;
}

export interface FootnoteAttribution {
    prefix: string;
    sourceLabel: string;
    sourceUrl: string;
    middle: string;
    licenseLabel: string;
    licenseUrl: string;
    suffix: string;
}

export interface FootnotesCopy {
    ariaLabel: string;
    symbols: readonly SymbolFootnote[];
    numbered: readonly string[];
    closing: readonly string[];
    attribution: FootnoteAttribution;
}

export const FOOTNOTES_COPY: Record<Locale, FootnotesCopy> = {
    vi: {
        ariaLabel: 'Ghi chú và thông tin bổ sung',
        symbols: [
            {
                marker: '*',
                text: 'Kề Bên hiện ở giai đoạn hoàn thiện và thử nghiệm nội bộ trước khi triển khai thí điểm tại một số trường THCS và THPT. Các nút tải cho iOS, Android và liên kết mở trên Web chưa kích hoạt cho đến khi bản phát hành chính thức ra mắt. Đăng ký tài khoản học sinh yêu cầu kết nối mạng và mã mời hợp lệ do nhà trường phát hành; mỗi mã mời có giới hạn lượt sử dụng và ngày hết hạn riêng, được hệ thống kiểm tra tự động trong lúc tạo tài khoản.',
            },
            {
                marker: '†',
                text: 'Kề Bên không thay thế lực lượng ứng cứu khẩn cấp hay cơ quan chức năng. Khi có nguy cơ đe dọa trực tiếp đến tính mạng, sức khỏe, bạo lực đang diễn ra hoặc dấu hiệu tự hại, học sinh và người chứng kiến cần liên hệ ngay người lớn đáng tin cậy hoặc gọi Tổng đài Quốc gia Bảo vệ Trẻ em 111 (miễn phí cước gọi, trực 24/7 trên toàn quốc). Các nút gọi khẩn cấp trên điện thoại yêu cầu thiết bị có khả năng thực hiện cuộc gọi thoại qua mạng di động.',
            },
            {
                marker: '◊',
                text: 'Mỗi tài khoản học sinh được cấp hai mã định danh độc lập: mã ẩn danh dạng KB-XXXXXXXX gắn với báo cáo sự việc và mã kết bạn dạng FR-XXXXXXXX. Trường định danh nội bộ của người gửi không hiển thị cho nhân sự tiếp nhận tại trường. Tuy nhiên, Kề Bên không giữ bí mật tuyệt đối khi nội dung báo cáo hoặc trao đổi xuất hiện dấu hiệu tự hại, bị xâm hại hoặc nguy hiểm thể chất tức thời; trong các trường hợp đó, hệ thống ưu tiên kích hoạt quy trình bảo vệ học sinh của nhà trường và Tổng đài 111.',
            },
            {
                marker: '◊◊',
                text: 'Ghi nhận cảm xúc hằng ngày (thang điểm 1 đến 5), bảng tự đánh giá chỉ số hạnh phúc WHO-5 (5 câu hỏi, tổng điểm 0 đến 25) và trợ lý AI đồng hành chỉ hỗ trợ tự theo dõi và giữ bình tĩnh ngắn hạn. Hệ thống không chẩn đoán y khoa, không thay thế khám chữa bệnh tâm lý hay kê đơn điều trị. Khi tổng điểm WHO-5 xuống từ 12 trở xuống, có từ hai mục đạt 0 điểm hoặc giảm rõ so với các lần trước trong vòng 180 ngày, ứng dụng chỉ gợi ý chủ động gặp người lớn tin cậy hoặc đầu mối hỗ trợ tại trường.',
            },
        ],
        numbered: [
            'Yêu cầu thiết bị và khác biệt theo nền tảng: phiên bản iOS yêu cầu iOS 17.0 trở lên, hỗ trợ Face ID hoặc Touch ID, rung phản hồi ba nhịp khi nhấn giữ nút báo khẩn trong 2,5 giây (có tùy chọn tắt rung trong cài đặt riêng tư) và màn che nội dung khi chuyển ứng dụng. Phiên bản Android yêu cầu Android 8.0 (API 26) trở lên, hỗ trợ sinh trắc học, màn che riêng tư và quét mã QR kết bạn bằng camera. Phiên bản Web hoạt động trên các trình duyệt hỗ trợ WebAuthn Passkey với khóa cư trú và xác thực người dùng (phiên xác thực có hiệu lực 90 giây). Két bằng chứng mã hóa cục bộ và xuất gói PDF hiện khả dụng trên ứng dụng di động; phiên bản Web hỗ trợ đính kèm tệp trực tiếp vào hồ sơ hoặc chỉ gửi mã băm SHA-256.',
            'Khóa ứng dụng, tự động khóa và chống dò mã PIN: mã khóa 4 chữ số bảo vệ danh sách báo cáo, lịch sử cảm xúc và mục Bạn bè. Ứng dụng trên iOS và Android tự khóa sau 20 giây chuyển sang chạy nền; phiên bản Web tự khóa sau 30 giây ẩn thẻ trình duyệt hoặc 10 phút không có thao tác. Từ lần nhập sai thứ 5 liên tiếp trở đi, hệ thống áp dụng khóa tạm thời tăng dần theo các mốc 1 phút, 5 phút, 15 phút và tối đa 1 giờ, đồng thời ghi nhận sự kiện bảo mật. Phiên đăng nhập sử dụng mã thông báo băm SHA-256 có thời hạn tối đa 30 ngày và tự ngắt toàn bộ luồng cập nhật thời gian thực ngay khi đăng xuất.',
            'Két bằng chứng mã hóa cục bộ: trên iOS và Android, ảnh và tệp lưu trong Két được mã hóa trực tiếp trên máy bằng chuẩn AES-GCM, khóa bảo vệ dẫn xuất từ mã PIN riêng (4 đến 12 chữ số) qua PBKDF2-HMAC-SHA256 kết hợp vùng lưu trữ khóa phần cứng của hệ điều hành (iOS Keychain chỉ cho phép truy cập khi thiết bị đã mở khóa và không sao lưu sang máy khác; Android Keystore trên Android). Ảnh xem trước mặc định ở trạng thái làm mờ, kèm dấu thời gian, mã kiểm chứng toàn vẹn SHA-256 và ghi chú ngữ cảnh. Dữ liệu trong Két không tự tải lên máy chủ nếu học sinh chưa chủ động đính kèm vào báo cáo hoặc xuất gói PDF. Nếu quên mã PIN Két hoặc gỡ ứng dụng trước khi xuất tệp, dữ liệu mã hóa cục bộ không thể khôi phục từ máy chủ.',
            'Giới hạn đính kèm và chặn nội dung nhạy cảm dưới 18 tuổi: mỗi hồ sơ báo cáo chấp nhận tối đa 20 tệp đính kèm với dung lượng không vượt quá 5 MiB mỗi tệp; máy chủ tự tính hoặc đối chiếu mã SHA-256 và kiểm tra định dạng thực tế của tệp. Với tệp vượt quá 5 MiB từ Két trên điện thoại, ứng dụng tự chuyển sang chỉ gửi mã SHA-256 kèm mô tả. Đối với báo cáo thuộc nhóm ảnh hoặc video nhạy cảm, hoặc có dấu hiệu nội dung thân mật của người dưới 18 tuổi, máy chủ không ghi tệp gốc lên bộ nhớ lưu trữ, chỉ giữ mã SHA-256 cùng ghi chú mô tả và chuyển thẳng hồ sơ vào Làn Đỏ.',
            'Phân làn tự động và thời hạn phản hồi mục tiêu: mức ưu tiên được xác định dựa trên loại sự việc, câu trả lời đánh giá rủi ro (nguy hiểm tức thời, lặp lại nhiều lần, ảnh hưởng giấc ngủ hoặc sợ đến trường, hay chỉ lưu hồ sơ) và bộ phân tích tín hiệu tiếng Việt. Mốc 15 phút của Làn Đỏ áp dụng cố định cho nguy hiểm tức thời, tự hại hoặc đe dọa phát tán ảnh nhạy cảm. Mốc mặc định 4 giờ (240 phút) cho Làn Cam và 24 giờ (1.440 phút) cho Làn Vàng có thể được từng trường cấu hình theo giờ làm việc và lịch trực thực tế. Làn Xanh lưu mốc thời gian không gắn hạn phản hồi cố định, nhưng tự nâng lên Làn Đỏ nếu tin nhắn trao đổi sau đó xuất hiện tín hiệu nguy hiểm mới.',
            'AI đồng hành và nguyên tắc không lưu hội thoại: phiên trò chuyện với AI chỉ lưu tạm trong bộ nhớ RAM của máy chủ tối đa 30 phút và không quá 12 lượt mỗi phiên, không ghi xuống cơ sở dữ liệu lâu dài và tắt hoàn toàn cơ chế lưu hoặc dùng dữ liệu học sinh để huấn luyện mô hình. Mọi lượt nhắn đi qua ba lớp kiểm soát gồm tiền kiểm khủng hoảng xuyên lượt (bao gồm nội dung chia nhỏ qua nhiều câu), định tuyến kỹ năng giữ bình tĩnh (thở chậm 4-4-6, định tâm 5-4-3-2-1, tập cách phản hồi) và hậu kiểm nội dung trả lời. Khi xuất hiện dấu hiệu tự hại hoặc nguy cơ khẩn cấp, hệ thống xóa ngữ cảnh phiên ngay lập tức, dừng gọi mô hình AI và hiển thị hướng dẫn an toàn tĩnh cùng Tổng đài 111.',
            'Quyền kiểm soát dữ liệu và tùy chỉnh kín đáo: việc ghi nhận cảm xúc và tự kiểm tra WHO-5 hoàn toàn tự nguyện, không gắn chuỗi ngày liên tiếp hay điểm thưởng để tránh gây áp lực duy trì. Học sinh có thể đổi nhãn nút báo nhanh, đặt biệt danh riêng cho AI (tối đa 40 ký tự) và bật nhắc nhở hằng ngày bằng thông báo trung tính, không hiển thị tên người gửi hay nội dung tin nhắn trên màn hình khóa. Học sinh có quyền tự đóng hoặc xóa vĩnh viễn hồ sơ báo cáo do chính mình gửi kèm tệp đính kèm trên máy chủ; hồ sơ đã đóng sẽ khóa mọi thao tác nhắn tin thêm.',
            'Kết bạn ẩn danh và kiểm duyệt ngôn từ: kết bạn bằng mã FR-XXXXXXXX hoặc mã QR giới hạn tối đa 200 bạn bè mỗi tài khoản, hỗ trợ tin nhắn tối đa 2.000 ký tự, trả lời trích dẫn, biểu cảm và thu hồi trong 15 phút sau khi gửi. Toàn bộ tin nhắn bạn bè được quét ngôn từ xúc phạm theo thời gian thực bằng bộ phân tích tiếng Việt nhận diện lỗi gõ Telex/VNI, ký tự biến thể và cách tách từ qua nhiều tin nhắn liên tiếp; tin nhắn vi phạm bị chặn trước khi gửi đi.',
            'Ngưỡng k-ẩn danh cho thống kê cấp trường: bản đồ nhiệt sự việc theo khung giờ và địa điểm cùng thống kê xu hướng cảm xúc chỉ hiển thị khi có ít nhất 10 học sinh khác nhau tham gia trong kỳ thống kê, đồng thời ẩn toàn bộ nhóm hoặc ngày có dưới 3 bản ghi nhằm ngăn suy ngược danh tính cá nhân hoặc lớp học. Mọi lượt mở xem chi tiết hồ sơ của nhân sự nhà trường đều được ghi lại trong nhật ký kiểm toán.',
            'Chống lạm dụng và điều kiện vận hành: hệ thống áp dụng giới hạn tần suất theo từng nhóm thao tác để ngăn gửi lặp và giữ băng thông ưu tiên cho luồng Làn Đỏ. Báo cáo sự việc, trao đổi thời gian thực và AI đồng hành cần kết nối Internet ổn định; độ trễ thông báo nền và hiệu năng hiển thị phụ thuộc vào thiết bị, phiên bản hệ điều hành, chế độ tiết kiệm pin và điều kiện mạng tại thời điểm sử dụng.',
        ],
        closing: [
            'Các bản ghi màn hình minh họa trên trang này được quay trực tiếp từ bản dựng thử nghiệm chạy trên thiết bị kiểm thử với dữ liệu giả lập. Giao diện, ngôn ngữ hiển thị, phạm vi tính năng và yêu cầu hệ thống có thể thay đổi trước khi phát hành chính thức.',
        ],
        attribution: {
            prefix: 'Âm thanh thông báo và phản hồi giao diện trong ứng dụng Kề Bên được chuyển đổi và cân chỉnh từ bộ ',
            sourceLabel: 'Material Design Product Sounds',
            sourceUrl: 'https://m2.material.io/design/sound/about-sound.html',
            middle: ' của Google theo giấy phép ',
            licenseLabel: 'CC BY 4.0',
            licenseUrl: 'https://creativecommons.org/licenses/by/4.0/',
            suffix: '.',
        },
    },
    en: {
        ariaLabel: 'Disclosures and technical notes',
        symbols: [
            {
                marker: '*',
                text: 'Kề Bên is currently in pre-release development and internal testing ahead of pilot rollouts at participating middle and high schools. The iOS, Android, and Web buttons are inactive until public or pilot distribution opens. Student registration requires an active network connection and a valid invite code issued by a participating school; each invite code carries its own usage cap and expiration date, verified automatically when an account is created.',
            },
            {
                marker: '†',
                text: 'Kề Bên is not a replacement for emergency responders or law enforcement. If a student faces immediate threat to life or physical safety, active violence, or self-harm risk, contact a trusted adult immediately or call the Vietnam National Child Protection Hotline at 111 (toll-free, 24/7 nationwide). Direct emergency call buttons on mobile devices require cellular voice calling capability.',
            },
            {
                marker: '◊',
                text: 'Each student account receives two separate identifiers: an anonymous KB-XXXXXXXX code attached to incident reports and a separate FR-XXXXXXXX code for friend requests. Internal sender IDs are stripped from API responses returned to school staff. However, Kề Bên cannot guarantee strict confidentiality when a report or message indicates imminent physical danger, abuse, or self-harm; in those situations, the system prioritizes student protection procedures and Hotline 111.',
            },
            {
                marker: '◊◊',
                text: 'Daily mood check-ins (1 to 5 scale), WHO-5 well-being self-checks (5 items, 0 to 25 total score), and the AI companion are designed solely for self-reflection and short-term calming support. They do not provide medical diagnoses, clinical therapy, or treatment prescriptions. When a WHO-5 total drops to 12 or lower, includes two or more zero-scored items, or declines sharply within a 180-day window, the app only suggests reaching out to a trusted adult or designated school support staff.',
            },
        ],
        numbered: [
            'Device requirements and platform scope: the iOS app requires iOS 17.0 or later and supports Face ID or Touch ID, a three-pulse haptic confirmation when holding the urgent button for 2.5 seconds (with a silent toggle in privacy settings), and an automatic privacy veil in the app switcher. The Android app requires Android 8.0 (API 26) or later and supports biometric unlock, a privacy overlay, and camera QR scanning for friends. The Web client runs on browsers supporting WebAuthn Passkeys with resident keys and user verification (90-second ceremony timeout). The locally encrypted Evidence Vault and PDF evidence pack export are available on mobile apps; the Web client supports direct file uploads or SHA-256 hash-only metadata attachments.',
            'App lock, auto-lock, and PIN lockout: a 4-digit passcode protects submitted reports, mood history, and the Friends tab. Mobile apps lock automatically after 20 seconds in the background; the Web client locks after 30 seconds in a hidden tab or 10 minutes of inactivity. Starting at 5 consecutive failed attempts, progressive lockouts apply for 1 minute, 5 minutes, 15 minutes, and up to 1 hour, accompanied by a security audit event. Sign-in sessions store SHA-256 hashed bearer tokens valid for up to 30 days and terminate all active real-time event streams immediately upon sign-out.',
            'Locally encrypted Evidence Vault: on iOS and Android, photos and files stored in the Evidence Vault are encrypted directly on the device using AES-GCM, with keys derived from a dedicated vault PIN (4 to 12 digits) via PBKDF2-HMAC-SHA256 backed by operating-system key storage (iOS Keychain restricted to unlocked access on the same device without migration, or Android Keystore). Previews blur by default and record timestamps, SHA-256 integrity hashes, and context notes. Vault items never upload to the server unless a student explicitly attaches them to a report or exports a PDF pack. If the vault PIN is forgotten or the app is deleted before export, encrypted local files cannot be recovered by the server.',
            'Attachment limits and under-18 intimate media blocking: each report accepts up to 20 attachments of at most 5 MiB per file; the server verifies MIME types and calculates or validates SHA-256 digests. Mobile vault items larger than 5 MiB automatically fall back to sending only the SHA-256 hash and descriptive metadata. For reports involving intimate media or flagged as sensitive content involving anyone under 18, the server refuses to write the raw file to disk, records only the SHA-256 hash and descriptive note, and routes the case straight to the Red Lane.',
            'Automated lane triage and response targets: priority lanes are assigned from incident category, three short risk questions (imminent danger, repetition, sleep disruption or fear of school, or log-only preference), and Vietnamese context risk analysis. The 15-minute Red Lane target is fixed for imminent danger, self-harm signals, or threatened exposure of intimate media. Default targets of 4 hours (240 minutes) for Orange Lane and 24 hours (1,440 minutes) for Yellow Lane may be configured by each school according to local operating hours and on-duty schedules. Green Lane records timestamped evidence without a fixed response deadline and escalates automatically to Red Lane if later messages introduce crisis signals.',
            'AI companion ephemeral sessions and safety boundaries: AI companion conversations live only in server RAM for up to 30 minutes and at most 12 turns per session, are never written to persistent database storage, and are excluded from logging or model training. Every turn passes through a three-layer safety proxy: cross-turn pre-check scanning (including signals split across adjacent turns), structured calming skill routing (4-4-6 paced breathing, 5-4-3-2-1 grounding, and reply practice), and post-check reply verification. If self-harm or immediate danger appears, the proxy clears session memory immediately, bypasses model generation, and displays static safety guidance with Hotline 111.',
            'Personal privacy controls and data ownership: mood check-ins and WHO-5 entries are voluntary, with no daily streaks or gamified scores. Students can rename the quick-report button label, set a custom AI nickname (up to 40 characters), and enable discreet local reminders using neutral notification text that omits sender names and message previews on lock screens. Students can close or permanently delete their own reports along with uploaded server attachments at any time; closed reports lock further messaging.',
            'Anonymous friend pairing and language filtering: friend connections via FR-XXXXXXXX code or QR scan support up to 200 friends per account, messages up to 2,000 characters, quoted replies, emoji reactions, and message recall within 15 minutes of sending. All friend messages pass through a real-time Vietnamese profanity filter that accounts for diacritic variants, Telex/VNI typos, obfuscated characters, and split words sent across consecutive messages; blocked messages are rejected before delivery.',
            'k-anonymity thresholds for school aggregates: incident heatmaps by location and time window, as well as school-wide mood trends, display aggregate numbers only when at least 10 distinct students participate during the selected window, and suppress any category bucket or day containing fewer than 3 records to prevent re-identification of individuals or classrooms. Every detailed case view by authorized school personnel is recorded in an audit log.',
            'Abuse prevention and operating conditions: per-action rate limits prevent duplicate submissions while reserving higher burst quotas for urgent Red Lane flows. Reporting, real-time messaging, and the AI companion require a stable internet connection; background notification timing and rendering performance vary by device hardware, OS version, battery saver settings, and network conditions.',
        ],
        closing: [
            'Screen recordings shown on this page were captured directly from pre-release builds running on test devices with simulated data. Interface layout, language support, feature scope, and system requirements are subject to change before release.',
        ],
        attribution: {
            prefix: 'Notification and interface feedback sounds in Kề Bên are adapted from Google\'s ',
            sourceLabel: 'Material Design Product Sounds',
            sourceUrl: 'https://m2.material.io/design/sound/about-sound.html',
            middle: ' under ',
            licenseLabel: 'CC BY 4.0',
            licenseUrl: 'https://creativecommons.org/licenses/by/4.0/',
            suffix: '.',
        },
    },
};
