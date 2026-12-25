package com.keben.app.app

import android.app.Activity
import android.content.Context
import android.content.ContextWrapper
import android.os.Build
import android.os.SystemClock
import android.view.Window
import android.view.WindowManager
import androidx.annotation.RequiresApi
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalInspectionMode
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.hideFromAccessibility
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.DialogWindowProvider
import androidx.compose.ui.zIndex
import androidx.lifecycle.DefaultLifecycleObserver
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.LifecycleOwner
import androidx.lifecycle.ProcessLifecycleOwner
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.lifecycleScope
import com.keben.app.R
import com.keben.app.core.design.KeBenTheme
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch

const val BACKGROUND_AUTO_LOCK_GRACE_MILLIS: Long = 20_000L
const val PRIVACY_SHIELD_TITLE: String = "Kề Bên"
const val PRIVACY_SHIELD_CONTENT_DESCRIPTION: String = "Màn hình bảo vệ riêng tư Kề Bên"

private const val privacyShieldZIndex = 10_000f
private const val maxIconFontScale = 1.25f
private val privacyShieldIconOuterSize = 48.dp
private val privacyShieldLockGlyphSize = 22.dp
private val privacyShieldLockBottomPadding = 2.dp
private val privacyShieldContentSpacing = 14.dp
private val privacyShieldHorizontalPadding = 24.dp

@Immutable
data class BackgroundAutoLockState(
    val isInBackground: Boolean = false,
    val backgroundedAtElapsedMillis: Long? = null,
    val autoLockEventCount: Long = 0L,
    val lastAutoLockElapsedMillis: Long? = null,
)

