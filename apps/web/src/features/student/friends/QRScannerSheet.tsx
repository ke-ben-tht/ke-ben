import {
    useCallback,
    useEffect,
    useRef,
    useState,
    type ChangeEvent,
    type FormEvent,
} from 'react';
import {
    Camera,
    Flashlight,
    FlashlightOff,
    ImageUp,
    Loader2,
    Monitor,
    Play,
    QrCode,
    RefreshCw,
    Search,
    TriangleAlert,
} from 'lucide-react';
import { detectDeviceCapabilities } from '../../../shared/device';
import { isCoarsePointerDevice } from '../../../shared/ux';
import { Notice, Sheet } from '../shared/ui';
import { useScreenWakeLock } from '../shared/useScreenWakeLock';
import { parseFriendCodeInput, parseFriendQRPayload } from '../shared/friendCode';
import { registerSharedQRWorkerTerminator } from './qrCleanup';
import type {
    QRCanvasSlot,
    QRDecodeWorkerRequest,
    QRDecodeWorkerResponse,
    QRInversionAttempts,
} from './qrDecode.worker';
import './QRScannerSheet.css';

const NATIVE_SCAN_INTERVAL_MS = 45;
const WORKER_SCAN_TARGET_INTERVAL_MS = 55;
const WORKER_SCAN_BACKOFF_MAX_MS = 220;
const VIDEO_NOT_READY_RETRY_MS = 40;
const INVALID_NOTICE_COOLDOWN_MS = 1200;
const WORKER_IDLE_TERMINATE_MS = 60_000;
const TORCH_TEARDOWN_TIMEOUT_MS = 150;
const WORKER_READY_WAIT_MS = 120;

const VIDEO_ROI_RATIO = 0.72;
const VIDEO_ROI_DIMENSION = 320;
const MAX_VIDEO_FULL_DIMENSION = 640;
const MAX_MOBILE_VIDEO_FULL_DIMENSION = 480;
const FAST_IMAGE_SCAN_DIMENSION = 640;
const MAX_IMAGE_SCAN_DIMENSION = 1200;

const CAMERA_VIDEO_CONSTRAINTS: readonly (MediaTrackConstraints | boolean)[] = [
    {
        facingMode: { ideal: 'environment' },
        width: { ideal: 960 },
        height: { ideal: 540 },
        frameRate: { ideal: 24 },
    },
    { facingMode: 'environment' },
    true,
];

interface DecodeCanvasOptions {
    maxDimension: number;
    cropCenterRatio?: number;
}

interface QRCanvasDecoder {
    warmup(): void;
    decodeCanvas(
        canvas: HTMLCanvasElement,
        source: CanvasImageSource,
        sourceWidth: number,
        sourceHeight: number,
        options: DecodeCanvasOptions,
        inversionAttempts: QRInversionAttempts,
    ): Promise<string | null>;
    dispose(): void;
}

class QRDecoderUnavailableError extends Error {
    constructor(message: string) {
        super(message);
        this.name = 'QRDecoderUnavailableError';
    }
}

interface WorkerDecodeOutcome {
    data: string | null;
    workerFailed: boolean;
    bitmapUnsupported?: boolean;
}

const QR_DECODER_UNAVAILABLE_MESSAGE =
    'Trình duyệt không hỗ trợ giải mã mã QR lúc này. Hãy nhập mã kết bạn bên dưới.';

let sharedWorker: Worker | null = null;
let sharedWorkerConstructor: unknown = undefined;
let sharedWorkerDisabled = false;
let sharedWorkerWarmedUp = false;
let sharedWorkerSupportsBitmap = false;
let sharedWorkerReadyPromise: Promise<boolean> | null = null;
let sharedWorkerReadyResolve: ((supportsBitmap: boolean) => void) | null = null;
let sharedActiveConsumers = 0;
let sharedIdleTimerId: number | null = null;
let sharedNextRequestId = 1;
let sharedNextConsumerId = 1;
const sharedPendingRequests = new Map<
    number,
    { consumerId: number; resolve: (value: WorkerDecodeOutcome) => void }
>();

let cachedCreateImageBitmapFn: unknown = undefined;
let bitmapResizeOptionsSupported: boolean | null = null;

export function computeWorkerScanDelay(
    elapsedMs: number,
    prevTargetIntervalMs: number,
): { nextDelayMs: number; workerTargetIntervalMs: number } {
    if (elapsedMs > WORKER_SCAN_TARGET_INTERVAL_MS) {
        const workerTargetIntervalMs = Math.min(
            WORKER_SCAN_BACKOFF_MAX_MS,
            Math.max(WORKER_SCAN_TARGET_INTERVAL_MS, Math.round(elapsedMs * 1.5)),
        );
        const nextDelayMs = Math.min(
            WORKER_SCAN_BACKOFF_MAX_MS,
            Math.max(16, Math.round(elapsedMs * 0.5)),
        );
        return { nextDelayMs, workerTargetIntervalMs };
    }
    const workerTargetIntervalMs = Math.max(
        WORKER_SCAN_TARGET_INTERVAL_MS,
        Math.round(prevTargetIntervalMs * 0.8),
    );
    const nextDelayMs = Math.max(0, workerTargetIntervalMs - elapsedMs);
    return { nextDelayMs, workerTargetIntervalMs };
}

async function createCroppedResizedBitmap(
    source: ImageBitmapSource,
    cropX: number,
    cropY: number,
    cropWidth: number,
    cropHeight: number,
    targetWidth: number,
    targetHeight: number,
): Promise<ImageBitmap> {
    if (cachedCreateImageBitmapFn !== createImageBitmap) {
        cachedCreateImageBitmapFn = createImageBitmap;
        bitmapResizeOptionsSupported = null;
    }
    if (bitmapResizeOptionsSupported === false) {
        return createImageBitmap(source);
    }
    try {
        const bitmap = await createImageBitmap(
            source,
            cropX,
            cropY,
            cropWidth,
            cropHeight,
            {
                resizeWidth: targetWidth,
                resizeHeight: targetHeight,
                resizeQuality: 'medium',
            },
        );
        bitmapResizeOptionsSupported = true;
        return bitmap;
    } catch (error) {
        const isUnsupportedResizeError =
            error instanceof TypeError ||
            (error instanceof DOMException && error.name === 'NotSupportedError');
        const fallbackBitmap = await createImageBitmap(source);
        if (bitmapResizeOptionsSupported === null && isUnsupportedResizeError) {
            bitmapResizeOptionsSupported = false;
        }
        return fallbackBitmap;
    }
}

function clearSharedIdleTimer(): void {
    if (sharedIdleTimerId !== null) {
        window.clearTimeout(sharedIdleTimerId);
        sharedIdleTimerId = null;
    }
}

function resolveSharedWorkerReady(supportsBitmap: boolean): void {
    const resolver = sharedWorkerReadyResolve;
    sharedWorkerReadyResolve = null;
    if (resolver) {
        resolver(supportsBitmap);
    }
}

