package com.keben.app

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.assert
import androidx.compose.ui.test.assertHasClickAction
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsEnabled
import androidx.compose.ui.test.hasAnyDescendant
import androidx.compose.ui.test.hasClickAction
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
import androidx.compose.ui.test.performSemanticsAction
import androidx.compose.ui.test.performTextInput
import androidx.compose.ui.test.performTextReplacement
import androidx.test.ext.junit.runners.AndroidJUnit4
import com.keben.app.app.AppState
import com.keben.app.app.FriendRealtimeHub
import com.keben.app.core.design.AppAppearance
import com.keben.app.core.design.KeBenTheme
import com.keben.app.core.design.LocalReduceMotion
import com.keben.app.core.security.SecureKeyValueStore
import com.keben.app.core.security.SessionStore
import com.keben.app.features.auth.AuthScreen
import com.keben.app.features.onboarding.IntroScreen
import com.keben.app.features.report.UrgentHoldButton
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

private class AuthTestKeyValueStore : SecureKeyValueStore {
    private val entries = HashMap<String, ByteArray>()

    override fun loadItem(service: String, account: String): ByteArray? =
        entries["$service|$account"]?.copyOf()

    override fun saveItem(data: ByteArray, service: String, account: String) {
        entries["$service|$account"] = data.copyOf()
    }

    override fun deleteItem(service: String, account: String) {
        entries.remove("$service|$account")
    }
}

@RunWith(AndroidJUnit4::class)
class AuthAndReportSemanticsTest {
    @get:Rule
    val composeTestRule = createComposeRule()

    private lateinit var testScope: CoroutineScope

