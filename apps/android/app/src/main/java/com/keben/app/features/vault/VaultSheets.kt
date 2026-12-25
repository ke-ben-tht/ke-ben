package com.keben.app.features.vault

import android.app.Activity
import android.content.ActivityNotFoundException
import android.content.ClipData
import android.content.Context
import android.content.ContextWrapper
import android.content.Intent
import android.graphics.Bitmap
import android.net.Uri
import android.os.Build
import android.provider.OpenableColumns
import android.provider.Settings
import android.view.ViewGroup
import android.webkit.MimeTypeMap
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.PickVisualMediaRequest
import androidx.activity.result.contract.ActivityResultContracts
import androidx.annotation.DrawableRes
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.EnterTransition
import androidx.compose.animation.ExitTransition
import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.expandVertically
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.shrinkVertically
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Check
import androidx.compose.material.icons.rounded.KeyboardArrowDown
import androidx.compose.material.icons.rounded.KeyboardArrowUp
import androidx.compose.material.icons.rounded.PlayArrow
import androidx.compose.material.icons.rounded.Settings
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.BottomSheetDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.ModalBottomSheetProperties
import androidx.compose.material3.SheetValue
import androidx.compose.material3.Surface
import androidx.compose.material3.Switch
import androidx.compose.material3.SwitchDefaults
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.compose.ui.window.SecureFlagPolicy
import androidx.core.content.FileProvider
import androidx.fragment.app.FragmentActivity
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.media3.common.MediaItem
import androidx.media3.common.PlaybackException
import androidx.media3.common.Player
import androidx.media3.exoplayer.ExoPlayer
import androidx.media3.ui.PlayerView
import com.keben.app.R
import com.keben.app.app.AppState
import com.keben.app.app.ApplyWindowSecureFlag
import com.keben.app.core.design.AppCard
import com.keben.app.core.design.AppHaptics
import com.keben.app.core.design.AppInputField
import com.keben.app.core.design.AppLayout
import com.keben.app.core.design.AppMotion
import com.keben.app.core.design.HotlineFallbackDialog
import com.keben.app.core.design.KeBenTheme
import com.keben.app.core.design.LocalKeBenColors
import com.keben.app.core.design.LocalReduceMotion
import com.keben.app.core.design.NoticeBanner
import com.keben.app.core.design.ProminentCapsuleButton
import com.keben.app.core.design.ProtectedEvidenceImage
import com.keben.app.core.design.RateLimitCountdownBanner
import com.keben.app.core.design.SecondaryCapsuleButton
import com.keben.app.core.design.StableList
import com.keben.app.core.design.ShieldPose
import com.keben.app.core.design.ShieldPoseKind
import com.keben.app.core.design.StatusToastData
import com.keben.app.core.design.StatusToastHost
import com.keben.app.core.design.StatusToastTone
import com.keben.app.core.design.horizontalShake
import com.keben.app.core.design.keBenColors
import com.keben.app.core.design.launchHotlineDial
import com.keben.app.core.media.MediaBitmapSupport
import com.keben.app.core.models.CaseCategory
import com.keben.app.core.models.CaseItem
import com.keben.app.core.models.CaseLane
import com.keben.app.core.models.CaseStatus
import com.keben.app.core.models.CaseTextFormat
import com.keben.app.core.networking.ApiError
import com.keben.app.core.security.AesGcmCrypto
import com.keben.app.core.security.BiometricAuthenticator
import com.keben.app.core.security.BiometricOutcome
import com.keben.app.core.security.PrivateClipboard
import com.keben.app.features.cases.CaseEvidenceSupport
import java.io.ByteArrayOutputStream
import java.io.File
import java.io.FileInputStream
import java.io.FileOutputStream
import java.io.IOException
import java.security.MessageDigest
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.util.Arrays
import java.util.Locale
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.delay
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

internal const val VAULT_PIN_MIN_LENGTH = 4
internal const val VAULT_PIN_MAX_LENGTH = 12
internal const val VAULT_LOCKOUT_POLL_INTERVAL_MS = 1_000L
internal const val VAULT_ACCESSIBILITY_FONT_SCALE = 1.5f
private const val VAULT_DETAIL_IMAGE_MAX_DIMENSION = 1200
private const val VAULT_CARD_BLUR_DIMENSION = 420
private const val VAULT_PICKER_BLUR_DIMENSION = 160
private const val VAULT_DRAFT_PREVIEW_DIMENSION = 640
private const val VAULT_NOTE_COUNTER_THRESHOLD = 50
private const val VAULT_SHARE_DIRECTORY_NAME = "vault_share"
private const val VAULT_HOTLINE_NUMBER = "111"
private const val VAULT_CASES_CACHE_MAX_AGE_MS = 10_000L
private const val VAULT_GENERIC_ERROR = "Đã có lỗi xảy ra. Vui lòng thử lại."

internal val vaultCommonPlatforms: List<String> = listOf(
    "Zalo",
    "Facebook",
    "TikTok",
    "Instagram",
    "Tin nhắn",
    "Ngoài đời",
)

private val allowedBackendAttachmentMimeTypes: Set<String> = setOf(
    "image/jpeg",
    "image/png",
    "image/webp",
    "image/gif",
    "image/heic",
    "image/heif",
    "video/mp4",
    "video/quicktime",
    "video/webm",
    "video/x-m4v",
    "audio/mpeg",
    "audio/mp4",
    "audio/wav",
    "audio/webm",
    "application/pdf",
    "application/octet-stream",
    "text/plain",
)

internal sealed class VaultPlatformSelection {
    data object None : VaultPlatformSelection()

    data class Preset(val name: String) : VaultPlatformSelection()

    data object Custom : VaultPlatformSelection()

    companion object {
        fun fromPlatform(rawPlatform: String): Pair<VaultPlatformSelection, String> {
            val trimmed = rawPlatform.trim()
            if (trimmed.isEmpty()) {
                return None to ""
            }
            if (trimmed in vaultCommonPlatforms) {
                return Preset(trimmed) to ""
            }
            return Custom to trimmed
        }
    }
}

private data class StagedVaultPickedMedia(
    val bytes: ByteArray?,
    val sourceUri: Uri? = null,
    val posterJpegBytes: ByteArray? = null,
    val sha256Hex: String,
    val byteCount: Long,
    val mimeType: String,
    val filename: String,
    val isVideo: Boolean,
    val clearPreview: ImageBitmap?,
    val blurredPreview: ImageBitmap?,
    val exceedsServerLimit: Boolean,
)

private data class BlockedSensitiveResult(
    val sha256: String,
    val note: String,
    val isVideo: Boolean,
)

internal sealed class SingleItemMetadataCandidate {
    data class SensitiveMedia(val caseItem: CaseItem) : SingleItemMetadataCandidate()

    data class Oversized(val caseItem: CaseItem) : SingleItemMetadataCandidate()

    data class UnsupportedFormat(val caseItem: CaseItem) : SingleItemMetadataCandidate()
}

internal fun resolveImmediateSingleItemMetadataCandidate(
    item: VaultItem,
    targetCase: CaseItem,
): SingleItemMetadataCandidate? {
    if (targetCase.category == CaseCategory.SENSITIVE_MEDIA) {
        return SingleItemMetadataCandidate.SensitiveMedia(targetCase)
    }
    val normalizedItemMime = item.mimeType.substringBefore(';').trim().lowercase(Locale.ROOT)
    if (item.isVideo && !CaseEvidenceSupport.isSupportedUploadVideoMime(normalizedItemMime)) {
        return SingleItemMetadataCandidate.UnsupportedFormat(targetCase)
    }
    val knownByteSize = item.byteSize
    if (item.isVideo && knownByteSize != null && knownByteSize > EvidenceVaultStore.MAX_SERVER_UPLOAD_BYTES.toLong()) {
        return SingleItemMetadataCandidate.Oversized(targetCase)
    }
    return null
}

private sealed class PdfPackMetadataCandidate {
    data class SensitiveMedia(val caseItem: CaseItem) : PdfPackMetadataCandidate()

    data class Oversized(
        val caseItem: CaseItem,
        val byteCount: Long,
        val sha256: String,
    ) : PdfPackMetadataCandidate()
}

private data class PickedUriMetadata(
    val declaredMime: String?,
    val extension: String,
)

internal data class PickedStreamResult(
    val sha256Hex: String,
    val byteCount: Long,
    val sniffedMime: String?,
    val capturedBytes: ByteArray?,
)

internal object VaultFormatters {
    private val vietnameseLocale: Locale = Locale.forLanguageTag("vi-VN")
    private val displayDateFormatter: DateTimeFormatter =
        DateTimeFormatter.ofPattern("dd/MM/yyyy HH:mm", vietnameseLocale)

    fun displayDate(isoTimestamp: String): String {
        val parsed = CaseTextFormat.parseTimestamp(isoTimestamp) ?: return isoTimestamp
        return displayDateFormatter.format(parsed.atZone(ZoneId.systemDefault()))
    }

    fun friendlyMediaTypeLabel(mimeType: String): String {
        val base = mimeType.substringBefore(';').trim().lowercase(Locale.ROOT)
        return when (base) {
            "video/quicktime" -> "Video MOV"
            "video/mp4" -> "Video MP4"
            "video/webm" -> "Video WebM"
            "video/x-m4v" -> "Video M4V"
            "video/3gpp" -> "Video 3GP"
            "video/x-matroska" -> "Video MKV"
            "image/jpeg", "image/jpg" -> "Ảnh JPEG"
            "image/png" -> "Ảnh PNG"
            "image/heic", "image/heif" -> "Ảnh HEIC"
            "image/webp" -> "Ảnh WebP"
            "image/gif" -> "Ảnh GIF"
            "application/pdf" -> "Tài liệu PDF"
            else -> when {
                base.startsWith("video/") -> "Tệp video"
                base.startsWith("image/") -> "Tệp ảnh"
                else -> "Tệp đính kèm"
            }
        }
    }

    fun sanitizedMetadataMimeType(raw: String): String {
        val normalized = raw.substringBefore(';').trim().lowercase(Locale.ROOT)
        return if (normalized in allowedBackendAttachmentMimeTypes) {
            normalized
        } else {
            "application/octet-stream"
        }
    }
}

internal fun filterVaultPinDigits(
    raw: String,
    maxLength: Int = VAULT_PIN_MAX_LENGTH,
): String {
    val builder = StringBuilder(minOf(raw.length, maxLength))
    for (character in raw) {
        if (character in '0'..'9') {
            builder.append(character)
            if (builder.length >= maxLength) {
                break
            }
        }
    }
    return builder.toString()
}

internal fun Context.findVaultHostFragmentActivity(): FragmentActivity? {
    var current: Context? = this
    while (current is ContextWrapper) {
        if (current is FragmentActivity) {
            return current
        }
        current = current.baseContext
    }
    return current as? FragmentActivity
}

internal fun resolveVaultErrorMessage(
    error: Throwable,
    appState: AppState? = null,
): String {
    return when (error) {
        is VaultError -> error.message
        is ApiError -> error.message
        is IOException -> appState?.networkErrorMessage(error)
            ?: "Không thể kết nối tới máy chủ. Kiểm tra mạng rồi thử lại."
        else -> error.message?.takeIf { text -> text.isNotBlank() } ?: VAULT_GENERIC_ERROR
    }
}

internal fun resolveInvalidVaultPinMessage(vault: EvidenceVaultStore): String {
    val remaining = vault.remainingPinAttemptsBeforeLockout()
    return if (remaining != null && remaining in 1..2) {
        "Mã PIN không đúng. Còn $remaining lần thử trước khi tạm khóa."
    } else {
        "Mã PIN không đúng. Vui lòng thử lại."
    }
}

internal fun openAndroidSecuritySettings(context: Context) {
    val securityIntent = Intent(Settings.ACTION_SECURITY_SETTINGS).apply {
        addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
    }
    try {
        context.startActivity(securityIntent)
        return
    } catch (_: ActivityNotFoundException) {
    } catch (_: SecurityException) {
    }

    val fallbackIntent = Intent(Settings.ACTION_SETTINGS).apply {
        addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
    }
    try {
        context.startActivity(fallbackIntent)
    } catch (_: ActivityNotFoundException) {
    } catch (_: SecurityException) {
    }
}

internal fun deleteVaultTemporaryFileAsync(file: File?) {
    if (file == null) {
        return
    }
    try {
        if (file.exists()) {
            file.delete()
        }
    } catch (_: Exception) {
    }
}

internal fun cleanupSharedVaultPdfDirectory(context: Context) {
    val shareDirectory = File(context.cacheDir, VAULT_SHARE_DIRECTORY_NAME)
    if (!shareDirectory.exists() || !shareDirectory.isDirectory) {
        return
    }
    val files = shareDirectory.listFiles() ?: return
    for (file in files) {
        if (
            file.isFile &&
            file.name.startsWith("KeBen-BangChung-") &&
            (file.name.endsWith(".pdf") || file.name.endsWith(".tmp"))
        ) {
            try {
                file.delete()
            } catch (_: Exception) {
            }
        }
    }
}

internal suspend fun shareVaultPdfFile(
    context: Context,
    exportedFile: File,
    vault: EvidenceVaultStore? = null,
): File {
    val shareFile = try {
        withContext(Dispatchers.IO) {
            val activeContext = currentCoroutineContext()
            val shareDirectory = File(context.cacheDir, VAULT_SHARE_DIRECTORY_NAME)
            if (!shareDirectory.exists()) {
                shareDirectory.mkdirs()
            }
            val canonicalShareDir = shareDirectory.canonicalFile
            val canonicalParent = exportedFile.canonicalFile.parentFile
            if (canonicalParent != null && canonicalParent == canonicalShareDir) {
                if (!activeContext.isActive) {
                    vault?.unregisterActiveTempFile(exportedFile)
                    deleteVaultTemporaryFileAsync(exportedFile)
                    throw CancellationException()
                }
                vault?.registerActiveTempFile(exportedFile)
                exportedFile
            } else {
                val destination = File(shareDirectory, exportedFile.name)
                vault?.registerActiveTempFile(destination)
                try {
                    FileInputStream(exportedFile).use { input ->
                        FileOutputStream(destination).use { output ->
                            input.copyTo(output)
                            output.flush()
                        }
                    }
                    if (!activeContext.isActive) {
                        vault?.unregisterActiveTempFile(destination)
                        deleteVaultTemporaryFileAsync(destination)
                        throw CancellationException()
                    }
                    destination
                } catch (error: Throwable) {
                    vault?.unregisterActiveTempFile(destination)
                    deleteVaultTemporaryFileAsync(destination)
                    throw error
                } finally {
                    vault?.unregisterActiveTempFile(exportedFile)
                    deleteVaultTemporaryFileAsync(exportedFile)
                }
            }
        }
    } catch (cancellation: CancellationException) {
        withContext(NonCancellable + Dispatchers.IO) {
            vault?.unregisterActiveTempFile(exportedFile)
            deleteVaultTemporaryFileAsync(exportedFile)
            val possibleDestination = File(
                File(context.cacheDir, VAULT_SHARE_DIRECTORY_NAME),
                exportedFile.name,
            )
            vault?.unregisterActiveTempFile(possibleDestination)
            deleteVaultTemporaryFileAsync(possibleDestination)
        }
        throw cancellation
    }

    return try {
        withContext(Dispatchers.Main.immediate) {
            val uri = FileProvider.getUriForFile(
                context,
                "${context.packageName}.fileprovider",
                shareFile,
            )
            val shareIntent = Intent(Intent.ACTION_SEND).apply {
                type = "application/pdf"
                putExtra(Intent.EXTRA_STREAM, uri)
                clipData = ClipData.newUri(context.contentResolver, shareFile.name, uri)
                addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
            }
            val chooserIntent = Intent.createChooser(shareIntent, "Chia sẻ gói bằng chứng PDF").apply {
                if (context !is Activity) {
                    addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
                }
            }
            context.startActivity(chooserIntent)
            shareFile
        }
    } catch (cancellation: CancellationException) {
        withContext(NonCancellable + Dispatchers.IO) {
            vault?.unregisterActiveTempFile(shareFile)
            deleteVaultTemporaryFileAsync(shareFile)
        }
        throw cancellation
    } catch (error: ActivityNotFoundException) {
        withContext(NonCancellable + Dispatchers.IO) {
            vault?.unregisterActiveTempFile(shareFile)
            deleteVaultTemporaryFileAsync(shareFile)
        }
        throw IllegalStateException("Không tìm thấy ứng dụng hỗ trợ chia sẻ tệp PDF.", error)
    } catch (error: SecurityException) {
        withContext(NonCancellable + Dispatchers.IO) {
            vault?.unregisterActiveTempFile(shareFile)
            deleteVaultTemporaryFileAsync(shareFile)
        }
        throw IllegalStateException("Không có quyền chia sẻ tệp PDF trên thiết bị này.", error)
    } catch (error: IllegalArgumentException) {
        withContext(NonCancellable + Dispatchers.IO) {
            vault?.unregisterActiveTempFile(shareFile)
            deleteVaultTemporaryFileAsync(shareFile)
        }
        throw IllegalStateException("Không thể tạo liên kết chia sẻ tệp PDF.", error)
    } catch (error: Throwable) {
        withContext(NonCancellable + Dispatchers.IO) {
            vault?.unregisterActiveTempFile(shareFile)
            deleteVaultTemporaryFileAsync(shareFile)
        }
        throw error
    }
}

@Composable
internal fun VaultPdfShareConfirmationDialog(
    onConfirm: () -> Unit,
    onDismiss: () -> Unit,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

    AlertDialog(
        onDismissRequest = onDismiss,
        shape = RoundedCornerShape(AppLayout.cardCornerRadius),
        containerColor = colors.cardBackground,
        titleContentColor = colors.textPrimary,
        textContentColor = colors.textSecondary,
        title = {
            Text(
                text = "Xuất tệp PDF không mã hóa?",
                style = typography.title3,
                color = colors.textPrimary,
            )
        },
        text = {
            Text(
                text = "Tệp PDF xuất ra không còn được mã hóa bằng Két và có thể xem được khi chia sẻ sang ứng dụng khác.",
                style = typography.subheadline,
                color = colors.textSecondary,
            )
        },
        confirmButton = {
            TextButton(onClick = onConfirm) {
                Text(
                    text = "Tiếp tục xuất PDF",
                    style = typography.action,
                    color = colors.accentText,
                )
            }
        },
        dismissButton = {
            TextButton(onClick = onDismiss) {
                Text(
                    text = "Hủy",
                    style = typography.bodyMedium,
                    color = colors.textSecondary,
                )
            }
        },
    )
}

@Composable
internal fun VaultForgotPinDialog(
    canUseBiometrics: Boolean,
    biometricLabel: String,
    onOpenSettings: () -> Unit,
    onDismiss: () -> Unit,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val message = if (canUseBiometrics) {
        "Bạn có thể mở Két bằng $biometricLabel, sau đó vào Cài đặt → Bảo mật để đổi hoặc xóa mã PIN."
    } else {
        "Mã PIN Két chỉ được lưu mã hóa trên thiết bị này nên không thể khôi phục từ xa. Hãy bật khóa màn hình hoặc sinh trắc học trong Cài đặt Android, hoặc nhớ lại mã PIN đã tạo để mở Két."
    }

    AlertDialog(
        onDismissRequest = onDismiss,
        shape = RoundedCornerShape(AppLayout.cardCornerRadius),
        containerColor = colors.cardBackground,
        titleContentColor = colors.textPrimary,
        textContentColor = colors.textSecondary,
        title = {
            Text(
                text = "Quên mã PIN Két?",
                style = typography.title3,
                color = colors.textPrimary,
            )
        },
        text = {
            Text(
                text = message,
                style = typography.subheadline,
                color = colors.textSecondary,
            )
        },
        confirmButton = {
            if (!canUseBiometrics) {
                TextButton(
                    onClick = {
                        onDismiss()
                        onOpenSettings()
                    },
                ) {
                    Text(
                        text = "Mở Cài đặt",
                        style = typography.action,
                        color = colors.accentText,
                    )
                }
            } else {
                TextButton(onClick = onDismiss) {
                    Text(
                        text = "Đã hiểu",
                        style = typography.action,
                        color = colors.accentText,
                    )
                }
            }
        },
        dismissButton = if (!canUseBiometrics) {
            {
                TextButton(onClick = onDismiss) {
                    Text(
                        text = "Đã hiểu",
                        style = typography.bodyMedium,
                        color = colors.textSecondary,
                    )
                }
            }
        } else {
            null
        },
    )
}

@Composable
internal fun VaultBiometricsRequiredRecoverySection(
    onOpenSettings: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors

    Column(
        modifier = modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        NoticeBanner(
            message = "Két đã có dữ liệu được bảo vệ. Hãy bật lại sinh trắc học trong Cài đặt thiết bị để mở khóa Két.",
            tint = colors.statusWarning,
            iconRes = R.drawable.ic_keben_lock,
        )

        SecondaryCapsuleButton(
            text = "Mở Cài đặt",
            onClick = onOpenSettings,
            modifier = Modifier.fillMaxWidth(),
            leadingIcon = {
                Icon(
                    imageVector = Icons.Rounded.Settings,
                    contentDescription = null,
                    modifier = Modifier.size(18.dp),
                )
            },
        )
    }
}

@Composable
internal fun VaultPinSetupForm(
    vault: EvidenceVaultStore,
    onErrorChange: (String?) -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val view = LocalView.current
    val focusManager = LocalFocusManager.current
    val lifecycleOwner = LocalLifecycleOwner.current
    val coroutineScope = rememberCoroutineScope()
    val currentOnErrorChange by rememberUpdatedState(onErrorChange)

    var newPin by remember { mutableStateOf("") }
    var confirmPin by remember { mutableStateOf("") }
    var showNewPin by remember { mutableStateOf(false) }
    var showConfirmPin by remember { mutableStateOf(false) }
    var isCreatingPin by remember { mutableStateOf(false) }

    val cleanPin = newPin.trim()
    val cleanConfirm = confirmPin.trim()
    val isReadyToSubmit = !isCreatingPin &&
        cleanPin.length in VAULT_PIN_MIN_LENGTH..VAULT_PIN_MAX_LENGTH &&
        cleanConfirm == cleanPin

    fun submitCreatePin() {
        if (isCreatingPin) {
            return
        }
        focusManager.clearFocus()
        if (cleanPin.length !in VAULT_PIN_MIN_LENGTH..VAULT_PIN_MAX_LENGTH) {
            AppHaptics.error(view)
            currentOnErrorChange(VaultError.InvalidPinFormat.message)
            return
        }
        if (cleanPin != cleanConfirm) {
            AppHaptics.error(view)
            currentOnErrorChange("Hai lần nhập mã PIN chưa khớp.")
            return
        }
        isCreatingPin = true
        currentOnErrorChange(null)
        coroutineScope.launch {
            try {
                vault.setupPinAndUnlock(cleanPin)
                newPin = ""
                confirmPin = ""
                showNewPin = false
                showConfirmPin = false
                currentOnErrorChange(null)
                AppHaptics.success(view)
            } catch (cancellation: CancellationException) {
                throw cancellation
            } catch (error: Exception) {
                AppHaptics.error(view)
                currentOnErrorChange(resolveVaultErrorMessage(error))
            } finally {
                isCreatingPin = false
            }
        }
    }

    DisposableEffect(lifecycleOwner) {
        val observer = LifecycleEventObserver { _, event ->
            if (event == Lifecycle.Event.ON_PAUSE || event == Lifecycle.Event.ON_STOP) {
                showNewPin = false
                showConfirmPin = false
                newPin = ""
                confirmPin = ""
                focusManager.clearFocus(force = true)
            }
        }
        lifecycleOwner.lifecycle.addObserver(observer)
        onDispose {
            lifecycleOwner.lifecycle.removeObserver(observer)
        }
    }

    Column(
        modifier = modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        Text(
            text = "Thiết bị chưa bật sinh trắc học. Tạo mã PIN (4–12 chữ số) để bảo vệ và mở Két.",
            style = typography.detail,
            color = colors.textSecondary,
            textAlign = TextAlign.Center,
            modifier = Modifier.fillMaxWidth(),
        )

        VaultPinInputField(
            value = newPin,
            onValueChange = { rawValue ->
                val digits = filterVaultPinDigits(rawValue)
                if (digits != newPin) {
                    newPin = digits
                }
                currentOnErrorChange(null)
            },
            placeholder = "Tạo mã PIN Két (4–12 chữ số)",
            isVisible = showNewPin,
            onToggleVisibility = { showNewPin = !showNewPin },
            visibilityLabel = if (showNewPin) "Ẩn mã PIN mới" else "Hiện mã PIN mới",
            enabled = !isCreatingPin,
            isError = false,
            imeAction = ImeAction.Next,
            onDone = {},
        )

        Text(
            text = "${cleanPin.length}/$VAULT_PIN_MAX_LENGTH chữ số (cần 4–12)",
            style = typography.caption.copy(fontFeatureSettings = "tnum"),
            color = if (cleanPin.length >= VAULT_PIN_MIN_LENGTH) {
                colors.statusPositive
            } else {
                colors.textSecondary
            },
        )

        VaultPinInputField(
            value = confirmPin,
            onValueChange = { rawValue ->
                val digits = filterVaultPinDigits(rawValue)
                if (digits != confirmPin) {
                    confirmPin = digits
                }
                currentOnErrorChange(null)
            },
            placeholder = "Nhập lại mã PIN",
            isVisible = showConfirmPin,
            onToggleVisibility = { showConfirmPin = !showConfirmPin },
            visibilityLabel = if (showConfirmPin) "Ẩn xác nhận mã PIN" else "Hiện xác nhận mã PIN",
            enabled = !isCreatingPin,
            isError = cleanConfirm.isNotEmpty() && cleanConfirm != cleanPin,
            imeAction = ImeAction.Done,
            onDone = {
                if (isReadyToSubmit) {
                    submitCreatePin()
                }
            },
        )

        if (cleanConfirm.isNotEmpty() && cleanConfirm != cleanPin) {
            Text(
                text = "Hai lần nhập mã PIN chưa khớp.",
                style = typography.caption,
                color = colors.statusCritical,
            )
        }

        ProminentCapsuleButton(
            text = if (isCreatingPin) "Đang tạo mã PIN…" else "Tạo mã PIN và mở khóa",
            onClick = { submitCreatePin() },
            enabled = isReadyToSubmit,
            loading = isCreatingPin,
            modifier = Modifier.fillMaxWidth(),
        )
    }
}