function teardownSharedWorker(workerFailed: boolean): void {
    clearSharedIdleTimer();
    if (sharedWorker) {
        sharedWorker.terminate();
        sharedWorker = null;
    }
    sharedWorkerWarmedUp = false;
    sharedWorkerSupportsBitmap = false;
    resolveSharedWorkerReady(false);
    sharedWorkerReadyPromise = null;
    for (const entry of sharedPendingRequests.values()) {
        entry.resolve({ data: null, workerFailed });
    }
    sharedPendingRequests.clear();
}

export function terminateSharedQRWorker(): void {
    teardownSharedWorker(false);
}

registerSharedQRWorkerTerminator(terminateSharedQRWorker);

function syncSharedWorkerEnvironment(): void {
    const currentWorkerConstructor = typeof Worker === 'undefined' ? undefined : Worker;
    if (sharedWorkerConstructor !== currentWorkerConstructor) {
        teardownSharedWorker(false);
        sharedWorkerConstructor = currentWorkerConstructor;
        sharedWorkerDisabled = typeof currentWorkerConstructor !== 'function';
    }
}

function scheduleSharedWorkerIdleTermination(): void {
    clearSharedIdleTimer();
    if (sharedActiveConsumers > 0 || !sharedWorker) {
        return;
    }
    sharedIdleTimerId = window.setTimeout(() => {
        sharedIdleTimerId = null;
        if (sharedActiveConsumers <= 0) {
            teardownSharedWorker(false);
        }
    }, WORKER_IDLE_TERMINATE_MS);
}

function ensureSharedWorker(): Worker | null {
    syncSharedWorkerEnvironment();
    if (sharedWorkerDisabled) {
        return null;
    }
    clearSharedIdleTimer();
    if (sharedWorker) {
        return sharedWorker;
    }
    try {
        const instance = new Worker(new URL('./qrDecode.worker.ts', import.meta.url), {
            type: 'module',
        });
        instance.addEventListener('message', (event: MessageEvent<QRDecodeWorkerResponse>) => {
            const payload = event.data;
            if (payload.type === 'ready') {
                sharedWorkerSupportsBitmap = Boolean(payload.supportsOffscreenCanvas);
                resolveSharedWorkerReady(sharedWorkerSupportsBitmap);
                return;
            }
            if (payload.type !== 'result') {
                return;
            }
            if (payload.bitmapUnsupported) {
                sharedWorkerSupportsBitmap = false;
            }
            const entry = sharedPendingRequests.get(payload.id);
            if (!entry) {
                return;
            }
            sharedPendingRequests.delete(payload.id);
            entry.resolve({
                data: payload.data,
                workerFailed: false,
                bitmapUnsupported: payload.bitmapUnsupported,
            });
        });
        const handleWorkerFailure = () => {
            sharedWorkerDisabled = true;
            teardownSharedWorker(true);
        };
        instance.addEventListener('error', handleWorkerFailure);
        instance.addEventListener('messageerror', handleWorkerFailure);
        sharedWorker = instance;
        return instance;
    } catch {
        sharedWorkerDisabled = true;
        return null;
    }
}

function sendSharedWorkerWarmup(instance: Worker): void {
    if (sharedWorkerWarmedUp) {
        return;
    }
    sharedWorkerWarmedUp = true;
    sharedWorkerReadyPromise = new Promise<boolean>((resolve) => {
        sharedWorkerReadyResolve = resolve;
    });
    try {
        const warmupRequest: QRDecodeWorkerRequest = { type: 'warmup' };
        instance.postMessage(warmupRequest);
    } catch {
        sharedWorkerDisabled = true;
        teardownSharedWorker(true);
    }
}

async function waitForSharedWorkerReady(timeoutMs: number): Promise<void> {
    const readyPromise = sharedWorkerReadyPromise;
    if (!readyPromise) {
        return;
    }
    let timerId: number | null = null;
    const timeoutPromise = new Promise<void>((resolve) => {
        timerId = window.setTimeout(() => {
            timerId = null;
            resolve();
        }, timeoutMs);
    });
    try {
        await Promise.race([readyPromise.then(() => undefined), timeoutPromise]);
    } finally {
        if (timerId !== null) {
            window.clearTimeout(timerId);
        }
    }
}

function postSharedWorkerDecode(
    consumerId: number,
    instance: Worker,
    imageData: ImageData,
    width: number,
    height: number,
    inversionAttempts: QRInversionAttempts,
): Promise<WorkerDecodeOutcome> {
    const requestId = sharedNextRequestId;
    sharedNextRequestId += 1;
    return new Promise<WorkerDecodeOutcome>((resolve) => {
        sharedPendingRequests.set(requestId, { consumerId, resolve });
        const buffer = imageData.data.buffer;
        const request: QRDecodeWorkerRequest = {
            type: 'decode',
            id: requestId,
            buffer,
            width,
            height,
            inversionAttempts,
        };
        try {
            instance.postMessage(request, [buffer]);
        } catch {
            sharedPendingRequests.delete(requestId);
            sharedWorkerDisabled = true;
            teardownSharedWorker(true);
            resolve({ data: null, workerFailed: true });
        }
    });
}

function postSharedWorkerDecodeBitmap(
    consumerId: number,
    instance: Worker,
    bitmap: ImageBitmap,
    cropX: number,
    cropY: number,
    cropWidth: number,
    cropHeight: number,
    width: number,
    height: number,
    inversionAttempts: QRInversionAttempts,
    canvasSlot: QRCanvasSlot,
): Promise<WorkerDecodeOutcome> {
    const requestId = sharedNextRequestId;
    sharedNextRequestId += 1;
    return new Promise<WorkerDecodeOutcome>((resolve) => {
        sharedPendingRequests.set(requestId, { consumerId, resolve });
        const request: QRDecodeWorkerRequest = {
            type: 'decodeBitmap',
            id: requestId,
            bitmap,
            cropX,
            cropY,
            cropWidth,
            cropHeight,
            width,
            height,
            inversionAttempts,
            canvasSlot,
        };
        try {
            instance.postMessage(request, [bitmap]);
        } catch {
            sharedPendingRequests.delete(requestId);
            try {
                bitmap.close();
            } catch {
            }
            sharedWorkerSupportsBitmap = false;
            resolve({ data: null, workerFailed: false, bitmapUnsupported: true });
        }
    });
}

