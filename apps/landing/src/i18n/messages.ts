export type Locale = 'vi' | 'en';
export type LaneId = 'red' | 'orange' | 'yellow' | 'green';
export type ShowcaseOrientation = 'portrait' | 'landscape';

export interface ShowcaseItem {
    id: 'mobile' | 'student' | 'report';
    orientation: ShowcaseOrientation;
    src: string;
    poster: string;
    title: string;
    body: string;
    alt: string;
}

export interface LaneItem {
    id: LaneId;
    label: string;
    sla: string;
    detail: string;
}

export interface RoleItem {
    id: 'student' | 'counselor' | 'school';
    title: string;
    body: string;
}

export interface WorkflowStep {
    step: string;
    title: string;
    body: string;
}

export interface BoundaryItem {
    id: 'safety' | 'ai' | 'sensitive' | 'voluntary';
    title: string;
    body: string;
}

export interface FaqItem {
    id: 'witness' | 'privacy' | 'vault' | 'join';
    question: string;
    answer: string;
}

export interface LandingMessages {
    meta: {
        title: string;
        description: string;
    };
    nav: {
        skipToMain: string;
        homeAria: string;
        languageLabel: string;
        themeToDark: string;
        themeToLight: string;
    };
    hero: {
        title: string;
        subtitle: string;
        shieldHint: string;
        shieldButtonAria: string;
        scrollPrompt: string;
    };
    showcase: {
        sectionLabel: string;
        items: readonly ShowcaseItem[];
    };
    roles: {
        heading: string;
        lead: string;
        items: readonly RoleItem[];
    };
    lanes: {
        heading: string;
        columns: {
            tier: string;
            response: string;
            scope: string;
        };
        items: readonly LaneItem[];
    };
    workflow: {
        heading: string;
        items: readonly WorkflowStep[];
    };
    boundaries: {
        heading: string;
        items: readonly BoundaryItem[];
    };
    faq: {
        heading: string;
        items: readonly FaqItem[];
    };
    footer: {
        backToTop: string;
        contactAria: string;
    };
}

