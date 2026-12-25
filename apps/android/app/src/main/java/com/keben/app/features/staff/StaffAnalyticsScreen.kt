package com.keben.app.features.staff

import android.app.Activity
import android.content.ActivityNotFoundException
import android.content.ClipData
import android.content.Context
import android.content.Intent
import android.graphics.Canvas as AndroidCanvas
import android.graphics.Color as AndroidColor
import android.graphics.Paint
import android.graphics.RectF
import android.graphics.Typeface
import android.graphics.pdf.PdfDocument
import android.text.Layout
import android.text.StaticLayout
import android.text.TextPaint
import androidx.core.graphics.withTranslation
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.EnterTransition
import androidx.compose.animation.ExitTransition
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.expandVertically
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.shrinkVertically
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.material3.pulltorefresh.PullToRefreshDefaults
import androidx.compose.material3.pulltorefresh.rememberPullToRefreshState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawWithCache
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.PathEffect
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.CustomAccessibilityAction
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.customActions
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.hideFromAccessibility
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.core.content.FileProvider
import androidx.core.content.res.ResourcesCompat
import com.keben.app.R
import com.keben.app.app.AppState
import com.keben.app.core.design.AppCard
import com.keben.app.core.design.AppHaptics
import com.keben.app.core.design.AppLayout
import com.keben.app.core.design.AppMotion
import com.keben.app.core.design.IconBadge
import com.keben.app.core.design.KeBenColors
import com.keben.app.core.design.KeBenTheme
import com.keben.app.core.design.LabeledValue
import com.keben.app.core.design.LocalReduceMotion
import com.keben.app.core.design.NoticeBanner
import com.keben.app.core.design.RunningShield
import com.keben.app.core.design.SecondaryCapsuleButton
import com.keben.app.core.design.StableList
import com.keben.app.core.design.StatusToastData
import com.keben.app.core.design.StatusToastHost
import com.keben.app.core.design.StatusToastTone
import com.keben.app.core.models.AuthSession
import com.keben.app.core.models.CaseTextFormat
import com.keben.app.core.models.DailyMoodStat
import com.keben.app.core.models.HeatmapBucket
import com.keben.app.core.models.OccurredAtFormatter
import com.keben.app.core.models.School
import com.keben.app.core.models.SchoolHeatmap
import com.keben.app.core.models.SchoolMoodSummary
import com.keben.app.core.models.StaffPortalHelpers
import com.keben.app.core.networking.ApiError
import java.io.File
import java.io.FileOutputStream
import java.io.IOException
import java.time.Instant
import java.time.LocalDate
import java.time.format.DateTimeFormatter
import java.time.format.DateTimeParseException
import java.util.Locale
import java.util.UUID
import kotlin.math.abs
import kotlin.math.floor
import kotlin.math.max
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.async
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

private val ANALYTICS_PERIOD_DAYS = listOf(7, 14, 30, 90)
private const val ANALYTICS_DEFAULT_DAYS = 30
private const val ANALYTICS_COLLAPSED_DAILY_LIMIT = 14
private const val ANALYTICS_ONE_DAY_MILLIS = 86_400_000L
private const val ANALYTICS_WIDE_BREAKPOINT_DP = 760
private const val ANALYTICS_COMPACT_KPI_BREAKPOINT_DP = 380
private const val ANALYTICS_COMPACT_FONT_SCALE = 1.25f
private const val ANALYTICS_ACCESSIBILITY_FONT_SCALE = 1.5f
private const val ANALYTICS_EXPORT_DIRECTORY = "staff_exports"
private const val ANALYTICS_EXPORT_MAX_AGE_MS = 6L * 60L * 60L * 1000L
private const val ANALYTICS_PDF_PAGE_WIDTH = 595
private const val ANALYTICS_PDF_PAGE_HEIGHT = 842
private const val ANALYTICS_PDF_MARGIN = 40f
private const val ANALYTICS_PDF_CONTENT_WIDTH = 515
private const val ANALYTICS_PDF_BOTTOM_LIMIT = 802f
private const val ANALYTICS_MAX_WIDTH_DP = 960

private val analyticsShortDateFormatter: DateTimeFormatter =
    DateTimeFormatter.ofPattern("dd/MM/yyyy", Locale.ROOT)
private val analyticsShortMonthDayFormatter: DateTimeFormatter =
    DateTimeFormatter.ofPattern("dd/MM", Locale.ROOT)
private val analyticsExportTimestampFormatter: DateTimeFormatter =
    DateTimeFormatter.ofPattern("dd/MM/yyyy HH:mm", Locale.ROOT)
        .withZone(OccurredAtFormatter.vietnamZone)

@Immutable
private data class ComputedMoodDay(
    val stat: DailyMoodStat,
    val formattedDate: String,
    val shortDateLabel: String,
    val dateEpochMillis: Long?,
    val fillFraction: Float,
)

@Immutable
private data class MoodTotalsSummary(
    val weightedAverage: Double?,
    val totalCheckins: Int,
)

@Immutable
private data class MoodLegendEntry(
    val label: String,
    val color: Color,
)