@Stable
class PrivacyAutoLockController(
    private val coroutineScope: CoroutineScope = ProcessLifecycleOwner.get().lifecycleScope,
    private val processLifecycleOwner: LifecycleOwner = ProcessLifecycleOwner.get(),
    graceDurationMillis: Long = DEFAULT_GRACE_DURATION_MILLIS,
    private val elapsedRealtimeProvider: () -> Long = ::defaultElapsedRealtimeMillis,
    private val isSessionActiveProvider: () -> Boolean = { true },
    private val onEnterBackground: () -> Unit = {},
    private val onAutoLock: () -> Unit = {},
    private val onReturnToForeground: (didAutoLockInBackground: Boolean) -> Unit = {},
) {
    private val resolvedGraceDurationMillis: Long = graceDurationMillis.coerceAtLeast(0L)
    private val stateLock = Any()

    private var isObserving: Boolean = false
    private var isInBackground: Boolean = false
    private var backgroundedAtElapsedMillis: Long? = null
    private var autoLockedDuringCurrentBackground: Boolean = false
    private var backgroundEpisodeId: Long = 0L
    private var autoLockEventCount: Long = 0L
    private var lastAutoLockElapsedMillis: Long? = null
    private var backgroundLockJob: Job? = null

    private val mutableState = MutableStateFlow(BackgroundAutoLockState())
    val state: StateFlow<BackgroundAutoLockState> = mutableState.asStateFlow()

    fun currentAutoLockEventCount(): Long = synchronized(stateLock) { autoLockEventCount }

    private val processLifecycleObserver = object : DefaultLifecycleObserver {
        override fun onStart(owner: LifecycleOwner) {
            onProcessStarted()
        }

        override fun onStop(owner: LifecycleOwner) {
            onProcessStopped()
        }
    }

    fun start() {
        val shouldAttach = synchronized(stateLock) {
            if (isObserving) {
                false
            } else {
                isObserving = true
                true
            }
        }
        if (shouldAttach) {
            processLifecycleOwner.lifecycle.addObserver(processLifecycleObserver)
        }
    }

    fun stop() {
        val jobToCancel: Job?
        val shouldDetach = synchronized(stateLock) {
            if (!isObserving) {
                jobToCancel = null
                false
            } else {
                isObserving = false
                isInBackground = false
                backgroundedAtElapsedMillis = null
                autoLockedDuringCurrentBackground = false
                backgroundEpisodeId += 1L
                jobToCancel = backgroundLockJob
                backgroundLockJob = null
                updateStateLocked()
                true
            }
        }
        jobToCancel?.cancel()
        if (shouldDetach) {
            processLifecycleOwner.lifecycle.removeObserver(processLifecycleObserver)
        }
    }

    fun resetForSessionChange() {
        val jobToCancel: Job?
        synchronized(stateLock) {
            backgroundedAtElapsedMillis = null
            autoLockedDuringCurrentBackground = false
            backgroundEpisodeId += 1L
            jobToCancel = backgroundLockJob
            backgroundLockJob = null
            updateStateLocked()
        }
        jobToCancel?.cancel()
    }

    fun checkAndLockIfGraceExpired(): Boolean {
        val sessionActive = isSessionActiveProvider()
        val nowElapsedMillis = elapsedRealtimeProvider()
        var jobToCancel: Job? = null
        val shouldAutoLock = synchronized(stateLock) {
            if (!isInBackground || autoLockedDuringCurrentBackground) {
                false
            } else {
                val enteredAt = backgroundedAtElapsedMillis
                if (enteredAt == null) {
                    false
                } else if (!sessionActive) {
                    backgroundedAtElapsedMillis = null
                    jobToCancel = backgroundLockJob
                    backgroundLockJob = null
                    updateStateLocked()
                    false
                } else if (nowElapsedMillis - enteredAt >= resolvedGraceDurationMillis) {
                    autoLockedDuringCurrentBackground = true
                    backgroundedAtElapsedMillis = null
                    jobToCancel = backgroundLockJob
                    backgroundLockJob = null
                    recordAutoLockLocked(nowElapsedMillis)
                    true
                } else {
                    false
                }
            }
        }
        jobToCancel?.cancel()
        if (shouldAutoLock) {
            onAutoLock()
        }
        return shouldAutoLock
    }

    internal fun resumeExistingBackgroundEpisode(enteredAtElapsedMillis: Long) {
        val sessionActive = isSessionActiveProvider()
        if (!sessionActive) {
            return
        }
        val oldJob: Job?
        val episodeId: Long
        synchronized(stateLock) {
            if (!isObserving || isInBackground) {
                return
            }
            isInBackground = true
            autoLockedDuringCurrentBackground = false
            backgroundEpisodeId += 1L
            episodeId = backgroundEpisodeId
            oldJob = backgroundLockJob
            backgroundLockJob = null
            backgroundedAtElapsedMillis = enteredAtElapsedMillis
            updateStateLocked()
        }
        oldJob?.cancel()

        val scheduledJob = createBackgroundLockJob(
            episodeId = episodeId,
            enteredAtElapsedMillis = enteredAtElapsedMillis,
        )
        val shouldStartJob = synchronized(stateLock) {
            if (isObserving && isInBackground && backgroundEpisodeId == episodeId) {
                backgroundLockJob = scheduledJob
                true
            } else {
                false
            }
        }
        if (shouldStartJob) {
            scheduledJob.start()
        } else {
            scheduledJob.cancel()
        }
    }

    private fun onProcessStopped() {
        val sessionActive = isSessionActiveProvider()
        val enteredAtElapsedMillis = elapsedRealtimeProvider()
        val oldJob: Job?
        val episodeId: Long
        val shouldScheduleTimer: Boolean

        synchronized(stateLock) {
            if (!isObserving || isInBackground) {
                return
            }
            isInBackground = true
            autoLockedDuringCurrentBackground = false
            backgroundEpisodeId += 1L
            episodeId = backgroundEpisodeId
            oldJob = backgroundLockJob
            backgroundLockJob = null
            if (sessionActive) {
                backgroundedAtElapsedMillis = enteredAtElapsedMillis
                shouldScheduleTimer = true
            } else {
                backgroundedAtElapsedMillis = null
                shouldScheduleTimer = false
            }
            updateStateLocked()
        }

        oldJob?.cancel()
        onEnterBackground()

        if (shouldScheduleTimer) {
            val scheduledJob = createBackgroundLockJob(
                episodeId = episodeId,
                enteredAtElapsedMillis = enteredAtElapsedMillis,
            )
            val shouldStartJob = synchronized(stateLock) {
                if (isObserving && isInBackground && backgroundEpisodeId == episodeId) {
                    backgroundLockJob = scheduledJob
                    true
                } else {
                    false
                }
            }
            if (shouldStartJob) {
                scheduledJob.start()
            } else {
                scheduledJob.cancel()
            }
        }
    }

    private fun onProcessStarted() {
        val sessionActive = isSessionActiveProvider()
        val nowElapsedMillis = elapsedRealtimeProvider()
        var jobToCancel: Job? = null
        var shouldReturnToForeground = false
        var shouldAutoLock = false
        var didAutoLockInBackground = false

        synchronized(stateLock) {
            if (!isObserving || !isInBackground) {
                return
            }
            isInBackground = false
            backgroundEpisodeId += 1L
            shouldReturnToForeground = true
            jobToCancel = backgroundLockJob
            backgroundLockJob = null

            val enteredAt = backgroundedAtElapsedMillis
            backgroundedAtElapsedMillis = null

            if (autoLockedDuringCurrentBackground) {
                autoLockedDuringCurrentBackground = false
                didAutoLockInBackground = true
                updateStateLocked()
            } else if (
                enteredAt != null &&
                sessionActive &&
                nowElapsedMillis - enteredAt >= resolvedGraceDurationMillis
            ) {
                shouldAutoLock = true
                didAutoLockInBackground = true
                recordAutoLockLocked(nowElapsedMillis)
            } else {
                updateStateLocked()
            }
        }

        jobToCancel?.cancel()
        if (shouldAutoLock) {
            onAutoLock()
        }
        if (shouldReturnToForeground) {
            onReturnToForeground(didAutoLockInBackground)
        }
    }

    private fun createBackgroundLockJob(
        episodeId: Long,
        enteredAtElapsedMillis: Long,
    ): Job {
        return coroutineScope.launch(start = CoroutineStart.LAZY) {
            var lastCheckedElapsedMillis = maxOf(enteredAtElapsedMillis, elapsedRealtimeProvider())
            while (isActive) {
                val elapsedMillis = lastCheckedElapsedMillis - enteredAtElapsedMillis
                val remainingMillis = resolvedGraceDurationMillis - elapsedMillis
                if (remainingMillis <= 0L) {
                    break
                }
                delay(remainingMillis)
                val updatedElapsedMillis = elapsedRealtimeProvider()
                if (updatedElapsedMillis <= lastCheckedElapsedMillis) {
                    break
                }
                lastCheckedElapsedMillis = updatedElapsedMillis
            }
            if (!isActive) {
                return@launch
            }
            triggerAutoLockIfBackgroundGraceElapsed(
                episodeId = episodeId,
                expectedEnteredAtMillis = enteredAtElapsedMillis,
            )
        }
    }

    private fun triggerAutoLockIfBackgroundGraceElapsed(
        episodeId: Long,
        expectedEnteredAtMillis: Long,
    ) {
        val sessionActive = isSessionActiveProvider()
        val nowElapsedMillis = elapsedRealtimeProvider()
        val shouldAutoLock = synchronized(stateLock) {
            if (
                !isObserving ||
                !isInBackground ||
                backgroundEpisodeId != episodeId ||
                autoLockedDuringCurrentBackground ||
                backgroundedAtElapsedMillis != expectedEnteredAtMillis
            ) {
                false
            } else if (!sessionActive) {
                backgroundedAtElapsedMillis = null
                backgroundLockJob = null
                updateStateLocked()
                false
            } else if (nowElapsedMillis - expectedEnteredAtMillis >= resolvedGraceDurationMillis) {
                autoLockedDuringCurrentBackground = true
                backgroundedAtElapsedMillis = null
                backgroundLockJob = null
                recordAutoLockLocked(nowElapsedMillis)
                true
            } else {
                false
            }
        }
        if (shouldAutoLock) {
            onAutoLock()
        }
    }

    private fun recordAutoLockLocked(lockedAtElapsedMillis: Long) {
        autoLockEventCount += 1L
        lastAutoLockElapsedMillis = lockedAtElapsedMillis
        updateStateLocked()
    }

    private fun updateStateLocked() {
        mutableState.value = BackgroundAutoLockState(
            isInBackground = isInBackground,
            backgroundedAtElapsedMillis = backgroundedAtElapsedMillis,
            autoLockEventCount = autoLockEventCount,
            lastAutoLockElapsedMillis = lastAutoLockElapsedMillis,
        )
    }

    companion object {
        const val DEFAULT_GRACE_DURATION_MILLIS: Long = BACKGROUND_AUTO_LOCK_GRACE_MILLIS
    }
}

