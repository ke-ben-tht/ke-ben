package com.keben.app.features.onboarding

import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.FastOutLinearInEasing
import androidx.compose.animation.core.FiniteAnimationSpec
import androidx.compose.animation.core.LinearOutSlowInEasing
import androidx.compose.animation.core.spring
import androidx.compose.animation.core.tween
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalInspectionMode
import androidx.compose.ui.semantics.hideFromAccessibility
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.compose.currentStateAsState
import com.keben.app.core.design.KeBenTheme
import com.keben.app.core.design.LocalReduceMotion
import com.keben.app.core.design.ShieldFacePose
import com.keben.app.core.design.ShieldMarkPathCache
import com.keben.app.core.design.drawKeBenShieldMark
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.launch

private const val nanosPerSecond = 1_000_000_000.0
private const val maxIdleCycles = 3
private const val introIdleCycleCount = 3
private const val hoverChaseThreshold = 10.0
private const val unfocusDodgeBlinkDelayMillis = 140L
private const val settleNeutralBlinkDelayMillis = 240L
private const val idleGlanceFirstHoldMillis = 700L
private const val idleGlanceSecondHoldMillis = 760L
private const val idleGlanceNeutralHoldMillis = 420L
private const val introBlinkHoldMillis = 110L
private const val blinkCloseAnimMillis = 85
private const val blinkOpenAnimMillis = 110
private const val eyeBlinkDeltaThreshold = 0.10f
private const val defaultVectorStrokeScale = 0.044f

private val idleCycleDelaysMillis = longArrayOf(2400L, 3200L, 3400L)
private val poseSpringSpec: FiniteAnimationSpec<Float> = spring(
    dampingRatio = 0.78f,
    stiffness = 520f,
)
private val blinkCloseSpec: FiniteAnimationSpec<Float> = tween(
    durationMillis = blinkCloseAnimMillis,
    easing = FastOutLinearInEasing,
)
private val blinkOpenSpec: FiniteAnimationSpec<Float> = tween(
    durationMillis = blinkOpenAnimMillis,
    easing = LinearOutSlowInEasing,
)
private val neutralEyesClosedPose: ShieldFacePose = ShieldFacePose.Neutral.withEyesClosed(closed = true)
private val driverIdleLeftFirstPoseA: ShieldFacePose = ShieldFacePose.glance(
    eyeX = -52f,
    eyeY = -10f,
    tiltDegrees = -2.0f,
)
private val driverIdleLeftFirstPoseB: ShieldFacePose = ShieldFacePose.glance(
    eyeX = 54f,
    eyeY = -10f,
    tiltDegrees = 2.2f,
)
private val driverIdleRightFirstPoseA: ShieldFacePose = ShieldFacePose.glance(
    eyeX = 52f,
    eyeY = 8f,
    tiltDegrees = 2.0f,
)
private val driverIdleRightFirstPoseB: ShieldFacePose = ShieldFacePose.glance(
    eyeX = -48f,
    eyeY = -16f,
    tiltDegrees = -1.8f,
)
private val introGlancePose1: ShieldFacePose = ShieldFacePose.glance(
    eyeX = -57f,
    eyeY = -10f,
    tiltDegrees = -2.0f,
)
private val introGlancePose2: ShieldFacePose = ShieldFacePose.glance(
    eyeX = 59f,
    eyeY = -10f,
    tiltDegrees = 2.2f,
)
private val introGlancePose3: ShieldFacePose = ShieldFacePose.glance(
    eyeX = 57f,
    eyeY = 8f,
    tiltDegrees = 2.0f,
)
private val introGlancePose4: ShieldFacePose = ShieldFacePose.glance(
    eyeX = -53f,
    eyeY = -18f,
    tiltDegrees = -1.8f,
)

enum class ShieldPasswordWatchMode {
    IDLE,
    PEEKING,
    SHY_REVEALED,
    POKED,
}

@Immutable
data class ShieldPasswordWatchState(
    val isFocused: Boolean = false,
    val characterCount: Int = 0,
    val revealed: Boolean = false,
)

@Immutable
data class ShieldAnimationTimings(
    val stopTypingDelayMillis: Long = 520L,
    val focusIdleDelayMillis: Long = 850L,
    val wanderAwayDelayMillis: Long = 2000L,
    val unfocusGraceDelayMillis: Long = 70L,
    val hoverSettleDelayMillis: Long = 220L,
    val tapSettleDelayMillis: Long = 760L,
    val hoverDodgeCooldownSeconds: Double = 0.42,
    val blinkLeadDelayMillis: Long = 160L,
    val blinkCloseDurationMillis: Long = 95L,
    val blinkOpenDurationMillis: Long = 110L,
    val blinkPauseDurationMillis: Long = 85L,
    val bobReleaseDelayMillis: Long = 90L,
) {
    companion object {
        val Standard: ShieldAnimationTimings = ShieldAnimationTimings()
    }
}

@Immutable
data class ShieldWatchSnapshot(
    val pose: ShieldFacePose = ShieldFacePose.Neutral,
    val mode: ShieldPasswordWatchMode = ShieldPasswordWatchMode.IDLE,
    val isPeeking: Boolean = false,
    val isLookingAway: Boolean = false,
)

