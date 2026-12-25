package com.keben.app.core.design

import android.graphics.Bitmap
import android.graphics.BitmapShader
import android.graphics.Color as AndroidColor
import android.graphics.RuntimeShader
import android.graphics.Shader
import android.os.Build
import androidx.annotation.RequiresApi
import androidx.compose.foundation.layout.Box
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawWithCache
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ShaderBrush
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalInspectionMode
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.hideFromAccessibility
import androidx.compose.ui.unit.IntSize
import androidx.core.graphics.createBitmap
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.repeatOnLifecycle
import kotlin.coroutines.coroutineContext
import kotlin.math.ceil
import kotlin.math.floor
import kotlin.math.max
import kotlin.math.min
import kotlin.math.pow
import kotlin.math.roundToInt
import kotlin.math.sin
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.isActive
import kotlinx.coroutines.withTimeoutOrNull

private const val pulseThrottleNanos = 80_000_000L
private const val introDurationSeconds = 1.7f
private const val idleCoastDurationSeconds = 2.0f
private const val touchDecayDurationSeconds = 0.7f
private const val minFrameDeltaSeconds = 0.001f
private const val maxFrameDeltaSeconds = 0.08f
private const val initialFrameDeltaSeconds = 1f / 60f
private const val timeSpeedMultiplier = 0.45f
private const val activeTouchThreshold = 0.001f
private const val nanosPerSecond = 1_000_000_000.0
private const val activeMinFrameIntervalNanos = 16_000_000L
private const val idleCoastMinFrameIntervalNanos = 32_500_000L
private const val rampLutWidth = 64
private const val compactWidthThresholdDp = 500f
private const val compactCellHeightDp = 17f
private const val regularCellHeightDp = 20f
private const val glyphDensity = 0.68f
private const val glyphDepthOfField = 0.55f
private const val shaderDegradationCooldownNanos = 30_000_000_000L

private val lightFallbackGradientColors = listOf(
    Color(red = 0.24f, green = 0.56f, blue = 0.88f, alpha = 0.26f),
    Color(red = 0.62f, green = 0.82f, blue = 0.96f, alpha = 0.20f),
    Color.Transparent,
)

private val lightHighContrastFallbackGradientColors = listOf(
    Color(red = 0.24f, green = 0.56f, blue = 0.88f, alpha = 0.16f),
    Color(red = 0.62f, green = 0.82f, blue = 0.96f, alpha = 0.12f),
    Color.Transparent,
)

private val darkFallbackGradientColors = listOf(
    Color(red = 0.18f, green = 0.48f, blue = 0.84f, alpha = 0.48f),
    Color(red = 0.08f, green = 0.18f, blue = 0.42f, alpha = 0.36f),
    Color.Transparent,
)

private val darkHighContrastFallbackGradientColors = listOf(
    Color(red = 0.18f, green = 0.48f, blue = 0.84f, alpha = 0.34f),
    Color(red = 0.08f, green = 0.18f, blue = 0.42f, alpha = 0.24f),
    Color.Transparent,
)

private data class OklabStop(
    val lightness: Float,
    val greenRed: Float,
    val blueYellow: Float,
    val luma: Float,
)

private val lightOklabRamp = arrayOf(
    OklabStop(0.463146f, -0.015378f, -0.232683f, 0.262866f),
    OklabStop(0.979608f, 0.000559f, -0.009532f, 0.972863f),
    OklabStop(0.860185f, -0.036043f, -0.066841f, 0.815581f),
    OklabStop(0.753513f, -0.084300f, -0.110505f, 0.646996f),
)

private val darkOklabRamp = arrayOf(
    OklabStop(0.253141f, -0.006603f, -0.105369f, 0.108682f),
    OklabStop(0.403894f, -0.016117f, -0.179909f, 0.228582f),
    OklabStop(0.513065f, -0.028124f, -0.196267f, 0.342802f),
    OklabStop(0.753513f, -0.084300f, -0.110505f, 0.646996f),
)