fun applyWindowSecureFlag(
    window: Window,
    enabled: Boolean,
) {
    val hasSecureFlag = (window.attributes.flags and WindowManager.LayoutParams.FLAG_SECURE) != 0
    if (enabled && !hasSecureFlag) {
        window.addFlags(WindowManager.LayoutParams.FLAG_SECURE)
    } else if (!enabled && hasSecureFlag) {
        window.clearFlags(WindowManager.LayoutParams.FLAG_SECURE)
    }
}

fun applyActivityPrivacyProtection(
    activity: Activity,
    enabled: Boolean,
) {
    activity.window?.let { window ->
        applyWindowSecureFlag(window = window, enabled = enabled)
    }
    if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
        RecentsScreenshotProtectionApi33.setRecentsScreenshotEnabled(
            activity = activity,
            enabled = !enabled,
        )
    }
}

@Composable
fun ApplyWindowSecureFlag(
    enabled: Boolean,
    clearOnDispose: Boolean = false,
) {
    if (LocalInspectionMode.current) {
        return
    }
    val view = LocalView.current
    val context = LocalContext.current
    val activity = remember(context) { context.findHostActivity() }
    val dialogWindow = (view.parent as? DialogWindowProvider)?.window
    val targetWindow = dialogWindow ?: activity?.window

    DisposableEffect(targetWindow, activity, enabled) {
        applyProtectionToTarget(
            activity = activity,
            dialogWindow = dialogWindow,
            targetWindow = targetWindow,
            enabled = enabled,
        )
        onDispose {}
    }

    DisposableEffect(targetWindow, activity, clearOnDispose) {
        onDispose {
            if (clearOnDispose && activity?.isChangingConfigurations != true) {
                applyProtectionToTarget(
                    activity = activity,
                    dialogWindow = dialogWindow,
                    targetWindow = targetWindow,
                    enabled = false,
                )
            }
        }
    }
}