function createQRCanvasDecoder(): QRCanvasDecoder {
    syncSharedWorkerEnvironment();
    clearSharedIdleTimer();
    if (sharedActiveConsumers === 0 && typeof Worker === 'function') {
        sharedWorkerDisabled = false;
    }
    sharedActiveConsumers += 1;
    const consumerId = sharedNextConsumerId;
    sharedNextConsumerId += 1;
    let disposed = false;
    const contextCache = new WeakMap<HTMLCanvasElement, CanvasRenderingContext2D>();

    const getCanvasContext = (canvas: HTMLCanvasElement): CanvasRenderingContext2D | null => {
        const cached = contextCache.get(canvas);
        if (cached) {
            return cached;
        }
        const created = canvas.getContext('2d', { willReadFrequently: true });
        if (created) {
            contextCache.set(canvas, created);
        }
        return created;
    };

    return {
        warmup() {
            if (disposed) {
                return;
            }
            const instance = ensureSharedWorker();
            if (instance) {
                sendSharedWorkerWarmup(instance);
            }
        },
        async decodeCanvas(
            canvas: HTMLCanvasElement,
            source: CanvasImageSource,
            sourceWidth: number,
            sourceHeight: number,
            options: DecodeCanvasOptions,
            inversionAttempts: QRInversionAttempts,
        ): Promise<string | null> {
            if (disposed || sourceWidth <= 0 || sourceHeight <= 0) {
                return null;
            }
            let activeWorker = ensureSharedWorker();
            let cropX = 0;
            let cropY = 0;
            let cropWidth = sourceWidth;
            let cropHeight = sourceHeight;

            if (
                options.cropCenterRatio !== undefined &&
                options.cropCenterRatio > 0 &&
                options.cropCenterRatio < 1
            ) {
                const side = Math.max(
                    1,
                    Math.round(Math.min(sourceWidth, sourceHeight) * options.cropCenterRatio),
                );
                cropWidth = side;
                cropHeight = side;
                cropX = Math.floor((sourceWidth - side) / 2);
                cropY = Math.floor((sourceHeight - side) / 2);
            }

            const scale = Math.min(1, options.maxDimension / Math.max(cropWidth, cropHeight));
            const width = Math.max(1, Math.round(cropWidth * scale));
            const height = Math.max(1, Math.round(cropHeight * scale));

            if (!activeWorker) {
                throw new QRDecoderUnavailableError(QR_DECODER_UNAVAILABLE_MESSAGE);
            }

            if (!sharedWorkerWarmedUp) {
                sendSharedWorkerWarmup(activeWorker);
                if (typeof createImageBitmap === 'function') {
                    await waitForSharedWorkerReady(WORKER_READY_WAIT_MS);
                    if (disposed) {
                        return null;
                    }
                    activeWorker = ensureSharedWorker();
                    if (!activeWorker) {
                        throw new QRDecoderUnavailableError(QR_DECODER_UNAVAILABLE_MESSAGE);
                    }
                }
            }

            if (
                sharedWorkerSupportsBitmap &&
                typeof createImageBitmap === 'function'
            ) {
                try {
                    const bitmap = await createCroppedResizedBitmap(
                        source as ImageBitmapSource,
                        cropX,
                        cropY,
                        cropWidth,
                        cropHeight,
                        width,
                        height,
                    );
                    if (disposed) {
                        bitmap.close();
                        return null;
                    }
                    const bitmapMatchesTarget =
                        bitmap.width === width && bitmap.height === height;
                    const canvasSlot: QRCanvasSlot =
                        options.cropCenterRatio !== undefined &&
                        options.cropCenterRatio > 0 &&
                        options.cropCenterRatio < 1
                            ? 'roi'
                            : 'full';
                    const bitmapOutcome = await postSharedWorkerDecodeBitmap(
                        consumerId,
                        activeWorker,
                        bitmap,
                        bitmapMatchesTarget ? 0 : cropX,
                        bitmapMatchesTarget ? 0 : cropY,
                        bitmapMatchesTarget ? width : cropWidth,
                        bitmapMatchesTarget ? height : cropHeight,
                        width,
                        height,
                        inversionAttempts,
                        canvasSlot,
                    );
                    if (disposed) {
                        return null;
                    }
                    if (!bitmapOutcome.workerFailed && !bitmapOutcome.bitmapUnsupported) {
                        return bitmapOutcome.data;
                    }
                    activeWorker = ensureSharedWorker();
                } catch (error) {
                    if (error instanceof QRDecoderUnavailableError) {
                        throw error;
                    }
                }
            }

            if (!activeWorker) {
                throw new QRDecoderUnavailableError(QR_DECODER_UNAVAILABLE_MESSAGE);
            }

            if (canvas.width !== width) {
                canvas.width = width;
            }
            if (canvas.height !== height) {
                canvas.height = height;
            }
            const context = getCanvasContext(canvas);
            if (!context) {
                return null;
            }
            context.drawImage(source, cropX, cropY, cropWidth, cropHeight, 0, 0, width, height);
            const imageData = context.getImageData(0, 0, width, height);

            const outcome = await postSharedWorkerDecode(
                consumerId,
                activeWorker,
                imageData,
                width,
                height,
                inversionAttempts,
            );
            if (!outcome.workerFailed || disposed) {
                return outcome.data;
            }
            throw new QRDecoderUnavailableError(QR_DECODER_UNAVAILABLE_MESSAGE);
        },
        dispose() {
            if (disposed) {
                return;
            }
            disposed = true;
            for (const [requestId, entry] of sharedPendingRequests) {
                if (entry.consumerId === consumerId) {
                    sharedPendingRequests.delete(requestId);
                    entry.resolve({ data: null, workerFailed: false });
                }
            }
            sharedActiveConsumers = Math.max(0, sharedActiveConsumers - 1);
            scheduleSharedWorkerIdleTermination();
        },
    };
}

interface DetectedBarcode {
    rawValue?: string;
}

interface BarcodeDetectorLike {
    detect(source: ImageBitmapSource): Promise<DetectedBarcode[]>;
}

interface BarcodeDetectorConstructor {
    new (options?: { formats?: string[] }): BarcodeDetectorLike;
    getSupportedFormats?: () => Promise<string[]>;
}

interface CameraVideoTrack extends MediaStreamTrack {
    getCapabilities(): MediaTrackCapabilities & {
        focusMode?: string[];
        torch?: boolean;
    };
}

interface LoadedImageSource {
    source: ImageBitmap | HTMLImageElement;
    width: number;
    height: number;
    release: () => void;
}

type CameraStatus = 'starting' | 'active' | 'paused' | 'denied' | 'unavailable' | 'error';

interface QRScannerSheetProps {
    canScanQR?: boolean;
    onClose: () => void;
    onDetectedCode: (friendCode: string) => void;
    onShowMyQR?: () => void;
}

function getBarcodeDetectorConstructor(): BarcodeDetectorConstructor | null {
    const candidate = (window as unknown as { BarcodeDetector?: BarcodeDetectorConstructor })
        .BarcodeDetector;
    return typeof candidate === 'function' ? candidate : null;
}

function createNativeQRDetector(): BarcodeDetectorLike | null {
    const candidate = getBarcodeDetectorConstructor();
    if (!candidate) {
        return null;
    }
    try {
        return new candidate({ formats: ['qr_code'] });
    } catch {
        return null;
    }
}

function readTrackTorchSupport(stream: MediaStream): boolean {
    const videoTrack = stream.getVideoTracks?.()[0] as CameraVideoTrack | undefined;
    if (!videoTrack || typeof videoTrack.getCapabilities !== 'function') {
        return false;
    }
    try {
        return videoTrack.getCapabilities().torch === true;
    } catch {
        return false;
    }
}

