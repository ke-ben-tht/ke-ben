package com.keben.app

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.material3.Button
import androidx.compose.material3.Text
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.assert
import androidx.compose.ui.test.assertHasClickAction
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsEnabled
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.hasAnyDescendant
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.hasStateDescription
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.isHeading
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.test.performTextReplacement
import androidx.fragment.app.FragmentActivity
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleOwner
import androidx.lifecycle.LifecycleRegistry
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import com.keben.app.app.AppState
import com.keben.app.app.FriendRealtimeHub
import com.keben.app.app.PRIVACY_SHIELD_CONTENT_DESCRIPTION
import com.keben.app.app.PrivacyAutoLockController
import com.keben.app.app.PrivacyShieldHost
import com.keben.app.app.PrivacyShieldOverlay
import com.keben.app.core.design.AppAppearance
import com.keben.app.core.design.KeBenTheme
import com.keben.app.core.design.LocalReduceMotion
import com.keben.app.core.models.AuthSession
import com.keben.app.core.security.BiometricAuthenticator
import com.keben.app.core.security.BiometricOutcome
import com.keben.app.core.security.SecureKeyValueStore
import com.keben.app.core.security.SessionStore
import com.keben.app.features.settings.PasscodeSheet
import com.keben.app.features.settings.PasscodeSheetMode
import com.keben.app.features.vault.EvidenceVaultScreen
import com.keben.app.features.vault.EvidenceVaultStore
import java.io.File
import java.util.UUID
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import org.junit.After
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

private class VaultTestKeyValueStore : SecureKeyValueStore {
    private val storageLock = Any()
    private val entries = HashMap<String, ByteArray>()

    override fun loadItem(service: String, account: String): ByteArray? {
        synchronized(storageLock) {
            return entries["$service|$account"]?.copyOf()
        }
    }

    override fun saveItem(data: ByteArray, service: String, account: String) {
        synchronized(storageLock) {
            entries["$service|$account"] = data.copyOf()
        }
    }

    override fun deleteItem(service: String, account: String) {
        synchronized(storageLock) {
            entries.remove("$service|$account")
        }
    }
}

private class UnavailableTestBiometrics : BiometricAuthenticator {
    override fun canAuthenticate(): Boolean = false

    override fun label(): String = "Vân tay"

    override suspend fun authenticate(
        activity: FragmentActivity,
        title: String,
        subtitle: String,
    ): BiometricOutcome = BiometricOutcome.UNAVAILABLE
}

private class TestProcessLifecycleOwner : LifecycleOwner {
    private val registry = LifecycleRegistry.createUnsafe(this).apply {
        currentState = Lifecycle.State.RESUMED
    }

    override val lifecycle: Lifecycle
        get() = registry
}

@RunWith(AndroidJUnit4::class)
class VaultAndPrivacySemanticsTest {
    @get:Rule
    val composeTestRule = createComposeRule()

    private lateinit var testScope: CoroutineScope
    private lateinit var sandboxRoot: File
    private lateinit var vaultStore: EvidenceVaultStore
    private lateinit var appState: AppState
    private val unavailableBiometrics = UnavailableTestBiometrics()

