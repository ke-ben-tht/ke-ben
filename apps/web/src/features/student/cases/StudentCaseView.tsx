import { memo, useCallback, useEffect, useId, useRef, useState, type ChangeEvent, type KeyboardEvent } from 'react';
import {
    ArrowDown,
    ArrowLeft,
    BadgeCheck,
    Building2,
    CheckCircle2,
    Eye,
    EyeOff,
    Hand,
    ImagePlus,
    Lock,
    MessagesSquare,
    OctagonAlert,
    Paperclip,
    Phone,
    RefreshCw,
    RotateCcw,
    Send,
    ShieldCheck,
    Trash2,
    TriangleAlert,
    UserCheck,
    Users,
    X,
} from 'lucide-react';
import { ApiClient, ApiError, apiClient } from '../../../shared/api/client';
import { applyPollJitter } from '../../../shared/api/pollJitter';
import { CopyButton } from '../../../shared/components/arc/CopyButton';
import { SegmentedControl } from '../../../shared/components/arc/SegmentedControl';
import { Skeleton } from '../../../shared/components/arc/Skeleton';
import { Switch } from '../../../shared/components/arc/Switch';
import { useDeviceCapabilities } from '../../../shared/device';
import { playNotificationSound } from '../../../shared/notifications/sound';
import { useStickToBottom } from '../../../shared/useStickToBottom';
import { isCoarsePointerDevice, isImeComposing, syncTextareaHeight } from '../../../shared/ux';
import {
    areCaseDetailsEqual,
    type CaseAttachment,
    type CaseDetail,
    type CaseItem,
    type CaseMessage,
} from '../../../shared/types/api';
import {
    MAX_SENSITIVE_HASH_BYTES,
    SAFE_IMAGE_MIME_TYPES,
    SAFE_MEDIA_ACCEPT,
    SAFE_VIDEO_MIME_TYPES,
    SENSITIVE_FILE_TOO_LARGE_MESSAGE,
    categoryMeta,
    formatShortDateTime,
    laneMeta,
    resolveSafeMediaMimeType,
    sha256Hex,
} from '../shared/meta';
import { CaseProgressStrip, Notice, Pill, Sheet, Spinner } from '../shared/ui';
import '../shared/evidence.css';
import './StudentCaseView.css';

const DETAIL_POLL_BASE_MS = 10_000;
const DETAIL_POLL_STEP_MS = 10_000;
const DETAIL_POLL_MAX_MS = 45_000;
const VISIBILITY_RESYNC_MIN_AGE_MS = 5_000;
const MAX_UPLOAD_BYTES = 5 * 1024 * 1024;
const SENSITIVE_REMINDER =
    'Không tải ảnh/video nhạy cảm dưới 18 tuổi lên máy chủ. Hệ thống chỉ lưu mô tả và xác thực tệp.';

interface StagedAttachment {
    file: File | null;
    mimeType: string;
    filename: string;
    sha256Hash: string;
    byteCount: number;
}

export interface StudentCaseViewProps {
    caseId: string;
    initialCase?: CaseItem;
    initialDraft?: string;
    onDraftChange?: (caseId: string, draft: string) => void;
    onBack: () => void;
    onCaseUpdated: (item: CaseItem) => void;
    onCaseDeleted?: (caseId: string) => void;
    caseSyncNonce?: number;
    sseConnected?: boolean;
    onCaseRead?: (caseId: string) => void;
    client?: ApiClient;
}

function roleLabel(role: string): string {
    switch (role) {
        case 'student':
            return 'Bạn';
        case 'counselor':
            return 'Tư vấn viên';
        case 'school_staff':
            return 'Nhà trường';
        case 'admin':
            return 'Quản trị viên';
        default:
            return role;
    }
}

function capScalars(text: string, maxCount: number): string {
    if (text.length <= maxCount) return text;
    const scalars = Array.from(text);
    return scalars.length > maxCount ? scalars.slice(0, maxCount).join('') : text;
}

function formatAttachmentType(mimeType?: string | null): string {
    const normalized = (mimeType ?? '').trim().toLowerCase();
    if (normalized.startsWith('image/')) return 'Ảnh bằng chứng';
    if (normalized.startsWith('video/')) return 'Video bằng chứng';
    if (normalized === 'application/pdf') return 'Tài liệu PDF';
    return 'Tệp bằng chứng';
}

function formatBytes(bytes: number): string {
    if (bytes < 1024 * 1024) return `${Math.max(1, Math.round(bytes / 1024))} KB`;
    return `${(bytes / (1024 * 1024)).toFixed(1).replace('.', ',')} MB`;
}

function errorText(error: unknown, fallback: string): string {
    if (error instanceof ApiError && error.message) return error.message;
    if (error instanceof Error && error.message) return error.message;
    return fallback;
}

const EMPTY_CASE_MESSAGES: CaseMessage[] = [];
const EMPTY_CASE_ATTACHMENTS: CaseAttachment[] = [];