@Composable
fun rememberIsActivityResumed(
    lifecycleOwner: LifecycleOwner = LocalLifecycleOwner.current,
): Boolean {
    if (LocalInspectionMode.current) {
        return true
    }
    var isResumed by remember(lifecycleOwner) {
        mutableStateOf(
            lifecycleOwner.lifecycle.currentState.isAtLeast(Lifecycle.State.RESUMED),
        )
    }

    DisposableEffect(lifecycleOwner) {
        val observer = LifecycleEventObserver { source, event ->
            isResumed = when (event) {
                Lifecycle.Event.ON_RESUME -> true
                Lifecycle.Event.ON_PAUSE,
                Lifecycle.Event.ON_STOP,
                Lifecycle.Event.ON_DESTROY -> false
                else -> source.lifecycle.currentState.isAtLeast(Lifecycle.State.RESUMED)
            }
        }
        lifecycleOwner.lifecycle.addObserver(observer)
        isResumed = lifecycleOwner.lifecycle.currentState.isAtLeast(Lifecycle.State.RESUMED)
        onDispose {
            lifecycleOwner.lifecycle.removeObserver(observer)
        }
    }

    return isResumed
}

@Composable
fun BackgroundAutoLockEffect(
    isSessionActive: Boolean,
    sessionKey: String? = null,
    onAutoLock: () -> Unit,
    onEnterBackground: () -> Unit = {},
    onReturnToForeground: (didAutoLockInBackground: Boolean) -> Unit = {},
    graceDurationMillis: Long = BACKGROUND_AUTO_LOCK_GRACE_MILLIS,
    processLifecycleOwner: LifecycleOwner? = null,
    coroutineScopeProvider: (() -> CoroutineScope)? = null,
    elapsedRealtimeProvider: () -> Long = ::defaultElapsedRealtimeMillis,
) {
    if (LocalInspectionMode.current) {
        return
    }
    val resolvedProcessOwner = processLifecycleOwner ?: ProcessLifecycleOwner.get()
    val resolvedScope = remember(coroutineScopeProvider, resolvedProcessOwner) {
        coroutineScopeProvider?.invoke() ?: resolvedProcessOwner.lifecycleScope
    }
    val activityLifecycleOwner = LocalLifecycleOwner.current

    val currentIsSessionActive by rememberUpdatedState(isSessionActive)
    val currentOnEnterBackground by rememberUpdatedState(onEnterBackground)
    val currentOnAutoLock by rememberUpdatedState(onAutoLock)
    val currentOnReturnToForeground by rememberUpdatedState(onReturnToForeground)

    val controller = remember(
        resolvedProcessOwner,
        resolvedScope,
        graceDurationMillis,
        elapsedRealtimeProvider,
    ) {
        PrivacyAutoLockController(
            coroutineScope = resolvedScope,
            processLifecycleOwner = resolvedProcessOwner,
            graceDurationMillis = graceDurationMillis,
            elapsedRealtimeProvider = elapsedRealtimeProvider,
            isSessionActiveProvider = { currentIsSessionActive },
            onEnterBackground = { currentOnEnterBackground() },
            onAutoLock = {
                if (processLifecycleOwner == null) {
                    ProcessBackgroundTracker.markAutoLockHandled()
                }
                currentOnAutoLock()
            },
            onReturnToForeground = { didAutoLockInBackground ->
                if (processLifecycleOwner == null) {
                    ProcessBackgroundTracker.markAutoLockHandled()
                }
                currentOnReturnToForeground(didAutoLockInBackground)
            },
        )
    }

    val trackedSession = remember(controller) {
        SessionTrackingState(
            isSessionActive = isSessionActive,
            sessionKey = sessionKey,
        )
    }

    SideEffect {
        val sessionKeyChanged = trackedSession.sessionKey != sessionKey
        val becameInactive = trackedSession.isSessionActive && !isSessionActive
        trackedSession.sessionKey = sessionKey
        trackedSession.isSessionActive = isSessionActive
        if (processLifecycleOwner == null) {
            ProcessBackgroundTracker.updateSession(
                isSessionActive = isSessionActive,
                sessionKey = sessionKey,
                graceDurationMillis = graceDurationMillis,
            )
        }
        if (sessionKeyChanged || becameInactive) {
            controller.resetForSessionChange()
        }
    }

    DisposableEffect(controller) {
        var resumeBackgroundAt: Long? = null
        if (processLifecycleOwner == null) {
            ProcessBackgroundTracker.ensureStarted()
            val expiredWhileDetached = ProcessBackgroundTracker.consumeExpiredIfAny(
                isSessionActive = currentIsSessionActive,
                sessionKey = sessionKey,
                graceDurationMillis = graceDurationMillis,
                nowElapsedMillis = elapsedRealtimeProvider(),
            )
            if (expiredWhileDetached) {
                currentOnAutoLock()
                currentOnReturnToForeground(true)
            } else if (currentIsSessionActive) {
                resumeBackgroundAt = ProcessBackgroundTracker.activeBackgroundedAtFor(sessionKey)
            }
            ProcessBackgroundTracker.incrementActiveControllers()
        }
        controller.start()
        if (resumeBackgroundAt != null) {
            controller.resumeExistingBackgroundEpisode(resumeBackgroundAt)
        }
        onDispose {
            controller.stop()
            if (processLifecycleOwner == null) {
                ProcessBackgroundTracker.decrementActiveControllers()
            }
        }
    }

    ActivityForegroundAutoLockGuardEffect(
        controller = controller,
        lifecycleOwner = activityLifecycleOwner,
    )
}

