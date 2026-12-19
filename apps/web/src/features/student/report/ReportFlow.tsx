import { memo, useEffect, useId, useRef, useState, type ReactNode } from 'react';
import { KeBenShield } from '../../../shared/components/KeBenShield';
import { useNativeShieldReaction } from '../../../shared/components/useNativeShieldReaction';
import {
    Check,
    Eye,
    EyeOff,
    Footprints,
    Hand,
    ImagePlus,
    MessagesSquare,
    MoonStar,
    OctagonAlert,
    PhoneCall,
    Repeat,
    Siren,
    Trash2,
    TriangleAlert,
    type LucideIcon,
} from 'lucide-react';
import { ApiClient, apiClient } from '../../../shared/api/client';
import { SegmentedControl } from '../../../shared/components/ui/SegmentedControl';
import { useDeviceCapabilities } from '../../../shared/device';
import { prefersReducedMotion } from '../../../shared/motion';
import type { CaseAttachment, CaseCategory, CaseItem, CaseLane, CreateCaseRequest } from '../../../shared/types/api';
import {
    CATEGORY_META,
    CATEGORY_ORDER,
    LANE_META,
    capUnicodeScalars,
    laneMeta,
    predictLane,
    toVietnamRFC3339,
    type ReportLaunch,
    type Tone,
} from '../shared/meta';
import {
    SAFE_MEDIA_ACCEPT,
    SENSITIVE_PRIVACY_REMINDER,
    formatByteCount,
} from '../shared/evidenceHash';
import { Hotline111Actions } from '../shared/Hotline111Actions';
import { Notice, Pill, Sheet, Spinner } from '../shared/ui';
import { useEvidenceStaging, type StagedEvidence } from '../shared/useEvidenceStaging';
import '../shared/evidence.css';
import './ReportFlow.css';

export interface ReportFlowProps {
    launch: ReportLaunch;
    onClose: () => void;
    onCaseCreated: (item: CaseItem) => void;
    onOpenCase: (item: CaseItem) => void;
    client?: ApiClient;
}

type ReportStep = 'category' | 'triage' | 'details';
type OccurredPreset = 'morning' | 'afternoon' | 'evening' | 'night';
type OccurredMode = 'unspecified' | OccurredPreset | 'custom';

interface SubmissionResult {
    item: CaseItem;
    attachmentFailure: string | null;
}

const STEP_LABELS: Record<ReportStep, string> = {
    category: 'Sự việc',
    triage: 'Mức độ',
    details: 'Chi tiết',
};

const OCCURRED_PRESETS: readonly { id: OccurredPreset; label: string; hour: number }[] = [
    { id: 'morning', label: 'Sáng (6–12h)', hour: 9 },
    { id: 'afternoon', label: 'Chiều (12–18h)', hour: 14 },
    { id: 'evening', label: 'Tối (18–22h)', hour: 20 },
    { id: 'night', label: 'Đêm (22–6h)', hour: 23 },
];

const OCCURRED_OPTIONS: readonly { id: OccurredMode; label: string }[] = [
    { id: 'unspecified', label: 'Không chọn' },
    ...OCCURRED_PRESETS,
    { id: 'custom', label: 'Chọn giờ cụ thể' },
];

const QUICK_LOCATIONS = ['Lớp học', 'Hành lang', 'Cổng trường', 'Zalo', 'Facebook', 'TikTok'];
const LANE_SCALE: readonly CaseLane[] = ['green', 'yellow', 'orange', 'red'];
const VIETNAM_OFFSET_MS = 7 * 60 * 60 * 1000;
const DAY_MS = 24 * 60 * 60 * 1000;

function errorMessage(error: unknown): string {
    return error instanceof Error && error.message ? error.message : 'Có lỗi xảy ra. Thử lại.';
}

function presetOccurredAt(hour: number, now: number = Date.now()): string {
    const vietnamNow = new Date(now + VIETNAM_OFFSET_MS);
    let candidate =
        Date.UTC(vietnamNow.getUTCFullYear(), vietnamNow.getUTCMonth(), vietnamNow.getUTCDate(), hour) -
        VIETNAM_OFFSET_MS;
    if (candidate > now) {
        candidate -= DAY_MS;
    }
    return toVietnamRFC3339(new Date(candidate));
}

function toLocalInputValue(date: Date): string {
    return new Date(date.getTime() - date.getTimezoneOffset() * 60000).toISOString().slice(0, 16);
}

function resolveOccurredAt(mode: OccurredMode, customValue: string): string {
    if (mode === 'unspecified') return '';
    if (mode === 'custom') {
        const parsed = new Date(customValue);
        return Number.isNaN(parsed.getTime()) ? '' : toVietnamRFC3339(parsed);
    }
    const preset = OCCURRED_PRESETS.find((option) => option.id === mode);
    return preset ? presetOccurredAt(preset.hour) : '';
}

function combineDescription(description: string, occurredNote: string): string {
    const cleanDescription = description.trim();
    const cleanNote = occurredNote.trim();
    if (!cleanNote) return capUnicodeScalars(cleanDescription, 8000);
    const noteLine = `Thời điểm ghi chú: ${cleanNote}`;
    return capUnicodeScalars(cleanDescription ? `${cleanDescription}\n${noteLine}` : noteLine, 8000);
}

