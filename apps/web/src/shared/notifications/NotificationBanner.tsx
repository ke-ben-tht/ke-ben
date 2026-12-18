import { useEffect, useRef, useState } from 'react';
import { MessageSquare, ShieldHalf, X } from 'lucide-react';
import './NotificationBanner.css';

export interface InAppToastNotification {
    id: string;
    kind: 'friend' | 'case';
    targetId: string;
    title: string;
    body: string;
    avatarInitial?: string;
}

interface NotificationBannerProps {
    item: InAppToastNotification | null;
    onOpen: (item: InAppToastNotification) => void;
    onDismiss: () => void;
}

export function NotificationBanner({ item, onOpen, onDismiss }: NotificationBannerProps) {
    const [paused, setPaused] = useState(false);
    const onDismissRef = useRef(onDismiss);
    onDismissRef.current = onDismiss;

    useEffect(() => {
        setPaused(false);
    }, [item?.id]);

    useEffect(() => {
        if (!item || paused) {
            return;
        }
        const timerId = window.setTimeout(() => {
            onDismissRef.current();
        }, 4500);
        return () => window.clearTimeout(timerId);
    }, [item, paused]);

    const initial = Array.from(item?.avatarInitial?.trim() ?? '')[0]?.toUpperCase() || '';

    return (
        <div className="kb-toast-region" role="status" aria-live="polite">
            {item ? (
                <div
                    className="kb-toast-card"
                    onMouseEnter={() => setPaused(true)}
                    onMouseLeave={() => setPaused(false)}
                    onFocusCapture={() => setPaused(true)}
                    onBlurCapture={(event) => {
                        if (!event.currentTarget.contains(event.relatedTarget as Node | null)) {
                            setPaused(false);
                        }
                    }}
                    onKeyDown={(event) => {
                        if (event.key === 'Escape') {
                            event.preventDefault();
                            event.stopPropagation();
                            onDismiss();
                        }
                    }}
                >
                    <button
                        type="button"
                        className="kb-toast-main"
                        onClick={() => onOpen(item)}
                    >
                        <span className={`kb-toast-avatar kb-toast-avatar--${item.kind}`} aria-hidden="true">
                            {item.kind === 'friend' && initial ? (
                                initial
                            ) : item.kind === 'friend' ? (
                                <MessageSquare size={18} />
                            ) : (
                                <ShieldHalf size={18} />
                            )}
                        </span>
                        <span className="kb-toast-copy">
                            <strong className="kb-toast-title">{item.title}</strong>
                            <span className="kb-toast-body">{item.body}</span>
                        </span>
                    </button>
                    <button
                        type="button"
                        className="kb-toast-close"
                        aria-label="Đóng thông báo"
                        onClick={onDismiss}
                    >
                        <X size={16} aria-hidden="true" />
                    </button>
                </div>
            ) : null}
        </div>
    );
}