function resolveFriendCodeFromBarcodes(barcodes: readonly DetectedBarcode[]): {
    friendCode: string | null;
    sawInvalidPayload: boolean;
} {
    let sawInvalidPayload = false;
    for (const item of barcodes) {
        const rawValue = item.rawValue;
        if (!rawValue) {
            continue;
        }
        const parsed = parseFriendQRPayload(rawValue);
        if (parsed) {
            return { friendCode: parsed, sawInvalidPayload: false };
        }
        sawInvalidPayload = true;
    }
    return { friendCode: null, sawInvalidPayload };
}

function isTerminalCameraError(error: unknown): boolean {
    const errorName = error instanceof Error ? error.name : '';
    return (
        errorName === 'NotAllowedError' ||
        errorName === 'PermissionDeniedError' ||
        errorName === 'NotFoundError' ||
        errorName === 'DevicesNotFoundError'
    );
}

async function openCameraStream(
    mediaDevices: MediaDevices,
    isCancelled: () => boolean,
): Promise<MediaStream> {
    let lastError: unknown = null;
    for (const videoConstraint of CAMERA_VIDEO_CONSTRAINTS) {
        if (isCancelled()) {
            throw lastError ?? new DOMException('Aborted', 'AbortError');
        }
        try {
            return await mediaDevices.getUserMedia({
                video: videoConstraint,
                audio: false,
            });
        } catch (error) {
            lastError = error;
            if (isTerminalCameraError(error) || isCancelled()) {
                throw error;
            }
        }
    }
    throw lastError;
}

async function enableContinuousFocus(stream: MediaStream): Promise<void> {
    const videoTrack = stream.getVideoTracks?.()[0] as CameraVideoTrack | undefined;
    if (!videoTrack || typeof videoTrack.applyConstraints !== 'function') {
        return;
    }
    try {
        if (typeof videoTrack.getCapabilities === 'function') {
            const capabilities = videoTrack.getCapabilities();
            if (
                Array.isArray(capabilities?.focusMode) &&
                !capabilities.focusMode.includes('continuous')
            ) {
                return;
            }
        }
        await videoTrack.applyConstraints({
            advanced: [{ focusMode: 'continuous' } as MediaTrackConstraintSet],
        });
    } catch {
    }
}

function cameraErrorState(error: unknown): { status: CameraStatus; message: string } {
    const errorName = error instanceof Error ? error.name : '';
    if (errorName === 'NotAllowedError' || errorName === 'PermissionDeniedError') {
        return {
            status: 'denied',
            message: 'Chưa có quyền dùng camera.',
        };
    }
    if (errorName === 'NotFoundError' || errorName === 'DevicesNotFoundError') {
        return {
            status: 'unavailable',
            message: 'Không tìm thấy camera trên thiết bị này.',
        };
    }
    return {
        status: 'error',
        message: 'Không mở được camera lúc này.',
    };
}

function loadImageFile(file: File): Promise<HTMLImageElement> {
    return new Promise((resolve, reject) => {
        const objectUrl = URL.createObjectURL(file);
        const image = new Image();
        image.onload = () => {
            URL.revokeObjectURL(objectUrl);
            resolve(image);
        };
        image.onerror = () => {
            URL.revokeObjectURL(objectUrl);
            reject(new Error('Không đọc được ảnh đã chọn.'));
        };
        image.src = objectUrl;
    });
}

async function loadUploadedImageSource(file: File): Promise<LoadedImageSource> {
    if (typeof createImageBitmap === 'function') {
        try {
            const bitmap = await createImageBitmap(file);
            return {
                source: bitmap,
                width: bitmap.width,
                height: bitmap.height,
                release: () => bitmap.close(),
            };
        } catch {
        }
    }
    const image = await loadImageFile(file);
    return {
        source: image,
        width: image.naturalWidth || image.width,
        height: image.naturalHeight || image.height,
        release: () => {},
    };
}

function releaseScratchCanvas(canvas: HTMLCanvasElement | null): void {
    if (!canvas) {
        return;
    }
    canvas.width = 0;
    canvas.height = 0;
}

