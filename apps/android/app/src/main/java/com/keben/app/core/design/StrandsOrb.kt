package com.keben.app.core.design

import android.graphics.RuntimeShader
import android.os.Build
import androidx.annotation.RequiresApi
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawWithCache
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.graphics.BlendMode
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.CompositingStrategy
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.ShaderBrush
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.drawscope.clipPath
import androidx.compose.ui.graphics.drawscope.withTransform
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.platform.LocalInspectionMode
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.hideFromAccessibility
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.repeatOnLifecycle
import kotlin.math.abs
import kotlin.math.cos
import kotlin.math.exp
import kotlin.math.max
import kotlin.math.min
import kotlin.math.pow
import kotlin.math.sin
import kotlin.math.tanh
import kotlinx.coroutines.isActive

private const val strandsPaletteColorCount = 12
private const val strandsUniformFloatCount = 24
private const val strandsNanosPerSecond = 1_000_000_000.0
private const val strandsDefaultDeltaSeconds = 0.016f
private const val strandsMaxDeltaSeconds = 0.05f
private const val strandsIntroDurationSeconds = 1.1f

private val strandsPaletteColors: List<Color> = listOf(
    Color(0xFF8B6CFF),
    Color(0xFFE29A6C),
    Color(0xFFFFCA85),
    Color(0xFFFFF3DE),
    Color(0xFF8CEEFF),
    Color(0xFF2563EB),
    Color(0xFF142C80),
)

@Immutable
data class StrandsOrbConfig(
    val energy: Float = 0.56f,
    val speed: Float = 0.95f,
    val flowSpeed: Float = 1.2f,
    val waviness: Float = 1.0f,
    val spread: Float = 0.96f,
    val amplitude: Float = 1.0f,
    val glow: Float = 1.08f,
    val intensity: Float = 1.04f,
    val opacity: Float = 1.0f,
    val refraction: Float = 1.08f,
    val glassSize: Float = 1.04f,
    val rim: Float = 1.1f,
    val intro: Boolean = true,
)

