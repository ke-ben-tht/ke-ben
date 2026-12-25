import { useCallback, useEffect, useRef, useState, type ChangeEvent } from 'react';
import {
    DROPPED_SENSITIVE_FILE_MESSAGE,
    MAX_EVIDENCE_UPLOAD_BYTES,
    MAX_SENSITIVE_HASH_BYTES,
    SAFE_IMAGE_MIME_TYPES,
    SAFE_VIDEO_MIME_TYPES,
    SENSITIVE_FILE_TOO_LARGE_MESSAGE,
    UNSTRIPPABLE_IMAGE_METADATA_MESSAGE,
    resolveSafeMediaMimeType,
    sha256Hex,
} from './evidenceHash';
import { stripImageMetadata } from './imageMetadataStrip';

export interface StagedEvidence {
    file: File | null;
    mimeType: string;
    filename: string;
    sha256Hash: string;
    byteCount: number;
}

interface UseEvidenceStagingOptions {
    effectiveSensitive: boolean;
    defaultFilename: string;
    fallbackReadError: string;
    onPickStart?: () => void;
    onPickError?: () => void;
}

function isAbortError(error: unknown): boolean {
    return error instanceof Error && error.name === 'AbortError';
}

export function useEvidenceStaging({
    effectiveSensitive,
    defaultFilename,
    fallbackReadError,
    onPickStart,
    onPickError,
}: UseEvidenceStagingOptions) {
    const [staged, setStaged] = useState<StagedEvidence | null>(null);
    const [previewUrl, setPreviewUrl] = useState<string | null>(null);
    const [revealPreview, setRevealPreview] = useState(false);
    const [loadingFile, setLoadingFile] = useState(false);
    const [fileError, setFileError] = useState<string | null>(null);

    const sensitiveRef = useRef(effectiveSensitive);
    sensitiveRef.current = effectiveSensitive;
    const isMountedRef = useRef(true);
    const filePickTokenRef = useRef(0);
    const hashAbortRef = useRef<AbortController | null>(null);
    const onPickStartRef = useRef(onPickStart);
    onPickStartRef.current = onPickStart;
    const onPickErrorRef = useRef(onPickError);
    onPickErrorRef.current = onPickError;

    const stagedFile = effectiveSensitive ? null : (staged?.file ?? null);
    const stagedMime = staged?.mimeType ?? '';

    useEffect(() => {
        if (
            !stagedFile ||
            !SAFE_IMAGE_MIME_TYPES.has(stagedMime) ||
            typeof URL.createObjectURL !== 'function'
        ) {
            setPreviewUrl(null);
            return;
        }
        const objectUrl = URL.createObjectURL(stagedFile);
        setPreviewUrl(objectUrl);
        return () => {
            URL.revokeObjectURL(objectUrl);
        };
    }, [stagedFile, stagedMime]);

    useEffect(() => {
        isMountedRef.current = true;
        const hidePreviewWhenAway = () => {
            if (document.visibilityState !== 'visible') {
                setRevealPreview(false);
            }
        };
        document.addEventListener('visibilitychange', hidePreviewWhenAway);
        return () => {
            isMountedRef.current = false;
            document.removeEventListener('visibilitychange', hidePreviewWhenAway);
            filePickTokenRef.current += 1;
            hashAbortRef.current?.abort();
            hashAbortRef.current = null;
        };
    }, []);

    const cancelActiveHash = useCallback(() => {
        filePickTokenRef.current += 1;
        hashAbortRef.current?.abort();
        hashAbortRef.current = null;
    }, []);

    const clearStaged = useCallback(
        (clearError = true) => {
            cancelActiveHash();
            setStaged(null);
            setRevealPreview(false);
            setLoadingFile(false);
            if (clearError) {
                setFileError(null);
            }
        },
        [cancelActiveHash],
    );

    const stripFileForSensitivity = useCallback(() => {
        setRevealPreview(false);
        setStaged((prev) => (prev ? { ...prev, file: null } : null));
    }, []);

    const applySensitivityChange = useCallback(
        (nextSensitive: boolean) => {
            setRevealPreview(false);
            if (nextSensitive) {
                setStaged((prev) => (prev ? { ...prev, file: null } : null));
                return;
            }
            if (staged && !staged.file) {
                clearStaged(false);
                setFileError(DROPPED_SENSITIVE_FILE_MESSAGE);
            }
        },
        [clearStaged, staged],
    );

    const handleFileChange = useCallback(
        async (event: ChangeEvent<HTMLInputElement>) => {
            const picked = event.target.files?.[0];
            event.target.value = '';
            if (!picked) {
                return;
            }
            cancelActiveHash();
            const pickToken = filePickTokenRef.current;
            const controller = new AbortController();
            hashAbortRef.current = controller;
            setLoadingFile(true);
            setFileError(null);
            onPickStartRef.current?.();
            try {
                const startedSensitive = sensitiveRef.current;
                const normalizedMime = resolveSafeMediaMimeType(picked);
                if (
                    picked.size === 0 ||
                    (!SAFE_IMAGE_MIME_TYPES.has(normalizedMime) &&
                        !SAFE_VIDEO_MIME_TYPES.has(normalizedMime))
                ) {
                    throw new Error(
                        'Chỉ hỗ trợ tệp ảnh (JPG, PNG, WEBP, GIF, HEIC) hoặc video (MP4, MOV, WEBM).',
                    );
                }
                if (!startedSensitive && picked.size > MAX_EVIDENCE_UPLOAD_BYTES) {
                    throw new Error('Tệp vượt quá 5 MB.');
                }
                if (picked.size > MAX_SENSITIVE_HASH_BYTES) {
                    throw new Error(SENSITIVE_FILE_TOO_LARGE_MESSAGE);
                }
                let preparedFile: File = picked;
                let preparedMime = normalizedMime;
                if (!startedSensitive && SAFE_IMAGE_MIME_TYPES.has(normalizedMime)) {
                    const sanitized = await stripImageMetadata(
                        picked,
                        normalizedMime,
                        MAX_EVIDENCE_UPLOAD_BYTES,
                        controller.signal,
                    );
                    if (
                        !isMountedRef.current ||
                        controller.signal.aborted ||
                        pickToken !== filePickTokenRef.current
                    ) {
                        return;
                    }
                    if (!sanitized.stripped) {
                        throw new Error(UNSTRIPPABLE_IMAGE_METADATA_MESSAGE);
                    }
                    preparedFile = sanitized.file;
                    preparedMime = sanitized.mimeType;
                }
                if (!startedSensitive && preparedFile.size > MAX_EVIDENCE_UPLOAD_BYTES) {
                    throw new Error('Tệp vượt quá 5 MB.');
                }
                const hash = await sha256Hex(preparedFile, controller.signal);
                if (
                    !isMountedRef.current ||
                    controller.signal.aborted ||
                    pickToken !== filePickTokenRef.current
                ) {
                    return;
                }
                if (!sensitiveRef.current && preparedFile.size > MAX_EVIDENCE_UPLOAD_BYTES) {
                    throw new Error('Tệp vượt quá 5 MB.');
                }
                const keepFile =
                    !startedSensitive &&
                    !sensitiveRef.current &&
                    preparedFile.size <= MAX_EVIDENCE_UPLOAD_BYTES;
                setRevealPreview(false);
                setStaged({
                    file: keepFile ? preparedFile : null,
                    mimeType: preparedMime,
                    filename: preparedFile.name || defaultFilename,
                    sha256Hash: hash,
                    byteCount: preparedFile.size,
                });
            } catch (error) {
                if (
                    !isMountedRef.current ||
                    controller.signal.aborted ||
                    isAbortError(error) ||
                    pickToken !== filePickTokenRef.current
                ) {
                    return;
                }
                setStaged(null);
                setRevealPreview(false);
                onPickErrorRef.current?.();
                setFileError(
                    error instanceof Error && error.message ? error.message : fallbackReadError,
                );
            } finally {
                if (hashAbortRef.current === controller) {
                    hashAbortRef.current = null;
                }
                if (isMountedRef.current && pickToken === filePickTokenRef.current) {
                    setLoadingFile(false);
                }
            }
        },
        [cancelActiveHash, defaultFilename, fallbackReadError],
    );

    return {
        staged,
        setStaged,
        previewUrl,
        revealPreview,
        setRevealPreview,
        loadingFile,
        fileError,
        setFileError,
        clearStaged,
        stripFileForSensitivity,
        applySensitivityChange,
        handleFileChange,
    };
}
