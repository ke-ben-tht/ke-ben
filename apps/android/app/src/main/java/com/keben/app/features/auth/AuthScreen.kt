package com.keben.app.features.auth

import androidx.activity.BackEventCompat
import androidx.activity.compose.BackHandler
import androidx.activity.compose.PredictiveBackHandler
import androidx.annotation.DrawableRes
import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.EnterTransition
import androidx.compose.animation.ExitTransition
import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.FastOutSlowInEasing
import androidx.compose.animation.core.animateDpAsState
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInHorizontally
import androidx.compose.animation.slideInVertically
import androidx.compose.animation.slideOutHorizontally
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.consumeWindowInsets
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.ArrowBack
import androidx.compose.material.icons.outlined.Person
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.CenterAlignedTopAppBar
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBarDefaults
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.autofill.ContentType
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.graphics.vector.path
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.contentType
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.hideFromAccessibility
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.password
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.keben.app.R
import com.keben.app.app.AppState
import com.keben.app.app.ApplyWindowSecureFlag
import com.keben.app.core.design.AppAppearance
import com.keben.app.core.design.AppHaptics
import com.keben.app.core.design.AppLayout
import com.keben.app.core.design.AppMotion
import com.keben.app.core.design.KeBenTheme
import com.keben.app.core.design.LocalReduceMotion
import com.keben.app.core.design.NoticeBanner
import com.keben.app.core.design.ProminentCapsuleButton
import com.keben.app.core.design.ThemeModeQuickToggle
import com.keben.app.core.design.horizontalShake
import com.keben.app.features.onboarding.IntroScreen
import java.util.concurrent.atomic.AtomicBoolean
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers

enum class AuthMode {
    LOGIN,
    REGISTER,
}

private enum class LoginFocusField {
    USERNAME,
    PASSWORD,
}

private enum class RegisterFocusField {
    INVITE_CODE,
    USERNAME,
    DISPLAY_NAME,
    PASSWORD,
    CONFIRM_PASSWORD,
}

private const val accessibilityFontScaleThreshold = 1.5f
private const val minRegisterPasswordCodePoints = 6
private const val maxPasswordUtf8Bytes = 72
private val authFormMaxWidth = 460.dp
private val authCardCornerRadius = 16.dp
private val authRowMinHeight = 56.dp
private val authLeadingIconWidth = 22.dp
private val authLeadingIconSize = 20.dp
private val predictiveBackHorizontalShift = 24.dp
private val predictiveBackCornerRadius = 24.dp