export function StudentCaseView({
    caseId,
    initialCase,
    initialDraft = '',
    onDraftChange,
    onBack,
    onCaseUpdated,
    onCaseDeleted,
    caseSyncNonce = 0,
    sseConnected = false,
    onCaseRead,
    client = apiClient,
}: StudentCaseViewProps) {
    const { isDesktop } = useDeviceCapabilities();
    const sensitiveLabelId = useId();
    const sensitiveHintId = useId();
    const [mobilePane, setMobilePane] = useState<'chat' | 'info'>('chat');
    const [hasUnseenReply, setHasUnseenReply] = useState(false);
    const [hotlineCopiedAnnouncement, setHotlineCopiedAnnouncement] = useState('');
    const [detail, setDetail] = useState<CaseDetail | null>(null);
    const [loading, setLoading] = useState(true);
    const [refreshing, setRefreshing] = useState(false);
    const [loadError, setLoadError] = useState<string | null>(null);

    const [sendingMessage, setSendingMessage] = useState(false);
    const [messageError, setMessageError] = useState<string | null>(null);

    const [sensitiveToggle, setSensitiveToggle] = useState(initialCase?.category === 'sensitive_media');
    const [staged, setStaged] = useState<StagedAttachment | null>(null);
    const [previewUrl, setPreviewUrl] = useState<string | null>(null);
    const [revealPreview, setRevealPreview] = useState(false);
    const [attachmentNote, setAttachmentNote] = useState('');
    const [loadingFile, setLoadingFile] = useState(false);
    const [uploadingAttachment, setUploadingAttachment] = useState(false);
    const [attachmentError, setAttachmentError] = useState<string | null>(null);
    const [attachmentSuccess, setAttachmentSuccess] = useState<string | null>(null);
    const [confirmingClose, setConfirmingClose] = useState(false);
    const [closingCase, setClosingCase] = useState(false);
    const [closeError, setCloseError] = useState<string | null>(null);
    const [confirmingDelete, setConfirmingDelete] = useState(false);
    const [deletingCase, setDeletingCase] = useState(false);
    const [deleteError, setDeleteError] = useState<string | null>(null);
    const [confirmingReopen, setConfirmingReopen] = useState(false);
    const [reopeningCase, setReopeningCase] = useState(false);
    const [reopenError, setReopenError] = useState<string | null>(null);
    const [isNarrowLayout, setIsNarrowLayout] = useState(() =>
        typeof window !== 'undefined' && typeof window.matchMedia === 'function'
            ? window.matchMedia('(max-width: 959px)').matches
            : false,
    );

    const abortRef = useRef<AbortController | null>(null);
    const mutationEpochRef = useRef(0);
    const sendingRef = useRef(false);
    const uploadingRef = useRef(false);
    const closingRef = useRef(false);
    const deletingRef = useRef(false);
    const reopeningRef = useRef(false);
    const detailRef = useRef<CaseDetail | null>(null);
    detailRef.current = detail;
    const lastFetchedAtRef = useRef(0);
    const unchangedPollsRef = useRef(0);
    const pollTimerRef = useRef<number | null>(null);
    const {
        containerRef: timelineContainerRef,
        setContainer: setTimeline,
        endRef: timelineEndRef,
        isPinned: isTimelinePinned,
        isPinnedRef: isTimelinePinnedRef,
        scrollToBottom: scrollTimelineToBottom,
    } = useStickToBottom<HTMLDivElement>();
    const savedMobileScrollTopRef = useRef<number | null>(null);
    const savedMobilePinnedRef = useRef<boolean>(true);
    const prevLastMessageIdRef = useRef<string | null>(null);
    const shouldForceScrollRef = useRef(false);
    const fileInputRef = useRef<HTMLInputElement>(null);
    const onCaseUpdatedRef = useRef(onCaseUpdated);
    onCaseUpdatedRef.current = onCaseUpdated;
    const onCaseDeletedRef = useRef(onCaseDeleted);
    onCaseDeletedRef.current = onCaseDeleted;
    const onBackRef = useRef(onBack);
    onBackRef.current = onBack;
    const filePickTokenRef = useRef(0);
    const isMountedRef = useRef(true);
    const copyHotlineTimerRef = useRef<number | null>(null);

    const activeCase = detail?.case ?? initialCase ?? null;
    const isDetailReady = detail !== null;
    const isClosed = activeCase?.status === 'closed';
    const showResolutionReopenAction = Boolean(isClosed && isNarrowLayout && mobilePane === 'info');
    const showComposerReopenAction = Boolean(isClosed && (!isNarrowLayout || mobilePane === 'chat'));
    const isSensitiveCategory = activeCase?.category === 'sensitive_media';
    const effectiveSensitive = isSensitiveCategory || sensitiveToggle;
    const sensitiveRef = useRef(effectiveSensitive);
    sensitiveRef.current = effectiveSensitive;
    const messages = detail?.messages ?? EMPTY_CASE_MESSAGES;
    const attachments = detail?.attachments ?? EMPTY_CASE_ATTACHMENTS;

    const clearStaged = useCallback(() => {
        filePickTokenRef.current += 1;
        setStaged(null);
        setRevealPreview(false);
        setAttachmentNote('');
        setLoadingFile(false);
        if (fileInputRef.current) fileInputRef.current.value = '';
    }, []);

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
            if (copyHotlineTimerRef.current !== null) {
                window.clearTimeout(copyHotlineTimerRef.current);
                copyHotlineTimerRef.current = null;
            }
        };
    }, []);

    const loadDetail = useCallback(
        async (mode: 'initial' | 'refresh' | 'poll'): Promise<boolean> => {
            abortRef.current?.abort();
            const controller = new AbortController();
            abortRef.current = controller;
            const epochAtStart = mutationEpochRef.current;

            if (mode === 'initial') {
                setLoading(true);
                setLoadError(null);
            } else if (mode === 'refresh') {
                setRefreshing(true);
                setLoadError(null);
                unchangedPollsRef.current = 0;
            }

            try {
                const loaded = await client.getStudentCase(caseId, controller.signal);
                if (!isMountedRef.current || controller.signal.aborted || epochAtStart !== mutationEpochRef.current) {
                    return false;
                }
                lastFetchedAtRef.current = Date.now();
                const unchanged = areCaseDetailsEqual(detailRef.current, loaded);
                if (!unchanged) {
                    detailRef.current = loaded;
                    setDetail(loaded);
                    onCaseUpdatedRef.current(loaded.case);
                    unchangedPollsRef.current = 0;
                } else if (mode === 'poll') {
                    unchangedPollsRef.current += 1;
                }
                setLoadError(null);
                if (loaded.case.category === 'sensitive_media') {
                    setSensitiveToggle(true);
                    setStaged((prev) => (prev ? { ...prev, file: null } : null));
                    setRevealPreview(false);
                }
                return !unchanged;
            } catch (error) {
                if (!isMountedRef.current || controller.signal.aborted) return false;
                if (mode !== 'poll') {
                    setLoadError(errorText(error, 'Không tải được hồ sơ.'));
                } else {
                    unchangedPollsRef.current += 1;
                }
                return false;
            } finally {
                if (abortRef.current === controller) {
                    abortRef.current = null;
                    if (isMountedRef.current) {
                        setLoading(false);
                        setRefreshing(false);
                    }
                }
            }
        },
        [caseId, client],
    );

    useEffect(() => {
        if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') {
            return;
        }
        const mediaQuery = window.matchMedia('(max-width: 959px)');
        const syncLayout = () => setIsNarrowLayout(mediaQuery.matches);
        syncLayout();
        if (typeof mediaQuery.addEventListener === 'function') {
            mediaQuery.addEventListener('change', syncLayout);
            return () => mediaQuery.removeEventListener('change', syncLayout);
        }
        return undefined;
    }, []);

    useEffect(() => {
        prevLastMessageIdRef.current = null;
        shouldForceScrollRef.current = false;
        setHasUnseenReply(false);
        scrollTimelineToBottom(true);
        void loadDetail('initial');
        return () => abortRef.current?.abort();
    }, [loadDetail, scrollTimelineToBottom]);

    useEffect(() => {
        if (isClosed || sseConnected) return;
        let cancelled = false;

        const clearPollTimer = () => {
            if (pollTimerRef.current !== null) {
                window.clearTimeout(pollTimerRef.current);
                pollTimerRef.current = null;
            }
        };

        const nextPollDelayMs = () =>
            applyPollJitter(
                Math.min(
                    DETAIL_POLL_MAX_MS,
                    DETAIL_POLL_BASE_MS + unchangedPollsRef.current * DETAIL_POLL_STEP_MS,
                ),
            );

        const scheduleNextPoll = () => {
            clearPollTimer();
            if (cancelled || document.visibilityState !== 'visible' || navigator.onLine === false) {
                return;
            }
            pollTimerRef.current = window.setTimeout(() => {
                pollTimerRef.current = null;
                if (cancelled) return;
                if (
                    document.visibilityState === 'visible' &&
                    navigator.onLine !== false &&
                    !abortRef.current &&
                    !sendingRef.current &&
                    !uploadingRef.current &&
                    !closingRef.current &&
                    !reopeningRef.current
                ) {
                    void loadDetail('poll').finally(() => {
                        if (!cancelled) scheduleNextPoll();
                    });
                    return;
                }
                scheduleNextPoll();
            }, nextPollDelayMs());
        };

        const wakeAndSync = () => {
            if (cancelled || document.visibilityState !== 'visible' || navigator.onLine === false) {
                clearPollTimer();
                return;
            }
            unchangedPollsRef.current = 0;
            const elapsed = Date.now() - lastFetchedAtRef.current;
            if (
                elapsed >= VISIBILITY_RESYNC_MIN_AGE_MS &&
                !abortRef.current &&
                !sendingRef.current &&
                !uploadingRef.current &&
                !closingRef.current
            ) {
                clearPollTimer();
                void loadDetail('poll').finally(() => {
                    if (!cancelled) scheduleNextPoll();
                });
                return;
            }
            scheduleNextPoll();
        };

        const handleOffline = () => {
            clearPollTimer();
        };

        document.addEventListener('visibilitychange', wakeAndSync);
        window.addEventListener('online', wakeAndSync);
        window.addEventListener('offline', handleOffline);
        scheduleNextPoll();

        return () => {
            cancelled = true;
            clearPollTimer();
            document.removeEventListener('visibilitychange', wakeAndSync);
            window.removeEventListener('online', wakeAndSync);
            window.removeEventListener('offline', handleOffline);
        };
    }, [isClosed, loadDetail, sseConnected]);

    useEffect(() => {
        if (isTimelinePinned) {
            setHasUnseenReply(false);
        }
    }, [isTimelinePinned]);

    useEffect(() => {
        if (caseSyncNonce > 0) {
            unchangedPollsRef.current = 0;
            void loadDetail('poll');
        }
    }, [caseSyncNonce, loadDetail]);

    useEffect(() => {
        if (detail?.case.id !== caseId) {
            return;
        }
        const markReadIfVisible = () => {
            if (typeof document === 'undefined' || document.visibilityState === 'visible') {
                onCaseRead?.(caseId);
            }
        };
        markReadIfVisible();
        document.addEventListener('visibilitychange', markReadIfVisible);
        return () => {
            document.removeEventListener('visibilitychange', markReadIfVisible);
        };
    }, [caseId, detail?.case.id, detail?.case.updated_at, onCaseRead]);

    useEffect(() => {
        if (isClosed && messageError) {
            setMessageError(null);
        }
    }, [isClosed, messageError]);

    useEffect(() => {
        if (!isNarrowLayout || mobilePane !== 'chat') {
            return;
        }
        const savedTop = savedMobileScrollTopRef.current;
        const wasPinned = savedMobilePinnedRef.current;
        savedMobileScrollTopRef.current = null;
        if (wasPinned) {
            scrollTimelineToBottom(true);
            return;
        }
        if (savedTop !== null && timelineContainerRef.current) {
            timelineContainerRef.current.scrollTop = savedTop;
        }
    }, [isNarrowLayout, mobilePane, scrollTimelineToBottom, timelineContainerRef]);

    const lastMessageId = messages[messages.length - 1]?.id;
    useEffect(() => {
        if (prevLastMessageIdRef.current === null) {
            if (detail !== null) {
                prevLastMessageIdRef.current = lastMessageId ?? '';
                if (lastMessageId) {
                    scrollTimelineToBottom(true);
                }
            }
            return;
        }
        if (!lastMessageId || prevLastMessageIdRef.current === lastMessageId) {
            return;
        }
        const latestMessage = messages[messages.length - 1];
        prevLastMessageIdRef.current = lastMessageId;
        if (
            latestMessage &&
            latestMessage.sender_role !== 'student' &&
            typeof document !== 'undefined' &&
            document.visibilityState === 'visible'
        ) {
            playNotificationSound('pop');
        }
        if (shouldForceScrollRef.current) {
            shouldForceScrollRef.current = false;
            setHasUnseenReply(false);
            scrollTimelineToBottom();
            return;
        }
        if (!isTimelinePinnedRef.current) {
            setHasUnseenReply(true);
        }
    }, [detail, isTimelinePinnedRef, lastMessageId, messages, scrollTimelineToBottom]);

    const sendMessage = useCallback(
        async (text: string): Promise<boolean> => {
            const trimmed = text.trim();
            if (!trimmed || sendingRef.current || isClosed || !detailRef.current) return false;
            sendingRef.current = true;
            mutationEpochRef.current += 1;
            setSendingMessage(true);
            setMessageError(null);
            try {
                const sent = await client.sendStudentMessage(caseId, trimmed);
                onDraftChange?.(caseId, '');
                if (!isMountedRef.current) return true;
                playNotificationSound('send');
                mutationEpochRef.current += 1;
                unchangedPollsRef.current = 0;
                shouldForceScrollRef.current = true;
                if (!detailRef.current) {
                    void loadDetail('refresh');
                    return true;
                }
                const needsEscalationSync = detailRef.current.case.lane !== 'red';
                setDetail((current) => {
                    if (!current) return current;
                    const nextMessages = current.messages.some((item) => item.id === sent.id)
                        ? current.messages
                        : [...current.messages, sent];
                    const nextDetail = { ...current, messages: nextMessages };
                    detailRef.current = nextDetail;
                    return nextDetail;
                });
                if (needsEscalationSync) {
                    void loadDetail('poll');
                }
                return true;
            } catch (error) {
                if (!isMountedRef.current) return false;
                setMessageError(errorText(error, 'Không gửi được tin nhắn.'));
                if (error instanceof ApiError && error.status === 400 && error.serverMessage.includes('transition')) {
                    void loadDetail('refresh');
                }
                return false;
            } finally {
                sendingRef.current = false;
                if (isMountedRef.current) {
                    setSendingMessage(false);
                }
            }
        },
        [caseId, client, isClosed, loadDetail, onDraftChange],
    );

    const clearMessageError = useCallback(() => {
        setMessageError(null);
    }, []);

    const handleMobilePaneChange = useCallback(
        (nextPane: 'chat' | 'info') => {
            if (nextPane === 'info' && mobilePane === 'chat' && timelineContainerRef.current) {
                savedMobileScrollTopRef.current = timelineContainerRef.current.scrollTop;
                savedMobilePinnedRef.current = isTimelinePinnedRef.current;
            }
            setMobilePane(nextPane);
        },
        [isTimelinePinnedRef, mobilePane, timelineContainerRef],
    );

    const handleSensitiveToggle = (next: boolean) => {
        if (isSensitiveCategory) return;
        setSensitiveToggle(next);
        setAttachmentError(null);
        if (next) {
            setRevealPreview(false);
            setStaged((prev) => (prev ? { ...prev, file: null } : null));
        } else if (staged && !staged.file) {
            clearStaged();
            setAttachmentError('Tệp cũ chỉ lưu xác thực, không có tệp gốc. Chọn lại ảnh nếu cần gửi tệp gốc.');
        }
    };

    const handleFileChange = async (event: ChangeEvent<HTMLInputElement>) => {
        const picked = event.target.files?.[0];
        event.target.value = '';
        if (!picked) return;
        const pickToken = ++filePickTokenRef.current;
        setLoadingFile(true);
        setAttachmentError(null);
        setAttachmentSuccess(null);
        try {
            const normalizedMime = resolveSafeMediaMimeType(picked);
            if (
                picked.size === 0 ||
                (!SAFE_IMAGE_MIME_TYPES.has(normalizedMime) && !SAFE_VIDEO_MIME_TYPES.has(normalizedMime))
            ) {
                throw new Error('Chỉ hỗ trợ tệp ảnh (JPG, PNG, WEBP, GIF, HEIC) hoặc video (MP4, MOV, WEBM).');
            }
            if (!sensitiveRef.current && picked.size > MAX_UPLOAD_BYTES) {
                throw new Error('Tệp vượt quá 5 MB.');
            }
            if (picked.size > MAX_SENSITIVE_HASH_BYTES) {
                throw new Error(SENSITIVE_FILE_TOO_LARGE_MESSAGE);
            }
            const hash = await sha256Hex(picked);
            if (!isMountedRef.current || pickToken !== filePickTokenRef.current) return;
            if (!sensitiveRef.current && picked.size > MAX_UPLOAD_BYTES) {
                throw new Error('Tệp vượt quá 5 MB.');
            }
            const mimeType = normalizedMime;
            const isSensitiveNow = sensitiveRef.current;
            const keepFile = !isSensitiveNow && picked.size <= MAX_UPLOAD_BYTES;
            setRevealPreview(false);
            setStaged({
                file: keepFile ? picked : null,
                mimeType,
                filename: picked.name || 'evidence',
                sha256Hash: hash,
                byteCount: picked.size,
            });
        } catch (error) {
            if (!isMountedRef.current || pickToken !== filePickTokenRef.current) return;
            clearStaged();
            setAttachmentError(errorText(error, 'Không đọc được tệp.'));
        } finally {
            if (isMountedRef.current && pickToken === filePickTokenRef.current) {
                setLoadingFile(false);
            }
        }
    };

    const handleUploadAttachment = async () => {
        if (!staged || uploadingRef.current || isClosed || !detailRef.current) return;
        uploadingRef.current = true;
        mutationEpochRef.current += 1;
        setUploadingAttachment(true);
        setAttachmentError(null);
        setAttachmentSuccess(null);
        const trimmedNote = attachmentNote.trim();
        const sensitive = effectiveSensitive;
        try {
            let uploaded: CaseAttachment;
            if (sensitive || !staged.file) {
                const finalNote = sensitive
                    ? trimmedNote
                        ? capScalars(`[Ảnh/video nhạy cảm dưới 18 tuổi] ${trimmedNote}`, 950)
                        : '[Ảnh/video nhạy cảm dưới 18 tuổi, không lưu tệp gốc]'
                    : trimmedNote || '[Chỉ gửi mã SHA-256, không kèm ảnh]';
                uploaded = await client.addStudentAttachmentMetadata(caseId, {
                    mime_type: staged.mimeType,
                    metadata_note: finalNote,
                    sha256_hash: staged.sha256Hash,
                    sensitive_under_18: sensitive,
                });
            } else {
                uploaded = await client.uploadStudentAttachmentFile(caseId, staged.file, staged.filename, {
                    mime_type: staged.mimeType,
                    metadata_note: capScalars(trimmedNote, 950),
                    sha256_hash: staged.sha256Hash,
                    sensitive_under_18: false,
                });
            }
            if (!isMountedRef.current) return;
            mutationEpochRef.current += 1;
            clearStaged();
            setAttachmentSuccess(
                sensitive
                    ? 'Đã lưu mô tả và xác thực tệp (không tải tệp gốc).'
                    : 'Đã thêm bằng chứng.',
            );
            const baseDetail = detailRef.current;
            if (!baseDetail) {
                void loadDetail('refresh');
                return;
            }
            const updatedCase: CaseItem = sensitive
                ? { ...baseDetail.case, lane: 'red' }
                : baseDetail.case;
            setDetail((current) => {
                if (!current) return current;
                const nextCase: CaseItem = sensitive ? { ...current.case, lane: 'red' } : current.case;
                const nextAttachments = current.attachments.some((item) => item.id === uploaded.id)
                    ? current.attachments
                    : [...current.attachments, uploaded];
                const nextDetail = { ...current, case: nextCase, attachments: nextAttachments };
                detailRef.current = nextDetail;
                return nextDetail;
            });
            onCaseUpdatedRef.current(updatedCase);
            if (sensitive) {
                void loadDetail('poll');
            }
        } catch (error) {
            if (!isMountedRef.current) return;
            setAttachmentError(errorText(error, 'Không gửi được bằng chứng.'));
        } finally {
            uploadingRef.current = false;
            if (isMountedRef.current) {
                setUploadingAttachment(false);
            }
        }
    };

    const handleCloseCase = useCallback(
        async (note: string) => {
            if (closingRef.current || isClosed) return;
            closingRef.current = true;
            mutationEpochRef.current += 1;
            setClosingCase(true);
            setCloseError(null);
            try {
                const closed = await client.closeStudentCase(caseId, note.trim());
                if (!isMountedRef.current) return;
                mutationEpochRef.current += 1;
                clearStaged();
                setDetail((current) =>
                    current ? { ...current, case: closed } : { case: closed, messages: [], attachments: [] },
                );
                onCaseUpdatedRef.current(closed);
                setConfirmingClose(false);
            } catch (error) {
                if (!isMountedRef.current) return;
                setCloseError(errorText(error, 'Không đóng được hồ sơ.'));
                if (error instanceof ApiError && error.status === 400 && error.serverMessage.includes('transition')) {
                    void loadDetail('refresh');
                }
            } finally {
                closingRef.current = false;
                if (isMountedRef.current) {
                    setClosingCase(false);
                }
            }
        },
        [caseId, clearStaged, client, isClosed, loadDetail],
    );

    const handleDeleteCase = useCallback(
        async (confirmCode: string) => {
            const expected = detailRef.current?.case.case_code.trim() ?? initialCase?.case_code.trim() ?? '';
            const matched =
                expected !== '' && confirmCode.trim().toUpperCase() === expected.toUpperCase();
            if (deletingRef.current || !isClosed || !matched) return;
            deletingRef.current = true;
            mutationEpochRef.current += 1;
            setDeletingCase(true);
            setDeleteError(null);
            try {
                await client.deleteStudentCase(caseId, confirmCode.trim());
                if (!isMountedRef.current) return;
                setConfirmingDelete(false);
                onCaseDeletedRef.current?.(caseId);
                onBackRef.current();
            } catch (error) {
                if (!isMountedRef.current) return;
                setDeleteError(errorText(error, 'Không xóa được hồ sơ.'));
            } finally {
                deletingRef.current = false;
                if (isMountedRef.current) {
                    setDeletingCase(false);
                }
            }
        },
        [caseId, client, initialCase?.case_code, isClosed],
    );

    const openReopenSheet = useCallback(() => {
        setReopenError(null);
        setConfirmingReopen(true);
    }, []);

    const handleReopenCase = useCallback(
        async (note: string, imminentDanger: boolean) => {
            if (reopeningRef.current || !isClosed) return;
            reopeningRef.current = true;
            mutationEpochRef.current += 1;
            setReopeningCase(true);
            setReopenError(null);
            try {
                const reopenedDetail = await client.reopenStudentCase(caseId, {
                    note: note.trim(),
                    imminent_danger: imminentDanger,
                });
                if (!isMountedRef.current) return;
                mutationEpochRef.current += 1;
                shouldForceScrollRef.current = true;
                detailRef.current = reopenedDetail;
                setDetail(reopenedDetail);
                onCaseUpdatedRef.current(reopenedDetail.case);
                setConfirmingReopen(false);
                if (isNarrowLayout) {
                    setMobilePane('chat');
                }
            } catch (error) {
                if (!isMountedRef.current) return;
                setReopenError(errorText(error, 'Không mở lại được hồ sơ.'));
                if (
                    error instanceof ApiError &&
                    error.status === 400 &&
                    error.serverMessage.includes('only closed cases can be reopened')
                ) {
                    void loadDetail('refresh');
                }
            } finally {
                reopeningRef.current = false;
                if (isMountedRef.current) {
                    setReopeningCase(false);
                }
            }
        },
        [caseId, client, isClosed, isNarrowLayout, loadDetail],
    );

    const handleDismissCloseSheet = useCallback(() => {
        if (!closingRef.current) {
            setConfirmingClose(false);
            setCloseError(null);
        }
    }, []);

    const handleDismissReopenSheet = useCallback(() => {
        if (!reopeningRef.current) {
            setConfirmingReopen(false);
            setReopenError(null);
        }
    }, []);

    const handleDismissDeleteSheet = useCallback(() => {
        if (!deletingRef.current) {
            setConfirmingDelete(false);
            setDeleteError(null);
        }
    }, []);

    const clearDeleteError = useCallback(() => {
        setDeleteError(null);
    }, []);

    if (!activeCase && loading) {
        return (
            <div className="st-case-fallback">
                <div className="st-case-nav">
                    <button type="button" className="st-btn st-btn--ghost st-case-back" onClick={onBack}>
                        <ArrowLeft size={18} aria-hidden="true" />
                        Hồ sơ
                    </button>
                </div>
                <Spinner label="Đang tải hồ sơ…" />
            </div>
        );
    }

    if (!activeCase && loadError) {
        return (
            <div className="st-case-fallback">
                <div className="st-case-nav">
                    <button type="button" className="st-btn st-btn--ghost st-case-back" onClick={onBack}>
                        <ArrowLeft size={18} aria-hidden="true" />
                        Hồ sơ
                    </button>
                </div>
                <section className="st-case-error">
                    <TriangleAlert size={30} className="st-case-error-icon st-tone-yellow" aria-hidden="true" />
                    <h2>Không tải được hồ sơ</h2>
                    <p className="st-muted">{loadError}</p>
                    <button type="button" className="st-btn st-btn--primary" onClick={() => void loadDetail('initial')}>
                        <RefreshCw size={16} aria-hidden="true" />
                        Thử lại
                    </button>
                </section>
            </div>
        );
    }

    if (!activeCase) return null;

    const lane = laneMeta(activeCase.lane);
    const category = categoryMeta(activeCase.category);
    const CategoryIcon = category.icon;
    const scrollToLatest = () => {
        setHasUnseenReply(false);
        scrollTimelineToBottom();
    };

    const handleHotlineCopied = () => {
        if (copyHotlineTimerRef.current !== null) {
            window.clearTimeout(copyHotlineTimerRef.current);
            copyHotlineTimerRef.current = null;
        }
        setHotlineCopiedAnnouncement('Đã sao chép số 111');
        copyHotlineTimerRef.current = window.setTimeout(() => {
            copyHotlineTimerRef.current = null;
            if (isMountedRef.current) {
                setHotlineCopiedAnnouncement('');
            }
        }, 2000);
    };

    return (
        <div className={`st-case st-case--mobile-${mobilePane}`}>
            <div className="st-case-nav">
                <button type="button" className="st-btn st-btn--ghost st-case-back" onClick={onBack}>
                    <ArrowLeft size={18} aria-hidden="true" />
                    Hồ sơ
                </button>
                <div className="st-case-nav-actions">
                    {!isClosed ? (
                        <button
                            type="button"
                            className="st-btn st-btn--ghost st-case-close-btn"
                            onClick={() => {
                                setCloseError(null);
                                setConfirmingClose(true);
                            }}
                            disabled={loading || closingCase}
                        >
                            <CheckCircle2 size={16} aria-hidden="true" />
                            Đóng hồ sơ
                        </button>
                    ) : (
                        <button
                            type="button"
                            className="st-btn st-btn--ghost st-case-delete-btn"
                            onClick={() => {
                                setDeleteError(null);
                                setConfirmingDelete(true);
                            }}
                            disabled={loading || deletingCase}
                        >
                            <Trash2 size={16} aria-hidden="true" />
                            Xóa hồ sơ
                        </button>
                    )}
                    <button
                        type="button"
                        className="st-icon-btn"
                        onClick={() => void loadDetail('refresh')}
                        disabled={refreshing || loading}
                        aria-label="Làm mới hồ sơ"
                        title="Làm mới"
                    >
                        <RefreshCw size={17} className={refreshing ? 'st-spin' : ''} aria-hidden="true" />
                    </button>
                </div>
            </div>

            {loadError ? (
                <div className="st-case-load-notice">
                    <Notice tone="yellow" icon={TriangleAlert} role="alert">
                        <p>{loadError}</p>
                        <button
                            type="button"
                            className="st-btn st-btn--ghost st-btn--sm st-case-retry-inline"
                            onClick={() => void loadDetail('refresh')}
                            disabled={refreshing || loading}
                        >
                            <RefreshCw size={14} aria-hidden="true" />
                            Thử lại
                        </button>
                    </Notice>
                </div>
            ) : null}

            <div className="st-case-mobile-tabs">
                <SegmentedControl
                    mode="tabs"
                    fullWidth
                    size="md"
                    label="Chế độ xem hồ sơ"
                    value={mobilePane}
                    onValueChange={handleMobilePaneChange}
                    options={[
                        {
                            value: 'chat',
                            label: `Tin nhắn${messages.length > 0 ? ` (${messages.length})` : ''}`,
                        },
                        {
                            value: 'info',
                            label: `Chi tiết & Bằng chứng${attachments.length > 0 ? ` (${attachments.length})` : ''}`,
                        },
                    ]}
                />
            </div>

            <div className="st-case-split">
                <div className="st-case-details-rail" data-lenis-prevent>
                    <div className="st-case-summary-col st-stack">
                    <section
                        className={`st-case-overview st-tone-${lane.tone}`}
                        aria-labelledby="st-case-code-title"
                    >
                        <div className="st-case-header">
                            <span className={`st-case-cat-icon st-tone-${category.tone}`} aria-hidden="true">
                                <CategoryIcon size={22} />
                            </span>
                            <div className="st-case-header-text">
                                <h1 id="st-case-code-title" className="st-case-code st-mono">
                                    {activeCase.case_code}
                                </h1>
                                <p className="st-case-category">{category.label}</p>
                            </div>
                        </div>

                        <div className="st-case-pills">
                            <Pill icon={lane.icon} label={lane.label} tone={lane.tone} />
                            {activeCase.is_witness ? <Pill icon={Eye} label="Báo hộ bạn" tone="blue" /> : null}
                            {activeCase.escalated_to_school ? (
                                <Pill icon={Building2} label="Phối hợp trường" tone="blue" />
                            ) : null}
                        </div>

                        {!isClosed && lane.sla ? <p className="st-small st-muted">{lane.sla}</p> : null}

                        <div className="st-case-stepper">
                            <CaseProgressStrip status={activeCase.status} showLabels />
                        </div>

                        <dl className="st-case-facts">
                            <div>
                                <dt>Gửi lúc</dt>
                                <dd>{formatShortDateTime(activeCase.created_at)}</dd>
                            </div>
                            {activeCase.sla_due_at?.trim() ? (
                                <div>
                                    <dt>Hạn phản hồi</dt>
                                    <dd>{formatShortDateTime(activeCase.sla_due_at)}</dd>
                                </div>
                            ) : null}
                            {activeCase.incident_location?.trim() ? (
                                <div>
                                    <dt>Địa điểm</dt>
                                    <dd>{activeCase.incident_location}</dd>
                                </div>
                            ) : null}
                            {activeCase.occurred_at?.trim() ? (
                                <div>
                                    <dt>Xảy ra lúc</dt>
                                    <dd>{formatShortDateTime(activeCase.occurred_at)}</dd>
                                </div>
                            ) : null}
                            {activeCase.description?.trim() ? (
                                <div className="st-case-fact--wide">
                                    <dt>Mô tả</dt>
                                    <dd className="st-case-description">{activeCase.description}</dd>
                                </div>
                            ) : null}
                        </dl>

                        {isClosed ? (
                            <div className="st-case-resolution st-tone-green">
                                <div className="st-case-resolution-head">
                                    <BadgeCheck size={17} aria-hidden="true" />
                                    <strong>Kết quả xử lý</strong>
                                </div>
                                <p>{activeCase.resolution_note?.trim() || 'Hồ sơ đã đóng.'}</p>
                                {activeCase.closed_at?.trim() ? (
                                    <p className="st-hint">Đóng lúc {formatShortDateTime(activeCase.closed_at)}</p>
                                ) : null}
                                {showResolutionReopenAction ? (
                                    <div className="st-case-resolution-action">
                                        <button
                                            type="button"
                                            className="st-btn st-btn--primary st-btn--block st-case-reopen-btn"
                                            onClick={openReopenSheet}
                                            disabled={loading || reopeningCase}
                                        >
                                            <RotateCcw size={16} aria-hidden="true" />
                                            Chuyện vẫn tiếp diễn
                                        </button>
                                    </div>
                                ) : null}
                            </div>
                        ) : activeCase.resolution_note?.trim() ? (
                            <div className="st-case-note">
                                <span className="st-label">Ghi chú xử lý</span>
                                <p>{activeCase.resolution_note}</p>
                            </div>
                        ) : null}
                    </section>

                    {activeCase.lane === 'red' && !isClosed ? (
                        <section
                            className="st-case-emergency st-tone-red"
                            aria-labelledby="st-case-red-title"
                        >
                            <div className="st-case-emergency-head">
                                <OctagonAlert size={18} aria-hidden="true" />
                                <h2 id="st-case-red-title">Hỗ trợ khẩn cấp</h2>
                            </div>
                            <p className="st-small">Đang gặp nguy hiểm? Tìm người lớn tin cậy hoặc gọi 111.</p>
                            {isDesktop ? (
                                <div className="st-case-hotline-desktop">
                                    <a href="tel:111" className="st-btn st-btn--danger st-btn--block">
                                        <Phone size={17} aria-hidden="true" />
                                        Gọi 111 (24/7)
                                    </a>
                                    <CopyButton
                                        value="111"
                                        label="Sao chép số 111 (gọi từ điện thoại)"
                                        copiedLabel="Đã sao chép số 111"
                                        size="md"
                                        block
                                        onCopied={handleHotlineCopied}
                                    />
                                </div>
                            ) : (
                                <a href="tel:111" className="st-btn st-btn--danger st-btn--block">
                                    <Phone size={17} aria-hidden="true" />
                                    Gọi 111 (24/7)
                                </a>
                            )}
                        </section>
                    ) : null}
                </div>

                <section className="st-case-attachments" aria-labelledby="st-case-attachments-title">
                    <h2 id="st-case-attachments-title" className="st-section-title">
                        <Paperclip size={18} aria-hidden="true" />
                        Bằng chứng
                        {attachments.length > 0 ? <span className="st-count">{attachments.length}</span> : null}
                    </h2>

                    {loading && !detail ? (
                        <Skeleton variant="lines" rows={2} label="Đang tải bằng chứng…" />
                    ) : attachments.length === 0 ? (
                        <p className="st-small st-muted">Chưa có tệp.</p>
                    ) : (
                        <ul className="st-case-att-list">
                            {attachments.map((attachment) => (
                                <AttachmentItem key={attachment.id} attachment={attachment} />
                            ))}
                        </ul>
                    )}

                    {isClosed ? (
                        <p className="st-hint">Hồ sơ đã đóng, không thêm được tệp.</p>
                    ) : (
                        <div className="st-case-att-upload">
                            <div className="st-switch-row">
                                <span>
                                    <span className="st-switch-title" id={sensitiveLabelId}>
                                        Ảnh/video nhạy cảm dưới 18 tuổi
                                    </span>
                                    {isSensitiveCategory ? (
                                        <span className="st-hint" id={sensitiveHintId}>
                                            Tự bật cho mục này.
                                        </span>
                                    ) : (
                                        <span className="st-hint" id={sensitiveHintId}>
                                            Không tải tệp gốc lên máy chủ, chỉ lưu mô tả và xác thực tệp.
                                        </span>
                                    )}
                                </span>
                                <Switch
                                    tone="red"
                                    checked={effectiveSensitive}
                                    disabled={isSensitiveCategory || uploadingAttachment || !isDetailReady}
                                    ariaLabelledBy={sensitiveLabelId}
                                    ariaDescribedBy={sensitiveHintId}
                                    onCheckedChange={handleSensitiveToggle}
                                />
                            </div>

                            {effectiveSensitive ? (
                                <Notice tone="red" icon={Hand}>
                                    <p>{SENSITIVE_REMINDER}</p>
                                </Notice>
                            ) : null}

                            <label
                                className={`st-btn st-report-file${
                                    loadingFile || uploadingAttachment || !isDetailReady ? ' is-disabled' : ''
                                }`}
                            >
                                <ImagePlus size={17} aria-hidden="true" />
                                {effectiveSensitive ? 'Chọn tệp để xác thực' : 'Thêm ảnh/video (tối đa 5 MB)'}
                                <input
                                    ref={fileInputRef}
                                    type="file"
                                    accept={SAFE_MEDIA_ACCEPT}
                                    className="st-report-file-input"
                                    disabled={loadingFile || uploadingAttachment || !isDetailReady}
                                    onChange={handleFileChange}
                                />
                            </label>

                            {loadingFile ? <Spinner label="Đang kiểm tra tệp…" /> : null}

                            {attachmentError ? (
                                <Notice tone="yellow" icon={TriangleAlert} role="alert">
                                    <p>{attachmentError}</p>
                                </Notice>
                            ) : null}

                            <div role="status" aria-live="polite">
                                {attachmentSuccess ? (
                                    <Notice tone="green" icon={CheckCircle2}>
                                        <p>{attachmentSuccess}</p>
                                    </Notice>
                                ) : null}
                            </div>

                            {staged ? (
                                <div className="st-report-evidence-item">
                                    {previewUrl ? (
                                        <div className="st-report-preview">
                                            <img
                                                src={previewUrl}
                                                alt={revealPreview ? 'Ảnh bằng chứng' : 'Ảnh bằng chứng đang làm mờ'}
                                                className={revealPreview ? 'is-revealed' : ''}
                                            />
                                            {!revealPreview ? (
                                                <span className="st-report-preview-badge" aria-hidden="true">
                                                    <EyeOff size={14} />
                                                    Đang làm mờ
                                                </span>
                                            ) : null}
                                            <button
                                                type="button"
                                                className="st-btn st-report-preview-toggle"
                                                aria-pressed={revealPreview}
                                                onClick={() => setRevealPreview((prev) => !prev)}
                                            >
                                                {revealPreview ? (
                                                    <EyeOff size={15} aria-hidden="true" />
                                                ) : (
                                                    <Eye size={15} aria-hidden="true" />
                                                )}
                                                {revealPreview ? 'Làm mờ' : 'Xem ảnh'}
                                            </button>
                                        </div>
                                    ) : null}

                                    <div className="st-report-evidence-meta">
                                        <span className="st-small st-muted">
                                            {staged.mimeType.startsWith('video/') ? 'Video' : 'Ảnh'} ·{' '}
                                            {formatBytes(staged.byteCount)}
                                            {effectiveSensitive || !staged.file ? ' · Không gửi tệp gốc' : ''}
                                        </span>
                                        <button
                                            type="button"
                                            className="st-btn st-btn--ghost"
                                            disabled={uploadingAttachment}
                                            onClick={clearStaged}
                                        >
                                            <Trash2 size={15} aria-hidden="true" />
                                            Bỏ chọn
                                        </button>
                                    </div>

                                    <input
                                        className="st-input"
                                        aria-label="Ghi chú bằng chứng"
                                        placeholder="Ghi chú bằng chứng"
                                        value={attachmentNote}
                                        maxLength={950}
                                        disabled={uploadingAttachment}
                                        onChange={(event) => setAttachmentNote(capScalars(event.target.value, 950))}
                                    />

                                    <button
                                        type="button"
                                        className={`st-btn st-btn--block ${
                                            effectiveSensitive ? 'st-btn--danger' : 'st-btn--primary'
                                        }`}
                                        disabled={uploadingAttachment || !isDetailReady}
                                        onClick={() => void handleUploadAttachment()}
                                    >
                                        {uploadingAttachment
                                            ? 'Đang gửi…'
                                            : effectiveSensitive
                                              ? 'Gửi mô tả & xác thực tệp'
                                              : 'Gửi bằng chứng'}
                                    </button>
                                </div>
                            ) : null}
                        </div>
                    )}
                </section>
                </div>

                <section className="st-case-chat" aria-labelledby="st-case-chat-title">
                    <div className="st-case-chat-head">
                        <h2 id="st-case-chat-title" className="st-section-title">
                            <MessagesSquare size={18} aria-hidden="true" />
                            Tin nhắn ẩn danh
                            {messages.length > 0 ? <span className="st-count">{messages.length}</span> : null}
                        </h2>
                    </div>

                    {messageError ? (
                        <div className="st-case-chat-error">
                            <Notice tone="red" icon={TriangleAlert} role="alert">
                                <div className="st-case-chat-error-row">
                                    <p>{messageError}</p>
                                    <button
                                        type="button"
                                        className="st-case-chat-error-dismiss"
                                        aria-label="Đóng thông báo lỗi"
                                        onClick={() => setMessageError(null)}
                                    >
                                        <X size={15} aria-hidden="true" />
                                    </button>
                                </div>
                            </Notice>
                        </div>
                    ) : null}

                    <div className="st-case-timeline-wrap">
                        <div
                            ref={setTimeline}
                            className="st-case-timeline"
                            data-lenis-prevent
                        >
                            <div
                                className="st-case-timeline-inner"
                                role={messages.length > 0 ? 'log' : undefined}
                                aria-live={messages.length > 0 ? 'polite' : undefined}
                                aria-relevant="additions"
                            >
                                {loading && !detail ? (
                                    <Spinner label="Đang tải tin nhắn…" />
                                ) : messages.length === 0 ? (
                                    <div className="st-empty st-case-chat-empty">
                                        <span className="st-empty-icon">
                                            <MessagesSquare size={20} aria-hidden="true" />
                                        </span>
                                        <strong>Chưa có tin nhắn</strong>
                                        <span>Nhắn thêm chi tiết khi cần.</span>
                                    </div>
                                ) : (
                                    messages.map((message, index) => {
                                        const previous = index > 0 ? messages[index - 1] : null;
                                        return (
                                            <ChatBubble
                                                key={message.id}
                                                message={message}
                                                grouped={previous?.sender_role === message.sender_role}
                                            />
                                        );
                                    })
                                )}
                                <div ref={timelineEndRef} aria-hidden="true" />
                            </div>
                        </div>
                        {(hasUnseenReply || !isTimelinePinned) && messages.length > 0 ? (
                            <button
                                type="button"
                                className="st-btn st-btn--primary st-btn--sm st-case-jump"
                                aria-label={hasUnseenReply ? 'Đến tin nhắn mới' : 'Đến tin nhắn mới nhất'}
                                onClick={scrollToLatest}
                            >
                                <ArrowDown size={14} aria-hidden="true" />
                                {hasUnseenReply ? 'Tin nhắn mới' : 'Mới nhất'}
                            </button>
                        ) : null}
                    </div>

                    <StudentCaseComposer
                        key={caseId}
                        caseId={caseId}
                        initialDraft={initialDraft}
                        onDraftChange={onDraftChange}
                        onClearError={clearMessageError}
                        isClosed={Boolean(isClosed)}
                        showClosedReopenAction={showComposerReopenAction}
                        reopeningCase={reopeningCase}
                        onRequestReopen={openReopenSheet}
                        isReady={isDetailReady}
                        sendingMessage={sendingMessage}
                        onSendMessage={sendMessage}
                    />
                </section>
            </div>

            <span className="sr-only" role="status" aria-live="polite">
                {hotlineCopiedAnnouncement}
            </span>

            {confirmingClose && !isClosed ? (
                <CloseCaseSheet
                    closingCase={closingCase}
                    closeError={closeError}
                    onClose={handleDismissCloseSheet}
                    onConfirm={handleCloseCase}
                />
            ) : null}

            {confirmingReopen && isClosed ? (
                <ReopenCaseSheet
                    reopeningCase={reopeningCase}
                    reopenError={reopenError}
                    onClose={handleDismissReopenSheet}
                    onConfirm={handleReopenCase}
                />
            ) : null}

            {confirmingDelete && isClosed ? (
                <DeleteCaseSheet
                    caseCode={activeCase.case_code}
                    deletingCase={deletingCase}
                    deleteError={deleteError}
                    onClearError={clearDeleteError}
                    onClose={handleDismissDeleteSheet}
                    onConfirm={handleDeleteCase}
                />
            ) : null}
        </div>
    );
}

