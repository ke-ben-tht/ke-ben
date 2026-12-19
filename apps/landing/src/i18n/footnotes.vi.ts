import type { FooterBundleCopy } from './types';

export const FOOTER_COPY_VI: FooterBundleCopy = {
    footer: {
        backToTop: 'Về đầu trang',
        contactAriaLabel: 'Thông tin liên hệ',
        copyright: '© 2026 Kề Bên',
        wordmarkAriaLabel: 'Kề Bên — chuyển chế độ hiển thị nhị phân',
        wordmarkBinaryCaption: '01001011 01000010 · Kề Bên',
    },
    footnotes: {
        ariaLabel: 'Ghi chú và thông tin bổ sung',
        symbols: [
            {
                id: 'release',
                marker: '•',
                text: 'Kề Bên hiện ở giai đoạn hoàn thiện và thử nghiệm nội bộ trước khi triển khai thí điểm tại một số trường THCS và THPT. Các nút tải cho iOS, Android và liên kết mở trên Web chưa kích hoạt cho đến khi bản phát hành chính thức ra mắt. Đăng ký tài khoản học sinh yêu cầu kết nối mạng và mã mời hợp lệ do nhà trường phát hành; mỗi mã mời có giới hạn lượt sử dụng và ngày hết hạn riêng, được hệ thống kiểm tra tự động trong lúc tạo tài khoản.',
            },
            {
                id: 'emergency',
                marker: '•',
                text: 'Kề Bên không thay thế lực lượng ứng cứu khẩn cấp hay cơ quan chức năng. Khi có nguy cơ đe dọa trực tiếp đến tính mạng, sức khỏe, bạo lực đang diễn ra hoặc dấu hiệu tự hại, học sinh và người chứng kiến cần liên hệ ngay người lớn đáng tin cậy hoặc gọi Tổng đài Quốc gia Bảo vệ Trẻ em 111 (miễn phí cước gọi, trực 24/7 trên toàn quốc). Các nút gọi khẩn cấp trên điện thoại yêu cầu thiết bị có khả năng thực hiện cuộc gọi thoại qua mạng di động.',
            },
            {
                id: 'anonymity',
                marker: '•',
                text: 'Mỗi tài khoản học sinh được cấp hai mã định danh độc lập: mã ẩn danh dạng KB-XXXXXXXX gắn với báo cáo sự việc và mã kết bạn dạng FR-XXXXXXXX. Trường định danh nội bộ của người gửi không hiển thị cho nhân sự tiếp nhận tại trường. Tuy nhiên, Kề Bên không giữ bí mật tuyệt đối khi nội dung báo cáo hoặc trao đổi xuất hiện dấu hiệu tự hại, bị xâm hại hoặc nguy hiểm thể chất tức thời; trong các trường hợp đó, hệ thống ưu tiên kích hoạt quy trình bảo vệ học sinh của nhà trường và Tổng đài 111.',
            },
            {
                id: 'wellbeing',
                marker: '•',
                text: 'Ghi nhận cảm xúc hằng ngày (thang điểm 1 đến 5), mục Nhìn lại 2 tuần (5 câu hỏi, tổng điểm 0 đến 25) và trợ lý AI đồng hành chỉ hỗ trợ tự theo dõi và giữ bình tĩnh ngắn hạn. Hệ thống không chẩn đoán y khoa, không thay thế khám chữa bệnh tâm lý hay kê đơn điều trị. Khi tổng điểm Nhìn lại 2 tuần xuống từ 12 trở xuống, có từ hai mục đạt 0 điểm hoặc giảm rõ so với các lần trước trong vòng 180 ngày, ứng dụng chỉ gợi ý chủ động gặp người lớn tin cậy hoặc đầu mối hỗ trợ tại trường.',
            },
        ],
        numbered: [
            'Yêu cầu thiết bị và khác biệt theo nền tảng: phiên bản iOS yêu cầu iOS 17.0 trở lên, hỗ trợ Face ID hoặc Touch ID, rung phản hồi ba nhịp khi nhấn giữ nút báo khẩn trong 2,5 giây (có tùy chọn tắt rung trong cài đặt riêng tư) và màn che nội dung khi chuyển ứng dụng. Phiên bản Android yêu cầu Android 8.0 (API 26) trở lên, hỗ trợ sinh trắc học, màn che riêng tư và quét mã QR kết bạn bằng camera. Phiên bản Web hoạt động trên các trình duyệt hỗ trợ WebAuthn Passkey với khóa cư trú và xác thực người dùng (phiên xác thực có hiệu lực 90 giây). Két bằng chứng mã hóa cục bộ và xuất gói PDF hiện khả dụng trên ứng dụng di động; phiên bản Web hỗ trợ đính kèm tệp trực tiếp vào hồ sơ hoặc chỉ gửi mã băm SHA-256.',
            'Khóa ứng dụng, tự động khóa và chống dò mã PIN: mã khóa 4 chữ số bảo vệ danh sách báo cáo, lịch sử cảm xúc và mục Bạn bè. Ứng dụng trên iOS và Android tự khóa sau 20 giây chuyển sang chạy nền; phiên bản Web tự khóa sau 30 giây ẩn thẻ trình duyệt hoặc 10 phút không có thao tác. Từ lần nhập sai thứ 5 liên tiếp trở đi, hệ thống áp dụng khóa tạm thời tăng dần theo các mốc 1 phút, 5 phút, 15 phút và tối đa 1 giờ, đồng thời ghi nhận sự kiện bảo mật. Phiên đăng nhập sử dụng mã thông báo băm SHA-256 có thời hạn tối đa 30 ngày và tự ngắt toàn bộ luồng cập nhật thời gian thực ngay khi đăng xuất.',
            'Két bằng chứng mã hóa cục bộ: trên iOS và Android, ảnh và tệp lưu trong Két được mã hóa trực tiếp trên máy bằng chuẩn AES-GCM, khóa bảo vệ dẫn xuất từ mã PIN riêng (4 đến 12 chữ số) qua PBKDF2-HMAC-SHA256 kết hợp vùng lưu trữ khóa phần cứng của hệ điều hành (iOS Keychain chỉ cho phép truy cập khi thiết bị đã mở khóa và không sao lưu sang máy khác; Android Keystore trên Android). Ảnh xem trước mặc định ở trạng thái làm mờ, kèm dấu thời gian, mã kiểm chứng toàn vẹn SHA-256 và ghi chú ngữ cảnh. Dữ liệu trong Két không tự tải lên máy chủ nếu học sinh chưa chủ động đính kèm vào báo cáo hoặc xuất gói PDF. Nếu quên mã PIN Két hoặc gỡ ứng dụng trước khi xuất tệp, dữ liệu mã hóa cục bộ không thể khôi phục từ máy chủ.',
            'Giới hạn đính kèm và chặn nội dung nhạy cảm dưới 18 tuổi: mỗi hồ sơ báo cáo chấp nhận tối đa 20 tệp đính kèm với dung lượng không vượt quá 5 MiB mỗi tệp; máy chủ tự tính hoặc đối chiếu mã SHA-256 và kiểm tra định dạng thực tế của tệp. Với tệp vượt quá 5 MiB từ Két trên điện thoại, ứng dụng tự chuyển sang chỉ gửi mã SHA-256 kèm mô tả. Đối với báo cáo thuộc nhóm ảnh hoặc video nhạy cảm, hoặc có dấu hiệu nội dung thân mật của người dưới 18 tuổi, máy chủ không ghi tệp gốc lên bộ nhớ lưu trữ, chỉ giữ mã SHA-256 cùng ghi chú mô tả và chuyển thẳng hồ sơ vào Làn Đỏ.',
            'Phân làn tự động và thời hạn phản hồi mục tiêu: mức ưu tiên được xác định dựa trên loại sự việc, câu trả lời đánh giá rủi ro (nguy hiểm tức thời, lặp lại nhiều lần, ảnh hưởng giấc ngủ hoặc sợ đến trường, hay chỉ lưu hồ sơ) và bộ phân tích tín hiệu tiếng Việt. Mốc 15 phút của Làn Đỏ áp dụng cố định cho nguy hiểm tức thời, tự hại hoặc đe dọa phát tán ảnh nhạy cảm. Mốc mặc định 4 giờ (240 phút) cho Làn Cam và 24 giờ (1.440 phút) cho Làn Vàng có thể được từng trường cấu hình theo giờ làm việc và lịch trực thực tế. Làn Xanh lưu mốc thời gian không gắn hạn phản hồi cố định, nhưng tự nâng lên Làn Đỏ nếu tin nhắn trao đổi sau đó xuất hiện tín hiệu nguy hiểm mới.',
            'AI đồng hành và nguyên tắc không lưu hội thoại: phiên trò chuyện với AI chỉ lưu tạm trong bộ nhớ RAM của máy chủ tối đa 30 phút và không quá 12 lượt mỗi phiên, không ghi xuống cơ sở dữ liệu lâu dài và tắt hoàn toàn cơ chế lưu hoặc dùng dữ liệu học sinh để huấn luyện mô hình. Mọi lượt nhắn đi qua ba lớp kiểm soát gồm tiền kiểm khủng hoảng xuyên lượt (bao gồm nội dung chia nhỏ qua nhiều câu), định tuyến kỹ năng giữ bình tĩnh (thở chậm 4-4-6, định tâm 5-4-3-2-1, tập cách phản hồi) và hậu kiểm nội dung trả lời. Khi xuất hiện dấu hiệu tự hại hoặc nguy cơ khẩn cấp, hệ thống xóa ngữ cảnh phiên ngay lập tức, dừng gọi mô hình AI và hiển thị hướng dẫn an toàn tĩnh cùng Tổng đài 111.',
            'Quyền kiểm soát dữ liệu và tùy chỉnh kín đáo: việc ghi nhận cảm xúc và Nhìn lại 2 tuần hoàn toàn tự nguyện, không gắn chuỗi ngày liên tiếp hay điểm thưởng để tránh gây áp lực duy trì. Học sinh có thể đổi nhãn nút báo nhanh, đặt biệt danh riêng cho AI (tối đa 40 ký tự) và bật nhắc nhở hằng ngày bằng thông báo trung tính, không hiển thị tên người gửi hay nội dung tin nhắn trên màn hình khóa. Học sinh có quyền tự đóng hoặc xóa vĩnh viễn hồ sơ báo cáo do chính mình gửi kèm tệp đính kèm trên máy chủ; hồ sơ đã đóng sẽ khóa mọi thao tác nhắn tin thêm.',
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
};

export default FOOTER_COPY_VI;
