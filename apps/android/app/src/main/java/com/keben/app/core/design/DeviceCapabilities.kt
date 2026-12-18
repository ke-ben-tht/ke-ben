package com.keben.app.core.design

import android.content.Context
import android.content.pm.PackageManager
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import com.keben.app.R

object DeviceCapabilities {
    fun supportsQrScanning(context: Context): Boolean {
        return runCatching {
            val packageManager = context.packageManager ?: return false
            packageManager.hasSystemFeature(PackageManager.FEATURE_CAMERA_ANY)
        }.getOrDefault(false)
    }
}

@Composable
fun DesktopQrUnavailableNotice(
    modifier: Modifier = Modifier,
) {
    NoticeBanner(
        message = "Thiết bị này không có camera để quét mã QR. Bạn vẫn có thể nhập trực tiếp mã kết bạn.",
        tint = KeBenTheme.colors.statusInfo,
        iconRes = R.drawable.ic_keben_info,
        modifier = modifier,
    )
}