private val strandsOrbAgslSource = """
    uniform float2 uResolution;
    uniform float4 uParams0;
    uniform float4 uParams1;
    uniform float4 uParams2;
    uniform float4 uParams3;
    uniform float4 uParams4;
    uniform float4 uParams5;
    uniform float3 uPal0;
    uniform float3 uPal1;
    uniform float3 uPal2;
    uniform float3 uPal3;
    uniform float3 uPal4;
    uniform float3 uPal5;
    uniform float3 uPal6;
    uniform float3 uPal7;
    uniform float3 uPal8;
    uniform float3 uPal9;
    uniform float3 uPal10;
    uniform float3 uPal11;

    float sstep(float edgeA, float edgeB, float sampleVal) {
        float ratio = clamp((sampleVal - edgeA) / (edgeB - edgeA), 0.0, 1.0);
        return ratio * ratio * (3.0 - 2.0 * ratio);
    }

    float fastErf(float inputVal) {
        float absVal = abs(inputVal);
        float poly = 1.0 + absVal * (0.278393 + absVal * (0.230389 + absVal * (0.000972 + absVal * 0.078108)));
        float polySq = poly * poly;
        float resultVal = 1.0 - 1.0 / (polySq * polySq);
        return inputVal < 0.0 ? -resultVal : resultVal;
    }

    float fastTanh(float inputVal) {
        float clampedVal = clamp(inputVal, -3.2, 3.2);
        float sqVal = clampedVal * clampedVal;
        return clampedVal * (27.0 + sqVal) / (27.0 + 9.0 * sqVal);
    }

    float softp(float inputVal) {
        if (inputVal > 0.25) {
            return inputVal;
        }
        if (inputVal < -0.25) {
            return 0.0;
        }
        return 0.03 * log(1.0 + exp(inputVal * 33.333333));
    }

    float3 grad4(
        float3 color0,
        float3 color1,
        float3 color2,
        float3 color3,
        float stop1,
        float stop2,
        float factor
    ) {
        float3 blended = mix(color0, color1, sstep(0.0, stop1, factor));
        blended = mix(blended, color2, sstep(stop1, stop2, factor));
        return mix(blended, color3, sstep(stop2, 1.0, factor));
    }

    float2 sheetFillPair(float offset, float shift, float height, float sigma, float invSigma) {
        float invHeight = 1.0 / height;
        float edgeWidth = 0.04 * height;
        float edgeSigma = sqrt(sigma * sigma + 0.25 * edgeWidth * edgeWidth);
        float invEdgeSigma = 1.0 / edgeSigma;
        float edgeGain = 0.056704 * 0.56418958 * invEdgeSigma;
        float edgeCenter = height - 0.5 * edgeWidth;

        float red = offset - shift;
        float redFill = 0.5 * (fastErf(red * invSigma) - fastErf((red - height) * invSigma)) * invHeight;
        float redEdge = (red - edgeCenter) * invEdgeSigma;
        float blue = offset + shift;
        float blueFill = 0.5 * (fastErf(blue * invSigma) - fastErf((blue - height) * invSigma)) * invHeight;
        float blueEdge = (blue - edgeCenter) * invEdgeSigma;

        return float2(
            0.6 * redFill + edgeGain * exp(-redEdge * redEdge),
            0.6 * blueFill + edgeGain * exp(-blueEdge * blueEdge)
        );
    }

    float2 sheetWeights(
        float localY,
        float heightSpan,
        float sigmaPrimary,
        float sigmaBlur,
        float hasRidges
    ) {
        float invHeight = 1.0 / heightSpan;
        float edgeWidth = 0.04 * heightSpan;
        float invSigma = 1.0 / sigmaPrimary;
        float fill0 = 0.5 * (fastErf(localY * invSigma) - fastErf((localY - heightSpan) * invSigma)) * invHeight;
        float edgeSigma0 = sqrt(sigmaPrimary * sigmaPrimary + 0.25 * edgeWidth * edgeWidth);
        float edgeDist0 = (localY - heightSpan + 0.5 * edgeWidth) / edgeSigma0;
        float edgeGlow0 = exp(-edgeDist0 * edgeDist0) / (edgeSigma0 * 1.7724539);
        float ridge0 = 0.0;
        if (hasRidges > 0.5) {
            float ridgeWidth = sqrt(sigmaPrimary * sigmaPrimary + 0.0025 * heightSpan * heightSpan);
            float invRidgeWidth = 1.0 / ridgeWidth;
            float ridgeDist1 = (localY - 0.45 * heightSpan) * invRidgeWidth;
            float ridgeDist2 = (localY - 0.241 * heightSpan) * invRidgeWidth;
            ridge0 = 0.0225676 * (exp(-ridgeDist1 * ridgeDist1) + 0.7 * exp(-ridgeDist2 * ridgeDist2)) * invRidgeWidth;
        }
        float primaryWeight = 0.6 * fill0 + 0.056704 * edgeGlow0 + ridge0;

        float invSigmaBlur = 1.0 / sigmaBlur;
        float fill1 = 0.5 * (fastErf(localY * invSigmaBlur) - fastErf((localY - heightSpan) * invSigmaBlur)) * invHeight;
        float edgeSigma1 = sqrt(sigmaBlur * sigmaBlur + 0.25 * edgeWidth * edgeWidth);
        float edgeDist1 = (localY - heightSpan + 0.5 * edgeWidth) / edgeSigma1;
        float edgeGlow1 = exp(-edgeDist1 * edgeDist1) / (edgeSigma1 * 1.7724539);
        float blurWeight = 0.6 * fill1 + 0.056704 * edgeGlow1;

        return float2(primaryWeight, blurWeight);
    }

    half4 main(float2 fragCoord) {
        float radiusEff = max(uParams0.x, 0.001);
        float px = max(uParams0.y, 0.00001);
        float appear = uParams0.z;
        float opacity = uParams0.w;

        float minDim = max(min(uResolution.x, uResolution.y), 1.0);
        float2 centered = float2(fragCoord.x - 0.5 * uResolution.x, 0.5 * uResolution.y - fragCoord.y);
        float2 pc = (centered / minDim) / radiusEff;
        float rho2 = dot(pc, pc);
        float outerLimit = 1.0 + 2.0 * px;

        if (rho2 > outerLimit * outerLimit) {
            return half4(0.0);
        }

        float rho = sqrt(rho2);
        float clampedRadius = min(rho, 0.9995);
        float radiusSq = clampedRadius * clampedRadius;
        float bend = radiusSq * radiusSq * clampedRadius;

        float refractK = uParams5.y;
        float sc = (1.0 - 0.278 * refractK * (1.0 - bend)) * (1.0 - 0.632 * refractK * bend) * uParams5.z;
        float2 samplePos = pc * sc;
        float fp = 0.5 * px * sc;

        float coordX = samplePos.x;
        float coordY = samplePos.y;
        float axisY = ((uParams2.w * coordX + uParams2.z) * coordX + uParams2.y) * coordX + uParams2.x;

        float bumpDist = (coordX - uParams1.w) * 1.4537;
        float bump = exp(-bumpDist * bumpDist);
        float warmHeight = 0.02 + softp(-0.14 + uParams3.x * bump);

        float coolPhaseCos = cos(1.5707963 + uParams5.w * (coordX + 0.0664) - uParams1.z);
        float envDist = (coordX - 0.0634) * 1.45497;
        float envCool = (0.0886 + 0.3 * exp(-envDist * envDist)) * uParams3.y;
        float coolHeight = -envCool * fastTanh(coolPhaseCos * 1.666667);

        float thinDist = coolPhaseCos * 2.0;
        float thinSigma = 0.051 * exp(-thinDist * thinDist);
        float sigBase = 0.005 + 0.05 * bend;
        float fp2th2 = fp * fp + thinSigma * thinSigma;
        float sigmaPrimary = sqrt(sigBase * sigBase + fp2th2);
        float sigmaBlur = sqrt(0.00746496 + fp2th2);

        float endDist = abs(coordX + 0.0421) * 2.361275;
        float endMask = exp(-endDist * endDist * (0.88 + 0.14 * endDist));

        float3 warmWhite = uPal3;
        float warmSpan = max(abs(warmHeight), 0.0001);
        float localWarmY = coordY - axisY;
        float2 warmWeights = sheetWeights(localWarmY, warmSpan, sigmaPrimary, sigmaBlur, 1.0);
        float warmFactor = clamp(localWarmY / warmSpan, 0.0, 1.0);
        float3 warmGrad = grad4(warmWhite, uPal2, uPal1, uPal7, 0.2351, 0.5643, warmFactor);
        warmGrad = mix(warmGrad, uPal0, sstep(0.75, 1.0, warmFactor) * sstep(0.196, 0.3376, warmHeight));
        float3 warmColor = mix(warmGrad, uPal9, sstep(0.3, 1.2, sigmaPrimary / warmSpan));
        float3 warmBlurColor = mix(warmGrad, uPal9, sstep(0.3, 1.2, sigmaBlur / warmSpan));

        float coolSpan = max(abs(coolHeight), 0.0001);
        float coolSign = coolHeight >= 0.0 ? 1.0 : -1.0;
        float localCoolY = localWarmY * coolSign;
        float2 coolWeights = sheetWeights(localCoolY, coolSpan, sigmaPrimary, sigmaBlur, 0.0);
        float coolFactor = clamp(localCoolY / coolSpan, 0.0, 1.0);
        float3 coolGrad = grad4(uPal8, uPal4, uPal5, uPal6, 0.15, 0.7931, coolFactor);
        float3 coolColor = mix(coolGrad, uPal10, sstep(0.3, 1.2, sigmaPrimary / coolSpan));
        float3 coolBlurColor = mix(coolGrad, uPal10, sstep(0.3, 1.2, sigmaBlur / coolSpan));

        float warmMaskGain = 0.2101 * endMask;
        float coolMaskGain = 0.28 * endMask;
        float3 strandLight = warmColor * (warmWeights.x * warmMaskGain) + coolColor * (coolWeights.x * coolMaskGain);
        float3 strandBlur = warmBlurColor * (warmWeights.y * warmMaskGain) + coolBlurColor * (coolWeights.y * coolMaskGain);

        if (bend > 0.12) {
            float dispShift = 0.023 * bend * coordY;
            float invSigma = 1.0 / sigmaPrimary;
            float2 warmPair = sheetFillPair(localWarmY, dispShift, warmSpan, sigmaPrimary, invSigma);
            float2 coolPair = sheetFillPair(localCoolY, dispShift * coolSign, coolSpan, sigmaPrimary, invSigma);
            strandLight.r = warmColor.r * (warmPair.x * warmMaskGain) + coolColor.r * (coolPair.x * coolMaskGain);
            strandLight.b = warmColor.b * (warmPair.y * warmMaskGain) + coolColor.b * (coolPair.y * coolMaskGain);
        }

        float coreWidth = sqrt(0.0256 + envCool * envCool * coolPhaseCos * coolPhaseCos);
        float coreDist = localWarmY / coreWidth;
        float3 glowLight = float3(1.0, 0.97, 0.92) * (exp(-coreDist * coreDist) * 0.03402 / coreWidth * endMask);

        float mintDx = (coordX - uParams3.z) * 5.40833;
        float mintDy = (coordY - uParams3.w) * uParams4.x;
        glowLight += uPal11 * (exp(-mintDx * mintDx - mintDy * mintDy) * uParams4.y);

        float introClip = sstep(uParams5.x, uParams5.x - 0.5, abs(coordX));
        float3 totalLight = (strandLight + 0.1728 * strandBlur + 1.16 * glowLight) * uParams4.z * introClip;

        float2 unitDir = pc / max(rho, 0.000001);
        float key1 = max(0.0, unitDir.x * 0.94 - unitDir.y * 0.34);
        float key2 = max(0.0, -unitDir.x * 0.5 + unitDir.y * 0.87);
        key1 *= key1;
        key2 *= key2;
        float rimKey = 0.4 * (key1 * key1 * key1) + 0.2 * (key2 * key2 * key2);

        float ringDist = (clampedRadius - 0.985) * 90.9091;
        float rimRing = exp(-ringDist * ringDist);

        float hazeTerm1 = max(0.0, -unitDir.x * 0.6 + unitDir.y * 0.8);
        float hazeTerm2 = max(0.0, unitDir.x * 0.8 - unitDir.y * 0.6);
        float hazeAngular = 0.25 + 0.7 * (hazeTerm1 * hazeTerm1) + (hazeTerm2 * hazeTerm2);
        float hazeDist = (1.0 - clampedRadius) * 11.1111;
        float rimHaze = exp(-hazeDist * hazeDist) * hazeAngular * 0.143;

        float3 toneMapped = 1.0 - exp(-totalLight);
        float3 orbColor = toneMapped * (1.0 + 0.11 * bend) + rimRing * rimKey * uParams1.y + rimHaze * float3(1.0, 1.02, 1.04);
        orbColor = clamp(orbColor, 0.0, 1.0);
        float lumaGray = dot(orbColor, float3(0.2126, 0.7152, 0.0722));
        orbColor = clamp(mix(float3(lumaGray), orbColor, 1.53), 0.0, 1.0);
        orbColor *= 1.0 - smoothstep(0.42, 0.8, pc.y);
        float bottomFade = smoothstep(0.08, 0.98, -pc.y);
        float bodyShade = mix(0.04, 0.46, bottomFade);
        orbColor = mix(float3(bodyShade), float3(1.0), orbColor);

        float insideMask = clamp((1.0 - rho) / px + 0.5, 0.0, 1.0);
        float alpha = mix(1.0, 0.52, bottomFade) * insideMask * appear * clamp(opacity, 0.0, 1.0);
        return half4(half3(orbColor * alpha), half(alpha));
    }
""".trimIndent()