private val binaryHorizonAgslSource = """
    uniform shader rampLut;
    uniform float4 viewportMetrics;
    uniform float4 gridLayout;
    uniform float4 cellMetrics;
    uniform float4 skyMetrics;
    uniform float4 renderStyle;
    uniform float4 canvasColor;
    uniform float4 gridBounds;
    uniform float4 horizonAnimation;
    uniform float4 interactionAnimation;
    uniform float2 touchInfo;

    float hash12(float2 point) {
        float3 seed = fract(float3(point.x, point.y, point.x) * 0.1031);
        seed += float3(dot(seed, seed.yzx + float3(33.33)));
        return fract((seed.x + seed.y) * seed.z);
    }

    float2 hash22(float2 point) {
        float3 seed = fract(float3(point.x, point.y, point.x) * float3(0.1031, 0.103, 0.0973));
        seed += float3(dot(seed, seed.yzx + float3(33.33)));
        return fract((seed.xx + seed.yz) * seed.zy) * 2.0 - float2(1.0);
    }

    float valueNoise(float2 point) {
        float2 cell = floor(point);
        float2 fracPart = point - cell;
        float2 quinticWeight = fracPart * fracPart * fracPart
            * (fracPart * (fracPart * 6.0 - float2(15.0)) + float2(10.0));
        float corner00 = dot(hash22(cell), fracPart);
        float corner10 = dot(hash22(cell + float2(1.0, 0.0)), fracPart - float2(1.0, 0.0));
        float corner01 = dot(hash22(cell + float2(0.0, 1.0)), fracPart - float2(0.0, 1.0));
        float corner11 = dot(hash22(cell + float2(1.0, 1.0)), fracPart - float2(1.0, 1.0));
        return 0.5 + 0.5 * mix(
            mix(corner00, corner10, quinticWeight.x),
            mix(corner01, corner11, quinticWeight.x),
            quinticWeight.y
        );
    }

    float lengthSquared(float2 vector) {
        return dot(vector, vector);
    }

    float fastApproxSqrtSpread(float spreadSq) {
        float guess = 0.18 + 0.82 * spreadSq;
        return 0.5 * (guess + spreadSq / guess);
    }

    float4 sampleRampLut(float param) {
        float clampedParam = clamp(param, 0.0, 1.0);
        float3 rgb = float3(rampLut.eval(float2(clampedParam * 63.0 + 0.5, 0.5)).rgb);
        float alpha = smoothstep(0.0, 0.38, clampedParam);
        return float4(rgb, alpha);
    }

    float2 sampleRampLuma(float param) {
        float clampedParam = clamp(param, 0.0, 1.0);
        float luma = float(rampLut.eval(float2(clampedParam * 63.0 + 0.5, 0.5)).a);
        return float2(luma, smoothstep(0.0, 0.38, clampedParam));
    }

    float2 sampleMixedRampLuma(float2 rampParams, float blendSky) {
        if (blendSky <= 0.0001) {
            return sampleRampLuma(rampParams.x);
        }
        if (blendSky >= 0.9999) {
            return sampleRampLuma(rampParams.y);
        }
        return mix(
            sampleRampLuma(rampParams.x),
            sampleRampLuma(rampParams.y),
            blendSky
        );
    }

    float3 evaluateCellField(
        float2 cellUv,
        float aspect,
        float inverseSpan,
        float2 inverseSkyScale,
        float2 sun,
        float archBase,
        float intro,
        bool isLight
    ) {
        float2 centered = (cellUv - float2(0.5)) * float2(aspect, 1.0);
        float normalizedX = centered.x * inverseSpan;
        float arch = archBase - 0.20 * normalizedX * normalizedX;
        float edge = centered.y - arch;
        if (edge <= -0.135) {
            return float3(0.0);
        }

        float rim = 0.38 * smoothstep(-0.135, 0.42, edge);
        float spreadSq = lengthSquared((centered - sun) * inverseSkyScale);
        float sky;
        if (spreadSq <= 0.04) {
            sky = 0.55;
        } else if (spreadSq >= 0.9025) {
            sky = 1.0;
        } else {
            sky = mix(0.55, 1.0, smoothstep(0.2, 0.95, fastApproxSqrtSpread(spreadSq)));
        }
        float blendSky = smoothstep(0.18, 0.62, edge);
        float order = clamp(edge * 1.3, 0.0, 1.0);

        float reveal = intro >= 0.999 ? 1.0 : clamp((intro * 1.45 - order) * 2.222222, 0.0, 1.0);
        reveal = reveal * reveal * (3.0 - 2.0 * reveal);

        float2 rampParams = clamp(
            float2(rim, sky) * mix(0.7, 1.0, reveal),
            float2(0.0),
            float2(1.0)
        );
        float2 mixedLuma = sampleMixedRampLuma(rampParams, blendSky);
        float cellAlpha = clamp(mixedLuma.y * reveal, 0.0, 1.0);
        float visibleLuma = isLight
            ? (mixedLuma.x * cellAlpha + (1.0 - cellAlpha))
            : (mixedLuma.x * cellAlpha);

        float cellValue = isLight ? clamp((1.0 - visibleLuma) * 1.5, 0.0, 1.0) : visibleLuma;
        return float3(cellValue, cellAlpha, reveal);
    }

    float sdDigitZero(float2 glyphCoord) {
        float2 boxDelta = abs(glyphCoord) - float2(0.056, 0.132);
        float outer = length(max(boxDelta, float2(0.0)))
            + min(max(boxDelta.x, boxDelta.y), 0.0)
            - 0.100;
        return abs(outer) - 0.024;
    }

    float sdDigitOne(float2 glyphCoord) {
        float2 stemDelta = float2(glyphCoord.x - 0.015, max(abs(glyphCoord.y) - 0.238, 0.0));
        float stemSq = lengthSquared(stemDelta);
        float2 footDelta = float2(max(abs(glyphCoord.x - 0.011) - 0.095, 0.0), glyphCoord.y - 0.238);
        float footSq = lengthSquared(footDelta);
        float2 toBeak = glyphCoord - float2(0.015, -0.238);
        float2 beakSeg = float2(-0.107, 0.103);
        float beakProj = clamp(dot(toBeak, beakSeg) * 45.335026, 0.0, 1.0);
        float beakSq = lengthSquared(toBeak - beakSeg * beakProj);
        return sqrt(min(stemSq, min(beakSq, footSq))) - 0.024;
    }

    float evaluateDigitCoverage(
        float2 local,
        bool isOne,
        float antiAlias,
        float focus,
        float glow
    ) {
        float2 glyphPos = float2(local.x * 0.60, local.y);
        float dist = isOne ? sdDigitOne(glyphPos) : sdDigitZero(glyphPos);
        float safeAntiAlias = max(antiAlias, 0.0001);
        float sharpCore = 1.0 - smoothstep(-safeAntiAlias, safeAntiAlias, dist);
        float2 absLocal = abs(local);
        float edgeFade = (1.0 - smoothstep(0.34, 0.50, absLocal.x))
            * (1.0 - smoothstep(0.38, 0.50, absLocal.y));

        float core = sharpCore;
        if (focus > 0.001) {
            float sigma = mix(0.032, 0.108, focus);
            float centerDist = max(dist + 0.024, 0.0);
            float normDist = centerDist / sigma;
            float bokeh = exp2(-0.7213475 * normDist * normDist);
            float softDigit = bokeh * mix(1.0, 0.72, focus) * edgeFade;
            float focusWeight = smoothstep(0.0, 0.45, focus);
            core = mix(sharpCore, softDigit, focusWeight);
        }

        float glyphGlow = 0.0;
        if (edgeFade > 0.001 && glow > 0.001) {
            float glyphGlowDecay = mix(21.640426, 12.262908, focus);
            glyphGlow = exp2(-max(dist, 0.0) * glyphGlowDecay) * edgeFade * glow * 0.38;
        }
        return clamp(core + glyphGlow, 0.0, 1.0);
    }

    float4 evaluateCellGlyph(
        float2 coord,
        float2 cell,
        float4 pixelColor,
        bool isLight
    ) {
        float glyphOpacity = renderStyle.z;
        float cellDensity = renderStyle.w;
        if (glyphOpacity <= 0.001 || cellDensity <= 0.001) {
            return float4(0.0);
        }

        float pick = hash12(cell);
        if (pick > cellDensity * 1.15) {
            return float4(0.0);
        }

        float aspect = viewportMetrics.z;
        float2 cellCenterPos = (cell + float2(0.5)) * cellMetrics.xy + gridLayout.xy;
        float2 cellUv = clamp(
            float2(cellCenterPos.x * viewportMetrics.x, 1.0 - cellCenterPos.y * viewportMetrics.y),
            float2(0.0),
            float2(1.0)
        );

        float3 cellSample = evaluateCellField(
            cellUv,
            aspect,
            viewportMetrics.w,
            skyMetrics.xy,
            float2(interactionAnimation.x, skyMetrics.z),
            horizonAnimation.z,
            horizonAnimation.w,
            isLight
        );
        if (cellSample.y <= 0.004 || cellSample.x <= 0.03) {
            return float4(0.0);
        }

        float cellValue = cellSample.x;
        float level = hash12(cell * 1.73 + float2(4.1));
        float cellSqrt = sqrt(max(cellValue, 0.0));
        float cellPow = cellSqrt * sqrt(cellSqrt);
        float tone = clamp(cellPow + (level - 0.5) * 0.08, 0.0, 1.0);
        if (pick > cellDensity * mix(1.0, 0.3 + tone * 1.1, 0.55)) {
            return float4(0.0);
        }

        bool isOne = (level * 0.8 + cellValue * 0.2) >= 0.5;
        float decode = cellSample.z < 0.995
            ? cellSample.z * (1.0 - cellSample.z) * 3.0
            : 0.0;
        float touchStrength = interactionAnimation.z;
        if (touchStrength > 0.01) {
            float2 cellPoint = (cellUv - float2(0.5)) * float2(aspect, 1.0);
            float2 delta = cellPoint - touchInfo;
            float distSq = dot(delta, delta);
            if (distSq < 0.15) {
                decode = max(decode, touchStrength * exp2(-distSq * 86.561702));
            }
        }
        if (decode > 0.04) {
            float decodeFrame = interactionAnimation.y;
            if (hash12(cell * 3.7 + float2(decodeFrame * 5.3)) < decode * 0.55) {
                isOne = hash12(cell + float2(decodeFrame * 1.37)) >= 0.5;
            }
        }

        float focus = 0.0;
        float depthOfField = cellMetrics.w;
        if (depthOfField > 0.001) {
            float blurPick = hash12(cell * 0.71 + float2(9.2));
            if (blurPick < depthOfField) {
                focus = 0.35 + 0.65 * hash12(cell * 1.13 + float2(3.7));
            }
        }

        float cutoff = smoothstep(0.03, 0.1, cellValue);
        float cellAlpha = glyphOpacity
            * cutoff
            * mix(1.0, 0.35 + 0.65 * level, 0.55)
            * (1.0 - focus * 0.32);
        if (cellAlpha <= 0.001) {
            return float4(0.0);
        }

        float2 local = coord - cell - float2(0.5);
        float coverage = evaluateDigitCoverage(local, isOne, cellMetrics.z, focus, skyMetrics.w);
        if (coverage <= 0.002) {
            return float4(0.0);
        }

        float glyphAlpha = cellAlpha * coverage;
        if (!isLight) {
            float3 lightRgb = pixelColor.rgb * 0.62 + float3(0.05) * pixelColor.a;
            return float4(lightRgb * glyphAlpha, 0.62 * pixelColor.a * glyphAlpha);
        }
        float3 visibleRgb = pixelColor.rgb + float3(1.0 - pixelColor.a);
        float3 inkRgb = visibleRgb * 0.8;
        return float4(inkRgb * glyphAlpha, glyphAlpha);
    }

    half4 main(float2 fragCoord) {
        float2 logicalPos = fragCoord * gridBounds.z;
        float2 texCoord = logicalPos * viewportMetrics.xy;
        float2 uv = float2(texCoord.x, 1.0 - texCoord.y);

        float aspect = viewportMetrics.z;
        float inverseSpan = viewportMetrics.w;
        float2 inverseSkyScale = skyMetrics.xy;
        float2 sun = float2(interactionAnimation.x, skyMetrics.z);
        float2 warpOffsetY = horizonAnimation.xy;
        float archBase = horizonAnimation.z;
        float intro = horizonAnimation.w;
        float3 canvasRgb = canvasColor.rgb;

        float2 centered = (uv - float2(0.5)) * float2(aspect, 1.0);
        float unwarpedNormalizedX = centered.x * inverseSpan;
        float unwarpedEdge = centered.y - (archBase - 0.20 * unwarpedNormalizedX * unwarpedNormalizedX);
        if (unwarpedEdge < -0.22) {
            return half4(half3(canvasRgb), 1.0);
        }

        float2 warp = float2(
            valueNoise(centered * 1.6 + float2(0.0, warpOffsetY.x)),
            valueNoise(centered * 1.6 + float2(4.3, warpOffsetY.y))
        ) - float2(0.5);
        float2 warped = centered + warp * 0.09;

        float normalizedX = warped.x * inverseSpan;
        float arch = archBase - 0.20 * normalizedX * normalizedX;
        float edge = warped.y - arch;
        if (edge <= -0.135) {
            return half4(half3(canvasRgb), 1.0);
        }

        float rim = 0.38 * smoothstep(-0.135, 0.42, edge);
        float spreadSq = lengthSquared((warped - sun) * inverseSkyScale);
        float sky;
        if (spreadSq <= 0.04) {
            sky = 0.55;
        } else if (spreadSq >= 0.9025) {
            sky = 1.0;
        } else {
            sky = mix(0.55, 1.0, smoothstep(0.2, 0.95, fastApproxSqrtSpread(spreadSq)));
        }
        float blendSky = smoothstep(0.18, 0.62, edge);
        float order = clamp(edge * 1.3, 0.0, 1.0);

        float reveal = intro >= 0.999 ? 1.0 : clamp((intro * 1.45 - order) * 2.222222, 0.0, 1.0);
        reveal = reveal * reveal * (3.0 - 2.0 * reveal);

        float2 rampParams = clamp(
            float2(rim, sky) * mix(0.7, 1.0, reveal),
            float2(0.0),
            float2(1.0)
        );
        float4 mixed;
        if (blendSky <= 0.0001) {
            mixed = sampleRampLut(rampParams.x);
        } else if (blendSky >= 0.9999) {
            mixed = sampleRampLut(rampParams.y);
        } else {
            float4 rimSample = sampleRampLut(rampParams.x);
            float4 skySample = sampleRampLut(rampParams.y);
            mixed = mix(rimSample, skySample, blendSky);
        }

        float fieldAlpha = mixed.a * reveal;
        float4 pixelColor = clamp(
            float4(mixed.rgb * fieldAlpha, fieldAlpha),
            float4(0.0),
            float4(1.0)
        );
        if (pixelColor.a <= 0.004) {
            return half4(half3(canvasRgb), 1.0);
        }

        bool isLight = renderStyle.x > 0.5;
        float gradientOpacity = renderStyle.y;

        float dither = (hash12(fragCoord) - 0.5) * 0.0039215686;
        float4 base = clamp(pixelColor + float4(dither), float4(0.0), float4(1.0)) * gradientOpacity;

        float4 glyph = float4(0.0);
        float2 coord = (logicalPos - gridLayout.xy) * gridLayout.zw;
        float2 cell = floor(coord);
        float cols = gridBounds.x;
        float rows = gridBounds.y;
        if (cell.x >= 0.0 && cell.y >= 0.0 && cell.x < cols && cell.y < rows) {
            glyph = evaluateCellGlyph(coord, cell, pixelColor, isLight);
        }

        float4 layerColor = isLight ? (glyph + base * (1.0 - glyph.a)) : (base + glyph);
        layerColor.a = clamp(layerColor.a, 0.0, 1.0);
        layerColor.rgb = clamp(layerColor.rgb, float3(0.0), float3(layerColor.a));

        float3 composed = layerColor.rgb + canvasRgb * (1.0 - layerColor.a);

        float2 scrimDelta = (uv - float2(0.5, 0.53)) * float2(1.785714, 2.941176);
        float scrimWeight = exp2(-dot(scrimDelta, scrimDelta) * 2.236177);
        float3 scrimColor = isLight ? canvasRgb : float3(0.035, 0.051, 0.094);
        float scrimStrength = isLight ? 0.42 : 0.48;
        composed = mix(composed, scrimColor, scrimWeight * scrimStrength * reveal);

        return half4(half3(clamp(composed, float3(0.0), float3(1.0))), 1.0);
    }
""".trimIndent()