const CloseCaseSheet = memo(function CloseCaseSheet({
    closingCase,
    closeError,
    onClose,
    onConfirm,
}: {
    closingCase: boolean;
    closeError: string | null;
    onClose: () => void;
    onConfirm: (note: string) => Promise<void>;
}) {
    const [closeNote, setCloseNote] = useState('');

    return (
        <Sheet
            title="Đóng hồ sơ?"
            preventClose={closingCase}
            onClose={onClose}
            footer={
                <>
                    <button
                        type="button"
                        className="st-btn"
                        onClick={onClose}
                        disabled={closingCase}
                    >
                        Hủy
                    </button>
                    <button
                        type="button"
                        className="st-btn st-btn--primary"
                        onClick={() => void onConfirm(closeNote)}
                        disabled={closingCase}
                    >
                        {closingCase ? 'Đang đóng…' : 'Đóng hồ sơ'}
                    </button>
                </>
            }
        >
            <form
                className="st-case-close-sheet"
                onSubmit={(event) => {
                    event.preventDefault();
                    void onConfirm(closeNote);
                }}
            >
                <p className="st-small st-muted">
                    Sau khi đóng, bạn vẫn xem lại được hồ sơ nhưng không gửi thêm tin nhắn hay tệp.
                </p>
                <label className="st-field">
                    <span className="st-label">Ghi chú (tùy chọn)</span>
                    <input
                        className="st-input"
                        aria-label="Ghi chú đóng hồ sơ"
                        placeholder="Ví dụ: Sự việc đã ổn hơn"
                        value={closeNote}
                        maxLength={500}
                        disabled={closingCase}
                        onChange={(event) => setCloseNote(capScalars(event.target.value, 500))}
                    />
                </label>
                {closeError ? (
                    <Notice tone="red" icon={TriangleAlert} role="alert">
                        <p>{closeError}</p>
                    </Notice>
                ) : null}
            </form>
        </Sheet>
    );
});

