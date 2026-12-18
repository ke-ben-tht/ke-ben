package com.keben.app.core.security

import android.app.KeyguardManager
import android.content.Context
import android.content.pm.PackageManager
import android.os.Build
import androidx.biometric.BiometricManager
import androidx.biometric.BiometricPrompt
import androidx.compose.runtime.Stable
import androidx.core.content.ContextCompat
import androidx.fragment.app.FragmentActivity
import androidx.lifecycle.Lifecycle
import java.util.concurrent.atomic.AtomicBoolean
import kotlin.coroutines.resume
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.withContext

enum class BiometricOutcome {
    SUCCESS,
    CANCELLED,
    FAILED,
    UNAVAILABLE,
}

@Stable
interface BiometricAuthenticator {
    fun canAuthenticate(): Boolean
    fun label(): String
    fun lastErrorMessage(): String? = null
    suspend fun authenticate(
        activity: FragmentActivity,
        title: String,
        subtitle: String = "",
    ): BiometricOutcome
}

class AndroidBiometricAuthenticator(
    context: Context,
) : BiometricAuthenticator {
    private val appContext: Context = context.applicationContext ?: context

    @Volatile
    private var latestErrorMessage: String? = null

    override fun canAuthenticate(): Boolean {
        val manager = BiometricManager.from(appContext)
        return manager.canAuthenticate(ALLOWED_AUTHENTICATORS) == BiometricManager.BIOMETRIC_SUCCESS
    }

    override fun label(): String {
        val packageManager = appContext.packageManager ?: return LABEL_BIOMETRIC
        val hasFingerprint = packageManager.hasSystemFeature(PackageManager.FEATURE_FINGERPRINT)
        val hasFace = Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q &&
            packageManager.hasSystemFeature(PackageManager.FEATURE_FACE)
        val hasIris = Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q &&
            packageManager.hasSystemFeature(PackageManager.FEATURE_IRIS)
        return when {
            hasFingerprint && !hasFace && !hasIris -> LABEL_FINGERPRINT
            hasFace && !hasFingerprint && !hasIris -> LABEL_FACE
            else -> LABEL_BIOMETRIC
        }
    }

    override fun lastErrorMessage(): String? = latestErrorMessage

    override suspend fun authenticate(
        activity: FragmentActivity,
        title: String,
        subtitle: String,
    ): BiometricOutcome {
        latestErrorMessage = null
        val manager = BiometricManager.from(appContext)
        val primaryStatus = manager.canAuthenticate(ALLOWED_AUTHENTICATORS)
        if (primaryStatus != BiometricManager.BIOMETRIC_SUCCESS) {
            val isDeviceSecure = (appContext.getSystemService(Context.KEYGUARD_SERVICE) as? KeyguardManager)
                ?.isDeviceSecure ?: true
            latestErrorMessage = mapPrecheckErrorMessage(
                status = primaryStatus,
                isDeviceSecure = isDeviceSecure,
            )
            return BiometricOutcome.UNAVAILABLE
        }
        val promptInfoBuilder = BiometricPrompt.PromptInfo.Builder()
            .setTitle(title.ifBlank { DEFAULT_TITLE })
            .setNegativeButtonText(NEGATIVE_BUTTON_TEXT)
            .setAllowedAuthenticators(ALLOWED_AUTHENTICATORS)
        if (subtitle.isNotBlank()) {
            promptInfoBuilder.setSubtitle(subtitle)
        }
        return executePrompt(
            activity = activity,
            promptInfo = promptInfoBuilder.build(),
        )
    }

    private suspend fun executePrompt(
        activity: FragmentActivity,
        promptInfo: BiometricPrompt.PromptInfo,
    ): BiometricOutcome {
        return withContext(Dispatchers.Main.immediate) {
            if (activity.isFinishing || activity.isDestroyed) {
                latestErrorMessage = null
                return@withContext BiometricOutcome.CANCELLED
            }
            if (!activity.lifecycle.currentState.isAtLeast(Lifecycle.State.STARTED)) {
                latestErrorMessage = null
                return@withContext BiometricOutcome.CANCELLED
            }
            suspendCancellableCoroutine { continuation ->
                val completed = AtomicBoolean(false)
                fun finish(outcome: BiometricOutcome, errorMessage: String?) {
                    if (completed.compareAndSet(false, true)) {
                        latestErrorMessage = when (outcome) {
                            BiometricOutcome.SUCCESS,
                            BiometricOutcome.CANCELLED -> null
                            BiometricOutcome.FAILED,
                            BiometricOutcome.UNAVAILABLE -> errorMessage
                        }
                        if (continuation.isActive) {
                            continuation.resume(outcome)
                        }
                    }
                }

                val executor = ContextCompat.getMainExecutor(activity)
                val callback = object : BiometricPrompt.AuthenticationCallback() {
                    override fun onAuthenticationSucceeded(result: BiometricPrompt.AuthenticationResult) {
                        finish(BiometricOutcome.SUCCESS, null)
                    }

                    override fun onAuthenticationError(errorCode: Int, errString: CharSequence) {
                        finish(
                            outcome = mapErrorCode(errorCode),
                            errorMessage = mapErrorMessage(errorCode),
                        )
                    }

                    override fun onAuthenticationFailed() {
                    }
                }

                val prompt = BiometricPrompt(activity, executor, callback)
                continuation.invokeOnCancellation {
                    if (completed.compareAndSet(false, true)) {
                        latestErrorMessage = null
                        executor.execute {
                            try {
                                prompt.cancelAuthentication()
                            } catch (_: RuntimeException) {
                            }
                        }
                    }
                }

                if (!completed.get()) {
                    try {
                        prompt.authenticate(promptInfo)
                    } catch (_: RuntimeException) {
                        finish(BiometricOutcome.FAILED, ERROR_MESSAGE_FAILED_FALLBACK)
                    }
                }
            }
        }
    }

    companion object {
        private const val ALLOWED_AUTHENTICATORS =
            BiometricManager.Authenticators.BIOMETRIC_STRONG or
                BiometricManager.Authenticators.BIOMETRIC_WEAK
        private const val DEFAULT_TITLE = "Xác thực sinh trắc học"
        private const val NEGATIVE_BUTTON_TEXT = "Hủy"
        private const val LABEL_FINGERPRINT = "Vân tay"
        private const val LABEL_FACE = "Khuôn mặt"
        private const val LABEL_BIOMETRIC = "Sinh trắc học"
        private const val ERROR_MESSAGE_LOCKOUT =
            "Sinh trắc học tạm bị khóa do thử sai nhiều lần. Vui lòng mở khóa màn hình hoặc dùng mã khóa."
        private const val ERROR_MESSAGE_LOCKOUT_PERMANENT =
            "Sinh trắc học đã bị khóa. Vui lòng mở khóa thiết bị bằng mật khẩu màn hình rồi thử lại."
        private const val ERROR_MESSAGE_NO_BIOMETRICS =
            "Thiết bị chưa thiết lập sinh trắc học. Bạn có thể bật trong Cài đặt Android."
        private const val ERROR_MESSAGE_NO_DEVICE_CREDENTIAL =
            "Thiết bị chưa đặt khóa màn hình. Hãy bật khóa màn hình trong Cài đặt Android."
        private const val ERROR_MESSAGE_HW_UNAVAILABLE =
            "Thiết bị không hỗ trợ hoặc hiện không dùng được sinh trắc học."
        private const val ERROR_MESSAGE_UNAVAILABLE_FALLBACK =
            "Thiết bị chưa sẵn sàng xác thực sinh trắc học."
        private const val ERROR_MESSAGE_FAILED_FALLBACK =
            "Xác thực sinh trắc học chưa thành công."

        internal fun mapErrorCode(errorCode: Int): BiometricOutcome {
            return when (errorCode) {
                BiometricPrompt.ERROR_USER_CANCELED,
                BiometricPrompt.ERROR_NEGATIVE_BUTTON,
                BiometricPrompt.ERROR_CANCELED,
                BiometricPrompt.ERROR_CONTENT_VIEW_MORE_OPTIONS_BUTTON -> BiometricOutcome.CANCELLED

                BiometricPrompt.ERROR_LOCKOUT,
                BiometricPrompt.ERROR_LOCKOUT_PERMANENT -> BiometricOutcome.FAILED

                BiometricPrompt.ERROR_NO_BIOMETRICS,
                BiometricPrompt.ERROR_HW_NOT_PRESENT,
                BiometricPrompt.ERROR_HW_UNAVAILABLE,
                BiometricPrompt.ERROR_NO_DEVICE_CREDENTIAL,
                BiometricPrompt.ERROR_SECURITY_UPDATE_REQUIRED,
                BiometricPrompt.ERROR_IDENTITY_CHECK_NOT_ACTIVE -> BiometricOutcome.UNAVAILABLE

                else -> BiometricOutcome.FAILED
            }
        }

        internal fun mapErrorMessage(errorCode: Int): String? {
            return when (errorCode) {
                BiometricPrompt.ERROR_USER_CANCELED,
                BiometricPrompt.ERROR_NEGATIVE_BUTTON,
                BiometricPrompt.ERROR_CANCELED,
                BiometricPrompt.ERROR_CONTENT_VIEW_MORE_OPTIONS_BUTTON -> null

                BiometricPrompt.ERROR_LOCKOUT -> ERROR_MESSAGE_LOCKOUT
                BiometricPrompt.ERROR_LOCKOUT_PERMANENT -> ERROR_MESSAGE_LOCKOUT_PERMANENT
                BiometricPrompt.ERROR_NO_BIOMETRICS -> ERROR_MESSAGE_NO_BIOMETRICS
                BiometricPrompt.ERROR_NO_DEVICE_CREDENTIAL -> ERROR_MESSAGE_NO_DEVICE_CREDENTIAL

                BiometricPrompt.ERROR_HW_UNAVAILABLE,
                BiometricPrompt.ERROR_HW_NOT_PRESENT -> ERROR_MESSAGE_HW_UNAVAILABLE

                BiometricPrompt.ERROR_SECURITY_UPDATE_REQUIRED,
                BiometricPrompt.ERROR_IDENTITY_CHECK_NOT_ACTIVE -> ERROR_MESSAGE_UNAVAILABLE_FALLBACK

                else -> ERROR_MESSAGE_FAILED_FALLBACK
            }
        }

        internal fun mapPrecheckErrorMessage(
            status: Int,
            isDeviceSecure: Boolean = true,
        ): String? {
            return when (status) {
                BiometricManager.BIOMETRIC_SUCCESS -> null
                BiometricManager.BIOMETRIC_ERROR_NONE_ENROLLED -> if (!isDeviceSecure) {
                    ERROR_MESSAGE_NO_DEVICE_CREDENTIAL
                } else {
                    ERROR_MESSAGE_NO_BIOMETRICS
                }
                BiometricManager.BIOMETRIC_ERROR_NO_HARDWARE,
                BiometricManager.BIOMETRIC_ERROR_HW_UNAVAILABLE -> ERROR_MESSAGE_HW_UNAVAILABLE
                else -> ERROR_MESSAGE_UNAVAILABLE_FALLBACK
            }
        }
    }
}