@Stable
class BinaryHorizonDriver {
    internal var timeSeconds: Float by mutableFloatStateOf(0f)
        private set
    internal var introProgress: Float by mutableFloatStateOf(0f)
        private set
    internal var touchNormalizedX: Float by mutableFloatStateOf(0.5f)
        private set
    internal var touchNormalizedY: Float by mutableFloatStateOf(0.5f)
        private set
    internal var touchStrength: Float by mutableFloatStateOf(0f)
        private set

    private val stateLock = Any()
    private var pendingTouchX: Float = 0.5f
    private var pendingTouchY: Float = 0.5f
    private var hasPendingTouch: Boolean = false
    private var hasLastPulseNanos: Boolean = false
    private var lastPulseNanos: Long = 0L
    private var idleElapsedSeconds: Float = 0f
    private var isReducedMotion: Boolean = false

    internal val wakeSignal: Channel<Unit> = Channel(Channel.CONFLATED)

    fun pulse(normalizedX: Float, normalizedY: Float) {
        val safeX = if (normalizedX.isFinite()) normalizedX.coerceIn(0f, 1f) else 0.5f
        val safeY = if (normalizedY.isFinite()) normalizedY.coerceIn(0f, 1f) else 0.5f
        val nowNanos = System.nanoTime()
        val accepted = synchronized(stateLock) {
            if (isReducedMotion) {
                false
            } else if (hasLastPulseNanos && nowNanos - lastPulseNanos < pulseThrottleNanos) {
                false
            } else {
                hasLastPulseNanos = true
                lastPulseNanos = nowNanos
                pendingTouchX = safeX
                pendingTouchY = safeY
                hasPendingTouch = true
                idleElapsedSeconds = 0f
                true
            }
        }
        if (accepted) {
            wakeSignal.trySend(Unit)
        }
    }