const ReopenCaseSheet = memo(function ReopenCaseSheet({
    reopeningCase,
    reopenError,
    onClose,
    onConfirm,
}: {
    reopeningCase: boolean;
    reopenError: string | null;
    onClose: () => void;
    onConfirm: (note: string, imminentDanger: boolean) => Promise<void>;
}) {
    const [reopenNote, setReopenNote] = useState('');
    const [reopenImminentDanger, setReopenImminentDanger] = useState(false);

    return (
        <Sheet
            title="Chuyện vẫn tiếp diễn?"
            preventClose={reopeningCase}
            onClose={onClose}
            footer={
                <>
                    <button
                        type="button"
                        className="st-btn"
                        onClick={onClose}
                        disabled={reopeningCase}
                    >
                        Hủy
                    </button>
                    <button
                        type="button"
                        className={`st-btn ${reopenImminentDanger ? 'st-btn--danger' : 'st-btn--primary'}`}
                        onClick={() => void onConfirm(reopenNote, reopenImminentDanger)}
                        disabled={reopeningCase}
                    >
                        {reopeningCase ? 'Đang mở lại…' : 'Mở lại hồ sơ'}
                    </button>
                </>
            }
        >
            <form
                className="st-case-close-sheet"
                onSubmit={(event) => {
                    event.preventDefault();
                    void onConfirm(reopenNote, reopenImminentDanger);
                }}
            >
                <p className="st-small st-muted">
                    Hồ sơ sẽ được mở lại ngay để tư vấn viên tiếp tục theo dõi, trò chuyện và nhận thêm bằng
                    chứng.
                </p>
                <label className="st-switch-row st-case-reopen-danger-row">
                    <span>
                        <span className="st-switch-title">Đang gặp nguy hiểm ngay bây giờ?</span>
                        <span className="st-hint">
                            Ưu tiên khẩn cấp (luồng Đỏ) để tư vấn viên xử lý ngay.
                        </span>
                    </span>
                    <input
                        type="checkbox"
                        role="switch"
                        className="st-switch"
                        checked={reopenImminentDanger}
                        disabled={reopeningCase}
                        onChange={(event) => setReopenImminentDanger(event.target.checked)}
                    />
                </label>
                <label className="st-field">
                    <span className="st-label">Chuyện gì đang tiếp tục xảy ra? (tùy chọn)</span>
                    <textarea
                        className="st-textarea"
                        aria-label="Mô tả sự việc tiếp diễn"
                        placeholder="Ví dụ: Hôm nay nhóm đó lại chặn đường và nhắn tin đe dọa mình"
                        value={reopenNote}
                        maxLength={4000}
                        disabled={reopeningCase}
                        onChange={(event) => setReopenNote(capScalars(event.target.value, 4000))}
                    />
                </label>
                {reopenError ? (
                    <Notice tone="red" icon={TriangleAlert} role="alert">
                        <p>{reopenError}</p>
                    </Notice>
                ) : null}
            </form>
        </Sheet>
    );
});

