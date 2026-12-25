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
import java.util.Arrays
import java.util.concurrent.atomic.AtomicBoolean
import kotlin.coroutines.resume
import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.withContext

enum class BiometricOutcome {
    SUCCESS,
    CANCELLED,
    FAILED,
    UNAVAILABLE,
}

sealed class BiometricSecretResult {
    data class Unwrapped(val plaintext: ByteArray) : BiometricSecretResult()
    data class Wrapped(
        val iv: ByteArray,
        val ciphertext: ByteArray,
        val plaintext: ByteArray,
    ) : BiometricSecretResult()
    data class Failure(val outcome: BiometricOutcome) : BiometricSecretResult()
}

@Stable
interface BiometricAuthenticator {
    fun canAuthenticate(): Boolean
    val canAuthenticateState: StateFlow<Boolean>
        get() = MutableStateFlow(canAuthenticate()).asStateFlow()
    suspend fun refreshCanAuthenticate(): Boolean = canAuthenticate()
    fun canAuthenticateWithDeviceCredential(): Boolean = false
    fun label(): String
    fun lastErrorMessage(): String? = null
    suspend fun authenticate(
        activity: FragmentActivity,
        title: String,
        subtitle: String = "",
    ): BiometricOutcome
    suspend fun authenticate(
        activity: FragmentActivity,
        title: String,
        subtitle: String = "",
        requireUnchangedEnrollment: Boolean,
    ): BiometricOutcome = authenticate(
        activity = activity,
        title = title,
        subtitle = subtitle,
    )
    suspend fun authenticate(
        activity: FragmentActivity,
        title: String,
        subtitle: String = "",
        requireUnchangedEnrollment: Boolean,
        domain: BiometricGateDomain,
    ): BiometricOutcome = authenticate(
        activity = activity,
        title = title,
        subtitle = subtitle,
        requireUnchangedEnrollment = requireUnchangedEnrollment,
    )
    suspend fun authenticateAndUnwrap(
        activity: FragmentActivity,
        title: String,
        subtitle: String = "",
        iv: ByteArray,
        ciphertext: ByteArray,
        associatedData: ByteArray = ByteArray(0),
        domain: BiometricGateDomain = BiometricGateDomain.VAULT,
    ): BiometricSecretResult = BiometricSecretResult.Failure(BiometricOutcome.UNAVAILABLE)
    suspend fun authenticateAndWrap(
        activity: FragmentActivity,
        title: String,
        subtitle: String = "",
        plaintextProvider: () -> ByteArray?,
        associatedData: ByteArray = ByteArray(0),
        requireUnchangedEnrollment: Boolean = true,
        domain: BiometricGateDomain = BiometricGateDomain.VAULT,
    ): BiometricSecretResult = BiometricSecretResult.Failure(BiometricOutcome.UNAVAILABLE)
    suspend fun authenticateDeviceCredential(
        activity: FragmentActivity,
        title: String,
        subtitle: String = "",
    ): BiometricOutcome = BiometricOutcome.UNAVAILABLE
    suspend fun isEnrollmentValid(domain: BiometricGateDomain = BiometricGateDomain.VAULT): Boolean = true
    suspend fun resetEnrollmentInvalidation(domain: BiometricGateDomain = BiometricGateDomain.VAULT): Boolean = false
}

internal sealed class BiometricPromptExecutionResult {
    data class Succeeded(val cryptoObject: BiometricPrompt.CryptoObject?) : BiometricPromptExecutionResult()
    data class Finished(
        val outcome: BiometricOutcome,
        val errorMessage: String?,
    ) : BiometricPromptExecutionResult()
}

