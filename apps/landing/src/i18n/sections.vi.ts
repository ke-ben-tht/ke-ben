import type { SectionMessages } from './types';

export const SECTION_MESSAGES_VI: SectionMessages = {
    showcase: {
        sectionLabel: 'Màn hình ứng dụng',
        playVideo: 'Phát video minh họa',
        pauseVideo: 'Tạm dừng video minh họa',
        replayVideo: 'Xem lại video minh họa',
        items: [
            {
                id: 'mobile',
                orientation: 'portrait',
                src: '/media/ios-intro.mp4',
                poster: '/media/ios-intro-poster.webp',
                title: 'Kín đáo trên điện thoại',
                body: 'Khóa bằng mã PIN hoặc sinh trắc học, tự che màn hình khi thoát ứng dụng và giữ ảnh bằng chứng mã hóa trên máy.',
                alt: 'Bản ghi màn hình ứng dụng Kề Bên trên điện thoại',
            },
            {
                id: 'student',
                orientation: 'landscape',
                src: '/media/web-student.mp4',
                poster: '/media/web-student-poster.webp',
                title: 'Cảm xúc và AI đồng hành',
                body: 'Ghi lại tâm trạng mỗi ngày, làm bài Nhìn lại 2 tuần khi cần và trò chuyện ngắn với AI mà không lưu lịch sử.',
                alt: 'Bản ghi màn hình theo dõi cảm xúc Kề Bên',
            },
            {
                id: 'report',
                orientation: 'landscape',
                src: '/media/web-report.mp4',
                poster: '/media/web-report-poster.webp',
                title: 'Báo cáo ẩn danh',
                body: 'Chọn sự việc, trả lời ba câu hỏi ngắn để xếp mức ưu tiên và trao đổi hai chiều qua mã KB riêng.',
                alt: 'Bản ghi luồng gửi báo cáo ẩn danh trên Kề Bên',
            },
        ],
    },
    lanes: {
        heading: 'Bốn mức ưu tiên',
        columns: {
            tier: 'Mức độ',
            response: 'Phản hồi',
            scope: 'Áp dụng cho',
        },
        items: [
            {
                id: 'red',
                label: 'Làn Đỏ',
                responseTime: '15 phút',
                detail: 'Nguy hiểm tức thời, tự hại hoặc bị đe dọa phát tán ảnh nhạy cảm; mở ngay Tổng đài 111.',
            },
            {
                id: 'orange',
                label: 'Làn Cam',
                responseTime: '4 giờ',
                detail: 'Bạo lực thân thể, hẹn đánh hoặc bị bắt nạt lặp lại gây mất ngủ, sợ đến trường.',
            },
            {
                id: 'yellow',
                label: 'Làn Vàng',
                responseTime: '24 giờ',
                detail: 'Bắt nạt trên mạng, bị cô lập hoặc người chứng kiến báo hộ bạn.',
            },
            {
                id: 'green',
                label: 'Làn Xanh',
                responseTime: 'Lưu hồ sơ',
                detail: 'Ghi lại mốc thời gian làm bằng chứng; tự nâng mức khi tình huống xấu hơn.',
            },
        ],
    },
    roles: {
        heading: 'Ai thấy gì',
        description: 'Kề Bên không phải ứng dụng giám sát. Mỗi nhóm chỉ tiếp cận đúng phần thông tin cần thiết để hỗ trợ.',
        items: [
            {
                id: 'student',
                title: 'Học sinh',
                body: 'Tự giữ mã khóa 4 số, lịch sử cảm xúc, kết quả Nhìn lại 2 tuần và Két bằng chứng trên máy. Khi gửi báo cáo, tài khoản chỉ hiển thị bằng mã ẩn danh KB-XXXXXXXX.',
            },
            {
                id: 'counselor',
                title: 'Tư vấn viên',
                body: 'Tiếp nhận hàng đợi 4 làn, nhắn tin hai chiều qua mã KB và xác minh ban đầu. Không thấy danh tính thật của người gửi.',
            },
            {
                id: 'school',
                title: 'Nhà trường',
                body: 'Chỉ xem các vụ việc đã chuyển tuyến cần can thiệp tại trường, cùng bản đồ nhiệt ẩn danh khi có từ 10 học sinh tham gia trở lên. Mọi lượt mở hồ sơ đều lưu nhật ký kiểm toán.',
            },
        ],
    },
    workflow: {
        heading: 'Sau khi gửi báo cáo',
        src: '/media/web-workflow.mp4',
        poster: '/media/web-workflow-poster.webp',
        alt: 'Bản ghi màn hình quy trình xử lý sau khi gửi báo cáo trên Kề Bên',
        stepsNavLabel: 'Các bước sau khi gửi báo cáo',
        items: [
            {
                stepNumber: '01',
                title: 'Nhận mã vụ việc',
                body: 'Hệ thống cấp một mã KB riêng và xếp vào làn ưu tiên dựa trên ba câu hỏi ngắn về mức độ rủi ro.',
                startSeconds: 0,
                endSeconds: 4.5,
            },
            {
                stepNumber: '02',
                title: 'Trao đổi hai chiều',
                body: 'Tư vấn viên phản hồi trực tiếp trong khung chat của vụ việc. Học sinh giữ ẩn danh và chỉ chọn gặp trực tiếp khi sẵn sàng.',
                startSeconds: 4.5,
                endSeconds: 9,
            },
            {
                stepNumber: '03',
                title: 'Xác minh và phối hợp',
                body: 'Báo cáo không tự động chuyển thành hình thức kỷ luật. Khi cần can thiệp tại trường hoặc gặp gia đình, tư vấn viên chuyển phần thông tin cần thiết sang đầu mối nhà trường.',
                startSeconds: 9,
                endSeconds: 13.5,
            },
            {
                stepNumber: '04',
                title: 'Đóng hồ sơ có kết quả',
                body: 'Vụ việc chỉ đóng khi đã ghi rõ kết quả xử lý. Học sinh cũng có quyền tự đóng hoặc xóa vĩnh viễn hồ sơ mình đã gửi.',
                startSeconds: 13.5,
                endSeconds: 18,
            },
        ],
    },
    boundaries: {
        heading: 'Giới hạn nói rõ từ đầu',
        items: [
            {
                id: 'safety',
                title: 'Không giữ bí mật tuyệt đối khi có nguy hiểm',
                body: 'Nếu báo cáo hoặc cuộc trò chuyện có dấu hiệu tự hại, bị xâm hại hoặc đe dọa trực tiếp đến tính mạng, hệ thống ưu tiên chuyển sang người lớn phụ trách và mở ngay Tổng đài 111.',
            },
            {
                id: 'ai',
                title: 'Không lưu hội thoại AI',
                body: 'Cuộc trò chuyện với AI đồng hành chỉ giữ tạm trong bộ nhớ phiên, không ghi vào cơ sở dữ liệu và không dùng để huấn luyện mô hình. AI không chẩn đoán bệnh lý hay thay thế chuyên gia tâm lý.',
            },
            {
                id: 'sensitive',
                title: 'Không lưu ảnh nhạy cảm dưới 18 tuổi lên máy chủ',
                body: 'Khi báo cáo thuộc nhóm này, máy chủ không ghi tệp gốc, chỉ lưu mã kiểm chứng SHA-256 cùng ghi chú mô tả và chuyển thẳng sang Làn Đỏ.',
            },
            {
                id: 'voluntary',
                title: 'Không gắn chuỗi ngày hay điểm thưởng',
                body: 'Ghi nhận cảm xúc và Nhìn lại 2 tuần hoàn toàn tự nguyện để tránh tạo thêm áp lực duy trì.',
            },
        ],
    },
    faq: {
        heading: 'Câu hỏi thường gặp',
        items: [
            {
                id: 'witness',
                question: 'Em chỉ chứng kiến bạn bị bắt nạt thì có báo được không?',
                answer: 'Có. Kề Bên có nhánh riêng để báo hộ bạn và gợi ý cách hỗ trợ an toàn mà không cần đối đầu một mình.',
            },
            {
                id: 'privacy',
                question: 'Nếu có người cầm điện thoại của em thì sao?',
                answer: 'Ứng dụng khóa bằng mã PIN 4 số hoặc sinh trắc học, tự che màn hình khi chuyển ứng dụng và tự khóa sau 20 giây ở nền. Học sinh cũng có thể đổi tên nút báo nhanh và đặt thông báo nhắc hằng ngày bằng câu chữ trung tính.',
            },
            {
                id: 'vault',
                question: 'Bằng chứng trong Két có tự tải lên mạng không?',
                answer: 'Không. Ảnh và tệp trong Két được mã hóa trên máy bằng mã PIN riêng và chỉ gửi đi khi học sinh chủ động đính kèm vào báo cáo hoặc xuất gói PDF.',
            },
            {
                id: 'join',
                question: 'Tham gia Kề Bên bằng cách nào?',
                answer: 'Học sinh đăng ký bằng mã mời do trường tham gia thí điểm cấp. Kề Bên hiện ở giai đoạn thử nghiệm nội bộ trước khi triển khai thí điểm tại trường THCS và THPT.',
            },
        ],
    },
    download: {
        headline: 'Tải Kề Bên',
        inDevelopmentTooltip: 'Ứng dụng vẫn đang trong quá trình hoàn thiện',
        inDevelopmentStatus: 'Đang hoàn thiện cho đợt thí điểm sắp tới — liên kết tải sẽ mở khi phát hành.',
        downloads: [
            { id: 'ios', label: 'iOS', sublabel: 'Tải cho' },
            { id: 'android', label: 'Android', sublabel: 'Tải cho' },
            { id: 'web', label: 'Web', sublabel: 'Mở trên' },
        ],
    },
};

export default SECTION_MESSAGES_VI;