const DeleteCaseSheet = memo(function DeleteCaseSheet({
    caseCode,
    deletingCase,
    deleteError,
    onClearError,
    onClose,
    onConfirm,
}: {
    caseCode: string;
    deletingCase: boolean;
    deleteError: string | null;
    onClearError: () => void;
    onClose: () => void;
    onConfirm: (confirmCode: string) => Promise<void>;
}) {
    const [deleteConfirmCode, setDeleteConfirmCode] = useState('');
    const expectedCaseCode = caseCode.trim();
    const isDeleteCodeMatched =
        expectedCaseCode !== '' &&
        deleteConfirmCode.trim().toUpperCase() === expectedCaseCode.toUpperCase();

    return (
        <Sheet
            title="Xóa hồ sơ đã đóng?"
            onClose={onClose}
            preventClose={deletingCase}
            footer={
                <>
                    <button
                        type="button"
                        className="st-btn"
                        onClick={onClose}
                        disabled={deletingCase}
                    >
                        Hủy
                    </button>
                    <button
                        type="button"
                        className="st-btn st-btn--danger"
                        onClick={() => void onConfirm(deleteConfirmCode)}
                        disabled={!isDeleteCodeMatched || deletingCase}
                    >
                        {deletingCase ? 'Đang xóa…' : 'Xóa vĩnh viễn'}
                    </button>
                </>
            }
        >
            <div className="st-case-close-sheet">
                <p className="st-small st-muted">
                    Hồ sơ, toàn bộ tin nhắn và bằng chứng đính kèm trong hồ sơ này sẽ bị xóa vĩnh viễn và không
                    thể khôi phục.
                </p>
                <div className="st-case-delete-code-box">
                    <span className="st-hint">Mã hồ sơ cần nhập lại</span>
                    <strong className="st-mono st-case-delete-code">{caseCode}</strong>
                </div>
                <label className="st-field">
                    <span className="st-label">Nhập lại mã hồ sơ để xác nhận</span>
                    <input
                        className="st-input st-mono"
                        aria-label="Nhập lại mã hồ sơ để xác nhận"
                        placeholder={caseCode}
                        value={deleteConfirmCode}
                        autoComplete="off"
                        autoCapitalize="characters"
                        spellCheck={false}
                        disabled={deletingCase}
                        onChange={(event) => {
                            onClearError();
                            setDeleteConfirmCode(capScalars(event.target.value, 64));
                        }}
                        onKeyDown={(event) => {
                            if (
                                event.key === 'Enter' &&
                                !event.nativeEvent.isComposing &&
                                event.keyCode !== 229 &&
                                isDeleteCodeMatched &&
                                !deletingCase
                            ) {
                                event.preventDefault();
                                void onConfirm(deleteConfirmCode);
                            }
                        }}
                    />
                </label>
                {isDeleteCodeMatched ? (
                    <p className="st-small st-case-delete-match" role="status">
                        Mã hồ sơ khớp. Bạn có thể bấm Xóa vĩnh viễn.
                    </p>
                ) : deleteConfirmCode.trim() ? (
                    <p className="st-hint">Chưa khớp mã {caseCode}.</p>
                ) : null}
                {deleteError ? (
                    <Notice tone="red" icon={TriangleAlert} role="alert">
                        <p>{deleteError}</p>
                    </Notice>
                ) : null}
            </div>
        </Sheet>
    );
});

