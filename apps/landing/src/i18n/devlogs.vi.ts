import type { DevlogsBundleCopy } from './types';

export const DEVLOGS_MESSAGES_VI: DevlogsBundleCopy = {
    meta: {
        title: 'Devlogs · Kề Bên',
        description: 'Ghi chép quá trình làm ứng dụng Kề Bên và cách thiết kế biểu tượng chiếc khiên 01.',
    },
    title: 'Devlogs',
    backToHome: 'Về trang chủ',
    backToTop: 'Về đầu trang',
    entryOne: {
        id: 'devlog-1',
        number: 'Devlog #01',
        title: 'Vì sao bọn mình làm Kề Bên',
        paragraphs: [
            'Bắt nạt hay bạo lực học đường nhiều khi bắt đầu từ vài lời trêu chọc trên lớp rồi kéo dài sang cả nhóm chat, mạng xã hội. Gặp chuyện như vậy, không ít bạn đành giữ im lặng vì ngại kể, sợ làm lớn chuyện hoặc chẳng biết nhờ ai giúp.',
            'Vì thế bọn mình làm Kề Bên, một góc nhỏ an toàn và dễ dùng ngay trong điện thoại của học sinh. Ở đó, các bạn có thể lên tiếng ẩn danh khi cần, lưu bằng chứng gọn gàng, check-in cảm xúc mỗi ngày và luôn có người lắng nghe, hỗ trợ kịp lúc để không ai phải đối mặt một mình.',
        ],
    },
    entryTwo: {
        id: 'devlog-2',
        number: 'Devlog #02',
        title: 'Quy trình thiết kế icon ứng dụng',
        paragraphs: [
            'Nếu bạn nhìn kỹ logo Kề Bên và thắc mắc sao hai mắt của chiếc khiên lại là số 0 với số 1, đây là lý do bọn mình vẽ ra bạn ấy.',
            'Phần khung ngoài là chiếc khiên, gợi sự che chở và an tâm. Bọn mình không muốn logo trông quá cứng nhắc hay như một công cụ kiểm soát, nên thêm một nụ cười ở giữa cho gần gũi và nhẹ nhàng hơn. Dù sau khi phác thảo xong, mình vẫn thấy nhìn cái khiên giống cái mặt nạ hơn.',
            'Đôi mắt số 0 và 1 lấy cảm hứng từ mã nhị phân của thế giới số. Bắt nạt học đường bây giờ thường kéo dài từ lớp học lên mạng xã hội, và Kề Bên cũng là một ứng dụng công nghệ đồng hành cùng học sinh. Ghép hai con số đó với nụ cười, chiếc khiên vừa có nét công nghệ, vừa giữ được vẻ thân thiện đúng như tên gọi Kề Bên.',
            'Màu xanh dương và trắng cũng được chọn vì khá đơn giản: dịu mắt, rõ ràng và tạo cảm giác bình tĩnh mỗi khi mở app.',
        ],
        iconGrid: {
            ariaLabel: 'Sơ đồ lưới dựng biểu tượng ứng dụng Kề Bên trên khung 1024 nhân 1024',
            stagesNavLabel: 'Các bước dựng biểu tượng',
            gridToggleLabel: 'Hiện lưới',
            specSummary: '1024 × 1024 · lưới 64 px · squircle r = 224 · khiên 576 × 666 · nét khoét 34 / 36 px',
            stages: [
                {
                    id: 'grid',
                    stepNumber: '01',
                    label: 'Lưới & khung',
                    caption: 'Khung 1024 × 1024 chia lưới 16 × 16, bo squircle r = 224 cùng ba vòng tròn định tâm và vùng an toàn 576 × 666.',
                },
                {
                    id: 'shield',
                    stepNumber: '02',
                    label: 'Khối khiên',
                    caption: 'Đường cong đối xứng qua trục x = 512 với hai cung vai bậc hai và hai cạnh dưới bậc ba, dời nhẹ tâm xuống +5 px cho cân mắt.',
                },
                {
                    id: 'cutout',
                    stepNumber: '03',
                    label: 'Mắt 01 & nụ cười',
                    caption: 'Số 0 và số 1 cao đúng 134 px (y = 394 đến 528), khoét âm bản xuyên qua thân khiên cùng nụ cười ở y = 604.',
                },
                {
                    id: 'final',
                    stepNumber: '04',
                    label: 'Hoàn thiện',
                    caption: 'Phủ dải xanh lam #0B338C đến #0D6EFD và thân khiên trắng sáng, có thể bật tắt lớp lưới để kiểm tra tỷ lệ.',
                },
            ],
        },
    },
};

export default DEVLOGS_MESSAGES_VI;
