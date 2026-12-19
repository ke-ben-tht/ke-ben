import { readBlobBytes } from './sha256Core';

const MAX_CANVAS_EDGE = 4096;
const MAX_CANVAS_PIXELS = 16_777_216;
const JPEG_QUALITIES = [0.92, 0.84, 0.74] as const;

const PNG_SIGNATURE = new Uint8Array([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]);
const STRIPPED_PNG_CHUNK_TYPES: ReadonlySet<string> = new Set([
    'eXIf',
    'tEXt',
    'iTXt',
    'zTXt',
    'tIME',
]);

function createAbortError(): DOMException {
    return new DOMException('Aborted', 'AbortError');
}

function assertNotAborted(signal?: AbortSignal): void {
    if (signal?.aborted) {
        throw createAbortError();
    }
}

function concatChunks(chunks: Uint8Array[]): Uint8Array<ArrayBuffer> {
    let totalLength = 0;
    for (const chunk of chunks) {
        totalLength += chunk.length;
    }
    const output = new Uint8Array(new ArrayBuffer(totalLength));
    let offset = 0;
    for (const chunk of chunks) {
        output.set(chunk, offset);
        offset += chunk.length;
    }
    return output;
}

function readAscii(bytes: Uint8Array, start: number, length: number): string {
    let result = '';
    for (let index = 0; index < length; index += 1) {
        result += String.fromCharCode(bytes[start + index]);
    }
    return result;
}

function readUint32BE(bytes: Uint8Array, offset: number): number {
    return (
        ((bytes[offset] << 24) |
            (bytes[offset + 1] << 16) |
            (bytes[offset + 2] << 8) |
            bytes[offset + 3]) >>>
        0
    );
}

function readUint32LE(bytes: Uint8Array, offset: number): number {
    return (
        (bytes[offset] |
            (bytes[offset + 1] << 8) |
            (bytes[offset + 2] << 16) |
            (bytes[offset + 3] << 24)) >>>
        0
    );
}

function writeUint32LE(bytes: Uint8Array, offset: number, value: number): void {
    bytes[offset] = value & 0xff;
    bytes[offset + 1] = (value >>> 8) & 0xff;
    bytes[offset + 2] = (value >>> 16) & 0xff;
    bytes[offset + 3] = (value >>> 24) & 0xff;
}

export function stripJpegMetadataBytes(bytes: Uint8Array): Uint8Array<ArrayBuffer> | null {
    if (bytes.length < 4 || bytes[0] !== 0xff || bytes[1] !== 0xd8) {
        return null;
    }
    const kept: Uint8Array[] = [bytes.subarray(0, 2)];
    let offset = 2;
    while (offset < bytes.length) {
        if (bytes[offset] !== 0xff) {
            return null;
        }
        const markerStart = offset;
        while (offset < bytes.length && bytes[offset] === 0xff) {
            offset += 1;
        }
        if (offset >= bytes.length) {
            return null;
        }
        const marker = bytes[offset];
        offset += 1;
        if (marker === 0xd9) {
            kept.push(new Uint8Array([0xff, 0xd9]));
            return concatChunks(kept);
        }
        if (marker === 0xda) {
            kept.push(bytes.subarray(markerStart));
            return concatChunks(kept);
        }
        if ((marker >= 0xd0 && marker <= 0xd8) || marker === 0x01) {
            kept.push(new Uint8Array([0xff, marker]));
            continue;
        }
        if (offset + 2 > bytes.length) {
            return null;
        }
        const segmentLength = (bytes[offset] << 8) | bytes[offset + 1];
        if (segmentLength < 2 || offset + segmentLength > bytes.length) {
            return null;
        }
        const segmentEnd = offset + segmentLength;
        const isMetadataSegment = (marker >= 0xe1 && marker <= 0xef) || marker === 0xfe;
        if (!isMetadataSegment) {
            kept.push(bytes.subarray(markerStart, segmentEnd));
        }
        offset = segmentEnd;
    }
    return concatChunks(kept);
}