private fun smoothstepCpu(edgeA: Float, edgeB: Float, sampleVal: Float): Float {
    val ratio = ((sampleVal - edgeA) / (edgeB - edgeA)).coerceIn(0f, 1f)
    return ratio * ratio * (3f - 2f * ratio)
}

private fun mixRgb(
    colorA: FloatArray,
    colorB: FloatArray,
    fraction: Float,
): FloatArray = floatArrayOf(
    colorA[0] + (colorB[0] - colorA[0]) * fraction,
    colorA[1] + (colorB[1] - colorA[1]) * fraction,
    colorA[2] + (colorB[2] - colorA[2]) * fraction,
)

private fun grad4Cpu(
    color0: FloatArray,
    color1: FloatArray,
    color2: FloatArray,
    color3: FloatArray,
    stop1: Float,
    stop2: Float,
    factor: Float,
): FloatArray {
    var blended = mixRgb(color0, color1, smoothstepCpu(0f, stop1, factor))
    blended = mixRgb(blended, color2, smoothstepCpu(stop1, stop2, factor))
    return mixRgb(blended, color3, smoothstepCpu(stop2, 1f, factor))
}

internal fun precomputeStrandsPalette(): FloatArray {
    val output = FloatArray(strandsPaletteColorCount * 3)
    val roleColors = strandsPaletteColors.mapIndexed { index, color ->
        val rgb = floatArrayOf(color.red, color.green, color.blue)
        rgb.copyInto(output, destinationOffset = index * 3)
        rgb
    }

    val orangeEdge = floatArrayOf(
        roleColors[1][0],
        roleColors[1][1] * 0.85f,
        roleColors[1][2] * 0.77f,
    )
    val coolCore = mixRgb(roleColors[3], floatArrayOf(1f, 1f, 0.7f), 0.6f)
    val samples = floatArrayOf(0.1f, 0.35f, 0.6f, 0.9f)
    val warmMean = floatArrayOf(0f, 0f, 0f)
    val coolMean = floatArrayOf(0f, 0f, 0f)
    for (sampleFactor in samples) {
        val warmSample = grad4Cpu(roleColors[3], roleColors[2], roleColors[1], orangeEdge, 0.2351f, 0.5643f, sampleFactor)
        val coolSample = grad4Cpu(coolCore, roleColors[4], roleColors[5], roleColors[6], 0.15f, 0.7931f, sampleFactor)
        for (channel in 0 until 3) {
            warmMean[channel] += warmSample[channel] * 0.25f
            coolMean[channel] += coolSample[channel] * 0.25f
        }
    }
    val mintMix = mixRgb(roleColors[4], roleColors[3], 0.35f)
    val mintHighlight = floatArrayOf(
        (mintMix[0] * 0.92f).coerceIn(0f, 1f),
        (mintMix[1] * 1.05f).coerceIn(0f, 1f),
        (mintMix[2] * 0.95f).coerceIn(0f, 1f),
    )

    val derived = arrayOf(orangeEdge, coolCore, warmMean, coolMean, mintHighlight)
    for (offset in derived.indices) {
        val slot = (roleColors.size + offset) * 3
        val rgb = derived[offset]
        output[slot] = rgb[0]
        output[slot + 1] = rgb[1]
        output[slot + 2] = rgb[2]
    }
    return output
}

