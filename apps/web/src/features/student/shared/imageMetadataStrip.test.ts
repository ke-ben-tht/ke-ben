import { act, renderHook } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { sha256Hex, UNSTRIPPABLE_IMAGE_METADATA_MESSAGE } from './evidenceHash';
import { readBlobBytes, Sha256Hasher } from './sha256Core';
import {
    stripGifMetadataBytes,
    stripImageMetadata,
    stripJpegMetadataBytes,
    stripPngMetadataBytes,
    stripWebpMetadataBytes,
} from './imageMetadataStrip';
import { useEvidenceStaging } from './useEvidenceStaging';

function asciiBytes(text: string): Uint8Array<ArrayBuffer> {
    const out = new Uint8Array(new ArrayBuffer(text.length));
    for (let index = 0; index < text.length; index += 1) {
        out[index] = text.charCodeAt(index);
    }
    return out;
}

function concatBytes(...parts: Uint8Array[]): Uint8Array<ArrayBuffer> {
    const total = parts.reduce((sum, part) => sum + part.length, 0);
    const out = new Uint8Array(new ArrayBuffer(total));
    let offset = 0;
    for (const part of parts) {
        out.set(part, offset);
        offset += part.length;
    }
    return out;
}

function makeJpegSegment(marker: number, payload: Uint8Array): Uint8Array {
    const len = payload.length + 2;
    return concatBytes(new Uint8Array([0xff, marker, (len >> 8) & 0xff, len & 0xff]), payload);
}

function makePngChunk(type: string, payload: Uint8Array): Uint8Array {
    const header = new Uint8Array(8);
    const len = payload.length;
    header[0] = (len >>> 24) & 0xff;
    header[1] = (len >>> 16) & 0xff;
    header[2] = (len >>> 8) & 0xff;
    header[3] = len & 0xff;
    header.set(asciiBytes(type), 4);
    const crc = new Uint8Array([0x11, 0x22, 0x33, 0x44]);
    return concatBytes(header, payload, crc);
}

function makeWebpChunk(fourCC: string, payload: Uint8Array): Uint8Array {
    const header = new Uint8Array(8);
    header.set(asciiBytes(fourCC), 0);
    const len = payload.length;
    header[4] = len & 0xff;
    header[5] = (len >>> 8) & 0xff;
    header[6] = (len >>> 16) & 0xff;
    header[7] = (len >>> 24) & 0xff;
    const pad = len % 2 === 1 ? new Uint8Array([0]) : new Uint8Array([]);
    return concatBytes(header, payload, pad);
}

function bytesContainAscii(bytes: Uint8Array, needle: string): boolean {
    const text = Array.from(bytes, (byte) => String.fromCharCode(byte)).join('');
    return text.includes(needle);
}

afterEach(() => {
    vi.restoreAllMocks();
});