export function stripPngMetadataBytes(bytes: Uint8Array): Uint8Array<ArrayBuffer> | null {
    if (bytes.length < PNG_SIGNATURE.length) {
        return null;
    }
    for (let index = 0; index < PNG_SIGNATURE.length; index += 1) {
        if (bytes[index] !== PNG_SIGNATURE[index]) {
            return null;
        }
    }
    const kept: Uint8Array[] = [bytes.subarray(0, PNG_SIGNATURE.length)];
    let offset = PNG_SIGNATURE.length;
    while (offset + 12 <= bytes.length) {
        const dataLength = readUint32BE(bytes, offset);
        const chunkType = readAscii(bytes, offset + 4, 4);
        const chunkEnd = offset + 12 + dataLength;
        if (chunkEnd > bytes.length) {
            return null;
        }
        if (!STRIPPED_PNG_CHUNK_TYPES.has(chunkType)) {
            kept.push(bytes.subarray(offset, chunkEnd));
        }
        offset = chunkEnd;
        if (chunkType === 'IEND') {
            break;
        }
    }
    return concatChunks(kept);
}

export function stripWebpMetadataBytes(bytes: Uint8Array): Uint8Array<ArrayBuffer> | null {
    if (
        bytes.length < 12 ||
        readAscii(bytes, 0, 4) !== 'RIFF' ||
        readAscii(bytes, 8, 4) !== 'WEBP'
    ) {
        return null;
    }
    const keptChunks: Uint8Array[] = [];
    let payloadSize = 4;
    let offset = 12;
    while (offset + 8 <= bytes.length) {
        const chunkId = readAscii(bytes, offset, 4);
        const chunkSize = readUint32LE(bytes, offset + 4);
        const paddedSize = chunkSize + (chunkSize & 1);
        const chunkEnd = offset + 8 + paddedSize;
        if (chunkEnd > bytes.length) {
            return null;
        }
        if (chunkId !== 'EXIF' && chunkId !== 'XMP ') {
            const slice = bytes.slice(offset, chunkEnd);
            if (chunkId === 'VP8X' && chunkSize >= 10) {
                slice[8] &= ~(0x08 | 0x04);
            }
            keptChunks.push(slice);
            payloadSize += slice.length;
        }
        offset = chunkEnd;
    }
    const header = new Uint8Array(12);
    header.set([0x52, 0x49, 0x46, 0x46], 0);
    writeUint32LE(header, 4, payloadSize);
    header.set([0x57, 0x45, 0x42, 0x50], 8);
    return concatChunks([header, ...keptChunks]);
}

function replaceExtensionForMime(filename: string, originalMime: string, nextMime: string): string {
    if (!filename || originalMime === nextMime) {
        return filename;
    }
    const ext =
        nextMime === 'image/png' ? '.png' : nextMime === 'image/webp' ? '.webp' : '.jpg';
    const dotIndex = filename.lastIndexOf('.');
    const base = dotIndex > 0 ? filename.slice(0, dotIndex) : filename;
    return `${base}${ext}`;
}

function computeBoundedCanvasSize(
    sourceWidth: number,
    sourceHeight: number,
): { width: number; height: number } {
    let width = Math.max(1, Math.round(sourceWidth));
    let height = Math.max(1, Math.round(sourceHeight));
    const maxDim = Math.max(width, height);
    if (maxDim > MAX_CANVAS_EDGE) {
        const edgeScale = MAX_CANVAS_EDGE / maxDim;
        width = Math.max(1, Math.round(width * edgeScale));
        height = Math.max(1, Math.round(height * edgeScale));
    }
    const pixelCount = width * height;
    if (pixelCount > MAX_CANVAS_PIXELS) {
        const areaScale = Math.sqrt(MAX_CANVAS_PIXELS / pixelCount);
        width = Math.max(1, Math.round(width * areaScale));
        height = Math.max(1, Math.round(height * areaScale));
    }
    return { width, height };
}