async function sendEvidence(
    client: ApiClient,
    caseId: string,
    evidence: StagedEvidence,
    isSensitive: boolean,
    metadataNote: string,
): Promise<CaseAttachment> {
    const trimmedNote = metadataNote.trim();
    if (isSensitive || !evidence.file) {
        let finalNote: string;
        if (isSensitive) {
            finalNote = trimmedNote
                ? capUnicodeScalars(`[Ảnh/video nhạy cảm dưới 18 tuổi] ${trimmedNote}`, 950)
                : '[Ảnh/video nhạy cảm dưới 18 tuổi, không lưu tệp gốc]';
        } else {
            finalNote = trimmedNote
                ? capUnicodeScalars(trimmedNote, 950)
                : '[Chỉ gửi mã SHA-256, không kèm ảnh]';
        }
        return client.addStudentAttachmentMetadata(caseId, {
            mime_type: evidence.mimeType,
            metadata_note: finalNote,
            sha256_hash: evidence.sha256Hash,
            sensitive_under_18: isSensitive,
        });
    }
    return client.uploadStudentAttachmentFile(caseId, evidence.file, evidence.filename, {
        mime_type: evidence.mimeType,
        metadata_note: capUnicodeScalars(trimmedNote, 950),
        sha256_hash: evidence.sha256Hash,
        sensitive_under_18: false,
    });
}

