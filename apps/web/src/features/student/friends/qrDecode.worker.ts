import jsQR from 'jsqr';

export type QRInversionAttempts = 'dontInvert' | 'onlyInvert' | 'attemptBoth' | 'invertFirst';
export type QRCanvasSlot = 'roi' | 'full';

export type QRDecodeWorkerRequest =
    | {
          type: 'warmup';
      }
    | {
          type: 'decode';
          id: number;
          buffer: ArrayBuffer;
          width: number;
          height: number;
          inversionAttempts: QRInversionAttempts;
      }
    | {
          type: 'decodeBitmap';
          id: number;
          bitmap: ImageBitmap;
          cropX: number;
          cropY: number;
          cropWidth: number;
          cropHeight: number;
          width: number;
          height: number;
          inversionAttempts: QRInversionAttempts;
          canvasSlot?: QRCanvasSlot;
      };

export type QRDecodeWorkerResponse =
    | {
          type: 'ready';
          supportsOffscreenCanvas: boolean;
      }
    | {
          type: 'result';
          id: number;
          data: string | null;
          bitmapUnsupported?: boolean;
      };

interface WorkerScopeLike {
    addEventListener(
        type: 'message',
        listener: (event: MessageEvent<QRDecodeWorkerRequest>) => void,
    ): void;
    postMessage(message: QRDecodeWorkerResponse): void;
}

interface OffscreenCanvasEntry {
    canvas: OffscreenCanvas;
    context: OffscreenCanvasRenderingContext2D;
}

const workerScope = self as unknown as WorkerScopeLike;

let offscreenSupported: boolean | null = null;
const offscreenSlots: Record<QRCanvasSlot, OffscreenCanvasEntry | null> = {
    roi: null,
    full: null,
};

function getOffscreenContext(
    slot: QRCanvasSlot,
    width: number,
    height: number,
): OffscreenCanvasRenderingContext2D | null {
    if (offscreenSupported === false) {
        return null;
    }
    let entry = offscreenSlots[slot];
    if (!entry) {
        if (typeof OffscreenCanvas === 'undefined') {
            offscreenSupported = false;
            return null;
        }
        try {
            const candidate = new OffscreenCanvas(Math.max(1, width), Math.max(1, height));
            const context = candidate.getContext('2d', { willReadFrequently: true });
            if (!context) {
                offscreenSupported = false;
                return null;
            }
            entry = { canvas: candidate, context };
            offscreenSlots[slot] = entry;
            offscreenSupported = true;
        } catch {
            offscreenSupported = false;
            return null;
        }
    }
    if (entry.canvas.width !== width) {
        entry.canvas.width = width;
    }
    if (entry.canvas.height !== height) {
        entry.canvas.height = height;
    }
    return entry.context;
}

workerScope.addEventListener('message', (event: MessageEvent<QRDecodeWorkerRequest>) => {
    const payload = event.data;
    if (payload.type === 'warmup') {
        const supportsOffscreenCanvas = getOffscreenContext('roi', 1, 1) !== null;
        workerScope.postMessage({ type: 'ready', supportsOffscreenCanvas });
        return;
    }

    if (payload.type === 'decodeBitmap') {
        const {
            id,
            bitmap,
            cropX,
            cropY,
            cropWidth,
            cropHeight,
            width,
            height,
            inversionAttempts,
            canvasSlot,
        } = payload;
        const resolvedSlot: QRCanvasSlot =
            canvasSlot ?? (width === height && width <= 360 ? 'roi' : 'full');
        try {
            const context = getOffscreenContext(resolvedSlot, width, height);
            if (!context) {
                workerScope.postMessage({
                    type: 'result',
                    id,
                    data: null,
                    bitmapUnsupported: true,
                });
                return;
            }
            if (
                bitmap.width === width &&
                bitmap.height === height &&
                cropX === 0 &&
                cropY === 0 &&
                cropWidth === width &&
                cropHeight === height
            ) {
                context.drawImage(bitmap, 0, 0);
            } else {
                context.drawImage(bitmap, cropX, cropY, cropWidth, cropHeight, 0, 0, width, height);
            }
            const imageData = context.getImageData(0, 0, width, height);
            const decoded = jsQR(imageData.data, width, height, { inversionAttempts });
            workerScope.postMessage({ type: 'result', id, data: decoded?.data ?? null });
        } catch {
            workerScope.postMessage({ type: 'result', id, data: null });
        } finally {
            try {
                bitmap.close();
            } catch {
            }
        }
        return;
    }

    const { id, buffer, width, height, inversionAttempts } = payload;
    try {
        const pixels = new Uint8ClampedArray(buffer);
        const decoded = jsQR(pixels, width, height, { inversionAttempts });
        workerScope.postMessage({ type: 'result', id, data: decoded?.data ?? null });
    } catch {
        workerScope.postMessage({ type: 'result', id, data: null });
    }
});