@Composable
fun PrivacyShieldHost(
    isSessionActive: Boolean,
    modifier: Modifier = Modifier,
    sessionKey: String? = null,
    onAutoLock: () -> Unit = {},
    onEnterBackground: () -> Unit = {},
    onReturnToForeground: (didAutoLockInBackground: Boolean) -> Unit = {},
    forceShieldVisible: Boolean = false,
    autoLockController: PrivacyAutoLockController? = null,
    graceDurationMillis: Long = BACKGROUND_AUTO_LOCK_GRACE_MILLIS,
    content: @Composable () -> Unit,
) {
    val activityLifecycleOwner = LocalLifecycleOwner.current
    val isActivityResumed = rememberIsActivityResumed(lifecycleOwner = activityLifecycleOwner)
    val isShieldVisible = forceShieldVisible || (isSessionActive && !isActivityResumed)

    ApplyWindowSecureFlag(enabled = isSessionActive)

    if (autoLockController != null) {
        val initialAutoLockEventCount = remember(autoLockController) {
            autoLockController.currentAutoLockEventCount()
        }
        val autoLockEventCount by remember(autoLockController) {
            autoLockController.state
                .map { state -> state.autoLockEventCount }
                .distinctUntilChanged()
        }.collectAsStateWithLifecycle(initialValue = initialAutoLockEventCount)
        val currentOnAutoLock by rememberUpdatedState(onAutoLock)
        var lastObservedEventCount by remember(autoLockController) {
            mutableLongStateOf(autoLockEventCount)
        }

        LaunchedEffect(autoLockController, autoLockEventCount) {
            if (autoLockEventCount > lastObservedEventCount) {
                lastObservedEventCount = autoLockEventCount
                currentOnAutoLock()
            }
        }

        ActivityForegroundAutoLockGuardEffect(
            controller = autoLockController,
            lifecycleOwner = activityLifecycleOwner,
        )
    } else {
        BackgroundAutoLockEffect(
            isSessionActive = isSessionActive,
            sessionKey = sessionKey,
            onAutoLock = onAutoLock,
            onEnterBackground = onEnterBackground,
            onReturnToForeground = onReturnToForeground,
            graceDurationMillis = graceDurationMillis,
        )
    }

    Box(modifier = modifier.fillMaxSize()) {
        val contentModifier = if (isShieldVisible) {
            Modifier
                .fillMaxSize()
                .clearAndSetSemantics {
                    hideFromAccessibility()
                }
        } else {
            Modifier.fillMaxSize()
        }

        Box(modifier = contentModifier) {
            content()
        }

        if (isShieldVisible) {
            PrivacyShieldOverlay(
                modifier = Modifier
                    .fillMaxSize()
                    .zIndex(privacyShieldZIndex),
            )
        }
    }
}