    fun resetIntro() {
        val reduced = synchronized(stateLock) {
            hasPendingTouch = false
            hasLastPulseNanos = false
            lastPulseNanos = 0L
            idleElapsedSeconds = if (isReducedMotion) idleCoastDurationSeconds else 0f
            isReducedMotion
        }
        if (reduced) {
            timeSeconds = 0f
            introProgress = 1f
            touchStrength = 0f
        } else {
            introProgress = 0f
            touchStrength = 0f
            wakeSignal.trySend(Unit)
        }
    }

    internal fun requestWake() {
        val shouldWake = synchronized(stateLock) {
            if (isReducedMotion) {
                idleElapsedSeconds = idleCoastDurationSeconds
                false
            } else {
                idleElapsedSeconds = 0f
                true
            }
        }
        if (shouldWake) {
            wakeSignal.trySend(Unit)
        }
    }

    internal fun setReducedMotion(reduced: Boolean) {
        synchronized(stateLock) {
            isReducedMotion = reduced
            if (reduced) {
                hasPendingTouch = false
                idleElapsedSeconds = idleCoastDurationSeconds
            }
        }
        if (reduced) {
            timeSeconds = 0f
            introProgress = 1f
            touchStrength = 0f
        }
    }

    internal fun shouldRunFrameLoop(): Boolean {
        val pendingOrCoasting = synchronized(stateLock) {
            if (isReducedMotion) {
                return false
            }
            hasPendingTouch || idleElapsedSeconds < idleCoastDurationSeconds
        }
        return pendingOrCoasting ||
            introProgress < 1f ||
            touchStrength > activeTouchThreshold
    }