@OptIn(ExperimentalLayoutApi::class, ExperimentalMaterial3Api::class)
@Composable
internal fun StaffAnalyticsScreen(
    session: AuthSession,
    appState: AppState,
    schools: StableList<School>,
    selectedSchoolId: String,
    refreshNonce: Int,
    modifier: Modifier = Modifier,
    onLoadingChanged: (Boolean) -> Unit = {},
    tabMemory: StaffPortalTabMemory? = null,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val context = LocalContext.current
    val view = LocalView.current
    val density = LocalDensity.current
    val fontScale = density.fontScale
    val isAccessibilityFontScale = fontScale >= ANALYTICS_ACCESSIBILITY_FONT_SCALE
    val bottomContentInset = LocalStaffContentBottomInset.current
    val coroutineScope = rememberCoroutineScope()
    val currentOnLoadingChanged by rememberUpdatedState(onLoadingChanged)

    val isCounselor = session.role == "counselor"
    val isAdmin = session.role == "admin"
    val canViewHeatmap = session.role == "school_staff" || isAdmin
    val usesSchoolPicker = isCounselor || (isAdmin && session.schoolId.isNullOrBlank())

    var selectedDays by rememberSaveable { mutableIntStateOf(ANALYTICS_DEFAULT_DAYS) }
    var localReloadNonce by remember { mutableIntStateOf(0) }
    var isPullRefreshing by remember { mutableStateOf(false) }

    val effectiveSchoolId = remember(usesSchoolPicker, selectedSchoolId, schools, session.schoolId) {
        if (usesSchoolPicker) {
            selectedSchoolId.trim().ifEmpty { schools.firstOrNull()?.id.orEmpty() }
        } else {
            session.schoolId?.trim().orEmpty()
        }
    }

    val selectedSchool = remember(schools, effectiveSchoolId) {
        schools.firstOrNull { school -> school.id == effectiveSchoolId }
    }

    val reportSchoolLabel = remember(selectedSchool, effectiveSchoolId, schools, session) {
        selectedSchool?.let { StaffPortalHelpers.formatSchoolDisplay(it) }
            ?: StaffPortalHelpers.resolveSchoolName(effectiveSchoolId, schools, session)
            ?: effectiveSchoolId.ifEmpty { "Trường hiện tại" }
    }

    val currentScopeKey = "$effectiveSchoolId:$selectedDays"
    val initialSnapshot = remember(tabMemory, effectiveSchoolId, selectedDays, canViewHeatmap) {
        tabMemory?.analyticsSnapshot?.takeIf { snapshot ->
            snapshot.schoolId == effectiveSchoolId &&
                snapshot.days == selectedDays &&
                snapshot.moodSummary != null &&
                (!canViewHeatmap || snapshot.heatmap != null)
        }
    }

    var loadedScopeKey by remember {
        mutableStateOf(if (initialSnapshot != null) currentScopeKey else null)
    }
    var moodSummary by remember { mutableStateOf(initialSnapshot?.moodSummary) }
    var moodLoading by remember { mutableStateOf(false) }
    var moodError by remember { mutableStateOf<String?>(null) }

    var heatmap by remember { mutableStateOf(initialSnapshot?.heatmap) }
    var heatmapLoading by remember { mutableStateOf(false) }
    var heatmapError by remember { mutableStateOf<String?>(null) }

    var isExportingCsv by remember { mutableStateOf(false) }
    var isExportingPdf by remember { mutableStateOf(false) }
    var statusToast by remember { mutableStateOf<StatusToastData?>(null) }

    val combinedRefreshNonce = refreshNonce * 100_003 + localReloadNonce

    LaunchedEffect(
        session.userId,
        session.role,
        session.schoolId,
        effectiveSchoolId,
        selectedDays,
        combinedRefreshNonce,
    ) {
        if (usesSchoolPicker && effectiveSchoolId.isEmpty()) {
            loadedScopeKey = null
            moodSummary = null
            moodError = null
            moodLoading = false
            heatmap = null
            heatmapError = null
            heatmapLoading = false
            isPullRefreshing = false
            return@LaunchedEffect
        }

        val cachedSnapshot = tabMemory?.analyticsSnapshot
        if (
            cachedSnapshot != null &&
            cachedSnapshot.schoolId == effectiveSchoolId &&
            cachedSnapshot.days == selectedDays &&
            cachedSnapshot.refreshNonce == combinedRefreshNonce &&
            cachedSnapshot.moodSummary != null &&
            (!canViewHeatmap || cachedSnapshot.heatmap != null)
        ) {
            loadedScopeKey = currentScopeKey
            moodSummary = cachedSnapshot.moodSummary
            heatmap = if (canViewHeatmap) cachedSnapshot.heatmap else null
            moodError = null
            heatmapError = null
            moodLoading = false
            heatmapLoading = false
            isPullRefreshing = false
            return@LaunchedEffect
        }

        if (loadedScopeKey != currentScopeKey) {
            moodSummary = null
            heatmap = null
            loadedScopeKey = currentScopeKey
        }
        moodLoading = true
        moodError = null
        if (canViewHeatmap) {
            heatmapLoading = true
            heatmapError = null
        } else {
            heatmap = null
            heatmapError = null
            heatmapLoading = false
        }

        val moodSchoolParam = if (isCounselor || isAdmin) {
            effectiveSchoolId.ifEmpty { null }
        } else {
            null
        }
        val heatmapSchoolParam = if (isAdmin && session.schoolId.isNullOrBlank()) {
            effectiveSchoolId.ifEmpty { null }
        } else {
            null
        }

        coroutineScope {
            val moodDeferred = async {
                runAnalyticsRequest(appState, session) { auth ->
                    appState.api.getSchoolMoodSummary(
                        auth = auth,
                        days = selectedDays,
                        schoolId = moodSchoolParam,
                    )
                }
            }
            val heatmapDeferred = if (canViewHeatmap) {
                async {
                    runAnalyticsRequest(appState, session) { auth ->
                        appState.api.getSchoolHeatmap(
                            auth = auth,
                            days = selectedDays,
                            schoolId = heatmapSchoolParam,
                        )
                    }
                }
            } else {
                null
            }

            var loadedMood: SchoolMoodSummary? = null
            var loadedHeatmap: SchoolHeatmap? = null

            try {
                loadedMood = moodDeferred.await()
                moodSummary = loadedMood
            } catch (cancellation: CancellationException) {
                throw cancellation
            } catch (error: ApiError) {
                moodSummary = null
                moodError = error.message
            } catch (error: IOException) {
                moodSummary = null
                moodError = appState.networkErrorMessage(error)
            } catch (_: Exception) {
                moodSummary = null
                moodError = "Không tải được thống kê cảm xúc."
            } finally {
                moodLoading = false
            }

            if (heatmapDeferred != null) {
                try {
                    loadedHeatmap = heatmapDeferred.await()
                    heatmap = loadedHeatmap
                } catch (cancellation: CancellationException) {
                    throw cancellation
                } catch (error: ApiError) {
                    heatmap = null
                    heatmapError = error.message
                } catch (error: IOException) {
                    heatmap = null
                    heatmapError = appState.networkErrorMessage(error)
                } catch (_: Exception) {
                    heatmap = null
                    heatmapError = "Không tải được thống kê sự việc."
                } finally {
                    heatmapLoading = false
                }
            }

            val isCompleteSnapshot = loadedMood != null && (!canViewHeatmap || loadedHeatmap != null)
            if (isCompleteSnapshot) {
                tabMemory?.analyticsSnapshot = StaffAnalyticsSnapshot(
                    schoolId = effectiveSchoolId,
                    days = selectedDays,
                    refreshNonce = combinedRefreshNonce,
                    moodSummary = loadedMood,
                    heatmap = loadedHeatmap,
                )
            } else if (
                tabMemory?.analyticsSnapshot?.let { existing ->
                    existing.schoolId == effectiveSchoolId && existing.days == selectedDays
                } == true
            ) {
                tabMemory.analyticsSnapshot = null
            }
            isPullRefreshing = false
        }
    }

    val scopedMoodSummary = if (loadedScopeKey == currentScopeKey) moodSummary else null
    val scopedHeatmap = if (loadedScopeKey == currentScopeKey) heatmap else null
    val isLoadingAny = moodLoading || heatmapLoading

    LaunchedEffect(isLoadingAny) {
        currentOnLoadingChanged(isLoadingAny)
        if (!isLoadingAny) {
            isPullRefreshing = false
        }
    }

    DisposableEffect(Unit) {
        onDispose {
            currentOnLoadingChanged(false)
        }
    }

    val dailyMood = scopedMoodSummary?.daily.orEmpty()
    val moodTotals = remember(scopedMoodSummary, dailyMood) {
        if (scopedMoodSummary?.sufficientSample != true) {
            MoodTotalsSummary(weightedAverage = null, totalCheckins = 0)
        } else {
            var weightedSum = 0.0
            var totalCheckins = 0
            for (day in dailyMood) {
                weightedSum += day.avgMood * day.checkinCount
                totalCheckins += day.checkinCount
            }
            MoodTotalsSummary(
                weightedAverage = if (totalCheckins > 0) weightedSum / totalCheckins else null,
                totalCheckins = totalCheckins,
            )
        }
    }

    val hasExportableData = scopedMoodSummary?.sufficientSample == true ||
        (canViewHeatmap && scopedHeatmap?.sufficientSample == true)

    fun triggerCsvExport() {
        if (isExportingCsv || isLoadingAny || !hasExportableData) {
            return
        }
        val exportMood = scopedMoodSummary
        val exportHeatmap = if (canViewHeatmap) scopedHeatmap else null
        isExportingCsv = true
        coroutineScope.launch {
            try {
                val exportedFile = withContext(Dispatchers.IO) {
                    val csvContent = StaffPortalHelpers.buildAnalyticsCsv(
                        schoolName = reportSchoolLabel,
                        days = selectedDays,
                        moodSummary = exportMood,
                        heatmap = exportHeatmap,
                    )
                    val exportDir = File(context.cacheDir, ANALYTICS_EXPORT_DIRECTORY)
                    if (!exportDir.exists()) {
                        exportDir.mkdirs()
                    } else {
                        pruneStaleAnalyticsExports(exportDir)
                    }
                    val randomSuffix = UUID.randomUUID().toString().substring(0, 8)
                    val targetFile = File(exportDir, "thong-ke-ke-ben-${selectedDays}ngay-$randomSuffix.csv")
                    targetFile.writeBytes(csvContent.toByteArray(Charsets.UTF_8))
                    targetFile
                }
                launchAnalyticsShareIntent(
                    context = context,
                    file = exportedFile,
                    mimeType = "text/csv",
                    subject = "Thống kê Kề Bên - $reportSchoolLabel ($selectedDays ngày)",
                    chooserTitle = "Xuất CSV thống kê",
                )
                AppHaptics.success(view)
                statusToast = StatusToastData(
                    message = "Đã tạo tệp CSV thống kê ($selectedDays ngày).",
                    tone = StatusToastTone.SUCCESS,
                )
            } catch (cancellation: CancellationException) {
                throw cancellation
            } catch (_: ActivityNotFoundException) {
                AppHaptics.error(view)
                statusToast = StatusToastData(
                    message = "Thiết bị chưa có ứng dụng mở hoặc chia sẻ tệp CSV.",
                    tone = StatusToastTone.ERROR,
                )
            } catch (_: Exception) {
                AppHaptics.error(view)
                statusToast = StatusToastData(
                    message = "Không xuất được tệp CSV. Vui lòng thử lại.",
                    tone = StatusToastTone.ERROR,
                )
            } finally {
                isExportingCsv = false
            }
        }
    }

    fun triggerPdfExport() {
        if (isExportingPdf || isLoadingAny || !hasExportableData) {
            return
        }
        val exportMood = scopedMoodSummary
        val exportHeatmap = if (canViewHeatmap) scopedHeatmap else null
        isExportingPdf = true
        coroutineScope.launch {
            try {
                val exportedFile = withContext(Dispatchers.IO) {
                    val exportDir = File(context.cacheDir, ANALYTICS_EXPORT_DIRECTORY)
                    if (!exportDir.exists()) {
                        exportDir.mkdirs()
                    } else {
                        pruneStaleAnalyticsExports(exportDir)
                    }
                    val randomSuffix = UUID.randomUUID().toString().substring(0, 8)
                    val targetFile = File(exportDir, "bao-cao-ke-ben-${selectedDays}ngay-$randomSuffix.pdf")
                    writeAnalyticsSummaryPdf(
                        context = context,
                        targetFile = targetFile,
                        schoolLabel = reportSchoolLabel,
                        days = selectedDays,
                        moodSummary = exportMood,
                        moodTotals = moodTotals,
                        heatmap = exportHeatmap,
                        includeHeatmap = canViewHeatmap,
                    )
                    targetFile
                }
                launchAnalyticsShareIntent(
                    context = context,
                    file = exportedFile,
                    mimeType = "application/pdf",
                    subject = "Báo cáo thống kê Kề Bên - $reportSchoolLabel ($selectedDays ngày)",
                    chooserTitle = "In / chia sẻ báo cáo PDF",
                )
                AppHaptics.success(view)
                statusToast = StatusToastData(
                    message = "Đã tạo báo cáo PDF ($selectedDays ngày).",
                    tone = StatusToastTone.SUCCESS,
                )
            } catch (cancellation: CancellationException) {
                throw cancellation
            } catch (_: ActivityNotFoundException) {
                AppHaptics.error(view)
                statusToast = StatusToastData(
                    message = "Thiết bị chưa có ứng dụng mở hoặc in tệp PDF.",
                    tone = StatusToastTone.ERROR,
                )
            } catch (_: Exception) {
                AppHaptics.error(view)
                statusToast = StatusToastData(
                    message = "Không tạo được báo cáo PDF. Vui lòng thử lại.",
                    tone = StatusToastTone.ERROR,
                )
            } finally {
                isExportingPdf = false
            }
        }
    }

    val pullToRefreshState = rememberPullToRefreshState()

    BoxWithConstraints(
        modifier = modifier
            .fillMaxSize()
            .background(colors.surfaceBackground),
    ) {
        val paneWidth = maxWidth
        val isWideLayout = paneWidth >= ANALYTICS_WIDE_BREAKPOINT_DP.dp

        PullToRefreshBox(
            isRefreshing = isPullRefreshing,
            onRefresh = {
                if (!isLoadingAny && (!usesSchoolPicker || effectiveSchoolId.isNotEmpty())) {
                    AppHaptics.selection(view)
                    isPullRefreshing = true
                    localReloadNonce += 1
                }
            },
            state = pullToRefreshState,
            modifier = Modifier.fillMaxSize(),
            indicator = {
                PullToRefreshDefaults.Indicator(
                    state = pullToRefreshState,
                    isRefreshing = isPullRefreshing,
                    modifier = Modifier.align(Alignment.TopCenter),
                    containerColor = colors.cardBackground,
                    color = colors.accent,
                )
            },
        ) {
            LazyColumn(
                modifier = Modifier.fillMaxSize(),
                contentPadding = PaddingValues(
                    start = AppLayout.compactHorizontal,
                    top = AppLayout.pageTop,
                    end = AppLayout.compactHorizontal,
                    bottom = AppLayout.pageBottom + bottomContentInset,
                ),
                verticalArrangement = Arrangement.spacedBy(AppLayout.itemSpacing),
                horizontalAlignment = Alignment.CenterHorizontally,
            ) {
                item(key = "analytics_header") {
                    Column(
                        modifier = Modifier
                            .widthIn(max = ANALYTICS_MAX_WIDTH_DP.dp)
                            .fillMaxWidth(),
                        verticalArrangement = Arrangement.spacedBy(12.dp),
                    ) {
                        Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                            Text(
                                text = "Thống kê ẩn danh",
                                style = typography.title2,
                                color = colors.textPrimary,
                                modifier = Modifier.semantics { heading() },
                            )
                            Text(
                                text = "Chỉ hiện số liệu khi đạt ngưỡng tối thiểu để bảo vệ ẩn danh học sinh.",
                                style = typography.detail,
                                color = colors.textSecondary,
                            )
                        }

                        AnalyticsPeriodSelector(
                            selectedDays = selectedDays,
                            isAccessibilityFontScale = isAccessibilityFontScale,
                            onSelectDays = { nextDays ->
                                if (nextDays != selectedDays) {
                                    AppHaptics.selection(view)
                                    selectedDays = nextDays
                                }
                            },
                        )

                        FlowRow(
                            modifier = Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.spacedBy(10.dp),
                            verticalArrangement = Arrangement.spacedBy(10.dp),
                        ) {
                            SecondaryCapsuleButton(
                                text = if (isExportingCsv) "Đang xuất CSV…" else "Xuất CSV",
                                onClick = { triggerCsvExport() },
                                enabled = !isLoadingAny && !isExportingCsv && hasExportableData,
                                leadingIcon = {
                                    if (isExportingCsv) {
                                        CircularProgressIndicator(
                                            modifier = Modifier.size(16.dp),
                                            color = colors.accentText,
                                            strokeWidth = 2.dp,
                                        )
                                    } else {
                                        Icon(
                                            painter = painterResource(id = R.drawable.ic_keben_share),
                                            contentDescription = null,
                                            modifier = Modifier.size(16.dp),
                                        )
                                    }
                                },
                            )

                            SecondaryCapsuleButton(
                                text = if (isExportingPdf) "Đang tạo PDF…" else "In / PDF",
                                onClick = { triggerPdfExport() },
                                enabled = !isLoadingAny && !isExportingPdf && hasExportableData,
                                leadingIcon = {
                                    if (isExportingPdf) {
                                        CircularProgressIndicator(
                                            modifier = Modifier.size(16.dp),
                                            color = colors.accentText,
                                            strokeWidth = 2.dp,
                                        )
                                    } else {
                                        Icon(
                                            painter = painterResource(id = R.drawable.ic_keben_pdf),
                                            contentDescription = null,
                                            modifier = Modifier.size(16.dp),
                                        )
                                    }
                                },
                            )
                        }
                    }
                }

                if (usesSchoolPicker || schools.size > 1) {
                    item(key = "analytics_school_context") {
                        AnalyticsSchoolContextBar(
                            effectiveSchoolId = effectiveSchoolId,
                            reportSchoolLabel = reportSchoolLabel,
                            isCounselor = isCounselor,
                            usesSchoolPicker = usesSchoolPicker,
                            modifier = Modifier
                                .widthIn(max = ANALYTICS_MAX_WIDTH_DP.dp)
                                .fillMaxWidth(),
                        )
                    }
                }

                item(key = "analytics_mood_section") {
                    AppCard(
                        modifier = Modifier
                            .widthIn(max = ANALYTICS_MAX_WIDTH_DP.dp)
                            .fillMaxWidth(),
                    ) {
                        Column(
                            modifier = Modifier.fillMaxWidth(),
                            verticalArrangement = Arrangement.spacedBy(16.dp),
                        ) {
                            Row(
                                modifier = Modifier.fillMaxWidth(),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(12.dp),
                            ) {
                                IconBadge(
                                    iconRes = R.drawable.ic_keben_heart,
                                    tint = colors.accentText,
                                    size = 38.dp,
                                )
                                Column(
                                    modifier = Modifier.weight(1f),
                                    verticalArrangement = Arrangement.spacedBy(2.dp),
                                ) {
                                    Text(
                                        text = "Cảm xúc học sinh theo ngày",
                                        style = typography.bodySemibold,
                                        color = colors.textPrimary,
                                        modifier = Modifier.semantics { heading() },
                                    )
                                    Text(
                                        text = "Thang 1–5 · Ẩn danh · $selectedDays ngày gần nhất",
                                        style = typography.caption,
                                        color = colors.textSecondary,
                                    )
                                }
                            }

                            when {
                                moodLoading && scopedMoodSummary == null -> {
                                    AnalyticsLoadingCardContent(
                                        label = "Đang tải dữ liệu cảm xúc…",
                                    )
                                }

                                moodError != null -> {
                                    NoticeBanner(
                                        message = moodError.orEmpty(),
                                        tint = colors.statusCritical,
                                        iconRes = R.drawable.ic_keben_warning,
                                        actionLabel = "Thử lại",
                                        onAction = {
                                            AppHaptics.selection(view)
                                            localReloadNonce += 1
                                        },
                                        modifier = Modifier.semantics {
                                            liveRegion = LiveRegionMode.Assertive
                                        },
                                    )
                                }

                                usesSchoolPicker && effectiveSchoolId.isEmpty() -> {
                                    Text(
                                        text = "Chọn trường để xem thống kê cảm xúc.",
                                        style = typography.detail,
                                        color = colors.textSecondary,
                                    )
                                }

                                scopedMoodSummary != null && !scopedMoodSummary.sufficientSample -> {
                                    val minStudents = scopedMoodSummary.minStudents.coerceAtLeast(1)
                                    AnalyticsPrivacyGateCard(
                                        title = "Chưa đủ dữ liệu cảm xúc",
                                        thresholdMessage = "Cần tối thiểu $minStudents học sinh tham gia để bảo vệ ẩn danh",
                                        description = "Biểu đồ sẽ hiện khi đủ học sinh ghi nhận cảm xúc trong khoảng thời gian đã chọn.",
                                        selectedDays = selectedDays,
                                        onSelectDays = { nextDays ->
                                            AppHaptics.selection(view)
                                            selectedDays = nextDays
                                        },
                                    )
                                }

                                scopedMoodSummary != null && scopedMoodSummary.sufficientSample -> {
                                    val summary = scopedMoodSummary
                                    val moodMetrics = remember(summary, moodTotals) {
                                        StableList(
                                            listOf(
                                                LabeledValue("Học sinh tham gia", (summary.uniqueStudents ?: 0).toString()),
                                                LabeledValue(
                                                    "Điểm trung bình",
                                                    moodTotals.weightedAverage?.let { avg ->
                                                        "${formatVietnameseDecimal(avg)} / 5"
                                                    } ?: "—",
                                                ),
                                                LabeledValue("Lượt ghi nhận", moodTotals.totalCheckins.toString()),
                                            ),
                                        )
                                    }
                                    AnalyticsKpiGrid(
                                        metrics = moodMetrics,
                                        paneWidth = paneWidth,
                                        fontScale = fontScale,
                                        isAccessibilityFontScale = isAccessibilityFontScale,
                                    )

                                    if (dailyMood.isEmpty()) {
                                        Text(
                                            text = "Đã đủ ${summary.minStudents.coerceAtLeast(1)} học sinh, nhưng chưa có ngày nào đạt từ 3 học sinh trở lên.",
                                            style = typography.detail,
                                            color = colors.textSecondary,
                                        )
                                    } else {
                                        val stableDailyMood = remember(dailyMood) { StableList(dailyMood) }
                                        SchoolMoodTrendSection(
                                            daily = stableDailyMood,
                                            isAccessibilityFontScale = isAccessibilityFontScale,
                                        )
                                    }
                                }

                                else -> {
                                    NoticeBanner(
                                        message = "Chưa có dữ liệu cảm xúc cho lựa chọn hiện tại.",
                                        tint = colors.statusInfo,
                                        iconRes = R.drawable.ic_keben_warning,
                                        actionLabel = "Thử lại",
                                        onAction = {
                                            AppHaptics.selection(view)
                                            localReloadNonce += 1
                                        },
                                    )
                                }
                            }
                        }
                    }
                }

                if (canViewHeatmap) {
                    item(key = "analytics_heatmap_section") {
                        AppCard(
                            modifier = Modifier
                                .widthIn(max = ANALYTICS_MAX_WIDTH_DP.dp)
                                .fillMaxWidth(),
                        ) {
                            Column(
                                modifier = Modifier.fillMaxWidth(),
                                verticalArrangement = Arrangement.spacedBy(16.dp),
                            ) {
                                Row(
                                    modifier = Modifier.fillMaxWidth(),
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                                ) {
                                    IconBadge(
                                        iconRes = R.drawable.ic_keben_shield,
                                        tint = colors.accentText,
                                        size = 38.dp,
                                    )
                                    Column(
                                        modifier = Modifier.weight(1f),
                                        verticalArrangement = Arrangement.spacedBy(2.dp),
                                    ) {
                                        Text(
                                            text = "Bản đồ điểm nóng sự việc",
                                            style = typography.bodySemibold,
                                            color = colors.textPrimary,
                                            modifier = Modifier.semantics { heading() },
                                        )
                                        Text(
                                            text = "Theo địa điểm, khung giờ và loại sự việc · $selectedDays ngày qua",
                                            style = typography.caption,
                                            color = colors.textSecondary,
                                        )
                                    }
                                }

                                when {
                                    heatmapLoading && scopedHeatmap == null -> {
                                        AnalyticsLoadingCardContent(
                                            label = "Đang tải thống kê sự việc…",
                                        )
                                    }

                                    heatmapError != null -> {
                                        NoticeBanner(
                                            message = heatmapError.orEmpty(),
                                            tint = colors.statusCritical,
                                            iconRes = R.drawable.ic_keben_warning,
                                            actionLabel = "Thử lại",
                                            onAction = {
                                                AppHaptics.selection(view)
                                                localReloadNonce += 1
                                            },
                                            modifier = Modifier.semantics {
                                                liveRegion = LiveRegionMode.Assertive
                                            },
                                        )
                                    }

                                    usesSchoolPicker && effectiveSchoolId.isEmpty() -> {
                                        Text(
                                            text = "Chọn trường để xem bản đồ điểm nóng sự việc.",
                                            style = typography.detail,
                                            color = colors.textSecondary,
                                        )
                                    }

                                    scopedHeatmap != null && !scopedHeatmap.sufficientSample -> {
                                        val minReporters = scopedHeatmap.minReporters.coerceAtLeast(1)
                                        AnalyticsPrivacyGateCard(
                                            title = "Chưa đủ dữ liệu điểm nóng",
                                            thresholdMessage = "Cần tối thiểu $minReporters người gửi báo cáo khác nhau để hiển thị bản đồ điểm nóng",
                                            description = "Chỉ hiện khi đủ số người gửi khác nhau để bảo đảm ẩn danh.",
                                            selectedDays = selectedDays,
                                            onSelectDays = { nextDays ->
                                                AppHaptics.selection(view)
                                                selectedDays = nextDays
                                            },
                                        )
                                    }

                                    scopedHeatmap != null && scopedHeatmap.sufficientSample -> {
                                        val currentHeatmap = scopedHeatmap
                                        val heatmapMetrics = remember(currentHeatmap) {
                                            StableList(
                                                listOf(
                                                    LabeledValue(
                                                        "Người gửi báo cáo",
                                                        currentHeatmap.distinctReporters.toString(),
                                                    ),
                                                    LabeledValue(
                                                        "Tổng số vụ việc",
                                                        currentHeatmap.totalCases.toString(),
                                                    ),
                                                ),
                                            )
                                        }
                                        AnalyticsKpiGrid(
                                            metrics = heatmapMetrics,
                                            paneWidth = paneWidth,
                                            fontScale = fontScale,
                                            isAccessibilityFontScale = isAccessibilityFontScale,
                                        )

                                        Row(
                                            modifier = Modifier
                                                .fillMaxWidth()
                                                .clip(RoundedCornerShape(AppLayout.inputCornerRadius))
                                                .background(colors.inputBackground)
                                                .padding(horizontal = 12.dp, vertical = 10.dp),
                                            verticalAlignment = Alignment.CenterVertically,
                                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                                        ) {
                                            Icon(
                                                painter = painterResource(id = R.drawable.ic_keben_lock),
                                                contentDescription = null,
                                                tint = colors.textSecondary,
                                                modifier = Modifier.size(16.dp),
                                            )
                                            Text(
                                                text = "Ẩn các nhóm dưới 3 vụ việc để giữ ẩn danh. Chỉ hiện nhóm có từ 3 người gửi riêng biệt.",
                                                style = typography.caption,
                                                color = colors.textSecondary,
                                            )
                                        }

                                        HeatmapBreakdownCollection(
                                            heatmap = currentHeatmap,
                                            isWideLayout = isWideLayout && !isAccessibilityFontScale,
                                        )
                                    }

                                    else -> {
                                        NoticeBanner(
                                            message = "Chưa có dữ liệu điểm nóng sự việc cho lựa chọn hiện tại.",
                                            tint = colors.statusInfo,
                                            iconRes = R.drawable.ic_keben_warning,
                                            actionLabel = "Thử lại",
                                            onAction = {
                                                AppHaptics.selection(view)
                                                localReloadNonce += 1
                                            },
                                        )
                                    }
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
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun AnalyticsPeriodSelector(
    selectedDays: Int,
    isAccessibilityFontScale: Boolean,
    onSelectDays: (Int) -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val pillShape = RoundedCornerShape(14.dp)

    if (isAccessibilityFontScale) {
        FlowRow(
            modifier = modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.spacedBy(8.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            for (period in ANALYTICS_PERIOD_DAYS) {
                val isSelected = period == selectedDays
                Surface(
                    onClick = { onSelectDays(period) },
                    modifier = Modifier
                        .defaultMinSize(minHeight = AppLayout.minTouchTarget)
                        .semantics {
                            role = Role.Tab
                            selected = isSelected
                            stateDescription = if (isSelected) "Đang chọn" else "Chưa chọn"
                        },
                    shape = CircleShape,
                    color = if (isSelected) colors.prominentAccentFill else colors.cardBackground,
                    contentColor = if (isSelected) colors.onProminent else colors.textPrimary,
                    border = BorderStroke(
                        width = 1.dp,
                        color = if (isSelected) colors.prominentAccentFill else colors.cardStroke,
                    ),
                ) {
                    Box(
                        modifier = Modifier.padding(horizontal = 16.dp, vertical = 10.dp),
                        contentAlignment = Alignment.Center,
                    ) {
                        Text(
                            text = "$period ngày",
                            style = typography.detailSemibold.copy(fontFeatureSettings = "tnum"),
                            maxLines = 1,
                        )
                    }
                }
            }
        }
    } else {
        Surface(
            modifier = modifier.fillMaxWidth(),
            shape = pillShape,
            color = colors.pillTrackBackground,
            border = BorderStroke(1.dp, colors.cardStroke),
        ) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(4.dp),
                horizontalArrangement = Arrangement.spacedBy(4.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                for (period in ANALYTICS_PERIOD_DAYS) {
                    val isSelected = period == selectedDays
                    val segmentShape = RoundedCornerShape(10.dp)
                    Surface(
                        onClick = { onSelectDays(period) },
                        modifier = Modifier
                            .weight(1f)
                            .defaultMinSize(minHeight = AppLayout.minTouchTarget)
                            .semantics {
                                role = Role.Tab
                                selected = isSelected
                                stateDescription = if (isSelected) "Đang chọn" else "Chưa chọn"
                            },
                        shape = segmentShape,
                        color = if (isSelected) colors.cardBackground else Color.Transparent,
                        contentColor = if (isSelected) colors.accentText else colors.textSecondary,
                        border = if (isSelected) BorderStroke(1.dp, colors.cardStroke) else null,
                    ) {
                        Box(
                            modifier = Modifier.padding(horizontal = 8.dp, vertical = 10.dp),
                            contentAlignment = Alignment.Center,
                        ) {
                            Text(
                                text = "$period ngày",
                                style = (if (isSelected) typography.detailSemibold else typography.detailMedium)
                                    .copy(fontFeatureSettings = "tnum"),
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun AnalyticsSchoolContextBar(
    effectiveSchoolId: String,
    reportSchoolLabel: String,
    isCounselor: Boolean,
    usesSchoolPicker: Boolean,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

    if (usesSchoolPicker && effectiveSchoolId.isEmpty()) {
        NoticeBanner(
            message = if (isCounselor) {
                "Chưa gắn trường phụ trách. Liên hệ quản trị viên."
            } else {
                "Chưa có trường để xem thống kê."
            },
            tint = colors.statusWarning,
            iconRes = R.drawable.ic_keben_warning,
            modifier = modifier,
        )
        return
    }

    Surface(
        modifier = modifier
            .fillMaxWidth()
            .semantics(mergeDescendants = true) {},
        shape = RoundedCornerShape(AppLayout.inputCornerRadius),
        color = colors.cardBackground,
        border = BorderStroke(1.dp, colors.cardStroke),
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 14.dp, vertical = 10.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Icon(
                painter = painterResource(id = R.drawable.ic_keben_shield),
                contentDescription = null,
                tint = colors.accentText,
                modifier = Modifier.size(16.dp),
            )
            Text(
                text = "Đang xem: $reportSchoolLabel",
                style = typography.detailSemibold,
                color = colors.textPrimary,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f),
            )
        }
    }
}

@Composable
private fun AnalyticsLoadingCardContent(
    label: String,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

    Column(
        modifier = modifier
            .fillMaxWidth()
            .padding(vertical = 20.dp)
            .semantics(mergeDescendants = true) {
                liveRegion = LiveRegionMode.Polite
                contentDescription = label
            },
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        RunningShield(size = 64.dp)
        Text(
            text = label,
            style = typography.detail,
            color = colors.textSecondary,
            textAlign = TextAlign.Center,
        )
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun AnalyticsPrivacyGateCard(
    title: String,
    thresholdMessage: String,
    description: String,
    selectedDays: Int,
    onSelectDays: (Int) -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

    Surface(
        modifier = modifier
            .fillMaxWidth()
            .semantics(mergeDescendants = true) {
                liveRegion = LiveRegionMode.Polite
            },
        shape = RoundedCornerShape(AppLayout.innerCornerRadius),
        color = colors.inputBackground,
        border = BorderStroke(1.dp, colors.cardStroke),
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(16.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                IconBadge(
                    iconRes = R.drawable.ic_keben_lock,
                    tint = colors.accentText,
                    size = 40.dp,
                )
                Column(
                    modifier = Modifier.weight(1f),
                    verticalArrangement = Arrangement.spacedBy(2.dp),
                ) {
                    Text(
                        text = title,
                        style = typography.bodySemibold,
                        color = colors.textPrimary,
                    )
                    Text(
                        text = thresholdMessage,
                        style = typography.detailSemibold,
                        color = colors.accentText,
                    )
                }
            }

            Text(
                text = description,
                style = typography.detail,
                color = colors.textSecondary,
            )

            if (selectedDays < 90) {
                FlowRow(
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    if (selectedDays < 30) {
                        SecondaryCapsuleButton(
                            text = "Thử xem 30 ngày",
                            onClick = { onSelectDays(30) },
                        )
                    }
                    SecondaryCapsuleButton(
                        text = "Thử xem 90 ngày",
                        onClick = { onSelectDays(90) },
                    )
                }
            }
        }
    }
}

@Composable
private fun AnalyticsKpiGrid(
    metrics: StableList<LabeledValue>,
    paneWidth: Dp,
    fontScale: Float,
    isAccessibilityFontScale: Boolean,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val tileShape = RoundedCornerShape(AppLayout.innerCornerRadius)
    val shouldStackRows = isAccessibilityFontScale || (metrics.size == 2 && fontScale >= ANALYTICS_COMPACT_FONT_SCALE)
    val shouldUseTwoColumn = !shouldStackRows &&
        metrics.size >= 3 &&
        (paneWidth < ANALYTICS_COMPACT_KPI_BREAKPOINT_DP.dp || fontScale >= ANALYTICS_COMPACT_FONT_SCALE)

    if (shouldStackRows) {
        Column(
            modifier = modifier.fillMaxWidth(),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            for ((label, value) in metrics) {
                Surface(
                    modifier = Modifier
                        .fillMaxWidth()
                        .semantics(mergeDescendants = true) {},
                    shape = tileShape,
                    color = colors.inputBackground,
                    border = BorderStroke(1.dp, colors.cardStroke),
                ) {
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(horizontal = 14.dp, vertical = 12.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.SpaceBetween,
                    ) {
                        Text(
                            text = label,
                            style = typography.detailMedium,
                            color = colors.textSecondary,
                            modifier = Modifier.weight(1f),
                        )
                        Text(
                            text = value,
                            style = typography.title3.copy(fontFeatureSettings = "tnum"),
                            color = colors.textPrimary,
                        )
                    }
                }
            }
        }
    } else if (shouldUseTwoColumn) {
        Column(
            modifier = modifier.fillMaxWidth(),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            val rows = metrics.chunked(2)
            for (rowItems in rows) {
                if (rowItems.size == 2) {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        for ((label, value) in rowItems) {
                            AnalyticsKpiTile(
                                label = label,
                                value = value,
                                tileShape = tileShape,
                                modifier = Modifier.weight(1f),
                            )
                        }
                    }
                } else {
                    val (label, value) = rowItems.first()
                    Surface(
                        modifier = Modifier
                            .fillMaxWidth()
                            .semantics(mergeDescendants = true) {},
                        shape = tileShape,
                        color = colors.inputBackground,
                        border = BorderStroke(1.dp, colors.cardStroke),
                    ) {
                        Row(
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(horizontal = 14.dp, vertical = 12.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.SpaceBetween,
                        ) {
                            Text(
                                text = label,
                                style = typography.captionMedium,
                                color = colors.textSecondary,
                                modifier = Modifier.weight(1f),
                            )
                            Text(
                                text = value,
                                style = typography.title3.copy(fontFeatureSettings = "tnum"),
                                color = colors.textPrimary,
                                maxLines = 1,
                            )
                        }
                    }
                }
            }
        }
    } else {
        Row(
            modifier = modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            for ((label, value) in metrics) {
                AnalyticsKpiTile(
                    label = label,
                    value = value,
                    tileShape = tileShape,
                    modifier = Modifier.weight(1f),
                )
            }
        }
    }
}

@Composable
private fun AnalyticsKpiTile(
    label: String,
    value: String,
    tileShape: RoundedCornerShape,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

    Surface(
        modifier = modifier.semantics(mergeDescendants = true) {},
        shape = tileShape,
        color = colors.inputBackground,
        border = BorderStroke(1.dp, colors.cardStroke),
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 12.dp, vertical = 12.dp),
            verticalArrangement = Arrangement.spacedBy(4.dp),
        ) {
            Text(
                text = label,
                style = typography.captionMedium,
                color = colors.textSecondary,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
            )
            Text(
                text = value,
                style = typography.title3.copy(fontFeatureSettings = "tnum"),
                color = colors.textPrimary,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun SchoolMoodTrendSection(
    daily: StableList<DailyMoodStat>,
    isAccessibilityFontScale: Boolean,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val reduceMotion = LocalReduceMotion.current
    val view = LocalView.current

    val computedDays = remember(daily) {
        StableList(
            daily.map { stat ->
                val clamped = stat.avgMood.coerceIn(1.0, 5.0)
                ComputedMoodDay(
                    stat = stat,
                    formattedDate = formatAnalyticsDateFull(stat.date),
                    shortDateLabel = formatAnalyticsDateShort(stat.date),
                    dateEpochMillis = parseAnalyticsDateEpochMillis(stat.date),
                    fillFraction = (clamped / 5.0).toFloat(),
                )
            },
        )
    }

    var selectedDate by remember(daily) {
        mutableStateOf(daily.lastOrNull()?.date)
    }
    var showAllDays by remember(daily) {
        mutableStateOf(false)
    }

    val selectedIndex = remember(computedDays, selectedDate) {
        val index = computedDays.indexOfFirst { day -> day.stat.date == selectedDate }
        if (index >= 0) index else computedDays.lastIndex
    }
    val selectedDay = computedDays.getOrNull(selectedIndex)

    val hasDateGaps = remember(computedDays) {
        var foundGap = false
        for (index in 1 until computedDays.size) {
            val previousEpochMillis = computedDays[index - 1].dateEpochMillis
            val currentEpochMillis = computedDays[index].dateEpochMillis
            if (
                previousEpochMillis != null &&
                currentEpochMillis != null &&
                currentEpochMillis - previousEpochMillis > (ANALYTICS_ONE_DAY_MILLIS * 1.5).toLong()
            ) {
                foundGap = true
                break
            }
        }
        foundGap
    }

    val legendItems = remember(colors) {
        listOf(
            MoodLegendEntry("≥ 3,8 Tích cực", colors.laneGreen),
            MoodLegendEntry("2,8–3,7 Ổn định", colors.accentText),
            MoodLegendEntry("2,0–2,7 Cần chú ý", colors.laneYellow),
            MoodLegendEntry("< 2,0 Thấp", colors.laneOrange),
        )
    }

    val isCollapsible = computedDays.size > ANALYTICS_COLLAPSED_DAILY_LIMIT
    val initialDays = if (isCollapsible) {
        computedDays.take(ANALYTICS_COLLAPSED_DAILY_LIMIT)
    } else {
        computedDays
    }
    val overflowDays = if (isCollapsible) {
        computedDays.drop(ANALYTICS_COLLAPSED_DAILY_LIMIT)
    } else {
        emptyList()
    }

    val enterTransition = if (reduceMotion) {
        EnterTransition.None
    } else {
        fadeIn(animationSpec = AppMotion.feedbackTween()) +
            expandVertically(animationSpec = AppMotion.gentleSpring())
    }
    val exitTransition = if (reduceMotion) {
        ExitTransition.None
    } else {
        fadeOut(animationSpec = AppMotion.feedbackTween()) +
            shrinkVertically(animationSpec = AppMotion.gentleSpring())
    }

    Column(
        modifier = modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(14.dp),
    ) {
        if (selectedDay != null) {
            val dayTone = analyticsMoodToneColor(selectedDay.stat.avgMood, colors)
            val formattedAvg = formatVietnameseDecimal(selectedDay.stat.avgMood)
            val scoreText = "$formattedAvg / 5"
            Surface(
                modifier = Modifier
                    .fillMaxWidth()
                    .semantics(mergeDescendants = true) {
                        liveRegion = LiveRegionMode.Polite
                        contentDescription = "Ngày ${selectedDay.formattedDate}, điểm trung bình $formattedAvg trên 5, ${selectedDay.stat.checkinCount} lượt ghi nhận"
                    },
                shape = RoundedCornerShape(AppLayout.inputCornerRadius),
                color = dayTone.copy(alpha = 0.10f),
                border = BorderStroke(1.dp, dayTone.copy(alpha = 0.28f)),
            ) {
                if (isAccessibilityFontScale) {
                    Column(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(horizontal = 14.dp, vertical = 10.dp),
                        verticalArrangement = Arrangement.spacedBy(4.dp),
                    ) {
                        Text(
                            text = selectedDay.formattedDate,
                            style = typography.detailSemibold.copy(fontFeatureSettings = "tnum"),
                            color = colors.textPrimary,
                        )
                        Text(
                            text = "$scoreText · ${analyticsMoodToneLabel(selectedDay.stat.avgMood)} · ${selectedDay.stat.checkinCount} lượt",
                            style = typography.detailSemibold.copy(fontFeatureSettings = "tnum"),
                            color = dayTone,
                        )
                    }
                } else {
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(horizontal = 14.dp, vertical = 10.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(10.dp),
                    ) {
                        Box(
                            modifier = Modifier
                                .size(10.dp)
                                .clip(CircleShape)
                                .background(dayTone),
                        )
                        Text(
                            text = selectedDay.formattedDate,
                            style = typography.detailSemibold.copy(fontFeatureSettings = "tnum"),
                            color = colors.textPrimary,
                        )
                        Text(
                            text = scoreText,
                            style = typography.detailBold.copy(fontFeatureSettings = "tnum"),
                            color = dayTone,
                        )
                        Spacer(modifier = Modifier.weight(1f))
                        Text(
                            text = "${selectedDay.stat.checkinCount} lượt",
                            style = typography.captionMedium.copy(fontFeatureSettings = "tnum"),
                            color = colors.textSecondary,
                        )
                    }
                }
            }
        }

        Box(
            modifier = Modifier
                .fillMaxWidth()
                .semantics(mergeDescendants = true) {
                    contentDescription = "Biểu đồ xu hướng cảm xúc trung bình theo ngày gồm ${computedDays.size} ngày đạt ngưỡng"
                    if (selectedDay != null) {
                        stateDescription = "Đang chọn ngày ${selectedDay.formattedDate}: ${formatVietnameseDecimal(selectedDay.stat.avgMood)} trên 5, ${selectedDay.stat.checkinCount} lượt"
                    }
                    if (computedDays.size >= 2) {
                        val actions = mutableListOf<CustomAccessibilityAction>()
                        if (selectedIndex > 0) {
                            actions.add(
                                CustomAccessibilityAction("Xem ngày trước") {
                                    selectedDate = computedDays[selectedIndex - 1].stat.date
                                    true
                                },
                            )
                        }
                        if (selectedIndex < computedDays.lastIndex) {
                            actions.add(
                                CustomAccessibilityAction("Xem ngày sau") {
                                    selectedDate = computedDays[selectedIndex + 1].stat.date
                                    true
                                },
                            )
                        }
                        customActions = actions
                    }
                },
        ) {
            MoodTrendLineCanvas(
                days = computedDays,
                selectedDate = selectedDay?.stat?.date,
                onSelectDate = { tappedDate ->
                    if (selectedDate != tappedDate) {
                        AppHaptics.selection(view)
                        selectedDate = tappedDate
                    }
                },
            )
        }

        FlowRow(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.spacedBy(12.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            for (item in legendItems) {
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    Box(
                        modifier = Modifier
                            .size(9.dp)
                            .clip(CircleShape)
                            .background(item.color)
                            .semantics { hideFromAccessibility() },
                    )
                    Text(
                        text = item.label,
                        style = typography.caption,
                        color = colors.textSecondary,
                    )
                }
            }
        }

        if (hasDateGaps) {
            Text(
                text = "Đường nét đứt nối các ngày cách quãng chưa đủ ngưỡng hiển thị.",
                style = typography.caption,
                color = colors.textTertiary,
            )
        }

        HorizontalDivider(color = colors.cardStroke)

        Column(
            modifier = Modifier.fillMaxWidth(),
            verticalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            Text(
                text = "Chi tiết theo ngày",
                style = typography.detailSemibold,
                color = colors.textSecondary,
            )

            for (day in initialDays) {
                val isSelected = day.stat.date == selectedDay?.stat?.date
                MoodDailyBreakdownRow(
                    day = day,
                    isSelected = isSelected,
                    isAccessibilityFontScale = isAccessibilityFontScale,
                    onClick = {
                        AppHaptics.selection(view)
                        selectedDate = day.stat.date
                    },
                )
            }

            if (isCollapsible) {
                AnimatedVisibility(
                    visible = showAllDays,
                    enter = enterTransition,
                    exit = exitTransition,
                ) {
                    Column(
                        modifier = Modifier.fillMaxWidth(),
                        verticalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        for (day in overflowDays) {
                            val isSelected = day.stat.date == selectedDay?.stat?.date
                            MoodDailyBreakdownRow(
                                day = day,
                                isSelected = isSelected,
                                isAccessibilityFontScale = isAccessibilityFontScale,
                                onClick = {
                                    AppHaptics.selection(view)
                                    selectedDate = day.stat.date
                                },
                            )
                        }
                    }
                }

                val remainingCount = overflowDays.size
                Box(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(top = 6.dp),
                    contentAlignment = Alignment.Center,
                ) {
                    SecondaryCapsuleButton(
                        text = if (showAllDays) {
                            "Thu gọn"
                        } else {
                            "Xem thêm ($remainingCount ngày)"
                        },
                        onClick = {
                            AppHaptics.selection(view)
                            showAllDays = !showAllDays
                        },
                    )
                }
            }
        }
    }
}

@Composable
private fun MoodTrendLineCanvas(
    days: StableList<ComputedMoodDay>,
    selectedDate: String?,
    onSelectDate: (String) -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val currentOnSelectDate by rememberUpdatedState(onSelectDate)
    val currentDays by rememberUpdatedState(days)
    val currentSelectedDate = rememberUpdatedState(selectedDate)

    val temporalMeta = remember(days) {
        val allParsed = days.all { day -> day.dateEpochMillis != null }
        val firstMillis = days.firstOrNull()?.dateEpochMillis ?: 0L
        val lastMillis = days.lastOrNull()?.dateEpochMillis ?: firstMillis
        val hasSpan = days.size > 1 && allParsed && lastMillis > firstMillis
        Triple(hasSpan, firstMillis, (lastMillis - firstMillis).coerceAtLeast(1L))
    }

    fun normalizedXForIndex(index: Int, list: List<ComputedMoodDay>): Float {
        if (list.size <= 1) {
            return 0.5f
        }
        val (hasSpan, firstMillis, spanMillis) = temporalMeta
        if (hasSpan) {
            val itemMillis = list[index].dateEpochMillis ?: firstMillis
            return ((itemMillis - firstMillis).toDouble() / spanMillis.toDouble())
                .toFloat()
                .coerceIn(0f, 1f)
        }
        return index.toFloat() / (list.size - 1).toFloat()
    }

    val chartDrawModifier = remember(days, colors, temporalMeta) {
        Modifier.drawWithCache {
            val horizontalPadding = 12.dp.toPx()
            val verticalPadding = 14.dp.toPx()
            val plotLeft = horizontalPadding
            val plotRight = (size.width - horizontalPadding).coerceAtLeast(plotLeft + 1f)
            val plotWidth = (plotRight - plotLeft).coerceAtLeast(1f)
            val plotTop = verticalPadding
            val plotBottom = (size.height - verticalPadding).coerceAtLeast(plotTop + 1f)
            val plotHeight = (plotBottom - plotTop).coerceAtLeast(1f)

            fun yForMood(avgMood: Double): Float {
                val clamped = avgMood.coerceIn(1.0, 5.0)
                val ratio = ((clamped - 1.0) / 4.0).toFloat()
                return plotBottom - ratio * plotHeight
            }

            val dashedEffect = PathEffect.dashPathEffect(floatArrayOf(10f, 10f), 0f)
            val regularGridStrokeWidth = 1.dp.toPx()
            val midGridStrokeWidth = 1.5.dp.toPx()
            val gridLineYs = FloatArray(5) { levelIndex -> yForMood((levelIndex + 1).toDouble()) }

            val pointOffsets = ArrayList<Offset>(days.size)
            val pointColors = ArrayList<Color>(days.size)
            for (index in days.indices) {
                val x = plotLeft + normalizedXForIndex(index, days) * plotWidth
                val y = yForMood(days[index].stat.avgMood)
                pointOffsets.add(Offset(x, y))
                pointColors.add(analyticsMoodToneColor(days[index].stat.avgMood, colors))
            }

            val segments = ArrayList<MutableList<Int>>()
            val gapBridges = ArrayList<Pair<Offset, Offset>>()
            for (index in days.indices) {
                if (index == 0) {
                    segments.add(mutableListOf(index))
                } else {
                    val previousEpochMillis = days[index - 1].dateEpochMillis
                    val currentEpochMillis = days[index].dateEpochMillis
                    val hasGap = previousEpochMillis != null &&
                        currentEpochMillis != null &&
                        currentEpochMillis - previousEpochMillis > (ANALYTICS_ONE_DAY_MILLIS * 1.5).toLong()
                    if (hasGap) {
                        gapBridges.add(pointOffsets[index - 1] to pointOffsets[index])
                        segments.add(mutableListOf(index))
                    } else {
                        segments.last().add(index)
                    }
                }
            }

            val areaBrush = Brush.verticalGradient(
                colors = listOf(
                    colors.accent.copy(alpha = 0.22f),
                    colors.accent.copy(alpha = 0.02f),
                ),
                startY = plotTop,
                endY = plotBottom,
            )
            val lineStroke = Stroke(
                width = 2.75.dp.toPx(),
                cap = StrokeCap.Round,
                join = StrokeJoin.Round,
            )

            val areaPaths = ArrayList<Path>(segments.size)
            val linePaths = ArrayList<Path>(segments.size)
            for (segment in segments) {
                if (segment.size < 2) {
                    continue
                }
                val firstOffset = pointOffsets[segment.first()]
                val areaPath = Path().apply {
                    moveTo(firstOffset.x, plotBottom)
                    lineTo(firstOffset.x, firstOffset.y)
                    for (position in 1 until segment.size) {
                        val nextOffset = pointOffsets[segment[position]]
                        lineTo(nextOffset.x, nextOffset.y)
                    }
                    val lastOffset = pointOffsets[segment.last()]
                    lineTo(lastOffset.x, plotBottom)
                    close()
                }
                areaPaths.add(areaPath)

                val linePath = Path().apply {
                    moveTo(firstOffset.x, firstOffset.y)
                    for (position in 1 until segment.size) {
                        val nextOffset = pointOffsets[segment[position]]
                        lineTo(nextOffset.x, nextOffset.y)
                    }
                }
                linePaths.add(linePath)
            }

            val gapStrokeWidth = 1.75.dp.toPx()
            val gapBridgeColor = colors.accent.copy(alpha = 0.45f)
            val baseRadius = when {
                days.size > 45 -> 3.dp.toPx()
                days.size > 20 -> 4.dp.toPx()
                else -> 5.dp.toPx()
            }
            val strokeRingWidth = if (days.size > 45) 1.25.dp.toPx() else 2.dp.toPx()
            val selectedPointRingRadius = baseRadius + 6.dp.toPx()
            val activeOuterRadius = baseRadius + 2.dp.toPx()
            val selectionLineStrokeWidth = 1.5.dp.toPx()

            onDrawBehind {
                for (levelIndex in gridLineYs.indices) {
                    val lineY = gridLineYs[levelIndex]
                    val isMiddleLevel = levelIndex == 2
                    drawLine(
                        color = colors.cardStroke,
                        start = Offset(plotLeft, lineY),
                        end = Offset(plotRight, lineY),
                        strokeWidth = if (isMiddleLevel) midGridStrokeWidth else regularGridStrokeWidth,
                        pathEffect = if (isMiddleLevel) dashedEffect else null,
                    )
                }

                for (pathIndex in areaPaths.indices) {
                    drawPath(path = areaPaths[pathIndex], brush = areaBrush)
                    drawPath(
                        path = linePaths[pathIndex],
                        color = colors.accent,
                        style = lineStroke,
                    )
                }

                for (bridgeIndex in gapBridges.indices) {
                    val bridge = gapBridges[bridgeIndex]
                    drawLine(
                        color = gapBridgeColor,
                        start = bridge.first,
                        end = bridge.second,
                        strokeWidth = gapStrokeWidth,
                        pathEffect = dashedEffect,
                    )
                }

                val activeDate = currentSelectedDate.value
                for (index in days.indices) {
                    val point = pointOffsets[index]
                    val pointColor = pointColors[index]
                    val isActive = days[index].stat.date == activeDate
                    if (isActive) {
                        drawLine(
                            color = pointColor.copy(alpha = 0.35f),
                            start = Offset(point.x, plotTop),
                            end = Offset(point.x, plotBottom),
                            strokeWidth = selectionLineStrokeWidth,
                            pathEffect = dashedEffect,
                        )
                        drawCircle(
                            color = pointColor.copy(alpha = 0.24f),
                            radius = selectedPointRingRadius,
                            center = point,
                        )
                    }
                    val outerRadius = if (isActive) activeOuterRadius else baseRadius
                    drawCircle(
                        color = colors.cardBackground,
                        radius = outerRadius + strokeRingWidth,
                        center = point,
                    )
                    drawCircle(
                        color = pointColor,
                        radius = outerRadius,
                        center = point,
                    )
                }
            }
        }
    }

    val middleDay = remember(days) {
        if (days.size >= 3) days[days.size / 2] else null
    }

    Column(
        modifier = modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .height(210.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            Column(
                modifier = Modifier
                    .fillMaxHeight()
                    .width(20.dp)
                    .padding(vertical = 8.dp)
                    .semantics { hideFromAccessibility() },
                verticalArrangement = Arrangement.SpaceBetween,
                horizontalAlignment = Alignment.End,
            ) {
                for (level in 5 downTo 1) {
                    Text(
                        text = level.toString(),
                        style = typography.caption2.copy(fontFeatureSettings = "tnum"),
                        color = colors.textTertiary,
                    )
                }
            }

            Box(
                modifier = Modifier
                    .weight(1f)
                    .fillMaxHeight(),
            ) {
                Spacer(
                    modifier = Modifier
                        .fillMaxSize()
                        .pointerInput(days) {
                            detectTapGestures { tapOffset ->
                                val list = currentDays
                                if (list.isEmpty()) {
                                    return@detectTapGestures
                                }
                                val horizontalPadding = 12.dp.toPx()
                                val plotWidth = (size.width - horizontalPadding * 2f).coerceAtLeast(1f)
                                var nearestDay = list.first()
                                var bestDistance = Float.MAX_VALUE
                                for (index in list.indices) {
                                    val pointX = horizontalPadding + normalizedXForIndex(index, list) * plotWidth
                                    val distance = abs(tapOffset.x - pointX)
                                    if (distance < bestDistance) {
                                        bestDistance = distance
                                        nearestDay = list[index]
                                    }
                                }
                                currentOnSelectDate(nearestDay.stat.date)
                            }
                        }
                        .then(chartDrawModifier),
                )
            }
        }

        if (days.isNotEmpty()) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(start = 28.dp, end = 6.dp)
                    .semantics { hideFromAccessibility() },
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(
                    text = days.first().shortDateLabel,
                    style = typography.caption2.copy(fontFeatureSettings = "tnum"),
                    color = colors.textTertiary,
                )
                if (middleDay != null) {
                    Text(
                        text = middleDay.shortDateLabel,
                        style = typography.caption2.copy(fontFeatureSettings = "tnum"),
                        color = colors.textTertiary,
                    )
                }
                if (days.size > 1) {
                    Text(
                        text = days.last().shortDateLabel,
                        style = typography.caption2.copy(fontFeatureSettings = "tnum"),
                        color = colors.textTertiary,
                    )
                }
            }
        }
    }
}

@Composable
private fun MoodDailyBreakdownRow(
    day: ComputedMoodDay,
    isSelected: Boolean,
    isAccessibilityFontScale: Boolean,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val reduceMotion = LocalReduceMotion.current
    val density = LocalDensity.current
    val useStackedRow = isAccessibilityFontScale || density.fontScale >= ANALYTICS_COMPACT_FONT_SCALE
    val toneColor = analyticsMoodToneColor(day.stat.avgMood, colors)
    val animatedFillState = animateFloatAsState(
        targetValue = day.fillFraction.coerceIn(0.06f, 1f),
        animationSpec = AppMotion.motionSpec(AppMotion.gentleSpring(), reduceMotion),
        label = "moodDailyBarFill",
    )
    val formattedAvg = formatVietnameseDecimal(day.stat.avgMood)
    val scoreText = "$formattedAvg / 5"
    val rowShape = RoundedCornerShape(AppLayout.inputCornerRadius)

    Surface(
        onClick = onClick,
        modifier = modifier
            .fillMaxWidth()
            .defaultMinSize(minHeight = AppLayout.minTouchTarget)
            .semantics(mergeDescendants = true) {
                role = Role.Button
                selected = isSelected
                contentDescription = "Ngày ${day.formattedDate}: trung bình $formattedAvg trên 5, ${day.stat.checkinCount} lượt ghi nhận"
            },
        shape = rowShape,
        color = if (isSelected) toneColor.copy(alpha = 0.12f) else colors.inputBackground,
        border = BorderStroke(
            width = 1.dp,
            color = if (isSelected) toneColor.copy(alpha = 0.45f) else Color.Transparent,
        ),
    ) {
        if (useStackedRow) {
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 12.dp, vertical = 10.dp),
                verticalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.SpaceBetween,
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Text(
                        text = day.formattedDate,
                        style = typography.detailSemibold.copy(fontFeatureSettings = "tnum"),
                        color = colors.textPrimary,
                    )
                    Text(
                        text = "$scoreText · ${day.stat.checkinCount} lượt",
                        style = typography.captionSemibold.copy(fontFeatureSettings = "tnum"),
                        color = toneColor,
                    )
                }
                HorizontalMetricBar(
                    fractionProvider = { animatedFillState.value },
                    fillColor = toneColor,
                )
            }
        } else {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 12.dp, vertical = 10.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                Text(
                    text = day.formattedDate,
                    style = typography.captionSemibold.copy(fontFeatureSettings = "tnum"),
                    color = colors.textPrimary,
                    modifier = Modifier.widthIn(min = 76.dp),
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                HorizontalMetricBar(
                    fractionProvider = { animatedFillState.value },
                    fillColor = toneColor,
                    modifier = Modifier.weight(1f),
                )
                Text(
                    text = scoreText,
                    style = typography.captionBold.copy(fontFeatureSettings = "tnum"),
                    color = toneColor,
                    maxLines = 1,
                )
                Text(
                    text = "${day.stat.checkinCount} lượt",
                    style = typography.caption.copy(fontFeatureSettings = "tnum"),
                    color = colors.textSecondary,
                    maxLines = 1,
                )
            }
        }
    }
}

@Composable
private fun HorizontalMetricBar(
    fractionProvider: () -> Float,
    fillColor: Color,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors

    Canvas(
        modifier = modifier
            .fillMaxWidth()
            .height(8.dp)
            .semantics { hideFromAccessibility() },
    ) {
        val clamped = fractionProvider().coerceIn(0f, 1f)
        val radius = CornerRadius(size.height * 0.5f, size.height * 0.5f)
        drawRoundRect(
            color = colors.pillTrackBackground,
            topLeft = Offset.Zero,
            size = size,
            cornerRadius = radius,
        )
        if (clamped > 0f) {
            val fillWidth = max(size.height, size.width * clamped).coerceAtMost(size.width)
            drawRoundRect(
                color = fillColor,
                topLeft = Offset.Zero,
                size = Size(fillWidth, size.height),
                cornerRadius = radius,
            )
        }
    }
}

@Composable
private fun HeatmapBreakdownCollection(
    heatmap: SchoolHeatmap,
    isWideLayout: Boolean,
    modifier: Modifier = Modifier,
) {
    val locationBuckets = remember(heatmap.byLocation) { StableList(heatmap.byLocation) }
    val timeBuckets = remember(heatmap.byTimeBucket) { StableList(heatmap.byTimeBucket) }
    val categoryBuckets = remember(heatmap.byCategory) { StableList(heatmap.byCategory) }
    if (isWideLayout) {
        Column(
            modifier = modifier.fillMaxWidth(),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                HeatmapDimensionCard(
                    title = "Theo địa điểm",
                    iconRes = R.drawable.ic_keben_info,
                    buckets = locationBuckets,
                    totalCases = heatmap.totalCases,
                    formatLabel = StaffPortalHelpers::heatmapLocationLabel,
                    emptyText = "Chưa có địa điểm đạt ngưỡng (≥ 3 vụ việc và ≥ 3 người gửi).",
                    modifier = Modifier.weight(1f),
                )
                HeatmapDimensionCard(
                    title = "Theo khung giờ",
                    iconRes = R.drawable.ic_keben_clock,
                    buckets = timeBuckets,
                    totalCases = heatmap.totalCases,
                    formatLabel = StaffPortalHelpers::heatmapTimeBucketLabel,
                    emptyText = "Chưa có khung giờ đạt ngưỡng (≥ 3 vụ việc và ≥ 3 người gửi).",
                    modifier = Modifier.weight(1f),
                )
            }
            HeatmapDimensionCard(
                title = "Theo loại sự việc",
                iconRes = R.drawable.ic_keben_warning,
                buckets = categoryBuckets,
                totalCases = heatmap.totalCases,
                formatLabel = StaffPortalHelpers::staffCategoryLabel,
                emptyText = "Chưa có loại sự việc đạt ngưỡng (≥ 3 vụ việc và ≥ 3 người gửi).",
                modifier = Modifier.fillMaxWidth(),
            )
        }
    } else {
        Column(
            modifier = modifier.fillMaxWidth(),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            HeatmapDimensionCard(
                title = "Theo địa điểm",
                iconRes = R.drawable.ic_keben_info,
                buckets = locationBuckets,
                totalCases = heatmap.totalCases,
                formatLabel = StaffPortalHelpers::heatmapLocationLabel,
                emptyText = "Chưa có địa điểm đạt ngưỡng (≥ 3 vụ việc và ≥ 3 người gửi).",
            )
            HeatmapDimensionCard(
                title = "Theo khung giờ",
                iconRes = R.drawable.ic_keben_clock,
                buckets = timeBuckets,
                totalCases = heatmap.totalCases,
                formatLabel = StaffPortalHelpers::heatmapTimeBucketLabel,
                emptyText = "Chưa có khung giờ đạt ngưỡng (≥ 3 vụ việc và ≥ 3 người gửi).",
            )
            HeatmapDimensionCard(
                title = "Theo loại sự việc",
                iconRes = R.drawable.ic_keben_warning,
                buckets = categoryBuckets,
                totalCases = heatmap.totalCases,
                formatLabel = StaffPortalHelpers::staffCategoryLabel,
                emptyText = "Chưa có loại sự việc đạt ngưỡng (≥ 3 vụ việc và ≥ 3 người gửi).",
            )
        }
    }
}

@Composable
private fun HeatmapDimensionCard(
    title: String,
    iconRes: Int,
    buckets: StableList<HeatmapBucket>,
    totalCases: Int,
    formatLabel: (String) -> String,
    emptyText: String,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val reduceMotion = LocalReduceMotion.current
    val maxCount = remember(buckets) {
        buckets.maxOfOrNull { bucket -> bucket.count } ?: 0
    }

    Surface(
        modifier = modifier.fillMaxWidth(),
        shape = RoundedCornerShape(AppLayout.innerCornerRadius),
        color = colors.inputBackground,
        border = BorderStroke(1.dp, colors.cardStroke),
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(14.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Icon(
                    painter = painterResource(id = iconRes),
                    contentDescription = null,
                    tint = colors.accentText,
                    modifier = Modifier.size(16.dp),
                )
                Text(
                    text = title,
                    style = typography.detailSemibold,
                    color = colors.textPrimary,
                    modifier = Modifier
                        .weight(1f)
                        .semantics { heading() },
                )
                Text(
                    text = "${buckets.size} nhóm ≥ 3",
                    style = typography.captionMedium.copy(fontFeatureSettings = "tnum"),
                    color = colors.textSecondary,
                )
            }

            if (buckets.isEmpty()) {
                Text(
                    text = emptyText,
                    style = typography.caption,
                    color = colors.textSecondary,
                )
            } else {
                Column(
                    modifier = Modifier.fillMaxWidth(),
                    verticalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    buckets.forEachIndexed { index, bucket ->
                        val label = formatLabel(bucket.key)
                        val sharePercent = computeSharePercentage(bucket.count, totalCases)
                        val targetBarFraction = if (maxCount > 0) {
                            (0.08f + (bucket.count.toFloat() / maxCount.toFloat()) * 0.92f)
                                .coerceIn(0.08f, 1f)
                        } else {
                            0f
                        }
                        val animatedFractionState = animateFloatAsState(
                            targetValue = targetBarFraction,
                            animationSpec = AppMotion.motionSpec(AppMotion.gentleSpring(), reduceMotion),
                            label = "heatmapBarFraction",
                        )
                        val isTopHotspot = index == 0
                        val barColor = if (isTopHotspot) colors.laneOrange else colors.accent

                        Column(
                            modifier = Modifier
                                .fillMaxWidth()
                                .semantics(mergeDescendants = true) {
                                    contentDescription = "$label: ${bucket.count} vụ việc, chiếm $sharePercent phần trăm"
                                },
                            verticalArrangement = Arrangement.spacedBy(5.dp),
                        ) {
                            Row(
                                modifier = Modifier.fillMaxWidth(),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(8.dp),
                            ) {
                                Text(
                                    text = label,
                                    style = if (isTopHotspot) typography.detailSemibold else typography.detail,
                                    color = colors.textPrimary,
                                    maxLines = 2,
                                    overflow = TextOverflow.Ellipsis,
                                    modifier = Modifier.weight(1f),
                                )
                                Text(
                                    text = "${bucket.count} vụ việc ($sharePercent%)",
                                    style = typography.captionSemibold.copy(fontFeatureSettings = "tnum"),
                                    color = if (isTopHotspot) colors.laneOrange else colors.textSecondary,
                                    maxLines = 1,
                                )
                            }
                            HorizontalMetricBar(
                                fractionProvider = { animatedFractionState.value },
                                fillColor = barColor,
                            )
                        }
                    }
                }
            }
        }
    }
}

private suspend fun <T> runAnalyticsRequest(
    appState: AppState,
    session: AuthSession,
    operation: suspend (AuthSession) -> T,
): T {
    return if (appState.currentSession != null) {
        appState.authorized(operation)
    } else {
        operation(session)
    }
}

private fun analyticsMoodToneColor(
    avgMood: Double,
    colors: KeBenColors,
): Color = when {
    avgMood >= 3.8 -> colors.laneGreen
    avgMood >= 2.8 -> colors.accentText
    avgMood >= 2.0 -> colors.laneYellow
    else -> colors.laneOrange
}

private fun formatVietnameseDecimal(value: Double): String =
    String.format(Locale.ROOT, "%.1f", value).replace('.', ',')

private fun analyticsMoodToneLabel(avgMood: Double): String = when {
    avgMood >= 3.8 -> "Tích cực"
    avgMood >= 2.8 -> "Ổn định"
    avgMood >= 2.0 -> "Cần chú ý"
    else -> "Thấp"
}

private fun computeSharePercentage(count: Int, total: Int): Int {
    if (total <= 0) {
        return 0
    }
    return floor((count.toDouble() / total.toDouble()) * 100.0 + 0.5).toInt()
}

private fun parseAnalyticsDateEpochMillis(raw: String): Long? {
    val trimmed = raw.trim()
    if (trimmed.isEmpty()) {
        return null
    }
    val localDate = try {
        LocalDate.parse(trimmed)
    } catch (_: DateTimeParseException) {
        null
    }
    if (localDate != null) {
        return localDate.atStartOfDay(OccurredAtFormatter.vietnamZone).toInstant().toEpochMilli()
    }
    return CaseTextFormat.parseTimestamp(trimmed)?.toEpochMilli()
}

private fun formatAnalyticsDateFull(raw: String): String {
    val trimmed = raw.trim()
    if (trimmed.isEmpty()) {
        return "—"
    }
    val localDate = try {
        LocalDate.parse(trimmed)
    } catch (_: DateTimeParseException) {
        null
    }
    if (localDate != null) {
        return analyticsShortDateFormatter.format(localDate)
    }
    val instant = CaseTextFormat.parseTimestamp(trimmed) ?: return trimmed
    return analyticsShortDateFormatter.format(instant.atZone(OccurredAtFormatter.vietnamZone))
}

private fun formatAnalyticsDateShort(raw: String): String {
    val trimmed = raw.trim()
    if (trimmed.isEmpty()) {
        return "—"
    }
    val localDate = try {
        LocalDate.parse(trimmed)
    } catch (_: DateTimeParseException) {
        null
    }
    if (localDate != null) {
        return analyticsShortMonthDayFormatter.format(localDate)
    }
    val instant = CaseTextFormat.parseTimestamp(trimmed) ?: return trimmed
    return analyticsShortMonthDayFormatter.format(instant.atZone(OccurredAtFormatter.vietnamZone))
}

private fun launchAnalyticsShareIntent(
    context: Context,
    file: File,
    mimeType: String,
    subject: String,
    chooserTitle: String,
) {
    val uri = FileProvider.getUriForFile(
        context,
        "${context.packageName}.fileprovider",
        file,
    )
    val shareIntent = Intent(Intent.ACTION_SEND).apply {
        type = mimeType
        putExtra(Intent.EXTRA_STREAM, uri)
        putExtra(Intent.EXTRA_SUBJECT, subject)
        clipData = ClipData.newUri(context.contentResolver, file.name, uri)
        addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
    }
    val chooserIntent = Intent.createChooser(shareIntent, chooserTitle).apply {
        if (context !is Activity) {
            addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        }
    }
    context.startActivity(chooserIntent)
}

private fun writeAnalyticsSummaryPdf(
    context: Context,
    targetFile: File,
    schoolLabel: String,
    days: Int,
    moodSummary: SchoolMoodSummary?,
    moodTotals: MoodTotalsSummary,
    heatmap: SchoolHeatmap?,
    includeHeatmap: Boolean,
) {
    val regularTypeface = runCatching {
        ResourcesCompat.getFont(context, R.font.google_sans_regular)
    }.getOrNull() ?: Typeface.DEFAULT
    val semiBoldTypeface = runCatching {
        ResourcesCompat.getFont(context, R.font.google_sans_semibold)
    }.getOrNull() ?: Typeface.DEFAULT_BOLD
    val boldTypeface = runCatching {
        ResourcesCompat.getFont(context, R.font.google_sans_bold)
    }.getOrNull() ?: Typeface.DEFAULT_BOLD

    val titlePaint = TextPaint(Paint.ANTI_ALIAS_FLAG).apply {
        textSize = 18f
        color = AndroidColor.rgb(17, 19, 24)
        typeface = boldTypeface
    }
    val sectionPaint = TextPaint(Paint.ANTI_ALIAS_FLAG).apply {
        textSize = 13.5f
        color = AndroidColor.rgb(10, 92, 219)
        typeface = boldTypeface
    }
    val subheadingPaint = TextPaint(Paint.ANTI_ALIAS_FLAG).apply {
        textSize = 11.5f
        color = AndroidColor.rgb(17, 19, 24)
        typeface = semiBoldTypeface
    }
    val bodyPaint = TextPaint(Paint.ANTI_ALIAS_FLAG).apply {
        textSize = 10.5f
        color = AndroidColor.rgb(38, 41, 46)
        typeface = regularTypeface
    }
    val mutedPaint = TextPaint(Paint.ANTI_ALIAS_FLAG).apply {
        textSize = 9.5f
        color = AndroidColor.rgb(92, 97, 107)
        typeface = regularTypeface
    }
    val dividerPaint = Paint(Paint.ANTI_ALIAS_FLAG).apply {
        color = AndroidColor.rgb(218, 222, 230)
        strokeWidth = 0.8f
        style = Paint.Style.STROKE
    }
    val trackPaint = Paint(Paint.ANTI_ALIAS_FLAG).apply {
        color = AndroidColor.rgb(236, 239, 245)
        style = Paint.Style.FILL
    }
    val fillPaint = Paint(Paint.ANTI_ALIAS_FLAG).apply {
        color = AndroidColor.rgb(10, 92, 219)
        style = Paint.Style.FILL
    }

    val document = PdfDocument()
    var currentPage: PdfDocument.Page? = null
    var currentCanvas: AndroidCanvas? = null
    var pageNumber = 0
    var cursorY = ANALYTICS_PDF_MARGIN

    fun startNewPage() {
        currentPage?.let { activePage ->
            document.finishPage(activePage)
        }
        pageNumber += 1
        val pageInfo = PdfDocument.PageInfo.Builder(
            ANALYTICS_PDF_PAGE_WIDTH,
            ANALYTICS_PDF_PAGE_HEIGHT,
            pageNumber,
        ).create()
        val page = document.startPage(pageInfo)
        page.canvas.drawColor(AndroidColor.WHITE)
        currentPage = page
        currentCanvas = page.canvas
        cursorY = ANALYTICS_PDF_MARGIN
    }

    fun ensureSpace(neededHeight: Float) {
        if (currentCanvas == null || (cursorY > ANALYTICS_PDF_MARGIN && cursorY + neededHeight > ANALYTICS_PDF_BOTTOM_LIMIT)) {
            startNewPage()
        }
    }

    fun drawTextLine(
        text: String,
        paint: TextPaint,
        spacingAfter: Float = 5f,
    ) {
        val layout = StaticLayout.Builder
            .obtain(text, 0, text.length, paint, ANALYTICS_PDF_CONTENT_WIDTH)
            .setAlignment(Layout.Alignment.ALIGN_NORMAL)
            .setLineSpacing(2f, 1f)
            .setIncludePad(false)
            .build()
        val height = layout.height.toFloat()
        ensureSpace(height + spacingAfter)
        val canvas = currentCanvas ?: return
        canvas.withTranslation(x = ANALYTICS_PDF_MARGIN, y = cursorY) {
            layout.draw(this)
        }
        cursorY += height + spacingAfter
    }

    fun drawDivider(spacingAfter: Float = 12f) {
        ensureSpace(spacingAfter + 2f)
        val canvas = currentCanvas ?: return
        canvas.drawLine(
            ANALYTICS_PDF_MARGIN,
            cursorY,
            ANALYTICS_PDF_MARGIN + ANALYTICS_PDF_CONTENT_WIDTH,
            cursorY,
            dividerPaint,
        )
        cursorY += spacingAfter
    }

    fun drawHeatmapDimensionToPdf(
        heading: String,
        buckets: List<HeatmapBucket>,
        totalCases: Int,
        labelFormatter: (String) -> String,
    ) {
        drawTextLine(heading, subheadingPaint, spacingAfter = 4f)
        if (buckets.isEmpty()) {
            drawTextLine("Chưa có nhóm đạt ngưỡng (≥ 3 vụ việc và ≥ 3 người gửi).", mutedPaint, spacingAfter = 8f)
            return
        }
        val maxCount = buckets.maxOfOrNull { bucket -> bucket.count } ?: 1
        for (bucket in buckets) {
            val share = computeSharePercentage(bucket.count, totalCases)
            val label = labelFormatter(bucket.key)
            drawTextLine(
                text = "• $label: ${bucket.count} vụ việc ($share%)",
                paint = bodyPaint,
                spacingAfter = 3f,
            )
            ensureSpace(10f)
            val canvas = currentCanvas ?: return
            val barWidth = ANALYTICS_PDF_CONTENT_WIDTH * 0.65f
            val fillWidth = (barWidth * (bucket.count.toFloat() / maxCount.toFloat())).coerceAtLeast(6f)
            val trackRect = RectF(ANALYTICS_PDF_MARGIN + 10f, cursorY, ANALYTICS_PDF_MARGIN + 10f + barWidth, cursorY + 5f)
            val fillRect = RectF(ANALYTICS_PDF_MARGIN + 10f, cursorY, ANALYTICS_PDF_MARGIN + 10f + fillWidth, cursorY + 5f)
            canvas.drawRoundRect(trackRect, 2.5f, 2.5f, trackPaint)
            canvas.drawRoundRect(fillRect, 2.5f, 2.5f, fillPaint)
            cursorY += 10f
        }
        cursorY += 4f
    }

    try {
        startNewPage()
        val exportTimestamp = analyticsExportTimestampFormatter.format(Instant.now())
        drawTextLine("BÁO CÁO THỐNG KÊ ẨN DANH · KỀ BÊN", titlePaint, spacingAfter = 6f)
        drawTextLine("Trường: $schoolLabel", subheadingPaint, spacingAfter = 2f)
        drawTextLine("Chu kỳ thống kê: $days ngày gần nhất · Ngày xuất: $exportTimestamp", mutedPaint, spacingAfter = 2f)
        drawTextLine(
            "Dữ liệu đã áp dụng bảo vệ ẩn danh K-anonymity; không chứa thông tin định danh cá nhân học sinh.",
            mutedPaint,
            spacingAfter = 10f,
        )
        drawDivider()

        drawTextLine("1. CẢM XÚC HỌC SINH THEO NGÀY", sectionPaint, spacingAfter = 6f)
        if (moodSummary == null) {
            drawTextLine("Chưa có dữ liệu cảm xúc.", mutedPaint, spacingAfter = 10f)
        } else if (!moodSummary.sufficientSample) {
            drawTextLine(
                "Chưa đủ ngưỡng ẩn danh (cần tối thiểu ${moodSummary.minStudents.coerceAtLeast(1)} học sinh tham gia).",
                mutedPaint,
                spacingAfter = 10f,
            )
        } else {
            val avgDisplay = moodTotals.weightedAverage?.let { avg ->
                "${formatVietnameseDecimal(avg)} / 5"
            } ?: "—"
            drawTextLine(
                "Học sinh tham gia: ${moodSummary.uniqueStudents ?: 0} · Điểm trung bình: $avgDisplay · Tổng lượt ghi nhận: ${moodTotals.totalCheckins}",
                subheadingPaint,
                spacingAfter = 8f,
            )
            if (moodSummary.daily.isEmpty()) {
                drawTextLine(
                    "Chưa có ngày nào đạt ngưỡng tối thiểu 3 học sinh ghi nhận.",
                    mutedPaint,
                    spacingAfter = 10f,
                )
            } else {
                drawTextLine("Ngày | Điểm trung bình | Mức độ | Lượt ghi nhận", subheadingPaint, spacingAfter = 4f)
                for (day in moodSummary.daily) {
                    val dateText = formatAnalyticsDateFull(day.date)
                    val scoreText = "${formatVietnameseDecimal(day.avgMood)} / 5"
                    val toneLabel = analyticsMoodToneLabel(day.avgMood)
                    drawTextLine(
                        "$dateText  ·  $scoreText ($toneLabel)  ·  ${day.checkinCount} lượt",
                        bodyPaint,
                        spacingAfter = 3f,
                    )
                }
                cursorY += 6f
            }
        }

        if (includeHeatmap) {
            drawDivider()
            drawTextLine("2. BẢN ĐỒ ĐIỂM NÓNG SỰ VIỆC TẠI TRƯỜNG", sectionPaint, spacingAfter = 6f)
            if (heatmap == null) {
                drawTextLine("Chưa có dữ liệu sự việc.", mutedPaint, spacingAfter = 8f)
            } else if (!heatmap.sufficientSample) {
                drawTextLine(
                    "Chưa đủ ngưỡng ẩn danh (cần tối thiểu ${heatmap.minReporters.coerceAtLeast(1)} người gửi báo cáo khác nhau).",
                    mutedPaint,
                    spacingAfter = 8f,
                )
            } else {
                drawTextLine(
                    "Người gửi báo cáo: ${heatmap.distinctReporters} · Tổng số vụ việc: ${heatmap.totalCases}",
                    subheadingPaint,
                    spacingAfter = 8f,
                )
                drawHeatmapDimensionToPdf(
                    heading = "Theo địa điểm",
                    buckets = heatmap.byLocation,
                    totalCases = heatmap.totalCases,
                    labelFormatter = StaffPortalHelpers::heatmapLocationLabel,
                )
                drawHeatmapDimensionToPdf(
                    heading = "Theo khung giờ",
                    buckets = heatmap.byTimeBucket,
                    totalCases = heatmap.totalCases,
                    labelFormatter = StaffPortalHelpers::heatmapTimeBucketLabel,
                )
                drawHeatmapDimensionToPdf(
                    heading = "Theo loại sự việc",
                    buckets = heatmap.byCategory,
                    totalCases = heatmap.totalCases,
                    labelFormatter = StaffPortalHelpers::staffCategoryLabel,
                )
            }
        }

        currentPage?.let { activePage ->
            document.finishPage(activePage)
            currentPage = null
        }

        FileOutputStream(targetFile).use { outputStream ->
            document.writeTo(outputStream)
            outputStream.flush()
        }
    } finally {
        currentPage?.let { activePage ->
            runCatching { document.finishPage(activePage) }
        }
        document.close()
    }
}

private fun pruneStaleAnalyticsExports(exportDir: File) {
    val cutoffMillis = System.currentTimeMillis() - ANALYTICS_EXPORT_MAX_AGE_MS
    exportDir.listFiles()?.forEach { file ->
        if (file.isFile && file.lastModified() < cutoffMillis) {
            file.delete()
        }
    }
}