private val precomputedPalette: FloatArray by lazy { precomputeStrandsPalette() }

@Stable
internal class StrandsOrbSimulation(initialConfig: StrandsOrbConfig) {
    var clock: Float = 0f
        private set
    var flowPhase: Float = 0f
        private set
    var smoothedFlowSpeed: Float = initialConfig.flowSpeed
        private set
    var pace: Float = 0f
        private set
    var activity: Float = initialConfig.energy.coerceIn(0f, 1f)
        private set
    var smoothedSpeed: Float = initialConfig.speed
        private set
    var smoothedWaviness: Float = initialConfig.waviness
        private set
    var smoothedSpread: Float = initialConfig.spread
        private set
    var burst: Float = 0f
        private set
    var leanX: Float = 0f
        private set
    var leanY: Float = 0f
        private set
    var pulseAmount: Float = 0f
        private set
    var pulseVelocity: Float = 0f
        private set
    var introElapsedSeconds: Float = 0f
        private set
    var introProgress: Float = if (initialConfig.intro) 0f else 1f
        private set

    fun applyReducedMotionStatic(config: StrandsOrbConfig) {
        introProgress = 1f
        introElapsedSeconds = strandsIntroDurationSeconds
        clock = 0.8f
        flowPhase = 0.6f
        leanX = 0f
        leanY = 0f
        pulseAmount = 0f
        pulseVelocity = 0f
        burst = 0f
        activity = config.energy.coerceIn(0f, 1f)
        pace = activity
        smoothedSpeed = config.speed
        smoothedFlowSpeed = config.flowSpeed
        smoothedWaviness = config.waviness
        smoothedSpread = config.spread
    }

    fun triggerPulse(strength: Float = 0.62f, reducedMotion: Boolean = false) {
        if (reducedMotion) {
            return
        }
        pulseVelocity += 3.6f * strength
        burst = min(1.12f, burst + 0.45f * strength)
    }