    internal fun isActivelyAnimating(): Boolean {
        val hasTouch = synchronized(stateLock) { hasPendingTouch }
        return hasTouch ||
            introProgress < 1f ||
            touchStrength > activeTouchThreshold
    }

    internal fun advanceFrame(deltaSeconds: Float) {
        if (!deltaSeconds.isFinite() || deltaSeconds <= 0f) {
            return
        }
        val clampedDelta = deltaSeconds.coerceIn(minFrameDeltaSeconds, maxFrameDeltaSeconds)
        timeSeconds += clampedDelta * timeSpeedMultiplier

        var nextIntro = introProgress
        var nextTouchX = touchNormalizedX
        var nextTouchY = touchNormalizedY
        var nextTouchStrength = touchStrength
        var resetIdle = false

        if (nextIntro < 1f) {
            nextIntro = min(1f, nextIntro + clampedDelta / introDurationSeconds)
            resetIdle = true
        }

        val consumedTouch = synchronized(stateLock) {
            if (hasPendingTouch) {
                hasPendingTouch = false
                nextTouchX = pendingTouchX
                nextTouchY = pendingTouchY
                nextTouchStrength = 1f
                true
            } else {
                false
            }
        }

        if (consumedTouch) {
            resetIdle = true
        } else if (nextTouchStrength > 0f) {
            nextTouchStrength = max(0f, nextTouchStrength - clampedDelta / touchDecayDurationSeconds)
            resetIdle = true
        }

        val activelyAnimating = nextIntro < 1f || nextTouchStrength > activeTouchThreshold
        synchronized(stateLock) {
            if (resetIdle || activelyAnimating) {
                idleElapsedSeconds = 0f
            } else {
                idleElapsedSeconds += clampedDelta
            }
        }

        introProgress = nextIntro
        touchNormalizedX = nextTouchX
        touchNormalizedY = nextTouchY
        touchStrength = nextTouchStrength
    }
}

@Composable
fun rememberBinaryHorizonDriver(): BinaryHorizonDriver = remember { BinaryHorizonDriver() }

@Composable
fun BinaryHorizonBackground(
    driver: BinaryHorizonDriver,
    modifier: Modifier = Modifier,
) {
    val isDark = KeBenTheme.isDark
    val isHighContrast = KeBenTheme.isHighContrast
    val surfaceBackground = KeBenTheme.colors.surfaceBackground
    val reduceMotion = LocalReduceMotion.current
    val isPreview = LocalInspectionMode.current

    val decorativeModifier = modifier.clearAndSetSemantics {
        hideFromAccessibility()
    }

    LaunchedEffect(driver, reduceMotion) {
        driver.setReducedMotion(reduceMotion)
    }

    if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU && !isPreview) {
        BinaryHorizonShaderHost(
            driver = driver,
            isDark = isDark,
            isHighContrast = isHighContrast,
            reduceMotion = reduceMotion,
            surfaceBackground = surfaceBackground,
            modifier = decorativeModifier,
        )
    } else {
        BinaryHorizonFallback(
            isDark = isDark,
            isHighContrast = isHighContrast,
            surfaceBackground = surfaceBackground,
            modifier = decorativeModifier,
        )
    }
}

internal class BinaryHorizonSlowFrameTracker(
    private val slowThresholdNanos: Long = defaultSlowFrameThresholdNanos,
    private val maxConsecutiveSlow: Int = defaultMaxConsecutiveSlowFrames,
    private val warmupFrames: Int = 0,
) {
    var consecutiveSlowFrames: Int = 0
        private set
    private var observedWarmupFrames: Int = 0

    fun recordFrame(
        frameDurationNanos: Long,
        isActivelyAnimating: Boolean,
    ): Boolean {
        if (!isActivelyAnimating) {
            consecutiveSlowFrames = 0
            return false
        }
        if (observedWarmupFrames < warmupFrames) {
            observedWarmupFrames += 1
            return false
        }
        if (frameDurationNanos > slowThresholdNanos) {
            consecutiveSlowFrames += 1
            return consecutiveSlowFrames >= maxConsecutiveSlow
        }
        consecutiveSlowFrames = 0
        return false
    }

    fun reset() {
        consecutiveSlowFrames = 0
    }

    companion object {
        const val defaultSlowFrameThresholdNanos: Long = 28_000_000L
        const val defaultMaxConsecutiveSlowFrames: Int = 3
        const val defaultWarmupFrames: Int = 6
    }
}

@RequiresApi(Build.VERSION_CODES.TIRAMISU)
private class BinaryHorizonShaderHolder(
    val runtimeShader: RuntimeShader,
    val shaderBrush: ShaderBrush,
)