export function ReportFlow({ launch, onClose, onCaseCreated, onOpenCase, client = apiClient }: ReportFlowProps) {
    const { isDesktop } = useDeviceCapabilities();
    const initialCategory: CaseCategory | null = launch.initialCategory ?? (launch.isWitness ? 'witness' : null);
    const [emergencyMode, setEmergencyMode] = useState(launch.imminentDanger);
    const visibleSteps: ReportStep[] = emergencyMode ? ['category', 'details'] : ['category', 'triage', 'details'];

    const [step, setStep] = useState<ReportStep>(
        initialCategory ? (emergencyMode ? 'details' : 'triage') : 'category',
    );
    const [isWitness, setIsWitness] = useState(launch.isWitness);
    const [category, setCategory] = useState<CaseCategory | null>(initialCategory);
    const [imminentDanger, setImminentDanger] = useState(launch.imminentDanger);
    const [repeated, setRepeated] = useState(false);
    const [sleepOrSchoolFear, setSleepOrSchoolFear] = useState(false);
    const [saveOnly, setSaveOnly] = useState(false);
    const [description, setDescription] = useState(() => capUnicodeScalars(launch.description, 8000));
    const [location, setLocation] = useState('');
    const [occurredMode, setOccurredMode] = useState<OccurredMode>('unspecified');
    const [customOccurred, setCustomOccurred] = useState(() => toLocalInputValue(new Date()));
    const [occurredNote, setOccurredNote] = useState('');

    const [sensitiveToggle, setSensitiveToggle] = useState(initialCategory === 'sensitive_media');
    const [attachmentNote, setAttachmentNote] = useState('');

    const [isSubmitting, setIsSubmitting] = useState(false);
    const [submitError, setSubmitError] = useState<string | null>(null);
    const [pendingCase, setPendingCase] = useState<CaseItem | null>(null);
    const [result, setResult] = useState<SubmissionResult | null>(null);

    const stepHeadingRef = useRef<HTMLHeadingElement>(null);
    const submitErrorRef = useRef<HTMLDivElement>(null);
    const hasMountedRef = useRef(false);
    const submittingRef = useRef(false);
    const isMountedRef = useRef(true);

    const isSensitiveCategory = category === 'sensitive_media';
    const effectiveSensitive = isSensitiveCategory || sensitiveToggle;

    const {
        staged: evidence,
        previewUrl,
        revealPreview,
        setRevealPreview,
        loadingFile: isLoadingFile,
        fileError,
        clearStaged,
        applySensitivityChange,
        handleFileChange,
    } = useEvidenceStaging({
        effectiveSensitive,
        defaultFilename: 'bang-chung',
        fallbackReadError: 'Có lỗi xảy ra. Thử lại.',
    });

    const effectiveCategory: CaseCategory = category ?? 'other';
    const hasSensitiveAttachment = evidence !== null && effectiveSensitive;
    const willTriggerRedLane =
        imminentDanger || category === 'self_harm' || isSensitiveCategory || effectiveSensitive;
    const forcesOrangeLane = effectiveCategory === 'physical_assault' || (repeated && sleepOrSchoolFear);
    const disablesSaveOnly = willTriggerRedLane || forcesOrangeLane;
    const effectiveSaveOnly = disablesSaveOnly ? false : saveOnly;
    const predictedLane = predictLane({
        category: effectiveCategory,
        isWitness,
        imminentDanger,
        repeated,
        sleepOrSchoolFear,
        saveOnly: effectiveSaveOnly,
        hasSensitiveUnder18Attachment: hasSensitiveAttachment || effectiveSensitive,
    });
    const isLocked = pendingCase !== null;

    useEffect(() => {
        if (disablesSaveOnly) setSaveOnly(false);
    }, [disablesSaveOnly]);

    useEffect(() => {
        isMountedRef.current = true;
        return () => {
            isMountedRef.current = false;
        };
    }, []);

    useEffect(() => {
        if (!hasMountedRef.current) {
            hasMountedRef.current = true;
            return;
        }
        stepHeadingRef.current?.focus();
    }, [step]);

    useEffect(() => {
        if (submitError) {
            submitErrorRef.current?.scrollIntoView?.({
                behavior: prefersReducedMotion() ? 'auto' : 'smooth',
                block: 'nearest',
            });
        }
    }, [submitError]);

    function canJumpTo(target: ReportStep): boolean {
        return !isLocked && !isSubmitting && (target === 'category' || category !== null);
    }

    function selectCategory(option: CaseCategory) {
        const wasSensitiveCategory = isSensitiveCategory;
        const nextCategory = category === option ? null : option;
        setCategory(nextCategory);
        if (nextCategory === 'witness') setIsWitness(true);
        if (nextCategory === 'sensitive_media') {
            setSensitiveToggle(true);
            applySensitivityChange(true);
        } else if (wasSensitiveCategory) {
            setSensitiveToggle(false);
            applySensitivityChange(false);
        }
    }

    function toggleSensitive(next: boolean) {
        if (isSensitiveCategory) return;
        setSensitiveToggle(next);
        applySensitivityChange(next);
    }

    function clearEvidence(keepNote = false) {
        clearStaged(true);
        if (!keepNote) {
            setAttachmentNote('');
        }
    }

    async function submit() {
        if (submittingRef.current || isSubmitting || category === null) return;
        if (!pendingCase && occurredMode === 'custom') {
            const parsedOccurred = new Date(customOccurred);
            if (Number.isNaN(parsedOccurred.getTime())) {
                setStep('details');
                setSubmitError('Thời điểm xảy ra không hợp lệ.');
                return;
            }
            if (parsedOccurred.getTime() > Date.now()) {
                setStep('details');
                setSubmitError('Thời điểm xảy ra không thể ở tương lai.');
                return;
            }
        }
        submittingRef.current = true;
        setSubmitError(null);
        setIsSubmitting(true);
        try {
            let targetCase = pendingCase;
            if (!targetCase) {
                const request: CreateCaseRequest = {
                    is_witness: isWitness,
                    category: effectiveSensitive ? 'sensitive_media' : category,
                    imminent_danger: imminentDanger,
                    repeated,
                    sleep_or_school_fear: sleepOrSchoolFear,
                    save_only: effectiveSaveOnly,
                    description: combineDescription(description, occurredNote),
                    incident_location: location.trim(),
                    occurred_at: resolveOccurredAt(occurredMode, customOccurred),
                };
                const created = await client.createStudentCase(request);
                if (!isMountedRef.current) return;
                setPendingCase(created);
                onCaseCreated(created);
                targetCase = created;
            }

            if (!evidence) {
                setPendingCase(null);
                setResult({ item: targetCase, attachmentFailure: null });
                return;
            }

            const uploadedSensitive = effectiveSensitive;
            try {
                await sendEvidence(client, targetCase.id, evidence, uploadedSensitive, attachmentNote);
                if (!isMountedRef.current) return;
                let refreshedCase = targetCase;
                if (targetCase.lane !== 'red' && uploadedSensitive) {
                    try {
                        refreshedCase = (await client.getStudentCase(targetCase.id)).case;
                    } catch {
                        refreshedCase = targetCase;
                    }
                    if (!isMountedRef.current) return;
                    if (refreshedCase.lane !== 'red') refreshedCase = { ...refreshedCase, lane: 'red' };
                    onCaseCreated(refreshedCase);
                }
                clearEvidence();
                setPendingCase(null);
                setResult({ item: refreshedCase, attachmentFailure: null });
            } catch (error) {
                if (!isMountedRef.current) return;
                if (targetCase.lane === 'red') {
                    clearEvidence();
                    setPendingCase(null);
                    setResult({ item: targetCase, attachmentFailure: errorMessage(error) });
                } else {
                    setStep('details');
                    setSubmitError(
                        `Đã tạo hồ sơ ${targetCase.case_code}, nhưng gửi tệp thất bại: ${errorMessage(error)}`,
                    );
                }
            }
        } catch (error) {
            if (!isMountedRef.current) return;
            setSubmitError(errorMessage(error));
        } finally {
            submittingRef.current = false;
            if (isMountedRef.current) {
                setIsSubmitting(false);
            }
        }
    }

    function requestClose() {
        if (!isSubmitting) onClose();
    }

    if (result) {
        const isRedResult = result.item.lane === 'red';
        return (
            <Sheet
                title={isRedResult ? 'Đã gửi báo khẩn' : result.item.lane === 'green' ? 'Hồ sơ của bạn' : 'Đã gửi báo cáo'}
                onClose={requestClose}
                footer={
                    isRedResult ? undefined : (
                        <div className="st-report-actions">
                            <button type="button" className="st-btn" onClick={onClose}>
                                Đóng
                            </button>
                            <button
                                type="button"
                                className="st-btn st-btn--primary"
                                aria-label={`Mở hồ sơ ${result.item.case_code}`}
                                onClick={() => onOpenCase(result.item)}
                            >
                                <MessagesSquare size={18} aria-hidden="true" />
                                Mở hồ sơ
                            </button>
                        </div>
                    )
                }
            >
                <ReportReceipt item={result.item} />
                {isRedResult && (
                    <EmergencyResult
                        showSensitiveTip={effectiveSensitive || result.item.category === 'sensitive_media'}
                        attachmentFailure={result.attachmentFailure}
                        onOpenCase={() => onOpenCase(result.item)}
                    />
                )}
            </Sheet>
        );
    }

    const hasUnsavedDraft =
        !result &&
        (pendingCase !== null ||
            category !== initialCategory ||
            description.trim() !== capUnicodeScalars(launch.description, 8000).trim() ||
            location.trim() !== '' ||
            occurredMode !== 'unspecified' ||
            occurredNote.trim() !== '' ||
            evidence !== null ||
            attachmentNote.trim() !== '');

    const switchToStandardReport = () => {
        setEmergencyMode(false);
        setImminentDanger(false);
    };

    const submitLabel = isSubmitting ? 'Đang gửi…' : willTriggerRedLane ? 'Gửi báo khẩn' : 'Gửi báo cáo';
    const submitClass = `st-btn st-btn--lg ${willTriggerRedLane ? 'st-btn--danger' : 'st-btn--primary'}`;
    const submitDisabled = category === null || isSubmitting || isLoadingFile;

    let footer: ReactNode;
    if (pendingCase) {
        footer = (
            <div className="st-report-actions">
                {evidence && !effectiveSensitive ? (
                    <button
                        type="button"
                        className="st-btn"
                        onClick={() => onOpenCase(pendingCase)}
                        disabled={isSubmitting}
                    >
                        Mở {pendingCase.case_code} (bỏ qua tệp lỗi)
                    </button>
                ) : null}
                <button
                    type="button"
                    className="st-btn st-btn--primary st-btn--lg"
                    onClick={() => (evidence ? void submit() : onOpenCase(pendingCase))}
                    disabled={isSubmitting || isLoadingFile}
                >
                    {evidence ? 'Gửi lại bằng chứng' : `Mở hồ sơ ${pendingCase.case_code}`}
                </button>
            </div>
        );
    } else if (step === 'category') {
        footer = emergencyMode ? (
            <div className="st-report-actions">
                <button
                    type="button"
                    className="st-btn"
                    onClick={() => setStep('details')}
                    disabled={category === null || isSubmitting}
                >
                    Thêm chi tiết trước
                </button>
                <button
                    type="button"
                    className="st-btn st-btn--danger st-btn--lg"
                    onClick={() => void submit()}
                    disabled={submitDisabled}
                >
                    {isSubmitting ? 'Đang gửi…' : 'Gửi báo khẩn'}
                </button>
            </div>
        ) : (
            <div className="st-report-actions">
                <button
                    type="button"
                    className="st-btn st-btn--primary st-btn--lg"
                    onClick={() => setStep('triage')}
                    disabled={category === null}
                >
                    Tiếp tục
                </button>
            </div>
        );
    } else if (step === 'triage') {
        footer = (
            <div className="st-report-actions">
                <button type="button" className="st-btn" onClick={() => setStep('category')} disabled={isSubmitting}>
                    Quay lại
                </button>
                <button type="button" className="st-btn" onClick={() => setStep('details')} disabled={isSubmitting}>
                    <ImagePlus size={18} aria-hidden="true" />
                    Thêm chi tiết
                </button>
                <button type="button" className={submitClass} onClick={() => void submit()} disabled={submitDisabled}>
                    {isSubmitting ? 'Đang gửi…' : willTriggerRedLane ? 'Gửi báo khẩn' : 'Gửi báo cáo'}
                </button>
            </div>
        );
    } else {
        footer = (
            <div className="st-report-actions">
                <button
                    type="button"
                    className="st-btn"
                    onClick={() => setStep(emergencyMode ? 'category' : 'triage')}
                    disabled={isSubmitting}
                >
                    Quay lại
                </button>
                <button type="button" className={submitClass} onClick={() => void submit()} disabled={submitDisabled}>
                    {submitLabel}
                </button>
            </div>
        );
    }

    return (
        <Sheet
            title={emergencyMode ? 'Báo khẩn cấp' : 'Gửi báo cáo'}
            size="wide"
            onClose={requestClose}
            preventClose={isSubmitting}
            confirmBeforeClose={hasUnsavedDraft && !isSubmitting}
            confirmDiscardText={
                pendingCase
                    ? `Hồ sơ ${pendingCase.case_code} đã gửi nhưng tệp bằng chứng chưa tải lên. Vẫn đóng?`
                    : 'Bạn đang nhập báo cáo. Bỏ bản nháp và đóng?'
            }
            footer={footer}
        >
            <div className="st-report">
                <Stepper steps={visibleSteps} current={step} canJumpTo={canJumpTo} onJump={setStep} />

                {step === 'category' ? (
                    <div key="category" className="st-stack st-report-step-stage">
                        {emergencyMode ? (
                            <EmergencyNotice
                                isDesktop={isDesktop}
                                onSwitchToStandard={!isLocked ? switchToStandardReport : undefined}
                            />
                        ) : null}
                        <SwitchCard
                            title="Báo hộ bạn"
                            subtitle="Gửi ẩn danh thay bạn."
                            checked={isWitness}
                            onChange={setIsWitness}
                            disabled={isLocked}
                        />
                        <section className="st-stack" aria-labelledby="st-report-category-title">
                            <h3 id="st-report-category-title" ref={stepHeadingRef} tabIndex={-1} className="st-report-heading">
                                Chuyện gì đang xảy ra?
                            </h3>
                            <div className="st-report-tiles">
                                {CATEGORY_ORDER.map((option) => (
                                    <CategoryTile
                                        key={option}
                                        category={option}
                                        selected={category === option}
                                        disabled={isLocked}
                                        onSelect={() => selectCategory(option)}
                                    />
                                ))}
                            </div>
                            {category === null ? (
                                <p className="st-hint">Chọn một tình huống ở trên để tiếp tục.</p>
                            ) : null}
                        </section>
                    </div>
                ) : null}

                {step === 'triage' ? (
                    <div key="triage" className="st-report-split st-report-step-stage">
                        <div className="st-stack">
                            <h3 ref={stepHeadingRef} tabIndex={-1} className="st-report-heading">
                                Mức độ sự việc
                            </h3>
                            <YesNoQuestion
                                icon={Siren}
                                question="Đang gặp nguy hiểm ngay bây giờ?"
                                value={imminentDanger}
                                onChange={setImminentDanger}
                                yesTone="red"
                                disabled={isLocked}
                            />
                            <YesNoQuestion
                                icon={Repeat}
                                question="Lặp lại nhiều ngày?"
                                value={repeated}
                                onChange={setRepeated}
                                yesTone="orange"
                                disabled={isLocked}
                            />
                            <YesNoQuestion
                                icon={MoonStar}
                                question="Mất ngủ hoặc sợ đến trường?"
                                value={sleepOrSchoolFear}
                                onChange={setSleepOrSchoolFear}
                                yesTone="orange"
                                disabled={isLocked}
                            />
                            <SwitchCard
                                tone="green"
                                title="Chỉ lưu hồ sơ"
                                subtitle={
                                    willTriggerRedLane
                                        ? 'Cần xử lý khẩn.'
                                        : forcesOrangeLane
                                          ? 'Cần xử lý trong ngày.'
                                          : 'Lưu hồ sơ, chưa cần can thiệp.'
                                }
                                checked={effectiveSaveOnly}
                                onChange={setSaveOnly}
                                disabled={disablesSaveOnly || isLocked}
                            />
                        </div>
                        <aside className="st-report-aside">
                            <LaneMeter lane={predictedLane} />
                            {willTriggerRedLane ? <EmergencyNotice isDesktop={isDesktop} /> : null}
                        </aside>
                    </div>
                ) : null}

                {step === 'details' ? (
                    <div key="details" className="st-report-split st-report-step-stage">
                        <div className="st-stack">
                            <section className="st-report-section st-stack">
                                <h3 ref={stepHeadingRef} tabIndex={-1} className="st-report-heading">
                                    Chi tiết (tùy chọn)
                                </h3>
                                <DetailsFields
                                    disabled={isLocked}
                                    description={description}
                                    onDescriptionChange={setDescription}
                                    location={location}
                                    onLocationChange={setLocation}
                                    occurredMode={occurredMode}
                                    onOccurredModeChange={(nextMode) => {
                                        setOccurredMode(nextMode);
                                        setSubmitError(null);
                                    }}
                                    customOccurred={customOccurred}
                                    onCustomOccurredChange={(nextValue) => {
                                        setCustomOccurred(nextValue);
                                        setSubmitError(null);
                                    }}
                                    occurredNote={occurredNote}
                                    onOccurredNoteChange={setOccurredNote}
                                />
                            </section>

                            <section
                                className={`st-report-section st-stack st-report-evidence${effectiveSensitive ? ' is-sensitive' : ''}`}
                                aria-labelledby="st-report-evidence-title"
                            >
                                <h4 id="st-report-evidence-title" className="st-report-subheading">
                                    Bằng chứng (tối đa 5 MB)
                                </h4>
                                <SwitchCard
                                    tone="red"
                                    title="Ảnh/video nhạy cảm hoặc khỏa thân dưới 18 tuổi"
                                    subtitle={isSensitiveCategory ? 'Tự bật cho mục này.' : undefined}
                                    checked={effectiveSensitive}
                                    onChange={toggleSensitive}
                                    disabled={isSensitiveCategory || isSubmitting}
                                />
                                {effectiveSensitive ? (
                                    <Notice tone="red" icon={Hand}>
                                        <p>{SENSITIVE_PRIVACY_REMINDER}</p>
                                        {!evidence && !isSensitiveCategory ? (
                                            <p className="st-muted">
                                                Chọn tệp bên dưới để xác thực (không gửi tệp gốc), hoặc chọn mục Ảnh, clip nhạy cảm ở Bước 1.
                                            </p>
                                        ) : null}
                                    </Notice>
                                ) : null}

                                <label
                                    className={`st-btn st-report-file${isLoadingFile || isSubmitting ? ' is-disabled' : ''}`}
                                >
                                    <ImagePlus size={18} aria-hidden="true" />
                                    {evidence ? 'Đổi tệp' : 'Chọn ảnh hoặc video'}
                                    <input
                                        type="file"
                                        accept={SAFE_MEDIA_ACCEPT}
                                        className="st-report-file-input"
                                        onChange={(event) => void handleFileChange(event)}
                                        disabled={isLoadingFile || isSubmitting}
                                    />
                                </label>

                                {isLoadingFile ? <Spinner label="Đang kiểm tra tệp…" /> : null}
                                {fileError ? (
                                    <Notice tone="yellow" icon={TriangleAlert} role="alert">
                                        <p>{fileError}</p>
                                    </Notice>
                                ) : null}

                                {evidence ? (
                                    <EvidenceCard
                                        evidence={evidence}
                                        isSensitive={effectiveSensitive}
                                        previewUrl={effectiveSensitive ? null : previewUrl}
                                        revealPreview={revealPreview}
                                        onToggleReveal={() => setRevealPreview((current) => !current)}
                                        note={attachmentNote}
                                        onNoteChange={setAttachmentNote}
                                        onRemove={() => clearEvidence(true)}
                                        disabled={isSubmitting}
                                    />
                                ) : null}
                            </section>
                        </div>
                        <aside className="st-report-aside">
                            <LaneMeter lane={predictedLane} />
                            {willTriggerRedLane ? <EmergencyNotice isDesktop={isDesktop} /> : null}
                        </aside>
                    </div>
                ) : null}

                {submitError ? (
                    <div ref={submitErrorRef}>
                        <Notice tone="red" icon={TriangleAlert} role="alert">
                            <p>{submitError}</p>
                        </Notice>
                    </div>
                ) : null}
            </div>
        </Sheet>
    );
}