@Composable
internal fun VaultPinInputField(
    value: String,
    onValueChange: (String) -> Unit,
    placeholder: String,
    isVisible: Boolean,
    onToggleVisibility: () -> Unit,
    visibilityLabel: String,
    enabled: Boolean,
    isError: Boolean,
    imeAction: ImeAction,
    onDone: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors

    AppInputField(
        value = value,
        onValueChange = onValueChange,
        placeholder = placeholder,
        modifier = modifier
            .fillMaxWidth()
            .semantics {
                contentDescription = placeholder
            },
        singleLine = true,
        enabled = enabled,
        isError = isError,
        visualTransformation = if (isVisible) {
            VisualTransformation.None
        } else {
            PasswordVisualTransformation()
        },
        keyboardOptions = KeyboardOptions(
            keyboardType = KeyboardType.NumberPassword,
            imeAction = imeAction,
            autoCorrectEnabled = false,
        ),
        keyboardActions = KeyboardActions(
            onDone = { onDone() },
        ),
        trailingIcon = {
            IconButton(
                onClick = onToggleVisibility,
                enabled = enabled,
                modifier = Modifier.size(AppLayout.minTouchTarget),
            ) {
                Icon(
                    painter = painterResource(
                        id = if (isVisible) R.drawable.ic_keben_eye_off else R.drawable.ic_keben_eye,
                    ),
                    contentDescription = visibilityLabel,
                    tint = if (enabled) colors.textSecondary else colors.textTertiary,
                    modifier = Modifier.size(20.dp),
                )
            }
        },
    )
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun AddEvidenceSheet(
    vault: EvidenceVaultStore,
    onDismiss: () -> Unit,
    onSaved: () -> Unit,
    onTriggerSensitiveRedReport: (sha256: String, note: String) -> Unit,
    modifier: Modifier = Modifier,
    onSensitiveBlocked: (sha256: String, note: String) -> Unit = { _, _ -> },
) {
    val context = LocalContext.current
    val view = LocalView.current
    val focusManager = LocalFocusManager.current
    val keyboardController = LocalSoftwareKeyboardController.current
    val lifecycleOwner = LocalLifecycleOwner.current
    val reduceMotion = LocalReduceMotion.current
    val coroutineScope = rememberCoroutineScope()

    val currentOnDismiss by rememberUpdatedState(onDismiss)
    val currentOnSaved by rememberUpdatedState(onSaved)
    val currentOnSensitiveBlocked by rememberUpdatedState(onSensitiveBlocked)
    val currentOnTriggerSensitiveRedReport by rememberUpdatedState(onTriggerSensitiveRedReport)

    val isVaultUnlocked by vault.isUnlocked.collectAsStateWithLifecycle()

    var pickedMediaBytes by remember { mutableStateOf<ByteArray?>(null) }
    var pickedMediaUri by remember { mutableStateOf<Uri?>(null) }
    var pickedPosterJpegBytes by remember { mutableStateOf<ByteArray?>(null) }
    var pickedClearPreview by remember { mutableStateOf<ImageBitmap?>(null) }
    var pickedBlurredPreview by remember { mutableStateOf<ImageBitmap?>(null) }
    var pickedSha256Hash by remember { mutableStateOf<String?>(null) }
    var pickedByteCount by remember { mutableLongStateOf(0L) }
    var pickedExceedsServerLimit by remember { mutableStateOf(false) }
    var pickedMimeType by remember { mutableStateOf("image/jpeg") }
    var pickedFilename by remember { mutableStateOf("") }
    var pickedIsVideo by remember { mutableStateOf(false) }
    var isLoadingMedia by remember { mutableStateOf(false) }
    var isSaving by remember { mutableStateOf(false) }
    var wipedDuringSave by remember { mutableStateOf(false) }
    var mediaLoadJob by remember { mutableStateOf<Job?>(null) }
    var mediaLoadGeneration by remember { mutableIntStateOf(0) }

    var who by remember { mutableStateOf("") }
    var platformSelection by remember { mutableStateOf<VaultPlatformSelection>(VaultPlatformSelection.None) }
    var customPlatform by remember { mutableStateOf("") }
    var occurredNote by remember { mutableStateOf("") }
    var isNotesExpanded by remember { mutableStateOf(false) }
    var isSensitiveUnder18 by remember { mutableStateOf(false) }
    var revealDraftPreview by remember { mutableStateOf(false) }

    var blockedSensitiveResult by remember { mutableStateOf<BlockedSensitiveResult?>(null) }
    var errorMessage by remember { mutableStateOf<String?>(null) }
    var showsHotlineFallback by remember { mutableStateOf(false) }
    var confirmsDiscard by remember { mutableStateOf(false) }

    val effectivePlatform = when (val selection = platformSelection) {
        VaultPlatformSelection.None -> ""
        is VaultPlatformSelection.Preset -> selection.name
        VaultPlatformSelection.Custom -> customPlatform
    }

    val hasStagedMedia = if (isSensitiveUnder18) {
        pickedSha256Hash != null
    } else {
        pickedMediaBytes != null || pickedMediaUri != null
    }

    val hasUnsavedDraft = blockedSensitiveResult == null && (
        hasStagedMedia ||
            who.trim().isNotEmpty() ||
            platformSelection != VaultPlatformSelection.None ||
            customPlatform.trim().isNotEmpty() ||
            occurredNote.trim().isNotEmpty()
        )

    fun wipeRawBytesKeepingMetadata() {
        pickedMediaBytes?.let { raw -> Arrays.fill(raw, 0.toByte()) }
        pickedMediaBytes = null
        pickedMediaUri = null
        pickedPosterJpegBytes?.let { raw -> Arrays.fill(raw, 0.toByte()) }
        pickedPosterJpegBytes = null
        pickedClearPreview = null
        pickedBlurredPreview = null
        revealDraftPreview = false
    }

    fun clearMediaDraft() {
        wipeRawBytesKeepingMetadata()
        pickedSha256Hash = null
        pickedByteCount = 0L
        pickedExceedsServerLimit = false
        pickedMimeType = "image/jpeg"
        pickedFilename = ""
        pickedIsVideo = false
    }

    fun wipeAllTemporaryMedia() {
        wipedDuringSave = true
        mediaLoadGeneration += 1
        mediaLoadJob?.cancel()
        mediaLoadJob = null
        isLoadingMedia = false
        clearMediaDraft()
    }

    fun handleRequestClose() {
        if (isSaving) {
            return
        }
        focusManager.clearFocus()
        keyboardController?.hide()
        if (hasUnsavedDraft) {
            confirmsDiscard = true
        } else {
            wipeAllTemporaryMedia()
            currentOnDismiss()
        }
    }

    val mediaPickerLauncher = rememberLauncherForActivityResult(
        contract = ActivityResultContracts.PickVisualMedia(),
    ) { pickedUri ->
        if (pickedUri == null) {
            return@rememberLauncherForActivityResult
        }
        mediaLoadJob?.cancel()
        mediaLoadGeneration += 1
        val generation = mediaLoadGeneration
        clearMediaDraft()
        errorMessage = null
        isLoadingMedia = true
        val sensitiveAtPick = isSensitiveUnder18

        mediaLoadJob = coroutineScope.launch {
            try {
                val staged = stageVaultPickedUri(
                    context = context,
                    uri = pickedUri,
                    sensitiveUnder18 = sensitiveAtPick,
                )
                if (mediaLoadGeneration != generation) {
                    staged.bytes?.let { raw -> Arrays.fill(raw, 0.toByte()) }
                    staged.posterJpegBytes?.let { raw -> Arrays.fill(raw, 0.toByte()) }
                    return@launch
                }
                if (sensitiveAtPick && !isSensitiveUnder18) {
                    staged.bytes?.let { raw -> Arrays.fill(raw, 0.toByte()) }
                    staged.posterJpegBytes?.let { raw -> Arrays.fill(raw, 0.toByte()) }
                    clearMediaDraft()
                    return@launch
                }
                pickedSha256Hash = staged.sha256Hex
                pickedByteCount = staged.byteCount
                pickedMimeType = staged.mimeType
                pickedFilename = staged.filename
                pickedIsVideo = staged.isVideo
                pickedExceedsServerLimit = if (isSensitiveUnder18) false else staged.exceedsServerLimit
                if (isSensitiveUnder18) {
                    staged.bytes?.let { raw -> Arrays.fill(raw, 0.toByte()) }
                    staged.posterJpegBytes?.let { raw -> Arrays.fill(raw, 0.toByte()) }
                    pickedMediaBytes = null
                    pickedMediaUri = null
                    pickedPosterJpegBytes = null
                    pickedClearPreview = null
                    pickedBlurredPreview = null
                } else {
                    pickedMediaBytes = staged.bytes
                    pickedMediaUri = staged.sourceUri
                    pickedPosterJpegBytes = staged.posterJpegBytes
                    pickedClearPreview = staged.clearPreview
                    pickedBlurredPreview = staged.blurredPreview
                }
                revealDraftPreview = false
            } catch (cancellation: CancellationException) {
                throw cancellation
            } catch (error: Exception) {
                if (mediaLoadGeneration == generation) {
                    clearMediaDraft()
                    AppHaptics.error(view)
                    errorMessage = resolveVaultErrorMessage(error)
                }
            } finally {
                if (mediaLoadGeneration == generation) {
                    isLoadingMedia = false
                    mediaLoadJob = null
                }
            }
        }
    }

    fun submitEvidence() {
        if (isSaving || isLoadingMedia || !hasStagedMedia) {
            return
        }
        focusManager.clearFocus()
        keyboardController?.hide()
        isSaving = true
        wipedDuringSave = false
        errorMessage = null
        val capturedData = pickedMediaBytes
        val capturedUri = pickedMediaUri
        val capturedPosterJpeg = pickedPosterJpegBytes
        pickedMediaBytes = null
        pickedMediaUri = null
        pickedPosterJpegBytes = null
        val capturedSha = pickedSha256Hash
        val capturedFilename = pickedFilename
        val capturedMime = pickedMimeType
        val capturedWasVideo = pickedIsVideo
        val capturedSensitive = isSensitiveUnder18
        val capturedWho = who
        val capturedPlatform = effectivePlatform
        val capturedNote = occurredNote

        coroutineScope.launch {
            try {
                val result = if (capturedUri != null && !capturedSensitive) {
                    withContext(Dispatchers.IO) {
                        val openedStream = context.contentResolver.openInputStream(capturedUri)
                            ?: throw IllegalArgumentException("Không thể đọc tệp ảnh hoặc video đã chọn.")
                        openedStream.use { stream ->
                            vault.addEvidence(
                                inputStream = stream,
                                filename = capturedFilename,
                                mimeType = capturedMime,
                                who = capturedWho,
                                platform = capturedPlatform,
                                occurredNote = capturedNote,
                                isSensitiveUnder18 = false,
                                precomputedSha256 = capturedSha,
                                precomputedPosterJpeg = capturedPosterJpeg,
                            )
                        }
                    }
                } else if (capturedData != null && !capturedSensitive) {
                    vault.addEvidence(
                        data = capturedData,
                        filename = capturedFilename,
                        mimeType = capturedMime,
                        who = capturedWho,
                        platform = capturedPlatform,
                        occurredNote = capturedNote,
                        isSensitiveUnder18 = false,
                        precomputedSha256 = capturedSha,
                    )
                } else if (capturedSensitive && capturedSha != null) {
                    vault.recordSensitiveUnder18Metadata(
                        sha256Hash = capturedSha,
                        who = capturedWho,
                        platform = capturedPlatform,
                        occurredNote = capturedNote,
                    )
                } else {
                    return@launch
                }

                wipeAllTemporaryMedia()
                when (result) {
                    is AddEvidenceResult.Saved -> {
                        AppHaptics.success(view)
                        currentOnSaved()
                        currentOnDismiss()
                    }
                    is AddEvidenceResult.BlockedSensitiveUnder18 -> {
                        AppHaptics.warning(view)
                        currentOnSensitiveBlocked(result.sha256Hash, result.note)
                        blockedSensitiveResult = BlockedSensitiveResult(
                            sha256 = result.sha256Hash,
                            note = result.note,
                            isVideo = capturedWasVideo,
                        )
                    }
                }
            } catch (cancellation: CancellationException) {
                throw cancellation
            } catch (error: Exception) {
                if (!wipedDuringSave) {
                    pickedMediaBytes = capturedData
                    pickedMediaUri = capturedUri
                    pickedPosterJpegBytes = capturedPosterJpeg
                }
                AppHaptics.error(view)
                errorMessage = resolveVaultErrorMessage(error)
            } finally {
                if (capturedData != null && pickedMediaBytes !== capturedData) {
                    Arrays.fill(capturedData, 0.toByte())
                }
                if (capturedPosterJpeg != null && pickedPosterJpegBytes !== capturedPosterJpeg) {
                    Arrays.fill(capturedPosterJpeg, 0.toByte())
                }
                isSaving = false
            }
        }
    }

    LaunchedEffect(isVaultUnlocked) {
        if (!isVaultUnlocked) {
            wipeAllTemporaryMedia()
        }
    }

    DisposableEffect(lifecycleOwner) {
        val observer = LifecycleEventObserver { _, event ->
            when (event) {
                Lifecycle.Event.ON_PAUSE -> {
                    revealDraftPreview = false
                    focusManager.clearFocus()
                }
                Lifecycle.Event.ON_STOP -> {
                    wipeAllTemporaryMedia()
                }
                else -> Unit
            }
        }
        lifecycleOwner.lifecycle.addObserver(observer)
        onDispose {
            lifecycleOwner.lifecycle.removeObserver(observer)
            wipeAllTemporaryMedia()
        }
    }

    val isSavingState = rememberUpdatedState(isSaving)
    val isLoadingMediaState = rememberUpdatedState(isLoadingMedia)
    val hasUnsavedDraftState = rememberUpdatedState(hasUnsavedDraft)

    val elevatedColors = keBenColors(
        darkTheme = KeBenTheme.isDark,
        highContrast = KeBenTheme.isHighContrast,
        elevated = true,
    )
    val isBusy = isSaving || isLoadingMedia
    val sheetState = rememberModalBottomSheetState(
        skipPartiallyExpanded = true,
        confirmValueChange = { targetValue ->
            if (targetValue == SheetValue.Hidden) {
                when {
                    isSavingState.value || isLoadingMediaState.value -> false
                    hasUnsavedDraftState.value -> {
                        confirmsDiscard = true
                        false
                    }
                    else -> true
                }
            } else {
                true
            }
        },
    )

    ModalBottomSheet(
        onDismissRequest = { handleRequestClose() },
        modifier = modifier,
        sheetState = sheetState,
        sheetGesturesEnabled = !isBusy,
        containerColor = elevatedColors.surfaceBackground,
        contentColor = elevatedColors.textPrimary,
        tonalElevation = 0.dp,
        dragHandle = {
            BottomSheetDefaults.DragHandle(color = elevatedColors.textTertiary.copy(alpha = 0.4f))
        },
        contentWindowInsets = { WindowInsets.safeDrawing.only(WindowInsetsSides.Top) },
        properties = ModalBottomSheetProperties(
            securePolicy = SecureFlagPolicy.SecureOn,
            shouldDismissOnBackPress = !isBusy,
            shouldDismissOnClickOutside = !isBusy,
        ),
    ) {
        ApplyWindowSecureFlag(enabled = true)

        CompositionLocalProvider(LocalKeBenColors provides elevatedColors) {
            val colors = KeBenTheme.colors
            val typography = KeBenTheme.typography

            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .windowInsetsPadding(
                        WindowInsets.safeDrawing.only(
                            WindowInsetsSides.Horizontal + WindowInsetsSides.Bottom,
                        ),
                    ),
                horizontalAlignment = Alignment.CenterHorizontally,
            ) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(horizontal = 8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    IconButton(
                        onClick = { handleRequestClose() },
                        enabled = !isSaving,
                        modifier = Modifier.size(AppLayout.minTouchTarget),
                    ) {
                        Icon(
                            painter = painterResource(id = R.drawable.ic_keben_close),
                            contentDescription = "Đóng",
                            tint = if (isSaving) colors.textTertiary else colors.textPrimary,
                            modifier = Modifier.size(20.dp),
                        )
                    }

                    Text(
                        text = "Thêm bằng chứng",
                        style = typography.action,
                        color = colors.textPrimary,
                        textAlign = TextAlign.Center,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier
                            .weight(1f)
                            .semantics { heading() },
                    )

                    if (blockedSensitiveResult == null) {
                        val confirmEnabled = hasStagedMedia && !isLoadingMedia && !isSaving
                        val actionTint = if (isSensitiveUnder18) colors.laneRed else colors.accentText
                        val actionLabel = if (isSensitiveUnder18) "Tiếp tục" else "Lưu"
                        val actionDescription = if (isSensitiveUnder18) {
                            "Tiếp tục đến hỗ trợ khẩn cấp"
                        } else {
                            "Lưu vào Két"
                        }

                        TextButton(
                            onClick = { submitEvidence() },
                            enabled = confirmEnabled,
                            modifier = Modifier
                                .defaultMinSize(
                                    minWidth = AppLayout.minTouchTarget,
                                    minHeight = AppLayout.minTouchTarget,
                                )
                                .semantics {
                                    contentDescription = actionDescription
                                },
                        ) {
                            if (isSaving) {
                                CircularProgressIndicator(
                                    modifier = Modifier.size(18.dp),
                                    color = actionTint,
                                    strokeWidth = 2.dp,
                                )
                            } else {
                                Text(
                                    text = actionLabel,
                                    style = typography.action,
                                    color = if (confirmEnabled) actionTint else colors.textTertiary,
                                )
                            }
                        }
                    } else {
                        Spacer(modifier = Modifier.size(AppLayout.minTouchTarget))
                    }
                }

                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .weight(1f, fill = false)
                        .verticalScroll(rememberScrollState())
                        .padding(
                            horizontal = AppLayout.pageHorizontal,
                            vertical = AppLayout.compactSpacing,
                        ),
                    horizontalAlignment = Alignment.CenterHorizontally,
                ) {
                    Column(
                        modifier = Modifier
                            .widthIn(max = AppLayout.sheetFormMaxWidth)
                            .fillMaxWidth()
                            .padding(bottom = AppLayout.pageBottom),
                        verticalArrangement = Arrangement.spacedBy(AppLayout.itemSpacing),
                    ) {
                        val blocked = blockedSensitiveResult
                        if (blocked != null) {
                            SensitiveBlockedCard(
                                blocked = blocked,
                                onCallHotline = {
                                    if (!launchHotlineDial(context, VAULT_HOTLINE_NUMBER)) {
                                        showsHotlineFallback = true
                                    }
                                },
                                onOpenRedReport = {
                                    currentOnTriggerSensitiveRedReport(blocked.sha256, blocked.note)
                                    currentOnDismiss()
                                },
                            )
                        } else {
                            AppCard(modifier = Modifier.fillMaxWidth()) {
                                Column(
                                    modifier = Modifier.fillMaxWidth(),
                                    verticalArrangement = Arrangement.spacedBy(12.dp),
                                ) {
                                    SensitiveUnder18ToggleRow(
                                        checked = isSensitiveUnder18,
                                        enabled = !isSaving && !isLoadingMedia,
                                        onCheckedChange = { checked ->
                                            isSensitiveUnder18 = checked
                                            AppHaptics.selection(view)
                                            if (checked) {
                                                wipeRawBytesKeepingMetadata()
                                                pickedExceedsServerLimit = false
                                                errorMessage = null
                                            } else if (pickedMediaBytes == null && pickedMediaUri == null && pickedSha256Hash != null) {
                                                clearMediaDraft()
                                                errorMessage = "Tệp cũ không giữ dữ liệu gốc để bảo vệ quyền riêng tư; hãy chọn lại tệp nếu bạn muốn lưu vào Két."
                                            }
                                        },
                                    )

                                    if (isSensitiveUnder18) {
                                        Text(
                                            text = "Kề Bên xóa tệp gốc khỏi bộ nhớ ngay lập tức, chỉ giữ ghi chú và mã đối chiếu SHA-256. Đừng chuyển tiếp tệp.",
                                            style = typography.detail,
                                            color = colors.textSecondary,
                                        )
                                    }

                                    SecondaryCapsuleButton(
                                        text = if (hasStagedMedia) "Đổi ảnh / video" else "Chọn ảnh hoặc video",
                                        onClick = {
                                            focusManager.clearFocus()
                                            errorMessage = null
                                            mediaPickerLauncher.launch(
                                                PickVisualMediaRequest(
                                                    ActivityResultContracts.PickVisualMedia.ImageAndVideo,
                                                ),
                                            )
                                        },
                                        enabled = !isLoadingMedia && !isSaving,
                                        modifier = Modifier.fillMaxWidth(),
                                        leadingIcon = {
                                            Icon(
                                                painter = painterResource(id = R.drawable.ic_keben_photo),
                                                contentDescription = null,
                                                modifier = Modifier.size(18.dp),
                                            )
                                        },
                                    )

                                    if (isLoadingMedia) {
                                        Row(
                                            modifier = Modifier
                                                .fillMaxWidth()
                                                .padding(vertical = 8.dp),
                                            verticalAlignment = Alignment.CenterVertically,
                                            horizontalArrangement = Arrangement.spacedBy(10.dp),
                                        ) {
                                            CircularProgressIndicator(
                                                modifier = Modifier.size(18.dp),
                                                color = colors.accentText,
                                                strokeWidth = 2.dp,
                                            )
                                            Text(
                                                text = "Đang kiểm tra tệp…",
                                                style = typography.detail,
                                                color = colors.textSecondary,
                                            )
                                        }
                                    } else if (
                                        !isSensitiveUnder18 &&
                                        (pickedClearPreview != null || pickedBlurredPreview != null)
                                    ) {
                                        Column(
                                            modifier = Modifier.fillMaxWidth(),
                                            verticalArrangement = Arrangement.spacedBy(8.dp),
                                        ) {
                                            ProtectedEvidenceImage(
                                                blurredBitmap = pickedBlurredPreview,
                                                clearBitmap = pickedClearPreview,
                                                isRevealed = revealDraftPreview,
                                                onToggleReveal = { revealDraftPreview = !revealDraftPreview },
                                                showToggleButton = false,
                                                isVideo = pickedIsVideo,
                                                showCenterBlurIndicator = true,
                                                showBottomRevealPill = false,
                                                modifier = Modifier
                                                    .fillMaxWidth()
                                                    .height(180.dp),
                                            )

                                            TextButton(
                                                onClick = {
                                                    revealDraftPreview = !revealDraftPreview
                                                    AppHaptics.selection(view)
                                                },
                                                enabled = !isSaving,
                                                contentPadding = PaddingValues(
                                                    horizontal = 4.dp,
                                                    vertical = 8.dp,
                                                ),
                                                modifier = Modifier
                                                    .defaultMinSize(minHeight = AppLayout.minTouchTarget)
                                                    .semantics {
                                                        stateDescription = if (revealDraftPreview) {
                                                            "Đang hiển thị rõ"
                                                        } else {
                                                            "Đang làm mờ"
                                                        }
                                                    },
                                            ) {
                                                Row(
                                                    verticalAlignment = Alignment.CenterVertically,
                                                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                                                ) {
                                                    Icon(
                                                        painter = painterResource(
                                                            id = if (revealDraftPreview) {
                                                                R.drawable.ic_keben_eye_off
                                                            } else {
                                                                R.drawable.ic_keben_eye
                                                            },
                                                        ),
                                                        contentDescription = null,
                                                        tint = colors.accentText,
                                                        modifier = Modifier.size(18.dp),
                                                    )
                                                    Text(
                                                        text = if (revealDraftPreview) {
                                                            "Làm mờ lại"
                                                        } else {
                                                            "Hiện tạm thời"
                                                        },
                                                        style = typography.detailMedium,
                                                        color = colors.accentText,
                                                    )
                                                }
                                            }
                                        }
                                    }

                                    val sha = pickedSha256Hash
                                    if (sha != null) {
                                        Column(
                                            modifier = Modifier.fillMaxWidth(),
                                            verticalArrangement = Arrangement.spacedBy(4.dp),
                                        ) {
                                            val kindLabel = if (pickedIsVideo) "Video" else "Ảnh"
                                            Text(
                                                text = "$kindLabel · ${CaseEvidenceSupport.formattedByteCount(pickedByteCount)}",
                                                style = typography.detail,
                                                color = colors.textSecondary,
                                            )
                                            SelectionContainer {
                                                Text(
                                                    text = "SHA-256: ${EvidenceVaultStore.shortSha256(sha)}",
                                                    style = typography.caption2.copy(
                                                        fontFeatureSettings = "tnum",
                                                    ),
                                                    color = colors.textSecondary,
                                                    modifier = Modifier.semantics {
                                                        contentDescription = "Mã SHA-256: $sha"
                                                    },
                                                )
                                            }
                                        }
                                    }

                                    if (pickedExceedsServerLimit && !isSensitiveUnder18) {
                                        NoticeBanner(
                                            message = "Tệp trên 5 MB. Khi gửi vào hồ sơ, chỉ gửi ghi chú và mã đối chiếu.",
                                            tint = colors.statusWarning,
                                            iconRes = R.drawable.ic_keben_info,
                                            embeddedInForm = true,
                                        )
                                    }

                                    val activeError = errorMessage
                                    if (activeError != null) {
                                        NoticeBanner(
                                            message = activeError,
                                            tint = colors.statusCritical,
                                            iconRes = R.drawable.ic_keben_warning,
                                            embeddedInForm = true,
                                            modifier = Modifier.semantics {
                                                liveRegion = LiveRegionMode.Assertive
                                            },
                                        )
                                    }
                                }
                            }

                            AppCard(modifier = Modifier.fillMaxWidth()) {
                                Column(
                                    modifier = Modifier.fillMaxWidth(),
                                    verticalArrangement = Arrangement.spacedBy(12.dp),
                                ) {
                                    Row(
                                        modifier = Modifier
                                            .fillMaxWidth()
                                            .defaultMinSize(minHeight = AppLayout.minTouchTarget)
                                            .clip(RoundedCornerShape(10.dp))
                                            .clickable(
                                                enabled = !isSaving,
                                                role = Role.Button,
                                            ) {
                                                isNotesExpanded = !isNotesExpanded
                                                AppHaptics.selection(view)
                                            }
                                            .semantics(mergeDescendants = true) {
                                                stateDescription = if (isNotesExpanded) {
                                                    "Đang mở rộng"
                                                } else {
                                                    "Đang thu gọn"
                                                }
                                            },
                                        verticalAlignment = Alignment.CenterVertically,
                                        horizontalArrangement = Arrangement.SpaceBetween,
                                    ) {
                                        Text(
                                            text = "Ghi chú (không bắt buộc)",
                                            style = typography.bodyMedium,
                                            color = colors.textPrimary,
                                            modifier = Modifier.weight(1f),
                                        )
                                        Icon(
                                            imageVector = if (isNotesExpanded) {
                                                Icons.Rounded.KeyboardArrowUp
                                            } else {
                                                Icons.Rounded.KeyboardArrowDown
                                            },
                                            contentDescription = null,
                                            tint = colors.textSecondary,
                                            modifier = Modifier.size(22.dp),
                                        )
                                    }

                                    AnimatedVisibility(
                                        visible = isNotesExpanded,
                                        enter = if (reduceMotion) {
                                            EnterTransition.None
                                        } else {
                                            expandVertically() + fadeIn(AppMotion.feedbackTween())
                                        },
                                        exit = if (reduceMotion) {
                                            ExitTransition.None
                                        } else {
                                            shrinkVertically() + fadeOut(AppMotion.feedbackTween())
                                        },
                                    ) {
                                        VaultMetadataFieldsBlock(
                                            who = who,
                                            onWhoChange = { rawValue ->
                                                who = CaseTextFormat.truncateUnicodeScalars(
                                                    rawValue,
                                                    EvidenceVaultStore.MAX_WHO_SCALARS,
                                                )
                                            },
                                            platformSelection = platformSelection,
                                            onPlatformSelectionChange = { selection ->
                                                platformSelection = selection
                                                AppHaptics.selection(view)
                                            },
                                            customPlatform = customPlatform,
                                            onCustomPlatformChange = { rawValue ->
                                                customPlatform = CaseTextFormat.truncateUnicodeScalars(
                                                    rawValue,
                                                    EvidenceVaultStore.MAX_PLATFORM_SCALARS,
                                                )
                                            },
                                            occurredNote = occurredNote,
                                            onOccurredNoteChange = { rawValue ->
                                                occurredNote = CaseTextFormat.truncateUnicodeScalars(
                                                    rawValue,
                                                    EvidenceVaultStore.MAX_OCCURRED_NOTE_SCALARS,
                                                )
                                            },
                                            enabled = !isSaving,
                                        )
                                    }
                                }
                            }
                        }
                    }
                }
            }

            if (confirmsDiscard) {
                AlertDialog(
                    onDismissRequest = { confirmsDiscard = false },
                    shape = RoundedCornerShape(AppLayout.cardCornerRadius),
                    containerColor = colors.cardBackground,
                    titleContentColor = colors.textPrimary,
                    textContentColor = colors.textSecondary,
                    title = {
                        Text(
                            text = "Bỏ bằng chứng chưa lưu?",
                            style = typography.title3,
                            color = colors.textPrimary,
                        )
                    },
                    text = {
                        Text(
                            text = "Ảnh, video hoặc ghi chú bạn vừa nhập sẽ không được lưu vào Két.",
                            style = typography.subheadline,
                            color = colors.textSecondary,
                        )
                    },
                    confirmButton = {
                        TextButton(
                            onClick = {
                                confirmsDiscard = false
                                wipeAllTemporaryMedia()
                                currentOnDismiss()
                            },
                        ) {
                            Text(
                                text = "Bỏ bằng chứng",
                                style = typography.action,
                                color = colors.statusCritical,
                            )
                        }
                    },
                    dismissButton = {
                        TextButton(onClick = { confirmsDiscard = false }) {
                            Text(
                                text = "Tiếp tục chỉnh sửa",
                                style = typography.bodyMedium,
                                color = colors.textSecondary,
                            )
                        }
                    },
                )
            }

            if (showsHotlineFallback) {
                HotlineFallbackDialog(
                    hotline = VAULT_HOTLINE_NUMBER,
                    onCopy = { number ->
                        PrivateClipboard.copy(context, number)
                        AppHaptics.success(view)
                    },
                    onDismiss = { showsHotlineFallback = false },
                )
            }
        }
    }
}