export function QRScannerSheet({
    canScanQR = detectDeviceCapabilities().supportsQRScanning,
    onClose,
    onDetectedCode,
    onShowMyQR,
}: QRScannerSheetProps) {
    const [cameraStatus, setCameraStatus] = useState<CameraStatus>('starting');
    const [cameraMessage, setCameraMessage] = useState<string | null>(null);
    const [scanNotice, setScanNotice] = useState<string | null>(null);
    const [decodingImage, setDecodingImage] = useState(false);
    const [manualCode, setManualCode] = useState('');
    const [manualError, setManualError] = useState<string | null>(null);
    const [cameraAttempt, setCameraAttempt] = useState(0);
    const [torchSupported, setTorchSupported] = useState(false);
    const [torchEnabled, setTorchEnabled] = useState(false);
    const [torchPending, setTorchPending] = useState(false);

    const videoRef = useRef<HTMLVideoElement | null>(null);
    const canvasRef = useRef<HTMLCanvasElement | null>(null);
    const roiCanvasRef = useRef<HTMLCanvasElement | null>(null);
    const fileInputRef = useRef<HTMLInputElement | null>(null);
    const streamRef = useRef<MediaStream | null>(null);
    const timerIdRef = useRef<number | null>(null);
    const animationFrameIdRef = useRef<number | null>(null);
    const videoFrameIdRef = useRef<number | null>(null);
    const videoFrameTargetRef = useRef<HTMLVideoElement | null>(null);
    const detectedRef = useRef(false);
    const decodingImageRef = useRef(false);
    const shouldResumeCameraOnVisibleRef = useRef(false);
    const resumeScanRef = useRef<(() => void) | null>(null);
    const detachTrackListenersRef = useRef<(() => void) | null>(null);
    const lastInvalidNoticeAtRef = useRef(0);
    const decoderRef = useRef<QRCanvasDecoder | null>(null);
    const nativeDetectorRef = useRef<BarcodeDetectorLike | null>(null);
    const nativeDetectorCheckedRef = useRef(false);
    const torchEnabledRef = useRef(false);
    const torchPendingRef = useRef(false);
    const onDetectedCodeRef = useRef(onDetectedCode);
    onDetectedCodeRef.current = onDetectedCode;

    const getDecoder = useCallback(() => {
        if (!decoderRef.current) {
            decoderRef.current = createQRCanvasDecoder();
        }
        return decoderRef.current;
    }, []);

    const getNativeDetector = useCallback(() => {
        if (!nativeDetectorCheckedRef.current) {
            nativeDetectorCheckedRef.current = true;
            nativeDetectorRef.current = createNativeQRDetector();
        }
        return nativeDetectorRef.current;
    }, []);

    const clearScanSchedule = useCallback(() => {
        if (timerIdRef.current !== null) {
            window.clearTimeout(timerIdRef.current);
            timerIdRef.current = null;
        }
        if (animationFrameIdRef.current !== null) {
            window.cancelAnimationFrame(animationFrameIdRef.current);
            animationFrameIdRef.current = null;
        }
        if (videoFrameIdRef.current !== null) {
            videoFrameTargetRef.current?.cancelVideoFrameCallback?.(videoFrameIdRef.current);
            videoFrameIdRef.current = null;
            videoFrameTargetRef.current = null;
        }
    }, []);

    const closedRef = useRef(false);

    const stopCamera = useCallback(() => {
        clearScanSchedule();
        detachTrackListenersRef.current?.();
        detachTrackListenersRef.current = null;
        const stream = streamRef.current;
        streamRef.current = null;
        const shouldDisableTorch = torchEnabledRef.current || torchPendingRef.current;
        torchEnabledRef.current = false;
        torchPendingRef.current = false;
        if (!closedRef.current) {
            setTorchEnabled(false);
            setTorchSupported(false);
            setTorchPending(false);
        }
        if (stream) {
            const tracks = stream.getTracks();
            const videoTrack = shouldDisableTorch ? stream.getVideoTracks?.()[0] : undefined;
            if (videoTrack && typeof videoTrack.applyConstraints === 'function') {
                for (const track of tracks) {
                    if (track !== videoTrack) {
                        track.stop();
                    }
                }
                let stopped = false;
                const stopVideoTrackOnce = () => {
                    if (stopped) {
                        return;
                    }
                    stopped = true;
                    videoTrack.stop();
                };
                const fallbackTimerId = window.setTimeout(
                    stopVideoTrackOnce,
                    TORCH_TEARDOWN_TIMEOUT_MS,
                );
                void videoTrack
                    .applyConstraints({
                        advanced: [{ torch: false } as MediaTrackConstraintSet],
                    })
                    .catch(() => {})
                    .finally(() => {
                        window.clearTimeout(fallbackTimerId);
                        stopVideoTrackOnce();
                    });
            } else {
                for (const track of tracks) {
                    track.stop();
                }
            }
        }
        if (videoRef.current) {
            videoRef.current.srcObject = null;
        }
        releaseScratchCanvas(canvasRef.current);
        releaseScratchCanvas(roiCanvasRef.current);
    }, [clearScanSchedule]);

    useEffect(() => {
        closedRef.current = false;
        return () => {
            closedRef.current = true;
            decoderRef.current?.dispose();
            decoderRef.current = null;
            nativeDetectorRef.current = null;
            nativeDetectorCheckedRef.current = false;
            releaseScratchCanvas(canvasRef.current);
            releaseScratchCanvas(roiCanvasRef.current);
            canvasRef.current = null;
            roiCanvasRef.current = null;
        };
    }, []);

    useScreenWakeLock(canScanQR && cameraStatus === 'active');

    const handleClose = useCallback(() => {
        closedRef.current = true;
        stopCamera();
        onClose();
    }, [onClose, stopCamera]);

    const commitCode = useCallback(
        (code: string) => {
            if (detectedRef.current || closedRef.current) {
                return;
            }
            detectedRef.current = true;
            stopCamera();
            onDetectedCodeRef.current(code);
        },
        [stopCamera],
    );

    const handleInvalidPayload = useCallback(() => {
        const now = performance.now();
        if (now - lastInvalidNoticeAtRef.current < INVALID_NOTICE_COOLDOWN_MS) {
            return;
        }
        lastInvalidNoticeAtRef.current = now;
        setScanNotice('Mã QR này không phải mã kết bạn Kề Bên.');
    }, []);

    const handleToggleTorch = async () => {
        if (torchPendingRef.current) {
            return;
        }
        const currentStream = streamRef.current;
        const videoTrack = currentStream?.getVideoTracks?.()[0];
        if (!videoTrack || typeof videoTrack.applyConstraints !== 'function') {
            return;
        }
        const nextTorch = !torchEnabledRef.current;
        torchPendingRef.current = true;
        setTorchPending(true);
        try {
            await videoTrack.applyConstraints({
                advanced: [{ torch: nextTorch } as MediaTrackConstraintSet],
            });
            if (closedRef.current || streamRef.current !== currentStream) {
                return;
            }
            torchEnabledRef.current = nextTorch;
            setTorchEnabled(nextTorch);
        } catch {
            if (!closedRef.current && streamRef.current === currentStream) {
                torchEnabledRef.current = false;
                setTorchEnabled(false);
                setTorchSupported(false);
            }
        } finally {
            torchPendingRef.current = false;
            if (!closedRef.current) {
                setTorchPending(false);
            }
        }
    };

    const handleResumeVideoPlay = async () => {
        const video = videoRef.current;
        if (!video || !streamRef.current) {
            setCameraAttempt((count) => count + 1);
            return;
        }
        try {
            await video.play();
            if (closedRef.current || detectedRef.current) {
                return;
            }
            setCameraStatus('active');
            setCameraMessage(null);
            resumeScanRef.current?.();
        } catch {
            if (!closedRef.current) {
                setCameraAttempt((count) => count + 1);
            }
        }
    };

    useEffect(() => {
        if (!canScanQR) {
            stopCamera();
            return undefined;
        }
        let cancelled = false;
        detectedRef.current = false;
        shouldResumeCameraOnVisibleRef.current = false;
        lastInvalidNoticeAtRef.current = 0;

        const mediaDevices = navigator.mediaDevices;
        if (!mediaDevices || typeof mediaDevices.getUserMedia !== 'function') {
            setCameraStatus('unavailable');
            setCameraMessage(
                'Thiết bị này không mở được camera trực tiếp.',
            );
            return () => {
                cancelled = true;
                stopCamera();
            };
        }

        setCameraStatus('starting');
        setCameraMessage(null);
        setScanNotice(null);

        const detector = getNativeDetector();
        const fullFrameMaxDimension = isCoarsePointerDevice()
            ? MAX_MOBILE_VIDEO_FULL_DIMENSION
            : MAX_VIDEO_FULL_DIMENSION;
        let nativeDetectorBroken = !detector;
        let scanTick = 0;
        let workerTargetIntervalMs = WORKER_SCAN_TARGET_INTERVAL_MS;
        let scanningInFlight = false;
        let boundVideo: HTMLVideoElement | null = null;
        let cameraRunId = 0;
        let cameraOpening = false;

        if (!detector) {
            getDecoder().warmup();
        } else {
            const detectorConstructor = getBarcodeDetectorConstructor();
            if (typeof detectorConstructor?.getSupportedFormats === 'function') {
                void detectorConstructor
                    .getSupportedFormats()
                    .then((formats) => {
                        if (cancelled) {
                            return;
                        }
                        if (Array.isArray(formats) && !formats.includes('qr_code')) {
                            nativeDetectorBroken = true;
                            nativeDetectorRef.current = null;
                            getDecoder().warmup();
                        }
                    })
                    .catch(() => {});
            }
        }

        const ensureFullCanvas = () => {
            if (!canvasRef.current) {
                canvasRef.current = document.createElement('canvas');
            }
            return canvasRef.current;
        };

        const ensureRoiCanvas = () => {
            if (!roiCanvasRef.current) {
                roiCanvasRef.current = document.createElement('canvas');
            }
            return roiCanvasRef.current;
        };

        const scheduleNextScan = (delayMs: number) => {
            if (cancelled || detectedRef.current || document.hidden || decodingImageRef.current) {
                return;
            }
            if (
                timerIdRef.current !== null ||
                animationFrameIdRef.current !== null ||
                videoFrameIdRef.current !== null
            ) {
                return;
            }
            const video = videoRef.current;
            if (
                video &&
                video.readyState >= 2 &&
                video.videoWidth > 0 &&
                video.videoHeight > 0 &&
                typeof video.requestVideoFrameCallback === 'function'
            ) {
                const targetAt = delayMs <= 4 ? 0 : performance.now() + delayMs;
                const waitForNextVideoFrame = () => {
                    const liveVideo = videoRef.current;
                    if (
                        cancelled ||
                        detectedRef.current ||
                        document.hidden ||
                        decodingImageRef.current ||
                        !liveVideo ||
                        typeof liveVideo.requestVideoFrameCallback !== 'function'
                    ) {
                        return;
                    }
                    videoFrameTargetRef.current = liveVideo;
                    videoFrameIdRef.current = liveVideo.requestVideoFrameCallback((now) => {
                        videoFrameIdRef.current = null;
                        videoFrameTargetRef.current = null;
                        if (
                            cancelled ||
                            detectedRef.current ||
                            document.hidden ||
                            decodingImageRef.current
                        ) {
                            return;
                        }
                        const currentNow = Math.max(now, performance.now());
                        if (targetAt > 0 && currentNow < targetAt) {
                            const remainingMs = targetAt - currentNow;
                            if (remainingMs > 20) {
                                timerIdRef.current = window.setTimeout(() => {
                                    timerIdRef.current = null;
                                    waitForNextVideoFrame();
                                }, Math.max(0, remainingMs - 16));
                                return;
                            }
                            waitForNextVideoFrame();
                            return;
                        }
                        void scanFrame();
                    });
                };
                if (delayMs > 20) {
                    timerIdRef.current = window.setTimeout(() => {
                        timerIdRef.current = null;
                        waitForNextVideoFrame();
                    }, Math.max(0, delayMs - 16));
                    return;
                }
                waitForNextVideoFrame();
                return;
            }
            if (delayMs <= 4) {
                animationFrameIdRef.current = window.requestAnimationFrame(() => {
                    animationFrameIdRef.current = null;
                    void scanFrame();
                });
                return;
            }
            timerIdRef.current = window.setTimeout(() => {
                timerIdRef.current = null;
                if (cancelled || detectedRef.current || document.hidden || decodingImageRef.current) {
                    return;
                }
                void scanFrame();
            }, delayMs);
        };

        const scanFrame = async () => {
            if (
                cancelled ||
                detectedRef.current ||
                document.hidden ||
                decodingImageRef.current ||
                scanningInFlight
            ) {
                return;
            }
            const video = videoRef.current;
            if (!video || video.readyState < 2 || video.videoWidth === 0 || video.videoHeight === 0) {
                scheduleNextScan(VIDEO_NOT_READY_RETRY_MS);
                return;
            }

            scanningInFlight = true;
            const startedAt = performance.now();
            let usedNativeDetector = false;
            let detectedCode: string | null = null;
            let sawInvalidPayload = false;
            let decoderUnavailable = false;

            try {
                if (detector && !nativeDetectorBroken) {
                    usedNativeDetector = true;
                    try {
                        const barcodes = await detector.detect(video);
                        const resolved = resolveFriendCodeFromBarcodes(barcodes);
                        detectedCode = resolved.friendCode;
                        sawInvalidPayload = resolved.sawInvalidPayload;
                    } catch {
                        nativeDetectorBroken = true;
                        nativeDetectorRef.current = null;
                        usedNativeDetector = false;
                        getDecoder().warmup();
                    }
                }

                if (!detectedCode && (!detector || nativeDetectorBroken)) {
                    const useFullFrame = scanTick % 4 === 3;
                    const inversionAttempts: QRInversionAttempts =
                        scanTick % 8 === 7 ? 'onlyInvert' : 'dontInvert';
                    scanTick += 1;
                    try {
                        const rawValue = await getDecoder().decodeCanvas(
                            useFullFrame ? ensureFullCanvas() : ensureRoiCanvas(),
                            video,
                            video.videoWidth,
                            video.videoHeight,
                            useFullFrame
                                ? { maxDimension: fullFrameMaxDimension }
                                : {
                                      maxDimension: VIDEO_ROI_DIMENSION,
                                      cropCenterRatio: VIDEO_ROI_RATIO,
                                  },
                            inversionAttempts,
                        );
                        if (rawValue) {
                            const parsed = parseFriendQRPayload(rawValue);
                            if (parsed) {
                                detectedCode = parsed;
                            } else {
                                sawInvalidPayload = true;
                            }
                        }
                    } catch (error) {
                        if (error instanceof QRDecoderUnavailableError) {
                            decoderUnavailable = true;
                        }
                        detectedCode = null;
                    }
                }
            } finally {
                scanningInFlight = false;
            }

            if (cancelled || detectedRef.current || decodingImageRef.current) {
                return;
            }

            if (decoderUnavailable) {
                cameraRunId += 1;
                cameraOpening = false;
                stopCamera();
                setCameraStatus('error');
                setCameraMessage(QR_DECODER_UNAVAILABLE_MESSAGE);
                return;
            }

            if (detectedCode) {
                commitCode(detectedCode);
                return;
            }

            if (sawInvalidPayload) {
                handleInvalidPayload();
            }

            const elapsedMs = performance.now() - startedAt;
            let nextDelayMs: number;
            if (usedNativeDetector) {
                nextDelayMs = Math.max(0, NATIVE_SCAN_INTERVAL_MS - elapsedMs);
            } else {
                const scanDelay = computeWorkerScanDelay(elapsedMs, workerTargetIntervalMs);
                workerTargetIntervalMs = scanDelay.workerTargetIntervalMs;
                nextDelayMs = scanDelay.nextDelayMs;
            }
            scheduleNextScan(nextDelayMs);
        };

        const handleVideoLoadedData = () => {
            if (cancelled || detectedRef.current || document.hidden || decodingImageRef.current) {
                return;
            }
            clearScanSchedule();
            void scanFrame();
        };

        resumeScanRef.current = () => {
            if (
                cancelled ||
                detectedRef.current ||
                document.hidden ||
                decodingImageRef.current
            ) {
                return;
            }
            if (!streamRef.current) {
                if (shouldResumeCameraOnVisibleRef.current) {
                    shouldResumeCameraOnVisibleRef.current = false;
                    startCamera();
                }
                return;
            }
            clearScanSchedule();
            void scanFrame();
        };

        const startCamera = () => {
            if (cancelled || detectedRef.current || cameraOpening || streamRef.current) {
                return;
            }
            if (document.hidden) {
                shouldResumeCameraOnVisibleRef.current = true;
                return;
            }
            cameraRunId += 1;
            const runId = cameraRunId;
            cameraOpening = true;
            setCameraStatus('starting');
            setCameraMessage(null);

            void openCameraStream(
                mediaDevices,
                () => cancelled || detectedRef.current || document.hidden || runId !== cameraRunId,
            )
                .then(async (stream) => {
                    if (
                        cancelled ||
                        detectedRef.current ||
                        document.hidden ||
                        runId !== cameraRunId
                    ) {
                        for (const track of stream.getTracks()) {
                            track.stop();
                        }
                        return;
                    }
                    streamRef.current = stream;
                    const tracks = stream.getTracks();
                    const handleTrackEnded = () => {
                        if (
                            cancelled ||
                            detectedRef.current ||
                            closedRef.current ||
                            document.hidden ||
                            streamRef.current !== stream
                        ) {
                            return;
                        }
                        cameraRunId += 1;
                        cameraOpening = false;
                        stopCamera();
                        setCameraStatus('error');
                        setCameraMessage(
                            'Camera bị ngắt đột ngột.',
                        );
                    };
                    const cleanups: Array<() => void> = [];
                    for (const track of tracks) {
                        if (typeof track.addEventListener === 'function') {
                            track.addEventListener('ended', handleTrackEnded);
                            cleanups.push(() => {
                                if (typeof track.removeEventListener === 'function') {
                                    track.removeEventListener('ended', handleTrackEnded);
                                }
                            });
                        }
                    }
                    detachTrackListenersRef.current = () => {
                        for (const cleanup of cleanups) {
                            cleanup();
                        }
                    };

                    void enableContinuousFocus(stream);
                    setTorchSupported(readTrackTorchSupport(stream));
                    torchEnabledRef.current = false;
                    setTorchEnabled(false);

                    const video = videoRef.current;
                    let playFailed = false;
                    if (video) {
                        if (boundVideo && boundVideo !== video) {
                            boundVideo.removeEventListener('loadeddata', handleVideoLoadedData);
                        }
                        boundVideo = video;
                        video.srcObject = stream;
                        try {
                            await video.play();
                        } catch {
                            playFailed = true;
                        }
                    }
                    if (
                        cancelled ||
                        detectedRef.current ||
                        document.hidden ||
                        runId !== cameraRunId
                    ) {
                        if (streamRef.current === stream) {
                            stopCamera();
                        } else {
                            for (const track of stream.getTracks()) {
                                track.stop();
                            }
                        }
                        return;
                    }
                    if (playFailed) {
                        setCameraStatus('paused');
                        setCameraMessage(
                            'Camera đang tạm dừng do chế độ tiết kiệm pin. Chạm bên dưới để tiếp tục quét.',
                        );
                        return;
                    }
                    setCameraStatus('active');
                    if (decodingImageRef.current) {
                        return;
                    }
                    if (
                        video &&
                        video.readyState >= 2 &&
                        video.videoWidth > 0 &&
                        video.videoHeight > 0
                    ) {
                        void scanFrame();
                    } else if (video) {
                        video.addEventListener('loadeddata', handleVideoLoadedData, { once: true });
                        scheduleNextScan(VIDEO_NOT_READY_RETRY_MS);
                    } else {
                        scheduleNextScan(VIDEO_NOT_READY_RETRY_MS);
                    }
                })
                .catch((error: unknown) => {
                    if (
                        cancelled ||
                        detectedRef.current ||
                        document.hidden ||
                        runId !== cameraRunId
                    ) {
                        return;
                    }
                    stopCamera();
                    const mapped = cameraErrorState(error);
                    setCameraStatus(mapped.status);
                    setCameraMessage(mapped.message);
                })
                .finally(() => {
                    if (runId === cameraRunId) {
                        cameraOpening = false;
                    }
                });
        };

        const handleVisibilityChange = () => {
            if (document.hidden) {
                shouldResumeCameraOnVisibleRef.current = Boolean(
                    streamRef.current || cameraOpening,
                );
                cameraRunId += 1;
                cameraOpening = false;
                stopCamera();
                return;
            }
            if (cancelled || detectedRef.current) {
                return;
            }
            if (streamRef.current) {
                shouldResumeCameraOnVisibleRef.current = false;
                if (!decodingImageRef.current) {
                    clearScanSchedule();
                    void scanFrame();
                }
                return;
            }
            if (shouldResumeCameraOnVisibleRef.current && !decodingImageRef.current) {
                shouldResumeCameraOnVisibleRef.current = false;
                startCamera();
            }
        };

        document.addEventListener('visibilitychange', handleVisibilityChange);
        startCamera();

        return () => {
            cancelled = true;
            cameraRunId += 1;
            cameraOpening = false;
            shouldResumeCameraOnVisibleRef.current = false;
            resumeScanRef.current = null;
            if (boundVideo) {
                boundVideo.removeEventListener('loadeddata', handleVideoLoadedData);
            }
            document.removeEventListener('visibilitychange', handleVisibilityChange);
            stopCamera();
        };
    }, [
        cameraAttempt,
        canScanQR,
        clearScanSchedule,
        commitCode,
        getDecoder,
        getNativeDetector,
        handleInvalidPayload,
        stopCamera,
    ]);

    const handleImageFileChange = async (event: ChangeEvent<HTMLInputElement>) => {
        const file = event.target.files?.[0];
        event.target.value = '';
        if (!file || decodingImageRef.current) {
            return;
        }
        decodingImageRef.current = true;
        clearScanSchedule();
        setDecodingImage(true);
        setScanNotice(null);
        setManualError(null);
        let loaded: LoadedImageSource | null = null;
        let imageCanvas: HTMLCanvasElement | null = null;
        try {
            loaded = await loadUploadedImageSource(file);
            if (closedRef.current) {
                return;
            }

            const detector = getNativeDetector();
            if (detector) {
                try {
                    const barcodes = await detector.detect(loaded.source);
                    const resolved = resolveFriendCodeFromBarcodes(barcodes);
                    if (closedRef.current) {
                        return;
                    }
                    if (resolved.friendCode) {
                        commitCode(resolved.friendCode);
                        return;
                    }
                    if (barcodes.length > 0) {
                        setScanNotice(
                            resolved.sawInvalidPayload
                                ? 'Mã QR này không phải mã kết bạn Kề Bên.'
                                : 'Không tìm thấy mã QR kết bạn hợp lệ trong ảnh đã chọn.',
                        );
                        return;
                    }
                } catch {
                }
            }

            imageCanvas = document.createElement('canvas');
            const decoder = getDecoder();

            let rawValue = await decoder.decodeCanvas(
                imageCanvas,
                loaded.source,
                loaded.width,
                loaded.height,
                { maxDimension: FAST_IMAGE_SCAN_DIMENSION },
                'attemptBoth',
            );
            if (closedRef.current) {
                return;
            }

            let parsed = rawValue ? parseFriendQRPayload(rawValue) : null;
            if (!parsed && Math.max(loaded.width, loaded.height) > FAST_IMAGE_SCAN_DIMENSION) {
                rawValue = await decoder.decodeCanvas(
                    imageCanvas,
                    loaded.source,
                    loaded.width,
                    loaded.height,
                    { maxDimension: MAX_IMAGE_SCAN_DIMENSION },
                    'attemptBoth',
                );
                if (closedRef.current) {
                    return;
                }
                parsed = rawValue ? parseFriendQRPayload(rawValue) : null;
            }

            if (!parsed) {
                setScanNotice('Không tìm thấy mã QR kết bạn hợp lệ trong ảnh đã chọn.');
                return;
            }
            commitCode(parsed);
        } catch (error) {
            if (closedRef.current) {
                return;
            }
            setScanNotice(
                error instanceof Error && error.message
                    ? error.message
                    : 'Không đọc được mã QR từ ảnh này.',
            );
        } finally {
            releaseScratchCanvas(imageCanvas);
            loaded?.release();
            decodingImageRef.current = false;
            if (!closedRef.current) {
                setDecodingImage(false);
                if (!detectedRef.current && !document.hidden) {
                    resumeScanRef.current?.();
                }
            }
        }
    };

    const handleManualSubmit = (event: FormEvent<HTMLFormElement>) => {
        event.preventDefault();
        const parsed = parseFriendCodeInput(manualCode);
        if (!parsed) {
            setManualError('Nhập mã kết bạn hợp lệ.');
            return;
        }
        setManualError(null);
        commitCode(parsed);
    };

    if (!canScanQR) {
        return (
            <Sheet title="Quét mã QR bạn bè" onClose={handleClose} closeLabel="Đóng">
                <div className="st-scanner">
                    <div className="st-scanner-unsupported" role="status">
                        <span className="st-scanner-placeholder-icon" aria-hidden="true">
                            <Monitor size={24} />
                        </span>
                        <h3 className="st-scanner-unsupported-title">
                            Không hỗ trợ quét QR trên máy tính
                        </h3>
                        <p className="st-scanner-placeholder-copy">
                            Mở mã QR của bạn để điện thoại quét.
                        </p>
                        {onShowMyQR ? (
                            <button
                                type="button"
                                className="st-btn st-btn--primary"
                                onClick={() => {
                                    handleClose();
                                    onShowMyQR();
                                }}
                            >
                                <QrCode size={17} aria-hidden="true" />
                                Hiện mã QR của tôi
                            </button>
                        ) : null}
                    </div>
                </div>
            </Sheet>
        );
    }

    return (
        <Sheet title="Quét mã QR bạn bè" onClose={handleClose} closeLabel="Đóng">
            <div className="st-scanner">
                <div className={`st-scanner-stage${cameraStatus === 'active' ? ' is-active' : ''}`}>
                    <video
                        ref={videoRef}
                        className="st-scanner-video"
                        playsInline
                        muted
                        autoPlay
                        aria-label="Khung hình camera quét mã QR"
                    />
                    {cameraStatus === 'active' ? (
                        <div className="st-scanner-overlay" aria-hidden="true">
                            <span className="st-scanner-reticle">
                                <span className="st-scanner-beam" />
                            </span>
                        </div>
                    ) : null}

                    {cameraStatus === 'active' && torchSupported ? (
                        <button
                            type="button"
                            className={`st-scanner-torch${torchEnabled ? ' is-on' : ''}`}
                            disabled={torchPending}
                            aria-pressed={torchEnabled}
                            aria-label={torchEnabled ? 'Tắt đèn pin' : 'Bật đèn pin'}
                            onClick={() => void handleToggleTorch()}
                        >
                            {torchEnabled ? (
                                <FlashlightOff size={18} aria-hidden="true" />
                            ) : (
                                <Flashlight size={18} aria-hidden="true" />
                            )}
                        </button>
                    ) : null}

                    {cameraStatus === 'starting' ? (
                        <div className="st-scanner-placeholder" role="status">
                            <Loader2 size={24} className="icon-spin" aria-hidden="true" />
                            <span>Đang mở camera…</span>
                        </div>
                    ) : null}

                    {cameraStatus === 'paused' ? (
                        <div className="st-scanner-placeholder" role="status">
                            <span className="st-scanner-placeholder-icon" aria-hidden="true">
                                <Camera size={24} />
                            </span>
                            <p className="st-scanner-placeholder-copy">{cameraMessage}</p>
                            <button
                                type="button"
                                className="st-btn st-btn--primary"
                                onClick={() => void handleResumeVideoPlay()}
                            >
                                <Play size={16} aria-hidden="true" />
                                Tiếp tục quét
                            </button>
                        </div>
                    ) : null}

                    {cameraStatus === 'denied' ||
                    cameraStatus === 'unavailable' ||
                    cameraStatus === 'error' ? (
                        <div className="st-scanner-placeholder" role="alert">
                            <span className="st-scanner-placeholder-icon" aria-hidden="true">
                                <Camera size={24} />
                            </span>
                            <p className="st-scanner-placeholder-copy">{cameraMessage}</p>
                            {cameraStatus !== 'unavailable' ? (
                                <button
                                    type="button"
                                    className="st-btn"
                                    onClick={() => setCameraAttempt((count) => count + 1)}
                                >
                                    <RefreshCw size={16} aria-hidden="true" />
                                    Thử mở lại camera
                                </button>
                            ) : null}
                        </div>
                    ) : null}
                </div>

                {cameraStatus === 'active' ? (
                    <p className="st-hint st-scanner-caption">
                        Đưa mã QR vào giữa khung hình.
                    </p>
                ) : null}

                {scanNotice ? (
                    <Notice tone="yellow" icon={TriangleAlert} role="alert">
                        <p>{scanNotice}</p>
                    </Notice>
                ) : null}

                <div className="st-scanner-upload">
                    <input
                        ref={fileInputRef}
                        type="file"
                        accept="image/*"
                        className="sr-only"
                        aria-label="Chọn ảnh chứa mã QR"
                        tabIndex={-1}
                        disabled={decodingImage}
                        onChange={(event) => void handleImageFileChange(event)}
                    />
                    <button
                        type="button"
                        className="st-btn st-btn--block"
                        disabled={decodingImage}
                        onClick={() => fileInputRef.current?.click()}
                    >
                        {decodingImage ? (
                            <Loader2 size={17} className="icon-spin" aria-hidden="true" />
                        ) : (
                            <ImageUp size={17} aria-hidden="true" />
                        )}
                        {decodingImage ? 'Đang đọc mã QR…' : 'Chọn ảnh chứa mã QR'}
                    </button>
                </div>

                <form className="st-scanner-manual" onSubmit={handleManualSubmit} noValidate>
                    <label className="st-label" htmlFor="st-scanner-manual-code">
                        Hoặc nhập mã kết bạn
                    </label>
                    <div className="st-scanner-manual-row">
                        <input
                            id="st-scanner-manual-code"
                            className="st-input st-mono"
                            placeholder="Nhập mã kết bạn…"
                            value={manualCode}
                            autoCapitalize="characters"
                            autoComplete="off"
                            spellCheck={false}
                            onChange={(event) => {
                                setManualCode(event.target.value);
                                if (manualError) {
                                    setManualError(null);
                                }
                            }}
                        />
                        <button type="submit" className="st-btn st-btn--primary">
                            <Search size={16} aria-hidden="true" />
                            Tìm
                        </button>
                    </div>
                    {manualError ? (
                        <p className="st-hint st-hint--error" role="alert">
                            {manualError}
                        </p>
                    ) : null}
                </form>
            </div>
        </Sheet>
    );
}
