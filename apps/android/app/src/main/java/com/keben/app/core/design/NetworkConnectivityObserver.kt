package com.keben.app.core.design

import android.content.Context
import android.net.ConnectivityManager
import android.net.Network
import android.net.NetworkCapabilities
import android.os.Handler
import android.os.Looper
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.EnterTransition
import androidx.compose.animation.ExitTransition
import androidx.compose.animation.expandVertically
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.shrinkVertically
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.State
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalInspectionMode
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner

private val offlineBannerShape = RoundedCornerShape(16.dp)
private val offlineShieldPoseSize = 34.dp

@Composable
fun rememberIsOnline(): State<Boolean> {
    if (LocalInspectionMode.current) {
        return remember { mutableStateOf(true) }
    }

    val context = LocalContext.current
    val applicationContext = context.applicationContext ?: context
    val lifecycleOwner = LocalLifecycleOwner.current
    val isOnlineState = remember(applicationContext) {
        mutableStateOf(readCurrentOnlineState(applicationContext))
    }

    DisposableEffect(applicationContext, lifecycleOwner) {
        val connectivityManager = runCatching {
            applicationContext.getSystemService(ConnectivityManager::class.java)
        }.getOrNull()
        if (connectivityManager == null) {
            isOnlineState.value = true
            return@DisposableEffect onDispose {}
        }

        val mainHandler = Handler(Looper.getMainLooper())
        var isDisposed = false
        var activeDefaultNetwork: Network? = null

        val networkCallback = object : ConnectivityManager.NetworkCallback() {
            override fun onAvailable(network: Network) {
                mainHandler.post {
                    if (!isDisposed) {
                        activeDefaultNetwork = network
                    }
                }
            }

            override fun onCapabilitiesChanged(
                network: Network,
                networkCapabilities: NetworkCapabilities,
            ) {
                val hasValidatedInternet = networkCapabilities.hasValidatedInternet()
                mainHandler.post {
                    if (!isDisposed) {
                        activeDefaultNetwork = network
                        isOnlineState.value = hasValidatedInternet
                    }
                }
            }

            override fun onLost(network: Network) {
                mainHandler.post {
                    if (!isDisposed && (activeDefaultNetwork == null || activeDefaultNetwork == network)) {
                        activeDefaultNetwork = null
                        isOnlineState.value = readCurrentOnlineState(
                            connectivityManager = connectivityManager,
                            excludedNetwork = network,
                        )
                    }
                }
            }

            override fun onUnavailable() {
                mainHandler.post {
                    if (!isDisposed) {
                        activeDefaultNetwork = null
                        isOnlineState.value = false
                    }
                }
            }
        }

        val lifecycleObserver = LifecycleEventObserver { _, event ->
            if (event == Lifecycle.Event.ON_RESUME && !isDisposed) {
                isOnlineState.value = readCurrentOnlineState(connectivityManager)
            }
        }
        lifecycleOwner.lifecycle.addObserver(lifecycleObserver)

        val isRegistered = try {
            connectivityManager.registerDefaultNetworkCallback(networkCallback)
            true
        } catch (_: SecurityException) {
            isOnlineState.value = true
            false
        } catch (_: RuntimeException) {
            isOnlineState.value = true
            false
        }

        if (isRegistered) {
            isOnlineState.value = readCurrentOnlineState(connectivityManager)
        }

        onDispose {
            isDisposed = true
            mainHandler.removeCallbacksAndMessages(null)
            lifecycleOwner.lifecycle.removeObserver(lifecycleObserver)
            if (isRegistered) {
                runCatching {
                    connectivityManager.unregisterNetworkCallback(networkCallback)
                }
            }
        }
    }

    return isOnlineState
}

@Composable
fun GlobalOfflineBanner(
    isOffline: Boolean,
    modifier: Modifier = Modifier,
    applyTopSafeInsets: Boolean = false,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val isHighContrast = KeBenTheme.isHighContrast
    val reduceMotion = LocalReduceMotion.current

    val enterTransition = if (reduceMotion) {
        EnterTransition.None
    } else {
        fadeIn(animationSpec = AppMotion.feedbackTween()) +
            expandVertically(
                animationSpec = AppMotion.gentleSpring(),
                expandFrom = Alignment.Top,
            )
    }
    val exitTransition = if (reduceMotion) {
        ExitTransition.None
    } else {
        fadeOut(animationSpec = AppMotion.feedbackTween()) +
            shrinkVertically(
                animationSpec = AppMotion.gentleSpring(),
                shrinkTowards = Alignment.Top,
            )
    }

    val borderWidth = if (isHighContrast) 1.5.dp else 1.dp
    val borderAlpha = if (isHighContrast) 0.60f else 0.32f
    val washAlpha = if (isHighContrast) 0.14f else 0.08f

    AnimatedVisibility(
        visible = isOffline,
        modifier = modifier,
        enter = enterTransition,
        exit = exitTransition,
    ) {
        val surfaceModifier = if (applyTopSafeInsets) {
            Modifier
                .fillMaxWidth()
                .windowInsetsPadding(
                    WindowInsets.safeDrawing.only(WindowInsetsSides.Top + WindowInsetsSides.Horizontal),
                )
        } else {
            Modifier.fillMaxWidth()
        }
        Surface(
            modifier = surfaceModifier
                .padding(horizontal = AppLayout.compactHorizontal, vertical = 6.dp)
                .semantics(mergeDescendants = true) {
                    liveRegion = LiveRegionMode.Polite
                },
            shape = offlineBannerShape,
            color = colors.cardBackground,
            contentColor = colors.textPrimary,
            border = BorderStroke(borderWidth, colors.statusWarning.copy(alpha = borderAlpha)),
            shadowElevation = 0.dp,
            tonalElevation = 0.dp,
        ) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .background(colors.statusWarning.copy(alpha = washAlpha))
                    .padding(horizontal = 14.dp, vertical = 10.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                ShieldPose(
                    pose = ShieldPoseKind.UMBRELLA,
                    size = offlineShieldPoseSize,
                )
                Column(
                    modifier = Modifier.weight(1f),
                    verticalArrangement = Arrangement.spacedBy(2.dp),
                ) {
                    Text(
                        text = "Đang ngoại tuyến",
                        style = typography.detailSemibold,
                        color = colors.textPrimary,
                    )
                    Text(
                        text = "Một số cập nhật sẽ tiếp tục khi có mạng trở lại.",
                        style = typography.caption,
                        color = colors.textSecondary,
                    )
                }
            }
        }
    }
}

private fun readCurrentOnlineState(context: Context): Boolean {
    val connectivityManager = runCatching {
        context.getSystemService(ConnectivityManager::class.java)
    }.getOrNull() ?: return true
    return readCurrentOnlineState(connectivityManager)
}

private fun readCurrentOnlineState(
    connectivityManager: ConnectivityManager,
    excludedNetwork: Network? = null,
): Boolean {
    return try {
        val activeNetwork = connectivityManager.activeNetwork ?: return false
        if (excludedNetwork != null && activeNetwork == excludedNetwork) {
            return false
        }
        val capabilities = connectivityManager.getNetworkCapabilities(activeNetwork) ?: return false
        capabilities.hasValidatedInternet()
    } catch (_: SecurityException) {
        true
    } catch (_: RuntimeException) {
        true
    }
}

private fun NetworkCapabilities.hasValidatedInternet(): Boolean {
    return hasCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET) &&
        hasCapability(NetworkCapabilities.NET_CAPABILITY_VALIDATED)
}