const Stepper = memo(function Stepper({
    steps,
    current,
    canJumpTo,
    onJump,
}: {
    steps: ReportStep[];
    current: ReportStep;
    canJumpTo: (target: ReportStep) => boolean;
    onJump: (target: ReportStep) => void;
}) {
    const currentIndex = steps.indexOf(current);
    return (
        <nav aria-label="Các bước gửi báo cáo">
            <ol className="st-report-stepper">
                {steps.map((target, index) => {
                    const isDone = index < currentIndex;
                    const isCurrent = index === currentIndex;
                    return (
                        <li key={target} className={isDone ? 'is-done' : isCurrent ? 'is-current' : ''}>
                            <button
                                type="button"
                                onClick={() => onJump(target)}
                                disabled={isCurrent || !canJumpTo(target)}
                                aria-current={isCurrent ? 'step' : undefined}
                            >
                                <span className="st-report-step-dot" aria-hidden="true">
                                    {isDone ? <Check size={15} strokeWidth={3} /> : index + 1}
                                </span>
                                <span className="st-report-step-label">
                                    <span className="st-report-step-number">Bước {index + 1}</span>
                                    {STEP_LABELS[target]}
                                </span>
                            </button>
                        </li>
                    );
                })}
            </ol>
        </nav>
    );
});