@Stable
class ShieldWatchDriver(
    private val scope: CoroutineScope? = null,
    private val timings: ShieldAnimationTimings = ShieldAnimationTimings.Standard,
    private val nowSecondsProvider: () -> Double = { System.nanoTime() / nanosPerSecond },
    reduceMotion: Boolean = false,
) {
    private val stateLock = Any()
    private val mutableState = MutableStateFlow(ShieldWatchSnapshot())
    val state: StateFlow<ShieldWatchSnapshot> = mutableState.asStateFlow()

    val pose: ShieldFacePose
        get() = mutableState.value.pose

    val mode: ShieldPasswordWatchMode
        get() = mutableState.value.mode

    val isPeeking: Boolean
        get() = mutableState.value.isPeeking

    val isLookingAway: Boolean
        get() = mutableState.value.isLookingAway

    private var ownedScope: CoroutineScope? = null
    private var motionEnabled: Boolean = !reduceMotion
    private var idleEnabled: Boolean = false
    private var watchState: ShieldPasswordWatchState = ShieldPasswordWatchState()
    private var effectiveFocused: Boolean = false
    private var previousLength: Int = 0
    private var previousRevealed: Boolean = false
    private var awaySide: Int = 1
    private var dodgeCount: Int = 0
    private var isHovering: Boolean = false
    private var hoverDirection: Int = 1
    private var lastDodgeAt: Double = 0.0
    private var idleStepIndex: Int = 0
    private var completedIdleCycles: Int = 0

    private var idleToken: Long = 0L
    private var pauseToken: Long = 0L
    private var wanderToken: Long = 0L
    private var unfocusToken: Long = 0L
    private var sequenceToken: Long = 0L
    private var settleToken: Long = 0L

    private var idleJob: Job? = null
    private var pauseJob: Job? = null
    private var wanderJob: Job? = null
    private var unfocusJob: Job? = null
    private var sequenceJob: Job? = null
    private var settleJob: Job? = null

    fun configure(motionEnabled: Boolean, idleEnabled: Boolean) {
        synchronized(stateLock) {
            this.motionEnabled = motionEnabled
            this.idleEnabled = idleEnabled
            if (!motionEnabled) {
                cancelAllTasksLocked()
                isHovering = false
                emitStateLocked(
                    pose = ShieldFacePose.Neutral,
                    mode = ShieldPasswordWatchMode.IDLE,
                    isPeeking = false,
                    isLookingAway = false,
                )
                return
            }
            if (effectiveFocused || watchState.revealed) {
                applyFocusedStateLocked(justFocused = false, forceRefresh = true)
            } else if (!isHovering) {
                startIdleIfNeededLocked()
            }
        }
    }

    fun setReduceMotion(reduceMotion: Boolean) {
        val currentIdleEnabled = synchronized(stateLock) { idleEnabled }
        configure(motionEnabled = !reduceMotion, idleEnabled = currentIdleEnabled)
    }

    fun stop() {
        val scopeToCancel = synchronized(stateLock) {
            cancelAllTasksLocked()
            completedIdleCycles = 0
            effectiveFocused = false
            isHovering = false
            emitStateLocked(
                pose = ShieldFacePose.Neutral,
                mode = ShieldPasswordWatchMode.IDLE,
                isPeeking = false,
                isLookingAway = false,
            )
            val currentOwned = ownedScope
            ownedScope = null
            currentOwned
        }
        scopeToCancel?.cancel()
    }

    fun updateWatch(
        isFocused: Boolean,
        passwordLength: Int,
        showsPassword: Boolean,
    ) {
        updateWatch(
            ShieldPasswordWatchState(
                isFocused = isFocused,
                characterCount = passwordLength,
                revealed = showsPassword,
            ),
        )
    }

    fun updateWatch(next: ShieldPasswordWatchState) {
        val normalizedNext = next.copy(
            characterCount = next.characterCount.coerceAtLeast(0),
        )
        synchronized(stateLock) {
            val stateChanged = normalizedNext != watchState
            watchState = normalizedNext
            if (normalizedNext.isFocused || stateChanged) {
                completedIdleCycles = 0
            }
            if (!motionEnabled) {
                effectiveFocused = normalizedNext.isFocused
                previousLength = normalizedNext.characterCount
                previousRevealed = normalizedNext.revealed
                emitStateLocked(
                    pose = ShieldFacePose.Neutral,
                    mode = ShieldPasswordWatchMode.IDLE,
                    isPeeking = false,
                    isLookingAway = false,
                )
                return
            }

            if (normalizedNext.revealed) {
                cancelUnfocusLocked()
                cancelIdleAndSettleLocked()
                effectiveFocused = normalizedNext.isFocused
                val alreadyRevealed = previousRevealed
                previousLength = normalizedNext.characterCount
                previousRevealed = true
                if (alreadyRevealed) {
                    emitStateLocked(
                        pose = mutableState.value.pose,
                        mode = ShieldPasswordWatchMode.SHY_REVEALED,
                        isPeeking = false,
                        isLookingAway = true,
                    )
                    return
                }
                cancelWatchTimersLocked()
                val shyPose = ShieldFacePose.shyRevealed(
                    characterCount = normalizedNext.characterCount,
                )
                emitStateLocked(
                    pose = shyPose,
                    mode = ShieldPasswordWatchMode.SHY_REVEALED,
                    isPeeking = false,
                    isLookingAway = true,
                )
                return
            }

            if (!normalizedNext.isFocused) {
                if (effectiveFocused) {
                    scheduleUnfocusCommitLocked()
                } else if (previousRevealed) {
                    previousLength = normalizedNext.characterCount
                    previousRevealed = false
                    cancelWatchTimersLocked()
                    if (!isHovering) {
                        emitStateLocked(
                            pose = ShieldFacePose.Neutral,
                            mode = ShieldPasswordWatchMode.IDLE,
                            isPeeking = false,
                            isLookingAway = false,
                        )
                        startIdleIfNeededLocked()
                    } else {
                        emitStateLocked(
                            pose = mutableState.value.pose,
                            mode = ShieldPasswordWatchMode.POKED,
                            isPeeking = false,
                            isLookingAway = false,
                        )
                    }
                } else {
                    previousLength = normalizedNext.characterCount
                    previousRevealed = normalizedNext.revealed
                }
                return
            }

            cancelUnfocusLocked()
            cancelIdleAndSettleLocked()

            val justFocused = !effectiveFocused
            effectiveFocused = true
            applyFocusedStateLocked(justFocused = justFocused, forceRefresh = false)
        }
    }

    fun hoverMoved(offsetX: Float) {
        synchronized(stateLock) {
            if (!motionEnabled) {
                return
            }
            completedIdleCycles = 0
            val now = nowSecondsProvider()
            val away = if (offsetX >= 0f) -1 else 1

            if (effectiveFocused || watchState.revealed) {
                if (watchState.revealed) {
                    return
                }
                if (!isHovering) {
                    isHovering = true
                    hoverDirection = away
                    lastDodgeAt = now
                    triggerLookAwayLocked(
                        forcedSide = away,
                        targetMode = ShieldPasswordWatchMode.POKED,
                    )
                    return
                }
                if (isPeeking && (now - lastDodgeAt) >= timings.hoverDodgeCooldownSeconds) {
                    hoverDirection = away
                    lastDodgeAt = now
                    triggerLookAwayLocked(
                        forcedSide = away,
                        targetMode = ShieldPasswordWatchMode.POKED,
                    )
                    return
                }
                val chasingCurrentGaze = offsetX.toDouble() * hoverDirection.toDouble() > hoverChaseThreshold
                if (chasingCurrentGaze && (now - lastDodgeAt) >= timings.hoverDodgeCooldownSeconds) {
                    val flipped = if (hoverDirection == 1) -1 else 1
                    hoverDirection = flipped
                    lastDodgeAt = now
                    triggerLookAwayLocked(
                        forcedSide = flipped,
                        targetMode = ShieldPasswordWatchMode.POKED,
                    )
                }
                return
            }

            if (!isHovering) {
                isHovering = true
                cancelIdleAndSettleLocked()
                runIdleDodgeLocked(side = away, now = now, autoSettle = false)
                return
            }

            val chasingCurrentGaze = offsetX.toDouble() * hoverDirection.toDouble() > hoverChaseThreshold
            if (chasingCurrentGaze && (now - lastDodgeAt) >= timings.hoverDodgeCooldownSeconds) {
                val flipped = if (hoverDirection == 1) -1 else 1
                runIdleDodgeLocked(side = flipped, now = now, autoSettle = false)
            }
        }
    }

    fun hoverEnded() {
        synchronized(stateLock) {
            if (!isHovering) {
                return
            }
            isHovering = false
            if (!motionEnabled || effectiveFocused || watchState.revealed) {
                return
            }
            scheduleSettleToNeutralLocked(delayMillis = timings.hoverSettleDelayMillis)
        }
    }

    fun poke(offsetX: Float = 0f) {
        synchronized(stateLock) {
            if (!motionEnabled) {
                return
            }
            completedIdleCycles = 0
            val now = nowSecondsProvider()
            val preferredSide = if (offsetX >= 0f) -1 else 1

            if (effectiveFocused || watchState.revealed) {
                if (watchState.revealed) {
                    return
                }
                val side = if (isLookingAway && awaySide == preferredSide) {
                    -preferredSide
                } else {
                    preferredSide
                }
                hoverDirection = side
                lastDodgeAt = now
                triggerLookAwayLocked(
                    forcedSide = side,
                    targetMode = ShieldPasswordWatchMode.POKED,
                )
                return
            }

            cancelIdleAndSettleLocked()
            val side = if (isLookingAway && hoverDirection == preferredSide) {
                -preferredSide
            } else {
                preferredSide
            }
            runIdleDodgeLocked(side = side, now = now, autoSettle = true)
        }
    }

    fun poked(offsetX: Float = 0f) {
        poke(offsetX = offsetX)
    }

    fun triggerLookAway(forcedSide: Int? = null) {
        synchronized(stateLock) {
            triggerLookAwayLocked(
                forcedSide = forcedSide,
                targetMode = ShieldPasswordWatchMode.IDLE,
            )
        }
    }

    private fun triggerLookAwayLocked(
        forcedSide: Int?,
        targetMode: ShieldPasswordWatchMode,
    ) {
        if (!motionEnabled || !effectiveFocused || watchState.revealed) {
            return
        }
        cancelWatchTimersLocked()

        val wasAlreadyAway = mutableState.value.isLookingAway
        dodgeCount += 1

        val nextSide = when {
            forcedSide != null -> if (forcedSide < 0) -1 else 1
            wasAlreadyAway -> if (awaySide == 1) -1 else 1
            else -> if (ShieldFacePose.peek(characterCount = watchState.characterCount).eyeOffsetX >= 0f) {
                -1
            } else {
                1
            }
        }
        awaySide = nextSide
        hoverDirection = nextSide
        lastDodgeAt = nowSecondsProvider()

        val targetPose = ShieldFacePose.dodge(side = nextSide, variantIndex = dodgeCount)
        emitStateLocked(
            pose = targetPose,
            mode = targetMode,
            isPeeking = false,
            isLookingAway = true,
        )

        val token = nextSequenceTokenLocked()
        val timerScope = resolveTimerScopeLocked()
        sequenceJob = timerScope.launch {
            delay(timings.blinkLeadDelayMillis)
            if (!isSequenceTokenValid(token)) {
                return@launch
            }
            if (!performBlink(targetPose) { isSequenceTokenValid(token) }) {
                return@launch
            }
            if (!wasAlreadyAway) {
                delay(timings.blinkPauseDurationMillis)
                if (!isSequenceTokenValid(token)) {
                    return@launch
                }
                if (!performBlink(targetPose) { isSequenceTokenValid(token) }) {
                    return@launch
                }
            }
            synchronized(stateLock) {
                if (sequenceToken == token) {
                    scheduleWanderAwayLocked()
                }
            }
        }
    }

    private fun applyFocusedStateLocked(
        justFocused: Boolean,
        forceRefresh: Boolean,
    ) {
        if (watchState.revealed) {
            cancelWatchTimersLocked()
            previousLength = watchState.characterCount
            previousRevealed = true
            val shyPose = ShieldFacePose.shyRevealed(characterCount = watchState.characterCount)
            emitStateLocked(
                pose = shyPose,
                mode = ShieldPasswordWatchMode.SHY_REVEALED,
                isPeeking = false,
                isLookingAway = true,
            )
            return
        }

        val lengthChanged = watchState.characterCount != previousLength
        val justHidden = previousRevealed && !watchState.revealed
        previousLength = watchState.characterCount
        previousRevealed = false

        if (mutableState.value.isLookingAway && !lengthChanged && !justFocused && !justHidden && !forceRefresh) {
            return
        }

        cancelWatchTimersLocked()
        val timerScope = resolveTimerScopeLocked()

        if (lengthChanged) {
            val bobPose = ShieldFacePose.peek(
                characterCount = watchState.characterCount,
                bobbed = true,
            )
            emitStateLocked(
                pose = bobPose,
                mode = ShieldPasswordWatchMode.PEEKING,
                isPeeking = true,
                isLookingAway = false,
            )
            val token = nextSequenceTokenLocked()
            sequenceJob = timerScope.launch {
                delay(timings.bobReleaseDelayMillis)
                synchronized(stateLock) {
                    if (
                        sequenceToken == token &&
                        effectiveFocused &&
                        mutableState.value.isPeeking &&
                        !watchState.revealed
                    ) {
                        val settledPeek = ShieldFacePose.peek(
                            characterCount = watchState.characterCount,
                            bobbed = false,
                        )
                        emitStateLocked(
                            pose = settledPeek,
                            mode = ShieldPasswordWatchMode.PEEKING,
                            isPeeking = true,
                            isLookingAway = false,
                        )
                    }
                }
            }
        } else {
            val peekPose = ShieldFacePose.peek(
                characterCount = watchState.characterCount,
                bobbed = false,
            )
            emitStateLocked(
                pose = peekPose,
                mode = ShieldPasswordWatchMode.PEEKING,
                isPeeking = true,
                isLookingAway = false,
            )
        }

        val pauseDelayMillis = if (lengthChanged) {
            timings.stopTypingDelayMillis
        } else {
            timings.focusIdleDelayMillis
        }
        val pauseId = nextPauseTokenLocked()
        pauseJob = timerScope.launch {
            delay(pauseDelayMillis)
            synchronized(stateLock) {
                if (pauseToken == pauseId && effectiveFocused && !watchState.revealed) {
                    triggerLookAwayLocked(
                        forcedSide = null,
                        targetMode = ShieldPasswordWatchMode.IDLE,
                    )
                }
            }
        }
    }

    private fun scheduleUnfocusCommitLocked() {
        if (unfocusJob != null) {
            return
        }
        val token = nextUnfocusTokenLocked()
        val timerScope = resolveTimerScopeLocked()
        unfocusJob = timerScope.launch {
            delay(timings.unfocusGraceDelayMillis)
            synchronized(stateLock) {
                if (unfocusToken != token) {
                    return@launch
                }
                unfocusJob = null
                if (watchState.isFocused || !effectiveFocused) {
                    return@launch
                }
                val wasLookingAway = mutableState.value.isLookingAway
                val hadTyped = previousLength > 0
                val wasRevealed = previousRevealed
                val lastCount = previousLength

                effectiveFocused = false
                previousLength = watchState.characterCount
                previousRevealed = watchState.revealed
                cancelWatchTimersLocked()

                if (!wasLookingAway && hadTyped && !wasRevealed) {
                    dodgeCount += 1
                    val away = if (ShieldFacePose.peek(characterCount = lastCount).eyeOffsetX >= 0f) {
                        -1
                    } else {
                        1
                    }
                    val dodgePose = ShieldFacePose.dodge(side = away, variantIndex = dodgeCount)
                    emitStateLocked(
                        pose = dodgePose,
                        mode = ShieldPasswordWatchMode.IDLE,
                        isPeeking = false,
                        isLookingAway = false,
                    )
                    val seqToken = nextSequenceTokenLocked()
                    sequenceJob = timerScope.launch {
                        delay(unfocusDodgeBlinkDelayMillis)
                        if (!isSequenceTokenValid(seqToken)) {
                            return@launch
                        }
                        if (!performBlink(dodgePose) { isSequenceTokenValid(seqToken) }) {
                            return@launch
                        }
                        delay(unfocusDodgeBlinkDelayMillis)
                        synchronized(stateLock) {
                            if (sequenceToken == seqToken && !effectiveFocused && !isHovering) {
                                emitStateLocked(
                                    pose = ShieldFacePose.Neutral,
                                    mode = ShieldPasswordWatchMode.IDLE,
                                    isPeeking = false,
                                    isLookingAway = false,
                                )
                                startIdleIfNeededLocked()
                            }
                        }
                    }
                } else if (!isHovering) {
                    emitStateLocked(
                        pose = ShieldFacePose.Neutral,
                        mode = ShieldPasswordWatchMode.IDLE,
                        isPeeking = false,
                        isLookingAway = false,
                    )
                    startIdleIfNeededLocked()
                } else {
                    emitStateLocked(
                        pose = mutableState.value.pose,
                        mode = ShieldPasswordWatchMode.POKED,
                        isPeeking = false,
                        isLookingAway = false,
                    )
                }
            }
        }
    }

    private fun scheduleWanderAwayLocked() {
        wanderJob?.cancel()
        val token = nextWanderTokenLocked()
        val timerScope = resolveTimerScopeLocked()
        wanderJob = timerScope.launch {
            delay(timings.wanderAwayDelayMillis)
            synchronized(stateLock) {
                if (
                    wanderToken == token &&
                    effectiveFocused &&
                    !watchState.revealed &&
                    mutableState.value.isLookingAway
                ) {
                    val preservedMode = if (mutableState.value.mode == ShieldPasswordWatchMode.POKED) {
                        ShieldPasswordWatchMode.POKED
                    } else {
                        ShieldPasswordWatchMode.IDLE
                    }
                    triggerLookAwayLocked(
                        forcedSide = null,
                        targetMode = preservedMode,
                    )
                }
            }
        }
    }

    private fun runIdleDodgeLocked(
        side: Int,
        now: Double,
        autoSettle: Boolean,
    ) {
        cancelSequenceLocked()
        cancelSettleLocked()
        hoverDirection = side
        lastDodgeAt = now
        dodgeCount += 1

        val dodgePose = ShieldFacePose.dodge(side = side, variantIndex = dodgeCount)
        emitStateLocked(
            pose = dodgePose,
            mode = ShieldPasswordWatchMode.POKED,
            isPeeking = false,
            isLookingAway = true,
        )

        val token = nextSequenceTokenLocked()
        val timerScope = resolveTimerScopeLocked()
        sequenceJob = timerScope.launch {
            delay(unfocusDodgeBlinkDelayMillis)
            if (!isSequenceTokenValid(token)) {
                return@launch
            }
            if (!performBlink(dodgePose) { isSequenceTokenValid(token) }) {
                return@launch
            }
            if (autoSettle) {
                synchronized(stateLock) {
                    if (sequenceToken == token) {
                        scheduleSettleToNeutralLocked(delayMillis = timings.tapSettleDelayMillis)
                    }
                }
            }
        }
    }

    private fun scheduleSettleToNeutralLocked(delayMillis: Long) {
        cancelSettleLocked()
        val token = nextSettleTokenLocked()
        val timerScope = resolveTimerScopeLocked()
        settleJob = timerScope.launch {
            delay(delayMillis)
            val shouldContinue = synchronized(stateLock) {
                if (settleToken != token || isHovering || effectiveFocused || !motionEnabled) {
                    false
                } else {
                    emitStateLocked(
                        pose = ShieldFacePose.Neutral,
                        mode = ShieldPasswordWatchMode.IDLE,
                        isPeeking = false,
                        isLookingAway = false,
                    )
                    true
                }
            }
            if (!shouldContinue) {
                return@launch
            }
            delay(settleNeutralBlinkDelayMillis)
            val readyForBlink = synchronized(stateLock) {
                settleToken == token && !isHovering && !effectiveFocused && motionEnabled
            }
            if (!readyForBlink) {
                return@launch
            }
            if (!performBlink(ShieldFacePose.Neutral) { isSettleTokenValid(token) }) {
                return@launch
            }
            synchronized(stateLock) {
                if (settleToken == token) {
                    startIdleIfNeededLocked()
                }
            }
        }
    }

    private fun startIdleIfNeededLocked() {
        if (
            !motionEnabled ||
            !idleEnabled ||
            effectiveFocused ||
            isHovering ||
            idleJob != null ||
            completedIdleCycles >= maxIdleCycles
        ) {
            return
        }
        val token = nextIdleTokenLocked()
        val timerScope = resolveTimerScopeLocked()
        idleJob = timerScope.launch {
            try {
                while (true) {
                    val delayMillis = synchronized(stateLock) {
                        if (idleToken != token || completedIdleCycles >= maxIdleCycles) {
                            null
                        } else {
                            idleCycleDelaysMillis[idleStepIndex % idleCycleDelaysMillis.size]
                        }
                    } ?: return@launch

                    delay(delayMillis)

                    val step = synchronized(stateLock) {
                        if (
                            idleToken != token ||
                            effectiveFocused ||
                            isHovering ||
                            !motionEnabled ||
                            completedIdleCycles >= maxIdleCycles
                        ) {
                            null
                        } else {
                            val currentStep = idleStepIndex % 3
                            idleStepIndex += 1
                            completedIdleCycles += 1
                            currentStep
                        }
                    } ?: return@launch

                    val completed = when (step) {
                        0 -> performIdleGlance(leftFirst = true, token = token)
                        1 -> performIdleGlance(leftFirst = false, token = token)
                        else -> performBlink(ShieldFacePose.Neutral) { isIdleTokenValid(token) }
                    }
                    if (!completed) {
                        return@launch
                    }
                }
            } finally {
                synchronized(stateLock) {
                    if (idleToken == token) {
                        idleJob = null
                    }
                }
            }
        }
    }

    private suspend fun performIdleGlance(
        leftFirst: Boolean,
        token: Long,
    ): Boolean {
        val firstPose = if (leftFirst) driverIdleLeftFirstPoseA else driverIdleRightFirstPoseA
        val secondPose = if (leftFirst) driverIdleLeftFirstPoseB else driverIdleRightFirstPoseB

        if (!applyIdlePose(firstPose, token)) {
            return false
        }
        delay(idleGlanceFirstHoldMillis)

        if (!applyIdlePose(secondPose, token)) {
            return false
        }
        delay(idleGlanceSecondHoldMillis)

        if (!applyIdlePose(ShieldFacePose.Neutral, token)) {
            return false
        }
        delay(idleGlanceNeutralHoldMillis)

        return performBlink(ShieldFacePose.Neutral) { isIdleTokenValid(token) }
    }

    private fun applyIdlePose(targetPose: ShieldFacePose, token: Long): Boolean {
        return synchronized(stateLock) {
            if (idleToken != token || effectiveFocused || isHovering || !motionEnabled) {
                false
            } else {
                mutableState.value = mutableState.value.copy(pose = targetPose)
                true
            }
        }
    }

    private suspend fun performBlink(
        basePose: ShieldFacePose,
        isValidLocked: () -> Boolean,
    ): Boolean {
        val closedApplied = synchronized(stateLock) {
            if (!isValidLocked()) {
                false
            } else {
                mutableState.value = mutableState.value.copy(
                    pose = basePose.withEyesClosed(closed = true),
                )
                true
            }
        }
        if (!closedApplied) {
            return false
        }
        delay(timings.blinkCloseDurationMillis)

        val openedApplied = synchronized(stateLock) {
            if (!isValidLocked()) {
                false
            } else {
                mutableState.value = mutableState.value.copy(
                    pose = basePose.withEyesClosed(closed = false),
                )
                true
            }
        }
        if (!openedApplied) {
            return false
        }
        delay(timings.blinkOpenDurationMillis)

        return synchronized(stateLock) { isValidLocked() }
    }

    private fun isSequenceTokenValid(token: Long): Boolean {
        return synchronized(stateLock) { sequenceToken == token }
    }

    private fun isSettleTokenValid(token: Long): Boolean {
        return synchronized(stateLock) {
            settleToken == token && !isHovering && !effectiveFocused && motionEnabled
        }
    }

    private fun isIdleTokenValid(token: Long): Boolean {
        return synchronized(stateLock) {
            idleToken == token && !isHovering && !effectiveFocused && motionEnabled
        }
    }

    private fun emitStateLocked(
        pose: ShieldFacePose,
        mode: ShieldPasswordWatchMode,
        isPeeking: Boolean,
        isLookingAway: Boolean,
    ) {
        mutableState.value = ShieldWatchSnapshot(
            pose = pose,
            mode = mode,
            isPeeking = isPeeking,
            isLookingAway = isLookingAway,
        )
    }

    private fun resolveTimerScopeLocked(): CoroutineScope {
        val externalScope = scope
        if (externalScope != null) {
            return externalScope
        }
        val existingOwned = ownedScope
        if (existingOwned != null) {
            return existingOwned
        }
        val created = CoroutineScope(SupervisorJob() + Dispatchers.Default)
        ownedScope = created
        return created
    }

    private fun nextIdleTokenLocked(): Long {
        idleToken += 1L
        return idleToken
    }

    private fun nextPauseTokenLocked(): Long {
        pauseToken += 1L
        return pauseToken
    }

    private fun nextWanderTokenLocked(): Long {
        wanderToken += 1L
        return wanderToken
    }

    private fun nextUnfocusTokenLocked(): Long {
        unfocusToken += 1L
        return unfocusToken
    }

    private fun nextSequenceTokenLocked(): Long {
        sequenceToken += 1L
        return sequenceToken
    }

    private fun nextSettleTokenLocked(): Long {
        settleToken += 1L
        return settleToken
    }

    private fun cancelSequenceLocked() {
        sequenceToken += 1L
        sequenceJob?.cancel()
        sequenceJob = null
    }

    private fun cancelSettleLocked() {
        settleToken += 1L
        settleJob?.cancel()
        settleJob = null
    }

    private fun cancelUnfocusLocked() {
        unfocusToken += 1L
        unfocusJob?.cancel()
        unfocusJob = null
    }

    private fun cancelWatchTimersLocked() {
        pauseToken += 1L
        pauseJob?.cancel()
        pauseJob = null
        wanderToken += 1L
        wanderJob?.cancel()
        wanderJob = null
        cancelSequenceLocked()
    }

    private fun cancelIdleAndSettleLocked() {
        idleToken += 1L
        idleJob?.cancel()
        idleJob = null
        cancelSettleLocked()
    }

    private fun cancelAllTasksLocked() {
        cancelWatchTimersLocked()
        cancelIdleAndSettleLocked()
        cancelUnfocusLocked()
    }
}