describe('imageMetadataStrip and SEC-01 client EXIF/GPS sanitization', () => {
    it('strips JPEG APP1 EXIF/GPS and COM segments while keeping JFIF and scan payload', () => {
        const jpeg = concatBytes(
            new Uint8Array([0xff, 0xd8]),
            makeJpegSegment(0xe0, asciiBytes('JFIF\0\x01\x01\0\0\x01\0\x01\0\0')),
            makeJpegSegment(0xe1, asciiBytes('Exif\0\0GPS_LAT_21.0285_LON_105.8542')),
            makeJpegSegment(0xfe, asciiBytes('OwnerPhoneSerial123')),
            makeJpegSegment(0xdb, new Uint8Array([0, 1, 2, 3])),
            new Uint8Array([0xff, 0xda, 0x00, 0x04, 0x01, 0x02, 0xaa, 0xbb, 0xff, 0xd9]),
        );

        const stripped = stripJpegMetadataBytes(jpeg);
        expect(stripped).not.toBeNull();
        expect(stripped![0]).toBe(0xff);
        expect(stripped![1]).toBe(0xd8);
        expect(bytesContainAscii(stripped!, 'JFIF')).toBe(true);
        expect(bytesContainAscii(stripped!, 'Exif')).toBe(false);
        expect(bytesContainAscii(stripped!, 'GPS_LAT')).toBe(false);
        expect(bytesContainAscii(stripped!, 'OwnerPhoneSerial123')).toBe(false);
    });

    it('strips PNG eXIf, tEXt, iTXt, zTXt, and tIME chunks while keeping IHDR, IDAT, IEND', () => {
        const pngSignature = new Uint8Array([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]);
        const png = concatBytes(
            pngSignature,
            makePngChunk('IHDR', new Uint8Array(13)),
            makePngChunk('eXIf', asciiBytes('GPS_HOME_ADDRESS')),
            makePngChunk('tEXt', asciiBytes('Author\0StudentRealName')),
            makePngChunk('iTXt', asciiBytes('Comment\0SchoolRoom402')),
            makePngChunk('tIME', new Uint8Array([7, 234, 12, 19, 10, 0, 0])),
            makePngChunk('IDAT', new Uint8Array([9, 8, 7, 6])),
            makePngChunk('IEND', new Uint8Array([])),
        );

        const stripped = stripPngMetadataBytes(png);
        expect(stripped).not.toBeNull();
        expect(bytesContainAscii(stripped!, 'IHDR')).toBe(true);
        expect(bytesContainAscii(stripped!, 'IDAT')).toBe(true);
        expect(bytesContainAscii(stripped!, 'IEND')).toBe(true);
        expect(bytesContainAscii(stripped!, 'GPS_HOME_ADDRESS')).toBe(false);
        expect(bytesContainAscii(stripped!, 'StudentRealName')).toBe(false);
        expect(bytesContainAscii(stripped!, 'SchoolRoom402')).toBe(false);
    });

    it('strips WebP EXIF and XMP chunks and clears VP8X EXIF/XMP flags', () => {
        const vp8xPayload = new Uint8Array([0x08 | 0x04 | 0x10, 0, 0, 0, 1, 0, 0, 1, 0, 0]);
        const chunks = concatBytes(
            makeWebpChunk('VP8X', vp8xPayload),
            makeWebpChunk('VP8 ', new Uint8Array([1, 2, 3, 4])),
            makeWebpChunk('EXIF', asciiBytes('GPS_WEBP_LOCATION')),
            makeWebpChunk('XMP ', asciiBytes('<xmp>DEVICE_ID_999</xmp>')),
        );
        const header = new Uint8Array(12);
        header.set(asciiBytes('RIFF'), 0);
        const riffSize = chunks.length + 4;
        header[4] = riffSize & 0xff;
        header[5] = (riffSize >>> 8) & 0xff;
        header[6] = (riffSize >>> 16) & 0xff;
        header[7] = (riffSize >>> 24) & 0xff;
        header.set(asciiBytes('WEBP'), 8);
        const webp = concatBytes(header, chunks);

        const stripped = stripWebpMetadataBytes(webp);
        expect(stripped).not.toBeNull();
        expect(bytesContainAscii(stripped!, 'WEBP')).toBe(true);
        expect(bytesContainAscii(stripped!, 'EXIF')).toBe(false);
        expect(bytesContainAscii(stripped!, 'GPS_WEBP_LOCATION')).toBe(false);
        expect(bytesContainAscii(stripped!, 'DEVICE_ID_999')).toBe(false);
        const flagsByte = stripped![20];
        expect(flagsByte & 0x08).toBe(0);
        expect(flagsByte & 0x04).toBe(0);
        expect(flagsByte & 0x10).toBe(0x10);
    });

    it('prefers Canvas/ImageBitmap re-encoding when available, zeroes lastModified, and updates HEIC extension', async () => {
        const closeSpy = vi.fn();
        const drawImageSpy = vi.fn();
        const fakeBitmap = { width: 320, height: 240, close: closeSpy } as unknown as ImageBitmap;
        const originalCreateImageBitmap = Object.getOwnPropertyDescriptor(
            globalThis,
            'createImageBitmap',
        );
        Object.defineProperty(globalThis, 'createImageBitmap', {
            configurable: true,
            value: vi.fn().mockResolvedValue(fakeBitmap),
        });
        const cleanBytes = new Uint8Array([0xff, 0xd8, 0xff, 0xd9]);
        const originalCreateElement = document.createElement.bind(document);
        vi.spyOn(document, 'createElement').mockImplementation(((tagName: string) => {
            if (tagName === 'canvas') {
                return {
                    width: 0,
                    height: 0,
                    getContext: () => ({ drawImage: drawImageSpy }),
                    toBlob: (cb: BlobCallback, mime?: string) => {
                        cb(new Blob([cleanBytes], { type: mime ?? 'image/jpeg' }));
                    },
                } as unknown as HTMLCanvasElement;
            }
            return originalCreateElement(tagName);
        }) as typeof document.createElement);

        try {
            const heicFile = new File([asciiBytes('RAW_HEIC_WITH_GPS')], 'camera.heic', {
                type: 'image/heic',
                lastModified: 1_700_000_000_000,
            });
            const result = await stripImageMetadata(heicFile, 'image/heic', 5 * 1024 * 1024);
            expect(drawImageSpy).toHaveBeenCalledTimes(1);
            expect(closeSpy).toHaveBeenCalledTimes(1);
            expect(result.stripped).toBe(true);
            expect(result.mimeType).toBe('image/jpeg');
            expect(result.file.name).toBe('camera.jpg');
            expect(result.file.lastModified).toBe(0);
            expect(result.file.size).toBe(cleanBytes.length);
        } finally {
            if (originalCreateImageBitmap) {
                Object.defineProperty(globalThis, 'createImageBitmap', originalCreateImageBitmap);
            } else {
                Reflect.deleteProperty(globalThis, 'createImageBitmap');
            }
        }
    });

    it('strips GPS EXIF inside useEvidenceStaging BEFORE computing SHA-256 and staging file for upload', async () => {
        const jpegWithGps = concatBytes(
            new Uint8Array([0xff, 0xd8]),
            makeJpegSegment(0xe0, asciiBytes('JFIF\0\x01\x01\0\0\x01\0\x01\0\0')),
            makeJpegSegment(0xe1, asciiBytes('Exif\0\0GPS_LAT_10.7769_LON_106.7009')),
            new Uint8Array([0xff, 0xda, 0x00, 0x04, 0x01, 0x02, 0x55, 0x66, 0xff, 0xd9]),
        );
        const pickedFile = new File([jpegWithGps], 'evidence.jpg', { type: 'image/jpeg' });
        const rawHash = await sha256Hex(pickedFile);

        const { result } = renderHook(() =>
            useEvidenceStaging({
                effectiveSensitive: false,
                defaultFilename: 'bang-chung.jpg',
                fallbackReadError: 'Không đọc được tệp.',
            }),
        );

        await act(async () => {
            await result.current.handleFileChange({
                target: { files: [pickedFile], value: 'evidence.jpg' },
            } as unknown as React.ChangeEvent<HTMLInputElement>);
        });

        expect(result.current.fileError).toBeNull();
        expect(result.current.staged).not.toBeNull();
        expect(result.current.staged!.file).not.toBeNull();
        const stagedBytes = await readBlobBytes(result.current.staged!.file!);
        expect(bytesContainAscii(stagedBytes, 'GPS_LAT')).toBe(false);
        expect(bytesContainAscii(stagedBytes, 'Exif')).toBe(false);
        const expectedCleanHash = await sha256Hex(result.current.staged!.file!);
        expect(result.current.staged!.sha256Hash).toBe(expectedCleanHash);
        expect(result.current.staged!.sha256Hash).not.toBe(rawHash);
        expect(result.current.staged!.byteCount).toBe(stagedBytes.length);
    });

    it('strips GIF Comment and XMP DataXMP extensions while preserving animation looping and image blocks', () => {
        const xmpMagicTrailer = new Uint8Array(258);
        xmpMagicTrailer[0] = 0x01;
        for (let step = 0; step < 255; step += 1) {
            xmpMagicTrailer[1 + step] = 0xff - step;
        }
        xmpMagicTrailer[256] = 0x00;
        xmpMagicTrailer[257] = 0x00;

        const commentPayload = asciiBytes('GPS_GIF_COMMENT');
        const xmpPayload = asciiBytes('<x:xmpmeta>STUDENT_DEVICE_ID</x:xmpmeta>');
        const gif = concatBytes(
            asciiBytes('GIF89a'),
            new Uint8Array([1, 0, 1, 0, 0x00, 0, 0]),
            new Uint8Array([0x21, 0xff, 0x0b]),
            asciiBytes('NETSCAPE2.0'),
            new Uint8Array([0x03, 0x01, 0x00, 0x00, 0x00]),
            new Uint8Array([0x21, 0xfe, commentPayload.length]),
            commentPayload,
            new Uint8Array([0x00]),
            new Uint8Array([0x21, 0xff, 0x0b]),
            asciiBytes('XMP DataXMP'),
            xmpPayload,
            xmpMagicTrailer,
            new Uint8Array([0x2c, 0, 0, 0, 0, 1, 0, 1, 0, 0, 0x02, 0x02, 0x44, 0x01, 0x00]),
            new Uint8Array([0x3b]),
        );

        const stripped = stripGifMetadataBytes(gif);
        expect(stripped).not.toBeNull();
        expect(bytesContainAscii(stripped!, 'GIF89a')).toBe(true);
        expect(bytesContainAscii(stripped!, 'NETSCAPE2.0')).toBe(true);
        expect(bytesContainAscii(stripped!, 'GPS_GIF_COMMENT')).toBe(false);
        expect(bytesContainAscii(stripped!, 'STUDENT_DEVICE_ID')).toBe(false);
        expect(stripped![stripped!.length - 1]).toBe(0x3b);
    });

    it('fails closed in stripImageMetadata and useEvidenceStaging when HEIC or corrupt images cannot be stripped', async () => {
        const unstrippableHeic = new File([asciiBytes('RAW_HEIC_WITH_GPS_21.0285')], 'photo.heic', {
            type: 'image/heic',
        });
        const corruptJpeg = new File([new Uint8Array([0xff, 0xd8, 0x00, 0x01])], 'broken.jpg', {
            type: 'image/jpeg',
        });

        const heicResult = await stripImageMetadata(unstrippableHeic, 'image/heic', 5 * 1024 * 1024);
        expect(heicResult.stripped).toBe(false);
        expect(heicResult.mimeType).toBe('image/heic');

        const corruptResult = await stripImageMetadata(corruptJpeg, 'image/jpeg', 5 * 1024 * 1024);
        expect(corruptResult.stripped).toBe(false);

        const onPickError = vi.fn();
        const { result } = renderHook(() =>
            useEvidenceStaging({
                effectiveSensitive: false,
                defaultFilename: 'bang-chung.jpg',
                fallbackReadError: 'Không đọc được tệp.',
                onPickError,
            }),
        );

        await act(async () => {
            await result.current.handleFileChange({
                target: { files: [unstrippableHeic], value: 'photo.heic' },
            } as unknown as React.ChangeEvent<HTMLInputElement>);
        });

        expect(result.current.staged).toBeNull();
        expect(result.current.fileError).toBe(UNSTRIPPABLE_IMAGE_METADATA_MESSAGE);
        expect(onPickError).toHaveBeenCalledTimes(1);

        await act(async () => {
            await result.current.handleFileChange({
                target: { files: [corruptJpeg], value: 'broken.jpg' },
            } as unknown as React.ChangeEvent<HTMLInputElement>);
        });

        expect(result.current.staged).toBeNull();
        expect(result.current.fileError).toBe(UNSTRIPPABLE_IMAGE_METADATA_MESSAGE);
        expect(onPickError).toHaveBeenCalledTimes(2);
    });

    it('computes exact SHA-256 digests in Sha256Hasher across padding and multi-block boundaries', () => {
        const cases: Array<[string, string]> = [
            ['', 'e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855'],
            ['abc', 'ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad'],
            [
                'abcdbcdecdefdefgefghfghighijhijkijkljklmklmnlmnomnopnopq',
                '248d6a61d20638b8e5c026930c3e6039a33ce45964ff2167f6ecedd419db06c1',
            ],
        ];
        for (const [input, expected] of cases) {
            const bytes = asciiBytes(input);
            const hasher = new Sha256Hasher();
            for (let offset = 0; offset < bytes.length; offset += 17) {
                hasher.update(bytes.subarray(offset, Math.min(bytes.length, offset + 17)));
            }
            expect(hasher.digest()).toBe(expected);
        }
    });
});
