import { ArrowRight, Loader2 } from 'lucide-react';

export interface AuthSubmitButtonProps {
    idleLabel: string;
    busyLabel: string;
    submitting?: boolean;
    disabled?: boolean;
    className?: string;
    animateReveal?: boolean;
}

export function AuthSubmitButton({
    idleLabel,
    busyLabel,
    submitting = false,
    disabled = false,
    className,
    animateReveal = false,
}: AuthSubmitButtonProps) {
    return (
        <button
            type="submit"
            className={className ? `auth-cta ${className}` : 'auth-cta'}
            disabled={disabled || submitting}
            data-login-reveal={animateReveal ? '' : undefined}
        >
            <span>{submitting ? busyLabel : idleLabel}</span>
            {submitting ? (
                <Loader2 size={16} className="auth-cta-icon icon-spin" aria-hidden="true" />
            ) : (
                <ArrowRight size={16} className="auth-cta-icon auth-cta-arrow" aria-hidden="true" />
            )}
        </button>
    );
}