@Composable
fun rememberShieldWatchDriver(
    timings: ShieldAnimationTimings = ShieldAnimationTimings.Standard,
): ShieldWatchDriver {
    val scope = rememberCoroutineScope()
    val reduceMotion = LocalReduceMotion.current
    val driver = remember(scope, timings) {
        ShieldWatchDriver(
            scope = scope,
            timings = timings,
            reduceMotion = reduceMotion,
        )
    }

    LaunchedEffect(driver, reduceMotion) {
        driver.setReduceMotion(reduceMotion)
    }

    DisposableEffect(driver) {
        onDispose {
            driver.stop()
        }
    }

    return driver
}

@Composable
fun rememberIntroShieldIdlePose(
    animated: Boolean,
    restartTrigger: Int = 0,
): ShieldFacePose {
    val reduceMotion = LocalReduceMotion.current
    val isInspection = LocalInspectionMode.current
    val lifecycleState by LocalLifecycleOwner.current.lifecycle.currentStateAsState()
    val shouldAnimate = animated &&
        !reduceMotion &&
        !isInspection &&
        lifecycleState.isAtLeast(Lifecycle.State.RESUMED)

    var idlePose by remember { mutableStateOf(ShieldFacePose.Neutral) }

    LaunchedEffect(shouldAnimate, restartTrigger) {
        idlePose = ShieldFacePose.Neutral
        if (!shouldAnimate) {
            return@LaunchedEffect
        }
        repeat(introIdleCycleCount) {
            delay(1200L)
            idlePose = introGlancePose1
            delay(850L)
            idlePose = introGlancePose2
            delay(950L)
            idlePose = ShieldFacePose.Neutral
            delay(500L)
            idlePose = neutralEyesClosedPose
            delay(introBlinkHoldMillis)
            idlePose = ShieldFacePose.Neutral

            delay(1800L)
            idlePose = introGlancePose3
            delay(750L)
            idlePose = introGlancePose4
            delay(850L)
            idlePose = ShieldFacePose.Neutral
            delay(400L)
            idlePose = neutralEyesClosedPose
            delay(introBlinkHoldMillis)
            idlePose = ShieldFacePose.Neutral

            delay(2200L)
            idlePose = neutralEyesClosedPose
            delay(introBlinkHoldMillis)
            idlePose = ShieldFacePose.Neutral
        }
    }

    return if (shouldAnimate) idlePose else ShieldFacePose.Neutral
}