    fun advance(
        deltaSeconds: Float,
        config: StrandsOrbConfig,
        reducedMotion: Boolean,
    ) {
        if (reducedMotion) {
            applyReducedMotionStatic(config)
            return
        }
        val clampedDelta = if (deltaSeconds.isFinite() && deltaSeconds > 0f) {
            deltaSeconds.coerceIn(0.001f, strandsMaxDeltaSeconds)
        } else {
            strandsDefaultDeltaSeconds
        }

        if (config.intro) {
            introElapsedSeconds = min(strandsIntroDurationSeconds, introElapsedSeconds + clampedDelta)
            val linearIntro = (introElapsedSeconds / strandsIntroDurationSeconds).coerceIn(0f, 1f)
            introProgress = 1f - (1f - linearIntro).toDouble().pow(3.0).toFloat()
        } else {
            introProgress = 1f
        }

        val smoothFactor = 1f - exp((-clampedDelta / 0.45f).toDouble()).toFloat()
        smoothedSpeed += (config.speed - smoothedSpeed) * smoothFactor
        smoothedFlowSpeed += (config.flowSpeed - smoothedFlowSpeed) * smoothFactor
        smoothedWaviness += (config.waviness - smoothedWaviness) * smoothFactor
        smoothedSpread += (config.spread - smoothedSpread) * smoothFactor

        pulseVelocity += (-170f * pulseAmount - 14f * pulseVelocity) * clampedDelta
        pulseAmount += pulseVelocity * clampedDelta
        burst *= exp((-clampedDelta / 0.45f).toDouble()).toFloat()

        val targetActivity = min(1.15f, config.energy.coerceIn(0f, 1f) + burst)
        val activityTau = if (targetActivity > activity) 0.18f else 0.4f
        activity += (targetActivity - activity) * (1f - exp((-clampedDelta / activityTau).toDouble()).toFloat())
        pace += (min(1f, activity) - pace) * (1f - exp((-clampedDelta / 0.7f).toDouble()).toFloat())

        clock += clampedDelta * smoothedSpeed * (0.65f + 1.45f * pace)
        flowPhase += clampedDelta * smoothedFlowSpeed
        leanX = sin((flowPhase * 0.36f).toDouble()).toFloat() * 0.36f
        leanY = cos((flowPhase * 0.48f).toDouble()).toFloat() * 0.28f
    }

    fun writeUniforms(
        widthPx: Float,
        heightPx: Float,
        config: StrandsOrbConfig,
        output: FloatArray,
    ) {
        val level = activity.coerceIn(0f, 1f)
        val appear = smoothstepCpu(0f, 0.35f, introProgress)
        val radiusEff = 0.42f * config.glassSize * (0.94f + 0.06f * introProgress) * (1f + 0.03f * pulseAmount)
        val minDim = max(min(widthPx, heightPx), 1f)
        val pixelSize = 1f / (minDim * max(radiusEff, 0.001f))

        val currentClock = clock.toDouble()
        val sway = 0.78f + 0.42f * pace
        val motionX = (0.24 * sin(0.56 * currentClock) + 0.1 * sin(1.18 * currentClock + 1.1)).toFloat() * sway
        val motionY = 1f + (0.07 * sin(0.74 * currentClock) + 0.035 * sin(1.4 * currentClock + 0.4)).toFloat() * sway
        val motionZ = (0.16 * sin(0.58 * currentClock + 1.6)).toFloat() * sway

        val amp = if (level < 0.65f) {
            0.25f + 0.75f * smoothstepCpu(0f, 0.65f, level)
        } else {
            1f + 0.12f * ((level - 0.65f) / 0.35f)
        }
        val grow = ((amp - 0.25f) / 0.75f).coerceIn(0f, 1.25f)
        val rimGain = config.rim * (1f + 0.4f * level)
        val bumpCenterX = 0.0437f + motionZ + leanX * 0.08f

        val axisC0 = -0.2318f + leanY * 0.06f
        val axisC1 = -0.2394f + leanX * 0.1f
        val axisC2 = 0.2815f * config.amplitude
        val axisC3 = 0.3368f * config.amplitude

        val mintNx = 0.08f + 0.32f * sin((flowPhase * 0.55f).toDouble()).toFloat()
        val mintAxisNy = ((axisC3 * mintNx + axisC2) * mintNx + axisC1) * mintNx + axisC0 + 0.0333f
        val mintScaleYInv = 1f / (0.0544f * (0.7f + 0.3f * min(amp, 1f)))
        val mintGain = 1.4f * config.glow * smoothstepCpu(0f, 0.6f, amp)
        val lightGain = 2.4f * config.intensity * smoothstepCpu(0f, 0.3f, introProgress)

        val refractK = config.refraction.coerceIn(0f, 1.8f)
        val invRefractDenom = 1f / (1f - 0.278f * refractK)

        output[0] = radiusEff
        output[1] = pixelSize
        output[2] = appear
        output[3] = config.opacity

        output[4] = grow
        output[5] = rimGain
        output[6] = flowPhase * 0.92f - motionX
        output[7] = bumpCenterX

        output[8] = axisC0
        output[9] = axisC1
        output[10] = axisC2
        output[11] = axisC3

        output[12] = 0.5324f * config.amplitude * grow * motionY
        output[13] = smoothedSpread * grow
        output[14] = mintNx
        output[15] = mintAxisNy

        output[16] = mintScaleYInv
        output[17] = mintGain
        output[18] = lightGain
        output[19] = 0f

        output[20] = introProgress * 1.6f
        output[21] = refractK
        output[22] = invRefractDenom
        output[23] = smoothedWaviness
    }
}