@RequiresApi(Build.VERSION_CODES.TIRAMISU)
private object BinaryHorizonShaderCache {
    private val cacheLock = Any()
    private var spareHolder: BinaryHorizonShaderHolder? = null
    private var compilationFailed: Boolean = false
    private var hasDegradationCooldown: Boolean = false
    private var degradedUntilNanos: Long = 0L
    private var lightRampShader: BitmapShader? = null
    private var darkRampShader: BitmapShader? = null

    val isDegraded: Boolean
        get() = synchronized(cacheLock) { isDegradedLocked(System.nanoTime()) }

    private fun isDegradedLocked(nowNanos: Long): Boolean {
        if (!hasDegradationCooldown) {
            return false
        }
        if (nowNanos - degradedUntilNanos >= 0L) {
            hasDegradationCooldown = false
            return false
        }
        return true
    }

    fun markDegraded(nowNanos: Long = System.nanoTime()) {
        synchronized(cacheLock) {
            hasDegradationCooldown = true
            degradedUntilNanos = nowNanos + shaderDegradationCooldownNanos
            spareHolder = null
        }
    }

    fun checkoutShaderHolder(): BinaryHorizonShaderHolder? = synchronized(cacheLock) {
        if (compilationFailed || isDegradedLocked(System.nanoTime())) {
            return null
        }
        val pooled = spareHolder
        if (pooled != null) {
            spareHolder = null
            return pooled
        }
        runCatching {
            val runtimeShader = RuntimeShader(binaryHorizonAgslSource)
            BinaryHorizonShaderHolder(
                runtimeShader = runtimeShader,
                shaderBrush = ShaderBrush(runtimeShader),
            )
        }.onFailure {
            compilationFailed = true
        }.getOrNull()
    }

    fun returnShaderHolder(holder: BinaryHorizonShaderHolder) {
        synchronized(cacheLock) {
            if (!compilationFailed && !isDegradedLocked(System.nanoTime()) && spareHolder == null) {
                spareHolder = holder
            }
        }
    }

    fun rampShaderFor(isLight: Boolean): BitmapShader = synchronized(cacheLock) {
        if (isLight) {
            lightRampShader ?: createRampLutShader(isLight = true).also { shader ->
                lightRampShader = shader
            }
        } else {
            darkRampShader ?: createRampLutShader(isLight = false).also { shader ->
                darkRampShader = shader
            }
        }
    }
}

@RequiresApi(Build.VERSION_CODES.TIRAMISU)
private fun createRampLutShader(isLight: Boolean): BitmapShader {
    val ramp = if (isLight) lightOklabRamp else darkOklabRamp
    val pixels = IntArray(rampLutWidth)
    val maxIndexFloat = (rampLutWidth - 1).toFloat()

    for (index in 0 until rampLutWidth) {
        val param = index.toFloat() / maxIndexFloat
        val scaled = (smoothstep(0.3f, 1.0f, param) * 3.0f).coerceIn(0f, 2.999f)
        val stopIndex = min(floor(scaled).toInt(), 2)
        val fraction = (scaled - stopIndex.toFloat()).coerceIn(0f, 1f)
        val startStop = ramp[stopIndex]
        val endStop = ramp[stopIndex + 1]
        val lightness = startStop.lightness * (1f - fraction) + endStop.lightness * fraction
        val greenRed = startStop.greenRed * (1f - fraction) + endStop.greenRed * fraction
        val blueYellow = startStop.blueYellow * (1f - fraction) + endStop.blueYellow * fraction
        val interpolatedLuma = startStop.luma * (1f - fraction) + endStop.luma * fraction

        val coneLRoot = lightness +
            0.39633778f * greenRed +
            0.21580376f * blueYellow
        val coneMRoot = lightness -
            0.10556135f * greenRed -
            0.06385417f * blueYellow
        val coneSRoot = lightness -
            0.08948418f * greenRed -
            1.29148555f * blueYellow

        val coneL = coneLRoot * coneLRoot * coneLRoot
        val coneM = coneMRoot * coneMRoot * coneMRoot
        val coneS = coneSRoot * coneSRoot * coneSRoot

        val linearRed = 4.07674166f * coneL - 3.30771159f * coneM + 0.23096993f * coneS
        val linearGreen = -1.26843800f * coneL + 2.60975740f * coneM - 0.34131940f * coneS
        val linearBlue = -0.00419609f * coneL - 0.70341861f * coneM + 1.70761470f * coneS

        val redByte = (encodeSrgbChannel(linearRed) * 255f).roundToInt().coerceIn(0, 255)
        val greenByte = (encodeSrgbChannel(linearGreen) * 255f).roundToInt().coerceIn(0, 255)
        val blueByte = (encodeSrgbChannel(linearBlue) * 255f).roundToInt().coerceIn(0, 255)
        val lumaByte = (interpolatedLuma * 255f).roundToInt().coerceIn(0, 255)
        pixels[index] = AndroidColor.argb(lumaByte, redByte, greenByte, blueByte)
    }

    val lutBitmap = createBitmap(rampLutWidth, 1, Bitmap.Config.ARGB_8888)
    lutBitmap.isPremultiplied = false
    lutBitmap.setPixels(pixels, 0, rampLutWidth, 0, 0, rampLutWidth, 1)
    return BitmapShader(lutBitmap, Shader.TileMode.CLAMP, Shader.TileMode.CLAMP).apply {
        setFilterMode(BitmapShader.FILTER_MODE_LINEAR)
    }
}

private fun smoothstep(edge0: Float, edge1: Float, value: Float): Float {
    val clampedFactor = ((value - edge0) / (edge1 - edge0)).coerceIn(0f, 1f)
    return clampedFactor * clampedFactor * (3f - 2f * clampedFactor)
}

private fun encodeSrgbChannel(linear: Float): Float {
    val clamped = linear.coerceIn(0f, 1f)
    if (clamped <= 0.0031308f) {
        return clamped * 12.92f
    }
    return (1.055f * clamped.toDouble().pow(1.0 / 2.4).toFloat() - 0.055f).coerceIn(0f, 1f)
}

