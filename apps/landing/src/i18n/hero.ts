import type { HeroMessages, Locale } from './types';

export const HERO_MESSAGES: Record<Locale, HeroMessages> = {
    vi: {
        meta: {
            title: 'Kề Bên · Vòng tròn an toàn cho học sinh',
            description: 'Kề Bên giúp học sinh báo cáo ẩn danh, lưu bằng chứng tại chỗ và nhận hỗ trợ kịp thời.',
        },
        nav: {
            skipToMain: 'Chuyển tới nội dung chính',
            homeAriaLabel: 'Kề Bên, về trang chủ',
            devlogsLabel: 'Devlogs',
            backHomeLabel: 'Trang chủ',
            languageLabel: 'Chọn ngôn ngữ',
            themeToDark: 'Chuyển sang giao diện tối',
            themeToLight: 'Chuyển sang giao diện sáng',
        },
        hero: {
            title: 'Không ai phải đối mặt một mình.',
            subtitle: 'An toàn và kín đáo để lên tiếng.',
            shieldButtonAriaLabel: 'Chạm vào linh vật khiên Kề Bên',
            scrollPrompt: 'Cuộn xuống',
        },
        recovery: {
            sectionsMessage: 'Không thể tải phần nội dung bên dưới. Vui lòng thử tải lại.',
            footerMessage: 'Không thể tải ghi chú và chân trang.',
            devlogsMessage: 'Không thể tải trang Devlogs. Vui lòng thử tải lại.',
            retryLabel: 'Thử lại',
            hotlineLabel: 'Khẩn cấp: gọi Tổng đài 111 (24/7, miễn phí)',
        },
    },
    en: {
        meta: {
            title: 'Kề Bên · Safe support for students',
            description: 'Anonymous reporting, encrypted local evidence, and timely student support.',
        },
        nav: {
            skipToMain: 'Skip to main content',
            homeAriaLabel: 'Kề Bên, back to home',
            devlogsLabel: 'Devlogs',
            backHomeLabel: 'Home',
            languageLabel: 'Select language',
            themeToDark: 'Switch to dark theme',
            themeToLight: 'Switch to light theme',
        },
        hero: {
            title: 'No student should face it alone.',
            subtitle: 'Quiet, private support for students.',
            shieldButtonAriaLabel: 'Interact with the Kề Bên shield mascot',
            scrollPrompt: 'Scroll',
        },
        recovery: {
            sectionsMessage: 'Could not load the sections below. Please try again.',
            footerMessage: 'Could not load disclosures and footer.',
            devlogsMessage: 'Could not load the Devlogs page. Please try again.',
            retryLabel: 'Try again',
            hotlineLabel: 'Emergency: call Hotline 111 (24/7, toll-free)',
        },
    },
};