@Composable
private fun SensitiveUnder18ToggleRow(
    checked: Boolean,
    enabled: Boolean,
    onCheckedChange: (Boolean) -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val isHighContrast = KeBenTheme.isHighContrast
    val reduceMotion = LocalReduceMotion.current

    val rowShape = RoundedCornerShape(AppLayout.innerCornerRadius)
    val targetBackground = if (checked) {
        colors.laneRed.copy(alpha = 0.08f)
    } else {
        colors.inputBackground
    }
    val targetBorder = colors.laneRed.copy(
        alpha = when {
            isHighContrast && checked -> 0.72f
            isHighContrast -> 0.36f
            checked -> 0.40f
            else -> 0.18f
        },
    )
    val animatedBackgroundState = animateColorAsState(
        targetValue = targetBackground,
        animationSpec = AppMotion.motionSpec(AppMotion.feedbackTween(), reduceMotion),
        label = "vaultSensitiveBackground",
    )
    val animatedBorderState = animateColorAsState(
        targetValue = targetBorder,
        animationSpec = AppMotion.motionSpec(AppMotion.feedbackTween(), reduceMotion),
        label = "vaultSensitiveBorder",
    )

    Surface(
        modifier = modifier
            .fillMaxWidth()
            .defaultMinSize(minHeight = AppLayout.minTouchTarget)
            .clip(rowShape)
            .drawBehind {
                val radiusPx = AppLayout.innerCornerRadius.toPx()
                drawRoundRect(
                    color = animatedBackgroundState.value,
                    cornerRadius = CornerRadius(radiusPx, radiusPx),
                )
            }
            .drawWithContent {
                drawContent()
                val strokeWidthPx = 1.dp.toPx()
                val inset = strokeWidthPx * 0.5f
                val borderRadiusPx = (AppLayout.innerCornerRadius.toPx() - inset).coerceAtLeast(0f)
                drawRoundRect(
                    color = animatedBorderState.value,
                    topLeft = Offset(inset, inset),
                    size = Size(
                        width = (size.width - strokeWidthPx).coerceAtLeast(0f),
                        height = (size.height - strokeWidthPx).coerceAtLeast(0f),
                    ),
                    cornerRadius = CornerRadius(borderRadiusPx, borderRadiusPx),
                    style = Stroke(width = strokeWidthPx),
                )
            }
            .toggleable(
                value = checked,
                enabled = enabled,
                role = Role.Switch,
                onValueChange = onCheckedChange,
            )
            .semantics(mergeDescendants = true) {
                stateDescription = if (checked) "Đang bật bảo vệ dưới 18 tuổi" else "Đang tắt"
            },
        shape = rowShape,
        color = Color.Transparent,
        contentColor = colors.textPrimary,
        shadowElevation = 0.dp,
        tonalElevation = 0.dp,
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 14.dp, vertical = 12.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Text(
                text = "Ảnh/video nhạy cảm dưới 18 tuổi",
                style = typography.detailSemibold,
                color = colors.textPrimary,
                modifier = Modifier.weight(1f),
            )
            Switch(
                checked = checked,
                onCheckedChange = null,
                enabled = enabled,
                colors = SwitchDefaults.colors(
                    checkedThumbColor = colors.onProminent,
                    checkedTrackColor = colors.laneRed,
                    checkedBorderColor = colors.laneRed,
                    uncheckedThumbColor = colors.textSecondary,
                    uncheckedTrackColor = colors.pillTrackBackground,
                    uncheckedBorderColor = colors.inputStroke,
                    disabledCheckedThumbColor = colors.onProminent.copy(alpha = 0.72f),
                    disabledCheckedTrackColor = colors.laneRed.copy(alpha = 0.42f),
                    disabledCheckedBorderColor = colors.laneRed.copy(alpha = 0.42f),
                    disabledUncheckedThumbColor = colors.textTertiary,
                    disabledUncheckedTrackColor = colors.pillTrackBackground.copy(alpha = 0.50f),
                    disabledUncheckedBorderColor = colors.cardStroke,
                ),
            )
        }
    }
}

