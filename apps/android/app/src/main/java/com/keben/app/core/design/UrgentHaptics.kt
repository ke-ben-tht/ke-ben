package com.keben.app.core.design

import android.content.Context
import android.os.Build
import android.os.VibrationAttributes
import android.os.VibrationEffect
import android.os.Vibrator
import android.os.VibratorManager
import android.view.HapticFeedbackConstants
import android.view.View
import androidx.annotation.RequiresApi

class UrgentHaptics(context: Context) {
    private val appContext: Context = context.applicationContext ?: context
    private val vibratorLock = Any()
    private var cachedVibrator: Vibrator? = null
    private var vibratorResolved: Boolean = false

    fun prepare(silentMode: Boolean) {
        if (silentMode) {
            stop()
            return
        }
        resolveVibrator()
    }

    fun playThreePulseConfirmation(silentMode: Boolean) {
        if (silentMode) {
            stop()
            return
        }
        val activeVibrator = resolveVibrator() ?: return
        if (!activeVibrator.hasVibrator()) {
            return
        }
        val effect = buildThreePulseEffect(activeVibrator)
        runCatching {
            vibrateEffect(activeVibrator, effect)
        }
    }

    fun stop() {
        val activeVibrator = synchronized(vibratorLock) {
            cachedVibrator
        } ?: return
        runCatching {
            activeVibrator.cancel()
        }
    }

    private fun resolveVibrator(): Vibrator? {
        synchronized(vibratorLock) {
            if (vibratorResolved) {
                return cachedVibrator
            }
            vibratorResolved = true
            cachedVibrator = runCatching {
                if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
                    appContext.getSystemService(VibratorManager::class.java)?.defaultVibrator
                } else {
                    @Suppress("DEPRECATION")
                    appContext.getSystemService(Context.VIBRATOR_SERVICE) as? Vibrator
                }
            }.getOrNull()
            return cachedVibrator
        }
    }

    private fun buildThreePulseEffect(vibrator: Vibrator): VibrationEffect {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) {
            val primitiveEffect = runCatching {
                if (vibrator.areAllPrimitivesSupported(VibrationEffect.Composition.PRIMITIVE_CLICK)) {
                    buildPrimitiveCompositionEffect(vibrator)
                } else {
                    null
                }
            }.getOrNull()
            if (primitiveEffect != null) {
                return primitiveEffect
            }
        }
        return VibrationEffect.createWaveform(
            fallbackWaveformTimingsMs,
            fallbackWaveformAmplitudes,
            noRepeat,
        )
    }

    @RequiresApi(Build.VERSION_CODES.R)
    private fun buildPrimitiveCompositionEffect(vibrator: Vibrator): VibrationEffect {
        val clickDurationMs = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
            vibrator.getPrimitiveDurations(VibrationEffect.Composition.PRIMITIVE_CLICK)
                .firstOrNull()
                ?.coerceAtLeast(0)
                ?: 0
        } else {
            0
        }
        val interPulseGapMs = (pulseOnsetIntervalMs - clickDurationMs).coerceAtLeast(0)
        return VibrationEffect.startComposition()
            .addPrimitive(VibrationEffect.Composition.PRIMITIVE_CLICK, pulseIntensity, 0)
            .addPrimitive(VibrationEffect.Composition.PRIMITIVE_CLICK, pulseIntensity, interPulseGapMs)
            .addPrimitive(VibrationEffect.Composition.PRIMITIVE_CLICK, pulseIntensity, interPulseGapMs)
            .compose()
    }

    private fun vibrateEffect(vibrator: Vibrator, effect: VibrationEffect) {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
            val attributes = VibrationAttributes.createForUsage(VibrationAttributes.USAGE_TOUCH)
            vibrator.vibrate(effect, attributes)
        } else {
            vibrator.vibrate(effect)
        }
    }

    private companion object {
        private const val pulseOnsetIntervalMs: Int = 140
        private const val pulseIntensity: Float = 0.95f
        private const val noRepeat: Int = -1
        private val fallbackWaveformTimingsMs: LongArray = longArrayOf(0L, 35L, 105L, 35L, 105L, 35L)
        private val fallbackWaveformAmplitudes: IntArray = intArrayOf(0, 242, 0, 242, 0, 242)
    }
}

object AppHaptics {
    fun success(view: View) {
        val feedbackConstant = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) {
            HapticFeedbackConstants.CONFIRM
        } else {
            HapticFeedbackConstants.CONTEXT_CLICK
        }
        view.performHapticFeedback(feedbackConstant)
    }

    fun error(view: View) {
        val feedbackConstant = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) {
            HapticFeedbackConstants.REJECT
        } else {
            HapticFeedbackConstants.LONG_PRESS
        }
        view.performHapticFeedback(feedbackConstant)
    }

    fun warning(view: View) {
        val feedbackConstant = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) {
            HapticFeedbackConstants.REJECT
        } else {
            HapticFeedbackConstants.LONG_PRESS
        }
        view.performHapticFeedback(feedbackConstant)
    }

    fun selection(view: View) {
        val feedbackConstant = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.UPSIDE_DOWN_CAKE) {
            HapticFeedbackConstants.SEGMENT_TICK
        } else {
            HapticFeedbackConstants.CLOCK_TICK
        }
        view.performHapticFeedback(feedbackConstant)
    }

    fun lightImpact(view: View) {
        val feedbackConstant = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O_MR1) {
            HapticFeedbackConstants.TEXT_HANDLE_MOVE
        } else {
            HapticFeedbackConstants.CLOCK_TICK
        }
        view.performHapticFeedback(feedbackConstant)
    }

    fun mediumImpact(view: View) {
        view.performHapticFeedback(HapticFeedbackConstants.KEYBOARD_TAP)
    }
}