@Composable
fun PrivacyShieldOverlay(
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

    Box(
        modifier = modifier
            .fillMaxSize()
            .background(colors.canvasBackground)
            .consumeAllPointerEvents()
            .clearAndSetSemantics {
                contentDescription = PRIVACY_SHIELD_CONTENT_DESCRIPTION
            },
        contentAlignment = Alignment.Center,
    ) {
        Column(
            modifier = Modifier
                .windowInsetsPadding(WindowInsets.safeDrawing)
                .padding(horizontal = privacyShieldHorizontalPadding),
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.spacedBy(privacyShieldContentSpacing),
        ) {
            PrivacyLockShieldIcon(tint = colors.accentText)
            Text(
                text = PRIVACY_SHIELD_TITLE,
                style = typography.title2.copy(
                    fontWeight = typography.bodySemibold.fontWeight,
                ),
                color = colors.textPrimary,
                textAlign = TextAlign.Center,
            )
        }
    }
}

@Composable
private fun ActivityForegroundAutoLockGuardEffect(
    controller: PrivacyAutoLockController,
    lifecycleOwner: LifecycleOwner,
) {
    if (LocalInspectionMode.current) {
        return
    }
    DisposableEffect(controller, lifecycleOwner) {
        val observer = LifecycleEventObserver { _, event ->
            if (event == Lifecycle.Event.ON_START || event == Lifecycle.Event.ON_RESUME) {
                controller.checkAndLockIfGraceExpired()
            }
        }
        lifecycleOwner.lifecycle.addObserver(observer)
        onDispose {
            lifecycleOwner.lifecycle.removeObserver(observer)
        }
    }
}

