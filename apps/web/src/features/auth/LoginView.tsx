import {
    useCallback,
    useEffect,
    useRef,
    useState,
    type FocusEvent,
    type FormEvent,
    type MouseEvent,
    type ReactNode,
    type SyntheticEvent,
} from 'react';
import { AlertCircle, Eye, EyeOff } from 'lucide-react';
import { ApiClient, ApiError, apiClient } from '../../shared/api/client';
import { isWebPortalRole, type UserProfile } from '../../shared/types/api';
import { AuthSubmitButton } from '../../shared/components/AuthSubmitButton';
import { Disclosure } from '../../shared/components/arc/Disclosure';
import {
    KeBenShieldArtwork,
    useShieldLoginIntro,
    useShieldPasswordWatch,
} from '../../shared/components/KeBenShieldArtwork';
import './auth.css';

let hasPlayedLoginIntro = false;

function cleanUsername(raw: string): string {
    const trimmed = raw.trim();
    return trimmed.startsWith('@') ? trimmed.slice(1).trim() : trimmed;
}

export interface LoginViewProps {
    client?: ApiClient;
    initialNotice?: string | null;
    onAuthenticated: (user: UserProfile, token: string) => void;
    onRegisterStudent?: () => void;
    themeToggle?: ReactNode;
}