interface DecodedRasterImage {
    source: CanvasImageSource;
    width: number;
    height: number;
    release: () => void;
}

async function decodeImageForCanvas(
    file: File,
    signal?: AbortSignal,
): Promise<DecodedRasterImage | null> {
    assertNotAborted(signal);
    if (typeof createImageBitmap === 'function') {
        try {
            const bitmap = await createImageBitmap(file, { imageOrientation: 'from-image' });
            if (signal?.aborted) {
                bitmap.close();
                throw createAbortError();
            }
            if (bitmap.width > 0 && bitmap.height > 0) {
                return {
                    source: bitmap,
                    width: bitmap.width,
                    height: bitmap.height,
                    release: () => bitmap.close(),
                };
            }
            bitmap.close();
        } catch (error) {
            if (error instanceof DOMException && error.name === 'AbortError') {
                throw error;
            }
            try {
                const bitmap = await createImageBitmap(file);
                if (signal?.aborted) {
                    bitmap.close();
                    throw createAbortError();
                }
                if (bitmap.width > 0 && bitmap.height > 0) {
                    return {
                        source: bitmap,
                        width: bitmap.width,
                        height: bitmap.height,
                        release: () => bitmap.close(),
                    };
                }
                bitmap.close();
            } catch (fallbackError) {
                if (fallbackError instanceof DOMException && fallbackError.name === 'AbortError') {
                    throw fallbackError;
                }
            }
        }
    }

    if (
        typeof Image === 'undefined' ||
        typeof URL === 'undefined' ||
        typeof URL.createObjectURL !== 'function'
    ) {
        return null;
    }

    const objectUrl = URL.createObjectURL(file);
    try {
        const image = await new Promise<HTMLImageElement | null>((resolve, reject) => {
            if (signal?.aborted) {
                reject(createAbortError());
                return;
            }
            const element = new Image();
            let settled = false;
            const timeoutId =
                typeof window !== 'undefined' && typeof window.setTimeout === 'function'
                    ? window.setTimeout(() => {
                          if (settled) return;
                          settled = true;
                          element.onload = null;
                          element.onerror = null;
                          signal?.removeEventListener('abort', handleAbort);
                          resolve(null);
                      }, 3000)
                    : null;
            const clearDecodeTimeout = () => {
                if (timeoutId !== null) {
                    window.clearTimeout(timeoutId);
                }
            };
            const handleAbort = () => {
                if (settled) return;
                settled = true;
                clearDecodeTimeout();
                element.onload = null;
                element.onerror = null;
                reject(createAbortError());
            };
            signal?.addEventListener('abort', handleAbort, { once: true });
            element.onload = () => {
                if (settled) return;
                settled = true;
                clearDecodeTimeout();
                signal?.removeEventListener('abort', handleAbort);
                resolve(element);
            };
            element.onerror = () => {
                if (settled) return;
                settled = true;
                clearDecodeTimeout();
                signal?.removeEventListener('abort', handleAbort);
                resolve(null);
            };
            element.src = objectUrl;
        });
        if (!image || image.naturalWidth <= 0 || image.naturalHeight <= 0) {
            return null;
        }
        return {
            source: image,
            width: image.naturalWidth,
            height: image.naturalHeight,
            release: () => {
                image.src = '';
            },
        };
    } finally {
        URL.revokeObjectURL(objectUrl);
    }
}

function canvasToBlob(
    canvas: HTMLCanvasElement,
    mimeType: string,
    quality?: number,
): Promise<Blob | null> {
    if (typeof canvas.toBlob !== 'function') {
        return Promise.resolve(null);
    }
    return new Promise((resolve) => {
        try {
            canvas.toBlob((blob) => resolve(blob), mimeType, quality);
        } catch {
            resolve(null);
        }
    });
}

