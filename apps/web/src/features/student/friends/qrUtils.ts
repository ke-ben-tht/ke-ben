import { create as createQRCode } from 'qrcode';
import { encodeFriendQRPayload } from '../shared/friendCode';
export { encodeFriendQRPayload, parseFriendCodeInput, parseFriendQRPayload } from '../shared/friendCode';

export const QR_QUIET_ZONE = 4;
export const QR_DARK_COLOR = '#111111';
export const QR_LIGHT_COLOR = '#ffffff';

const MAX_QR_CACHE_ENTRIES = 24;

export interface QRCodeMatrix {
    size: number;
    modules: boolean[];
}

export interface QRCodeSvgData {
    viewBoxSize: number;
    pathData: string;
    dataUrl: string;
}

const qrSvgCache = new Map<string, QRCodeSvgData>();

function setBoundedCacheEntry(key: string, value: QRCodeSvgData): void {
    if (qrSvgCache.has(key)) {
        qrSvgCache.delete(key);
    } else if (qrSvgCache.size >= MAX_QR_CACHE_ENTRIES) {
        const oldestKey = qrSvgCache.keys().next().value;
        if (oldestKey !== undefined) {
            qrSvgCache.delete(oldestKey);
        }
    }
    qrSvgCache.set(key, value);
}

export function buildQRCodeMatrix(value: string): QRCodeMatrix {
    const generated = createQRCode(value, { errorCorrectionLevel: 'Q' });
    const size = generated.modules.size;
    const modules: boolean[] = new Array(size * size);
    for (let row = 0; row < size; row += 1) {
        for (let col = 0; col < size; col += 1) {
            modules[row * size + col] = Boolean(generated.modules.get(row, col));
        }
    }
    return { size, modules };
}

export function buildQRCodeSvgPath(matrix: QRCodeMatrix, quietZone = QR_QUIET_ZONE): string {
    const segments: string[] = [];
    const size = matrix.size;
    for (let row = 0; row < size; row += 1) {
        const rowOffset = row * size;
        const y = row + quietZone;
        let runStart = -1;
        for (let col = 0; col <= size; col += 1) {
            const isDark = col < size && matrix.modules[rowOffset + col];
            if (isDark) {
                if (runStart === -1) {
                    runStart = col;
                }
            } else if (runStart !== -1) {
                const runLength = col - runStart;
                segments.push(`M${runStart + quietZone},${y}h${runLength}v1h-${runLength}z`);
                runStart = -1;
            }
        }
    }
    return segments.join('');
}

export function buildQRCodeSvgData(value: string, quietZone = QR_QUIET_ZONE): QRCodeSvgData {
    const cacheKey = `${quietZone}:${value}`;
    const cached = qrSvgCache.get(cacheKey);
    if (cached) {
        setBoundedCacheEntry(cacheKey, cached);
        return cached;
    }
    const matrix = buildQRCodeMatrix(value);
    const viewBoxSize = matrix.size + quietZone * 2;
    const pathData = buildQRCodeSvgPath(matrix, quietZone);
    const svgMarkup = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ${viewBoxSize} ${viewBoxSize}" shape-rendering="crispEdges"><rect width="${viewBoxSize}" height="${viewBoxSize}" fill="${QR_LIGHT_COLOR}"/><path d="${pathData}" fill="${QR_DARK_COLOR}"/></svg>`;
    const dataUrl = `data:image/svg+xml;charset=utf-8,${encodeURIComponent(svgMarkup)}`;
    const built: QRCodeSvgData = { viewBoxSize, pathData, dataUrl };
    setBoundedCacheEntry(cacheKey, built);
    return built;
}

export function buildFriendQRSvgData(friendCode: string, quietZone = QR_QUIET_ZONE): QRCodeSvgData {
    return buildQRCodeSvgData(encodeFriendQRPayload(friendCode), quietZone);
}

export function buildQRCodeDataUrl(value: string, quietZone = QR_QUIET_ZONE): string {
    return buildQRCodeSvgData(value, quietZone).dataUrl;
}