private class RenderedShieldPoseCache(initialPose: ShieldFacePose) {
    private var cachedPose: ShieldFacePose = initialPose

    fun resolve(
        eyeOffsetX: Float,
        eyeOffsetY: Float,
        eyeScaleX: Float,
        eyeScaleY: Float,
        smileOffsetX: Float,
        smileOffsetY: Float,
        smileScaleX: Float,
        smileScaleY: Float,
        smileCurve: Float,
        bodyTiltDegrees: Float,
        bodyOffsetX: Float,
        bodyOffsetY: Float,
        targetPose: ShieldFacePose,
    ): ShieldFacePose {
        val current = cachedPose
        if (
            matchesPose(
                pose = current,
                eyeOffsetX = eyeOffsetX,
                eyeOffsetY = eyeOffsetY,
                eyeScaleX = eyeScaleX,
                eyeScaleY = eyeScaleY,
                smileOffsetX = smileOffsetX,
                smileOffsetY = smileOffsetY,
                smileScaleX = smileScaleX,
                smileScaleY = smileScaleY,
                smileCurve = smileCurve,
                bodyTiltDegrees = bodyTiltDegrees,
                bodyOffsetX = bodyOffsetX,
                bodyOffsetY = bodyOffsetY,
            )
        ) {
            return current
        }
        if (
            matchesPose(
                pose = targetPose,
                eyeOffsetX = eyeOffsetX,
                eyeOffsetY = eyeOffsetY,
                eyeScaleX = eyeScaleX,
                eyeScaleY = eyeScaleY,
                smileOffsetX = smileOffsetX,
                smileOffsetY = smileOffsetY,
                smileScaleX = smileScaleX,
                smileScaleY = smileScaleY,
                smileCurve = smileCurve,
                bodyTiltDegrees = bodyTiltDegrees,
                bodyOffsetX = bodyOffsetX,
                bodyOffsetY = bodyOffsetY,
            )
        ) {
            cachedPose = targetPose
            return targetPose
        }
        val next = ShieldFacePose(
            eyeOffsetX = eyeOffsetX,
            eyeOffsetY = eyeOffsetY,
            eyeScaleX = eyeScaleX,
            eyeScaleY = eyeScaleY,
            smileOffsetX = smileOffsetX,
            smileOffsetY = smileOffsetY,
            smileScaleX = smileScaleX,
            smileScaleY = smileScaleY,
            smileCurve = smileCurve,
            bodyTiltDegrees = bodyTiltDegrees,
            bodyOffsetX = bodyOffsetX,
            bodyOffsetY = bodyOffsetY,
        )
        cachedPose = next
        return next
    }

