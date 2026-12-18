const FRIEND_QR_PREFIX_PATTERN = /^keben:\/\/friend\//i;
const VALID_FRIEND_CODE_PATTERN = /^[A-Z0-9][A-Z0-9_-]{1,31}$/;
const EXPLICIT_FRIEND_QR_CODE_PATTERN = /^FR-[A-Z0-9]{4,29}$/;

export function encodeFriendQRPayload(friendCode: string): string {
    return `keben://friend/${friendCode.trim().toUpperCase()}`;
}

export function parseFriendCodeInput(raw: string): string | null {
    const trimmed = raw.trim();
    if (!trimmed) {
        return null;
    }
    const stripped = trimmed
        .replace(FRIEND_QR_PREFIX_PATTERN, '')
        .trim()
        .replace(/\/+$/, '')
        .trim();
    const normalized = stripped.toUpperCase();
    if (!VALID_FRIEND_CODE_PATTERN.test(normalized)) {
        return null;
    }
    return normalized;
}

export function parseFriendQRPayload(raw: string): string | null {
    const trimmed = raw.trim();
    if (!trimmed) {
        return null;
    }
    if (FRIEND_QR_PREFIX_PATTERN.test(trimmed)) {
        const stripped = trimmed
            .replace(FRIEND_QR_PREFIX_PATTERN, '')
            .trim()
            .replace(/\/+$/, '')
            .trim();
        const normalized = stripped.toUpperCase();
        if (!VALID_FRIEND_CODE_PATTERN.test(normalized)) {
            return null;
        }
        return normalized;
    }
    const normalized = trimmed.replace(/\/+$/, '').trim().toUpperCase();
    if (!EXPLICIT_FRIEND_QR_CODE_PATTERN.test(normalized)) {
        return null;
    }
    return normalized;
}