@Composable
fun AuthScreen(
    appState: AppState,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val reduceMotion = LocalReduceMotion.current
    val density = LocalDensity.current
    val appearance by appState.appearance.collectAsStateWithLifecycle()
    val errorMessage by appState.errorMessage.collectAsStateWithLifecycle()
    val isNetworkError by appState.isNetworkError.collectAsStateWithLifecycle()
    val signingIn by appState.signingIn.collectAsStateWithLifecycle()

    var showsCredentials by rememberSaveable {
        mutableStateOf(appState.errorMessage.value != null)
    }
    var initialMode by rememberSaveable { mutableStateOf(AuthMode.LOGIN) }
    var credentialsEntryKey by rememberSaveable { mutableIntStateOf(0) }
    val predictiveBackProgress = remember { mutableFloatStateOf(0f) }
    val predictiveBackEdge = remember { mutableIntStateOf(BackEventCompat.EDGE_LEFT) }
    val predictiveBackShape = remember { RoundedCornerShape(predictiveBackCornerRadius) }

    ApplyWindowSecureFlag(
        enabled = showsCredentials,
        clearOnDispose = false,
    )

    LaunchedEffect(errorMessage) {
        if (errorMessage != null && !showsCredentials) {
            initialMode = AuthMode.LOGIN
            credentialsEntryKey += 1
            showsCredentials = true
        }
    }

    val navigateBackToIntro: () -> Unit = {
        if (!signingIn) {
            if (appState.errorMessage.value != null) {
                appState.clearError()
            }
            predictiveBackProgress.floatValue = 0f
            showsCredentials = false
        }
    }

    BackHandler(enabled = showsCredentials && signingIn) {}

    PredictiveBackHandler(enabled = showsCredentials && !signingIn) { progressFlow ->
        try {
            progressFlow.collect { backEvent ->
                predictiveBackProgress.floatValue = backEvent.progress
                predictiveBackEdge.intValue = backEvent.swipeEdge
            }
            navigateBackToIntro()
        } catch (cancellation: CancellationException) {
            predictiveBackProgress.floatValue = 0f
            throw cancellation
        }
    }

    val horizontalShiftPx = remember(density) {
        with(density) { predictiveBackHorizontalShift.toPx() }
    }

    Box(
        modifier = modifier
            .fillMaxSize()
            .background(colors.canvasBackground),
    ) {
        AnimatedContent(
            targetState = showsCredentials,
            transitionSpec = {
                if (reduceMotion) {
                    EnterTransition.None togetherWith ExitTransition.None
                } else if (targetState) {
                    (slideInHorizontally(
                        animationSpec = tween(durationMillis = 260, easing = FastOutSlowInEasing),
                    ) { fullWidth -> fullWidth / 6 } + fadeIn(
                        animationSpec = tween(durationMillis = 220, easing = FastOutSlowInEasing),
                    )) togetherWith fadeOut(
                        animationSpec = tween(durationMillis = 160, easing = FastOutSlowInEasing),
                    )
                } else {
                    fadeIn(
                        animationSpec = tween(durationMillis = 200, easing = FastOutSlowInEasing),
                    ) togetherWith (slideOutHorizontally(
                        animationSpec = tween(durationMillis = 220, easing = FastOutSlowInEasing),
                    ) { fullWidth -> fullWidth / 6 } + fadeOut(
                        animationSpec = tween(durationMillis = 180, easing = FastOutSlowInEasing),
                    ))
                }
            },
            label = "authScreenDestination",
            modifier = Modifier.fillMaxSize(),
        ) { showingCredentials ->
            if (!showingCredentials) {
                IntroScreen(
                    onLogin = {
                        initialMode = AuthMode.LOGIN
                        credentialsEntryKey += 1
                        showsCredentials = true
                    },
                    onRegister = {
                        initialMode = AuthMode.REGISTER
                        credentialsEntryKey += 1
                        showsCredentials = true
                    },
                    appearance = appearance,
                    onSelectAppearance = { nextAppearance -> appState.setAppearance(nextAppearance) },
                    modifier = Modifier.fillMaxSize(),
                )
            } else {
                AuthCredentialsView(
                    appState = appState,
                    initialMode = initialMode,
                    entryKey = credentialsEntryKey,
                    appearance = appearance,
                    onSelectAppearance = { nextAppearance -> appState.setAppearance(nextAppearance) },
                    errorMessage = errorMessage,
                    isNetworkError = isNetworkError,
                    signingIn = signingIn,
                    onNavigateBack = navigateBackToIntro,
                    modifier = Modifier
                        .fillMaxSize()
                        .graphicsLayer {
                            val activeProgress = if (reduceMotion) {
                                0f
                            } else {
                                predictiveBackProgress.floatValue.coerceIn(0f, 1f)
                            }
                            if (activeProgress > 0f) {
                                val direction = if (predictiveBackEdge.intValue == BackEventCompat.EDGE_RIGHT) {
                                    -1f
                                } else {
                                    1f
                                }
                                val scale = 1f - 0.08f * activeProgress
                                scaleX = scale
                                scaleY = scale
                                translationX = direction * horizontalShiftPx * activeProgress
                                alpha = 1f - 0.14f * activeProgress
                                shape = predictiveBackShape
                                clip = true
                            }
                        },
                )
            }
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun AuthCredentialsView(
    appState: AppState,
    initialMode: AuthMode,
    entryKey: Int,
    appearance: AppAppearance,
    onSelectAppearance: (AppAppearance) -> Unit,
    errorMessage: String?,
    isNetworkError: Boolean,
    signingIn: Boolean,
    onNavigateBack: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val reduceMotion = LocalReduceMotion.current
    val density = LocalDensity.current
    var mode by rememberSaveable(entryKey) { mutableStateOf(initialMode) }

    val switchMode: (AuthMode) -> Unit = { nextMode ->
        if (!signingIn) {
            if (appState.errorMessage.value != null) {
                appState.clearError()
            }
            mode = nextMode
        }
    }

    val verticalOffsetPx = remember(density) {
        with(density) { 10.dp.roundToPx() }
    }

    Scaffold(
        modifier = modifier.fillMaxSize(),
        containerColor = colors.canvasBackground,
        contentColor = colors.textPrimary,
        contentWindowInsets = WindowInsets.safeDrawing,
        topBar = {
            CenterAlignedTopAppBar(
                title = {
                    if (mode == AuthMode.LOGIN) {
                        Text(
                            text = "Đăng nhập",
                            style = typography.action,
                            color = colors.textPrimary,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier.semantics { heading() },
                        )
                    }
                },
                navigationIcon = {
                    if (!signingIn) {
                        IconButton(
                            onClick = onNavigateBack,
                            modifier = Modifier.size(AppLayout.minTouchTarget),
                        ) {
                            Icon(
                                imageVector = Icons.AutoMirrored.Rounded.ArrowBack,
                                contentDescription = "Quay lại",
                                tint = colors.textPrimary,
                            )
                        }
                    }
                },
                actions = {
                    ThemeModeQuickToggle(
                        appearance = appearance,
                        onSelectAppearance = onSelectAppearance,
                        modifier = Modifier.padding(end = 8.dp),
                    )
                },
                colors = TopAppBarDefaults.topAppBarColors(
                    containerColor = colors.canvasBackground,
                    scrolledContainerColor = colors.canvasBackground,
                    navigationIconContentColor = colors.textPrimary,
                    titleContentColor = colors.textPrimary,
                ),
                windowInsets = WindowInsets.safeDrawing.only(
                    WindowInsetsSides.Horizontal + WindowInsetsSides.Top,
                ),
            )
        },
    ) { innerPadding ->
        AnimatedContent(
            targetState = mode,
            transitionSpec = {
                if (reduceMotion) {
                    EnterTransition.None togetherWith ExitTransition.None
                } else {
                    (fadeIn(
                        animationSpec = tween(durationMillis = 280, easing = FastOutSlowInEasing),
                    ) + slideInVertically(
                        animationSpec = tween(durationMillis = 280, easing = FastOutSlowInEasing),
                    ) { verticalOffsetPx }) togetherWith fadeOut(
                        animationSpec = tween(durationMillis = 180, easing = FastOutSlowInEasing),
                    )
                }
            },
            label = "authCredentialsMode",
            modifier = Modifier
                .fillMaxSize()
                .padding(innerPadding)
                .consumeWindowInsets(innerPadding)
                .background(colors.canvasBackground),
        ) { activeMode ->
            when (activeMode) {
                AuthMode.LOGIN -> {
                    LoginForm(
                        appState = appState,
                        errorMessage = errorMessage,
                        isNetworkError = isNetworkError,
                        signingIn = signingIn,
                        onSwitchToRegister = { switchMode(AuthMode.REGISTER) },
                        modifier = Modifier.fillMaxSize(),
                    )
                }

                AuthMode.REGISTER -> {
                    RegisterForm(
                        appState = appState,
                        errorMessage = errorMessage,
                        isNetworkError = isNetworkError,
                        signingIn = signingIn,
                        onSwitchToLogin = { switchMode(AuthMode.LOGIN) },
                        modifier = Modifier.fillMaxSize(),
                    )
                }
            }
        }
    }
}

@Composable
private fun LoginForm(
    appState: AppState,
    errorMessage: String?,
    isNetworkError: Boolean,
    signingIn: Boolean,
    onSwitchToRegister: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val isHighContrast = KeBenTheme.isHighContrast
    val lifecycleOwner = LocalLifecycleOwner.current
    val focusManager = LocalFocusManager.current
    val keyboardController = LocalSoftwareKeyboardController.current
    val view = LocalView.current
    val scrollState = rememberScrollState()
    val isFormDisposed = remember { AtomicBoolean(false) }
    val isLargeFont = LocalDensity.current.fontScale >= accessibilityFontScaleThreshold

    var username by rememberSaveable { mutableStateOf("") }
    var password by remember { mutableStateOf("") }
    var showsPassword by remember { mutableStateOf(false) }
    var showsForgotPasswordAlert by remember { mutableStateOf(false) }
    var focusedField by remember { mutableStateOf<LoginFocusField?>(null) }
    var errorPulse by remember { mutableIntStateOf(0) }

    val usernameFocusRequester = remember { FocusRequester() }
    val passwordFocusRequester = remember { FocusRequester() }

    LaunchedEffect(errorPulse) {
        if (errorPulse > 0) {
            AppHaptics.error(view)
        }
    }

    DisposableEffect(lifecycleOwner) {
        val observer = LifecycleEventObserver { _, event ->
            if (event == Lifecycle.Event.ON_PAUSE) {
                showsPassword = false
                focusedField = null
                focusManager.clearFocus(force = true)
            }
        }
        lifecycleOwner.lifecycle.addObserver(observer)
        onDispose {
            lifecycleOwner.lifecycle.removeObserver(observer)
        }
    }

    DisposableEffect(Unit) {
        onDispose {
            isFormDisposed.set(true)
        }
    }

    val submit: () -> Unit = submitAction@{
        if (signingIn) {
            return@submitAction
        }
        val failure = validateLoginDetailed(
            username = username,
            password = password,
        )
        if (failure != null) {
            appState.setErrorMessage(message = failure.message, isNetworkError = false)
            errorPulse += 1
            when (failure.field) {
                LoginValidationField.USERNAME -> usernameFocusRequester.requestFocus()
                LoginValidationField.PASSWORD -> passwordFocusRequester.requestFocus()
            }
            return@submitAction
        }

        val normalizedUsername = normalizeUsername(username)
        val submittedPassword = password
        showsPassword = false
        focusedField = null
        focusManager.clearFocus()
        keyboardController?.hide()

        appState.launchSessionTask(Dispatchers.Main.immediate) {
            appState.login(
                username = normalizedUsername,
                password = submittedPassword,
            )
            if (!isFormDisposed.get() && appState.errorMessage.value != null) {
                errorPulse += 1
            }
        }
    }

    val cardStrokeColor = when {
        errorMessage != null -> colors.statusCritical.copy(alpha = 0.65f)
        focusedField != null -> colors.accentText.copy(alpha = 0.55f)
        isHighContrast -> colors.textPrimary.copy(alpha = 0.45f)
        else -> colors.cardStroke.copy(alpha = 0.65f)
    }
    val cardStrokeWidth = when {
        errorMessage != null || focusedField != null -> 1.5.dp
        isHighContrast -> 1.dp
        else -> 0.5.dp
    }

    BoxWithConstraints(
        modifier = modifier
            .fillMaxSize()
            .background(colors.canvasBackground)
            .pointerInput(Unit) {
                detectTapGestures(
                    onTap = {
                        if (focusedField != null) {
                            focusManager.clearFocus()
                            keyboardController?.hide()
                        }
                    },
                )
            },
    ) {
        val centeredMinHeight = (maxHeight - 48.dp).coerceAtLeast(0.dp)

        Column(
            modifier = Modifier
                .fillMaxSize()
                .verticalScroll(scrollState)
                .imePadding()
                .padding(horizontal = 24.dp, vertical = 24.dp)
                .defaultMinSize(minHeight = centeredMinHeight),
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.Center,
        ) {
            Column(
                modifier = Modifier
                    .widthIn(max = authFormMaxWidth)
                    .fillMaxWidth(),
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.spacedBy(22.dp),
            ) {
                AuthHeader(
                    title = "Kề Bên",
                    subtitle = "An toàn và kín đáo",
                    passwordLength = password.length,
                    isPasswordFocused = focusedField == LoginFocusField.PASSWORD,
                    showsPassword = showsPassword,
                    isNetworkError = isNetworkError,
                )

                AuthInputCard(
                    strokeColor = cardStrokeColor,
                    strokeWidth = cardStrokeWidth,
                    modifier = Modifier.horizontalShake(errorPulse),
                ) {
                    AuthFieldRow(
                        leadingIcon = { tint ->
                            Icon(
                                imageVector = AtSymbolIcon,
                                contentDescription = null,
                                tint = tint,
                                modifier = Modifier.size(authLeadingIconSize),
                            )
                        },
                        hasTrailingButton = false,
                        hideLeadingIcon = isLargeFont,
                    ) {
                        AuthTextInput(
                            value = username,
                            onValueChange = { updated ->
                                username = updated
                                if (errorMessage != null) {
                                    appState.clearError()
                                }
                            },
                            placeholder = "Tài khoản hoặc biệt danh",
                            enabled = !signingIn,
                            focusRequester = usernameFocusRequester,
                            onFocusChanged = { isFocused ->
                                if (isFocused) {
                                    focusedField = LoginFocusField.USERNAME
                                } else if (focusedField == LoginFocusField.USERNAME) {
                                    focusedField = null
                                }
                            },
                            keyboardOptions = KeyboardOptions(
                                capitalization = KeyboardCapitalization.None,
                                autoCorrectEnabled = false,
                                keyboardType = KeyboardType.Ascii,
                                imeAction = ImeAction.Next,
                            ),
                            keyboardActions = KeyboardActions(
                                onNext = { passwordFocusRequester.requestFocus() },
                            ),
                            autofillContentType = ContentType.Username,
                            modifier = Modifier.weight(1f),
                        )
                    }

                    AuthFieldDivider(isLargeFont = isLargeFont)

                    AuthFieldRow(
                        leadingIcon = { tint ->
                            Icon(
                                painter = painterResource(id = R.drawable.ic_keben_lock),
                                contentDescription = null,
                                tint = tint,
                                modifier = Modifier.size(authLeadingIconSize),
                            )
                        },
                        hasTrailingButton = password.isNotEmpty(),
                        hideLeadingIcon = isLargeFont,
                    ) {
                        AuthPasswordInputRow(
                            value = password,
                            onValueChange = { updated ->
                                password = updated
                                if (errorMessage != null) {
                                    appState.clearError()
                                }
                                if (updated.isEmpty() && showsPassword) {
                                    showsPassword = false
                                }
                            },
                            placeholder = "Mật khẩu",
                            toggleAccessibilitySubject = "mật khẩu",
                            showsPassword = showsPassword,
                            onToggleShowsPassword = { showsPassword = !showsPassword },
                            enabled = !signingIn,
                            focusRequester = passwordFocusRequester,
                            onFocusChanged = { isFocused ->
                                if (isFocused) {
                                    focusedField = LoginFocusField.PASSWORD
                                } else if (focusedField == LoginFocusField.PASSWORD) {
                                    focusedField = null
                                }
                            },
                            imeAction = ImeAction.Go,
                            onImeAction = submit,
                            autofillContentType = ContentType.Password,
                        )
                    }
                }

                if (errorMessage != null) {
                    AuthErrorBanner(message = errorMessage)
                }

                ProminentCapsuleButton(
                    text = if (signingIn) "Đang đăng nhập…" else "Đăng nhập",
                    onClick = submit,
                    modifier = Modifier.fillMaxWidth(),
                    enabled = !signingIn,
                    loading = signingIn,
                )

                TextButton(
                    onClick = {
                        focusedField = null
                        focusManager.clearFocus()
                        keyboardController?.hide()
                        showsForgotPasswordAlert = true
                    },
                    enabled = !signingIn,
                    modifier = Modifier.defaultMinSize(minHeight = AppLayout.minTouchTarget),
                    contentPadding = PaddingValues(horizontal = 12.dp, vertical = 8.dp),
                ) {
                    Text(
                        text = "Quên mật khẩu?",
                        style = typography.detailMedium,
                        color = if (signingIn) colors.textTertiary else colors.accentText,
                    )
                }

                AuthModeSwitchRow(
                    prompt = "Chưa có tài khoản?",
                    actionTitle = "Đăng ký",
                    disabled = signingIn,
                    onAction = {
                        focusedField = null
                        showsPassword = false
                        focusManager.clearFocus()
                        keyboardController?.hide()
                        onSwitchToRegister()
                    },
                )
            }
        }
    }

    if (showsForgotPasswordAlert) {
        AlertDialog(
            onDismissRequest = { showsForgotPasswordAlert = false },
            shape = RoundedCornerShape(AppLayout.cardCornerRadius),
            containerColor = colors.cardBackground,
            titleContentColor = colors.textPrimary,
            textContentColor = colors.textSecondary,
            title = {
                Text(
                    text = "Quên mật khẩu?",
                    style = typography.title3,
                    color = colors.textPrimary,
                )
            },
            text = {
                Text(
                    text = "Liên hệ quản trị viên hoặc tư vấn viên trường để cấp lại mật khẩu.",
                    style = typography.subheadline,
                    color = colors.textSecondary,
                )
            },
            confirmButton = {
                TextButton(
                    onClick = { showsForgotPasswordAlert = false },
                    modifier = Modifier.defaultMinSize(minHeight = AppLayout.minTouchTarget),
                ) {
                    Text(
                        text = "Đã hiểu",
                        style = typography.action,
                        color = colors.accentText,
                    )
                }
            },
        )
    }
}

@Composable
private fun RegisterForm(
    appState: AppState,
    errorMessage: String?,
    isNetworkError: Boolean,
    signingIn: Boolean,
    onSwitchToLogin: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val isHighContrast = KeBenTheme.isHighContrast
    val lifecycleOwner = LocalLifecycleOwner.current
    val focusManager = LocalFocusManager.current
    val keyboardController = LocalSoftwareKeyboardController.current
    val view = LocalView.current
    val scrollState = rememberScrollState()
    val isFormDisposed = remember { AtomicBoolean(false) }
    val isLargeFont = LocalDensity.current.fontScale >= accessibilityFontScaleThreshold

    var inviteCode by rememberSaveable { mutableStateOf("") }
    var username by rememberSaveable { mutableStateOf("") }
    var displayName by rememberSaveable { mutableStateOf("") }
    var password by remember { mutableStateOf("") }
    var confirmPassword by remember { mutableStateOf("") }
    var showsPassword by remember { mutableStateOf(false) }
    var showsConfirmPassword by remember { mutableStateOf(false) }
    var focusedField by remember { mutableStateOf<RegisterFocusField?>(null) }
    var errorPulse by remember { mutableIntStateOf(0) }

    val inviteCodeFocusRequester = remember { FocusRequester() }
    val usernameFocusRequester = remember { FocusRequester() }
    val displayNameFocusRequester = remember { FocusRequester() }
    val passwordFocusRequester = remember { FocusRequester() }
    val confirmPasswordFocusRequester = remember { FocusRequester() }

    LaunchedEffect(errorPulse) {
        if (errorPulse > 0) {
            AppHaptics.error(view)
        }
    }

    DisposableEffect(lifecycleOwner) {
        val observer = LifecycleEventObserver { _, event ->
            if (event == Lifecycle.Event.ON_PAUSE) {
                showsPassword = false
                showsConfirmPassword = false
                focusedField = null
                focusManager.clearFocus(force = true)
            }
        }
        lifecycleOwner.lifecycle.addObserver(observer)
        onDispose {
            lifecycleOwner.lifecycle.removeObserver(observer)
        }
    }

    DisposableEffect(Unit) {
        onDispose {
            isFormDisposed.set(true)
        }
    }

    val showsLiveMismatch = errorMessage == null &&
        confirmPassword.isNotEmpty() &&
        confirmPassword != password
    val confirmMatches = confirmPassword.isNotEmpty() &&
        confirmPassword == password &&
        password.codePointCount(0, password.length) >= minRegisterPasswordCodePoints &&
        utf8ByteLength(password) <= maxPasswordUtf8Bytes

    val anyPasswordRevealed = showsPassword || showsConfirmPassword
    val badgeIsPasswordFocused = focusedField == RegisterFocusField.PASSWORD ||
        focusedField == RegisterFocusField.CONFIRM_PASSWORD
    val badgePasswordLength = when {
        focusedField == RegisterFocusField.PASSWORD -> password.length
        focusedField == RegisterFocusField.CONFIRM_PASSWORD -> confirmPassword.length
        showsConfirmPassword -> confirmPassword.length
        showsPassword -> password.length
        else -> 0
    }

    val submit: () -> Unit = submitAction@{
        if (signingIn) {
            return@submitAction
        }
        val failure = validateRegisterDetailed(
            inviteCode = inviteCode,
            username = username,
            displayName = displayName,
            password = password,
            confirmPassword = confirmPassword,
        )
        if (failure != null) {
            appState.setErrorMessage(message = failure.message, isNetworkError = false)
            errorPulse += 1
            when (failure.field) {
                RegisterValidationField.INVITE_CODE -> inviteCodeFocusRequester.requestFocus()
                RegisterValidationField.USERNAME -> usernameFocusRequester.requestFocus()
                RegisterValidationField.DISPLAY_NAME -> displayNameFocusRequester.requestFocus()
                RegisterValidationField.PASSWORD -> passwordFocusRequester.requestFocus()
                RegisterValidationField.CONFIRM_PASSWORD -> confirmPasswordFocusRequester.requestFocus()
            }
            return@submitAction
        }

        val cleanedInviteCode = trimWhitespace(inviteCode)
        val normalizedUsername = normalizeUsername(username)
        val cleanedDisplayName = trimWhitespace(displayName)
        val submittedPassword = password
        showsPassword = false
        showsConfirmPassword = false
        focusedField = null
        focusManager.clearFocus()
        keyboardController?.hide()

        appState.launchSessionTask(Dispatchers.Main.immediate) {
            appState.registerStudent(
                inviteCode = cleanedInviteCode,
                username = normalizedUsername,
                password = submittedPassword,
                name = cleanedDisplayName,
            )
            if (!isFormDisposed.get() && appState.errorMessage.value != null) {
                errorPulse += 1
            }
        }
    }

    val cardStrokeColor = when {
        errorMessage != null -> colors.statusCritical.copy(alpha = 0.65f)
        showsLiveMismatch -> colors.statusWarning.copy(alpha = 0.65f)
        focusedField != null -> colors.accentText.copy(alpha = 0.55f)
        isHighContrast -> colors.textPrimary.copy(alpha = 0.45f)
        else -> colors.cardStroke.copy(alpha = 0.65f)
    }
    val cardStrokeWidth = when {
        errorMessage != null || showsLiveMismatch || focusedField != null -> 1.5.dp
        isHighContrast -> 1.dp
        else -> 0.5.dp
    }

    val confirmLeadingIconRes = when {
        confirmMatches -> R.drawable.ic_keben_check_circle
        showsLiveMismatch -> R.drawable.ic_keben_warning
        else -> R.drawable.ic_keben_shield
    }
    val confirmLeadingTint = when {
        confirmMatches -> colors.statusPositive
        showsLiveMismatch -> colors.statusWarning
        else -> colors.textSecondary
    }
    val confirmStateDescription = when {
        confirmMatches -> "Mật khẩu xác nhận đã khớp"
        showsLiveMismatch -> "Mật khẩu xác nhận chưa khớp"
        else -> null
    }

    Column(
        modifier = modifier
            .fillMaxSize()
            .background(colors.canvasBackground)
            .pointerInput(Unit) {
                detectTapGestures(
                    onTap = {
                        if (focusedField != null) {
                            focusManager.clearFocus()
                            keyboardController?.hide()
                        }
                    },
                )
            }
            .verticalScroll(scrollState)
            .imePadding()
            .padding(horizontal = 24.dp, vertical = 24.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        Column(
            modifier = Modifier
                .widthIn(max = authFormMaxWidth)
                .fillMaxWidth(),
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.spacedBy(20.dp),
        ) {
            AuthHeader(
                title = "Tạo tài khoản",
                subtitle = "Nhập mã mời từ trường",
                passwordLength = badgePasswordLength,
                isPasswordFocused = badgeIsPasswordFocused,
                showsPassword = anyPasswordRevealed,
                isNetworkError = isNetworkError,
                isTitleHeading = true,
            )

            AuthInputCard(
                strokeColor = cardStrokeColor,
                strokeWidth = cardStrokeWidth,
                modifier = Modifier.horizontalShake(errorPulse),
            ) {
                AuthFieldRow(
                    leadingIcon = { tint ->
                        Icon(
                            imageVector = TicketIcon,
                            contentDescription = null,
                            tint = tint,
                            modifier = Modifier.size(authLeadingIconSize),
                        )
                    },
                    hasTrailingButton = false,
                    hideLeadingIcon = isLargeFont,
                ) {
                    AuthTextInput(
                        value = inviteCode,
                        onValueChange = { updated ->
                            inviteCode = updated
                            if (errorMessage != null) {
                                appState.clearError()
                            }
                        },
                        placeholder = "Mã mời",
                        enabled = !signingIn,
                        focusRequester = inviteCodeFocusRequester,
                        onFocusChanged = { isFocused ->
                            if (isFocused) {
                                focusedField = RegisterFocusField.INVITE_CODE
                            } else if (focusedField == RegisterFocusField.INVITE_CODE) {
                                focusedField = null
                            }
                        },
                        keyboardOptions = KeyboardOptions(
                            capitalization = KeyboardCapitalization.Characters,
                            autoCorrectEnabled = false,
                            keyboardType = KeyboardType.Ascii,
                            imeAction = ImeAction.Next,
                        ),
                        keyboardActions = KeyboardActions(
                            onNext = { usernameFocusRequester.requestFocus() },
                        ),
                        stateDescriptionText = "Nhập mã mời của trường, không phân biệt chữ hoa hay thường",
                        modifier = Modifier.weight(1f),
                    )
                }

                AuthFieldDivider(isLargeFont = isLargeFont)

                AuthFieldRow(
                    leadingIcon = { tint ->
                        Icon(
                            imageVector = AtSymbolIcon,
                            contentDescription = null,
                            tint = tint,
                            modifier = Modifier.size(authLeadingIconSize),
                        )
                    },
                    hasTrailingButton = false,
                    hideLeadingIcon = isLargeFont,
                ) {
                    AuthTextInput(
                        value = username,
                        onValueChange = { updated ->
                            username = updated
                            if (errorMessage != null) {
                                appState.clearError()
                            }
                        },
                        placeholder = "Tài khoản hoặc biệt danh",
                        enabled = !signingIn,
                        focusRequester = usernameFocusRequester,
                        onFocusChanged = { isFocused ->
                            if (isFocused) {
                                focusedField = RegisterFocusField.USERNAME
                            } else if (focusedField == RegisterFocusField.USERNAME) {
                                focusedField = null
                            }
                        },
                        keyboardOptions = KeyboardOptions(
                            capitalization = KeyboardCapitalization.None,
                            autoCorrectEnabled = false,
                            keyboardType = KeyboardType.Ascii,
                            imeAction = ImeAction.Next,
                        ),
                        keyboardActions = KeyboardActions(
                            onNext = { displayNameFocusRequester.requestFocus() },
                        ),
                        autofillContentType = ContentType.NewUsername,
                        stateDescriptionText = "3 đến 32 ký tự chữ không dấu, số hoặc dấu chấm, gạch dưới, gạch ngang",
                        modifier = Modifier.weight(1f),
                    )
                }

                AuthFieldDivider(isLargeFont = isLargeFont)

                AuthFieldRow(
                    leadingIcon = { tint ->
                        Icon(
                            imageVector = Icons.Outlined.Person,
                            contentDescription = null,
                            tint = tint,
                            modifier = Modifier.size(authLeadingIconSize),
                        )
                    },
                    hasTrailingButton = false,
                    hideLeadingIcon = isLargeFont,
                ) {
                    AuthTextInput(
                        value = displayName,
                        onValueChange = { updated ->
                            displayName = updated
                            if (errorMessage != null) {
                                appState.clearError()
                            }
                        },
                        placeholder = "Tên hiển thị (tùy chọn)",
                        enabled = !signingIn,
                        focusRequester = displayNameFocusRequester,
                        onFocusChanged = { isFocused ->
                            if (isFocused) {
                                focusedField = RegisterFocusField.DISPLAY_NAME
                            } else if (focusedField == RegisterFocusField.DISPLAY_NAME) {
                                focusedField = null
                            }
                        },
                        keyboardOptions = KeyboardOptions(
                            capitalization = KeyboardCapitalization.Words,
                            autoCorrectEnabled = true,
                            keyboardType = KeyboardType.Text,
                            imeAction = ImeAction.Next,
                        ),
                        keyboardActions = KeyboardActions(
                            onNext = { passwordFocusRequester.requestFocus() },
                        ),
                        autofillContentType = ContentType.PersonFullName,
                        modifier = Modifier.weight(1f),
                    )
                }

                AuthFieldDivider(isLargeFont = isLargeFont)

                AuthFieldRow(
                    leadingIcon = { tint ->
                        Icon(
                            painter = painterResource(id = R.drawable.ic_keben_lock),
                            contentDescription = null,
                            tint = tint,
                            modifier = Modifier.size(authLeadingIconSize),
                        )
                    },
                    hasTrailingButton = password.isNotEmpty(),
                    hideLeadingIcon = isLargeFont,
                ) {
                    AuthPasswordInputRow(
                        value = password,
                        onValueChange = { updated ->
                            password = updated
                            if (errorMessage != null) {
                                appState.clearError()
                            }
                            if (updated.isEmpty() && showsPassword) {
                                showsPassword = false
                            }
                        },
                        placeholder = "Mật khẩu (từ 6 ký tự)",
                        toggleAccessibilitySubject = "mật khẩu",
                        showsPassword = showsPassword,
                        onToggleShowsPassword = { showsPassword = !showsPassword },
                        enabled = !signingIn,
                        focusRequester = passwordFocusRequester,
                        onFocusChanged = { isFocused ->
                            if (isFocused) {
                                focusedField = RegisterFocusField.PASSWORD
                            } else if (focusedField == RegisterFocusField.PASSWORD) {
                                focusedField = null
                            }
                        },
                        imeAction = ImeAction.Next,
                        onImeAction = { confirmPasswordFocusRequester.requestFocus() },
                        autofillContentType = ContentType.NewPassword,
                    )
                }

                AuthFieldDivider(isLargeFont = isLargeFont)

                AuthFieldRow(
                    leadingIcon = { tint ->
                        Icon(
                            painter = painterResource(id = confirmLeadingIconRes),
                            contentDescription = null,
                            tint = tint,
                            modifier = Modifier.size(authLeadingIconSize),
                        )
                    },
                    leadingIconTint = confirmLeadingTint,
                    hasTrailingButton = confirmPassword.isNotEmpty(),
                    hideLeadingIcon = isLargeFont,
                ) {
                    AuthPasswordInputRow(
                        value = confirmPassword,
                        onValueChange = { updated ->
                            confirmPassword = updated
                            if (errorMessage != null) {
                                appState.clearError()
                            }
                            if (updated.isEmpty() && showsConfirmPassword) {
                                showsConfirmPassword = false
                            }
                        },
                        placeholder = "Nhập lại mật khẩu",
                        toggleAccessibilitySubject = "mật khẩu xác nhận",
                        showsPassword = showsConfirmPassword,
                        onToggleShowsPassword = { showsConfirmPassword = !showsConfirmPassword },
                        enabled = !signingIn,
                        focusRequester = confirmPasswordFocusRequester,
                        onFocusChanged = { isFocused ->
                            if (isFocused) {
                                focusedField = RegisterFocusField.CONFIRM_PASSWORD
                            } else if (focusedField == RegisterFocusField.CONFIRM_PASSWORD) {
                                focusedField = null
                            }
                        },
                        imeAction = ImeAction.Go,
                        onImeAction = submit,
                        autofillContentType = ContentType.NewPassword,
                        stateDescriptionText = confirmStateDescription,
                    )
                }
            }

            when {
                errorMessage != null -> {
                    AuthErrorBanner(message = errorMessage)
                }

                showsLiveMismatch -> {
                    AuthHintRow(
                        iconRes = R.drawable.ic_keben_info,
                        tint = colors.statusWarning,
                        text = "Mật khẩu xác nhận chưa khớp.",
                        announcePolitely = true,
                    )
                }

                else -> {
                    AuthHintRow(
                        iconRes = R.drawable.ic_keben_shield,
                        tint = colors.textSecondary,
                        text = "Nhà trường chỉ thấy mã ẩn danh khi bạn báo cáo.",
                        announcePolitely = false,
                    )
                }
            }

            ProminentCapsuleButton(
                text = if (signingIn) "Đang tạo…" else "Tạo tài khoản",
                onClick = submit,
                modifier = Modifier.fillMaxWidth(),
                enabled = !signingIn,
                loading = signingIn,
            )

            AuthModeSwitchRow(
                prompt = "Đã có tài khoản?",
                actionTitle = "Đăng nhập",
                disabled = signingIn,
                onAction = {
                    focusedField = null
                    showsPassword = false
                    showsConfirmPassword = false
                    focusManager.clearFocus()
                    keyboardController?.hide()
                    onSwitchToLogin()
                },
            )
        }
    }
}

@Composable
private fun AuthHeader(
    title: String,
    subtitle: String,
    passwordLength: Int,
    isPasswordFocused: Boolean,
    showsPassword: Boolean,
    isNetworkError: Boolean,
    modifier: Modifier = Modifier,
    isTitleHeading: Boolean = false,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography

    Column(
        modifier = modifier.fillMaxWidth(),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(4.dp),
    ) {
        AuthBadge(
            passwordLength = passwordLength,
            isPasswordFocused = isPasswordFocused,
            showsPassword = showsPassword,
            isNetworkError = isNetworkError,
        )
        Column(
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.spacedBy(4.dp),
        ) {
            Text(
                text = title,
                style = typography.title2.copy(
                    fontWeight = typography.bodySemibold.fontWeight,
                ),
                color = colors.textPrimary,
                textAlign = TextAlign.Center,
                modifier = if (isTitleHeading) {
                    Modifier.semantics { heading() }
                } else {
                    Modifier
                },
            )
            Text(
                text = subtitle,
                style = typography.detail,
                color = colors.textSecondary,
                textAlign = TextAlign.Center,
            )
        }
    }
}

@Composable
private fun AuthInputCard(
    strokeColor: Color,
    strokeWidth: Dp,
    modifier: Modifier = Modifier,
    content: @Composable ColumnScope.() -> Unit,
) {
    val colors = KeBenTheme.colors
    val reduceMotion = LocalReduceMotion.current
    val animatedStrokeColorState = animateColorAsState(
        targetValue = strokeColor,
        animationSpec = AppMotion.motionSpec(AppMotion.feedbackTween(), reduceMotion),
        label = "authCardStrokeColor",
    )
    val animatedStrokeWidthState = animateDpAsState(
        targetValue = strokeWidth,
        animationSpec = AppMotion.motionSpec(AppMotion.feedbackTween(), reduceMotion),
        label = "authCardStrokeWidth",
    )

    Surface(
        modifier = modifier
            .fillMaxWidth()
            .drawWithContent {
                drawContent()
                val strokeWidthPx = animatedStrokeWidthState.value.toPx()
                if (strokeWidthPx > 0f) {
                    val inset = strokeWidthPx * 0.5f
                    val radiusPx = (authCardCornerRadius.toPx() - inset).coerceAtLeast(0f)
                    drawRoundRect(
                        color = animatedStrokeColorState.value,
                        topLeft = Offset(inset, inset),
                        size = Size(
                            width = (size.width - strokeWidthPx).coerceAtLeast(0f),
                            height = (size.height - strokeWidthPx).coerceAtLeast(0f),
                        ),
                        cornerRadius = CornerRadius(radiusPx, radiusPx),
                        style = Stroke(width = strokeWidthPx),
                    )
                }
            },
        shape = RoundedCornerShape(authCardCornerRadius),
        color = colors.inputBackground,
        contentColor = colors.textPrimary,
        shadowElevation = 0.dp,
        tonalElevation = 0.dp,
    ) {
        Column(
            modifier = Modifier.fillMaxWidth(),
            content = content,
        )
    }
}

@Composable
private fun AuthFieldRow(
    leadingIcon: @Composable (Color) -> Unit,
    hasTrailingButton: Boolean,
    hideLeadingIcon: Boolean,
    leadingIconTint: Color = KeBenTheme.colors.textSecondary,
    content: @Composable RowScope.() -> Unit,
) {
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .heightIn(min = authRowMinHeight)
            .padding(
                start = 16.dp,
                end = if (hasTrailingButton) 4.dp else 16.dp,
                top = 6.dp,
                bottom = 6.dp,
            ),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        if (!hideLeadingIcon) {
            Box(
                modifier = Modifier.width(authLeadingIconWidth),
                contentAlignment = Alignment.Center,
            ) {
                leadingIcon(leadingIconTint)
            }
        }
        content()
    }
}

@Composable
private fun AuthFieldDivider(
    isLargeFont: Boolean,
) {
    HorizontalDivider(
        modifier = Modifier.padding(start = if (isLargeFont) 14.dp else 48.dp),
        thickness = if (KeBenTheme.isHighContrast) 1.dp else 0.5.dp,
        color = KeBenTheme.colors.cardStroke,
    )
}

@Composable
private fun AuthTextInput(
    value: String,
    onValueChange: (String) -> Unit,
    placeholder: String,
    enabled: Boolean,
    focusRequester: FocusRequester,
    onFocusChanged: (Boolean) -> Unit,
    keyboardOptions: KeyboardOptions,
    keyboardActions: KeyboardActions,
    modifier: Modifier = Modifier,
    visualTransformation: VisualTransformation = VisualTransformation.None,
    autofillContentType: ContentType? = null,
    isMaskedPassword: Boolean = false,
    stateDescriptionText: String? = null,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val isLargeFont = LocalDensity.current.fontScale >= accessibilityFontScaleThreshold
    val textColor = if (enabled) colors.textPrimary else colors.textTertiary

    BasicTextField(
        value = value,
        onValueChange = onValueChange,
        modifier = modifier
            .focusRequester(focusRequester)
            .onFocusChanged { focusState -> onFocusChanged(focusState.isFocused) }
            .heightIn(min = AppLayout.minTouchTarget)
            .semantics {
                contentDescription = placeholder
                if (autofillContentType != null) {
                    contentType = autofillContentType
                }
                if (isMaskedPassword) {
                    password()
                }
                if (stateDescriptionText != null) {
                    stateDescription = stateDescriptionText
                }
            },
        enabled = enabled,
        singleLine = true,
        textStyle = typography.body.copy(color = textColor),
        keyboardOptions = keyboardOptions,
        keyboardActions = keyboardActions,
        visualTransformation = visualTransformation,
        cursorBrush = SolidColor(colors.accentText),
        decorationBox = { innerTextField ->
            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .heightIn(min = AppLayout.minTouchTarget),
                contentAlignment = Alignment.CenterStart,
            ) {
                if (value.isEmpty()) {
                    Text(
                        text = placeholder,
                        style = typography.body,
                        color = colors.textTertiary,
                        maxLines = if (isLargeFont) 2 else 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.semantics { hideFromAccessibility() },
                    )
                }
                innerTextField()
            }
        },
    )
}

@Composable
private fun RowScope.AuthPasswordInputRow(
    value: String,
    onValueChange: (String) -> Unit,
    placeholder: String,
    toggleAccessibilitySubject: String,
    showsPassword: Boolean,
    onToggleShowsPassword: () -> Unit,
    enabled: Boolean,
    focusRequester: FocusRequester,
    onFocusChanged: (Boolean) -> Unit,
    imeAction: ImeAction,
    onImeAction: () -> Unit,
    autofillContentType: ContentType,
    stateDescriptionText: String? = null,
) {
    val colors = KeBenTheme.colors

    AuthTextInput(
        value = value,
        onValueChange = onValueChange,
        placeholder = placeholder,
        enabled = enabled,
        focusRequester = focusRequester,
        onFocusChanged = onFocusChanged,
        keyboardOptions = KeyboardOptions(
            capitalization = KeyboardCapitalization.None,
            autoCorrectEnabled = false,
            keyboardType = KeyboardType.Password,
            imeAction = imeAction,
        ),
        keyboardActions = KeyboardActions(
            onNext = { onImeAction() },
            onGo = { onImeAction() },
            onDone = { onImeAction() },
        ),
        visualTransformation = if (showsPassword) {
            VisualTransformation.None
        } else {
            PasswordVisualTransformation()
        },
        autofillContentType = autofillContentType,
        isMaskedPassword = !showsPassword,
        stateDescriptionText = stateDescriptionText,
        modifier = Modifier.weight(1f),
    )

    if (value.isNotEmpty()) {
        val toggleDescription = if (showsPassword) {
            "Ẩn $toggleAccessibilitySubject"
        } else {
            "Hiện $toggleAccessibilitySubject"
        }
        IconButton(
            onClick = onToggleShowsPassword,
            enabled = enabled,
            modifier = Modifier.size(AppLayout.minTouchTarget),
        ) {
            Icon(
                painter = painterResource(
                    id = if (showsPassword) R.drawable.ic_keben_eye_off else R.drawable.ic_keben_eye,
                ),
                contentDescription = toggleDescription,
                tint = if (enabled) colors.textSecondary else colors.textTertiary,
                modifier = Modifier.size(20.dp),
            )
        }
    }
}

@Composable
private fun AuthErrorBanner(
    message: String,
    modifier: Modifier = Modifier,
) {
    NoticeBanner(
        message = message,
        tint = KeBenTheme.colors.statusCritical,
        iconRes = R.drawable.ic_keben_warning,
        modifier = modifier.semantics {
            liveRegion = LiveRegionMode.Assertive
        },
    )
}

@Composable
private fun AuthHintRow(
    @DrawableRes iconRes: Int,
    tint: Color,
    text: String,
    announcePolitely: Boolean,
    modifier: Modifier = Modifier,
) {
    val typography = KeBenTheme.typography

    Row(
        modifier = modifier
            .fillMaxWidth()
            .semantics(mergeDescendants = true) {
                if (announcePolitely) {
                    liveRegion = LiveRegionMode.Polite
                }
            },
        verticalAlignment = Alignment.Top,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Icon(
            painter = painterResource(id = iconRes),
            contentDescription = null,
            tint = tint,
            modifier = Modifier
                .padding(top = 2.dp)
                .size(16.dp),
        )
        Text(
            text = text,
            style = typography.detail,
            color = tint,
            modifier = Modifier.weight(1f),
        )
    }
}

@Composable
private fun AuthModeSwitchRow(
    prompt: String,
    actionTitle: String,
    disabled: Boolean,
    onAction: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KeBenTheme.colors
    val typography = KeBenTheme.typography
    val isLargeFont = LocalDensity.current.fontScale >= accessibilityFontScaleThreshold

    val actionButton: @Composable () -> Unit = {
        TextButton(
            onClick = onAction,
            enabled = !disabled,
            modifier = Modifier.defaultMinSize(minHeight = AppLayout.minTouchTarget),
            contentPadding = PaddingValues(horizontal = 8.dp, vertical = 8.dp),
        ) {
            Text(
                text = actionTitle,
                style = typography.detailSemibold,
                color = if (disabled) colors.textTertiary else colors.accentText,
                textAlign = TextAlign.Center,
            )
        }
    }

    if (isLargeFont) {
        Column(
            modifier = modifier.fillMaxWidth(),
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.spacedBy(2.dp),
        ) {
            Text(
                text = prompt,
                style = typography.detail,
                color = colors.textSecondary,
                textAlign = TextAlign.Center,
            )
            actionButton()
        }
    } else {
        Row(
            modifier = modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.Center,
        ) {
            Text(
                text = prompt,
                style = typography.detail,
                color = colors.textSecondary,
                textAlign = TextAlign.Center,
            )
            actionButton()
        }
    }
}

private val AtSymbolIcon: ImageVector by lazy {
    ImageVector.Builder(
        name = "AuthAtSymbol",
        defaultWidth = 24.dp,
        defaultHeight = 24.dp,
        viewportWidth = 24f,
        viewportHeight = 24f,
    ).apply {
        path(
            stroke = SolidColor(Color.Black),
            strokeLineWidth = 2f,
            strokeLineCap = StrokeCap.Round,
            strokeLineJoin = StrokeJoin.Round,
        ) {
            moveTo(16f, 12f)
            arcTo(4f, 4f, 0f, isMoreThanHalf = true, isPositiveArc = true, 8f, 12f)
            arcTo(4f, 4f, 0f, isMoreThanHalf = true, isPositiveArc = true, 16f, 12f)
            moveTo(16f, 8f)
            verticalLineTo(13.2f)
            arcTo(2.5f, 2.5f, 0f, isMoreThanHalf = false, isPositiveArc = false, 21f, 13.2f)
            verticalLineTo(12f)
            arcTo(9f, 9f, 0f, isMoreThanHalf = true, isPositiveArc = false, 16.5f, 19.8f)
        }
    }.build()
}

private val TicketIcon: ImageVector by lazy {
    ImageVector.Builder(
        name = "AuthInviteTicket",
        defaultWidth = 24.dp,
        defaultHeight = 24.dp,
        viewportWidth = 24f,
        viewportHeight = 24f,
    ).apply {
        path(
            stroke = SolidColor(Color.Black),
            strokeLineWidth = 2f,
            strokeLineCap = StrokeCap.Round,
            strokeLineJoin = StrokeJoin.Round,
        ) {
            moveTo(5f, 6.5f)
            horizontalLineTo(19f)
            arcTo(2f, 2f, 0f, isMoreThanHalf = false, isPositiveArc = true, 21f, 8.5f)
            verticalLineTo(10f)
            arcTo(2f, 2f, 0f, isMoreThanHalf = false, isPositiveArc = false, 21f, 14f)
            verticalLineTo(15.5f)
            arcTo(2f, 2f, 0f, isMoreThanHalf = false, isPositiveArc = true, 19f, 17.5f)
            horizontalLineTo(5f)
            arcTo(2f, 2f, 0f, isMoreThanHalf = false, isPositiveArc = true, 3f, 15.5f)
            verticalLineTo(14f)
            arcTo(2f, 2f, 0f, isMoreThanHalf = false, isPositiveArc = false, 3f, 10f)
            verticalLineTo(8.5f)
            arcTo(2f, 2f, 0f, isMoreThanHalf = false, isPositiveArc = true, 5f, 6.5f)
            close()
            moveTo(9.5f, 7f)
            verticalLineTo(9.5f)
            moveTo(9.5f, 14.5f)
            verticalLineTo(17f)
        }
    }.build()
}