const StudentCaseComposer = memo(function StudentCaseComposer({
    caseId,
    initialDraft,
    onDraftChange,
    onClearError,
    isClosed,
    showClosedReopenAction,
    reopeningCase,
    onRequestReopen,
    isReady,
    sendingMessage,
    onSendMessage,
}: {
    caseId: string;
    initialDraft: string;
    onDraftChange?: (caseId: string, draft: string) => void;
    onClearError?: () => void;
    isClosed: boolean;
    showClosedReopenAction: boolean;
    reopeningCase: boolean;
    onRequestReopen: () => void;
    isReady: boolean;
    sendingMessage: boolean;
    onSendMessage: (text: string) => Promise<boolean>;
}) {
    const [draftMessage, setDraftMessage] = useState(initialDraft);
    const textareaRef = useRef<HTMLTextAreaElement>(null);
    const isMountedRef = useRef(true);
    const focusFrameRef = useRef<number | null>(null);

    useEffect(() => {
        isMountedRef.current = true;
        return () => {
            isMountedRef.current = false;
            if (focusFrameRef.current !== null) {
                window.cancelAnimationFrame(focusFrameRef.current);
                focusFrameRef.current = null;
            }
        };
    }, []);

    useEffect(() => {
        syncTextareaHeight(textareaRef.current, 140);
    }, [draftMessage]);

    const updateDraft = (next: string) => {
        const capped = capScalars(next, 4000);
        setDraftMessage(capped);
        onDraftChange?.(caseId, capped);
        onClearError?.();
    };

    const handleSendDraft = async () => {
        if (!isReady || sendingMessage || draftMessage.trim() === '') return;
        const sent = await onSendMessage(draftMessage);
        if (sent) {
            onDraftChange?.(caseId, '');
            if (!isMountedRef.current) return;
            setDraftMessage('');
            if (focusFrameRef.current !== null) {
                window.cancelAnimationFrame(focusFrameRef.current);
            }
            focusFrameRef.current = window.requestAnimationFrame(() => {
                focusFrameRef.current = null;
                textareaRef.current?.focus();
            });
        }
    };

    const handleQuickMeet = () => {
        const phrase = 'Mình muốn gặp trực tiếp';
        const nextText = draftMessage.trim() ? `${draftMessage.trim()}\n${phrase}` : phrase;
        updateDraft(nextText);
        textareaRef.current?.focus();
    };

    const handleComposerKeyDown = (event: KeyboardEvent<HTMLTextAreaElement>) => {
        if (sendingMessage || isImeComposing(event)) {
            return;
        }
        if (event.key === 'Enter' && !event.shiftKey && !event.repeat && !isCoarsePointerDevice()) {
            event.preventDefault();
            void handleSendDraft();
        }
    };

    const draftLength = draftMessage.length >= 3200 ? Array.from(draftMessage).length : draftMessage.length;

    return (
        <div className="st-case-composer">
            <div className="st-case-composer-inner">
                {!isClosed ? (
                    <div className="st-case-composer-top">
                        <button
                            type="button"
                            className="st-btn st-btn--tinted st-case-quick-meet"
                            disabled={!isReady || sendingMessage}
                            onClick={handleQuickMeet}
                        >
                            <Users size={15} aria-hidden="true" />
                            Mình muốn gặp trực tiếp
                        </button>
                        {draftLength >= 3200 ? (
                            <span className="st-hint st-mono">{draftLength}/4000</span>
                        ) : null}
                    </div>
                ) : showClosedReopenAction ? (
                    <div className="st-case-reopen-bar">
                        <span className="st-small st-muted">Chuyện lặp lại hoặc cần hỗ trợ tiếp?</span>
                        <button
                            type="button"
                            className="st-btn st-btn--primary st-case-reopen-btn"
                            disabled={reopeningCase}
                            onClick={onRequestReopen}
                        >
                            <RotateCcw size={16} aria-hidden="true" />
                            Chuyện vẫn tiếp diễn
                        </button>
                    </div>
                ) : null}

                <div className={`st-case-composer-pill${isClosed ? ' is-closed' : ''}`}>
                    {isClosed ? <Lock size={16} className="st-case-composer-lock" aria-hidden="true" /> : null}
                    <textarea
                        ref={textareaRef}
                        className="st-case-composer-input"
                        rows={1}
                        aria-label="Nhắn tư vấn viên"
                        placeholder={isClosed ? 'Hồ sơ đã đóng' : 'Nhắn ẩn danh…'}
                        value={draftMessage}
                        disabled={isClosed}
                        readOnly={sendingMessage}
                        onChange={(event) => {
                            if (sendingMessage) {
                                return;
                            }
                            updateDraft(event.target.value);
                        }}
                        onKeyDown={handleComposerKeyDown}
                    />
                    {!isClosed ? (
                        <button
                            type="button"
                            className="st-case-send-btn"
                            disabled={!isReady || sendingMessage || draftMessage.trim() === ''}
                            aria-label="Gửi tin nhắn"
                            onClick={() => void handleSendDraft()}
                        >
                            <Send size={16} aria-hidden="true" />
                            <span>{sendingMessage ? 'Đang gửi…' : 'Gửi'}</span>
                        </button>
                    ) : null}
                </div>
            </div>
        </div>
    );
});