@RequiresApi(Build.VERSION_CODES.TIRAMISU)
@Composable
private fun BinaryHorizonShaderHost(
    driver: BinaryHorizonDriver,
    isDark: Boolean,
    isHighContrast: Boolean,
    reduceMotion: Boolean,
    surfaceBackground: Color,
    modifier: Modifier,
) {
    var isDegradedToFallback by remember { mutableStateOf(BinaryHorizonShaderCache.isDegraded) }
    val shaderHolder = remember(isDegradedToFallback) {
        if (isDegradedToFallback) null else BinaryHorizonShaderCache.checkoutShaderHolder()
    }
    if (shaderHolder != null) {
        DisposableEffect(shaderHolder) {
            onDispose {
                BinaryHorizonShaderCache.returnShaderHolder(shaderHolder)
            }
        }
    }
    if (shaderHolder == null || isDegradedToFallback) {
        BinaryHorizonFallback(
            isDark = isDark,
            isHighContrast = isHighContrast,
            surfaceBackground = surfaceBackground,
            modifier = modifier,
        )
        return
    }

    val lifecycleOwner = LocalLifecycleOwner.current
    val screenDensity = max(LocalDensity.current.density, 0.001f)
    var viewportSize by remember { mutableStateOf(IntSize.Zero) }

    LaunchedEffect(driver, reduceMotion, isDark, isHighContrast, surfaceBackground, viewportSize) {
        if (!reduceMotion && viewportSize.width > 0 && viewportSize.height > 0) {
            driver.requestWake()
        }
    }

    LaunchedEffect(driver, lifecycleOwner, reduceMotion) {
        if (reduceMotion) {
            return@LaunchedEffect
        }
        lifecycleOwner.repeatOnLifecycle(Lifecycle.State.RESUMED) {
            val slowFrameTracker = BinaryHorizonSlowFrameTracker(
                warmupFrames = BinaryHorizonSlowFrameTracker.defaultWarmupFrames,
            )
            while (coroutineContext.isActive && !isDegradedToFallback) {
                if (!driver.shouldRunFrameLoop()) {
                    driver.wakeSignal.receive()
                }
                driver.wakeSignal.tryReceive()
                var lastAdvanceNanos = 0L
                var previousVsyncNanos = 0L
                var drewPreviousActiveFrame = false
                slowFrameTracker.reset()
                while (coroutineContext.isActive && !isDegradedToFallback && driver.shouldRunFrameLoop()) {
                    val frameNanos = withFrameNanos { it }
                    val hasViewport = viewportSize.width > 0 && viewportSize.height > 0
                    val isActivelyAnimating = driver.isActivelyAnimating()
                    if (!isActivelyAnimating) {
                        slowFrameTracker.reset()
                        drewPreviousActiveFrame = false
                    } else if (drewPreviousActiveFrame && previousVsyncNanos != 0L && hasViewport) {
                        val frameDurationNanos = frameNanos - previousVsyncNanos
                        if (
                            slowFrameTracker.recordFrame(
                                frameDurationNanos = frameDurationNanos,
                                isActivelyAnimating = true,
                            )
                        ) {
                            BinaryHorizonShaderCache.markDegraded()
                            isDegradedToFallback = true
                            break
                        }
                        drewPreviousActiveFrame = false
                    }
                    previousVsyncNanos = frameNanos

                    val minIntervalNanos = if (isActivelyAnimating) {
                        activeMinFrameIntervalNanos
                    } else {
                        idleCoastMinFrameIntervalNanos
                    }
                    if (lastAdvanceNanos != 0L && frameNanos - lastAdvanceNanos < minIntervalNanos) {
                        if (!isActivelyAnimating) {
                            val remainingMs = ((minIntervalNanos - (frameNanos - lastAdvanceNanos)) / 1_000_000L)
                                .coerceAtLeast(1L)
                            withTimeoutOrNull(remainingMs) {
                                driver.wakeSignal.receive()
                            }
                        }
                        continue
                    }
                    val deltaSeconds = if (lastAdvanceNanos == 0L) {
                        initialFrameDeltaSeconds
                    } else {
                        ((frameNanos - lastAdvanceNanos) / nanosPerSecond).toFloat()
                    }
                    lastAdvanceNanos = frameNanos
                    driver.advanceFrame(deltaSeconds)
                    if (hasViewport && driver.isActivelyAnimating()) {
                        drewPreviousActiveFrame = true
                    } else if (!driver.isActivelyAnimating()) {
                        slowFrameTracker.reset()
                        drewPreviousActiveFrame = false
                        if (driver.shouldRunFrameLoop()) {
                            val coastSleepMs = (idleCoastMinFrameIntervalNanos / 1_000_000L) - 4L
                            if (coastSleepMs > 0L) {
                                withTimeoutOrNull(coastSleepMs) {
                                    driver.wakeSignal.receive()
                                }
                            }
                        }
                    }
                }
            }
        }
    }

    val isLight = !isDark
    val gradientOpacity = if (isLight) {
        if (isHighContrast) 0.20f else 0.34f
    } else {
        if (isHighContrast) 0.56f else 0.78f
    }
    val glyphOpacity = if (isLight) {
        if (isHighContrast) 0.26f else 0.46f
    } else {
        if (isHighContrast) 0.34f else 0.54f
    }
    val glowStrength = if (isHighContrast) 0.15f else 0.35f

    Box(
        modifier = modifier
            .onSizeChanged { measuredSize ->
                viewportSize = measuredSize
            }
            .drawWithCache {
                if (size.width <= 0f || size.height <= 0f) {
                    return@drawWithCache onDrawBehind {}
                }

                val inverseScreenDensity = 1f / screenDensity
                val logicalWidthDp = size.width * inverseScreenDensity
                val logicalHeightDp = size.height * inverseScreenDensity
                val safeWidth = max(logicalWidthDp, 1f)
                val safeHeight = max(logicalHeightDp, 1f)
                val aspect = safeWidth / safeHeight
                val span = 0.5f * max(aspect, 0.54f)
                val smoothAspect = smoothstep(0.6f, 1.2f, aspect)
                val skySpanX = (0.68f * aspect) * (1f - smoothAspect) + (0.95f * span) * smoothAspect
                val inverseSkyScaleX = 1f / max(skySpanX, 0.18f)
                val inverseSkyScaleY = 1f / 0.72f
                val sunY = 0.58f

                val cellHeight = if (logicalWidthDp < compactWidthThresholdDp) {
                    compactCellHeightDp
                } else {
                    regularCellHeightDp
                }
                val cellWidth = cellHeight * 0.60f
                val colsFloat = max(ceil(safeWidth / cellWidth), 1f)
                val rowsFloat = max(ceil(safeHeight / cellHeight), 1f)
                val gridOffsetX = (safeWidth - colsFloat * cellWidth) * 0.5f
                val gridOffsetY = (safeHeight - rowsFloat * cellHeight) * 0.5f
                val antiAlias = 0.75f / max(cellHeight, 1f)

                val fallbackBrush = lazy(LazyThreadSafetyMode.NONE) {
                    Brush.verticalGradient(
                        colors = resolveFallbackGradientColors(
                            isDark = isDark,
                            isHighContrast = isHighContrast,
                        ),
                        startY = 0f,
                        endY = size.height,
                    )
                }

                val runtimeShader = shaderHolder.runtimeShader
                val staticBound = runCatching {
                    runtimeShader.setInputBuffer(
                        "rampLut",
                        BinaryHorizonShaderCache.rampShaderFor(isLight = isLight),
                    )
                    runtimeShader.setFloatUniform("viewportMetrics", 1f / safeWidth, 1f / safeHeight, aspect, 1f / span)
                    runtimeShader.setFloatUniform("gridLayout", gridOffsetX, gridOffsetY, 1f / cellWidth, 1f / cellHeight)
                    runtimeShader.setFloatUniform("cellMetrics", cellWidth, cellHeight, antiAlias, glyphDepthOfField)
                    runtimeShader.setFloatUniform("skyMetrics", inverseSkyScaleX, inverseSkyScaleY, sunY, glowStrength)
                    runtimeShader.setFloatUniform(
                        "renderStyle",
                        if (isLight) 1f else 0f,
                        gradientOpacity,
                        glyphOpacity,
                        glyphDensity,
                    )
                    runtimeShader.setFloatUniform(
                        "canvasColor",
                        surfaceBackground.red,
                        surfaceBackground.green,
                        surfaceBackground.blue,
                        1f,
                    )
                    runtimeShader.setFloatUniform("gridBounds", colsFloat, rowsFloat, inverseScreenDensity, 0f)
                    runtimeShader.setFloatUniform("touchInfo", 0f, 0f)
                }.isSuccess

                onDrawBehind {
                    if (!staticBound) {
                        drawRect(color = surfaceBackground)
                        drawRect(brush = fallbackBrush.value)
                        return@onDrawBehind
                    }

                    val currentTime = if (reduceMotion) 0f else driver.timeSeconds
                    val currentIntro = if (reduceMotion) 1f else driver.introProgress
                    val currentTouchStrength = if (reduceMotion) 0f else driver.touchStrength
                    val archOscillation = sin(currentTime * 0.6f)
                    val sunDriftOscillation = sin(currentTime * 0.31f)
                    val sunX = 0.08f * sunDriftOscillation * skySpanX

                    val frameBound = runCatching {
                        runtimeShader.setFloatUniform(
                            "horizonAnimation",
                            currentTime * 0.3f,
                            -currentTime * 0.24f,
                            -0.52f + 0.018f * archOscillation,
                            currentIntro,
                        )
                        runtimeShader.setFloatUniform(
                            "interactionAnimation",
                            sunX,
                            floor(currentTime * 10f),
                            currentTouchStrength,
                            0f,
                        )
                        if (currentTouchStrength > activeTouchThreshold) {
                            val touchX = (driver.touchNormalizedX - 0.5f) * aspect
                            val touchY = (1f - driver.touchNormalizedY) - 0.5f
                            runtimeShader.setFloatUniform("touchInfo", touchX, touchY)
                        }
                    }.isSuccess

                    if (frameBound) {
                        drawRect(brush = shaderHolder.shaderBrush)
                    } else {
                        drawRect(color = surfaceBackground)
                        drawRect(brush = fallbackBrush.value)
                    }
                }
            },
    )
}

@Composable
private fun BinaryHorizonFallback(
    isDark: Boolean,
    isHighContrast: Boolean,
    surfaceBackground: Color,
    modifier: Modifier,
) {
    Box(
        modifier = modifier.drawWithCache {
            if (size.width <= 0f || size.height <= 0f) {
                return@drawWithCache onDrawBehind {}
            }
            val gradientBrush = Brush.verticalGradient(
                colors = resolveFallbackGradientColors(
                    isDark = isDark,
                    isHighContrast = isHighContrast,
                ),
                startY = 0f,
                endY = size.height,
            )
            onDrawBehind {
                drawRect(color = surfaceBackground)
                drawRect(brush = gradientBrush)
            }
        },
    )
}

private fun resolveFallbackGradientColors(
    isDark: Boolean,
    isHighContrast: Boolean,
): List<Color> = when {
    !isDark && isHighContrast -> lightHighContrastFallbackGradientColors
    !isDark -> lightFallbackGradientColors
    isHighContrast -> darkHighContrastFallbackGradientColors
    else -> darkFallbackGradientColors
}