export function LoginView({
    client = apiClient,
    initialNotice = null,
    onAuthenticated,
    onRegisterStudent,
    themeToggle,
}: LoginViewProps) {
    const [username, setUsername] = useState('');
    const [password, setPassword] = useState('');
    const [showPassword, setShowPassword] = useState(false);
    const [showForgotHelp, setShowForgotHelp] = useState(false);
    const [isPasswordFocused, setIsPasswordFocused] = useState(false);
    const [submitting, setSubmitting] = useState(false);
    const [errorMessage, setErrorMessage] = useState<string | null>(initialNotice);
    const [invalidField, setInvalidField] = useState<'username' | 'password' | null>(null);
    const containerRef = useRef<HTMLDivElement | null>(null);
    const artworkRef = useRef<HTMLDivElement | null>(null);
    const usernameInputRef = useRef<HTMLInputElement | null>(null);
    const passwordInputRef = useRef<HTMLInputElement | null>(null);
    const skipIntroOnMount = useRef(hasPlayedLoginIntro || Boolean(initialNotice));
    const submittingRef = useRef(false);

    useEffect(() => {
        hasPlayedLoginIntro = true;
    }, []);

    useEffect(() => {
        setErrorMessage(initialNotice);
    }, [initialNotice]);

    const passwordWatch = useShieldPasswordWatch(artworkRef, {
        isFocused: isPasswordFocused,
        length: password.length,
        revealed: showPassword,
    });

    const { skipIntro, playGlance } = useShieldLoginIntro(containerRef, artworkRef, {
        skipIntro: skipIntroOnMount.current,
        watchPaused: isPasswordFocused || showPassword,
        isPeeking: passwordWatch.isPeeking,
        onCaughtPeeking: passwordWatch.triggerLookAway,
    });

    const syncPasswordCaret = useCallback(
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
        } else {
            playGlance();
        }
    }, [isPasswordFocused, passwordWatch.triggerLookAway, playGlance]);

    const handlePasswordGroupBlur = (event: FocusEvent<HTMLDivElement>) => {
        if (!event.currentTarget.contains(event.relatedTarget as Node | null)) {
            setIsPasswordFocused(false);
        }
    };

    const clearError = () => {
        if (errorMessage) {
            setErrorMessage(null);
        }
        if (invalidField) {
            setInvalidField(null);
        }
    };

    const handleSubmit = async (event: FormEvent<HTMLFormElement>) => {
        event.preventDefault();
        if (submittingRef.current || submitting) {
            return;
        }
        const normalizedUsername = cleanUsername(username);

        if (!normalizedUsername || !password) {
            setErrorMessage('Nhập tên đăng nhập và mật khẩu.');
            if (!normalizedUsername) {
                setInvalidField('username');
                usernameInputRef.current?.focus();
            } else {
                setInvalidField('password');
                passwordInputRef.current?.focus();
            }
            return;
        }

        submittingRef.current = true;
        setSubmitting(true);
        setErrorMessage(null);
        setShowPassword(false);
        setIsPasswordFocused(false);

        try {
            const auth = await client.login(normalizedUsername, password);

            if (auth.user.role !== 'student' && !isWebPortalRole(auth.user.role)) {
                await client.logout();
                setErrorMessage('Tài khoản không hỗ trợ trên web.');
                return;
            }

            onAuthenticated(auth.user, auth.token);
        } catch (error) {
            if (error instanceof ApiError) {
                setErrorMessage(error.message);
            } else {
                setErrorMessage('Đăng nhập thất bại. Thử lại.');
            }
        } finally {
            submittingRef.current = false;
            setSubmitting(false);
        }
    };

    return (
        <div ref={containerRef} className="login-page">
            {themeToggle ? <div className="login-tools">{themeToggle}</div> : null}
            <main className="login-content">
                <div className="login-surface">
                    <header className="login-header">
                        <KeBenShieldArtwork
                            ref={artworkRef}
                            size={116}
                            className="login-shield-artwork"
                            onMouseDown={handleArtworkMouseDown}
                            onClick={handleArtworkClick}
                        />
                        <h1 className="login-title" data-login-reveal>
                            Kề Bên
                        </h1>
                        <p className="login-subtitle" data-login-reveal>
                            Đăng nhập tài khoản
                        </p>
                    </header>

                    <form className="login-form" onSubmit={handleSubmit} noValidate>
                        {errorMessage ? (
                            <div className="alert alert-danger" role="alert">
                                <AlertCircle size={18} className="alert-icon" aria-hidden="true" />
                                <span>{errorMessage}</span>
                            </div>
                        ) : null}

                        <div className="field" data-login-reveal>
                            <label htmlFor="login-username" className="field-label">
                                Tên đăng nhập
                            </label>
                            <input
                                ref={usernameInputRef}
                                id="login-username"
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
                                onFocus={skipIntro}
                                onKeyDown={(event) => {
                                    if (
                                        event.key === 'Enter' &&
                                        !event.nativeEvent.isComposing &&
                                        !event.shiftKey &&
                                        !event.altKey &&
                                        !event.ctrlKey &&
                                        !event.metaKey
                                    ) {
                                        event.preventDefault();
                                        skipIntro();
                                        passwordInputRef.current?.focus();
                                    }
                                }}
                                onChange={(event) => {
                                    setUsername(event.target.value);
                                    clearError();
                                }}
                                disabled={submitting}
                            />
                        </div>

                        <div className="field" data-login-reveal>
                            <label htmlFor="login-password" className="field-label">
                                Mật khẩu
                            </label>
                            <div
                                className="input-password-wrap"
                                onFocus={() => {
                                    skipIntro();
                                    setIsPasswordFocused(true);
                                }}
                                onBlur={handlePasswordGroupBlur}
                            >
                                <input
                                    ref={passwordInputRef}
                                    id="login-password"
                                    name="password"
                                    type={showPassword ? 'text' : 'password'}
                                    className="input login-input"
                                    autoComplete="current-password"
                                    enterKeyHint="go"
                                    placeholder="••••••••"
                                    value={password}
                                    aria-invalid={invalidField === 'password' || undefined}
                                    onFocus={(event) => {
                                        skipIntro();
                                        setIsPasswordFocused(true);
                                        syncPasswordCaret(event);
                                    }}
                                    onSelect={syncPasswordCaret}
                                    onKeyUp={syncPasswordCaret}
                                    onClick={syncPasswordCaret}
                                    onChange={(event) => {
                                        setPassword(event.target.value);
                                        syncPasswordCaret(event);
                                        clearError();
                                    }}
                                    disabled={submitting}
                                />
                                <button
                                    type="button"
                                    className="input-password-toggle"
                                    onMouseDown={(event) => event.preventDefault()}
                                    onClick={() => {
                                        skipIntro();
                                        setShowPassword((prev) => !prev);
                                    }}
                                    aria-pressed={showPassword}
                                    aria-label={showPassword ? 'Ẩn mật khẩu' : 'Hiện mật khẩu'}
                                    disabled={submitting}
                                >
                                    {showPassword ? (
                                        <EyeOff size={17} aria-hidden="true" />
                                    ) : (
                                        <Eye size={17} aria-hidden="true" />
                                    )}
                                </button>
                            </div>
                        </div>

                        <AuthSubmitButton
                            idleLabel="Đăng nhập"
                            busyLabel="Đang đăng nhập…"
                            submitting={submitting}
                            className="login-submit"
                            revealAttr
                        />
                    </form>

                    <div className="login-help-wrap" data-login-reveal>
                        <button
                            type="button"
                            className="login-help-toggle"
                            aria-expanded={showForgotHelp}
                            onClick={() => setShowForgotHelp((prev) => !prev)}
                            disabled={submitting}
                        >
                            Quên mật khẩu?
                        </button>
                        <Disclosure open={showForgotHelp}>
                            <p className="login-help-note" role="status">
                                Liên hệ quản trị viên nhà trường hoặc tư vấn viên để được đặt lại mật khẩu.
                            </p>
                        </Disclosure>
                    </div>

                    {onRegisterStudent ? (
                        <div className="login-register-prompt" data-login-reveal>
                            <span>Chưa có tài khoản?</span>
                            <button
                                type="button"
                                className="login-register-action"
                                onClick={onRegisterStudent}
                                disabled={submitting}
                            >
                                Đăng ký bằng mã mời
                            </button>
                        </div>
                    ) : null}
                </div>
            </main>
        </div>
    );
}