const AttachmentItem = memo(function AttachmentItem({ attachment }: { attachment: CaseAttachment }) {
    const isSensitive = attachment.sensitive_under_18 === true;
    const isWithheld = !(attachment.file_path ?? '').trim();
    const displayMime = formatAttachmentType(attachment.mime_type);
    const note = attachment.metadata_note?.trim();

    return (
        <li className="st-case-att-row">
            <div className="st-case-att-top">
                <div>
                    <span className="st-case-att-mime">{displayMime}</span>
                    <span className="st-hint">{formatShortDateTime(attachment.created_at)}</span>
                </div>
                {isSensitive ? (
                    <Pill icon={Hand} label="Nhạy cảm · Không lưu tệp" tone="red" />
                ) : isWithheld ? (
                    <Pill icon={Lock} label="Không lưu tệp gốc" tone="blue" />
                ) : (
                    <Pill icon={ShieldCheck} label="Đã lưu" tone="green" />
                )}
            </div>

            {note ? <p className="st-case-att-note">{note}</p> : null}
        </li>
    );
});

const ChatBubble = memo(function ChatBubble({ message, grouped }: { message: CaseMessage; grouped: boolean }) {
    const isStudent = message.sender_role === 'student';
    return (
        <div className={`st-case-bubble-row${isStudent ? ' is-student' : ''}${grouped ? ' is-grouped' : ''}`}>
            {!isStudent ? (
                <span className={`st-case-avatar${grouped ? ' is-hidden' : ''}`} aria-hidden="true">
                    <UserCheck size={15} />
                </span>
            ) : null}
            <div className="st-case-bubble-stack">
                {!grouped ? (
                    <header className="st-case-bubble-meta">
                        {!isStudent ? <span className="st-case-bubble-role">{roleLabel(message.sender_role)}</span> : null}
                        <time dateTime={message.created_at}>{formatShortDateTime(message.created_at)}</time>
                    </header>
                ) : null}
                <article
                    className={`st-case-bubble${
                        isStudent ? ' st-case-bubble--student' : ' st-case-bubble--responder'
                    }`}
                >
                    <p className="st-case-bubble-body">{message.body}</p>
                </article>
            </div>
        </div>
    );
});