const CategoryTile = memo(function CategoryTile({
    category,
    selected,
    disabled,
    onSelect,
}: {
    category: CaseCategory;
    selected: boolean;
    disabled: boolean;
    onSelect: () => void;
}) {
    const meta = CATEGORY_META[category];
    const Icon = meta.icon;
    return (
        <button
            type="button"
            className={`st-report-tile st-tone-${meta.tone}`}
            aria-pressed={selected}
            disabled={disabled}
            onClick={onSelect}
        >
            <span className="st-report-tile-icon" aria-hidden="true">
                <Icon size={22} />
            </span>
            <span className="st-report-tile-text">
                <span className="st-report-tile-label">{meta.label}</span>
                <span className="st-report-tile-hint">{meta.hint}</span>
            </span>
            {selected ? <Check size={18} strokeWidth={3} className="st-report-tile-check" aria-hidden="true" /> : null}
        </button>
    );
});

const SwitchCard = memo(function SwitchCard({
    title,
    subtitle,
    checked,
    onChange,
    disabled = false,
    tone = 'blue',
    className = '',
}: {
    title: string;
    subtitle?: string;
    checked: boolean;
    onChange: (next: boolean) => void;
    disabled?: boolean;
    tone?: Tone;
    className?: string;
}) {
    return (
        <button
            type="button"
            role="switch"
            aria-checked={checked}
            disabled={disabled}
            className={`st-report-switch st-tone-${tone} ${className}`.trim()}
            onClick={() => onChange(!checked)}
        >
            <span className="st-report-switch-text">
                <span className="st-report-switch-title">{title}</span>
                {subtitle ? <span className="st-hint">{subtitle}</span> : null}
            </span>
            <span className="st-report-switch-track" aria-hidden="true">
                <span className="st-report-switch-thumb" />
            </span>
        </button>
    );
});