async function reencodeImageViaCanvas(
    file: File,
    normalizedMime: string,
    maxBytes: number,
    signal?: AbortSignal,
): Promise<{ file: File; mimeType: string } | null> {
    if (typeof document === 'undefined' || typeof document.createElement !== 'function') {
        return null;
    }
    const canvas = document.createElement('canvas');
    if (typeof canvas.toBlob !== 'function') {
        return null;
    }
    let context: CanvasRenderingContext2D | null = null;
    try {
        context = canvas.getContext('2d');
    } catch {
        return null;
    }
    if (!context) {
        return null;
    }

    const decoded = await decodeImageForCanvas(file, signal);
    if (!decoded) {
        return null;
    }

    try {
        assertNotAborted(signal);
        const { width, height } = computeBoundedCanvasSize(decoded.width, decoded.height);
        canvas.width = width;
        canvas.height = height;
        context.drawImage(decoded.source, 0, 0, width, height);
    } finally {
        decoded.release();
    }

    try {
        let encodedBlob: Blob | null = null;
        let outputMime = normalizedMime;

        if (normalizedMime === 'image/png') {
            const pngBlob = await canvasToBlob(canvas, 'image/png');
            assertNotAborted(signal);
            if (pngBlob && pngBlob.size > 0 && pngBlob.size <= maxBytes) {
                encodedBlob = pngBlob;
                outputMime = 'image/png';
            }
        } else if (normalizedMime === 'image/webp') {
            const webpBlob = await canvasToBlob(canvas, 'image/webp', 0.92);
            assertNotAborted(signal);
            if (
                webpBlob &&
                webpBlob.size > 0 &&
                webpBlob.type === 'image/webp' &&
                webpBlob.size <= maxBytes
            ) {
                encodedBlob = webpBlob;
                outputMime = 'image/webp';
            }
        }

        if (!encodedBlob) {
            for (const quality of JPEG_QUALITIES) {
                const jpegBlob = await canvasToBlob(canvas, 'image/jpeg', quality);
                assertNotAborted(signal);
                if (jpegBlob && jpegBlob.size > 0) {
                    encodedBlob = jpegBlob;
                    outputMime = 'image/jpeg';
                    if (jpegBlob.size <= maxBytes) {
                        break;
                    }
                }
            }
        }

        if (!encodedBlob || encodedBlob.size === 0) {
            return null;
        }
        const nextName = replaceExtensionForMime(file.name, normalizedMime, outputMime);
        return {
            file: new File([encodedBlob], nextName, { type: outputMime, lastModified: 0 }),
            mimeType: outputMime,
        };
    } finally {
        canvas.width = 0;
        canvas.height = 0;
    }
}

export async function stripImageMetadata(
    file: File,
    normalizedMime: string,
    maxBytes: number,
    signal?: AbortSignal,
): Promise<{ file: File; mimeType: string }> {
    assertNotAborted(signal);
    const canvasResult = await reencodeImageViaCanvas(file, normalizedMime, maxBytes, signal);
    if (canvasResult) {
        return canvasResult;
    }
    assertNotAborted(signal);
    const bytes = await readBlobBytes(file);
    assertNotAborted(signal);

    const strippedJpeg = stripJpegMetadataBytes(bytes);
    if (strippedJpeg) {
        return {
            file: new File([strippedJpeg], file.name, { type: 'image/jpeg', lastModified: 0 }),
            mimeType: 'image/jpeg',
        };
    }
    const strippedPng = stripPngMetadataBytes(bytes);
    if (strippedPng) {
        return {
            file: new File([strippedPng], file.name, { type: 'image/png', lastModified: 0 }),
            mimeType: 'image/png',
        };
    }
    const strippedWebp = stripWebpMetadataBytes(bytes);
    if (strippedWebp) {
        return {
            file: new File([strippedWebp], file.name, { type: 'image/webp', lastModified: 0 }),
            mimeType: 'image/webp',
        };
    }

    return { file, mimeType: normalizedMime };
}