@RequiresApi(Build.VERSION_CODES.TIRAMISU)
private class StrandsOrbShaderHolder(
    val runtimeShader: RuntimeShader,
    val shaderBrush: ShaderBrush,
)

@RequiresApi(Build.VERSION_CODES.TIRAMISU)
private object StrandsOrbShaderFactory {
    private val compilationLock = Any()
    private var compilationFailed: Boolean = false
    private var pooledHolder: StrandsOrbShaderHolder? = null

    fun checkoutHolder(): StrandsOrbShaderHolder? = synchronized(compilationLock) {
        if (compilationFailed) {
            return null
        }
        pooledHolder?.let { reused ->
            pooledHolder = null
            return reused
        }
        runCatching {
            val shader = RuntimeShader(strandsOrbAgslSource)
            StrandsOrbShaderHolder(
                runtimeShader = shader,
                shaderBrush = ShaderBrush(shader),
            )
        }.onFailure {
            compilationFailed = true
        }.getOrNull()
    }

    fun returnHolder(holder: StrandsOrbShaderHolder) = synchronized(compilationLock) {
        if (!compilationFailed && pooledHolder == null) {
            pooledHolder = holder
        }
    }
}

@Composable
fun StrandsOrb(
    modifier: Modifier = Modifier,
    size: Dp = 196.dp,
    config: StrandsOrbConfig = StrandsOrbConfig(),
    pulseTrigger: Int = 0,
    isVisible: Boolean = true,
) {
    val isInspection = LocalInspectionMode.current
    val reduceMotion = LocalReduceMotion.current || isInspection
    val lifecycleOwner = LocalLifecycleOwner.current

    val simulation = remember {
        StrandsOrbSimulation(config).apply {
            if (reduceMotion) applyReducedMotionStatic(config)
        }
    }
    val currentConfig by rememberUpdatedState(config)
    val frameTickState = remember { mutableLongStateOf(0L) }

    LaunchedEffect(reduceMotion, config) {
        if (reduceMotion) {
            simulation.applyReducedMotionStatic(config)
            frameTickState.longValue += 1L
        }
    }

    var lastPulseTrigger by remember { mutableIntStateOf(pulseTrigger) }
    LaunchedEffect(pulseTrigger) {
        if (pulseTrigger != lastPulseTrigger) {
            lastPulseTrigger = pulseTrigger
            simulation.triggerPulse(reducedMotion = reduceMotion)
        }
    }

    LaunchedEffect(lifecycleOwner, isVisible, reduceMotion) {
        if (!isVisible || reduceMotion) {
            return@LaunchedEffect
        }
        lifecycleOwner.repeatOnLifecycle(Lifecycle.State.RESUMED) {
            var lastFrameNanos = 0L
            while (isActive) {
                val frameNanos = withFrameNanos { it }
                val deltaSeconds = if (lastFrameNanos == 0L) {
                    strandsDefaultDeltaSeconds
                } else {
                    ((frameNanos - lastFrameNanos) / strandsNanosPerSecond).toFloat()
                }
                lastFrameNanos = frameNanos
                simulation.advance(
                    deltaSeconds = deltaSeconds,
                    config = currentConfig,
                    reducedMotion = false,
                )
                frameTickState.longValue = frameNanos
            }
        }
    }

    val decorativeModifier = modifier
        .size(size)
        .clearAndSetSemantics {
            hideFromAccessibility()
        }

    if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU && !isInspection) {
        StrandsOrbAgslHost(
            simulation = simulation,
            configProvider = { currentConfig },
            frameTickProvider = { frameTickState.longValue },
            modifier = decorativeModifier,
        )
    } else {
        StrandsOrbCanvasFallback(
            simulation = simulation,
            configProvider = { currentConfig },
            frameTickProvider = { frameTickState.longValue },
            modifier = decorativeModifier,
        )
    }
}

