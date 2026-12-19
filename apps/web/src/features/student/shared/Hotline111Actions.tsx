import { memo, useEffect, useRef, useState } from 'react';
import { Phone } from 'lucide-react';
import { CopyButton } from '../../../shared/components/ui/CopyButton';

interface Hotline111ActionsProps {
    isDesktop: boolean;
    hotline?: string;
    variant: 'report-compact' | 'report-prominent' | 'case-emergency' | 'companion-crisis';
}

export const Hotline111Actions = memo(function Hotline111Actions({
    isDesktop,
    hotline,
    variant,
}: Hotline111ActionsProps) {
    const [copiedAnnouncement, setCopiedAnnouncement] = useState('');
    const isMountedRef = useRef(true);
    const copyTimerRef = useRef<number | null>(null);
    const dialNumber = hotline?.replace(/\D/g, '') || '111';

    useEffect(() => {
        isMountedRef.current = true;
        return () => {
            isMountedRef.current = false;
            if (copyTimerRef.current !== null) {
                window.clearTimeout(copyTimerRef.current);
                copyTimerRef.current = null;
            }
        };
    }, []);

    const announceCopied = (message: string) => {
        if (copyTimerRef.current !== null) {
            window.clearTimeout(copyTimerRef.current);
            copyTimerRef.current = null;
        }
        setCopiedAnnouncement(message);
        copyTimerRef.current = window.setTimeout(() => {
            copyTimerRef.current = null;
            if (isMountedRef.current) {
                setCopiedAnnouncement('');
            }
        }, 2000);
    };

    if (variant === 'case-emergency') {
        return (
            <>
                {isDesktop ? (
                    <div className="st-case-hotline-desktop">
                        <a href={`tel:${dialNumber}`} className="st-btn st-btn--danger st-btn--block">
                            <Phone size={17} aria-hidden="true" />
                            Gọi {dialNumber} (24/7)
                        </a>
                        <CopyButton
                            value={dialNumber}
                            label={`Sao chép số ${dialNumber} (gọi từ điện thoại)`}
                            copiedLabel={`Đã sao chép số ${dialNumber}`}
                            size="md"
                            block
                            onCopied={() => announceCopied(`Đã sao chép số ${dialNumber}`)}
                        />
                    </div>
                ) : (
                    <a href={`tel:${dialNumber}`} className="st-btn st-btn--danger st-btn--block">
                        <Phone size={17} aria-hidden="true" />
                        Gọi {dialNumber} (24/7)
                    </a>
                )}
                <span className="sr-only" role="status" aria-live="polite">
                    {copiedAnnouncement}
                </span>
            </>
        );
    }

    if (variant === 'companion-crisis') {
        return (
            <>
                <a className="st-btn st-btn--danger st-btn--lg st-btn--block" href={`tel:${dialNumber}`}>
                    <Phone size={18} aria-hidden="true" />
                    Gọi {dialNumber} (miễn phí 24/7)
                </a>
                {isDesktop ? (
                    <CopyButton
                        value={dialNumber}
                        label={`Sao chép số ${dialNumber} (gọi từ điện thoại)`}
                        copiedLabel={`Đã sao chép số ${dialNumber}`}
                        size="md"
                        block
                        onCopied={() => announceCopied(`Đã sao chép số ${dialNumber}`)}
                    />
                ) : null}
                <span className="sr-only" aria-live="polite" aria-atomic="true">
                    {copiedAnnouncement}
                </span>
            </>
        );
    }

    const prominent = variant === 'report-prominent';
    if (isDesktop) {
        return (
            <div className="st-report-hotline-desktop">
                <p className="st-small">
                    Gọi <strong>{dialNumber}</strong> từ điện thoại (Tổng đài Bảo vệ Trẻ em, miễn phí 24/7).
                </p>
                <div className="st-report-hotline-actions">
                    <a
                        href={`tel:${dialNumber}`}
                        className={`st-btn st-btn--danger ${prominent ? 'st-btn--lg st-report-call-btn' : 'st-btn--sm'}`}
                    >
                        <Phone size={prominent ? 20 : 15} aria-hidden="true" />
                        Gọi {dialNumber}
                    </a>
                    <CopyButton
                        value={dialNumber}
                        label={`Sao chép số ${dialNumber}`}
                        copiedLabel={`Đã sao chép số ${dialNumber}`}
                        size={prominent ? 'md' : 'sm'}
                        onCopied={() => announceCopied(`Đã sao chép số tổng đài ${dialNumber}`)}
                    />
                </div>
                <span className="sr-only" aria-live="polite" aria-atomic="true">
                    {copiedAnnouncement}
                </span>
            </div>
        );
    }

    return (
        <a
            href={`tel:${dialNumber}`}
            className={`st-btn st-btn--danger ${prominent ? 'st-btn--lg st-btn--block st-report-call-btn' : 'st-btn--sm'}`}
        >
            <Phone size={prominent ? 20 : 15} aria-hidden="true" />
            Gọi {dialNumber}
        </a>
    );
});
