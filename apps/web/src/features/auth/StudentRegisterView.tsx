import {
    useCallback,
    useRef,
    useState,
    type FocusEvent,
    type FormEvent,
    type MouseEvent,
    type ReactNode,
    type SyntheticEvent,
} from 'react';
import { AlertCircle, Eye, EyeOff, Info, ShieldCheck } from 'lucide-react';
import { ApiClient, ApiError, apiClient } from '../../shared/api/client';
import { AuthSubmitButton } from '../../shared/components/AuthSubmitButton';
import { KeBenShield } from '../../shared/components/KeBenShield';
import {
    useShieldIdle,
    useShieldPasswordWatch,
} from '../../shared/components/useShieldMotion';
import type { UserProfile } from '../../shared/types/api';
import { cleanUsername } from './username';
import './auth.css';

const USERNAME_PATTERN = /^[a-zA-Z0-9._-]{3,32}$/;
const utf8Encoder = new TextEncoder();

function utf8ByteLength(value: string): number {
    return utf8Encoder.encode(value).length;
}

export interface StudentRegisterViewProps {
    client?: ApiClient;
    onAuthenticated: (user: UserProfile, token: string) => void;
    onBackToLogin: () => void;
    themeToggle?: ReactNode;
}

export function StudentRegisterView({
    client = apiClient,
    onAuthenticated,
    onBackToLogin,
    themeToggle,
}: StudentRegisterViewProps) {
    const [inviteCode, setInviteCode] = useState('');
    const [username, setUsername] = useState('');
    const [name, setName] = useState('');
    const [password, setPassword] = useState('');
    const [confirmPassword, setConfirmPassword] = useState('');
    const [showPassword, setShowPassword] = useState(false);
    const [showConfirmPassword, setShowConfirmPassword] = useState(false);
    const [activePasswordField, setActivePasswordField] = useState<'password' | 'confirm' | null>(null);
    const [submitting, setSubmitting] = useState(false);
    const [errorMessage, setErrorMessage] = useState<string | null>(null);
    const [invalidField, setInvalidField] = useState<
        'invite' | 'username' | 'name' | 'password' | 'confirm' | null
    >(null);
    const artworkRef = useRef<HTMLDivElement | null>(null);
    const inviteInputRef = useRef<HTMLInputElement | null>(null);
    const usernameInputRef = useRef<HTMLInputElement | null>(null);
    const nameInputRef = useRef<HTMLInputElement | null>(null);
    const passwordInputRef = useRef<HTMLInputElement | null>(null);
    const confirmInputRef = useRef<HTMLInputElement | null>(null);
    const submittingRef = useRef(false);
    const isPasswordFocused = activePasswordField !== null;
    const isAnyPasswordRevealed = showPassword || showConfirmPassword;
    const passwordWatch = useShieldPasswordWatch(artworkRef, {
        isFocused: isPasswordFocused,
        length: activePasswordField === 'confirm' ? confirmPassword.length : password.length,
        revealed: isAnyPasswordRevealed,
    });
    useShieldIdle(
        artworkRef,
        isPasswordFocused || isAnyPasswordRevealed,
        passwordWatch.triggerLookAway,
        passwordWatch.isPeeking,
    );

    const syncCaret = useCallback(
        (event: SyntheticEvent<HTMLInputElement>) => {
            const input = event.currentTarget;
            passwordWatch.syncCaret(input.selectionStart ?? input.value.length, input.value.length);
        },
        [passwordWatch.syncCaret],
    );

    const handleArtworkMouseDown = useCallback(
        (event: MouseEvent<HTMLDivElement>) => {
            if (isPasswordFocused) {
                event.preventDefault();
            }
        },
        [isPasswordFocused],
    );

    const handleArtworkClick = useCallback(() => {
        if (isPasswordFocused) {
            passwordWatch.triggerLookAway();
        }
    }, [isPasswordFocused, passwordWatch.triggerLookAway]);

    const handleGroupBlur = (field: 'password' | 'confirm') => (event: FocusEvent<HTMLDivElement>) => {
        if (!event.currentTarget.contains(event.relatedTarget as Node | null)) {
            setActivePasswordField((current) => (current === field ? null : current));
        }
    };

    const showsLiveMismatch =
        errorMessage === null && confirmPassword.length > 0 && confirmPassword !== password;

    const clearError = () => {
        if (errorMessage) setErrorMessage(null);
        if (invalidField) setInvalidField(null);
    };

    const failField = (
        field: 'invite' | 'username' | 'name' | 'password' | 'confirm',
        message: string,
        ref: { current: HTMLInputElement | null },
    ) => {
        setInvalidField(field);
        setErrorMessage(message);
        ref.current?.focus();
    };

    const handleSubmit = async (event: FormEvent<HTMLFormElement>) => {
        event.preventDefault();
        if (submittingRef.current || submitting) return;

        const code = inviteCode.trim();
        if (!code) {
            failField('invite', 'Nhập mã mời.', inviteInputRef);
            return;
        }

        const normalizedUsername = cleanUsername(username);
        if (!normalizedUsername) {
            failField('username', 'Nhập tên đăng nhập.', usernameInputRef);
            return;
        }
        if (!USERNAME_PATTERN.test(normalizedUsername)) {
            failField('username', 'Tên đăng nhập 3–32 ký tự: chữ không dấu, số, . _ -', usernameInputRef);
            return;
        }

        const trimmedName = name.trim();
        if ([...trimmedName].length > 120) {
            failField('name', 'Tên hiển thị tối đa 120 ký tự.', nameInputRef);
            return;
        }

        const passwordChars = Array.from(password).length;
        const passwordBytes = utf8ByteLength(password);
        if (passwordChars < 6) {
            failField('password', 'Mật khẩu tối thiểu 6 ký tự.', passwordInputRef);
            return;
        }
        if (passwordBytes > 72) {
            failField('password', 'Mật khẩu quá dài (tối đa 72 ký tự không dấu).', passwordInputRef);
            return;
        }
        if (confirmPassword !== password) {
            failField('confirm', 'Mật khẩu nhập lại không khớp.', confirmInputRef);
            return;
        }

        submittingRef.current = true;
        setSubmitting(true);
        setErrorMessage(null);
        setActivePasswordField(null);
        setShowPassword(false);
        setShowConfirmPassword(false);

        try {
            const auth = await client.registerStudent({
                invite_code: code,
                username: normalizedUsername,
                password,
                name: trimmedName,
            });
            onAuthenticated(auth.user, auth.token);
        } catch (error) {
            setErrorMessage(
                error instanceof ApiError ? error.message : 'Không tạo được tài khoản. Thử lại.',
            );
        } finally {
            submittingRef.current = false;
            setSubmitting(false);
        }
    };

    return (
        <div className="login-page login-page--register">
            {themeToggle ? <div className="login-tools">{themeToggle}</div> : null}
            <main className="login-content" data-page-enter>
                <div className="login-surface">
                    <header className="login-header">
                        <KeBenShield
                            ref={artworkRef}
                            size={76}
                            className="login-shield-artwork"
                            onMouseDown={handleArtworkMouseDown}
                            onClick={handleArtworkClick}
                        />
                        <h1 className="login-title">Tạo tài khoản</h1>
                        <p className="login-subtitle">Nhập mã mời của trường</p>
                    </header>

                    <form className="login-form" onSubmit={handleSubmit} noValidate>
                        {errorMessage ? (
                            <div className="alert alert-danger" role="alert">
                                <AlertCircle size={18} className="alert-icon" aria-hidden="true" />
                                <span>{errorMessage}</span>
                            </div>
                        ) : null}

                        <div className="field">
                            <label htmlFor="register-invite-code" className="field-label">
                                Mã mời của trường
                            </label>
                            <input
                                ref={inviteInputRef}
                                id="register-invite-code"
                                name="invite_code"
                                type="text"
                                className="input login-input"
                                autoCapitalize="characters"
                                autoComplete="off"
                                enterKeyHint="next"
                                spellCheck={false}
                                placeholder="Mã mời trường cấp"
                                value={inviteCode}
                                aria-invalid={invalidField === 'invite' || undefined}
                                onChange={(event) => {
                                    setInviteCode(event.target.value);
                                    clearError();
                                }}
                                disabled={submitting}
                            />
                        </div>

                        <div className="field">
                            <label htmlFor="register-username" className="field-label">
                                Tên đăng nhập
                            </label>
                            <input
                                ref={usernameInputRef}
                                id="register-username"
                                name="username"
                                type="text"
                                className="input login-input"
                                autoCapitalize="none"
                                autoComplete="username"
                                enterKeyHint="next"
                                spellCheck={false}
                                placeholder="Tên đăng nhập"
                                value={username}
                                aria-invalid={invalidField === 'username' || undefined}
                                aria-describedby="register-username-hint"
                                onChange={(event) => {
                                    setUsername(event.target.value);
                                    clearError();
                                }}
                                disabled={submitting}
                            />
                            <p className="login-field-hint" id="register-username-hint">
                                3–32 ký tự: chữ không dấu, số hoặc . _ -
                            </p>
                        </div>

                        <div className="field">
                            <label htmlFor="register-name" className="field-label">
                                Tên hiển thị <span className="field-label-optional">(không bắt buộc)</span>
                            </label>
                            <input
                                ref={nameInputRef}
                                id="register-name"
                                name="name"
                                type="text"
                                className="input login-input"
                                autoComplete="name"
                                enterKeyHint="next"
                                maxLength={120}
                                placeholder="Tên hiển thị"
                                value={name}
                                aria-invalid={invalidField === 'name' || undefined}
                                onChange={(event) => {
                                    setName(event.target.value);
                                    clearError();
                                }}
                                disabled={submitting}
                            />
                        </div>

                        <div className="field">
                            <label htmlFor="register-password" className="field-label">
                                Mật khẩu <span className="field-label-optional">(tối thiểu 6 ký tự)</span>
                            </label>
                            <div
                                className="input-password-wrap"
                                onFocus={() => setActivePasswordField('password')}
                                onBlur={handleGroupBlur('password')}
                            >
                                <input
                                    ref={passwordInputRef}
                                    id="register-password"
                                    name="password"
                                    type={showPassword ? 'text' : 'password'}
                                    className="input login-input"
                                    autoComplete="new-password"
                                    enterKeyHint="next"
                                    placeholder="••••••••"
                                    value={password}
                                    aria-invalid={invalidField === 'password' || undefined}
                                    onFocus={(event) => {
                                        setActivePasswordField('password');
                                        syncCaret(event);
                                    }}
                                    onSelect={syncCaret}
                                    onKeyUp={syncCaret}
                                    onClick={syncCaret}
                                    onChange={(event) => {
                                        setPassword(event.target.value);
                                        syncCaret(event);
                                        clearError();
                                    }}
                                    disabled={submitting}
                                />
                                <button
                                    type="button"
                                    className="input-password-toggle"
                                    onMouseDown={(event) => event.preventDefault()}
                                    onClick={() => setShowPassword((prev) => !prev)}
                                    aria-pressed={showPassword}
                                    aria-label={showPassword ? 'Ẩn mật khẩu' : 'Hiện mật khẩu'}
                                    disabled={submitting}
                                >
                                    {showPassword ? <EyeOff size={17} aria-hidden="true" /> : <Eye size={17} aria-hidden="true" />}
                                </button>
                            </div>
                        </div>

                        <div className="field">
                            <label htmlFor="register-confirm-password" className="field-label">
                                Nhập lại mật khẩu
                            </label>
                            <div
                                className="input-password-wrap"
                                onFocus={() => setActivePasswordField('confirm')}
                                onBlur={handleGroupBlur('confirm')}
                            >
                                <input
                                    ref={confirmInputRef}
                                    id="register-confirm-password"
                                    name="confirm_password"
                                    type={showConfirmPassword ? 'text' : 'password'}
                                    className="input login-input"
                                    autoComplete="new-password"
                                    enterKeyHint="done"
                                    placeholder="••••••••"
                                    value={confirmPassword}
                                    aria-invalid={invalidField === 'confirm' || showsLiveMismatch || undefined}
                                    aria-describedby={showsLiveMismatch ? 'register-confirm-mismatch' : undefined}
                                    onFocus={(event) => {
                                        setActivePasswordField('confirm');
                                        syncCaret(event);
                                    }}
                                    onSelect={syncCaret}
                                    onKeyUp={syncCaret}
                                    onClick={syncCaret}
                                    onChange={(event) => {
                                        setConfirmPassword(event.target.value);
                                        syncCaret(event);
                                        clearError();
                                    }}
                                    disabled={submitting}
                                />
                                <button
                                    type="button"
                                    className="input-password-toggle"
                                    onMouseDown={(event) => event.preventDefault()}
                                    onClick={() => setShowConfirmPassword((prev) => !prev)}
                                    aria-pressed={showConfirmPassword}
                                    aria-label={showConfirmPassword ? 'Ẩn mật khẩu xác nhận' : 'Hiện mật khẩu xác nhận'}
                                    disabled={submitting}
                                >
                                    {showConfirmPassword ? (
                                        <EyeOff size={17} aria-hidden="true" />
                                    ) : (
                                        <Eye size={17} aria-hidden="true" />
                                    )}
                                </button>
                            </div>
                            {showsLiveMismatch ? (
                                <p
                                    id="register-confirm-mismatch"
                                    className="login-field-hint login-field-hint--warn"
                                    role="status"
                                >
                                    <Info size={14} aria-hidden="true" />
                                    <span>Mật khẩu nhập lại không khớp.</span>
                                </p>
                            ) : null}
                        </div>

                        <AuthSubmitButton
                            idleLabel="Tạo tài khoản"
                            busyLabel="Đang tạo…"
                            submitting={submitting}
                            className="login-submit"
                        />
                    </form>

                    <div className="login-register-prompt">
                        <span>Đã có tài khoản?</span>
                        <button
                            type="button"
                            className="login-register-action"
                            onClick={onBackToLogin}
                            disabled={submitting}
                        >
                            Đăng nhập
                        </button>
                    </div>

                    <p className="login-scope-note">
                        <ShieldCheck size={14} className="icon-shrink" aria-hidden="true" />
                        <span>Khi gửi báo cáo, trường chỉ thấy mã ẩn.</span>
                    </p>
                </div>
            </main>
        </div>
    );
}