@Composable
private fun SensitiveBlockedCard(
    blocked: BlockedSensitiveResult,
    onCallHotline: () -> Unit,
    onOpenRedReport: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val context = LocalContext.current
    val view = LocalView.current

    Column(
        modifier = modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(AppLayout.itemSpacing),
    ) {
        AppCard(modifier = Modifier.fillMaxWidth()) {
            Column(
                modifier = Modifier.fillMaxWidth(),
                verticalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                Text(
                    text = if (blocked.isVideo) {
                        "Video không được lưu vào Két"
                    } else {
                        "Ảnh không được lưu vào Két"
                    },
                    style = typography.action,
                    color = colors.textPrimary,
                    modifier = Modifier.semantics {
                        heading()
                        liveRegion = LiveRegionMode.Assertive
                    },
                )

                Text(
                    text = if (blocked.isVideo) {
                        "Đừng chuyển tiếp video này. Mã đối chiếu sẽ đi cùng báo cáo."
                    } else {
                        "Đừng chuyển tiếp ảnh này. Mã đối chiếu sẽ đi cùng báo cáo."
                    },
                    style = typography.detail,
                    color = colors.textSecondary,
                )

                HorizontalDivider(color = colors.cardStroke)

                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    Column(
                        modifier = Modifier.weight(1f),
                        verticalArrangement = Arrangement.spacedBy(3.dp),
                    ) {
                        Text(
                            text = "Mã đối chiếu SHA-256",
                            style = typography.captionSemibold,
                            color = colors.textSecondary,
                        )
                        SelectionContainer {
                            Text(
                                text = EvidenceVaultStore.shortSha256(blocked.sha256),
                                style = typography.caption.copy(fontFeatureSettings = "tnum"),
                                color = colors.textPrimary,
                                modifier = Modifier.semantics {
                                    contentDescription = "Mã đối chiếu SHA-256: ${blocked.sha256}"
                                },
                            )
                        }
                    }

                    IconButton(
                        onClick = {
                            PrivateClipboard.copy(context, blocked.sha256)
                            AppHaptics.success(view)
                        },
                        modifier = Modifier.size(AppLayout.minTouchTarget),
                    ) {
                        Icon(
                            painter = painterResource(id = R.drawable.ic_keben_copy),
                            contentDescription = "Sao chép mã SHA-256",
                            tint = colors.accentText,
                            modifier = Modifier.size(20.dp),
                        )
                    }
                }
            }
        }

        AppCard(modifier = Modifier.fillMaxWidth()) {
            Column(
                modifier = Modifier.fillMaxWidth(),
                verticalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                ProminentCapsuleButton(
                    text = "Gọi Tổng đài 111",
                    onClick = onCallHotline,
                    isDestructive = true,
                    modifier = Modifier
                        .fillMaxWidth()
                        .semantics {
                            stateDescription = "Miễn phí, 24/7"
                        },
                    leadingIcon = {
                        Icon(
                            painter = painterResource(id = R.drawable.ic_keben_phone),
                            contentDescription = null,
                            modifier = Modifier.size(18.dp),
                        )
                    },
                )

                SecondaryCapsuleButton(
                    text = "Mở báo cáo khẩn cấp",
                    onClick = onOpenRedReport,
                    tint = colors.laneRed,
                    modifier = Modifier.fillMaxWidth(),
                    leadingIcon = {
                        Icon(
                            painter = painterResource(id = R.drawable.ic_keben_shield),
                            contentDescription = null,
                            modifier = Modifier.size(18.dp),
                        )
                    },
                )
            }
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun VaultMetadataFieldsBlock(
    who: String,
    onWhoChange: (String) -> Unit,
    platformSelection: VaultPlatformSelection,
    onPlatformSelectionChange: (VaultPlatformSelection) -> Unit,
    customPlatform: String,
    onCustomPlatformChange: (String) -> Unit,
    occurredNote: String,
    onOccurredNoteChange: (String) -> Unit,
    enabled: Boolean,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val isDark = KeBenTheme.isDark
    val remainingScalars = remember(occurredNote) {
        (
            EvidenceVaultStore.MAX_OCCURRED_NOTE_SCALARS -
                CaseTextFormat.unicodeScalarCount(occurredNote)
            ).coerceAtLeast(0)
    }

    val allPlatformChoices = remember {
        buildList {
            add("Chưa chọn" to VaultPlatformSelection.None)
            for (platformName in vaultCommonPlatforms) {
                add(platformName to VaultPlatformSelection.Preset(platformName))
            }
            add("Khác" to VaultPlatformSelection.Custom)
        }
    }

    Column(
        modifier = modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        AppInputField(
            value = who,
            onValueChange = onWhoChange,
            placeholder = "Tên hoặc tài khoản liên quan",
            modifier = Modifier
                .fillMaxWidth()
                .semantics {
                    contentDescription = "Tên hoặc tài khoản liên quan"
                },
            singleLine = true,
            enabled = enabled,
            keyboardOptions = KeyboardOptions(imeAction = ImeAction.Next),
        )

        Column(
            modifier = Modifier.fillMaxWidth(),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Text(
                text = "Nền tảng",
                style = typography.detailSemibold,
                color = colors.textSecondary,
            )

            FlowRow(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                for ((label, choice) in allPlatformChoices) {
                    val isSelected = platformSelection == choice
                    val chipBackground = if (isSelected) {
                        colors.accent.copy(alpha = if (isDark) 0.24f else 0.14f)
                    } else {
                        colors.pillTrackBackground
                    }
                    val chipBorder = if (isSelected) {
                        colors.accentText
                    } else {
                        colors.cardStroke
                    }
                    val chipTextColor = if (isSelected) {
                        colors.accentText
                    } else {
                        colors.textPrimary
                    }

                    Surface(
                        modifier = Modifier
                            .defaultMinSize(minHeight = AppLayout.minTouchTarget)
                            .clip(CircleShape)
                            .selectable(
                                selected = isSelected,
                                enabled = enabled,
                                role = Role.RadioButton,
                                onClick = { onPlatformSelectionChange(choice) },
                            ),
                        shape = CircleShape,
                        color = chipBackground,
                        contentColor = chipTextColor,
                        border = BorderStroke(if (isSelected) 1.5.dp else 1.dp, chipBorder),
                        shadowElevation = 0.dp,
                        tonalElevation = 0.dp,
                    ) {
                        Box(
                            modifier = Modifier.padding(horizontal = 14.dp, vertical = 9.dp),
                            contentAlignment = Alignment.Center,
                        ) {
                            Text(
                                text = label,
                                style = if (isSelected) {
                                    typography.detailSemibold
                                } else {
                                    typography.detail
                                },
                                color = chipTextColor,
                                maxLines = 1,
                            )
                        }
                    }
                }
            }
        }

        if (platformSelection == VaultPlatformSelection.Custom) {
            AppInputField(
                value = customPlatform,
                onValueChange = onCustomPlatformChange,
                placeholder = "Nền tảng hoặc địa điểm khác",
                modifier = Modifier
                    .fillMaxWidth()
                    .semantics {
                        contentDescription = "Nền tảng hoặc địa điểm khác"
                    },
                singleLine = true,
                enabled = enabled,
                keyboardOptions = KeyboardOptions(imeAction = ImeAction.Next),
            )
        }

        AppInputField(
            value = occurredNote,
            onValueChange = onOccurredNoteChange,
            placeholder = "Thời điểm và diễn biến",
            modifier = Modifier
                .fillMaxWidth()
                .semantics {
                    contentDescription = "Thời điểm và diễn biến"
                },
            singleLine = false,
            minLines = 2,
            maxLines = 5,
            enabled = enabled,
        )

        if (remainingScalars <= VAULT_NOTE_COUNTER_THRESHOLD) {
            Text(
                text = "Còn $remainingScalars ký tự",
                style = typography.caption.copy(fontFeatureSettings = "tnum"),
                color = colors.textSecondary,
                modifier = Modifier.semantics {
                    liveRegion = LiveRegionMode.Polite
                },
            )
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun VaultItemDetailSheet(
    item: VaultItem,
    vault: EvidenceVaultStore,
    isRevealed: Boolean,
    onToggleReveal: () -> Unit,
    onEditMetadata: (VaultItem) -> Unit,
    onSendToCase: (VaultItem) -> Unit,
    onRequestDelete: (VaultItem) -> Unit,
    onDismiss: () -> Unit,
    modifier: Modifier = Modifier,
    isTabVisible: Boolean = true,
) {
    val context = LocalContext.current
    val view = LocalView.current
    val density = LocalDensity.current
    val lifecycleOwner = LocalLifecycleOwner.current
    val coroutineScope = rememberCoroutineScope()
    val isAccessibilityFontScale = density.fontScale >= VAULT_ACCESSIBILITY_FONT_SCALE

    val currentOnToggleReveal by rememberUpdatedState(onToggleReveal)
    val currentOnEditMetadata by rememberUpdatedState(onEditMetadata)
    val currentOnSendToCase by rememberUpdatedState(onSendToCase)
    val currentOnRequestDelete by rememberUpdatedState(onRequestDelete)
    val currentOnDismiss by rememberUpdatedState(onDismiss)

    val vaultItems by vault.items.collectAsStateWithLifecycle()
    val isVaultUnlocked by vault.isUnlocked.collectAsStateWithLifecycle()
    val activeItem = remember(vaultItems, item) {
        vaultItems.firstOrNull { entry -> entry.id == item.id } ?: item
    }
    val formattedCreatedAt = remember(activeItem.createdAtIso) {
        VaultFormatters.displayDate(activeItem.createdAtIso)
    }
    val mediaTypeLabel = remember(activeItem.mimeType) {
        VaultFormatters.friendlyMediaTypeLabel(activeItem.mimeType)
    }

    var fullBitmap by remember(item.id) { mutableStateOf<ImageBitmap?>(null) }
    var blurredBitmap by remember(item.id) { mutableStateOf<ImageBitmap?>(null) }
    var loadFailed by remember(item.id) { mutableStateOf(false) }
    var copiedHash by remember { mutableStateOf(false) }
    var copyResetJob by remember { mutableStateOf<Job?>(null) }
    var statusToast by remember { mutableStateOf<StatusToastData?>(null) }

    var activePlayer by remember { mutableStateOf<ExoPlayer?>(null) }
    var isVideoMuted by remember { mutableStateOf(true) }
    var tempVideoFile by remember { mutableStateOf<File?>(null) }
    var isPreparingVideo by remember { mutableStateOf(false) }
    var videoPrepJob by remember { mutableStateOf<Job?>(null) }
    var videoPrepGeneration by remember { mutableIntStateOf(0) }
    var isDisposed by remember { mutableStateOf(false) }
    var videoError by remember { mutableStateOf<String?>(null) }

    var confirmsPdfExport by remember { mutableStateOf(false) }
    var isExportingPdf by remember { mutableStateOf(false) }
    var exportPdfError by remember { mutableStateOf<String?>(null) }
    var exportPdfJob by remember { mutableStateOf<Job?>(null) }
    var lastExportedPdfFile by remember { mutableStateOf<File?>(null) }

    val canToggleReveal = activeItem.isVideo || fullBitmap != null

    fun stopAndCleanVideo(cancelPrepJob: Boolean = true) {
        if (cancelPrepJob) {
            videoPrepGeneration += 1
            videoPrepJob?.cancel()
            videoPrepJob = null
            isPreparingVideo = false
        }
        val existingPlayer = activePlayer
        activePlayer = null
        if (existingPlayer != null) {
            try {
                existingPlayer.pause()
                existingPlayer.stop()
                existingPlayer.clearMediaItems()
                existingPlayer.release()
            } catch (_: Exception) {
            }
        }
        isVideoMuted = true
        val fileToRemove = tempVideoFile
        tempVideoFile = null
        vault.deleteTemporaryFileAsync(fileToRemove)
        videoError = null
    }

    fun startVideoPlayback(targetItem: VaultItem) {
        if (isPreparingVideo || isDisposed || !targetItem.isVideo || !isRevealed || !isTabVisible) {
            return
        }
        videoPrepJob?.cancel()
        videoPrepGeneration += 1
        val generation = videoPrepGeneration
        isPreparingVideo = true
        videoError = null

        videoPrepJob = coroutineScope.launch {
            try {
                val playbackFile = vault.temporaryVideoPlaybackFile(targetItem)
                val isLifecycleResumed = lifecycleOwner.lifecycle.currentState
                    .isAtLeast(Lifecycle.State.RESUMED)
                if (
                    isDisposed ||
                    videoPrepGeneration != generation ||
                    !isRevealed ||
                    !isTabVisible ||
                    !vault.isUnlocked.value ||
                    !isLifecycleResumed
                ) {
                    vault.deleteTemporaryFileAsync(playbackFile)
                    return@launch
                }

                stopAndCleanVideo(cancelPrepJob = false)
                tempVideoFile = playbackFile

                val player = ExoPlayer.Builder(context.applicationContext).build()
                var playerAttached = false
                try {
                    player.volume = 0f
                    isVideoMuted = true
                    player.addListener(
                        object : Player.Listener {
                            override fun onPlayerError(error: PlaybackException) {
                                stopAndCleanVideo(cancelPrepJob = false)
                                videoError = "Không thể phát video bằng chứng này."
                            }
                        },
                    )
                    player.setMediaItem(MediaItem.fromUri(Uri.fromFile(playbackFile)))
                    player.prepare()
                    player.playWhenReady = true
                    activePlayer = player
                    playerAttached = true
                } finally {
                    if (!playerAttached) {
                        runCatching { player.release() }
                        if (tempVideoFile == playbackFile) {
                            tempVideoFile = null
                        }
                        vault.deleteTemporaryFileAsync(playbackFile)
                    }
                }
            } catch (cancellation: CancellationException) {
                throw cancellation
            } catch (error: Exception) {
                if (!isDisposed && videoPrepGeneration == generation) {
                    videoError = resolveVaultErrorMessage(error)
                }
            } finally {
                if (videoPrepGeneration == generation) {
                    isPreparingVideo = false
                    videoPrepJob = null
                }
            }
        }
    }

    fun startExportSinglePdf(targetItem: VaultItem) {
        if (isExportingPdf || !vault.isUnlocked.value) {
            return
        }
        exportPdfJob?.cancel()
        isExportingPdf = true
        exportPdfError = null
        exportPdfJob = coroutineScope.launch {
            try {
                val exportedFile = vault.writeShareablePdfFile(listOf(targetItem))
                if (isDisposed || !vault.isUnlocked.value) {
                    vault.deleteTemporaryFileAsync(exportedFile)
                    return@launch
                }
                val previousFile = lastExportedPdfFile
                val sharedFile = shareVaultPdfFile(context, exportedFile, vault)
                lastExportedPdfFile = sharedFile
                if (previousFile != null && previousFile != sharedFile) {
                    vault.deleteTemporaryFileAsync(previousFile)
                }
            } catch (cancellation: CancellationException) {
                throw cancellation
            } catch (error: Exception) {
                if (!isDisposed && vault.isUnlocked.value) {
                    AppHaptics.error(view)
                    exportPdfError = resolveVaultErrorMessage(error)
                }
            } finally {
                isExportingPdf = false
                exportPdfJob = null
            }
        }
    }

    LaunchedEffect(item.id, isVaultUnlocked) {
        if (!isVaultUnlocked) {
            fullBitmap = null
            blurredBitmap = null
            loadFailed = false
            return@LaunchedEffect
        }
        loadFailed = false
        val previewDimension = if (item.isVideo) {
            EvidenceVaultStore.PERSISTED_VIDEO_POSTER_DIMENSION
        } else {
            VAULT_DETAIL_IMAGE_MAX_DIMENSION
        }
        val cachedBlur = vault.cachedBlurredThumbnailBitmap(item.id, VAULT_CARD_BLUR_DIMENSION)
        val cachedClear = vault.cachedThumbnailBitmap(item.id, previewDimension)
        blurredBitmap = cachedBlur?.asImageBitmap()
        fullBitmap = cachedClear?.asImageBitmap()

        if (cachedBlur == null) {
            val loadedBlur = try {
                vault.loadBlurredThumbnailBitmap(item, VAULT_CARD_BLUR_DIMENSION)
            } catch (cancellation: CancellationException) {
                throw cancellation
            } catch (_: Exception) {
                null
            }
            if (loadedBlur != null) {
                blurredBitmap = loadedBlur.asImageBitmap()
            }
        }

        if (cachedClear == null) {
            try {
                val loadedClear = vault.loadThumbnailBitmap(item, previewDimension)
                if (loadedClear != null) {
                    fullBitmap = loadedClear.asImageBitmap()
                } else if (!item.isVideo) {
                    loadFailed = true
                }
            } catch (cancellation: CancellationException) {
                throw cancellation
            } catch (_: Exception) {
                loadFailed = true
            }
        }
    }

    LaunchedEffect(isRevealed) {
        if (!isRevealed) {
            stopAndCleanVideo()
        }
    }

    LaunchedEffect(isTabVisible) {
        if (!isTabVisible) {
            stopAndCleanVideo()
        }
    }

    LaunchedEffect(isVaultUnlocked) {
        if (!isVaultUnlocked) {
            stopAndCleanVideo()
            exportPdfJob?.cancel()
            exportPdfJob = null
            isExportingPdf = false
            val fileToRemove = lastExportedPdfFile
            lastExportedPdfFile = null
            vault.deleteTemporaryFileAsync(fileToRemove)
        }
    }

    DisposableEffect(lifecycleOwner) {
        isDisposed = false
        val observer = LifecycleEventObserver { _, event ->
            if (event == Lifecycle.Event.ON_PAUSE || event == Lifecycle.Event.ON_STOP) {
                stopAndCleanVideo()
            }
        }
        lifecycleOwner.lifecycle.addObserver(observer)
        onDispose {
            isDisposed = true
            lifecycleOwner.lifecycle.removeObserver(observer)
            copyResetJob?.cancel()
            copyResetJob = null
            exportPdfJob?.cancel()
            exportPdfJob = null
            isExportingPdf = false
            stopAndCleanVideo()
            fullBitmap = null
            blurredBitmap = null
            loadFailed = false
        }
    }

    val elevatedColors = keBenColors(
        darkTheme = KeBenTheme.isDark,
        highContrast = KeBenTheme.isHighContrast,
        elevated = true,
    )
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)

    ModalBottomSheet(
        onDismissRequest = { currentOnDismiss() },
        modifier = modifier,
        sheetState = sheetState,
        containerColor = elevatedColors.canvasBackground,
        contentColor = elevatedColors.textPrimary,
        tonalElevation = 0.dp,
        dragHandle = {
            BottomSheetDefaults.DragHandle(color = elevatedColors.textTertiary.copy(alpha = 0.4f))
        },
        contentWindowInsets = { WindowInsets.safeDrawing.only(WindowInsetsSides.Top) },
        properties = ModalBottomSheetProperties(
            securePolicy = SecureFlagPolicy.SecureOn,
            shouldDismissOnBackPress = true,
            shouldDismissOnClickOutside = true,
        ),
    ) {
        ApplyWindowSecureFlag(enabled = true)

        CompositionLocalProvider(LocalKeBenColors provides elevatedColors) {
            val colors = KeBenTheme.colors
            val typography = KeBenTheme.typography

            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .windowInsetsPadding(
                        WindowInsets.safeDrawing.only(
                            WindowInsetsSides.Horizontal + WindowInsetsSides.Bottom,
                        ),
                    ),
            ) {
                Column(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalAlignment = Alignment.CenterHorizontally,
                ) {
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(horizontal = 8.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        IconButton(
                            onClick = { currentOnDismiss() },
                            modifier = Modifier.size(AppLayout.minTouchTarget),
                        ) {
                            Icon(
                                painter = painterResource(id = R.drawable.ic_keben_close),
                                contentDescription = "Đóng",
                                tint = colors.textPrimary,
                                modifier = Modifier.size(20.dp),
                            )
                        }

                        Text(
                            text = "Chi tiết",
                            style = typography.action,
                            color = colors.textPrimary,
                            textAlign = TextAlign.Center,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier
                                .weight(1f)
                                .semantics { heading() },
                        )

                        IconButton(
                            onClick = { currentOnEditMetadata(activeItem) },
                            modifier = Modifier.size(AppLayout.minTouchTarget),
                        ) {
                            Icon(
                                painter = painterResource(id = R.drawable.ic_keben_edit),
                                contentDescription = "Sửa ghi chú",
                                tint = colors.accentText,
                                modifier = Modifier.size(20.dp),
                            )
                        }
                    }

                    Column(
                        modifier = Modifier
                            .fillMaxWidth()
                            .weight(1f, fill = false)
                            .verticalScroll(rememberScrollState())
                            .padding(
                                horizontal = AppLayout.pageHorizontal,
                                vertical = 16.dp,
                            ),
                        horizontalAlignment = Alignment.CenterHorizontally,
                    ) {
                        Column(
                            modifier = Modifier
                                .widthIn(max = AppLayout.sheetFormMaxWidth)
                                .fillMaxWidth(),
                            verticalArrangement = Arrangement.spacedBy(16.dp),
                        ) {
                            val playingVideoPlayer = activePlayer?.takeIf { activeItem.isVideo && isRevealed }
                            val isPlayingVideo = playingVideoPlayer != null
                            Column(
                                modifier = Modifier.fillMaxWidth(),
                                verticalArrangement = Arrangement.spacedBy(10.dp),
                            ) {
                                Box(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .clip(RoundedCornerShape(16.dp)),
                                ) {
                                    if (playingVideoPlayer != null) {
                                        AndroidView(
                                            factory = { viewContext ->
                                                PlayerView(viewContext).apply {
                                                    layoutParams = ViewGroup.LayoutParams(
                                                        ViewGroup.LayoutParams.MATCH_PARENT,
                                                        ViewGroup.LayoutParams.MATCH_PARENT,
                                                    )
                                                    useController = true
                                                    player = playingVideoPlayer
                                                }
                                            },
                                            update = { playerView ->
                                                if (playerView.player !== playingVideoPlayer) {
                                                    playerView.player = playingVideoPlayer
                                                }
                                            },
                                            onRelease = { playerView ->
                                                playerView.player = null
                                            },
                                            modifier = Modifier
                                                .fillMaxWidth()
                                                .height(260.dp),
                                        )
                                    } else if (fullBitmap != null || blurredBitmap != null) {
                                        Box(
                                            modifier = Modifier
                                                .fillMaxWidth()
                                                .height(if (isRevealed) 300.dp else 240.dp),
                                            contentAlignment = Alignment.Center,
                                        ) {
                                            ProtectedEvidenceImage(
                                                blurredBitmap = blurredBitmap,
                                                clearBitmap = fullBitmap,
                                                isRevealed = isRevealed && fullBitmap != null,
                                                onToggleReveal = { currentOnToggleReveal() },
                                                showToggleButton = false,
                                                isVideo = activeItem.isVideo && !isRevealed,
                                                showCenterBlurIndicator = true,
                                                showBottomRevealPill = false,
                                                modifier = Modifier.fillMaxSize(),
                                            )

                                            if (activeItem.isVideo && isRevealed) {
                                                Surface(
                                                    onClick = { startVideoPlayback(activeItem) },
                                                    enabled = !isPreparingVideo,
                                                    shape = CircleShape,
                                                    color = Color.Black.copy(alpha = 0.68f),
                                                    contentColor = Color.White,
                                                    modifier = Modifier
                                                        .defaultMinSize(minHeight = AppLayout.minTouchTarget)
                                                        .semantics {
                                                            contentDescription = "Phát video bằng chứng"
                                                        },
                                                ) {
                                                    Row(
                                                        modifier = Modifier.padding(
                                                            horizontal = 18.dp,
                                                            vertical = 12.dp,
                                                        ),
                                                        verticalAlignment = Alignment.CenterVertically,
                                                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                                                    ) {
                                                        if (isPreparingVideo) {
                                                            CircularProgressIndicator(
                                                                modifier = Modifier.size(18.dp),
                                                                color = Color.White,
                                                                strokeWidth = 2.dp,
                                                            )
                                                        } else {
                                                            Icon(
                                                                imageVector = Icons.Rounded.PlayArrow,
                                                                contentDescription = null,
                                                                tint = Color.White,
                                                                modifier = Modifier.size(20.dp),
                                                            )
                                                        }
                                                        Text(
                                                            text = if (isPreparingVideo) {
                                                                "Đang giải mã…"
                                                            } else {
                                                                "Phát video"
                                                            },
                                                            style = typography.detailSemibold,
                                                            color = Color.White,
                                                        )
                                                    }
                                                }
                                            }
                                        }
                                    } else {
                                        Box(
                                            modifier = Modifier
                                                .fillMaxWidth()
                                                .height(220.dp)
                                                .background(colors.pillTrackBackground),
                                            contentAlignment = Alignment.Center,
                                        ) {
                                            if (loadFailed) {
                                                Column(
                                                    modifier = Modifier.padding(horizontal = 20.dp),
                                                    horizontalAlignment = Alignment.CenterHorizontally,
                                                    verticalArrangement = Arrangement.spacedBy(8.dp),
                                                ) {
                                                    Icon(
                                                        painter = painterResource(id = R.drawable.ic_keben_warning),
                                                        contentDescription = null,
                                                        tint = colors.textSecondary,
                                                        modifier = Modifier.size(28.dp),
                                                    )
                                                    Text(
                                                        text = if (activeItem.isVideo) {
                                                            "Không thể giải mã video bằng chứng này"
                                                        } else {
                                                            "Không thể giải mã hoặc hiển thị ảnh bằng chứng này"
                                                        },
                                                        style = typography.detail,
                                                        color = colors.textSecondary,
                                                        textAlign = TextAlign.Center,
                                                    )
                                                }
                                            } else if (activeItem.isVideo) {
                                                Column(
                                                    modifier = Modifier.padding(horizontal = 20.dp),
                                                    horizontalAlignment = Alignment.CenterHorizontally,
                                                    verticalArrangement = Arrangement.spacedBy(10.dp),
                                                ) {
                                                    Icon(
                                                        painter = painterResource(id = R.drawable.ic_keben_video),
                                                        contentDescription = null,
                                                        tint = colors.textSecondary,
                                                        modifier = Modifier.size(28.dp),
                                                    )
                                                    Text(
                                                        text = mediaTypeLabel,
                                                        style = typography.detail,
                                                        color = colors.textSecondary,
                                                        textAlign = TextAlign.Center,
                                                    )
                                                    if (isRevealed) {
                                                        Surface(
                                                            onClick = { startVideoPlayback(activeItem) },
                                                            enabled = !isPreparingVideo,
                                                            shape = CircleShape,
                                                            color = Color.Black.copy(alpha = 0.68f),
                                                            contentColor = Color.White,
                                                            modifier = Modifier.defaultMinSize(
                                                                minHeight = AppLayout.minTouchTarget,
                                                            ),
                                                        ) {
                                                            Row(
                                                                modifier = Modifier.padding(
                                                                    horizontal = 16.dp,
                                                                    vertical = 10.dp,
                                                                ),
                                                                verticalAlignment = Alignment.CenterVertically,
                                                                horizontalArrangement = Arrangement.spacedBy(8.dp),
                                                            ) {
                                                                if (isPreparingVideo) {
                                                                    CircularProgressIndicator(
                                                                        modifier = Modifier.size(16.dp),
                                                                        color = Color.White,
                                                                        strokeWidth = 2.dp,
                                                                    )
                                                                } else {
                                                                    Icon(
                                                                        imageVector = Icons.Rounded.PlayArrow,
                                                                        contentDescription = null,
                                                                        tint = Color.White,
                                                                        modifier = Modifier.size(18.dp),
                                                                    )
                                                                }
                                                                Text(
                                                                    text = if (isPreparingVideo) {
                                                                        "Đang giải mã…"
                                                                    } else {
                                                                        "Phát video"
                                                                    },
                                                                    style = typography.detailSemibold,
                                                                    color = Color.White,
                                                                )
                                                            }
                                                        }
                                                    }
                                                }
                                            } else {
                                                CircularProgressIndicator(
                                                    modifier = Modifier.size(24.dp),
                                                    color = colors.accentText,
                                                    strokeWidth = 2.dp,
                                                )
                                            }
                                        }
                                    }

                                    if (canToggleReveal && !isPlayingVideo) {
                                        IconButton(
                                            onClick = { currentOnToggleReveal() },
                                            modifier = Modifier
                                                .align(Alignment.TopEnd)
                                                .padding(8.dp)
                                                .size(AppLayout.minTouchTarget)
                                                .clip(CircleShape)
                                                .background(Color.Black.copy(alpha = 0.62f)),
                                        ) {
                                            Icon(
                                                painter = painterResource(
                                                    id = if (isRevealed) {
                                                        R.drawable.ic_keben_eye_off
                                                    } else {
                                                        R.drawable.ic_keben_eye
                                                    },
                                                ),
                                                contentDescription = if (isRevealed) {
                                                    "Làm mờ lại"
                                                } else {
                                                    "Hiện tạm thời"
                                                },
                                                tint = Color.White,
                                                modifier = Modifier.size(20.dp),
                                            )
                                        }
                                    }
                                }

                                if (playingVideoPlayer != null) {
                                    VaultVideoPlaybackControls(
                                        isMuted = isVideoMuted,
                                        isAccessibilityFontScale = isAccessibilityFontScale,
                                        onToggleMute = {
                                            val nextMuted = !isVideoMuted
                                            isVideoMuted = nextMuted
                                            playingVideoPlayer.volume = if (nextMuted) 0f else 1f
                                            AppHaptics.selection(view)
                                        },
                                        onBlurAgain = { currentOnToggleReveal() },
                                    )
                                }
                            }

                            val currentVideoError = videoError
                            if (currentVideoError != null) {
                                NoticeBanner(
                                    message = currentVideoError,
                                    tint = colors.statusWarning,
                                    iconRes = R.drawable.ic_keben_warning,
                                )
                            }

                            val currentExportError = exportPdfError
                            if (currentExportError != null) {
                                NoticeBanner(
                                    message = currentExportError,
                                    tint = colors.statusCritical,
                                    iconRes = R.drawable.ic_keben_warning,
                                    onDismiss = { exportPdfError = null },
                                )
                            }

                            Column(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .padding(top = 4.dp),
                                verticalArrangement = Arrangement.spacedBy(12.dp),
                            ) {
                                VaultDetailMetadataRow(
                                    label = "Lưu lúc",
                                    value = formattedCreatedAt,
                                    isAccessibilityFontScale = isAccessibilityFontScale,
                                )
                                VaultDetailMetadataRow(
                                    label = "Định dạng",
                                    value = mediaTypeLabel,
                                    isAccessibilityFontScale = isAccessibilityFontScale,
                                )
                                VaultDetailMetadataRow(
                                    label = "Tệp",
                                    value = activeItem.filename,
                                    isAccessibilityFontScale = isAccessibilityFontScale,
                                )
                                if (activeItem.who.isNotEmpty()) {
                                    VaultDetailMetadataRow(
                                        label = "Liên quan",
                                        value = activeItem.who,
                                        isAccessibilityFontScale = isAccessibilityFontScale,
                                    )
                                }
                                if (activeItem.platform.isNotEmpty()) {
                                    VaultDetailMetadataRow(
                                        label = "Nền tảng",
                                        value = activeItem.platform,
                                        isAccessibilityFontScale = isAccessibilityFontScale,
                                    )
                                }
                                if (activeItem.occurredNote.isNotEmpty()) {
                                    HorizontalDivider(color = colors.cardStroke)
                                    Column(
                                        modifier = Modifier.fillMaxWidth(),
                                        verticalArrangement = Arrangement.spacedBy(4.dp),
                                    ) {
                                        Text(
                                            text = "Ghi chú",
                                            style = typography.captionSemibold,
                                            color = colors.textSecondary,
                                        )
                                        Text(
                                            text = activeItem.occurredNote,
                                            style = typography.body,
                                            color = colors.textPrimary,
                                        )
                                    }
                                }

                                HorizontalDivider(color = colors.cardStroke)

                                Row(
                                    modifier = Modifier.fillMaxWidth(),
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                                ) {
                                    Column(
                                        modifier = Modifier.weight(1f),
                                        verticalArrangement = Arrangement.spacedBy(2.dp),
                                    ) {
                                        Text(
                                            text = "SHA-256",
                                            style = typography.captionSemibold,
                                            color = colors.textSecondary,
                                        )
                                        SelectionContainer {
                                            Text(
                                                text = EvidenceVaultStore.shortSha256(activeItem.sha256Hash),
                                                style = typography.caption.copy(
                                                    fontFeatureSettings = "tnum",
                                                ),
                                                color = colors.textPrimary,
                                                modifier = Modifier.semantics {
                                                    contentDescription = "Mã SHA-256: ${activeItem.sha256Hash}"
                                                },
                                            )
                                        }
                                    }

                                    IconButton(
                                        onClick = {
                                            PrivateClipboard.copy(context, activeItem.sha256Hash)
                                            AppHaptics.success(view)
                                            copiedHash = true
                                            statusToast = StatusToastData(
                                                message = "Đã sao chép mã SHA-256",
                                                tone = StatusToastTone.SUCCESS,
                                            )
                                            copyResetJob?.cancel()
                                            copyResetJob = coroutineScope.launch {
                                                delay(2_000L)
                                                copiedHash = false
                                                copyResetJob = null
                                            }
                                        },
                                        modifier = Modifier.size(AppLayout.minTouchTarget),
                                    ) {
                                        if (copiedHash) {
                                            Icon(
                                                imageVector = Icons.Rounded.Check,
                                                contentDescription = "Đã sao chép mã SHA-256",
                                                tint = colors.statusPositive,
                                                modifier = Modifier.size(20.dp),
                                            )
                                        } else {
                                            Icon(
                                                painter = painterResource(id = R.drawable.ic_keben_copy),
                                                contentDescription = "Sao chép mã SHA-256",
                                                tint = colors.accentText,
                                                modifier = Modifier.size(20.dp),
                                            )
                                        }
                                    }
                                }
                            }
                        }
                    }

                    HorizontalDivider(color = colors.cardStroke)

                    Box(
                        modifier = Modifier
                            .fillMaxWidth()
                            .background(colors.canvasBackground)
                            .padding(
                                start = AppLayout.pageHorizontal,
                                top = 12.dp,
                                end = AppLayout.pageHorizontal,
                                bottom = 14.dp,
                            ),
                        contentAlignment = Alignment.Center,
                    ) {
                        Box(
                            modifier = Modifier
                                .widthIn(max = AppLayout.sheetFormMaxWidth)
                                .fillMaxWidth(),
                        ) {
                            if (isAccessibilityFontScale) {
                                Column(
                                    modifier = Modifier.fillMaxWidth(),
                                    verticalArrangement = Arrangement.spacedBy(10.dp),
                                ) {
                                    ProminentCapsuleButton(
                                        text = "Gửi vào hồ sơ",
                                        onClick = { currentOnSendToCase(activeItem) },
                                        enabled = !isExportingPdf,
                                        modifier = Modifier.fillMaxWidth(),
                                        leadingIcon = {
                                            Icon(
                                                painter = painterResource(id = R.drawable.ic_keben_send),
                                                contentDescription = null,
                                                modifier = Modifier.size(18.dp),
                                            )
                                        },
                                    )

                                    SecondaryCapsuleButton(
                                        text = if (isExportingPdf) "Đang tạo PDF…" else "Xuất PDF",
                                        onClick = { confirmsPdfExport = true },
                                        enabled = !isExportingPdf,
                                        modifier = Modifier
                                            .fillMaxWidth()
                                            .semantics {
                                                contentDescription = "Xuất PDF mục này"
                                            },
                                        leadingIcon = {
                                            if (isExportingPdf) {
                                                CircularProgressIndicator(
                                                    modifier = Modifier.size(16.dp),
                                                    color = colors.accentText,
                                                    strokeWidth = 2.dp,
                                                )
                                            } else {
                                                Icon(
                                                    painter = painterResource(id = R.drawable.ic_keben_share),
                                                    contentDescription = null,
                                                    modifier = Modifier.size(18.dp),
                                                )
                                            }
                                        },
                                    )

                                    SecondaryCapsuleButton(
                                        text = "Xóa",
                                        onClick = { currentOnRequestDelete(activeItem) },
                                        enabled = !isExportingPdf,
                                        tint = colors.statusCritical,
                                        modifier = Modifier
                                            .fillMaxWidth()
                                            .semantics {
                                                contentDescription = "Xóa khỏi Két"
                                            },
                                        leadingIcon = {
                                            Icon(
                                                painter = painterResource(id = R.drawable.ic_keben_trash),
                                                contentDescription = null,
                                                modifier = Modifier.size(18.dp),
                                            )
                                        },
                                    )
                                }
                            } else {
                                Row(
                                    modifier = Modifier.fillMaxWidth(),
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                                ) {
                                    Surface(
                                        onClick = { confirmsPdfExport = true },
                                        enabled = !isExportingPdf,
                                        shape = CircleShape,
                                        color = colors.pillTrackBackground,
                                        contentColor = if (!isExportingPdf) colors.accentText else colors.textTertiary,
                                        border = BorderStroke(
                                            1.dp,
                                            if (!isExportingPdf) colors.inputStroke else colors.cardStroke,
                                        ),
                                        shadowElevation = 0.dp,
                                        tonalElevation = 0.dp,
                                        modifier = Modifier
                                            .size(50.dp)
                                            .semantics {
                                                role = Role.Button
                                                contentDescription = if (isExportingPdf) {
                                                    "Đang xuất PDF"
                                                } else {
                                                    "Xuất PDF mục này"
                                                }
                                            },
                                    ) {
                                        Box(contentAlignment = Alignment.Center) {
                                            if (isExportingPdf) {
                                                CircularProgressIndicator(
                                                    modifier = Modifier.size(18.dp),
                                                    color = colors.accentText,
                                                    strokeWidth = 2.dp,
                                                )
                                            } else {
                                                Icon(
                                                    painter = painterResource(id = R.drawable.ic_keben_share),
                                                    contentDescription = null,
                                                    tint = colors.accentText,
                                                    modifier = Modifier.size(20.dp),
                                                )
                                            }
                                        }
                                    }

                                    ProminentCapsuleButton(
                                        text = "Gửi vào hồ sơ",
                                        onClick = { currentOnSendToCase(activeItem) },
                                        enabled = !isExportingPdf,
                                        modifier = Modifier.weight(1f),
                                        leadingIcon = {
                                            Icon(
                                                painter = painterResource(id = R.drawable.ic_keben_send),
                                                contentDescription = null,
                                                modifier = Modifier.size(18.dp),
                                            )
                                        },
                                    )

                                    Surface(
                                        onClick = { currentOnRequestDelete(activeItem) },
                                        enabled = !isExportingPdf,
                                        shape = CircleShape,
                                        color = colors.pillTrackBackground,
                                        contentColor = if (!isExportingPdf) {
                                            colors.statusCritical
                                        } else {
                                            colors.textTertiary
                                        },
                                        border = BorderStroke(
                                            1.dp,
                                            if (!isExportingPdf) colors.inputStroke else colors.cardStroke,
                                        ),
                                        shadowElevation = 0.dp,
                                        tonalElevation = 0.dp,
                                        modifier = Modifier
                                            .size(50.dp)
                                            .semantics {
                                                role = Role.Button
                                                contentDescription = "Xóa khỏi Két"
                                            },
                                    ) {
                                        Box(contentAlignment = Alignment.Center) {
                                            Icon(
                                                painter = painterResource(id = R.drawable.ic_keben_trash),
                                                contentDescription = null,
                                                tint = if (!isExportingPdf) {
                                                    colors.statusCritical
                                                } else {
                                                    colors.textTertiary
                                                },
                                                modifier = Modifier.size(20.dp),
                                            )
                                        }
                                    }
                                }
                            }
                        }
                    }
                }

                StatusToastHost(
                    toast = statusToast,
                    onDismiss = { statusToast = null },
                    modifier = Modifier.align(Alignment.TopCenter),
                )
            }

            if (confirmsPdfExport) {
                VaultPdfShareConfirmationDialog(
                    onConfirm = {
                        confirmsPdfExport = false
                        startExportSinglePdf(activeItem)
                    },
                    onDismiss = { confirmsPdfExport = false },
                )
            }
        }
    }
}

@Composable
private fun VaultVideoPlaybackControls(
    isMuted: Boolean,
    isAccessibilityFontScale: Boolean,
    onToggleMute: () -> Unit,
    onBlurAgain: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val muteLabel = if (isMuted) "Bật âm thanh" else "Tắt âm thanh"
    val muteIconRes = if (isMuted) R.drawable.ic_keben_volume_off else R.drawable.ic_keben_volume_on
    val muteStateDescription = if (isMuted) "Đang tắt tiếng" else "Đang bật tiếng"

    if (isAccessibilityFontScale) {
        Column(
            modifier = modifier.fillMaxWidth(),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            SecondaryCapsuleButton(
                text = muteLabel,
                onClick = onToggleMute,
                modifier = Modifier
                    .fillMaxWidth()
                    .defaultMinSize(minHeight = AppLayout.minTouchTarget)
                    .semantics {
                        stateDescription = muteStateDescription
                    },
                leadingIcon = {
                    Icon(
                        painter = painterResource(id = muteIconRes),
                        contentDescription = null,
                        modifier = Modifier.size(18.dp),
                    )
                },
            )

            SecondaryCapsuleButton(
                text = "Làm mờ lại",
                onClick = onBlurAgain,
                modifier = Modifier
                    .fillMaxWidth()
                    .defaultMinSize(minHeight = AppLayout.minTouchTarget),
                leadingIcon = {
                    Icon(
                        painter = painterResource(id = R.drawable.ic_keben_eye_off),
                        contentDescription = null,
                        modifier = Modifier.size(18.dp),
                    )
                },
            )
        }
    } else {
        Row(
            modifier = modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.spacedBy(10.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            SecondaryCapsuleButton(
                text = muteLabel,
                onClick = onToggleMute,
                modifier = Modifier
                    .weight(1f)
                    .defaultMinSize(minHeight = AppLayout.minTouchTarget)
                    .semantics {
                        stateDescription = muteStateDescription
                    },
                leadingIcon = {
                    Icon(
                        painter = painterResource(id = muteIconRes),
                        contentDescription = null,
                        modifier = Modifier.size(18.dp),
                    )
                },
            )

            SecondaryCapsuleButton(
                text = "Làm mờ lại",
                onClick = onBlurAgain,
                modifier = Modifier
                    .weight(1f)
                    .defaultMinSize(minHeight = AppLayout.minTouchTarget),
                leadingIcon = {
                    Icon(
                        painter = painterResource(id = R.drawable.ic_keben_eye_off),
                        contentDescription = null,
                        modifier = Modifier.size(18.dp),
                    )
                },
            )
        }
    }
}

@Composable
private fun VaultDetailMetadataRow(
    label: String,
    value: String,
    isAccessibilityFontScale: Boolean,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

    if (isAccessibilityFontScale) {
        Column(
            modifier = modifier
                .fillMaxWidth()
                .semantics(mergeDescendants = true) {},
            verticalArrangement = Arrangement.spacedBy(2.dp),
        ) {
            Text(
                text = label,
                style = typography.caption,
                color = colors.textSecondary,
            )
            Text(
                text = value,
                style = typography.detailMedium,
                color = colors.textPrimary,
            )
        }
    } else {
        Row(
            modifier = modifier
                .fillMaxWidth()
                .semantics(mergeDescendants = true) {},
            verticalAlignment = Alignment.Top,
            horizontalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Text(
                text = label,
                style = typography.detail,
                color = colors.textSecondary,
            )
            Text(
                text = value,
                style = typography.detailMedium,
                color = colors.textPrimary,
                textAlign = TextAlign.End,
                modifier = Modifier.weight(1f),
            )
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun EditVaultItemMetadataSheet(
    item: VaultItem,
    vault: EvidenceVaultStore,
    onSaved: () -> Unit,
    onDismiss: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val view = LocalView.current
    val focusManager = LocalFocusManager.current
    val keyboardController = LocalSoftwareKeyboardController.current
    val coroutineScope = rememberCoroutineScope()

    val currentOnSaved by rememberUpdatedState(onSaved)
    val currentOnDismiss by rememberUpdatedState(onDismiss)

    val initialPlatform = remember(item.id, item.platform) {
        VaultPlatformSelection.fromPlatform(item.platform)
    }

    var who by remember(item.id) { mutableStateOf(item.who) }
    var platformSelection by remember(item.id) { mutableStateOf(initialPlatform.first) }
    var customPlatform by remember(item.id) { mutableStateOf(initialPlatform.second) }
    var occurredNote by remember(item.id) { mutableStateOf(item.occurredNote) }
    var errorMessage by remember(item.id) { mutableStateOf<String?>(null) }
    var isSaving by remember(item.id) { mutableStateOf(false) }
    var confirmsDiscard by remember(item.id) { mutableStateOf(false) }

    val effectivePlatform = when (val selection = platformSelection) {
        VaultPlatformSelection.None -> ""
        is VaultPlatformSelection.Preset -> selection.name
        VaultPlatformSelection.Custom -> customPlatform
    }

    val hasChanges = who.trim() != item.who ||
        effectivePlatform.trim() != item.platform ||
        occurredNote.trim() != item.occurredNote

    fun handleRequestClose() {
        if (isSaving) {
            return
        }
        focusManager.clearFocus()
        keyboardController?.hide()
        if (hasChanges) {
            confirmsDiscard = true
        } else {
            currentOnDismiss()
        }
    }

    fun saveChanges() {
        if (isSaving || !hasChanges) {
            return
        }
        focusManager.clearFocus()
        keyboardController?.hide()
        isSaving = true
        errorMessage = null
        coroutineScope.launch {
            try {
                vault.updateItemMetadata(
                    id = item.id,
                    who = who,
                    platform = effectivePlatform,
                    occurredNote = occurredNote,
                )
                AppHaptics.success(view)
                currentOnSaved()
                currentOnDismiss()
            } catch (cancellation: CancellationException) {
                throw cancellation
            } catch (error: Exception) {
                AppHaptics.error(view)
                errorMessage = resolveVaultErrorMessage(error)
            } finally {
                isSaving = false
            }
        }
    }

    val isSavingState = rememberUpdatedState(isSaving)
    val hasChangesState = rememberUpdatedState(hasChanges)

    val elevatedColors = keBenColors(
        darkTheme = KeBenTheme.isDark,
        highContrast = KeBenTheme.isHighContrast,
        elevated = true,
    )
    val sheetState = rememberModalBottomSheetState(
        skipPartiallyExpanded = true,
        confirmValueChange = { targetValue ->
            if (targetValue == SheetValue.Hidden) {
                when {
                    isSavingState.value -> false
                    hasChangesState.value -> {
                        confirmsDiscard = true
                        false
                    }
                    else -> true
                }
            } else {
                true
            }
        },
    )

    ModalBottomSheet(
        onDismissRequest = { handleRequestClose() },
        modifier = modifier,
        sheetState = sheetState,
        sheetGesturesEnabled = !isSaving,
        containerColor = elevatedColors.surfaceBackground,
        contentColor = elevatedColors.textPrimary,
        tonalElevation = 0.dp,
        dragHandle = {
            BottomSheetDefaults.DragHandle(color = elevatedColors.textTertiary.copy(alpha = 0.4f))
        },
        contentWindowInsets = { WindowInsets.safeDrawing.only(WindowInsetsSides.Top) },
        properties = ModalBottomSheetProperties(
            securePolicy = SecureFlagPolicy.SecureOn,
            shouldDismissOnBackPress = !isSaving,
            shouldDismissOnClickOutside = !isSaving,
        ),
    ) {
        ApplyWindowSecureFlag(enabled = true)

        CompositionLocalProvider(LocalKeBenColors provides elevatedColors) {
            val colors = KeBenTheme.colors
            val typography = KeBenTheme.typography

            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .windowInsetsPadding(
                        WindowInsets.safeDrawing.only(
                            WindowInsetsSides.Horizontal + WindowInsetsSides.Bottom,
                        ),
                    )
                    .imePadding(),
                horizontalAlignment = Alignment.CenterHorizontally,
            ) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(horizontal = 8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    IconButton(
                        onClick = { handleRequestClose() },
                        enabled = !isSaving,
                        modifier = Modifier.size(AppLayout.minTouchTarget),
                    ) {
                        Icon(
                            painter = painterResource(id = R.drawable.ic_keben_close),
                            contentDescription = "Hủy",
                            tint = if (isSaving) colors.textTertiary else colors.textPrimary,
                            modifier = Modifier.size(20.dp),
                        )
                    }

                    Text(
                        text = "Sửa ghi chú",
                        style = typography.action,
                        color = colors.textPrimary,
                        textAlign = TextAlign.Center,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier
                            .weight(1f)
                            .semantics { heading() },
                    )

                    TextButton(
                        onClick = { saveChanges() },
                        enabled = hasChanges && !isSaving,
                        modifier = Modifier.defaultMinSize(
                            minWidth = AppLayout.minTouchTarget,
                            minHeight = AppLayout.minTouchTarget,
                        ),
                    ) {
                        if (isSaving) {
                            CircularProgressIndicator(
                                modifier = Modifier.size(18.dp),
                                color = colors.accentText,
                                strokeWidth = 2.dp,
                            )
                        } else {
                            Text(
                                text = "Lưu",
                                style = typography.action,
                                color = if (hasChanges) colors.accentText else colors.textTertiary,
                            )
                        }
                    }
                }

                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .weight(1f, fill = false)
                        .verticalScroll(rememberScrollState())
                        .padding(
                            horizontal = AppLayout.pageHorizontal,
                            vertical = AppLayout.compactSpacing,
                        ),
                    horizontalAlignment = Alignment.CenterHorizontally,
                ) {
                    Column(
                        modifier = Modifier
                            .widthIn(max = AppLayout.sheetFormMaxWidth)
                            .fillMaxWidth()
                            .padding(bottom = AppLayout.pageBottom),
                        verticalArrangement = Arrangement.spacedBy(AppLayout.itemSpacing),
                    ) {
                        AppCard(modifier = Modifier.fillMaxWidth()) {
                            Column(
                                modifier = Modifier.fillMaxWidth(),
                                verticalArrangement = Arrangement.spacedBy(12.dp),
                            ) {
                                Text(
                                    text = "Thông tin bối cảnh",
                                    style = typography.detailSemibold,
                                    color = colors.textSecondary,
                                    modifier = Modifier.semantics { heading() },
                                )

                                VaultMetadataFieldsBlock(
                                    who = who,
                                    onWhoChange = { rawValue ->
                                        errorMessage = null
                                        who = CaseTextFormat.truncateUnicodeScalars(
                                            rawValue,
                                            EvidenceVaultStore.MAX_WHO_SCALARS,
                                        )
                                    },
                                    platformSelection = platformSelection,
                                    onPlatformSelectionChange = { selection ->
                                        errorMessage = null
                                        platformSelection = selection
                                        AppHaptics.selection(view)
                                    },
                                    customPlatform = customPlatform,
                                    onCustomPlatformChange = { rawValue ->
                                        errorMessage = null
                                        customPlatform = CaseTextFormat.truncateUnicodeScalars(
                                            rawValue,
                                            EvidenceVaultStore.MAX_PLATFORM_SCALARS,
                                        )
                                    },
                                    occurredNote = occurredNote,
                                    onOccurredNoteChange = { rawValue ->
                                        errorMessage = null
                                        occurredNote = CaseTextFormat.truncateUnicodeScalars(
                                            rawValue,
                                            EvidenceVaultStore.MAX_OCCURRED_NOTE_SCALARS,
                                        )
                                    },
                                    enabled = !isSaving,
                                )
                            }
                        }

                        Text(
                            text = "Tệp gốc và mã đối chiếu SHA-256 không bị thay đổi khi cập nhật ghi chú.",
                            style = typography.caption,
                            color = colors.textSecondary,
                            modifier = Modifier.padding(horizontal = 4.dp),
                        )

                        val activeError = errorMessage
                        if (activeError != null) {
                            NoticeBanner(
                                message = activeError,
                                tint = colors.statusCritical,
                                iconRes = R.drawable.ic_keben_warning,
                                modifier = Modifier.semantics {
                                    liveRegion = LiveRegionMode.Assertive
                                },
                            )
                        }
                    }
                }
            }

            if (confirmsDiscard) {
                AlertDialog(
                    onDismissRequest = { confirmsDiscard = false },
                    shape = RoundedCornerShape(AppLayout.cardCornerRadius),
                    containerColor = colors.cardBackground,
                    titleContentColor = colors.textPrimary,
                    textContentColor = colors.textSecondary,
                    title = {
                        Text(
                            text = "Bỏ thay đổi ghi chú?",
                            style = typography.title3,
                            color = colors.textPrimary,
                        )
                    },
                    text = {
                        Text(
                            text = "Những chỉnh sửa ghi chú chưa lưu sẽ bị hủy.",
                            style = typography.subheadline,
                            color = colors.textSecondary,
                        )
                    },
                    confirmButton = {
                        TextButton(
                            onClick = {
                                confirmsDiscard = false
                                currentOnDismiss()
                            },
                        ) {
                            Text(
                                text = "Bỏ thay đổi",
                                style = typography.action,
                                color = colors.statusCritical,
                            )
                        }
                    },
                    dismissButton = {
                        TextButton(onClick = { confirmsDiscard = false }) {
                            Text(
                                text = "Tiếp tục chỉnh sửa",
                                style = typography.bodyMedium,
                                color = colors.textSecondary,
                            )
                        }
                    },
                )
            }
        }
    }
}

@DrawableRes
private fun vaultCaseLaneIconRes(lane: CaseLane): Int = when (lane) {
    CaseLane.RED -> R.drawable.ic_keben_warning
    CaseLane.ORANGE -> R.drawable.ic_keben_warning
    CaseLane.YELLOW -> R.drawable.ic_keben_info
    CaseLane.GREEN -> R.drawable.ic_keben_shield
}

@DrawableRes
private fun vaultCaseStatusIconRes(status: CaseStatus): Int = when (status) {
    CaseStatus.NEW -> R.drawable.ic_keben_send
    CaseStatus.ACCEPTED -> R.drawable.ic_keben_friends
    CaseStatus.IN_PROGRESS -> R.drawable.ic_keben_clock
    CaseStatus.PENDING_VERIFICATION -> R.drawable.ic_keben_clock
    CaseStatus.CLOSED -> R.drawable.ic_keben_check_circle
}

@Composable
private fun VaultCaseTargetRow(
    caseItem: CaseItem,
    sensitiveNote: String,
    enabled: Boolean,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val density = LocalDensity.current
    val isAccessibilityFontScale = density.fontScale >= VAULT_ACCESSIBILITY_FONT_SCALE
    val laneColor = KeBenTheme.laneColor(caseItem.lane.rawValue, colors)
    val statusColor = KeBenTheme.statusColor(caseItem.status.rawValue, colors)

    AppCard(
        modifier = modifier.fillMaxWidth(),
        padding = PaddingValues(14.dp),
        onClick = if (enabled) onClick else null,
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .defaultMinSize(minHeight = AppLayout.minTouchTarget),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Icon(
                painter = painterResource(id = vaultCaseLaneIconRes(caseItem.lane)),
                contentDescription = null,
                tint = laneColor,
                modifier = Modifier.size(20.dp),
            )

            Column(
                modifier = Modifier.weight(1f),
                verticalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                if (isAccessibilityFontScale) {
                    Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
                        Text(
                            text = caseItem.caseCode,
                            style = typography.action,
                            color = colors.textPrimary,
                        )
                        Row(
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(4.dp),
                        ) {
                            Icon(
                                painter = painterResource(id = vaultCaseStatusIconRes(caseItem.status)),
                                contentDescription = null,
                                tint = statusColor,
                                modifier = Modifier.size(14.dp),
                            )
                            Text(
                                text = caseItem.status.label,
                                style = typography.detailSemibold,
                                color = statusColor,
                            )
                        }
                    }
                    Text(
                        text = caseItem.category.label,
                        style = typography.detail,
                        color = colors.textSecondary,
                    )
                    Text(
                        text = caseItem.lane.label,
                        style = typography.captionSemibold,
                        color = laneColor,
                    )
                } else {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        Text(
                            text = caseItem.caseCode,
                            style = typography.action,
                            color = colors.textPrimary,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier.weight(1f),
                        )
                        Row(
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(4.dp),
                        ) {
                            Icon(
                                painter = painterResource(id = vaultCaseStatusIconRes(caseItem.status)),
                                contentDescription = null,
                                tint = statusColor,
                                modifier = Modifier.size(14.dp),
                            )
                            Text(
                                text = caseItem.status.label,
                                style = typography.detailSemibold,
                                color = statusColor,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                    }

                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        Text(
                            text = caseItem.category.label,
                            style = typography.detail,
                            color = colors.textSecondary,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier.weight(1f, fill = false),
                        )
                        Text(
                            text = "·",
                            style = typography.caption,
                            color = colors.textSecondary,
                        )
                        Text(
                            text = caseItem.lane.label,
                            style = typography.captionSemibold,
                            color = laneColor,
                            maxLines = 1,
                        )
                    }
                }

                if (caseItem.category == CaseCategory.SENSITIVE_MEDIA) {
                    Text(
                        text = sensitiveNote,
                        style = typography.caption,
                        color = colors.laneRed,
                    )
                }
            }

            Icon(
                painter = painterResource(id = R.drawable.ic_keben_chevron_right),
                contentDescription = null,
                tint = colors.textTertiary,
                modifier = Modifier.size(18.dp),
            )
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun SendVaultItemToCaseSheet(
    appState: AppState,
    vault: EvidenceVaultStore,
    item: VaultItem,
    onCreateNewCaseWithItem: (VaultItem) -> Unit,
    onAttached: (caseCode: String) -> Unit,
    onDismiss: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val view = LocalView.current
    val coroutineScope = rememberCoroutineScope()

    val currentOnCreateNewCaseWithItem by rememberUpdatedState(onCreateNewCaseWithItem)
    val currentOnAttached by rememberUpdatedState(onAttached)
    val currentOnDismiss by rememberUpdatedState(onDismiss)

    var cases by remember { mutableStateOf<List<CaseItem>>(emptyList()) }
    var isLoading by remember { mutableStateOf(true) }
    var isUploading by remember { mutableStateOf(false) }
    var errorMessage by remember { mutableStateOf<String?>(null) }
    var metadataOnlyCandidate by remember { mutableStateOf<SingleItemMetadataCandidate?>(null) }

    val openCases = remember(cases) {
        cases.filter { caseItem -> caseItem.status != CaseStatus.CLOSED }
    }
    val closedCount = cases.size - openCases.size

    suspend fun loadCases() {
        isLoading = true
        errorMessage = null
        try {
            cases = appState.fetchCasesCoalesced(maxAgeMillis = VAULT_CASES_CACHE_MAX_AGE_MS)
        } catch (cancellation: CancellationException) {
            throw cancellation
        } catch (error: Exception) {
            errorMessage = resolveVaultErrorMessage(error, appState)
        } finally {
            isLoading = false
        }
    }

    fun uploadMetadataOnly(targetCase: CaseItem) {
        if (isUploading) {
            return
        }
        isUploading = true
        errorMessage = null
        coroutineScope.launch {
            try {
                val isSensitive = targetCase.category == CaseCategory.SENSITIVE_MEDIA
                val rawNote = item.combinedMetadataNote.ifEmpty { item.filename }
                val boundedNote = if (isSensitive) {
                    CaseEvidenceSupport.formatSensitiveNote(rawNote)
                } else {
                    CaseTextFormat.truncateUnicodeScalars(
                        rawNote,
                        EvidenceVaultStore.MAX_METADATA_NOTE_SCALARS,
                    )
                }
                val safeMime = VaultFormatters.sanitizedMetadataMimeType(item.mimeType)
                appState.authorized { auth ->
                    appState.api.uploadCaseAttachmentMetadata(
                        caseId = targetCase.id,
                        mimeType = safeMime,
                        metadataNote = boundedNote,
                        sha256Hash = item.sha256Hash,
                        sensitiveUnder18 = isSensitive,
                        auth = auth,
                    )
                }
                appState.invalidateCasesCache()
                AppHaptics.success(view)
                currentOnAttached(targetCase.caseCode)
                currentOnDismiss()
            } catch (cancellation: CancellationException) {
                throw cancellation
            } catch (error: Exception) {
                AppHaptics.error(view)
                errorMessage = resolveVaultErrorMessage(error, appState)
            } finally {
                isUploading = false
            }
        }
    }

    fun attachToCase(targetCase: CaseItem) {
        if (isUploading) {
            return
        }
        errorMessage = null
        metadataOnlyCandidate = null

        val immediateCandidate = resolveImmediateSingleItemMetadataCandidate(
            item = item,
            targetCase = targetCase,
        )
        if (immediateCandidate != null) {
            metadataOnlyCandidate = immediateCandidate
            return
        }

        isUploading = true
        coroutineScope.launch {
            var tempUploadFile: File? = null
            var uploadData: ByteArray? = null
            try {
                if (item.isVideo) {
                    val estimatedSize = vault.estimatePlaintextByteSize(item)
                    if (estimatedSize != null && estimatedSize > EvidenceVaultStore.MAX_SERVER_UPLOAD_BYTES.toLong()) {
                        metadataOnlyCandidate = SingleItemMetadataCandidate.Oversized(targetCase)
                        return@launch
                    }
                }

                val decryptedFile = vault.decryptToTemporaryFile(item, prefix = "keben-upload-")
                tempUploadFile = decryptedFile
                val effectiveMime = item.mimeType.substringBefore(';').trim().lowercase(Locale.ROOT)
                val decryptedLength = decryptedFile.length()
                val boundedNote = CaseTextFormat.truncateUnicodeScalars(
                    item.combinedMetadataNote,
                    EvidenceVaultStore.MAX_METADATA_NOTE_SCALARS,
                )

                if (item.isVideo) {
                    if (decryptedLength > EvidenceVaultStore.MAX_SERVER_UPLOAD_BYTES.toLong()) {
                        metadataOnlyCandidate = SingleItemMetadataCandidate.Oversized(targetCase)
                        return@launch
                    }
                    appState.authorized { auth ->
                        appState.api.uploadCaseAttachmentMultipart(
                            caseId = targetCase.id,
                            file = decryptedFile,
                            filename = item.filename,
                            mimeType = effectiveMime,
                            metadataNote = boundedNote,
                            sha256Hash = item.sha256Hash,
                            sensitiveUnder18 = false,
                            auth = auth,
                        )
                    }
                } else {
                    val sanitized = withContext(Dispatchers.Default) {
                        val activeContext = currentCoroutineContext()
                        MediaBitmapSupport.sanitizeImageFileForUpload(
                            imageFile = decryptedFile,
                            suggestedMime = effectiveMime,
                            maxBytes = EvidenceVaultStore.MAX_SERVER_UPLOAD_BYTES,
                            preferredMaxBytes = EvidenceVaultStore.MAX_SERVER_UPLOAD_BYTES,
                            dimensions = MediaBitmapSupport.DEFAULT_TRANSCODE_DIMENSIONS,
                            qualities = MediaBitmapSupport.VAULT_TRANSCODE_QUALITIES,
                            sha256Provider = AesGcmCrypto::sha256Hex,
                            checkCancellation = { activeContext.ensureActive() },
                        )
                    }
                    if (sanitized == null || sanitized.bytes.size > EvidenceVaultStore.MAX_SERVER_UPLOAD_BYTES) {
                        sanitized?.bytes?.let { bytes -> Arrays.fill(bytes, 0.toByte()) }
                        metadataOnlyCandidate = SingleItemMetadataCandidate.Oversized(targetCase)
                        return@launch
                    }
                    uploadData = sanitized.bytes
                    appState.authorized { auth ->
                        appState.api.uploadCaseAttachmentMultipart(
                            caseId = targetCase.id,
                            fileData = sanitized.bytes,
                            filename = sanitized.filename,
                            mimeType = sanitized.mimeType,
                            metadataNote = boundedNote,
                            sha256Hash = sanitized.sha256Hex,
                            sensitiveUnder18 = false,
                            auth = auth,
                        )
                    }
                }
                appState.invalidateCasesCache()
                AppHaptics.success(view)
                currentOnAttached(targetCase.caseCode)
                currentOnDismiss()
            } catch (cancellation: CancellationException) {
                throw cancellation
            } catch (error: Exception) {
                AppHaptics.error(view)
                errorMessage = resolveVaultErrorMessage(error, appState)
            } finally {
                uploadData?.let { bytes -> Arrays.fill(bytes, 0.toByte()) }
                vault.deleteTemporaryFileAsync(tempUploadFile)
                isUploading = false
            }
        }
    }

    LaunchedEffect(Unit) {
        loadCases()
    }

    val isUploadingState = rememberUpdatedState(isUploading)
    val elevatedColors = keBenColors(
        darkTheme = KeBenTheme.isDark,
        highContrast = KeBenTheme.isHighContrast,
        elevated = true,
    )
    val sheetState = rememberModalBottomSheetState(
        skipPartiallyExpanded = true,
        confirmValueChange = { targetValue ->
            targetValue != SheetValue.Hidden || !isUploadingState.value
        },
    )

    ModalBottomSheet(
        onDismissRequest = {
            if (!isUploading) {
                currentOnDismiss()
            }
        },
        modifier = modifier,
        sheetState = sheetState,
        sheetGesturesEnabled = !isUploading,
        containerColor = elevatedColors.surfaceBackground,
        contentColor = elevatedColors.textPrimary,
        tonalElevation = 0.dp,
        dragHandle = {
            BottomSheetDefaults.DragHandle(color = elevatedColors.textTertiary.copy(alpha = 0.4f))
        },
        contentWindowInsets = { WindowInsets.safeDrawing.only(WindowInsetsSides.Top) },
        properties = ModalBottomSheetProperties(
            securePolicy = SecureFlagPolicy.SecureOn,
            shouldDismissOnBackPress = !isUploading,
            shouldDismissOnClickOutside = !isUploading,
        ),
    ) {
        ApplyWindowSecureFlag(enabled = true)

        CompositionLocalProvider(LocalKeBenColors provides elevatedColors) {
            val colors = KeBenTheme.colors
            val typography = KeBenTheme.typography

            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .windowInsetsPadding(
                        WindowInsets.safeDrawing.only(
                            WindowInsetsSides.Horizontal + WindowInsetsSides.Bottom,
                        ),
                    ),
            ) {
                Column(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalAlignment = Alignment.CenterHorizontally,
                ) {
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(horizontal = 8.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        IconButton(
                            onClick = {
                                if (!isUploading) {
                                    currentOnDismiss()
                                }
                            },
                            enabled = !isUploading,
                            modifier = Modifier.size(AppLayout.minTouchTarget),
                        ) {
                            Icon(
                                painter = painterResource(id = R.drawable.ic_keben_close),
                                contentDescription = "Đóng",
                                tint = if (isUploading) colors.textTertiary else colors.textPrimary,
                                modifier = Modifier.size(20.dp),
                            )
                        }

                        Text(
                            text = "Gửi vào hồ sơ",
                            style = typography.action,
                            color = colors.textPrimary,
                            textAlign = TextAlign.Center,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier
                                .weight(1f)
                                .semantics { heading() },
                        )

                        Spacer(modifier = Modifier.size(AppLayout.minTouchTarget))
                    }

                    when {
                        isLoading -> {
                            Column(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .padding(vertical = 48.dp),
                                horizontalAlignment = Alignment.CenterHorizontally,
                                verticalArrangement = Arrangement.spacedBy(12.dp),
                            ) {
                                CircularProgressIndicator(
                                    modifier = Modifier.size(24.dp),
                                    color = colors.accentText,
                                    strokeWidth = 2.dp,
                                )
                                Text(
                                    text = "Đang tải danh sách hồ sơ…",
                                    style = typography.detail,
                                    color = colors.textSecondary,
                                )
                            }
                        }

                        openCases.isEmpty() -> {
                            Column(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .verticalScroll(rememberScrollState())
                                    .padding(
                                        horizontal = AppLayout.pageHorizontal,
                                        vertical = 24.dp,
                                    ),
                                horizontalAlignment = Alignment.CenterHorizontally,
                            ) {
                                Column(
                                    modifier = Modifier
                                        .widthIn(max = AppLayout.sheetFormMaxWidth)
                                        .fillMaxWidth(),
                                    horizontalAlignment = Alignment.CenterHorizontally,
                                    verticalArrangement = Arrangement.spacedBy(14.dp),
                                ) {
                                    val activeError = errorMessage
                                    if (activeError != null) {
                                        NoticeBanner(
                                            message = activeError,
                                            tint = colors.statusCritical,
                                            iconRes = R.drawable.ic_keben_warning,
                                        )
                                        SecondaryCapsuleButton(
                                            text = "Thử lại",
                                            onClick = {
                                                coroutineScope.launch { loadCases() }
                                            },
                                            leadingIcon = {
                                                Icon(
                                                    painter = painterResource(id = R.drawable.ic_keben_refresh),
                                                    contentDescription = null,
                                                    modifier = Modifier.size(18.dp),
                                                )
                                            },
                                        )
                                    } else {
                                        Icon(
                                            painter = painterResource(id = R.drawable.ic_keben_vault),
                                            contentDescription = null,
                                            tint = colors.textSecondary,
                                            modifier = Modifier.size(40.dp),
                                        )
                                        Text(
                                            text = if (closedCount > 0) {
                                                "Bạn chưa có hồ sơ đang mở"
                                            } else {
                                                "Bạn chưa có hồ sơ nào"
                                            },
                                            style = typography.action,
                                            color = colors.textPrimary,
                                            textAlign = TextAlign.Center,
                                        )
                                        Text(
                                            text = if (closedCount > 0) {
                                                "Hồ sơ đã đóng không thể đính kèm thêm tệp. Hãy tạo báo cáo mới kèm bằng chứng này."
                                            } else {
                                                "Tạo báo cáo mới và đính kèm ngay bằng chứng này."
                                            },
                                            style = typography.detail,
                                            color = colors.textSecondary,
                                            textAlign = TextAlign.Center,
                                        )
                                        ProminentCapsuleButton(
                                            text = "Tạo báo cáo mới kèm bằng chứng này",
                                            onClick = { currentOnCreateNewCaseWithItem(item) },
                                            modifier = Modifier
                                                .fillMaxWidth()
                                                .padding(top = 4.dp),
                                            leadingIcon = {
                                                Icon(
                                                    painter = painterResource(id = R.drawable.ic_keben_plus),
                                                    contentDescription = null,
                                                    modifier = Modifier.size(18.dp),
                                                )
                                            },
                                        )
                                    }
                                }
                            }
                        }

                        else -> {
                            val activeError = errorMessage
                            val candidate = metadataOnlyCandidate
                            if (activeError != null || candidate != null) {
                                Column(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .background(colors.surfaceBackground)
                                        .padding(
                                            horizontal = AppLayout.pageHorizontal,
                                            vertical = 10.dp,
                                        ),
                                    horizontalAlignment = Alignment.CenterHorizontally,
                                ) {
                                    Column(
                                        modifier = Modifier
                                            .widthIn(max = AppLayout.sheetFormMaxWidth)
                                            .fillMaxWidth(),
                                        verticalArrangement = Arrangement.spacedBy(10.dp),
                                    ) {
                                        if (activeError != null) {
                                            NoticeBanner(
                                                message = activeError,
                                                tint = colors.statusCritical,
                                                iconRes = R.drawable.ic_keben_warning,
                                                modifier = Modifier.semantics {
                                                    liveRegion = LiveRegionMode.Assertive
                                                },
                                            )
                                        }

                                        if (candidate != null) {
                                            when (candidate) {
                                                is SingleItemMetadataCandidate.SensitiveMedia -> {
                                                    NoticeBanner(
                                                        message = "Hồ sơ ${candidate.caseItem.caseCode} chỉ nhận mô tả và mã đối chiếu vì liên quan đến nội dung nhạy cảm.",
                                                        tint = colors.laneRed,
                                                        iconRes = R.drawable.ic_keben_hand_stop,
                                                        modifier = Modifier.semantics {
                                                            liveRegion = LiveRegionMode.Assertive
                                                        },
                                                    )
                                                    ProminentCapsuleButton(
                                                        text = "Gửi mô tả và mã đối chiếu",
                                                        onClick = { uploadMetadataOnly(candidate.caseItem) },
                                                        enabled = !isUploading,
                                                        isDestructive = true,
                                                        modifier = Modifier.fillMaxWidth(),
                                                    )
                                                }
                                                is SingleItemMetadataCandidate.Oversized -> {
                                                    val mediaLabel = if (item.isVideo) "Video" else "Ảnh"
                                                    NoticeBanner(
                                                        message = "$mediaLabel trên 5 MB. Hồ sơ ${candidate.caseItem.caseCode} chỉ nhận ghi chú và mã đối chiếu.",
                                                        tint = colors.statusWarning,
                                                        iconRes = R.drawable.ic_keben_warning,
                                                        modifier = Modifier.semantics {
                                                            liveRegion = LiveRegionMode.Assertive
                                                        },
                                                    )
                                                    ProminentCapsuleButton(
                                                        text = "Gửi ghi chú và mã đối chiếu",
                                                        onClick = { uploadMetadataOnly(candidate.caseItem) },
                                                        enabled = !isUploading,
                                                        modifier = Modifier.fillMaxWidth(),
                                                    )
                                                }
                                                is SingleItemMetadataCandidate.UnsupportedFormat -> {
                                                    NoticeBanner(
                                                        message = "Định dạng video chưa hỗ trợ tải trực tiếp lên máy chủ. Hồ sơ ${candidate.caseItem.caseCode} chỉ nhận ghi chú và mã đối chiếu.",
                                                        tint = colors.statusWarning,
                                                        iconRes = R.drawable.ic_keben_warning,
                                                        modifier = Modifier.semantics {
                                                            liveRegion = LiveRegionMode.Assertive
                                                        },
                                                    )
                                                    ProminentCapsuleButton(
                                                        text = "Gửi ghi chú và mã đối chiếu",
                                                        onClick = { uploadMetadataOnly(candidate.caseItem) },
                                                        enabled = !isUploading,
                                                        modifier = Modifier.fillMaxWidth(),
                                                    )
                                                }
                                            }
                                        }
                                    }
                                }
                                HorizontalDivider(color = colors.cardStroke)
                            }

                            LazyColumn(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .weight(1f, fill = false),
                                contentPadding = PaddingValues(
                                    start = AppLayout.pageHorizontal,
                                    top = 12.dp,
                                    end = AppLayout.pageHorizontal,
                                    bottom = AppLayout.pageBottom,
                                ),
                                verticalArrangement = Arrangement.spacedBy(12.dp),
                                horizontalAlignment = Alignment.CenterHorizontally,
                            ) {
                                item(
                                    key = "create-new-report",
                                    contentType = "create-new-report",
                                ) {
                                    AppCard(
                                        modifier = Modifier
                                            .widthIn(max = AppLayout.sheetFormMaxWidth)
                                            .fillMaxWidth(),
                                        padding = PaddingValues(14.dp),
                                        onClick = if (!isUploading) {
                                            { currentOnCreateNewCaseWithItem(item) }
                                        } else {
                                            null
                                        },
                                    ) {
                                        Row(
                                            modifier = Modifier
                                                .fillMaxWidth()
                                                .defaultMinSize(minHeight = AppLayout.minTouchTarget),
                                            verticalAlignment = Alignment.CenterVertically,
                                            horizontalArrangement = Arrangement.spacedBy(10.dp),
                                        ) {
                                            Icon(
                                                painter = painterResource(id = R.drawable.ic_keben_plus),
                                                contentDescription = null,
                                                tint = colors.accentText,
                                                modifier = Modifier.size(20.dp),
                                            )
                                            Text(
                                                text = "Tạo báo cáo mới kèm bằng chứng này",
                                                style = typography.detailSemibold,
                                                color = colors.accentText,
                                            )
                                        }
                                    }
                                }

                                item(
                                    key = "open-cases-header",
                                    contentType = "section-header",
                                ) {
                                    Text(
                                        text = "Chọn hồ sơ đang mở để đính kèm",
                                        style = typography.detailSemibold,
                                        color = colors.textSecondary,
                                        modifier = Modifier
                                            .widthIn(max = AppLayout.sheetFormMaxWidth)
                                            .fillMaxWidth()
                                            .padding(top = 4.dp)
                                            .semantics { heading() },
                                    )
                                }

                                items(
                                    items = openCases,
                                    key = { caseItem -> caseItem.id },
                                    contentType = { "case-target-row" },
                                ) { caseItem ->
                                    VaultCaseTargetRow(
                                        caseItem = caseItem,
                                        sensitiveNote = if (item.isVideo) {
                                            "Chỉ nhận mô tả & SHA-256 (không gửi video gốc)"
                                        } else {
                                            "Chỉ nhận mô tả & SHA-256 (không gửi ảnh gốc)"
                                        },
                                        enabled = !isUploading,
                                        onClick = { attachToCase(caseItem) },
                                        modifier = Modifier.widthIn(max = AppLayout.sheetFormMaxWidth),
                                    )
                                }

                                if (closedCount > 0) {
                                    item(
                                        key = "closed-cases-footer",
                                        contentType = "closed-cases-footer",
                                    ) {
                                        Text(
                                            text = "$closedCount hồ sơ đã đóng không thể đính kèm thêm bằng chứng.",
                                            style = typography.caption,
                                            color = colors.textSecondary,
                                            modifier = Modifier
                                                .widthIn(max = AppLayout.sheetFormMaxWidth)
                                                .fillMaxWidth()
                                                .padding(horizontal = 4.dp),
                                        )
                                    }
                                }
                            }
                        }
                    }
                }

                if (isUploading) {
                    Box(
                        modifier = Modifier
                            .matchParentSize()
                            .background(Color.Black.copy(alpha = 0.24f))
                            .pointerInput(Unit) {
                                detectTapGestures {}
                            },
                        contentAlignment = Alignment.Center,
                    ) {
                        AppCard(padding = PaddingValues(20.dp)) {
                            Row(
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(12.dp),
                            ) {
                                CircularProgressIndicator(
                                    modifier = Modifier.size(20.dp),
                                    color = colors.accentText,
                                    strokeWidth = 2.dp,
                                )
                                Text(
                                    text = "Đang gửi bằng chứng…",
                                    style = typography.detailMedium,
                                    color = colors.textPrimary,
                                )
                            }
                        }
                    }
                }
            }
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun SendVaultPdfPackToCaseSheet(
    appState: AppState,
    vault: EvidenceVaultStore,
    items: StableList<VaultItem>,
    onCreateNewReport: () -> Unit,
    onAttached: (caseCode: String) -> Unit,
    onDismiss: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val view = LocalView.current
    val coroutineScope = rememberCoroutineScope()

    val currentOnCreateNewReport by rememberUpdatedState(onCreateNewReport)
    val currentOnAttached by rememberUpdatedState(onAttached)
    val currentOnDismiss by rememberUpdatedState(onDismiss)

    var cases by remember { mutableStateOf<List<CaseItem>>(emptyList()) }
    var isLoading by remember { mutableStateOf(true) }
    var isUploading by remember { mutableStateOf(false) }
    var errorMessage by remember { mutableStateOf<String?>(null) }
    var metadataCandidate by remember { mutableStateOf<PdfPackMetadataCandidate?>(null) }

    val openCases = remember(cases) {
        cases.filter { caseItem -> caseItem.status != CaseStatus.CLOSED }
    }
    val closedCount = cases.size - openCases.size

    fun buildNonSensitiveSummaryNote(): String {
        val summaryEntries = items.take(5).joinToString("; ") { vaultItem ->
            val shortHash = vaultItem.sha256Hash.take(12)
            "${vaultItem.filename} [$shortHash]"
        }
        return CaseTextFormat.truncateUnicodeScalars(
            "Gói PDF bằng chứng (${items.size} mục): $summaryEntries",
            EvidenceVaultStore.MAX_METADATA_NOTE_SCALARS,
        )
    }

    suspend fun loadCases() {
        isLoading = true
        errorMessage = null
        try {
            cases = appState.fetchCasesCoalesced(maxAgeMillis = VAULT_CASES_CACHE_MAX_AGE_MS)
        } catch (cancellation: CancellationException) {
            throw cancellation
        } catch (error: Exception) {
            errorMessage = resolveVaultErrorMessage(error, appState)
        } finally {
            isLoading = false
        }
    }

    fun uploadSensitiveMetadataOnly(targetCase: CaseItem) {
        if (isUploading) {
            return
        }
        isUploading = true
        errorMessage = null
        coroutineScope.launch {
            try {
                val anchorHash = items.firstOrNull()?.sha256Hash.orEmpty()
                val rawList = items.take(5).joinToString("; ") { vaultItem ->
                    "${vaultItem.filename} (${vaultItem.sha256Hash.take(12)})"
                }
                val note = CaseTextFormat.truncateUnicodeScalars(
                    "[Cảnh báo: hồ sơ nhạy cảm dưới 18 tuổi — không tải gói PDF lên máy chủ] Gồm ${items.size} mục: $rawList",
                    EvidenceVaultStore.MAX_METADATA_NOTE_SCALARS,
                )
                appState.authorized { auth ->
                    appState.api.uploadCaseAttachmentMetadata(
                        caseId = targetCase.id,
                        mimeType = "application/pdf",
                        metadataNote = note,
                        sha256Hash = anchorHash,
                        sensitiveUnder18 = true,
                        auth = auth,
                    )
                }
                appState.invalidateCasesCache()
                AppHaptics.success(view)
                currentOnAttached(targetCase.caseCode)
                currentOnDismiss()
            } catch (cancellation: CancellationException) {
                throw cancellation
            } catch (error: Exception) {
                AppHaptics.error(view)
                errorMessage = resolveVaultErrorMessage(error, appState)
            } finally {
                isUploading = false
            }
        }
    }

    fun uploadOversizedMetadataOnly(targetCase: CaseItem, sha256: String) {
        if (isUploading) {
            return
        }
        isUploading = true
        errorMessage = null
        coroutineScope.launch {
            try {
                val note = CaseTextFormat.truncateUnicodeScalars(
                    "[Gói PDF tổng hợp ${items.size} bằng chứng vượt quá 5 MB — chỉ gửi mã đối chiếu SHA-256] ${buildNonSensitiveSummaryNote()}",
                    EvidenceVaultStore.MAX_METADATA_NOTE_SCALARS,
                )
                appState.authorized { auth ->
                    appState.api.uploadCaseAttachmentMetadata(
                        caseId = targetCase.id,
                        mimeType = "application/pdf",
                        metadataNote = note,
                        sha256Hash = sha256,
                        sensitiveUnder18 = false,
                        auth = auth,
                    )
                }
                appState.invalidateCasesCache()
                AppHaptics.success(view)
                currentOnAttached(targetCase.caseCode)
                currentOnDismiss()
            } catch (cancellation: CancellationException) {
                throw cancellation
            } catch (error: Exception) {
                AppHaptics.error(view)
                errorMessage = resolveVaultErrorMessage(error, appState)
            } finally {
                isUploading = false
            }
        }
    }

    fun sendPackToCase(targetCase: CaseItem) {
        if (isUploading || items.isEmpty()) {
            return
        }
        errorMessage = null
        metadataCandidate = null

        if (targetCase.category == CaseCategory.SENSITIVE_MEDIA) {
            metadataCandidate = PdfPackMetadataCandidate.SensitiveMedia(targetCase)
            return
        }

        isUploading = true
        coroutineScope.launch {
            var exportedTempFile: File? = null
            try {
                val compiled = vault.exportPackagePdfFile(
                    items = items,
                    maxBytes = EvidenceVaultStore.MAX_SERVER_UPLOAD_BYTES.toLong(),
                )
                exportedTempFile = compiled.file
                if (compiled.exceedsMaxBytes || compiled.file == null) {
                    metadataCandidate = PdfPackMetadataCandidate.Oversized(
                        caseItem = targetCase,
                        byteCount = compiled.byteCount,
                        sha256 = compiled.sha256,
                    )
                    return@launch
                }

                val summary = buildNonSensitiveSummaryNote()
                appState.authorized { auth ->
                    appState.api.uploadCaseAttachmentMultipart(
                        caseId = targetCase.id,
                        file = compiled.file,
                        filename = compiled.filename,
                        mimeType = "application/pdf",
                        metadataNote = summary,
                        sha256Hash = compiled.sha256,
                        sensitiveUnder18 = false,
                        auth = auth,
                    )
                }
                appState.invalidateCasesCache()
                AppHaptics.success(view)
                currentOnAttached(targetCase.caseCode)
                currentOnDismiss()
            } catch (cancellation: CancellationException) {
                throw cancellation
            } catch (error: Exception) {
                AppHaptics.error(view)
                errorMessage = resolveVaultErrorMessage(error, appState)
            } finally {
                vault.deleteTemporaryFileAsync(exportedTempFile)
                isUploading = false
            }
        }
    }

    LaunchedEffect(Unit) {
        loadCases()
    }

    val isUploadingState = rememberUpdatedState(isUploading)
    val elevatedColors = keBenColors(
        darkTheme = KeBenTheme.isDark,
        highContrast = KeBenTheme.isHighContrast,
        elevated = true,
    )
    val sheetState = rememberModalBottomSheetState(
        skipPartiallyExpanded = true,
        confirmValueChange = { targetValue ->
            targetValue != SheetValue.Hidden || !isUploadingState.value
        },
    )

    ModalBottomSheet(
        onDismissRequest = {
            if (!isUploading) {
                currentOnDismiss()
            }
        },
        modifier = modifier,
        sheetState = sheetState,
        sheetGesturesEnabled = !isUploading,
        containerColor = elevatedColors.surfaceBackground,
        contentColor = elevatedColors.textPrimary,
        tonalElevation = 0.dp,
        dragHandle = {
            BottomSheetDefaults.DragHandle(color = elevatedColors.textTertiary.copy(alpha = 0.4f))
        },
        contentWindowInsets = { WindowInsets.safeDrawing.only(WindowInsetsSides.Top) },
        properties = ModalBottomSheetProperties(
            securePolicy = SecureFlagPolicy.SecureOn,
            shouldDismissOnBackPress = !isUploading,
            shouldDismissOnClickOutside = !isUploading,
        ),
    ) {
        ApplyWindowSecureFlag(enabled = true)

        CompositionLocalProvider(LocalKeBenColors provides elevatedColors) {
            val colors = KeBenTheme.colors
            val typography = KeBenTheme.typography

            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .windowInsetsPadding(
                        WindowInsets.safeDrawing.only(
                            WindowInsetsSides.Horizontal + WindowInsetsSides.Bottom,
                        ),
                    ),
            ) {
                Column(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalAlignment = Alignment.CenterHorizontally,
                ) {
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(horizontal = 8.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        IconButton(
                            onClick = {
                                if (!isUploading) {
                                    currentOnDismiss()
                                }
                            },
                            enabled = !isUploading,
                            modifier = Modifier.size(AppLayout.minTouchTarget),
                        ) {
                            Icon(
                                painter = painterResource(id = R.drawable.ic_keben_close),
                                contentDescription = "Đóng",
                                tint = if (isUploading) colors.textTertiary else colors.textPrimary,
                                modifier = Modifier.size(20.dp),
                            )
                        }

                        Text(
                            text = "Gửi gói PDF vào hồ sơ",
                            style = typography.action,
                            color = colors.textPrimary,
                            textAlign = TextAlign.Center,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier
                                .weight(1f)
                                .semantics { heading() },
                        )

                        Spacer(modifier = Modifier.size(AppLayout.minTouchTarget))
                    }

                    when {
                        isLoading -> {
                            Column(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .padding(vertical = 48.dp),
                                horizontalAlignment = Alignment.CenterHorizontally,
                                verticalArrangement = Arrangement.spacedBy(12.dp),
                            ) {
                                CircularProgressIndicator(
                                    modifier = Modifier.size(24.dp),
                                    color = colors.accentText,
                                    strokeWidth = 2.dp,
                                )
                                Text(
                                    text = "Đang tải danh sách hồ sơ…",
                                    style = typography.detail,
                                    color = colors.textSecondary,
                                )
                            }
                        }

                        openCases.isEmpty() -> {
                            Column(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .verticalScroll(rememberScrollState())
                                    .padding(
                                        horizontal = AppLayout.pageHorizontal,
                                        vertical = 24.dp,
                                    ),
                                horizontalAlignment = Alignment.CenterHorizontally,
                            ) {
                                Column(
                                    modifier = Modifier
                                        .widthIn(max = AppLayout.sheetFormMaxWidth)
                                        .fillMaxWidth(),
                                    horizontalAlignment = Alignment.CenterHorizontally,
                                    verticalArrangement = Arrangement.spacedBy(14.dp),
                                ) {
                                    val activeError = errorMessage
                                    if (activeError != null) {
                                        NoticeBanner(
                                            message = activeError,
                                            tint = colors.statusCritical,
                                            iconRes = R.drawable.ic_keben_warning,
                                        )
                                        SecondaryCapsuleButton(
                                            text = "Thử lại",
                                            onClick = {
                                                coroutineScope.launch { loadCases() }
                                            },
                                            leadingIcon = {
                                                Icon(
                                                    painter = painterResource(id = R.drawable.ic_keben_refresh),
                                                    contentDescription = null,
                                                    modifier = Modifier.size(18.dp),
                                                )
                                            },
                                        )
                                    } else {
                                        Icon(
                                            painter = painterResource(id = R.drawable.ic_keben_pdf),
                                            contentDescription = null,
                                            tint = colors.textSecondary,
                                            modifier = Modifier.size(40.dp),
                                        )
                                        Text(
                                            text = if (closedCount > 0) {
                                                "Bạn chưa có hồ sơ đang mở"
                                            } else {
                                                "Bạn chưa có hồ sơ nào"
                                            },
                                            style = typography.action,
                                            color = colors.textPrimary,
                                            textAlign = TextAlign.Center,
                                        )
                                        Text(
                                            text = if (closedCount > 0) {
                                                "Hồ sơ đã đóng không thể đính kèm thêm tệp. Hãy tạo báo cáo mới rồi gửi gói PDF gồm ${items.size} bằng chứng."
                                            } else {
                                                "Hãy tạo báo cáo mới trước khi gửi gói PDF gồm ${items.size} bằng chứng."
                                            },
                                            style = typography.detail,
                                            color = colors.textSecondary,
                                            textAlign = TextAlign.Center,
                                        )
                                        ProminentCapsuleButton(
                                            text = "Tạo báo cáo mới",
                                            onClick = { currentOnCreateNewReport() },
                                            modifier = Modifier
                                                .fillMaxWidth()
                                                .padding(top = 4.dp),
                                            leadingIcon = {
                                                Icon(
                                                    painter = painterResource(id = R.drawable.ic_keben_plus),
                                                    contentDescription = null,
                                                    modifier = Modifier.size(18.dp),
                                                )
                                            },
                                        )
                                    }
                                }
                            }
                        }

                        else -> {
                            val activeError = errorMessage
                            val candidate = metadataCandidate
                            if (activeError != null || candidate != null) {
                                Column(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .background(colors.surfaceBackground)
                                        .padding(
                                            horizontal = AppLayout.pageHorizontal,
                                            vertical = 10.dp,
                                        ),
                                    horizontalAlignment = Alignment.CenterHorizontally,
                                ) {
                                    Column(
                                        modifier = Modifier
                                            .widthIn(max = AppLayout.sheetFormMaxWidth)
                                            .fillMaxWidth(),
                                        verticalArrangement = Arrangement.spacedBy(10.dp),
                                    ) {
                                        if (activeError != null) {
                                            NoticeBanner(
                                                message = activeError,
                                                tint = colors.statusCritical,
                                                iconRes = R.drawable.ic_keben_warning,
                                                modifier = Modifier.semantics {
                                                    liveRegion = LiveRegionMode.Assertive
                                                },
                                            )
                                        }

                                        if (candidate != null) {
                                            when (candidate) {
                                                is PdfPackMetadataCandidate.SensitiveMedia -> {
                                                    NoticeBanner(
                                                        message = "Hồ sơ ${candidate.caseItem.caseCode} thuộc danh mục nhạy cảm nên không tải tệp PDF; chỉ gửi mô tả tóm tắt và mã băm SHA-256.",
                                                        tint = colors.laneRed,
                                                        iconRes = R.drawable.ic_keben_hand_stop,
                                                        modifier = Modifier.semantics {
                                                            liveRegion = LiveRegionMode.Assertive
                                                        },
                                                    )
                                                    ProminentCapsuleButton(
                                                        text = "Gửi mô tả & mã SHA-256",
                                                        onClick = {
                                                            uploadSensitiveMetadataOnly(candidate.caseItem)
                                                        },
                                                        enabled = !isUploading,
                                                        isDestructive = true,
                                                        modifier = Modifier.fillMaxWidth(),
                                                    )
                                                }
                                                is PdfPackMetadataCandidate.Oversized -> {
                                                    val formattedSize = CaseEvidenceSupport.formattedByteCount(
                                                        candidate.byteCount,
                                                    )
                                                    NoticeBanner(
                                                        message = "Gói PDF ($formattedSize) vượt giới hạn 5 MB. Gửi ghi chú tóm tắt và mã SHA-256 cho hồ sơ ${candidate.caseItem.caseCode}.",
                                                        tint = colors.statusWarning,
                                                        iconRes = R.drawable.ic_keben_warning,
                                                        modifier = Modifier.semantics {
                                                            liveRegion = LiveRegionMode.Assertive
                                                        },
                                                    )
                                                    ProminentCapsuleButton(
                                                        text = "Gửi ghi chú & mã SHA-256",
                                                        onClick = {
                                                            uploadOversizedMetadataOnly(
                                                                targetCase = candidate.caseItem,
                                                                sha256 = candidate.sha256,
                                                            )
                                                        },
                                                        enabled = !isUploading,
                                                        modifier = Modifier.fillMaxWidth(),
                                                    )
                                                }
                                            }
                                        }
                                    }
                                }
                                HorizontalDivider(color = colors.cardStroke)
                            }

                            LazyColumn(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .weight(1f, fill = false),
                                contentPadding = PaddingValues(
                                    start = AppLayout.pageHorizontal,
                                    top = 12.dp,
                                    end = AppLayout.pageHorizontal,
                                    bottom = AppLayout.pageBottom,
                                ),
                                verticalArrangement = Arrangement.spacedBy(12.dp),
                                horizontalAlignment = Alignment.CenterHorizontally,
                            ) {
                                item(
                                    key = "pack-header",
                                    contentType = "section-header",
                                ) {
                                    Text(
                                        text = "Chọn hồ sơ đang mở để gửi gói PDF (${items.size} mục)",
                                        style = typography.detailSemibold,
                                        color = colors.textSecondary,
                                        modifier = Modifier
                                            .widthIn(max = AppLayout.sheetFormMaxWidth)
                                            .fillMaxWidth()
                                            .semantics { heading() },
                                    )
                                }

                                items(
                                    items = openCases,
                                    key = { caseItem -> caseItem.id },
                                    contentType = { "case-target-row" },
                                ) { caseItem ->
                                    VaultCaseTargetRow(
                                        caseItem = caseItem,
                                        sensitiveNote = "Chỉ nhận mô tả & SHA-256 (không tải tệp PDF)",
                                        enabled = !isUploading,
                                        onClick = { sendPackToCase(caseItem) },
                                        modifier = Modifier.widthIn(max = AppLayout.sheetFormMaxWidth),
                                    )
                                }

                                if (closedCount > 0) {
                                    item(
                                        key = "pack-closed-footer",
                                        contentType = "closed-cases-footer",
                                    ) {
                                        Text(
                                            text = "$closedCount hồ sơ đã đóng không thể đính kèm thêm bằng chứng.",
                                            style = typography.caption,
                                            color = colors.textSecondary,
                                            modifier = Modifier
                                                .widthIn(max = AppLayout.sheetFormMaxWidth)
                                                .fillMaxWidth()
                                                .padding(horizontal = 4.dp),
                                        )
                                    }
                                }
                            }
                        }
                    }
                }

                if (isUploading) {
                    Box(
                        modifier = Modifier
                            .matchParentSize()
                            .background(Color.Black.copy(alpha = 0.24f))
                            .pointerInput(Unit) {
                                detectTapGestures {}
                            },
                        contentAlignment = Alignment.Center,
                    ) {
                        AppCard(padding = PaddingValues(20.dp)) {
                            Row(
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(12.dp),
                            ) {
                                CircularProgressIndicator(
                                    modifier = Modifier.size(20.dp),
                                    color = colors.accentText,
                                    strokeWidth = 2.dp,
                                )
                                Text(
                                    text = "Đang tổng hợp và gửi gói PDF…",
                                    style = typography.detailMedium,
                                    color = colors.textPrimary,
                                )
                            }
                        }
                    }
                }
            }
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun VaultEvidencePickerSheet(
    vault: EvidenceVaultStore,
    biometrics: BiometricAuthenticator,
    onPicked: (VaultItem) -> Unit,
    onDismiss: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val context = LocalContext.current
    val view = LocalView.current
    val focusManager = LocalFocusManager.current
    val keyboardController = LocalSoftwareKeyboardController.current
    val lifecycleOwner = LocalLifecycleOwner.current
    val coroutineScope = rememberCoroutineScope()

    val currentOnPicked by rememberUpdatedState(onPicked)
    val currentOnDismiss by rememberUpdatedState(onDismiss)

    val isUnlocked by vault.isUnlocked.collectAsStateWithLifecycle()
    val items by vault.items.collectAsStateWithLifecycle()
    val hasPin by vault.hasPin.collectAsStateWithLifecycle()
    val hasExistingVaultData by vault.hasExistingVaultData.collectAsStateWithLifecycle()
    val pinLockoutRemaining by vault.pinLockoutRemainingSeconds.collectAsStateWithLifecycle()
    val canUseBiometrics by vault.canUseBiometrics.collectAsStateWithLifecycle()

    var pinInput by remember { mutableStateOf("") }
    var showPin by remember { mutableStateOf(false) }
    var unlockError by remember { mutableStateOf<String?>(null) }
    var isUnlockingBiometrics by remember { mutableStateOf(false) }
    var isUnlockingPin by remember { mutableStateOf(false) }
    var pinLockoutTotalSeconds by remember { mutableIntStateOf(0) }
    var shakeTrigger by remember { mutableIntStateOf(0) }
    var showsForgotPinDialog by remember { mutableStateOf(false) }

    fun unlockWithBiometrics() {
        if (isUnlockingBiometrics || isUnlockingPin) {
            return
        }
        val hostActivity = context.findVaultHostFragmentActivity()
        if (hostActivity == null) {
            unlockError = "Không thể mở xác thực sinh trắc học trên thiết bị này."
            return
        }
        isUnlockingBiometrics = true
        unlockError = null
        coroutineScope.launch {
            try {
                var biometricOutcome: BiometricOutcome? = null
                val result = vault.unlockWithBiometrics(
                    activity = hostActivity,
                    biometrics = biometrics,
                    title = "Mở khóa Két bằng chứng",
                    subtitle = "Xác thực sinh trắc học để chọn bằng chứng từ Két.",
                    onOutcome = { outcome -> biometricOutcome = outcome },
                )
                when {
                    result is VaultUnlockResult.Unlocked -> {
                        pinInput = ""
                        showPin = false
                        unlockError = null
                        pinLockoutTotalSeconds = 0
                        AppHaptics.success(view)
                    }
                    result is VaultUnlockResult.CorruptedData -> {
                        AppHaptics.error(view)
                        unlockError = VaultError.CorruptedData.message
                    }
                    biometricOutcome == BiometricOutcome.CANCELLED -> Unit
                    biometricOutcome == BiometricOutcome.UNAVAILABLE -> {
                        vault.refreshBiometricsStateAsync()
                        unlockError = biometrics.lastErrorMessage()
                            ?.takeIf { message -> message.isNotBlank() }
                            ?: "${biometrics.label()} hiện không khả dụng trên thiết bị này."
                    }
                    else -> {
                        AppHaptics.error(view)
                        unlockError = biometrics.lastErrorMessage()
                            ?.takeIf { message -> message.isNotBlank() }
                            ?: "Không thể mở khóa Két bằng ${biometrics.label()}."
                    }
                }
            } catch (cancellation: CancellationException) {
                throw cancellation
            } finally {
                isUnlockingBiometrics = false
            }
        }
    }

    fun unlockWithPin() {
        if (isUnlockingPin || isUnlockingBiometrics) {
            return
        }
        val remainingBefore = vault.pinLockoutRemainingSeconds.value
        if (remainingBefore > 0) {
            if (remainingBefore > pinLockoutTotalSeconds) {
                pinLockoutTotalSeconds = remainingBefore
            }
            unlockError = null
            return
        }
        val candidate = pinInput.trim()
        if (candidate.isEmpty()) {
            return
        }
        focusManager.clearFocus()
        keyboardController?.hide()
        isUnlockingPin = true
        unlockError = null
        pinInput = ""
        showPin = false
        coroutineScope.launch {
            try {
                when (val result = vault.unlockWithPin(candidate)) {
                    VaultUnlockResult.Unlocked -> {
                        unlockError = null
                        pinLockoutTotalSeconds = 0
                        AppHaptics.success(view)
                        if (vault.needsBiometricSlotRewrap.value && vault.canUseBiometrics.value) {
                            context.findVaultHostFragmentActivity()?.let { hostActivity ->
                                vault.rewrapBiometricSlotWithBiometrics(
                                    activity = hostActivity,
                                    biometrics = biometrics,
                                    title = "Cập nhật sinh trắc học",
                                    subtitle = "Xác thực để tiếp tục mở khóa Két bằng sinh trắc học.",
                                )
                            }
                        }
                    }
                    VaultUnlockResult.InvalidPin -> {
                        AppHaptics.error(view)
                        shakeTrigger += 1
                        unlockError = resolveInvalidVaultPinMessage(vault)
                    }
                    is VaultUnlockResult.LockedOut -> {
                        AppHaptics.error(view)
                        if (result.remainingSeconds > pinLockoutTotalSeconds) {
                            pinLockoutTotalSeconds = result.remainingSeconds
                        }
                        unlockError = null
                    }
                    VaultUnlockResult.CorruptedData -> {
                        AppHaptics.error(view)
                        unlockError = VaultError.CorruptedData.message
                    }
                    VaultUnlockResult.Failed -> {
                        AppHaptics.error(view)
                        unlockError = "Không thể mở khóa Két. Vui lòng thử lại."
                    }
                }
            } catch (cancellation: CancellationException) {
                throw cancellation
            } finally {
                isUnlockingPin = false
            }
        }
    }

    LaunchedEffect(vault) {
        vault.hydrateInitialStateIfNeeded()
        vault.refreshExistingVaultDataAsync()
        vault.refreshLockoutState()
    }

    LaunchedEffect(isUnlocked) {
        showsForgotPinDialog = false
        if (!isUnlocked) {
            pinInput = ""
            showPin = false
            vault.refreshLockoutState()
        } else {
            pinLockoutTotalSeconds = 0
            unlockError = null
        }
    }

    LaunchedEffect(pinLockoutRemaining) {
        if (pinLockoutRemaining > pinLockoutTotalSeconds) {
            pinLockoutTotalSeconds = pinLockoutRemaining
        } else if (pinLockoutRemaining == 0) {
            pinLockoutTotalSeconds = 0
        }
    }

    LaunchedEffect(pinLockoutRemaining > 0) {
        if (pinLockoutRemaining <= 0) {
            return@LaunchedEffect
        }
        while (isActive) {
            delay(VAULT_LOCKOUT_POLL_INTERVAL_MS)
            val remaining = vault.pinLockoutRemainingSeconds.value
            if (remaining <= 0) {
                break
            }
        }
    }

    DisposableEffect(lifecycleOwner) {
        val observer = LifecycleEventObserver { _, event ->
            when (event) {
                Lifecycle.Event.ON_RESUME -> {
                    vault.refreshLockoutState()
                }
                Lifecycle.Event.ON_PAUSE,
                Lifecycle.Event.ON_STOP -> {
                    pinInput = ""
                    showPin = false
                    focusManager.clearFocus(force = true)
                }
                else -> Unit
            }
        }
        lifecycleOwner.lifecycle.addObserver(observer)
        onDispose {
            lifecycleOwner.lifecycle.removeObserver(observer)
        }
    }

    val elevatedColors = keBenColors(
        darkTheme = KeBenTheme.isDark,
        highContrast = KeBenTheme.isHighContrast,
        elevated = true,
    )
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)

    ModalBottomSheet(
        onDismissRequest = { currentOnDismiss() },
        modifier = modifier,
        sheetState = sheetState,
        containerColor = elevatedColors.surfaceBackground,
        contentColor = elevatedColors.textPrimary,
        tonalElevation = 0.dp,
        dragHandle = {
            BottomSheetDefaults.DragHandle(color = elevatedColors.textTertiary.copy(alpha = 0.4f))
        },
        contentWindowInsets = { WindowInsets.safeDrawing.only(WindowInsetsSides.Top) },
        properties = ModalBottomSheetProperties(
            securePolicy = SecureFlagPolicy.SecureOn,
            shouldDismissOnBackPress = true,
            shouldDismissOnClickOutside = true,
        ),
    ) {
        ApplyWindowSecureFlag(enabled = true)

        CompositionLocalProvider(LocalKeBenColors provides elevatedColors) {
            val colors = KeBenTheme.colors
            val typography = KeBenTheme.typography

            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .windowInsetsPadding(
                        WindowInsets.safeDrawing.only(
                            WindowInsetsSides.Horizontal + WindowInsetsSides.Bottom,
                        ),
                    ),
                horizontalAlignment = Alignment.CenterHorizontally,
            ) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(horizontal = 8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    IconButton(
                        onClick = { currentOnDismiss() },
                        modifier = Modifier.size(AppLayout.minTouchTarget),
                    ) {
                        Icon(
                            painter = painterResource(id = R.drawable.ic_keben_close),
                            contentDescription = "Đóng",
                            tint = colors.textPrimary,
                            modifier = Modifier.size(20.dp),
                        )
                    }

                    Text(
                        text = "Chọn từ Két bằng chứng",
                        style = typography.action,
                        color = colors.textPrimary,
                        textAlign = TextAlign.Center,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier
                            .weight(1f)
                            .semantics { heading() },
                    )

                    Spacer(modifier = Modifier.size(AppLayout.minTouchTarget))
                }

                when {
                    !isUnlocked -> {
                        Column(
                            modifier = Modifier
                                .fillMaxWidth()
                                .verticalScroll(rememberScrollState())
                                .pointerInput(Unit) {
                                    detectTapGestures {
                                        focusManager.clearFocus()
                                        keyboardController?.hide()
                                    }
                                }
                                .padding(20.dp),
                            horizontalAlignment = Alignment.CenterHorizontally,
                        ) {
                            Column(
                                modifier = Modifier
                                    .widthIn(max = 460.dp)
                                    .fillMaxWidth(),
                                horizontalAlignment = Alignment.CenterHorizontally,
                                verticalArrangement = Arrangement.spacedBy(14.dp),
                            ) {
                                ShieldPose(
                                    pose = ShieldPoseKind.PRIVACY,
                                    size = 64.dp,
                                    modifier = Modifier.padding(top = 8.dp),
                                )

                                Text(
                                    text = "Mở khóa Két để chọn bằng chứng",
                                    style = typography.action,
                                    color = colors.textPrimary,
                                    textAlign = TextAlign.Center,
                                )

                                if (canUseBiometrics) {
                                    ProminentCapsuleButton(
                                        text = "Mở khóa bằng ${biometrics.label()}",
                                        onClick = { unlockWithBiometrics() },
                                        enabled = !isUnlockingBiometrics && !isUnlockingPin,
                                        loading = isUnlockingBiometrics,
                                        modifier = Modifier.fillMaxWidth(),
                                        leadingIcon = {
                                            Icon(
                                                painter = painterResource(
                                                    id = R.drawable.ic_keben_fingerprint,
                                                ),
                                                contentDescription = null,
                                                modifier = Modifier.size(18.dp),
                                            )
                                        },
                                    )
                                }

                                if (hasPin) {
                                    val isPinLockedOut = pinLockoutRemaining > 0
                                    VaultPinInputField(
                                        value = pinInput,
                                        onValueChange = { rawValue ->
                                            val cleaned = filterVaultPinDigits(rawValue)
                                            if (cleaned != pinInput) {
                                                pinInput = cleaned
                                            }
                                            if (cleaned.isNotEmpty()) {
                                                unlockError = null
                                            }
                                        },
                                        placeholder = "Nhập mã PIN Két",
                                        isVisible = showPin,
                                        onToggleVisibility = { showPin = !showPin },
                                        visibilityLabel = if (showPin) "Ẩn mã PIN" else "Hiện mã PIN",
                                        enabled = !isUnlockingPin && !isUnlockingBiometrics && !isPinLockedOut,
                                        isError = unlockError != null,
                                        imeAction = ImeAction.Done,
                                        onDone = { unlockWithPin() },
                                        modifier = Modifier.horizontalShake(shakeTrigger),
                                    )

                                    SecondaryCapsuleButton(
                                        text = if (isUnlockingPin) {
                                            "Đang kiểm tra…"
                                        } else {
                                            "Mở khóa bằng mã PIN"
                                        },
                                        onClick = { unlockWithPin() },
                                        enabled = !isUnlockingPin &&
                                            !isUnlockingBiometrics &&
                                            !isPinLockedOut &&
                                            pinInput.trim().isNotEmpty(),
                                        modifier = Modifier.fillMaxWidth(),
                                    )

                                    TextButton(
                                        onClick = {
                                            focusManager.clearFocus()
                                            keyboardController?.hide()
                                            showsForgotPinDialog = true
                                        },
                                        modifier = Modifier.defaultMinSize(
                                            minHeight = AppLayout.minTouchTarget,
                                        ),
                                    ) {
                                        Text(
                                            text = "Quên mã PIN?",
                                            style = typography.detailMedium,
                                            color = colors.textSecondary,
                                        )
                                    }
                                }

                                if (!hasPin && !canUseBiometrics) {
                                    if (hasExistingVaultData) {
                                        VaultBiometricsRequiredRecoverySection(
                                            onOpenSettings = { openAndroidSecuritySettings(context) },
                                        )
                                    } else {
                                        VaultPinSetupForm(
                                            vault = vault,
                                            onErrorChange = { message -> unlockError = message },
                                        )
                                    }
                                }

                                if (pinLockoutRemaining > 0) {
                                    RateLimitCountdownBanner(
                                        message = "Nhập sai PIN quá nhiều lần",
                                        remainingSeconds = pinLockoutRemaining,
                                        totalSeconds = pinLockoutTotalSeconds.coerceAtLeast(
                                            pinLockoutRemaining,
                                        ),
                                    )
                                } else {
                                    val activeError = unlockError
                                    if (activeError != null) {
                                        NoticeBanner(
                                            message = activeError,
                                            tint = colors.statusCritical,
                                            iconRes = R.drawable.ic_keben_warning,
                                            modifier = Modifier.semantics {
                                                liveRegion = LiveRegionMode.Assertive
                                            },
                                        )
                                    }
                                }
                            }
                        }
                    }

                    items.isEmpty() -> {
                        Column(
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(horizontal = AppLayout.pageHorizontal, vertical = 40.dp),
                            horizontalAlignment = Alignment.CenterHorizontally,
                            verticalArrangement = Arrangement.spacedBy(10.dp),
                        ) {
                            Icon(
                                painter = painterResource(id = R.drawable.ic_keben_photo),
                                contentDescription = null,
                                tint = colors.textSecondary,
                                modifier = Modifier.size(36.dp),
                            )
                            Text(
                                text = "Két chưa có bằng chứng",
                                style = typography.action,
                                color = colors.textPrimary,
                                textAlign = TextAlign.Center,
                            )
                            Text(
                                text = "Bạn có thể lưu ảnh hoặc video vào tab Két trước, hoặc chọn tệp từ thư viện máy.",
                                style = typography.detail,
                                color = colors.textSecondary,
                                textAlign = TextAlign.Center,
                                modifier = Modifier.widthIn(max = 360.dp),
                            )
                        }
                    }

                    else -> {
                        LazyColumn(
                            modifier = Modifier
                                .fillMaxWidth()
                                .weight(1f, fill = false),
                            contentPadding = PaddingValues(
                                start = AppLayout.pageHorizontal,
                                top = 12.dp,
                                end = AppLayout.pageHorizontal,
                                bottom = AppLayout.pageBottom,
                            ),
                            verticalArrangement = Arrangement.spacedBy(10.dp),
                            horizontalAlignment = Alignment.CenterHorizontally,
                        ) {
                            items(
                                items = items,
                                key = { vaultItem -> vaultItem.id },
                                contentType = { "vault-picker-row" },
                            ) { vaultItem ->
                                VaultPickerRow(
                                    item = vaultItem,
                                    vault = vault,
                                    onClick = {
                                        currentOnPicked(vaultItem)
                                        currentOnDismiss()
                                    },
                                    modifier = Modifier.widthIn(max = AppLayout.sheetFormMaxWidth),
                                )
                            }
                        }
                    }
                }
            }

            if (showsForgotPinDialog) {
                VaultForgotPinDialog(
                    canUseBiometrics = canUseBiometrics,
                    biometricLabel = biometrics.label(),
                    onOpenSettings = { openAndroidSecuritySettings(context) },
                    onDismiss = { showsForgotPinDialog = false },
                )
            }
        }
    }
}

@Composable
private fun VaultPickerRow(
    item: VaultItem,
    vault: EvidenceVaultStore,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    var blurredThumbnail by remember(item.id) { mutableStateOf<ImageBitmap?>(null) }

    LaunchedEffect(item.id) {
        val cached = vault.cachedBlurredThumbnailBitmap(item.id, VAULT_PICKER_BLUR_DIMENSION)
        if (cached != null) {
            blurredThumbnail = cached.asImageBitmap()
            return@LaunchedEffect
        }
        val loaded = try {
            vault.loadBlurredThumbnailBitmap(item, VAULT_PICKER_BLUR_DIMENSION)
        } catch (cancellation: CancellationException) {
            throw cancellation
        } catch (_: Exception) {
            null
        }
        if (loaded != null) {
            blurredThumbnail = loaded.asImageBitmap()
        }
    }

    val title = item.platform.ifEmpty { item.filename }
    val formattedDate = remember(item.createdAtIso) {
        VaultFormatters.displayDate(item.createdAtIso)
    }

    AppCard(
        modifier = modifier.fillMaxWidth(),
        padding = PaddingValues(12.dp),
        onClick = onClick,
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .defaultMinSize(minHeight = AppLayout.minTouchTarget),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Box(
                modifier = Modifier
                    .size(56.dp)
                    .clip(RoundedCornerShape(10.dp)),
            ) {
                ProtectedEvidenceImage(
                    blurredBitmap = blurredThumbnail,
                    clearBitmap = null,
                    isRevealed = false,
                    onToggleReveal = {},
                    showToggleButton = false,
                    isVideo = item.isVideo && blurredThumbnail == null,
                    fillWhenRevealed = true,
                    showCenterBlurIndicator = true,
                    compactBlurIndicator = true,
                    showBottomRevealPill = false,
                    modifier = Modifier.fillMaxSize(),
                )
            }

            Column(
                modifier = Modifier.weight(1f),
                verticalArrangement = Arrangement.spacedBy(3.dp),
            ) {
                Text(
                    text = title,
                    style = typography.bodySemibold,
                    color = colors.textPrimary,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                Text(
                    text = formattedDate,
                    style = typography.caption.copy(fontFeatureSettings = "tnum"),
                    color = colors.textSecondary,
                    maxLines = 1,
                )
                if (item.occurredNote.isNotEmpty()) {
                    Text(
                        text = item.occurredNote,
                        style = typography.caption,
                        color = colors.textSecondary,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }

            Icon(
                painter = painterResource(id = R.drawable.ic_keben_chevron_right),
                contentDescription = null,
                tint = colors.textTertiary,
                modifier = Modifier.size(18.dp),
            )
        }
    }
}

private suspend fun stageVaultPickedUri(
    context: Context,
    uri: Uri,
    sensitiveUnder18: Boolean,
): StagedVaultPickedMedia {
    val metadata = withContext(Dispatchers.IO) {
        queryPickedUriMetadata(context, uri)
    }
    currentCoroutineContext().ensureActive()

    if (sensitiveUnder18) {
        val streamed = withContext(Dispatchers.IO) {
            streamPickedUriDigest(
                context = context,
                uri = uri,
                metadata = metadata,
                maxBufferBytes = 0,
                maxLimitBytes = EvidenceVaultStore.MAX_LOCAL_VAULT_BYTES,
                enforceLocalLimit = false,
                streamVideosWithoutBuffering = true,
            )
        }
        currentCoroutineContext().ensureActive()
        val resolvedMime = resolvePickedMime(
            declaredMime = metadata.declaredMime,
            extension = metadata.extension,
            sniffedMime = streamed.sniffedMime,
            isSensitive = true,
        )
        val isVideo = resolvedMime.startsWith("video/")
        return StagedVaultPickedMedia(
            bytes = null,
            sourceUri = null,
            posterJpegBytes = null,
            sha256Hex = streamed.sha256Hex,
            byteCount = streamed.byteCount,
            mimeType = resolvedMime,
            filename = defaultPickedFilename(resolvedMime),
            isVideo = isVideo,
            clearPreview = null,
            blurredPreview = null,
            exceedsServerLimit = false,
        )
    }

    val streamed = withContext(Dispatchers.IO) {
        streamPickedUriDigest(
            context = context,
            uri = uri,
            metadata = metadata,
            maxBufferBytes = 0,
            maxLimitBytes = EvidenceVaultStore.MAX_LOCAL_VAULT_BYTES,
            enforceLocalLimit = true,
            streamVideosWithoutBuffering = true,
        )
    }
    currentCoroutineContext().ensureActive()

    val resolvedMime = resolvePickedMime(
        declaredMime = metadata.declaredMime,
        extension = metadata.extension,
        sniffedMime = streamed.sniffedMime,
        isSensitive = false,
    )
    val isVideo = resolvedMime.startsWith("video/")

    if (isVideo) {
        streamed.capturedBytes?.let { unused -> Arrays.fill(unused, 0.toByte()) }
        val posterBitmap = withContext(Dispatchers.IO) {
            MediaBitmapSupport.extractVideoPosterBitmap(
                context = context,
                uri = uri,
                maxDimension = EvidenceVaultStore.PERSISTED_VIDEO_POSTER_DIMENSION,
            )
        }
        var blurredBitmap: Bitmap? = null
        val posterJpegBytes: ByteArray?
        try {
            currentCoroutineContext().ensureActive()
            posterJpegBytes = if (posterBitmap != null) {
                withContext(Dispatchers.Default) {
                    MediaBitmapSupport.compressBitmapToJpeg(posterBitmap, 82)
                }
            } else {
                null
            }
            blurredBitmap = if (posterBitmap != null) {
                withContext(Dispatchers.Default) {
                    createBlurredPreviewBitmap(posterBitmap)
                }
            } else {
                null
            }
            currentCoroutineContext().ensureActive()
        } catch (error: Throwable) {
            blurredBitmap?.recycle()
            posterBitmap?.recycle()
            throw error
        }
        return StagedVaultPickedMedia(
            bytes = null,
            sourceUri = uri,
            posterJpegBytes = posterJpegBytes,
            sha256Hex = streamed.sha256Hex,
            byteCount = streamed.byteCount,
            mimeType = resolvedMime,
            filename = defaultPickedFilename(resolvedMime),
            isVideo = true,
            clearPreview = posterBitmap?.asImageBitmap(),
            blurredPreview = blurredBitmap?.asImageBitmap(),
            exceedsServerLimit = streamed.byteCount > EvidenceVaultStore.MAX_SERVER_UPLOAD_BYTES.toLong(),
        )
    }

    return prepareVaultImageFromUri(
        context = context,
        uri = uri,
        rawSha256 = streamed.sha256Hex,
        rawByteCount = streamed.byteCount,
        suggestedMime = resolvedMime,
    )
}

private suspend fun prepareVaultImageFromUri(
    context: Context,
    uri: Uri,
    rawSha256: String,
    rawByteCount: Long,
    suggestedMime: String,
): StagedVaultPickedMedia {
    val decodedPreview = withContext(Dispatchers.IO) {
        MediaBitmapSupport.decodeScaledBitmap(
            context = context,
            uri = uri,
            maxDimension = VAULT_DRAFT_PREVIEW_DIMENSION,
        )
    }
    currentCoroutineContext().ensureActive()

    if (decodedPreview == null) {
        throw IllegalArgumentException("Tệp đã chọn không phải là ảnh hợp lệ.")
    }

    val clearBitmap = decodedPreview.bitmap
    var blurredBitmap: Bitmap? = null
    val detectedMime: String
    val thumbnailJpeg: ByteArray?
    var transcodedBitmap: Bitmap? = null
    try {
        currentCoroutineContext().ensureActive()
        val resolvedDecodedMime = decodedPreview.mimeType
        detectedMime = when {
            resolvedDecodedMime != null && resolvedDecodedMime.startsWith("image/") -> resolvedDecodedMime
            suggestedMime.startsWith("image/") -> suggestedMime
            else -> "image/jpeg"
        }
        blurredBitmap = withContext(Dispatchers.Default) {
            createBlurredPreviewBitmap(clearBitmap)
        }
        currentCoroutineContext().ensureActive()
        if (detectedMime in EvidenceVaultStore.ALLOWED_ORIGINAL_IMAGE_MIME_TYPES) {
            thumbnailJpeg = withContext(Dispatchers.Default) {
                val scaledThumb = MediaBitmapSupport.scaleBitmapDownIfNeeded(
                    clearBitmap,
                    EvidenceVaultStore.PERSISTED_THUMBNAIL_DIMENSION,
                )
                try {
                    MediaBitmapSupport.compressBitmapToJpeg(scaledThumb, 78)
                } finally {
                    if (scaledThumb !== clearBitmap) {
                        scaledThumb.recycle()
                    }
                }
            }
            return StagedVaultPickedMedia(
                bytes = null,
                sourceUri = uri,
                posterJpegBytes = thumbnailJpeg,
                sha256Hex = rawSha256,
                byteCount = rawByteCount,
                mimeType = detectedMime,
                filename = defaultPickedFilename(detectedMime),
                isVideo = false,
                clearPreview = clearBitmap.asImageBitmap(),
                blurredPreview = blurredBitmap?.asImageBitmap(),
                exceedsServerLimit = rawByteCount > EvidenceVaultStore.MAX_SERVER_UPLOAD_BYTES.toLong(),
            )
        }
        transcodedBitmap = withContext(Dispatchers.IO) {
            MediaBitmapSupport.decodeScaledBitmap(
                context = context,
                uri = uri,
                maxDimension = MediaBitmapSupport.DEFAULT_MAX_TRANSCODE_DIMENSION,
            )?.bitmap
        }
        currentCoroutineContext().ensureActive()
        if (transcodedBitmap == null) {
            throw IllegalArgumentException("Tệp đã chọn không phải là ảnh hợp lệ.")
        }
    } catch (error: Throwable) {
        transcodedBitmap?.recycle()
        blurredBitmap?.recycle()
        clearBitmap.recycle()
        throw error
    }

    val transcoded = withContext(Dispatchers.Default) {
        val activeContext = currentCoroutineContext()
        MediaBitmapSupport.transcodeBitmapToJpegProgressive(
            initialBitmap = transcodedBitmap,
            preferredMaxBytes = EvidenceVaultStore.MAX_LOCAL_VAULT_BYTES,
            hardMaxBytes = EvidenceVaultStore.MAX_LOCAL_VAULT_BYTES,
            dimensions = MediaBitmapSupport.DEFAULT_TRANSCODE_DIMENSIONS,
            qualities = MediaBitmapSupport.VAULT_TRANSCODE_QUALITIES,
            checkCancellation = { activeContext.ensureActive() },
        ).jpegBytes
    }
    if (transcoded == null) {
        clearBitmap.recycle()
        blurredBitmap?.recycle()
        throw IllegalArgumentException("Tệp đã chọn không phải là ảnh hợp lệ.")
    }
    if (transcoded.size > EvidenceVaultStore.MAX_LOCAL_VAULT_BYTES) {
        Arrays.fill(transcoded, 0.toByte())
        clearBitmap.recycle()
        blurredBitmap?.recycle()
        throw VaultError.FileTooLarge
    }
    val finalSha256 = withContext(Dispatchers.Default) {
        AesGcmCrypto.sha256Hex(transcoded)
    }

    return StagedVaultPickedMedia(
        bytes = transcoded,
        sourceUri = null,
        posterJpegBytes = null,
        sha256Hex = finalSha256,
        byteCount = transcoded.size.toLong(),
        mimeType = "image/jpeg",
        filename = defaultPickedFilename("image/jpeg"),
        isVideo = false,
        clearPreview = clearBitmap.asImageBitmap(),
        blurredPreview = blurredBitmap?.asImageBitmap(),
        exceedsServerLimit = transcoded.size > EvidenceVaultStore.MAX_SERVER_UPLOAD_BYTES,
    )
}

private fun queryPickedUriMetadata(context: Context, uri: Uri): PickedUriMetadata {
    val resolver = context.contentResolver
    val declaredMime = runCatching {
        resolver.getType(uri)?.substringBefore(';')?.trim()?.lowercase(Locale.ROOT)
    }.getOrNull()?.takeIf { mime -> mime.isNotEmpty() }

    var displayName: String? = null
    runCatching {
        resolver.query(
            uri,
            arrayOf(OpenableColumns.DISPLAY_NAME),
            null,
            null,
            null,
        )?.use { cursor ->
            if (cursor.moveToFirst()) {
                val index = cursor.getColumnIndex(OpenableColumns.DISPLAY_NAME)
                if (index >= 0) {
                    displayName = cursor.getString(index)
                }
            }
        }
    }

    val rawName = displayName?.takeIf { text -> text.isNotBlank() } ?: uri.lastPathSegment.orEmpty()
    val extension = rawName.substringAfterLast('.', "")
        .trim()
        .lowercase(Locale.ROOT)
        .takeIf { ext -> ext.length in 1..10 && ext != rawName.lowercase(Locale.ROOT) }
        .orEmpty()

    return PickedUriMetadata(
        declaredMime = declaredMime,
        extension = extension,
    )
}

internal suspend fun streamPickedStreamDigest(
    stream: java.io.InputStream,
    declaredMime: String?,
    extension: String,
    maxBufferBytes: Int,
    maxLimitBytes: Int,
    enforceLocalLimit: Boolean,
    streamVideosWithoutBuffering: Boolean,
): PickedStreamResult {
    val digest = MessageDigest.getInstance("SHA-256")
    val chunkBuffer = ByteArray(AesGcmCrypto.STREAM_BUFFER_SIZE_BYTES)
    val headerBuffer = ByteArray(MediaBitmapSupport.HEADER_SNIFF_BYTES)
    var headerFilled = 0
    var totalBytes = 0L
    var output: ByteArrayOutputStream? = null
    var bufferingDecided = maxBufferBytes <= 0
    val cleanDeclared = declaredMime?.substringBefore(';')?.trim()?.lowercase(Locale.ROOT)
        ?.takeIf { mime -> mime.isNotEmpty() }
    val preDetectedVideo = streamVideosWithoutBuffering &&
        cleanDeclared != null &&
        cleanDeclared != "application/octet-stream" &&
        cleanDeclared.startsWith("video/")
    if (preDetectedVideo) {
        bufferingDecided = true
    }

    try {
        while (true) {
            currentCoroutineContext().ensureActive()
            val bytesRead = stream.read(chunkBuffer)
            if (bytesRead < 0) {
                break
            }
            if (bytesRead == 0) {
                continue
            }
            totalBytes += bytesRead.toLong()
            if (enforceLocalLimit && totalBytes > maxLimitBytes.toLong()) {
                throw VaultError.FileTooLarge
            }
            digest.update(chunkBuffer, 0, bytesRead)
            val previousHeaderFilled = headerFilled
            if (headerFilled < MediaBitmapSupport.HEADER_SNIFF_BYTES) {
                val toCopy = minOf(MediaBitmapSupport.HEADER_SNIFF_BYTES - headerFilled, bytesRead)
                System.arraycopy(chunkBuffer, 0, headerBuffer, headerFilled, toCopy)
                headerFilled += toCopy
            }
            if (!bufferingDecided && headerFilled >= MediaBitmapSupport.HEADER_SNIFF_BYTES) {
                val sniffed = MediaBitmapSupport.detectMimeFromMagicBytes(headerBuffer, headerFilled)
                val detectedMime = resolvePickedMime(
                    declaredMime = declaredMime,
                    extension = extension,
                    sniffedMime = sniffed,
                    isSensitive = false,
                )
                bufferingDecided = true
                if (!streamVideosWithoutBuffering || !detectedMime.startsWith("video/")) {
                    output = ByteArrayOutputStream().apply {
                        if (previousHeaderFilled > 0) {
                            write(headerBuffer, 0, previousHeaderFilled)
                        }
                        write(chunkBuffer, 0, bytesRead)
                    }
                }
            } else if (output != null) {
                output.write(chunkBuffer, 0, bytesRead)
            }
        }
        if (totalBytes <= 0L) {
            throw IllegalArgumentException("Không thể đọc tệp ảnh hoặc video đã chọn.")
        }
        val sniffedMime = MediaBitmapSupport.detectMimeFromMagicBytes(headerBuffer, headerFilled)
        val capturedBytes = if (output != null) {
            output.toByteArray()
        } else if (!bufferingDecided && maxBufferBytes > 0 && headerFilled > 0) {
            val detectedMime = resolvePickedMime(
                declaredMime = declaredMime,
                extension = extension,
                sniffedMime = sniffedMime,
                isSensitive = false,
            )
            if (streamVideosWithoutBuffering && detectedMime.startsWith("video/")) {
                null
            } else {
                headerBuffer.copyOf(headerFilled)
            }
        } else {
            null
        }
        return PickedStreamResult(
            sha256Hex = MediaBitmapSupport.bytesToHex(digest.digest()),
            byteCount = totalBytes,
            sniffedMime = sniffedMime,
            capturedBytes = capturedBytes,
        )
    } finally {
        Arrays.fill(chunkBuffer, 0.toByte())
        Arrays.fill(headerBuffer, 0.toByte())
    }
}

private suspend fun streamPickedUriDigest(
    context: Context,
    uri: Uri,
    metadata: PickedUriMetadata,
    maxBufferBytes: Int,
    maxLimitBytes: Int,
    enforceLocalLimit: Boolean,
    streamVideosWithoutBuffering: Boolean,
): PickedStreamResult {
    val inputStream = try {
        context.contentResolver.openInputStream(uri)
    } catch (cancellation: CancellationException) {
        throw cancellation
    } catch (_: Throwable) {
        null
    } ?: throw IllegalArgumentException("Không thể đọc tệp ảnh hoặc video đã chọn.")

    return inputStream.use { stream ->
        streamPickedStreamDigest(
            stream = stream,
            declaredMime = metadata.declaredMime,
            extension = metadata.extension,
            maxBufferBytes = maxBufferBytes,
            maxLimitBytes = maxLimitBytes,
            enforceLocalLimit = enforceLocalLimit,
            streamVideosWithoutBuffering = streamVideosWithoutBuffering,
        )
    }
}

internal fun resolvePickedMime(
    declaredMime: String?,
    extension: String,
    sniffedMime: String?,
    isSensitive: Boolean,
): String {
    val cleanDeclared = declaredMime?.substringBefore(';')?.trim()?.lowercase(Locale.ROOT)
        ?.takeIf { mime -> mime.isNotEmpty() }
    val extensionMime = extensionToPickedMime(extension)
    val candidate = when {
        cleanDeclared != null && cleanDeclared != "application/octet-stream" -> cleanDeclared
        sniffedMime != null -> sniffedMime
        extensionMime != null -> extensionMime
        else -> null
    }

    if (candidate != null && candidate.startsWith("video/")) {
        return when (candidate) {
            "video/mp4",
            "video/quicktime",
            "video/x-m4v",
            "video/webm",
            "video/3gpp",
            "video/x-matroska" -> candidate
            else -> videoMimeForExtension(extension)
        }
    }
    if (candidate != null && candidate in EvidenceVaultStore.ALLOWED_ORIGINAL_IMAGE_MIME_TYPES) {
        return candidate
    }
    if (candidate != null && candidate.startsWith("image/")) {
        return candidate
    }
    if (extension in EvidenceVaultStore.ALLOWED_VIDEO_EXTENSIONS) {
        return videoMimeForExtension(extension)
    }
    if (isSensitive) {
        return "application/octet-stream"
    }
    return candidate ?: "image/jpeg"
}

private fun videoMimeForExtension(extension: String): String {
    return when (extension.lowercase(Locale.ROOT)) {
        "mov" -> "video/quicktime"
        "m4v" -> "video/x-m4v"
        "webm" -> "video/webm"
        "3gp" -> "video/3gpp"
        "mkv" -> "video/x-matroska"
        else -> "video/mp4"
    }
}

private fun extensionToPickedMime(extension: String): String? {
    if (extension.isEmpty()) {
        return null
    }
    return when (extension) {
        "jpg", "jpeg" -> "image/jpeg"
        "png" -> "image/png"
        "webp" -> "image/webp"
        "gif" -> "image/gif"
        "heic" -> "image/heic"
        "heif" -> "image/heif"
        "mp4" -> "video/mp4"
        "mov" -> "video/quicktime"
        "m4v" -> "video/x-m4v"
        "webm" -> "video/webm"
        "3gp" -> "video/3gpp"
        "mkv" -> "video/x-matroska"
        else -> runCatching {
            MimeTypeMap.getSingleton().getMimeTypeFromExtension(extension)
        }.getOrNull()?.substringBefore(';')?.trim()?.lowercase(Locale.ROOT)
    }
}

private fun defaultPickedFilename(mimeType: String): String {
    val normalized = mimeType.substringBefore(';').trim().lowercase(Locale.ROOT)
    val extension = when (normalized) {
        "image/png" -> "png"
        "image/heic", "image/heif" -> "heic"
        "image/gif" -> "gif"
        "image/webp" -> "webp"
        "video/mp4" -> "mp4"
        "video/quicktime" -> "mov"
        "video/x-m4v" -> "m4v"
        "video/webm" -> "webm"
        "video/3gpp" -> "3gp"
        "video/x-matroska" -> "mkv"
        "application/octet-stream" -> "bin"
        else -> if (normalized.startsWith("video/")) "mp4" else "jpg"
    }
    return "bang-chung.$extension"
}

private fun createBlurredPreviewBitmap(source: Bitmap): Bitmap? {
    return MediaBitmapSupport.createBlurredBitmap(
        source = source,
        maxDimension = EvidenceVaultStore.BLURRED_THUMBNAIL_DIMENSION,
        blurRadius = EvidenceVaultStore.BLURRED_THUMBNAIL_RADIUS,
    )
}