    private fun matchesPose(
        pose: ShieldFacePose,
        eyeOffsetX: Float,
        eyeOffsetY: Float,
        eyeScaleX: Float,
        eyeScaleY: Float,
        smileOffsetX: Float,
        smileOffsetY: Float,
        smileScaleX: Float,
        smileScaleY: Float,
        smileCurve: Float,
        bodyTiltDegrees: Float,
        bodyOffsetX: Float,
        bodyOffsetY: Float,
    ): Boolean {
        return pose.eyeOffsetX == eyeOffsetX &&
            pose.eyeOffsetY == eyeOffsetY &&
            pose.eyeScaleX == eyeScaleX &&
            pose.eyeScaleY == eyeScaleY &&
            pose.smileOffsetX == smileOffsetX &&
            pose.smileOffsetY == smileOffsetY &&
            pose.smileScaleX == smileScaleX &&
            pose.smileScaleY == smileScaleY &&
            pose.smileCurve == smileCurve &&
            pose.bodyTiltDegrees == bodyTiltDegrees &&
            pose.bodyOffsetX == bodyOffsetX &&
            pose.bodyOffsetY == bodyOffsetY
    }
}

@Composable
fun AnimatedKeBenVectorMark(
    pose: ShieldFacePose,
    modifier: Modifier = Modifier,
    size: Dp = 72.dp,
    color: Color = KeBenTheme.colors.mark,
    strokeScale: Float = defaultVectorStrokeScale,
) {
    val reduceMotion = LocalReduceMotion.current
    val isInspection = LocalInspectionMode.current
    val isStatic = reduceMotion || isInspection

    val pathCache = remember { ShieldMarkPathCache() }
    val poseCache = remember { RenderedShieldPoseCache(pose) }
    val eyeOffsetX = remember { Animatable(pose.eyeOffsetX) }
    val eyeOffsetY = remember { Animatable(pose.eyeOffsetY) }
    val eyeScaleX = remember { Animatable(pose.eyeScaleX) }
    val eyeScaleY = remember { Animatable(pose.eyeScaleY) }
    val smileOffsetX = remember { Animatable(pose.smileOffsetX) }
    val smileOffsetY = remember { Animatable(pose.smileOffsetY) }
    val smileScaleX = remember { Animatable(pose.smileScaleX) }
    val smileScaleY = remember { Animatable(pose.smileScaleY) }
    val smileCurve = remember { Animatable(pose.smileCurve) }
    val bodyTiltDegrees = remember { Animatable(pose.bodyTiltDegrees) }
    val bodyOffsetX = remember { Animatable(pose.bodyOffsetX) }
    val bodyOffsetY = remember { Animatable(pose.bodyOffsetY) }

    LaunchedEffect(pose, isStatic) {
        if (isStatic) {
            eyeOffsetX.snapTo(pose.eyeOffsetX)
            eyeOffsetY.snapTo(pose.eyeOffsetY)
            eyeScaleX.snapTo(pose.eyeScaleX)
            eyeScaleY.snapTo(pose.eyeScaleY)
            smileOffsetX.snapTo(pose.smileOffsetX)
            smileOffsetY.snapTo(pose.smileOffsetY)
            smileScaleX.snapTo(pose.smileScaleX)
            smileScaleY.snapTo(pose.smileScaleY)
            smileCurve.snapTo(pose.smileCurve)
            bodyTiltDegrees.snapTo(pose.bodyTiltDegrees)
            bodyOffsetX.snapTo(pose.bodyOffsetX)
            bodyOffsetY.snapTo(pose.bodyOffsetY)
            return@LaunchedEffect
        }

        val eyeScaleSpec = when {
            pose.eyeScaleY < eyeScaleY.value - eyeBlinkDeltaThreshold -> blinkCloseSpec
            pose.eyeScaleY > eyeScaleY.value + eyeBlinkDeltaThreshold -> blinkOpenSpec
            else -> poseSpringSpec
        }

        coroutineScope {
            if (eyeOffsetX.value != pose.eyeOffsetX) {
                launch { eyeOffsetX.animateTo(pose.eyeOffsetX, poseSpringSpec) }
            }
            if (eyeOffsetY.value != pose.eyeOffsetY) {
                launch { eyeOffsetY.animateTo(pose.eyeOffsetY, poseSpringSpec) }
            }
            if (eyeScaleX.value != pose.eyeScaleX) {
                launch { eyeScaleX.animateTo(pose.eyeScaleX, eyeScaleSpec) }
            }
            if (eyeScaleY.value != pose.eyeScaleY) {
                launch { eyeScaleY.animateTo(pose.eyeScaleY, eyeScaleSpec) }
            }
            if (smileOffsetX.value != pose.smileOffsetX) {
                launch { smileOffsetX.animateTo(pose.smileOffsetX, poseSpringSpec) }
            }
            if (smileOffsetY.value != pose.smileOffsetY) {
                launch { smileOffsetY.animateTo(pose.smileOffsetY, poseSpringSpec) }
            }
            if (smileScaleX.value != pose.smileScaleX) {
                launch { smileScaleX.animateTo(pose.smileScaleX, poseSpringSpec) }
            }
            if (smileScaleY.value != pose.smileScaleY) {
                launch { smileScaleY.animateTo(pose.smileScaleY, poseSpringSpec) }
            }
            if (smileCurve.value != pose.smileCurve) {
                launch { smileCurve.animateTo(pose.smileCurve, poseSpringSpec) }
            }
            if (bodyTiltDegrees.value != pose.bodyTiltDegrees) {
                launch { bodyTiltDegrees.animateTo(pose.bodyTiltDegrees, poseSpringSpec) }
            }
            if (bodyOffsetX.value != pose.bodyOffsetX) {
                launch { bodyOffsetX.animateTo(pose.bodyOffsetX, poseSpringSpec) }
            }
            if (bodyOffsetY.value != pose.bodyOffsetY) {
                launch { bodyOffsetY.animateTo(pose.bodyOffsetY, poseSpringSpec) }
            }
        }
    }

    Canvas(
        modifier = modifier
            .size(size)
            .semantics { hideFromAccessibility() },
    ) {
        val renderedPose = if (isStatic) {
            pose
        } else {
            poseCache.resolve(
                eyeOffsetX = eyeOffsetX.value,
                eyeOffsetY = eyeOffsetY.value,
                eyeScaleX = eyeScaleX.value,
                eyeScaleY = eyeScaleY.value,
                smileOffsetX = smileOffsetX.value,
                smileOffsetY = smileOffsetY.value,
                smileScaleX = smileScaleX.value,
                smileScaleY = smileScaleY.value,
                smileCurve = smileCurve.value,
                bodyTiltDegrees = bodyTiltDegrees.value,
                bodyOffsetX = bodyOffsetX.value,
                bodyOffsetY = bodyOffsetY.value,
                targetPose = pose,
            )
        }
        drawKeBenShieldMark(
            pose = renderedPose,
            color = color,
            strokeScale = strokeScale,
            cache = pathCache,
        )
    }
}
