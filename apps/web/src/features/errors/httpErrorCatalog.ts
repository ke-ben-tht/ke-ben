export type HttpErrorStatus = 400 | 401 | 403 | 404 | 429 | 500 | 502 | 503;

export type HttpErrorGroup = '4xx' | '5xx';

export interface HttpErrorMeta {
    status: HttpErrorStatus;
    group: HttpErrorGroup;
    title: string;
    description: string;
    primaryAction: 'home' | 'retry';
    primaryLabel: string;
}

const HTTP_ERROR_CATALOG: Record<HttpErrorStatus, HttpErrorMeta> = {
    400: {
        status: 400,
        group: '4xx',
        title: 'Yêu cầu không hợp lệ',
        description: 'Liên kết hoặc dữ liệu gửi lên chưa đúng định dạng.',
        primaryAction: 'home',
        primaryLabel: 'Về trang chính',
    },
    401: {
        status: 401,
        group: '4xx',
        title: 'Phiên đăng nhập đã hết hạn',
        description: 'Đăng nhập lại để tiếp tục.',
        primaryAction: 'home',
        primaryLabel: 'Đăng nhập lại',
    },
    403: {
        status: 403,
        group: '4xx',
        title: 'Không có quyền truy cập',
        description: 'Tài khoản của bạn không được phép mở trang này.',
        primaryAction: 'home',
        primaryLabel: 'Về trang chính',
    },
    404: {
        status: 404,
        group: '4xx',
        title: 'Không tìm thấy trang',
        description: 'Đường dẫn không tồn tại hoặc đã thay đổi.',
        primaryAction: 'home',
        primaryLabel: 'Về trang chính',
    },
    429: {
        status: 429,
        group: '4xx',
        title: 'Thao tác quá nhanh',
        description: 'Chờ một lát rồi thử lại.',
        primaryAction: 'retry',
        primaryLabel: 'Thử lại',
    },
    500: {
        status: 500,
        group: '5xx',
        title: 'Lỗi máy chủ',
        description: 'Hệ thống gặp trục trặc. Thử lại sau vài giây.',
        primaryAction: 'retry',
        primaryLabel: 'Thử lại',
    },
    502: {
        status: 502,
        group: '5xx',
        title: 'Không kết nối được máy chủ',
        description: 'Phản hồi từ máy chủ bị gián đoạn.',
        primaryAction: 'retry',
        primaryLabel: 'Thử lại',
    },
    503: {
        status: 503,
        group: '5xx',
        title: 'Dịch vụ tạm gián đoạn',
        description: 'Hệ thống đang bảo trì hoặc quá tải.',
        primaryAction: 'retry',
        primaryLabel: 'Thử lại',
    },
};

const SUPPORTED_STATUS_SET = new Set<number>([400, 401, 403, 404, 429, 500, 502, 503]);

export function normalizeHttpErrorStatus(status: number): HttpErrorStatus {
    if (SUPPORTED_STATUS_SET.has(status)) {
        return status as HttpErrorStatus;
    }
    if (status >= 500) {
        return 500;
    }
    return 404;
}

export function getHttpErrorMeta(status: number): HttpErrorMeta {
    return HTTP_ERROR_CATALOG[normalizeHttpErrorStatus(status)];
}

export function resolveErrorStatusFromPath(pathname: string): HttpErrorStatus | null {
    const cleaned = pathname.replace(/\/+$/, '') || '/';
    if (cleaned === '/' || cleaned === '/index.html') {
        return null;
    }

    const explicitMatch = cleaned.match(/^\/(?:errors\/)?(400|401|403|404|429|500|502|503)$/);
    if (explicitMatch) {
        return Number(explicitMatch[1]) as HttpErrorStatus;
    }

    return 404;
}