@Composable
private fun PrivacyLockShieldIcon(
    tint: Color,
    modifier: Modifier = Modifier,
) {
    val fontScale = LocalDensity.current.fontScale.coerceIn(1f, maxIconFontScale)
    val outerSize = privacyShieldIconOuterSize * fontScale
    val lockSize = privacyShieldLockGlyphSize * fontScale
    val lockBottomPadding = privacyShieldLockBottomPadding * fontScale

    Box(
        modifier = modifier.size(outerSize),
        contentAlignment = Alignment.Center,
    ) {
        Icon(
            painter = painterResource(id = R.drawable.ic_keben_shield),
            contentDescription = null,
            tint = tint,
            modifier = Modifier.fillMaxSize(),
        )
        Icon(
            painter = painterResource(id = R.drawable.ic_keben_lock),
            contentDescription = null,
            tint = tint,
            modifier = Modifier
                .padding(bottom = lockBottomPadding)
                .size(lockSize),
        )
    }
}

private class SessionTrackingState(
    var isSessionActive: Boolean,
    var sessionKey: String?,
)

private object ProcessBackgroundTracker {
    private val lock = Any()
    private var isStarted: Boolean = false
    private var activeControllerCount: Int = 0
    private var trackedIsSessionActive: Boolean = false
    private var trackedSessionKey: String? = null
    private var trackedGraceDurationMillis: Long = BACKGROUND_AUTO_LOCK_GRACE_MILLIS
    private var isProcessInBackground: Boolean = false
    private var backgroundedAtElapsedMillis: Long? = null
    private var backgroundedSessionKey: String? = null
    private var autoLockHandledForCurrentBackground: Boolean = false
    private var pendingExpiredAutoLock: Boolean = false
    private var pendingExpiredSessionKey: String? = null

    private val observer = object : DefaultLifecycleObserver {
        override fun onStart(owner: LifecycleOwner) {
            handleProcessStarted()
        }

        override fun onStop(owner: LifecycleOwner) {
            handleProcessStopped()
        }
    }

    fun ensureStarted() {
        val shouldAttach = synchronized(lock) {
            if (isStarted) {
                false
            } else {
                isStarted = true
                true
            }
        }
        if (shouldAttach) {
            ProcessLifecycleOwner.get().lifecycle.addObserver(observer)
        }
    }

    fun incrementActiveControllers() {
        synchronized(lock) {
            activeControllerCount += 1
        }
    }

    fun decrementActiveControllers() {
        synchronized(lock) {
            if (activeControllerCount > 0) {
                activeControllerCount -= 1
            }
        }
    }

    fun updateSession(
        isSessionActive: Boolean,
        sessionKey: String?,
        graceDurationMillis: Long,
    ) {
        synchronized(lock) {
            val sessionChanged = trackedSessionKey != sessionKey
            val becameInactive = trackedIsSessionActive && !isSessionActive
            trackedIsSessionActive = isSessionActive
            trackedSessionKey = sessionKey
            trackedGraceDurationMillis = graceDurationMillis.coerceAtLeast(0L)
            if (!isSessionActive || sessionChanged || becameInactive) {
                backgroundedAtElapsedMillis = null
                backgroundedSessionKey = null
                autoLockHandledForCurrentBackground = false
                pendingExpiredAutoLock = false
                pendingExpiredSessionKey = null
            }
        }
    }

    fun markAutoLockHandled() {
        synchronized(lock) {
            autoLockHandledForCurrentBackground = true
            backgroundedAtElapsedMillis = null
            backgroundedSessionKey = null
            pendingExpiredAutoLock = false
            pendingExpiredSessionKey = null
        }
    }

    fun activeBackgroundedAtFor(sessionKey: String?): Long? {
        return synchronized(lock) {
            if (
                isProcessInBackground &&
                !autoLockHandledForCurrentBackground &&
                backgroundedSessionKey == sessionKey
            ) {
                backgroundedAtElapsedMillis
            } else {
                null
            }
        }
    }