@RequiresApi(Build.VERSION_CODES.TIRAMISU)
@Composable
private fun StrandsOrbAgslHost(
    simulation: StrandsOrbSimulation,
    configProvider: () -> StrandsOrbConfig,
    frameTickProvider: () -> Long,
    modifier: Modifier,
) {
    var runtimeFailed by remember { mutableStateOf(false) }
    val shaderHolder = remember(runtimeFailed) {
        if (runtimeFailed) null else StrandsOrbShaderFactory.checkoutHolder()
    }
    if (shaderHolder != null) {
        DisposableEffect(shaderHolder) {
            onDispose {
                StrandsOrbShaderFactory.returnHolder(shaderHolder)
            }
        }
    }
    if (shaderHolder == null || runtimeFailed) {
        StrandsOrbCanvasFallback(
            simulation = simulation,
            configProvider = configProvider,
            frameTickProvider = frameTickProvider,
            modifier = modifier,
        )
        return
    }

    val uniformScratch = remember { FloatArray(strandsUniformFloatCount) }
    val paletteBuffer = precomputedPalette
    val paletteUniformNames = remember {
        Array(strandsPaletteColorCount) { index -> "uPal$index" }
    }

    Box(
        modifier = modifier.drawWithCache {
            if (size.width <= 0f || size.height <= 0f) {
                return@drawWithCache onDrawBehind {}
            }
            val runtimeShader = shaderHolder.runtimeShader
            val staticBound = runCatching {
                runtimeShader.setFloatUniform("uResolution", size.width, size.height)
                for (index in 0 until strandsPaletteColorCount) {
                    val base = index * 3
                    runtimeShader.setFloatUniform(
                        paletteUniformNames[index],
                        paletteBuffer[base],
                        paletteBuffer[base + 1],
                        paletteBuffer[base + 2],
                    )
                }
            }.isSuccess

            onDrawBehind {
                if (!staticBound) {
                    runtimeFailed = true
                    return@onDrawBehind
                }
                frameTickProvider()
                val activeConfig = configProvider()
                simulation.writeUniforms(
                    widthPx = size.width,
                    heightPx = size.height,
                    config = activeConfig,
                    output = uniformScratch,
                )
                val frameBound = runCatching {
                    runtimeShader.setFloatUniform(
                        "uParams0",
                        uniformScratch[0],
                        uniformScratch[1],
                        uniformScratch[2],
                        uniformScratch[3],
                    )
                    runtimeShader.setFloatUniform(
                        "uParams1",
                        uniformScratch[4],
                        uniformScratch[5],
                        uniformScratch[6],
                        uniformScratch[7],
                    )
                    runtimeShader.setFloatUniform(
                        "uParams2",
                        uniformScratch[8],
                        uniformScratch[9],
                        uniformScratch[10],
                        uniformScratch[11],
                    )
                    runtimeShader.setFloatUniform(
                        "uParams3",
                        uniformScratch[12],
                        uniformScratch[13],
                        uniformScratch[14],
                        uniformScratch[15],
                    )
                    runtimeShader.setFloatUniform(
                        "uParams4",
                        uniformScratch[16],
                        uniformScratch[17],
                        uniformScratch[18],
                        uniformScratch[19],
                    )
                    runtimeShader.setFloatUniform(
                        "uParams5",
                        uniformScratch[20],
                        uniformScratch[21],
                        uniformScratch[22],
                        uniformScratch[23],
                    )
                }.isSuccess

                if (frameBound) {
                    drawRect(brush = shaderHolder.shaderBrush)
                } else {
                    runtimeFailed = true
                }
            }
        },
    )
}

private class StrandsFallbackPathCache {
    val clipCirclePath: Path = Path()
    val warmRibbonPath: Path = Path()
    val coolRibbonPath: Path = Path()
    val coreRibbonPath: Path = Path()
}