    @Before
    fun setUp() {
        testScope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)
        val targetContext = InstrumentationRegistry.getInstrumentation().targetContext
        sandboxRoot = File(targetContext.cacheDir, "keben-vault-ui-test-${UUID.randomUUID()}")
        val keyValueStore = VaultTestKeyValueStore()
        val sessionStore = SessionStore(keyValueStore)
        sessionStore.save(
            AuthSession(
                userId = "student-vault-1",
                username = "hocsinh_vault",
                name = "Học sinh Két",
                role = AppState.STUDENT_ROLE,
                token = "vault-test-token",
                serverHost = "https://local.test",
            ),
        )
        appState = AppState(
            sessionStore = sessionStore,
            friendRealtime = FriendRealtimeHub(externalScope = testScope),
            externalScope = testScope,
        )
        vaultStore = EvidenceVaultStore(
            rootDir = File(sandboxRoot, "vault"),
            tempDir = File(sandboxRoot, "temp"),
            secureStore = keyValueStore,
            userScope = "student-vault-1",
            biometricsAvailable = { false },
        )
    }

    @After
    fun tearDown() {
        vaultStore.lock()
        testScope.cancel()
        sandboxRoot.deleteRecursively()
    }

    @Test
    fun vaultLockedPinSetupValidationAndUnlockFlow() {
        composeTestRule.setContent {
            KeBenTheme(appearance = AppAppearance.LIGHT) {
                CompositionLocalProvider(LocalReduceMotion provides true) {
                    EvidenceVaultScreen(
                        appState = appState,
                        vault = vaultStore,
                        biometrics = unavailableBiometrics,
                        onOpenSettings = {},
                        onTriggerSensitiveRedReport = { _, _ -> },
                        onCreateReportWithVaultItem = {},
                    )
                }
            }
        }

        composeTestRule
            .onNode(hasText("Két") and isHeading())
            .assertIsDisplayed()
        composeTestRule
            .onNode(hasText("Két đang khóa") and isHeading())
            .assertIsDisplayed()
        composeTestRule
            .onNodeWithContentDescription("Cài đặt")
            .assertIsDisplayed()
            .assertHasClickAction()

        val createPinButton = composeTestRule.onNodeWithText("Tạo mã PIN và mở khóa")
        createPinButton
            .performScrollTo()
            .assertIsDisplayed()
            .assertIsNotEnabled()

        val newPinField = composeTestRule.onNode(
            hasSetTextAction() and hasContentDescription("Tạo mã PIN Két (4–12 chữ số)"),
        )
        val confirmPinField = composeTestRule.onNode(
            hasSetTextAction() and hasContentDescription("Nhập lại mã PIN"),
        )

        newPinField.performScrollTo().performTextReplacement("123")
        composeTestRule
            .onNodeWithText("3/12 chữ số (cần 4–12)")
            .performScrollTo()
            .assertIsDisplayed()
        createPinButton.assertIsNotEnabled()

        newPinField.performScrollTo().performTextReplacement("1234")
        composeTestRule
            .onNodeWithText("4/12 chữ số (cần 4–12)")
            .performScrollTo()
            .assertIsDisplayed()

        confirmPinField.performScrollTo().performTextReplacement("1235")
        composeTestRule
            .onNodeWithText("Hai lần nhập mã PIN chưa khớp.")
            .performScrollTo()
            .assertIsDisplayed()
        confirmPinField.assert(SemanticsMatcher.keyIsDefined(SemanticsProperties.Error))
        createPinButton.assertIsNotEnabled()

        composeTestRule
            .onNodeWithContentDescription("Hiện mã PIN mới")
            .performScrollTo()
            .assertHasClickAction()
            .performClick()
        composeTestRule
            .onNodeWithContentDescription("Ẩn mã PIN mới")
            .performScrollTo()
            .assertIsDisplayed()

        confirmPinField.performScrollTo().performTextReplacement("1234")
        composeTestRule
            .onNodeWithText("Hai lần nhập mã PIN chưa khớp.")
            .assertDoesNotExist()
        createPinButton
            .performScrollTo()
            .assertIsEnabled()
            .performClick()

        composeTestRule.waitUntil(timeoutMillis = 15_000L) {
            composeTestRule
                .onAllNodesWithText("Chưa có bằng chứng")
                .fetchSemanticsNodes()
                .isNotEmpty()
        }

        composeTestRule
            .onNode(hasText("Chưa có bằng chứng") and isHeading())
            .assertIsDisplayed()
        composeTestRule
            .onNodeWithContentDescription("Thêm bằng chứng")
            .assertIsDisplayed()
            .assertHasClickAction()
        composeTestRule
            .onNodeWithContentDescription("Khóa Két ngay")
            .assertIsDisplayed()
            .assertHasClickAction()
            .performClick()

        composeTestRule.waitUntil(timeoutMillis = 5_000L) {
            composeTestRule
                .onAllNodesWithText("Két đang khóa")
                .fetchSemanticsNodes()
                .isNotEmpty()
        }

        val unlockPinField = composeTestRule.onNode(
            hasSetTextAction() and hasContentDescription("Nhập mã PIN Két"),
        )
        val unlockPinButton = composeTestRule.onNodeWithText("Mở khóa bằng mã PIN")

        unlockPinButton.performScrollTo().assertIsNotEnabled()
        unlockPinField.performScrollTo().performTextReplacement("9999")
        unlockPinButton.performScrollTo().assertIsEnabled().performClick()

        composeTestRule.waitUntil(timeoutMillis = 15_000L) {
            composeTestRule
                .onAllNodesWithText("Mã PIN không đúng. Vui lòng thử lại.")
                .fetchSemanticsNodes()
                .isNotEmpty()
        }

        composeTestRule
            .onNode(
                SemanticsMatcher.expectValue(
                    SemanticsProperties.LiveRegion,
                    LiveRegionMode.Assertive,
                ) and hasAnyDescendant(hasText("Mã PIN không đúng. Vui lòng thử lại.")),
            )
            .performScrollTo()
            .assertIsDisplayed()

        unlockPinField.performScrollTo().performTextReplacement("1234")
        unlockPinButton.performScrollTo().assertIsEnabled().performClick()

        composeTestRule.waitUntil(timeoutMillis = 15_000L) {
            composeTestRule
                .onAllNodesWithText("Chưa có bằng chứng")
                .fetchSemanticsNodes()
                .isNotEmpty()
        }

        composeTestRule
            .onNode(hasText("Chưa có bằng chứng") and isHeading())
            .assertIsDisplayed()
    }

    @Test
    fun passcodeSheetSetupExposesKeypadDotAndMismatchSemantics() {
        composeTestRule.setContent {
            KeBenTheme(appearance = AppAppearance.LIGHT) {
                CompositionLocalProvider(LocalReduceMotion provides true) {
                    PasscodeSheet(
                        mode = PasscodeSheetMode.SETUP,
                        appState = appState,
                        vault = vaultStore,
                        biometrics = unavailableBiometrics,
                        onDismiss = {},
                    )
                }
            }
        }

        composeTestRule
            .onNode(hasText("Tạo mã khóa 4 chữ số") and isHeading())
            .assertIsDisplayed()
        composeTestRule
            .onNodeWithText("Bước 1/2")
            .assertIsDisplayed()
        composeTestRule
            .onNodeWithContentDescription("Hủy")
            .assertIsDisplayed()
            .assertHasClickAction()
        composeTestRule
            .onNodeWithContentDescription("Đã nhập 0 trên 4 chữ số")
            .assert(hasStateDescription("0 trên 4 chữ số"))
        composeTestRule
            .onNodeWithContentDescription("Xóa chữ số vừa nhập")
            .performScrollTo()
            .assert(SemanticsMatcher.expectValue(SemanticsProperties.Role, Role.Button))
            .assertIsNotEnabled()

        composeTestRule
            .onNodeWithContentDescription("1")
            .performScrollTo()
            .assert(SemanticsMatcher.expectValue(SemanticsProperties.Role, Role.Button))
            .assertHasClickAction()
            .performClick()
        composeTestRule.onNodeWithContentDescription("2").performScrollTo().performClick()
        composeTestRule.onNodeWithContentDescription("3").performScrollTo().performClick()

        composeTestRule
            .onNodeWithContentDescription("Đã nhập 3 trên 4 chữ số")
            .assert(hasStateDescription("3 trên 4 chữ số"))
        composeTestRule
            .onNodeWithContentDescription("Xóa chữ số vừa nhập")
            .performScrollTo()
            .assertIsEnabled()
            .performClick()
        composeTestRule
            .onNodeWithContentDescription("Đã nhập 2 trên 4 chữ số")
            .assert(hasStateDescription("2 trên 4 chữ số"))

        composeTestRule.onNodeWithContentDescription("3").performScrollTo().performClick()
        composeTestRule.onNodeWithContentDescription("4").performScrollTo().performClick()

        composeTestRule
            .onNode(hasText("Nhập lại mã khóa") and isHeading())
            .performScrollTo()
            .assertIsDisplayed()
        composeTestRule
            .onNodeWithText("Bước 2/2")
            .performScrollTo()
            .assertIsDisplayed()

        composeTestRule.onNodeWithContentDescription("1").performScrollTo().performClick()
        composeTestRule.onNodeWithContentDescription("2").performScrollTo().performClick()
        composeTestRule.onNodeWithContentDescription("3").performScrollTo().performClick()
        composeTestRule.onNodeWithContentDescription("5").performScrollTo().performClick()

        composeTestRule
            .onNode(hasText("Tạo mã khóa 4 chữ số") and isHeading())
            .performScrollTo()
            .assertIsDisplayed()
        composeTestRule
            .onNode(
                hasText("Hai lần nhập không khớp. Tạo lại mã 4 chữ số.") and
                    SemanticsMatcher.expectValue(
                        SemanticsProperties.LiveRegion,
                        LiveRegionMode.Assertive,
                    ),
            )
            .performScrollTo()
            .assertIsDisplayed()
        composeTestRule
            .onNodeWithContentDescription("Đã nhập 0 trên 4 chữ số")
            .performScrollTo()
            .assert(hasStateDescription("0 trên 4 chữ số"))
    }

    @Test
    fun privacyShieldHostTogglesOverlayVisibilityAndHidesUnderlyingAccessibility() {
        var forceShieldVisible by mutableStateOf(false)
        val localController = PrivacyAutoLockController(
            coroutineScope = testScope,
            processLifecycleOwner = TestProcessLifecycleOwner(),
        )

        composeTestRule.setContent {
            KeBenTheme(appearance = AppAppearance.LIGHT) {
                CompositionLocalProvider(LocalReduceMotion provides true) {
                    PrivacyShieldHost(
                        isSessionActive = true,
                        forceShieldVisible = forceShieldVisible,
                        autoLockController = localController,
                    ) {
                        Box(modifier = Modifier.fillMaxSize()) {
                            Button(onClick = {}) {
                                Text("Nội dung riêng tư")
                            }
                        }
                    }
                }
            }
        }

        composeTestRule
            .onNodeWithText("Nội dung riêng tư")
            .assertIsDisplayed()
            .assertHasClickAction()
        composeTestRule
            .onNodeWithContentDescription(PRIVACY_SHIELD_CONTENT_DESCRIPTION)
            .assertDoesNotExist()

        composeTestRule.runOnIdle {
            forceShieldVisible = true
        }
        composeTestRule.waitForIdle()

        composeTestRule
            .onNodeWithContentDescription(PRIVACY_SHIELD_CONTENT_DESCRIPTION)
            .assertIsDisplayed()
        composeTestRule
            .onNodeWithText("Nội dung riêng tư")
            .assertDoesNotExist()

        composeTestRule.runOnIdle {
            forceShieldVisible = false
        }
        composeTestRule.waitForIdle()

        composeTestRule
            .onNodeWithContentDescription(PRIVACY_SHIELD_CONTENT_DESCRIPTION)
            .assertDoesNotExist()
        composeTestRule
            .onNodeWithText("Nội dung riêng tư")
            .assertIsDisplayed()
    }

    @Test
    fun vaultAndPrivacyOverlayRenderInLightAndDarkThemes() {
        var activeAppearance by mutableStateOf(AppAppearance.LIGHT)
        var showPrivacyOverlay by mutableStateOf(false)
        var observedDarkTheme = false

        composeTestRule.setContent {
            KeBenTheme(appearance = activeAppearance) {
                observedDarkTheme = KeBenTheme.isDark
                CompositionLocalProvider(LocalReduceMotion provides true) {
                    if (showPrivacyOverlay) {
                        PrivacyShieldOverlay(modifier = Modifier.fillMaxSize())
                    } else {
                        EvidenceVaultScreen(
                            appState = appState,
                            vault = vaultStore,
                            biometrics = unavailableBiometrics,
                            onOpenSettings = {},
                            onTriggerSensitiveRedReport = { _, _ -> },
                            onCreateReportWithVaultItem = {},
                            modifier = Modifier.fillMaxSize(),
                        )
                    }
                }
            }
        }

        composeTestRule.waitForIdle()
        assertFalse(observedDarkTheme)
        composeTestRule
            .onNode(hasText("Két đang khóa") and isHeading())
            .performScrollTo()
            .assertIsDisplayed()

        composeTestRule.runOnIdle {
            activeAppearance = AppAppearance.DARK
        }
        composeTestRule.waitForIdle()
        assertTrue(observedDarkTheme)
        composeTestRule
            .onNode(hasText("Két đang khóa") and isHeading())
            .performScrollTo()
            .assertIsDisplayed()

        composeTestRule.runOnIdle {
            showPrivacyOverlay = true
            activeAppearance = AppAppearance.LIGHT
        }
        composeTestRule.waitForIdle()
        assertFalse(observedDarkTheme)
        composeTestRule
            .onNodeWithContentDescription(PRIVACY_SHIELD_CONTENT_DESCRIPTION)
            .assertIsDisplayed()

        composeTestRule.runOnIdle {
            activeAppearance = AppAppearance.DARK
        }
        composeTestRule.waitForIdle()
        assertTrue(observedDarkTheme)
        composeTestRule
            .onNodeWithContentDescription(PRIVACY_SHIELD_CONTENT_DESCRIPTION)
            .assertIsDisplayed()
    }
}