const YesNoQuestion = memo(function YesNoQuestion({
    icon: Icon,
    question,
    value,
    onChange,
    yesTone,
    disabled,
}: {
    icon: LucideIcon;
    question: string;
    value: boolean;
    onChange: (next: boolean) => void;
    yesTone: Tone;
    disabled: boolean;
}) {
    const questionId = useId();
    return (
        <div className="st-report-question" role="group" aria-labelledby={questionId}>
            <p id={questionId} className="st-report-question-text">
                <span className={`st-report-question-icon st-tone-${yesTone}`} aria-hidden="true">
                    <Icon size={17} />
                </span>
                {question}
            </p>
            <SegmentedControl
                fullWidth
                size="md"
                value={value ? 'yes' : 'no'}
                onValueChange={(next) => onChange(next === 'yes')}
                options={[
                    { value: 'yes', label: 'Có', disabled },
                    { value: 'no', label: 'Không', disabled },
                ]}
            />
        </div>
    );
});

const LaneMeter = memo(function LaneMeter({ lane }: { lane: CaseLane }) {
    const meta = LANE_META[lane];
    const Icon = meta.icon;
    return (
        <section className={`st-report-meter st-tone-${meta.tone}`} aria-label="Mức ưu tiên dự kiến">
            <p className="st-report-meter-eyebrow">Mức dự kiến</p>
            <div className="st-report-meter-head" role="status">
                <span className="st-report-meter-icon" aria-hidden="true">
                    <Icon size={24} />
                </span>
                <span className="st-report-meter-text">
                    <strong className="st-report-meter-label">{meta.label}</strong>
                    <span className="st-report-meter-sla">{meta.sla}</span>
                </span>
            </div>
            <ol className="st-report-meter-scale" aria-hidden="true">
                {LANE_SCALE.map((scaleLane) => (
                    <li
                        key={scaleLane}
                        className={`st-tone-${LANE_META[scaleLane].tone}${scaleLane === lane ? ' is-active' : ''}`}
                    >
                        <span className="st-report-meter-bar" />
                        {LANE_META[scaleLane].label}
                    </li>
                ))}
            </ol>
            <p className="st-hint">Tư vấn viên có thể đổi mức này.</p>
        </section>
    );
});