export const MESSAGES: Record<Locale, LandingMessages> = {
    vi: {
        meta: {
            title: 'Kề Bên · Vòng tròn an toàn cho học sinh',
            description: 'Kề Bên giúp học sinh báo cáo ẩn danh, lưu bằng chứng tại chỗ và nhận hỗ trợ kịp thời.',
        },
        nav: {
            skipToMain: 'Chuyển tới nội dung chính',
            homeAria: 'Kề Bên, về đầu trang',
            languageLabel: 'Chọn ngôn ngữ',
            themeToDark: 'Chuyển sang giao diện tối',
            themeToLight: 'Chuyển sang giao diện sáng',
        },
        hero: {
            title: 'Không ai phải đối mặt một mình.',
            subtitle: 'An toàn và kín đáo để lên tiếng.',
            shieldHint: 'Chạm vào khiên để thử phản ứng',
            shieldButtonAria: 'Chạm vào linh vật khiên Kề Bên',
            scrollPrompt: 'Cuộn xuống',
        },
        showcase: {
            sectionLabel: 'Màn hình ứng dụng',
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
                    body: 'Ghi lại tâm trạng mỗi ngày, tự kiểm tra WHO-5 khi cần và trò chuyện ngắn với AI mà không lưu lịch sử.',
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
                    sla: '15 phút',
                    detail: 'Nguy hiểm tức thời, tự hại hoặc bị đe dọa phát tán ảnh nhạy cảm; mở ngay Tổng đài 111.',
                },
                {
                    id: 'orange',
                    label: 'Làn Cam',
                    sla: '4 giờ',
                    detail: 'Bạo lực thân thể, hẹn đánh hoặc bị bắt nạt lặp lại gây mất ngủ, sợ đến trường.',
                },
                {
                    id: 'yellow',
                    label: 'Làn Vàng',
                    sla: '24 giờ',
                    detail: 'Bắt nạt trên mạng, bị cô lập hoặc người chứng kiến báo hộ bạn.',
                },
                {
                    id: 'green',
                    label: 'Làn Xanh',
                    sla: 'Lưu hồ sơ',
                    detail: 'Ghi lại mốc thời gian làm bằng chứng; tự nâng mức khi tình huống xấu hơn.',
                },
            ],
        },
        roles: {
            heading: 'Ai thấy gì',
            lead: 'Kề Bên không phải ứng dụng giám sát. Mỗi nhóm chỉ tiếp cận đúng phần thông tin cần thiết để hỗ trợ.',
            items: [
                {
                    id: 'student',
                    title: 'Học sinh',
                    body: 'Tự giữ mã khóa 4 số, lịch sử cảm xúc, kết quả WHO-5 và Két bằng chứng trên máy. Khi gửi báo cáo, tài khoản chỉ hiển thị bằng mã ẩn danh KB-XXXXXXXX.',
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
            items: [
                {
                    step: '01',
                    title: 'Nhận mã vụ việc',
                    body: 'Hệ thống cấp một mã KB riêng và xếp vào làn ưu tiên dựa trên ba câu hỏi ngắn về mức độ rủi ro.',
                },
                {
                    step: '02',
                    title: 'Trao đổi hai chiều',
                    body: 'Tư vấn viên phản hồi trực tiếp trong khung chat của vụ việc. Học sinh giữ ẩn danh và chỉ chọn gặp trực tiếp khi sẵn sàng.',
                },
                {
                    step: '03',
                    title: 'Xác minh và phối hợp',
                    body: 'Báo cáo không tự động chuyển thành hình thức kỷ luật. Khi cần can thiệp tại trường hoặc gặp gia đình, tư vấn viên chuyển phần thông tin cần thiết sang đầu mối nhà trường.',
                },
                {
                    step: '04',
                    title: 'Đóng hồ sơ có kết quả',
                    body: 'Vụ việc chỉ đóng khi đã ghi rõ kết quả xử lý. Học sinh cũng có quyền tự đóng hoặc xóa vĩnh viễn hồ sơ mình đã gửi.',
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
                    body: 'Check-in cảm xúc và bảng hỏi WHO-5 hoàn toàn tự nguyện để tránh tạo thêm áp lực duy trì.',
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
        footer: {
            backToTop: 'Về đầu trang',
            contactAria: 'Thông tin liên hệ',
        },
    },
    en: {
        meta: {
            title: 'Kề Bên · Safe support for students',
            description: 'Anonymous reporting, encrypted local evidence, and timely student support.',
        },
        nav: {
            skipToMain: 'Skip to main content',
            homeAria: 'Kề Bên, back to top',
            languageLabel: 'Select language',
            themeToDark: 'Switch to dark theme',
            themeToLight: 'Switch to light theme',
        },
        hero: {
            title: 'No student should face it alone.',
            subtitle: 'Quiet, private support for students.',
            shieldHint: 'Tap the shield to say hello',
            shieldButtonAria: 'Interact with the Kề Bên shield mascot',
            scrollPrompt: 'Scroll',
        },
        showcase: {
            sectionLabel: 'App preview',
            items: [
                {
                    id: 'mobile',
                    orientation: 'portrait',
                    src: '/media/ios-intro.mp4',
                    poster: '/media/ios-intro-poster.webp',
                    title: 'Private on your phone',
                    body: 'Locks with a PIN or biometrics, hides the screen when you switch apps, and keeps evidence encrypted on your device.',
                    alt: 'Screen recording of the Kề Bên mobile app',
                },
                {
                    id: 'student',
                    orientation: 'landscape',
                    src: '/media/web-student.mp4',
                    poster: '/media/web-student-poster.webp',
                    title: 'Mood check-in and AI companion',
                    body: 'Log how you feel in seconds, take a WHO-5 check-in when you want, or talk with an AI companion that keeps no chat history.',
                    alt: 'Screen recording of Kề Bên student mood check-in',
                },
                {
                    id: 'report',
                    orientation: 'landscape',
                    src: '/media/web-report.mp4',
                    poster: '/media/web-report-poster.webp',
                    title: 'Anonymous reporting',
                    body: 'Pick what happened, answer three short questions to set urgency, and reply privately with a KB code.',
                    alt: 'Screen recording of the Kề Bên anonymous report flow',
                },
            ],
        },
        lanes: {
            heading: 'Four priority lanes',
            columns: {
                tier: 'Lane',
                response: 'Response',
                scope: 'Covers',
            },
            items: [
                {
                    id: 'red',
                    label: 'Red Lane',
                    sla: '15 min',
                    detail: 'Immediate danger, self-harm, or threatened exposure of intimate media; opens Hotline 111 right away.',
                },
                {
                    id: 'orange',
                    label: 'Orange Lane',
                    sla: '4 hours',
                    detail: 'Physical assault, planned ambushes, or repeated bullying affecting sleep or school attendance.',
                },
                {
                    id: 'yellow',
                    label: 'Yellow Lane',
                    sla: '24 hours',
                    detail: 'Online harassment, exclusion, or a bystander reporting on a friend\'s behalf.',
                },
                {
                    id: 'green',
                    label: 'Green Lane',
                    sla: 'Record',
                    detail: 'Saves a timestamped log as evidence; escalates if later messages show higher risk.',
                },
            ],
        },
        roles: {
            heading: 'Who sees what',
            lead: 'Kề Bên is not a monitoring app. Each group only sees what is needed to help.',
            items: [
                {
                    id: 'student',
                    title: 'Students',
                    body: 'Keep your 4-digit passcode, mood history, WHO-5 scores, and Evidence Vault on your device. Reports appear only under an anonymous KB-XXXXXXXX code.',
                },
                {
                    id: 'counselor',
                    title: 'Counselors',
                    body: 'Review the four-lane queue, reply two-way through the KB code, and verify reports without seeing the student\'s real identity.',
                },
                {
                    id: 'school',
                    title: 'School staff',
                    body: 'Only view escalated cases that need on-campus follow-up, plus anonymous heatmaps once at least 10 students participate. Every case view is written to an audit log.',
                },
            ],
        },
        workflow: {
            heading: 'What happens after a report',
            items: [
                {
                    step: '01',
                    title: 'Receive a case code',
                    body: 'The app assigns a private KB code and places the report into a priority lane from three short risk questions.',
                },
                {
                    step: '02',
                    title: 'Reply two-way',
                    body: 'A counselor responds directly inside the case thread. Students stay anonymous and only meet in person when they choose to.',
                },
                {
                    step: '03',
                    title: 'Verify and coordinate',
                    body: 'Reports never trigger automatic punishment. When on-campus support or family contact is needed, the counselor shares only the necessary details with the school contact.',
                },
                {
                    step: '04',
                    title: 'Close with a recorded outcome',
                    body: 'A case closes only with a written outcome. Students can also close or permanently delete their own reports at any time.',
                },
            ],
        },
        boundaries: {
            heading: 'Clear boundaries from the start',
            items: [
                {
                    id: 'safety',
                    title: 'No strict secrecy in immediate danger',
                    body: 'When a report or message shows self-harm, abuse, or immediate physical threat, the system prioritizes adult intervention and opens Hotline 111 right away.',
                },
                {
                    id: 'ai',
                    title: 'No saved AI chat history',
                    body: 'AI companion turns stay only in temporary session memory, are never written to a database, and are never used to train models. The AI does not diagnose or replace a professional.',
                },
                {
                    id: 'sensitive',
                    title: 'No under-18 intimate media stored on servers',
                    body: 'For reports involving intimate media of anyone under 18, the server refuses to store the raw file, records only the SHA-256 hash and note, and routes the case straight to Red Lane.',
                },
                {
                    id: 'voluntary',
                    title: 'No streaks or reward points',
                    body: 'Daily mood check-ins and WHO-5 self-checks are completely voluntary so students never feel pressured to keep a streak.',
                },
            ],
        },
        faq: {
            heading: 'Common questions',
            items: [
                {
                    id: 'witness',
                    question: 'Can I report if I only witnessed a friend being bullied?',
                    answer: 'Yes. Kề Bên includes a dedicated bystander path to report on a friend\'s behalf and see safe ways to help without confronting anyone alone.',
                },
                {
                    id: 'privacy',
                    question: 'What if someone else picks up my phone?',
                    answer: 'The app locks with a 4-digit PIN or biometrics, hides its screen in the app switcher, and locks automatically after 20 seconds in the background. You can also rename the quick-report button and use neutral reminder wording.',
                },
                {
                    id: 'vault',
                    question: 'Does the Evidence Vault upload my files automatically?',
                    answer: 'No. Photos and files in the Vault stay encrypted on your device with a separate PIN and are only sent when you attach them to a report or export a PDF pack.',
                },
                {
                    id: 'join',
                    question: 'How do students join Kề Bên?',
                    answer: 'Students register with an invite code issued by a participating school. Kề Bên is currently in internal testing ahead of middle and high school pilots.',
                },
            ],
        },
        footer: {
            backToTop: 'Top',
            contactAria: 'Contact information',
        },
    },
};
