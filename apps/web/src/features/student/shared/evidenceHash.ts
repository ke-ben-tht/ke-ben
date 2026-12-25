import {
    SHA256_STREAM_CHUNK_BYTES,
    SHA256_YIELD_SLICE_BYTES,
    Sha256Hasher,
    readBlobBytes,
} from './sha256Core';
import type { Sha256WorkerResponse } from './sha256.worker';

export const SAFE_IMAGE_MIME_TYPES: ReadonlySet<string> = new Set([
    'image/jpeg',
    'image/png',
    'image/webp',
    'image/gif',
    'image/heic',
    'image/heif',
]);

export const SAFE_VIDEO_MIME_TYPES: ReadonlySet<string> = new Set([
    'video/mp4',
    'video/quicktime',
    'video/webm',
    'video/x-m4v',
]);

const EXTENSION_TO_SAFE_MIME: Readonly<Record<string, string>> = {
    '.jpg': 'image/jpeg',
    '.jpeg': 'image/jpeg',
    '.png': 'image/png',
    '.webp': 'image/webp',
    '.gif': 'image/gif',
    '.heic': 'image/heic',
    '.heif': 'image/heif',
    '.mp4': 'video/mp4',
    '.mov': 'video/quicktime',
    '.webm': 'video/webm',
    '.m4v': 'video/x-m4v',
};

const MIME_TYPE_ALIASES: Readonly<Record<string, string>> = {
    'image/jpg': 'image/jpeg',
    'image/apng': 'image/png',
    'image/heic-sequence': 'image/heic',
    'image/heif-sequence': 'image/heif',
};

export function resolveSafeMediaMimeType(file: Pick<File, 'type' | 'name'>): string {
    const rawType = file.type.split(';', 1)[0].trim().toLowerCase();
    if (rawType) {
        return MIME_TYPE_ALIASES[rawType] ?? rawType;
    }
    const lowerName = file.name.trim().toLowerCase();
    const dotIndex = lowerName.lastIndexOf('.');
    if (dotIndex === -1) {
        return '';
    }
    return EXTENSION_TO_SAFE_MIME[lowerName.slice(dotIndex)] ?? '';
}

export function formatByteCount(byteCount: number): string {
    if (byteCount < 1024 * 1024) {
        return `${Math.max(1, Math.round(byteCount / 1024))} KB`;
    }
    return `${(byteCount / (1024 * 1024)).toFixed(1).replace('.', ',')} MB`;
}

export const SAFE_MEDIA_ACCEPT = [...SAFE_IMAGE_MIME_TYPES, ...SAFE_VIDEO_MIME_TYPES].join(',');

export const MAX_EVIDENCE_UPLOAD_BYTES = 5 * 1024 * 1024;
export const MAX_SENSITIVE_HASH_BYTES = 100 * 1024 * 1024;
export const SENSITIVE_FILE_TOO_LARGE_MESSAGE =
    'Tệp quá lớn để tạo mã SHA-256 trên trình duyệt (tối đa 100 MB).';
export const SENSITIVE_PRIVACY_REMINDER =
    'Không tải ảnh/video nhạy cảm dưới 18 tuổi lên máy chủ. Hệ thống chỉ lưu mô tả và xác thực tệp.';
export const DROPPED_SENSITIVE_FILE_MESSAGE =
    'Tệp cũ chỉ lưu xác thực, không có tệp gốc. Chọn lại ảnh nếu cần gửi tệp gốc.';
export const UNSTRIPPABLE_IMAGE_METADATA_MESSAGE =
    'Không thể xóa dữ liệu ẩn (EXIF/GPS) khỏi ảnh này. Đổi ảnh sang JPG/PNG hoặc chỉ gửi mã xác thực SHA-256.';

const WEBCRYPTO_MAX_DIRECT_BYTES = 8 * 1024 * 1024;

function createHashAbortError(): DOMException {
    return new DOMException('Aborted', 'AbortError');
}

function isAbortError(error: unknown): boolean {
    return error instanceof Error && error.name === 'AbortError';
}

function assertNotAborted(signal?: AbortSignal): void {
    if (signal?.aborted) {
        throw createHashAbortError();
    }
}

function yieldToMainThread(): Promise<void> {
    return new Promise((resolve) => {
        if (typeof window !== 'undefined' && typeof window.setTimeout === 'function') {
            window.setTimeout(resolve, 0);
        } else {
            setTimeout(resolve, 0);
        }
    });
}