    @Before
    fun setUp() {
        testScope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)
    }

    @After
    fun tearDown() {
        testScope.cancel()
    }

    @Test
    fun introStage1ToStage2UnderReduceMotionExposesTalkBackActions() {
        var loginClickCount = 0
        var registerClickCount = 0

        composeTestRule.setContent {
            KeBenTheme(appearance = AppAppearance.LIGHT) {
                CompositionLocalProvider(LocalReduceMotion provides true) {
                    IntroScreen(
                        onLogin = { loginClickCount += 1 },
                        onRegister = { registerClickCount += 1 },
                    )
                }
            }
        }

        composeTestRule
            .onNode(hasText("Kề Bên") and isHeading())
            .assertIsDisplayed()
        composeTestRule
            .onNodeWithContentDescription("Tiếp tục")
            .assertIsDisplayed()
            .assert(SemanticsMatcher.expectValue(SemanticsProperties.Role, Role.Button))
            .assertHasClickAction()
        composeTestRule
            .onNodeWithText("Đăng nhập")
            .assertDoesNotExist()
        composeTestRule
            .onNodeWithText("Đăng ký bằng mã mời")
            .assertDoesNotExist()

        composeTestRule
            .onNodeWithContentDescription("Tiếp tục")
            .performClick()

        composeTestRule
            .onNodeWithContentDescription("Tiếp tục")
            .assertDoesNotExist()
        composeTestRule
            .onNode(hasText("Kề Bên") and isHeading())
            .assertIsDisplayed()
        composeTestRule
            .onNodeWithText("An toàn và kín đáo để lên tiếng")
            .assertIsDisplayed()

        composeTestRule
            .onNodeWithText("Đăng nhập")
            .assertIsDisplayed()
            .assertIsEnabled()
            .assertHasClickAction()
            .performClick()

        composeTestRule
            .onNodeWithText("Đăng ký bằng mã mời")
            .assertIsDisplayed()
            .assert(SemanticsMatcher.expectValue(SemanticsProperties.Role, Role.Button))
            .assertHasClickAction()
            .performClick()

        assertEquals(1, loginClickCount)
        assertEquals(1, registerClickCount)
    }

    @Test
    fun authScreenLoginAndRegisterValidationExposeErrorSemantics() {
        val appState = createSignedOutAppState()

        composeTestRule.setContent {
            KeBenTheme(appearance = AppAppearance.LIGHT) {
                CompositionLocalProvider(LocalReduceMotion provides true) {
                    AuthScreen(appState = appState)
                }
            }
        }

        composeTestRule
            .onNodeWithContentDescription("Tiếp tục")
            .performClick()
        composeTestRule
            .onNodeWithText("Đăng nhập")
            .performClick()

        composeTestRule
            .onNode(hasText("Đăng nhập") and isHeading())
            .assertIsDisplayed()
        composeTestRule
            .onNodeWithContentDescription("Quay lại")
            .assertIsDisplayed()
            .assertHasClickAction()

        composeTestRule
            .onNode(hasText("Đăng nhập") and hasClickAction())
            .performScrollTo()
            .performClick()

        assertAssertiveErrorBannerDisplayed("Nhập tên đăng nhập để tiếp tục.")

        composeTestRule
            .onNode(hasSetTextAction() and hasText("Tài khoản hoặc biệt danh"))
            .performScrollTo()
            .performTextInput("hocsinh01")

        composeTestRule
            .onNode(hasText("Đăng nhập") and hasClickAction())
            .performScrollTo()
            .performClick()

        assertAssertiveErrorBannerDisplayed("Nhập mật khẩu để tiếp tục.")

        composeTestRule
            .onNode(hasSetTextAction() and hasText("Mật khẩu"))
            .performScrollTo()
            .performTextInput("secret")

        composeTestRule
            .onNodeWithContentDescription("Hiện mật khẩu")
            .performScrollTo()
            .assertIsDisplayed()
            .assertHasClickAction()
            .performClick()
        composeTestRule
            .onNodeWithContentDescription("Ẩn mật khẩu")
            .performScrollTo()
            .assertIsDisplayed()
            .assertHasClickAction()

        composeTestRule
            .onNodeWithText("Đăng ký")
            .performScrollTo()
            .performClick()

        composeTestRule
            .onNode(hasText("Tạo tài khoản") and isHeading())
            .assertIsDisplayed()

        composeTestRule
            .onNode(hasText("Tạo tài khoản") and hasClickAction())
            .performScrollTo()
            .performClick()

        assertAssertiveErrorBannerDisplayed("Nhập mã mời của trường.")

        composeTestRule
            .onNode(hasSetTextAction() and hasText("Mã mời"))
            .performScrollTo()
            .performTextInput("TRUONG2026")
        composeTestRule
            .onNode(hasSetTextAction() and hasText("Tài khoản hoặc biệt danh"))
            .performScrollTo()
            .performTextInput("hocsinh02")
        composeTestRule
            .onNode(hasSetTextAction() and hasText("Mật khẩu (từ 6 ký tự)"))
            .performScrollTo()
            .performTextInput("123456")
        composeTestRule
            .onNode(hasSetTextAction() and hasText("Nhập lại mật khẩu"))
            .performScrollTo()
            .performTextInput("12345")

        composeTestRule
            .onNode(hasSetTextAction() and hasStateDescription("Mật khẩu xác nhận chưa khớp"))
            .assertExists()
        composeTestRule
            .onNode(
                hasText("Mật khẩu xác nhận chưa khớp.") and
                    SemanticsMatcher.expectValue(
                        SemanticsProperties.LiveRegion,
                        LiveRegionMode.Polite,
                    ),
            )
            .performScrollTo()
            .assertIsDisplayed()

        composeTestRule
            .onNode(hasText("Tạo tài khoản") and hasClickAction())
            .performScrollTo()
            .performClick()

        assertAssertiveErrorBannerDisplayed("Mật khẩu xác nhận chưa khớp.")

        composeTestRule
            .onAllNodes(hasSetTextAction())[4]
            .performScrollTo()
            .performTextReplacement("123456")

        composeTestRule
            .onNode(hasSetTextAction() and hasStateDescription("Mật khẩu xác nhận đã khớp"))
            .assertExists()
    }

    @Test
    fun urgentHoldButtonTriggersImmediatelyThroughAccessibleClickAction() {
        var triggerCount = 0

        composeTestRule.setContent {
            KeBenTheme(appearance = AppAppearance.LIGHT) {
                CompositionLocalProvider(LocalReduceMotion provides true) {
                    UrgentHoldButton(
                        silentVibrate = true,
                        onTriggered = { triggerCount += 1 },
                    )
                }
            }
        }

        val urgentNode = composeTestRule.onNodeWithContentDescription("Báo khẩn cấp")
        urgentNode
            .assertIsDisplayed()
            .assert(SemanticsMatcher.expectValue(SemanticsProperties.Role, Role.Button))
            .assert(hasStateDescription("Giữ 2,5 giây khi cần giúp ngay"))
            .assertHasClickAction()

        val clickAction = urgentNode.fetchSemanticsNode().config[SemanticsActions.OnClick]
        assertEquals("Mở báo khẩn cấp ngay", clickAction.label)

        urgentNode.performSemanticsAction(SemanticsActions.OnClick)
        composeTestRule.waitForIdle()
        assertEquals(1, triggerCount)

        urgentNode.performClick()
        composeTestRule.waitUntil(timeoutMillis = 5_000L) {
            composeTestRule
                .onAllNodesWithText("Mở ngay")
                .fetchSemanticsNodes()
                .isNotEmpty()
        }

        composeTestRule
            .onNode(
                hasText("Giữ đủ 2,5 giây để báo khẩn cấp.") and
                    SemanticsMatcher.expectValue(
                        SemanticsProperties.LiveRegion,
                        LiveRegionMode.Polite,
                    ),
            )
            .assertIsDisplayed()

        composeTestRule
            .onNodeWithText("Mở ngay")
            .assertIsDisplayed()
            .assert(hasStateDescription("Mở thẳng luồng báo cáo nguy hiểm tức thời không cần giữ"))
            .assertHasClickAction()
            .performClick()

        composeTestRule.waitForIdle()
        assertEquals(2, triggerCount)
    }

    @Test
    fun introAndUrgentHoldRenderInLightAndDarkThemes() {
        var activeAppearance by mutableStateOf(AppAppearance.LIGHT)
        var showUrgentHold by mutableStateOf(false)
        var observedDarkTheme = false

        composeTestRule.setContent {
            KeBenTheme(appearance = activeAppearance) {
                observedDarkTheme = KeBenTheme.isDark
                CompositionLocalProvider(LocalReduceMotion provides true) {
                    if (showUrgentHold) {
                        Column(modifier = Modifier.fillMaxSize()) {
                            UrgentHoldButton(
                                silentVibrate = true,
                                onTriggered = {},
                            )
                        }
                    } else {
                        IntroScreen(
                            onLogin = {},
                            onRegister = {},
                            modifier = Modifier.fillMaxSize(),
                        )
                    }
                }
            }
        }

        composeTestRule.waitForIdle()
        assertFalse(observedDarkTheme)
        composeTestRule.onNodeWithContentDescription("Tiếp tục").assertIsDisplayed()

        composeTestRule.runOnIdle {
            activeAppearance = AppAppearance.DARK
        }
        composeTestRule.waitForIdle()
        assertTrue(observedDarkTheme)
        composeTestRule.onNodeWithContentDescription("Tiếp tục").assertIsDisplayed()

        composeTestRule.runOnIdle {
            showUrgentHold = true
            activeAppearance = AppAppearance.LIGHT
        }
        composeTestRule.waitForIdle()
        assertFalse(observedDarkTheme)
        composeTestRule.onNodeWithContentDescription("Báo khẩn cấp").assertIsDisplayed()

        composeTestRule.runOnIdle {
            activeAppearance = AppAppearance.DARK
        }
        composeTestRule.waitForIdle()
        assertTrue(observedDarkTheme)
        composeTestRule.onNodeWithContentDescription("Báo khẩn cấp").assertIsDisplayed()
    }

    private fun createSignedOutAppState(): AppState {
        return AppState(
            sessionStore = SessionStore(AuthTestKeyValueStore()),
            friendRealtime = FriendRealtimeHub(externalScope = testScope),
            externalScope = testScope,
        )
    }

    private fun assertAssertiveErrorBannerDisplayed(expectedMessage: String) {
        composeTestRule
            .onNode(
                SemanticsMatcher.expectValue(
                    SemanticsProperties.LiveRegion,
                    LiveRegionMode.Assertive,
                ) and hasAnyDescendant(hasText(expectedMessage)),
            )
            .performScrollTo()
            .assertIsDisplayed()
    }
}