class AndroidBiometricAuthenticator internal constructor(
    context: Context,
    private val cryptoGate: BiometricStrongGate,
    private val ioDispatcher: CoroutineDispatcher = Dispatchers.IO,
    private val precheckStatusProvider: (Context) -> Int = { appCtx ->
        BiometricManager.from(appCtx).canAuthenticate(ALLOWED_AUTHENTICATORS)
    },
    private val deviceCredentialPrecheckProvider: (Context) -> Int = { appCtx ->
        BiometricManager.from(appCtx).canAuthenticate(resolvedDeviceCredentialAuthenticators())
    },
) : BiometricAuthenticator {
    constructor(context: Context) : this(
        context = context,
        cryptoGate = AndroidKeystoreBiometricStrongGate,
    )

    private val appContext: Context = context.applicationContext ?: context

    @Volatile
    private var latestErrorMessage: String? = null

    private val _canAuthenticateState = MutableStateFlow(false)
    override val canAuthenticateState: StateFlow<Boolean> = _canAuthenticateState.asStateFlow()

    override fun canAuthenticate(): Boolean {
        val available = precheckStatusProvider(appContext) == BiometricManager.BIOMETRIC_SUCCESS
        if (_canAuthenticateState.value != available) {
            _canAuthenticateState.value = available
        }
        return available
    }

    override suspend fun refreshCanAuthenticate(): Boolean = withContext(ioDispatcher) {
        canAuthenticate()
    }

    override fun canAuthenticateWithDeviceCredential(): Boolean {
        return deviceCredentialPrecheckProvider(appContext) == BiometricManager.BIOMETRIC_SUCCESS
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

    override suspend fun isEnrollmentValid(domain: BiometricGateDomain): Boolean {
        return withContext(ioDispatcher) {
            cryptoGate.isGateKeyValid(domain)
        }
    }

    override suspend fun resetEnrollmentInvalidation(domain: BiometricGateDomain): Boolean {
        return withContext(ioDispatcher) {
            cryptoGate.resetGateKey(domain)
        }
    }

    override suspend fun authenticateAndUnwrap(
        activity: FragmentActivity,
        title: String,
        subtitle: String,
        iv: ByteArray,
        ciphertext: ByteArray,
        associatedData: ByteArray,
        domain: BiometricGateDomain,
    ): BiometricSecretResult {
        return runUnwrapAuthentication(
            title = title,
            subtitle = subtitle,
            iv = iv,
            ciphertext = ciphertext,
            associatedData = associatedData,
            domain = domain,
            promptRunner = { promptInfo, cryptoObject ->
                executePrompt(
                    activity = activity,
                    promptInfo = promptInfo,
                    cryptoObject = cryptoObject,
                )
            },
        )
    }

    override suspend fun authenticateAndWrap(
        activity: FragmentActivity,
        title: String,
        subtitle: String,
        plaintextProvider: () -> ByteArray?,
        associatedData: ByteArray,
        requireUnchangedEnrollment: Boolean,
        domain: BiometricGateDomain,
    ): BiometricSecretResult {
        return runWrapAuthentication(
            title = title,
            subtitle = subtitle,
            plaintextProvider = plaintextProvider,
            associatedData = associatedData,
            requireUnchangedEnrollment = requireUnchangedEnrollment,
            domain = domain,
            promptRunner = { promptInfo, cryptoObject ->
                executePrompt(
                    activity = activity,
                    promptInfo = promptInfo,
                    cryptoObject = cryptoObject,
                )
            },
        )
    }

    override suspend fun authenticateDeviceCredential(
        activity: FragmentActivity,
        title: String,
        subtitle: String,
    ): BiometricOutcome {
        latestErrorMessage = null
        val authenticators = resolvedDeviceCredentialAuthenticators()
        val precheckStatus = deviceCredentialPrecheckProvider(appContext)
        if (precheckStatus != BiometricManager.BIOMETRIC_SUCCESS) {
            val isDeviceSecure = (appContext.getSystemService(Context.KEYGUARD_SERVICE) as? KeyguardManager)
                ?.isDeviceSecure ?: false
            latestErrorMessage = mapPrecheckErrorMessage(
                status = precheckStatus,
                isDeviceSecure = isDeviceSecure,
            )
            return BiometricOutcome.UNAVAILABLE
        }
        val promptInfoBuilder = BiometricPrompt.PromptInfo.Builder()
            .setTitle(title.ifBlank { DEFAULT_TITLE })
            .setAllowedAuthenticators(authenticators)
        if (subtitle.isNotBlank()) {
            promptInfoBuilder.setSubtitle(subtitle)
        }
        val promptInfo = try {
            promptInfoBuilder.build()
        } catch (_: IllegalArgumentException) {
            latestErrorMessage = ERROR_MESSAGE_NO_DEVICE_CREDENTIAL
            return BiometricOutcome.UNAVAILABLE
        }
        val executionResult = executePromptWithoutCrypto(
            activity = activity,
            promptInfo = promptInfo,
        )
        return when (executionResult) {
            is BiometricPromptExecutionResult.Finished -> {
                latestErrorMessage = when (executionResult.outcome) {
                    BiometricOutcome.SUCCESS,
                    BiometricOutcome.CANCELLED -> null
                    BiometricOutcome.FAILED,
                    BiometricOutcome.UNAVAILABLE -> executionResult.errorMessage
                }
                executionResult.outcome
            }
            is BiometricPromptExecutionResult.Succeeded -> {
                latestErrorMessage = null
                BiometricOutcome.SUCCESS
            }
        }
    }

    override suspend fun authenticate(
        activity: FragmentActivity,
        title: String,
        subtitle: String,
    ): BiometricOutcome {
        return authenticate(
            activity = activity,
            title = title,
            subtitle = subtitle,
            requireUnchangedEnrollment = false,
            domain = BiometricGateDomain.VAULT,
        )
    }

    override suspend fun authenticate(
        activity: FragmentActivity,
        title: String,
        subtitle: String,
        requireUnchangedEnrollment: Boolean,
    ): BiometricOutcome {
        return authenticate(
            activity = activity,
            title = title,
            subtitle = subtitle,
            requireUnchangedEnrollment = requireUnchangedEnrollment,
            domain = BiometricGateDomain.VAULT,
        )
    }

    override suspend fun authenticate(
        activity: FragmentActivity,
        title: String,
        subtitle: String,
        requireUnchangedEnrollment: Boolean,
        domain: BiometricGateDomain,
    ): BiometricOutcome {
        return runAuthentication(
            title = title,
            subtitle = subtitle,
            requireUnchangedEnrollment = requireUnchangedEnrollment,
            domain = domain,
            promptRunner = { promptInfo, cryptoObject ->
                executePrompt(
                    activity = activity,
                    promptInfo = promptInfo,
                    cryptoObject = cryptoObject,
                )
            },
        )
    }

    internal suspend fun runAuthentication(
        title: String,
        subtitle: String,
        requireUnchangedEnrollment: Boolean,
        domain: BiometricGateDomain,
        promptRunner: suspend (
            BiometricPrompt.PromptInfo,
            BiometricPrompt.CryptoObject,
        ) -> BiometricPromptExecutionResult,
    ): BiometricOutcome {
        latestErrorMessage = null
        val primaryStatus = precheckStatusProvider(appContext)
        if (primaryStatus != BiometricManager.BIOMETRIC_SUCCESS) {
            val isDeviceSecure = (appContext.getSystemService(Context.KEYGUARD_SERVICE) as? KeyguardManager)
                ?.isDeviceSecure ?: true
            latestErrorMessage = mapPrecheckErrorMessage(
                status = primaryStatus,
                isDeviceSecure = isDeviceSecure,
            )
            return BiometricOutcome.UNAVAILABLE
        }
        val preparedCrypto = withContext(ioDispatcher) {
            cryptoGate.prepareCryptoObject(
                domain = domain,
                allowRegenerateOnInvalidation = !requireUnchangedEnrollment,
            )
        }
        val cryptoObject = when (preparedCrypto) {
            is BiometricCryptoPrepareResult.Ready -> preparedCrypto.cryptoObject
            BiometricCryptoPrepareResult.InvalidatedByEnrollment -> {
                latestErrorMessage = when (domain) {
                    BiometricGateDomain.VAULT -> ERROR_MESSAGE_BIOMETRIC_INVALIDATED_VAULT
                    BiometricGateDomain.PASSCODE -> ERROR_MESSAGE_BIOMETRIC_INVALIDATED_PASSCODE
                }
                return BiometricOutcome.FAILED
            }
            BiometricCryptoPrepareResult.Unavailable -> {
                latestErrorMessage = ERROR_MESSAGE_HW_UNAVAILABLE
                return BiometricOutcome.UNAVAILABLE
            }
        }
        val promptInfoBuilder = BiometricPrompt.PromptInfo.Builder()
            .setTitle(title.ifBlank { DEFAULT_TITLE })
            .setNegativeButtonText(NEGATIVE_BUTTON_TEXT)
            .setAllowedAuthenticators(ALLOWED_AUTHENTICATORS)
        if (subtitle.isNotBlank()) {
            promptInfoBuilder.setSubtitle(subtitle)
        }
        val promptInfo = promptInfoBuilder.build()
        val executionResult = promptRunner(promptInfo, cryptoObject)
        return when (executionResult) {
            is BiometricPromptExecutionResult.Finished -> {
                latestErrorMessage = when (executionResult.outcome) {
                    BiometricOutcome.SUCCESS,
                    BiometricOutcome.CANCELLED -> null
                    BiometricOutcome.FAILED,
                    BiometricOutcome.UNAVAILABLE -> executionResult.errorMessage
                }
                executionResult.outcome
            }
            is BiometricPromptExecutionResult.Succeeded -> {
                val returnedCryptoObject = executionResult.cryptoObject
                val returnedCipher = returnedCryptoObject?.cipher
                if (returnedCipher == null || returnedCipher !== cryptoObject.cipher) {
                    latestErrorMessage = ERROR_MESSAGE_FAILED_FALLBACK
                    BiometricOutcome.FAILED
                } else {
                    val verified = withContext(ioDispatcher) {
                        cryptoGate.verifyAuthenticatedResult(returnedCryptoObject)
                    }
                    if (verified) {
                        latestErrorMessage = null
                        BiometricOutcome.SUCCESS
                    } else {
                        latestErrorMessage = ERROR_MESSAGE_FAILED_FALLBACK
                        BiometricOutcome.FAILED
                    }
                }
            }
        }
    }

    internal suspend fun runUnwrapAuthentication(
        title: String,
        subtitle: String,
        iv: ByteArray,
        ciphertext: ByteArray,
        associatedData: ByteArray = ByteArray(0),
        domain: BiometricGateDomain = BiometricGateDomain.VAULT,
        promptRunner: suspend (
            BiometricPrompt.PromptInfo,
            BiometricPrompt.CryptoObject,
        ) -> BiometricPromptExecutionResult,
    ): BiometricSecretResult {
        latestErrorMessage = null
        val primaryStatus = precheckStatusProvider(appContext)
        if (primaryStatus != BiometricManager.BIOMETRIC_SUCCESS) {
            val isDeviceSecure = (appContext.getSystemService(Context.KEYGUARD_SERVICE) as? KeyguardManager)
                ?.isDeviceSecure ?: true
            latestErrorMessage = mapPrecheckErrorMessage(
                status = primaryStatus,
                isDeviceSecure = isDeviceSecure,
            )
            return BiometricSecretResult.Failure(BiometricOutcome.UNAVAILABLE)
        }
        val preparedCrypto = withContext(ioDispatcher) {
            cryptoGate.prepareDecryptCryptoObject(
                domain = domain,
                iv = iv,
            )
        }
        val cryptoObject = when (preparedCrypto) {
            is BiometricCryptoPrepareResult.Ready -> preparedCrypto.cryptoObject
            BiometricCryptoPrepareResult.InvalidatedByEnrollment -> {
                latestErrorMessage = when (domain) {
                    BiometricGateDomain.VAULT -> ERROR_MESSAGE_BIOMETRIC_INVALIDATED_VAULT
                    BiometricGateDomain.PASSCODE -> ERROR_MESSAGE_BIOMETRIC_INVALIDATED_PASSCODE
                }
                return BiometricSecretResult.Failure(BiometricOutcome.FAILED)
            }
            BiometricCryptoPrepareResult.Unavailable -> {
                latestErrorMessage = ERROR_MESSAGE_HW_UNAVAILABLE
                return BiometricSecretResult.Failure(BiometricOutcome.UNAVAILABLE)
            }
        }
        val promptInfoBuilder = BiometricPrompt.PromptInfo.Builder()
            .setTitle(title.ifBlank { DEFAULT_TITLE })
            .setNegativeButtonText(NEGATIVE_BUTTON_TEXT)
            .setAllowedAuthenticators(ALLOWED_AUTHENTICATORS)
        if (subtitle.isNotBlank()) {
            promptInfoBuilder.setSubtitle(subtitle)
        }
        val promptInfo = promptInfoBuilder.build()
        val executionResult = promptRunner(promptInfo, cryptoObject)
        return when (executionResult) {
            is BiometricPromptExecutionResult.Finished -> {
                latestErrorMessage = when (executionResult.outcome) {
                    BiometricOutcome.SUCCESS,
                    BiometricOutcome.CANCELLED -> null
                    BiometricOutcome.FAILED,
                    BiometricOutcome.UNAVAILABLE -> executionResult.errorMessage
                }
                BiometricSecretResult.Failure(executionResult.outcome)
            }
            is BiometricPromptExecutionResult.Succeeded -> {
                val returnedCryptoObject = executionResult.cryptoObject
                val returnedCipher = returnedCryptoObject?.cipher
                if (returnedCipher == null || returnedCipher !== cryptoObject.cipher) {
                    latestErrorMessage = ERROR_MESSAGE_FAILED_FALLBACK
                    BiometricSecretResult.Failure(BiometricOutcome.FAILED)
                } else {
                    val unwrapped = withContext(ioDispatcher) {
                        cryptoGate.unwrapSecretWithAuthenticatedCipher(
                            cryptoObject = returnedCryptoObject,
                            ciphertext = ciphertext,
                            associatedData = associatedData,
                        )
                    }
                    if (unwrapped != null) {
                        latestErrorMessage = null
                        BiometricSecretResult.Unwrapped(unwrapped)
                    } else {
                        latestErrorMessage = ERROR_MESSAGE_FAILED_FALLBACK
                        BiometricSecretResult.Failure(BiometricOutcome.FAILED)
                    }
                }
            }
        }
    }

    internal suspend fun runWrapAuthentication(
        title: String,
        subtitle: String,
        plaintextProvider: () -> ByteArray?,
        associatedData: ByteArray = ByteArray(0),
        requireUnchangedEnrollment: Boolean = true,
        domain: BiometricGateDomain = BiometricGateDomain.VAULT,
        promptRunner: suspend (
            BiometricPrompt.PromptInfo,
            BiometricPrompt.CryptoObject,
        ) -> BiometricPromptExecutionResult,
    ): BiometricSecretResult {
        latestErrorMessage = null
        val primaryStatus = precheckStatusProvider(appContext)
        if (primaryStatus != BiometricManager.BIOMETRIC_SUCCESS) {
            val isDeviceSecure = (appContext.getSystemService(Context.KEYGUARD_SERVICE) as? KeyguardManager)
                ?.isDeviceSecure ?: true
            latestErrorMessage = mapPrecheckErrorMessage(
                status = primaryStatus,
                isDeviceSecure = isDeviceSecure,
            )
            return BiometricSecretResult.Failure(BiometricOutcome.UNAVAILABLE)
        }
        val preparedCrypto = withContext(ioDispatcher) {
            cryptoGate.prepareCryptoObject(
                domain = domain,
                allowRegenerateOnInvalidation = !requireUnchangedEnrollment,
            )
        }
        val cryptoObject = when (preparedCrypto) {
            is BiometricCryptoPrepareResult.Ready -> preparedCrypto.cryptoObject
            BiometricCryptoPrepareResult.InvalidatedByEnrollment -> {
                latestErrorMessage = when (domain) {
                    BiometricGateDomain.VAULT -> ERROR_MESSAGE_BIOMETRIC_INVALIDATED_VAULT
                    BiometricGateDomain.PASSCODE -> ERROR_MESSAGE_BIOMETRIC_INVALIDATED_PASSCODE
                }
                return BiometricSecretResult.Failure(BiometricOutcome.FAILED)
            }
            BiometricCryptoPrepareResult.Unavailable -> {
                latestErrorMessage = ERROR_MESSAGE_HW_UNAVAILABLE
                return BiometricSecretResult.Failure(BiometricOutcome.UNAVAILABLE)
            }
        }
        val promptInfoBuilder = BiometricPrompt.PromptInfo.Builder()
            .setTitle(title.ifBlank { DEFAULT_TITLE })
            .setNegativeButtonText(NEGATIVE_BUTTON_TEXT)
            .setAllowedAuthenticators(ALLOWED_AUTHENTICATORS)
        if (subtitle.isNotBlank()) {
            promptInfoBuilder.setSubtitle(subtitle)
        }
        val promptInfo = promptInfoBuilder.build()
        val executionResult = promptRunner(promptInfo, cryptoObject)
        return when (executionResult) {
            is BiometricPromptExecutionResult.Finished -> {
                latestErrorMessage = when (executionResult.outcome) {
                    BiometricOutcome.SUCCESS,
                    BiometricOutcome.CANCELLED -> null
                    BiometricOutcome.FAILED,
                    BiometricOutcome.UNAVAILABLE -> executionResult.errorMessage
                }
                BiometricSecretResult.Failure(executionResult.outcome)
            }
            is BiometricPromptExecutionResult.Succeeded -> {
                val returnedCryptoObject = executionResult.cryptoObject
                val returnedCipher = returnedCryptoObject?.cipher
                if (returnedCipher == null || returnedCipher !== cryptoObject.cipher) {
                    latestErrorMessage = ERROR_MESSAGE_FAILED_FALLBACK
                    BiometricSecretResult.Failure(BiometricOutcome.FAILED)
                } else {
                    withContext(ioDispatcher) {
                        val plaintext = try {
                            plaintextProvider()
                        } catch (_: Exception) {
                            null
                        }
                        if (plaintext == null || plaintext.isEmpty()) {
                            latestErrorMessage = ERROR_MESSAGE_FAILED_FALLBACK
                            return@withContext BiometricSecretResult.Failure(BiometricOutcome.FAILED)
                        }
                        val wrapped = cryptoGate.wrapSecretWithAuthenticatedCipher(
                            cryptoObject = returnedCryptoObject,
                            plaintext = plaintext,
                            associatedData = associatedData,
                        )
                        if (wrapped != null) {
                            latestErrorMessage = null
                            BiometricSecretResult.Wrapped(
                                iv = wrapped.first,
                                ciphertext = wrapped.second,
                                plaintext = plaintext,
                            )
                        } else {
                            Arrays.fill(plaintext, 0.toByte())
                            latestErrorMessage = ERROR_MESSAGE_FAILED_FALLBACK
                            BiometricSecretResult.Failure(BiometricOutcome.FAILED)
                        }
                    }
                }
            }
        }
    }

    private suspend fun executePromptWithoutCrypto(
        activity: FragmentActivity,
        promptInfo: BiometricPrompt.PromptInfo,
    ): BiometricPromptExecutionResult {
        return withContext(Dispatchers.Main.immediate) {
            if (activity.isFinishing || activity.isDestroyed) {
                return@withContext BiometricPromptExecutionResult.Finished(
                    outcome = BiometricOutcome.CANCELLED,
                    errorMessage = null,
                )
            }
            if (!activity.lifecycle.currentState.isAtLeast(Lifecycle.State.STARTED)) {
                return@withContext BiometricPromptExecutionResult.Finished(
                    outcome = BiometricOutcome.CANCELLED,
                    errorMessage = null,
                )
            }
            suspendCancellableCoroutine<BiometricPromptExecutionResult> { continuation ->
                val completed = AtomicBoolean(false)
                fun finish(result: BiometricPromptExecutionResult) {
                    if (completed.compareAndSet(false, true) && continuation.isActive) {
                        continuation.resume(result)
                    }
                }

                val executor = ContextCompat.getMainExecutor(activity)
                val callback = object : BiometricPrompt.AuthenticationCallback() {
                    override fun onAuthenticationSucceeded(result: BiometricPrompt.AuthenticationResult) {
                        finish(BiometricPromptExecutionResult.Succeeded(result.cryptoObject))
                    }

                    override fun onAuthenticationError(errorCode: Int, errString: CharSequence) {
                        finish(
                            BiometricPromptExecutionResult.Finished(
                                outcome = mapErrorCode(errorCode),
                                errorMessage = mapErrorMessage(errorCode),
                            ),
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
                        finish(
                            BiometricPromptExecutionResult.Finished(
                                outcome = BiometricOutcome.FAILED,
                                errorMessage = ERROR_MESSAGE_FAILED_FALLBACK,
                            ),
                        )
                    }
                }
            }
        }
    }

    private suspend fun executePrompt(
        activity: FragmentActivity,
        promptInfo: BiometricPrompt.PromptInfo,
        cryptoObject: BiometricPrompt.CryptoObject,
    ): BiometricPromptExecutionResult {
        return withContext(Dispatchers.Main.immediate) {
            if (activity.isFinishing || activity.isDestroyed) {
                return@withContext BiometricPromptExecutionResult.Finished(
                    outcome = BiometricOutcome.CANCELLED,
                    errorMessage = null,
                )
            }
            if (!activity.lifecycle.currentState.isAtLeast(Lifecycle.State.STARTED)) {
                return@withContext BiometricPromptExecutionResult.Finished(
                    outcome = BiometricOutcome.CANCELLED,
                    errorMessage = null,
                )
            }
            suspendCancellableCoroutine<BiometricPromptExecutionResult> { continuation ->
                val completed = AtomicBoolean(false)
                fun finish(result: BiometricPromptExecutionResult) {
                    if (completed.compareAndSet(false, true) && continuation.isActive) {
                        continuation.resume(result)
                    }
                }

                val executor = ContextCompat.getMainExecutor(activity)
                val callback = object : BiometricPrompt.AuthenticationCallback() {
                    override fun onAuthenticationSucceeded(result: BiometricPrompt.AuthenticationResult) {
                        finish(BiometricPromptExecutionResult.Succeeded(result.cryptoObject))
                    }

                    override fun onAuthenticationError(errorCode: Int, errString: CharSequence) {
                        finish(
                            BiometricPromptExecutionResult.Finished(
                                outcome = mapErrorCode(errorCode),
                                errorMessage = mapErrorMessage(errorCode),
                            ),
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
                        prompt.authenticate(promptInfo, cryptoObject)
                    } catch (_: RuntimeException) {
                        finish(
                            BiometricPromptExecutionResult.Finished(
                                outcome = BiometricOutcome.FAILED,
                                errorMessage = ERROR_MESSAGE_FAILED_FALLBACK,
                            ),
                        )
                    }
                }
            }
        }
    }

    companion object {
        internal const val ALLOWED_AUTHENTICATORS = BiometricManager.Authenticators.BIOMETRIC_STRONG
        internal const val ALLOWED_DEVICE_CREDENTIAL_AUTHENTICATORS =
            BiometricManager.Authenticators.BIOMETRIC_STRONG or
                BiometricManager.Authenticators.DEVICE_CREDENTIAL

        internal fun resolvedDeviceCredentialAuthenticators(): Int {
            return if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) {
                ALLOWED_DEVICE_CREDENTIAL_AUTHENTICATORS
            } else {
                BiometricManager.Authenticators.BIOMETRIC_WEAK or
                    BiometricManager.Authenticators.DEVICE_CREDENTIAL
            }
        }
        private const val DEFAULT_TITLE = "Xác thực sinh trắc học"
        private const val NEGATIVE_BUTTON_TEXT = "Hủy"
        private const val LABEL_FINGERPRINT = "Vân tay"
        private const val LABEL_FACE = "Khuôn mặt"
        private const val LABEL_BIOMETRIC = "Sinh trắc học"
        private const val ERROR_MESSAGE_BIOMETRIC_INVALIDATED_VAULT =
            "Sinh trắc học trên thiết bị vừa thay đổi. Vui lòng nhập mã PIN để mở khóa."
        private const val ERROR_MESSAGE_BIOMETRIC_INVALIDATED_PASSCODE =
            "Sinh trắc học trên thiết bị vừa thay đổi. Vui lòng nhập mã khóa để mở khóa."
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