const EmergencyNotice = memo(function EmergencyNotice({
    isDesktop = false,
    onSwitchToStandard,
}: {
    isDesktop?: boolean;
    onSwitchToStandard?: () => void;
}) {
    return (
        <section className="st-report-emergency-notice st-tone-red" aria-labelledby="st-report-emergency-notice-title">
            <h4 id="st-report-emergency-notice-title" className="st-report-emergency-notice-title">
                <OctagonAlert size={18} aria-hidden="true" />
                Báo khẩn
            </h4>
            <p>
                Chỉ gửi khi cần giúp ngay. Hệ thống báo tư vấn viên trực và mở nút gọi 111.
            </p>
            <p className="st-muted">Trường chỉ thấy mã ẩn.</p>
            <div className="st-report-emergency-notice-actions">
                <Hotline111Actions isDesktop={isDesktop} variant="report-compact" />
                {onSwitchToStandard ? (
                    <button type="button" className="st-btn st-btn--ghost st-btn--sm" onClick={onSwitchToStandard}>
                        Chuyển sang báo cáo thường
                    </button>
                ) : null}
            </div>
        </section>
    );
});

const DetailsFields = memo(function DetailsFields({
    disabled,
    description,
    onDescriptionChange,
    location,
    onLocationChange,
    occurredMode,
    onOccurredModeChange,
    customOccurred,
    onCustomOccurredChange,
    occurredNote,
    onOccurredNoteChange,
}: {
    disabled: boolean;
    description: string;
    onDescriptionChange: (next: string) => void;
    location: string;
    onLocationChange: (next: string) => void;
    occurredMode: OccurredMode;
    onOccurredModeChange: (next: OccurredMode) => void;
    customOccurred: string;
    onCustomOccurredChange: (next: string) => void;
    occurredNote: string;
    onOccurredNoteChange: (next: string) => void;
}) {
    const locationLabelId = useId();
    const occurredLabelId = useId();
    const trimmedLocation = location.trim();

    return (
        <>
            <label className="st-field">
                <span className="st-report-field-head">
                    <span className="st-label">Mô tả</span>
                    {description.length >= 6000 ? (
                        <span className="st-hint st-mono">{description.length}/8000</span>
                    ) : null}
                </span>
                <textarea
                    className="st-textarea"
                    placeholder="Kể ngắn chuyện đã xảy ra…"
                    value={description}
                    maxLength={8000}
                    disabled={disabled}
                    onChange={(event) => onDescriptionChange(event.target.value)}
                />
            </label>

            <div className="st-field">
                <span className="st-report-field-head">
                    <span className="st-label" id={locationLabelId}>
                        Ở đâu?
                    </span>
                    {location.length >= 350 ? (
                        <span className="st-hint st-mono">{location.length}/500</span>
                    ) : null}
                </span>
                <div className="st-report-chips" role="group" aria-labelledby={locationLabelId}>
                    {QUICK_LOCATIONS.map((chip) => {
                        const selected = trimmedLocation === chip;
                        return (
                            <button
                                key={chip}
                                type="button"
                                className="st-report-chip"
                                aria-pressed={selected}
                                disabled={disabled}
                                onClick={() => onLocationChange(selected ? '' : chip)}
                            >
                                {chip}
                            </button>
                        );
                    })}
                </div>
                <input
                    className="st-input"
                    aria-labelledby={locationLabelId}
                    placeholder="Ví dụ: Hành lang tầng 2, Zalo…"
                    value={location}
                    maxLength={500}
                    disabled={disabled}
                    onChange={(event) => onLocationChange(event.target.value)}
                />
            </div>

            <div className="st-field">
                <span className="st-label" id={occurredLabelId}>
                    Khi nào?
                </span>
                <div className="st-report-chips" role="group" aria-labelledby={occurredLabelId}>
                    {OCCURRED_OPTIONS.map((option) => (
                        <button
                            key={option.id}
                            type="button"
                            className="st-report-chip"
                            aria-pressed={occurredMode === option.id}
                            disabled={disabled}
                            onClick={() => onOccurredModeChange(option.id)}
                        >
                            {option.label}
                        </button>
                    ))}
                </div>
                {occurredMode === 'custom' ? (
                    <input
                        type="datetime-local"
                        className="st-input"
                        aria-label="Ngày và giờ xảy ra"
                        value={customOccurred}
                        max={toLocalInputValue(new Date())}
                        disabled={disabled}
                        onChange={(event) => onCustomOccurredChange(event.target.value)}
                    />
                ) : null}
                <input
                    className="st-input"
                    aria-label="Ghi chú thời điểm"
                    placeholder="Ví dụ: Giờ ra chơi tiết 3"
                    value={occurredNote}
                    maxLength={128}
                    disabled={disabled}
                    onChange={(event) => onOccurredNoteChange(event.target.value)}
                />
                {occurredNote.length >= 96 ? (
                    <span className="st-hint st-mono">{occurredNote.length}/128</span>
                ) : null}
            </div>
        </>
    );
});