@Composable
private fun StrandsOrbCanvasFallback(
    simulation: StrandsOrbSimulation,
    configProvider: () -> StrandsOrbConfig,
    frameTickProvider: () -> Long,
    modifier: Modifier,
) {
    val paletteColors = strandsPaletteColors
    val pathCache = remember { StrandsFallbackPathCache() }
    val uniformScratch = remember { FloatArray(strandsUniformFloatCount) }
    val axisPointsScratch = remember { FloatArray(49 * 2) }

    Box(
        modifier = modifier.graphicsLayer(compositingStrategy = CompositingStrategy.Offscreen).drawWithCache {
            val side = min(size.width, size.height)
            if (side <= 0f) {
                return@drawWithCache onDrawBehind {}
            }
            val center = Offset(size.width * 0.5f, size.height * 0.5f)
            val baseRadius = side * 0.4368f
            pathCache.clipCirclePath.rewind()
            pathCache.clipCirclePath.addOval(
                Rect(
                    left = center.x - baseRadius,
                    top = center.y - baseRadius,
                    right = center.x + baseRadius,
                    bottom = center.y + baseRadius,
                ),
            )

            val bodyBrush = Brush.verticalGradient(
                0.54f to Color(0xFF0A0A0A),
                0.6525f to Color(0xFF1B1B1B),
                0.765f to Color(0xFF404040),
                0.8775f to Color(0xFF646464),
                0.99f to Color(0xFF757575),
                startY = center.y - baseRadius,
                endY = center.y + baseRadius,
            )
            val fadeMask = Brush.verticalGradient(
                0.54f to Color.White,
                0.6525f to Color.White.copy(alpha = 0.925f),
                0.765f to Color.White.copy(alpha = 0.76f),
                0.8775f to Color.White.copy(alpha = 0.595f),
                0.99f to Color.White.copy(alpha = 0.52f),
                startY = center.y - baseRadius,
                endY = center.y + baseRadius,
            )

            val warmBrush = Brush.horizontalGradient(
                0f to Color.Transparent,
                0.30f to paletteColors[0].copy(alpha = 0.45f),
                0.52f to paletteColors[1].copy(alpha = 0.75f),
                0.67f to paletteColors[2].copy(alpha = 0.46f),
                1f to Color.Transparent,
                startX = center.x - baseRadius,
                endX = center.x + baseRadius,
            )
            val coolBrush = Brush.horizontalGradient(
                0f to Color.Transparent,
                0.25f to paletteColors[5].copy(alpha = 0.48f),
                0.52f to paletteColors[4].copy(alpha = 0.85f),
                0.76f to paletteColors[5].copy(alpha = 0.40f),
                1f to Color.Transparent,
                startX = center.x - baseRadius,
                endX = center.x + baseRadius,
            )
            val coreBrush = Brush.horizontalGradient(
                0f to Color.Transparent,
                0.48f to paletteColors[3],
                1f to Color.Transparent,
                startX = center.x - baseRadius,
                endX = center.x + baseRadius,
            )
            val coreStrokeWidth = max(1.dp.toPx(), side * 0.012f)
            val coreStroke = Stroke(width = coreStrokeWidth, cap = StrokeCap.Round)

            onDrawBehind {
                frameTickProvider()
                val activeConfig = configProvider()
                simulation.writeUniforms(
                    widthPx = size.width,
                    heightPx = size.height,
                    config = activeConfig,
                    output = uniformScratch,
                )
                val appear = uniformScratch[2].coerceIn(0f, 1f)
                val opacity = activeConfig.opacity.coerceIn(0f, 1f) * appear
                if (opacity <= 0.005f) {
                    return@onDrawBehind
                }

                val axisC0 = uniformScratch[8]
                val axisC1 = uniformScratch[9]
                val axisC2 = uniformScratch[10]
                val axisC3 = uniformScratch[11]
                val warmGain = uniformScratch[12]
                val coolSpread = uniformScratch[13]
                val phaseShift = uniformScratch[6]
                val bumpCenterX = uniformScratch[7]
                val waviness = uniformScratch[23]
                val orbScale = side * uniformScratch[0] / baseRadius
                if (orbScale <= 0f) return@onDrawBehind
                val brightness = (uniformScratch[18] / 2.4f).coerceIn(0f, 1f)

                withTransform({
                    scale(scaleX = orbScale, scaleY = orbScale, pivot = center)
                }) {
                    drawCircle(
                        brush = bodyBrush,
                        radius = baseRadius,
                        center = center,
                    )

                    val sampleCount = 48
                    val extent = uniformScratch[20].coerceIn(0f, 1f)
                    pathCache.warmRibbonPath.rewind()
                    pathCache.coolRibbonPath.rewind()
                    pathCache.coreRibbonPath.rewind()

                    for (step in 0..sampleCount) {
                        val normX = (2f * step / sampleCount - 1f) * extent
                        val axisY = ((axisC3 * normX + axisC2) * normX + axisC1) * normX + axisC0
                        val bumpDist = (normX - bumpCenterX) * 1.4537f
                        val warmSpan = 0.02f + max(0f, warmGain * exp(-bumpDist * bumpDist) - 0.14f)
                        val coolPhaseCos = cos(1.5707963f + waviness * (normX + 0.0664f) - phaseShift)
                        val envDist = (normX - 0.0634f) * 1.45497f
                        val envCool = (0.0886f + 0.3f * exp(-envDist * envDist)) * coolSpread
                        val coolSpan = -envCool * tanh(coolPhaseCos * 1.666667f)
                        val endFade = 1f - smoothstepCpu(0.45f, 1f, abs(normX))
                        val screenX = center.x + normX * baseRadius
                        val axisScreenY = center.y - axisY * baseRadius
                        val scratchIndex = step * 2
                        axisPointsScratch[scratchIndex] = screenX
                        axisPointsScratch[scratchIndex + 1] = axisScreenY
                        val warmY = axisScreenY - warmSpan * endFade * baseRadius
                        val coolY = axisScreenY - coolSpan * endFade * baseRadius
                        if (step == 0) {
                            pathCache.warmRibbonPath.moveTo(screenX, warmY)
                            pathCache.coolRibbonPath.moveTo(screenX, coolY)
                            pathCache.coreRibbonPath.moveTo(screenX, axisScreenY)
                        } else {
                            pathCache.warmRibbonPath.lineTo(screenX, warmY)
                            pathCache.coolRibbonPath.lineTo(screenX, coolY)
                            pathCache.coreRibbonPath.lineTo(screenX, axisScreenY)
                        }
                    }
                    for (step in sampleCount downTo 0) {
                        val scratchIndex = step * 2
                        val screenX = axisPointsScratch[scratchIndex]
                        val axisScreenY = axisPointsScratch[scratchIndex + 1]
                        pathCache.warmRibbonPath.lineTo(screenX, axisScreenY)
                        pathCache.coolRibbonPath.lineTo(screenX, axisScreenY)
                    }
                    pathCache.warmRibbonPath.close()
                    pathCache.coolRibbonPath.close()

                    clipPath(path = pathCache.clipCirclePath) {
                        drawPath(
                            path = pathCache.coolRibbonPath,
                            brush = coolBrush,
                            alpha = brightness,
                            blendMode = BlendMode.Screen,
                        )
                        drawPath(
                            path = pathCache.warmRibbonPath,
                            brush = warmBrush,
                            alpha = brightness,
                            blendMode = BlendMode.Screen,
                        )
                        drawPath(
                            path = pathCache.coreRibbonPath,
                            brush = coreBrush,
                            alpha = brightness * 0.85f,
                            style = coreStroke,
                            blendMode = BlendMode.Screen,
                        )
                    }
                    drawRect(brush = fadeMask, alpha = opacity, blendMode = BlendMode.DstIn)
                }
            }
        },
    )
}