    fun consumeExpiredIfAny(
        isSessionActive: Boolean,
        sessionKey: String?,
        graceDurationMillis: Long,
        nowElapsedMillis: Long,
    ): Boolean {
        val resolvedGraceMillis = graceDurationMillis.coerceAtLeast(0L)
        return synchronized(lock) {
            if (!isSessionActive) {
                pendingExpiredAutoLock = false
                pendingExpiredSessionKey = null
                false
            } else if (pendingExpiredAutoLock && pendingExpiredSessionKey == sessionKey) {
                pendingExpiredAutoLock = false
                pendingExpiredSessionKey = null
                autoLockHandledForCurrentBackground = true
                backgroundedAtElapsedMillis = null
                backgroundedSessionKey = null
                true
            } else {
                val enteredAt = backgroundedAtElapsedMillis
                if (
                    isProcessInBackground &&
                    !autoLockHandledForCurrentBackground &&
                    enteredAt != null &&
                    backgroundedSessionKey == sessionKey &&
                    nowElapsedMillis - enteredAt >= resolvedGraceMillis
                ) {
                    autoLockHandledForCurrentBackground = true
                    backgroundedAtElapsedMillis = null
                    backgroundedSessionKey = null
                    pendingExpiredAutoLock = false
                    pendingExpiredSessionKey = null
                    true
                } else {
                    false
                }
            }
        }
    }

    private fun handleProcessStopped() {
        val nowElapsedMillis = defaultElapsedRealtimeMillis()
        synchronized(lock) {
            if (isProcessInBackground) {
                return
            }
            isProcessInBackground = true
            if (pendingExpiredAutoLock && pendingExpiredSessionKey == trackedSessionKey) {
                return
            }
            autoLockHandledForCurrentBackground = false
            if (trackedIsSessionActive) {
                backgroundedAtElapsedMillis = nowElapsedMillis
                backgroundedSessionKey = trackedSessionKey
            } else {
                backgroundedAtElapsedMillis = null
                backgroundedSessionKey = null
            }
        }
    }

    private fun handleProcessStarted() {
        val nowElapsedMillis = defaultElapsedRealtimeMillis()
        synchronized(lock) {
            if (!isProcessInBackground) {
                return
            }
            isProcessInBackground = false
            val enteredAt = backgroundedAtElapsedMillis
            val enteredSessionKey = backgroundedSessionKey
            backgroundedAtElapsedMillis = null
            backgroundedSessionKey = null

            if (activeControllerCount > 0) {
                return
            }
            if (
                !autoLockHandledForCurrentBackground &&
                trackedIsSessionActive &&
                enteredAt != null &&
                enteredSessionKey == trackedSessionKey &&
                nowElapsedMillis - enteredAt >= trackedGraceDurationMillis
            ) {
                pendingExpiredAutoLock = true
                pendingExpiredSessionKey = enteredSessionKey
            }
        }
    }
}

private fun defaultElapsedRealtimeMillis(): Long {
    val elapsed = SystemClock.elapsedRealtime()
    return if (elapsed > 0L) elapsed else System.nanoTime() / 1_000_000L
}

@RequiresApi(Build.VERSION_CODES.TIRAMISU)
private object RecentsScreenshotProtectionApi33 {
    fun setRecentsScreenshotEnabled(activity: Activity, enabled: Boolean) {
        activity.setRecentsScreenshotEnabled(enabled)
    }
}

private fun applyProtectionToTarget(
    activity: Activity?,
    dialogWindow: Window?,
    targetWindow: Window?,
    enabled: Boolean,
) {
    if (dialogWindow != null) {
        applyWindowSecureFlag(window = dialogWindow, enabled = enabled)
    } else if (activity != null) {
        applyActivityPrivacyProtection(activity = activity, enabled = enabled)
    } else if (targetWindow != null) {
        applyWindowSecureFlag(window = targetWindow, enabled = enabled)
    }
}

private fun Modifier.consumeAllPointerEvents(): Modifier {
    return pointerInput(Unit) {
        awaitPointerEventScope {
            while (true) {
                val pointerEvent = awaitPointerEvent(PointerEventPass.Initial)
                pointerEvent.changes.forEach { change ->
                    change.consume()
                }
            }
        }
    }
}

private fun Context.findHostActivity(): Activity? {
    var current: Context? = this
    while (current is ContextWrapper) {
        if (current is Activity) {
            return current
        }
        current = current.baseContext
    }
    return current as? Activity
}