const EvidenceCard = memo(function EvidenceCard({
    evidence,
    isSensitive,
    previewUrl,
    revealPreview,
    onToggleReveal,
    note,
    onNoteChange,
    onRemove,
    disabled,
}: {
    evidence: StagedEvidence;
    isSensitive: boolean;
    previewUrl: string | null;
    revealPreview: boolean;
    onToggleReveal: () => void;
    note: string;
    onNoteChange: (next: string) => void;
    onRemove: () => void;
    disabled: boolean;
}) {
    const mediaKindLabel = evidence.mimeType.startsWith('video/') ? 'Video' : 'Ảnh';
    const metadataSuffix = !isSensitive && !evidence.file ? ' · Không gửi tệp gốc' : '';

    return (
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
                        onClick={onToggleReveal}
                    >
                        {revealPreview ? <EyeOff size={16} aria-hidden="true" /> : <Eye size={16} aria-hidden="true" />}
                        {revealPreview ? 'Làm mờ' : 'Xem ảnh'}
                    </button>
                </div>
            ) : null}

            <div className="st-report-evidence-meta">
                <span className="st-small st-muted">
                    {mediaKindLabel} · {formatByteCount(evidence.byteCount)}
                    {metadataSuffix}
                </span>
                <button type="button" className="st-btn st-btn--ghost" onClick={onRemove} disabled={disabled}>
                    <Trash2 size={16} aria-hidden="true" />
                    Bỏ tệp
                </button>
            </div>
            <input
                className="st-input"
                aria-label="Ghi chú bằng chứng"
                placeholder="Ghi chú bằng chứng"
                value={note}
                maxLength={950}
                disabled={disabled}
                onChange={(event) => onNoteChange(event.target.value)}
            />
            {note.length >= 750 ? <span className="st-hint st-mono">{note.length}/950</span> : null}
        </div>
    );
});

function useFocusOnMount<T extends HTMLElement>() {
    const elementRef = useRef<T>(null);
    useEffect(() => {
        elementRef.current?.focus();
    }, []);
    return elementRef;
}

const ReportReceipt = memo(function ReportReceipt({ item }: { item: CaseItem }) {
    const artworkRef = useRef<HTMLDivElement>(null);
    const headingRef = useFocusOnMount<HTMLHeadingElement>();
    const { play } = useNativeShieldReaction(artworkRef);
    const breathe = item.lane === 'red' || item.category === 'self_harm';
    const savedOnly = item.lane === 'green' && !breathe;
    const lane = laneMeta(item.lane);

    useEffect(() => {
        play(breathe ? 'breathe' : 'nod');
    }, [breathe, play]);

    return (
        <section className="st-report-receipt">
            <div className="st-report-confirmation">
                <KeBenShield ref={artworkRef} size={80} mood={breathe ? 'calm' : 'happy'} />
                <div>
                    <h3 ref={headingRef} tabIndex={-1} className="st-report-result-title">
                        {savedOnly ? 'Đã lưu hồ sơ' : 'Đã có người nhận được'}
                    </h3>
                    <p className="st-muted">
                        {breathe
                            ? 'Hít thở chậm cùng Kề Bên nhé.'
                            : savedOnly
                              ? 'Bạn có thể mở lại hồ sơ này khi cần.'
                              : 'Bạn có thể xem phản hồi trong hồ sơ này.'}
                    </p>
                </div>
            </div>
            <div className="st-report-summary">
                <span className="st-report-code">Mã hồ sơ <strong>{item.case_code}</strong></span>
                {item.lane === 'red' ? (
                    <span>Đã báo tư vấn viên và đầu mối trường.</span>
                ) : !savedOnly && (
                    <span className="st-report-done-lane">
                        <Pill icon={lane.icon} label={lane.label} tone={lane.tone} />
                        {lane.sla}
                    </span>
                )}
            </div>
        </section>
    );
});

const EmergencyResult = memo(function EmergencyResult({
    showSensitiveTip,
    attachmentFailure,
    onOpenCase,
}: {
    showSensitiveTip: boolean;
    attachmentFailure: string | null;
    onOpenCase: () => void;
}) {
    const { isDesktop } = useDeviceCapabilities();
    const safetySteps: { icon: LucideIcon; title: string; detail: string }[] = [
        {
            icon: Footprints,
            title: 'Tìm nơi an toàn',
            detail: 'Đến phòng giáo vụ, y tế hoặc chỗ có người lớn.',
        },
        {
            icon: PhoneCall,
            title: 'Gọi người tin cậy',
            detail: 'Gọi người thân hoặc thầy cô đến cạnh bạn.',
        },
    ];
    if (showSensitiveTip) {
        safetySteps.push({
            icon: Hand,
            title: 'Không gửi tiếp tệp nhạy cảm',
            detail: 'Chỉ dùng mô tả và mã SHA-256.',
        });
    }

    return (
        <div className="st-report-result">
            {attachmentFailure ? (
                <Notice tone="yellow" icon={TriangleAlert} role="status">
                    <p>Chưa gửi được tệp ({attachmentFailure}). Bạn có thể gửi bổ sung trong hồ sơ.</p>
                </Notice>
            ) : null}

            <div className="st-report-call" role="group" aria-label="Hỗ trợ khẩn cấp">
                <Hotline111Actions isDesktop={isDesktop} variant="report-prominent" />
                {!isDesktop ? <p className="st-hint">Tổng đài Bảo vệ Trẻ em · Miễn phí 24/7</p> : null}
            </div>

            <button type="button" className="st-btn st-btn--lg st-btn--block" onClick={onOpenCase}>
                <MessagesSquare size={18} aria-hidden="true" />
                Mở hồ sơ để nhắn tin
            </button>

            <section className="st-report-tips" aria-labelledby="st-report-tips-title">
                <h4 id="st-report-tips-title" className="st-report-subheading">
                    Cần làm ngay
                </h4>
                <ul>
                    {safetySteps.map(({ icon: Icon, title, detail }) => (
                        <li key={title}>
                            <span className="st-report-tip-icon st-tone-red" aria-hidden="true">
                                <Icon size={17} />
                            </span>
                            <span>
                                <strong>{title}</strong>
                                <span className="st-muted st-small">{detail}</span>
                            </span>
                        </li>
                    ))}
                </ul>
            </section>
        </div>
    );
});