function sha256BlobInWorker(blob: Blob, signal?: AbortSignal): Promise<string | null> {
    if (typeof Worker !== 'function') {
        return Promise.resolve(null);
    }
    return new Promise<string | null>((resolve, reject) => {
        if (signal?.aborted) {
            reject(createHashAbortError());
            return;
        }
        let worker: Worker;
        try {
            worker = new Worker(new URL('./sha256.worker.ts', import.meta.url), {
                type: 'module',
            });
        } catch {
            resolve(null);
            return;
        }
        let settled = false;
        const cleanup = () => {
            signal?.removeEventListener('abort', handleAbort);
            try {
                worker.terminate();
            } catch {
            }
        };
        const handleAbort = () => {
            if (settled) return;
            settled = true;
            cleanup();
            reject(createHashAbortError());
        };
        signal?.addEventListener('abort', handleAbort, { once: true });
        worker.addEventListener('message', (event: MessageEvent<Sha256WorkerResponse>) => {
            if (settled) return;
            settled = true;
            cleanup();
            if (event.data.type === 'result') {
                resolve(event.data.digest);
            } else {
                reject(new Error(event.data.message));
            }
        });
        const handleWorkerFailure = () => {
            if (settled) return;
            settled = true;
            cleanup();
            resolve(null);
        };
        worker.addEventListener('error', handleWorkerFailure);
        worker.addEventListener('messageerror', handleWorkerFailure);
        try {
            worker.postMessage({ blob });
        } catch {
            handleWorkerFailure();
        }
    });
}

async function hashBytesYielding(
    hasher: Sha256Hasher,
    bytes: Uint8Array,
    signal?: AbortSignal,
    hasMoreChunks = false,
): Promise<void> {
    for (let cursor = 0; cursor < bytes.length; cursor += SHA256_YIELD_SLICE_BYTES) {
        assertNotAborted(signal);
        const end = Math.min(cursor + SHA256_YIELD_SLICE_BYTES, bytes.length);
        hasher.update(bytes.subarray(cursor, end));
        if (end < bytes.length || hasMoreChunks) {
            await yieldToMainThread();
        }
    }
}

async function sha256BlobStreaming(blob: Blob, signal?: AbortSignal): Promise<string> {
    assertNotAborted(signal);
    const hasher = new Sha256Hasher();
    if (typeof blob.slice !== 'function' || blob.size <= SHA256_STREAM_CHUNK_BYTES) {
        const bytes = await readBlobBytes(blob);
        await hashBytesYielding(hasher, bytes, signal, false);
        assertNotAborted(signal);
        return hasher.digest();
    }
    for (let offset = 0; offset < blob.size; offset += SHA256_STREAM_CHUNK_BYTES) {
        assertNotAborted(signal);
        const end = Math.min(offset + SHA256_STREAM_CHUNK_BYTES, blob.size);
        const chunkBytes = await readBlobBytes(blob.slice(offset, end));
        await hashBytesYielding(hasher, chunkBytes, signal, end < blob.size);
    }
    assertNotAborted(signal);
    return hasher.digest();
}

export async function sha256Hex(blob: Blob, signal?: AbortSignal): Promise<string> {
    assertNotAborted(signal);
    if (blob.size > MAX_SENSITIVE_HASH_BYTES) {
        throw new Error(SENSITIVE_FILE_TOO_LARGE_MESSAGE);
    }
    if (
        blob.size <= WEBCRYPTO_MAX_DIRECT_BYTES &&
        typeof crypto !== 'undefined' &&
        crypto.subtle &&
        typeof crypto.subtle.digest === 'function'
    ) {
        const bytes = await readBlobBytes(blob);
        assertNotAborted(signal);
        try {
            const digest = await crypto.subtle.digest('SHA-256', bytes);
            assertNotAborted(signal);
            return Array.from(new Uint8Array(digest), (byte) => byte.toString(16).padStart(2, '0')).join('');
        } catch (error) {
            if (isAbortError(error)) {
                throw error;
            }
        }
    }
    if (blob.size > SHA256_YIELD_SLICE_BYTES) {
        const workerDigest = await sha256BlobInWorker(blob, signal);
        if (workerDigest !== null) {
            return workerDigest;
        }
    }
    return sha256BlobStreaming(blob, signal);
}
