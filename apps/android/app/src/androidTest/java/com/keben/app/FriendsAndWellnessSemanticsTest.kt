package com.keben.app

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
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
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.assertIsNotSelected
import androidx.compose.ui.test.assertIsSelected
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasStateDescription
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.isHeading
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onAllNodesWithContentDescription
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.unit.dp
import androidx.fragment.app.FragmentActivity
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import com.keben.app.app.AppState
import com.keben.app.app.FriendRealtimeHub
import com.keben.app.core.design.AppAppearance
import com.keben.app.core.design.KeBenTheme
import com.keben.app.core.design.LocalReduceMotion
import com.keben.app.core.models.AuthSession
import com.keben.app.core.models.FriendEntry
import com.keben.app.core.models.FriendMessage
import com.keben.app.core.models.FriendMessageReaction
import com.keben.app.core.models.FriendMessageReactionResult
import com.keben.app.core.models.FriendMessagesResponse
import com.keben.app.core.models.FriendReactionPalette
import com.keben.app.core.models.KeBenJson
import com.keben.app.core.models.MoodCheckin
import com.keben.app.core.models.MoodTrendCalendar
import com.keben.app.core.models.Who5Assessment
import com.keben.app.core.networking.APIClient
import com.keben.app.core.notifications.MessageNotificationCenter
import com.keben.app.core.notifications.NotificationSoundPlayer
import com.keben.app.core.security.BiometricAuthenticator
import com.keben.app.core.security.BiometricOutcome
import com.keben.app.core.security.SecureKeyValueStore
import com.keben.app.core.security.SessionStore
import com.keben.app.features.friends.FriendChatScreen
import com.keben.app.features.vault.EvidenceVaultStore
import com.keben.app.features.wellness.MoodTrendStrip
import com.keben.app.features.wellness.WellnessScreen
import com.keben.app.features.wellness.Who5HistoryChart
import com.keben.app.features.wellness.Who5ReflectionSheet
import com.keben.app.features.wellness.Who5RingGauge
import java.io.File
import java.time.Instant
import java.time.ZoneId
import java.time.temporal.ChronoUnit
import java.util.UUID
import java.util.concurrent.atomic.AtomicInteger
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import okhttp3.Interceptor
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Protocol
import okhttp3.Response
import okhttp3.ResponseBody.Companion.toResponseBody
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

private class WellnessTestKeyValueStore : SecureKeyValueStore {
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

private class UnavailableWellnessBiometrics : BiometricAuthenticator {
    override fun canAuthenticate(): Boolean = false

    override fun label(): String = "Vân tay"

    override suspend fun authenticate(
        activity: FragmentActivity,
        title: String,
        subtitle: String,
    ): BiometricOutcome = BiometricOutcome.UNAVAILABLE
}

@RunWith(AndroidJUnit4::class)
class FriendsAndWellnessSemanticsTest {
    @get:Rule
    val composeTestRule = createComposeRule()

    private lateinit var testScope: CoroutineScope
    private lateinit var sandboxRoot: File
    private lateinit var soundPlayer: NotificationSoundPlayer
    private val unavailableBiometrics = UnavailableWellnessBiometrics()

    @Before
    fun setUp() {
        testScope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)
        val targetContext = InstrumentationRegistry.getInstrumentation().targetContext
        sandboxRoot = File(targetContext.cacheDir, "keben-wellness-ui-test-${UUID.randomUUID()}")
        soundPlayer = NotificationSoundPlayer(targetContext)
    }

    @After
    fun tearDown() {
        soundPlayer.release()
        testScope.cancel()
        sandboxRoot.deleteRecursively()
    }

    @Test
    fun wellnessMoodSelectionAndContextTagsExposeTalkBackSemantics() {
        val (appState, vaultStore) = createStudentStateAndVault()

        composeTestRule.setContent {
            KeBenTheme(appearance = AppAppearance.LIGHT) {
                CompositionLocalProvider(LocalReduceMotion provides true) {
                    WellnessScreen(
                        appState = appState,
                        vault = vaultStore,
                        biometrics = unavailableBiometrics,
                        onOpenSettings = {},
                        onOpenCompanion = {},
                        onOpenReport = {},
                    )
                }
            }
        }

        composeTestRule
            .onNode(hasText("Cảm xúc") and isHeading())
            .assertIsDisplayed()
        composeTestRule
            .onNode(hasText("Hôm nay bạn thế nào?") and isHeading())
            .performScrollTo()
            .assertIsDisplayed()

        val expectedMoodDescriptions = listOf(
            "Rất tệ, mức 1 trên 5",
            "Không vui, mức 2 trên 5",
            "Bình thường, mức 3 trên 5",
            "Khá ổn, mức 4 trên 5",
            "Vui vẻ, mức 5 trên 5",
        )
        expectedMoodDescriptions.forEach { description ->
            composeTestRule
                .onNodeWithContentDescription(description)
                .performScrollTo()
                .assertIsDisplayed()
                .assert(SemanticsMatcher.expectValue(SemanticsProperties.Role, Role.RadioButton))
                .assertHasClickAction()
                .assertIsNotSelected()
        }

        composeTestRule
            .onNodeWithText("Lưu cảm xúc")
            .assertDoesNotExist()

        val levelFourMoodNode = composeTestRule.onNodeWithContentDescription("Khá ổn, mức 4 trên 5")
        levelFourMoodNode
            .performScrollTo()
            .performClick()
        levelFourMoodNode.assertIsSelected()

        val expectedTags = listOf("Ở lớp", "Trên mạng", "Ở nhà", "Với bạn bè")
        expectedTags.forEach { tagLabel ->
            composeTestRule
                .onNodeWithText(tagLabel)
                .performScrollTo()
                .assertIsDisplayed()
                .assert(SemanticsMatcher.expectValue(SemanticsProperties.Role, Role.Checkbox))
                .assertHasClickAction()
                .assertIsNotSelected()
        }

        val classroomTagNode = composeTestRule.onNodeWithText("Ở lớp")
        classroomTagNode.performScrollTo().performClick()
        classroomTagNode.assertIsSelected()
        classroomTagNode.performClick()
        classroomTagNode.assertIsNotSelected()

        composeTestRule
            .onNodeWithText("Lưu cảm xúc")
            .performScrollTo()
            .assertIsDisplayed()
            .assertIsEnabled()

        levelFourMoodNode.performScrollTo().performClick()
        levelFourMoodNode.assertIsNotSelected()
        composeTestRule
            .onNodeWithText("Lưu cảm xúc")
            .assertDoesNotExist()

        vaultStore.lock()
    }

    @Test
    fun who5ReflectionSheetProgressAndOptionsExposeSemantics() {
        val (appState, vaultStore) = createStudentStateAndVault()

        composeTestRule.setContent {
            KeBenTheme(appearance = AppAppearance.LIGHT) {
                CompositionLocalProvider(LocalReduceMotion provides true) {
                    Who5ReflectionSheet(
                        appState = appState,
                        onSubmitted = {},
                        onOpenCompanion = {},
                        onOpenReport = {},
                        onDismiss = {},
                    )
                }
            }
        }

        composeTestRule
            .onNode(hasText("Nhìn lại 2 tuần") and isHeading())
            .assertIsDisplayed()
        composeTestRule
            .onNodeWithContentDescription("Đóng")
            .assertIsDisplayed()
            .assertHasClickAction()
        composeTestRule
            .onNodeWithText("Câu 1/5")
            .performScrollTo()
            .assertIsDisplayed()
        composeTestRule
            .onNode(hasText("Tôi cảm thấy vui vẻ và phấn chấn") and isHeading())
            .performScrollTo()
            .assertIsDisplayed()

        composeTestRule
            .onNodeWithContentDescription("Câu 1, chưa trả lời")
            .performScrollTo()
            .assert(SemanticsMatcher.expectValue(SemanticsProperties.Role, Role.Tab))
            .assertIsSelected()
        for (questionNumber in 2..5) {
            composeTestRule
                .onNodeWithContentDescription("Câu $questionNumber, chưa trả lời")
                .performScrollTo()
                .assert(SemanticsMatcher.expectValue(SemanticsProperties.Role, Role.Tab))
                .assertIsNotSelected()
        }

        val nextButton = composeTestRule.onNodeWithText("Tiếp theo")
        nextButton
            .assertIsDisplayed()
            .assertIsNotEnabled()

        val scoreFourOption = composeTestRule.onNodeWithContentDescription("Hầu hết thời gian, 4 điểm")
        scoreFourOption
            .performScrollTo()
            .assertIsDisplayed()
            .assert(SemanticsMatcher.expectValue(SemanticsProperties.Role, Role.RadioButton))
            .assertHasClickAction()
            .assertIsNotSelected()
            .performClick()

        scoreFourOption.assertIsSelected()
        composeTestRule
            .onNodeWithContentDescription("Câu 1, đã trả lời")
            .performScrollTo()
            .assertIsSelected()
        nextButton
            .assertIsEnabled()
            .performClick()

        composeTestRule
            .onNodeWithText("Câu 2/5")
            .performScrollTo()
            .assertIsDisplayed()
        composeTestRule
            .onNode(hasText("Tôi cảm thấy bình tĩnh và thư giãn") and isHeading())
            .performScrollTo()
            .assertIsDisplayed()
        composeTestRule
            .onNodeWithContentDescription("Câu 2, chưa trả lời")
            .performScrollTo()
            .assertIsSelected()
        nextButton.assertIsNotEnabled()

        composeTestRule
            .onNodeWithContentDescription("Câu trước")
            .assertIsDisplayed()
            .assertHasClickAction()
            .performClick()

        composeTestRule
            .onNodeWithText("Câu 1/5")
            .performScrollTo()
            .assertIsDisplayed()
        scoreFourOption
            .performScrollTo()
            .assertIsSelected()

        vaultStore.lock()
    }

    @Test
    fun wellnessChartsExposeRingGaugeMoodStripAndWho5BreakdownSemantics() {
        val referenceInstant = Instant.parse("2026-02-10T10:00:00Z")
        val earlierDayInstant = referenceInstant.minus(2, ChronoUnit.DAYS)
        val moodCheckins = listOf(
            MoodCheckin(
                id = "checkin-today",
                userId = "student-wellness-1",
                moodLevel = 4,
                contextTag = "Ở lớp",
                createdAt = referenceInstant.toString(),
            ),
            MoodCheckin(
                id = "checkin-earlier",
                userId = "student-wellness-1",
                moodLevel = 2,
                contextTag = "Ở nhà",
                createdAt = earlierDayInstant.toString(),
            ),
        )
        val trendBuckets = MoodTrendCalendar.buildBuckets(
            checkins = moodCheckins,
            referenceInstant = referenceInstant,
            zoneId = ZoneId.systemDefault(),
            days = 7,
        )
        val todayBucket = trendBuckets.last()

        val latestAssessment = Who5Assessment(
            id = "who5-latest",
            userId = "student-wellness-1",
            q1 = 4,
            q2 = 4,
            q3 = 3,
            q4 = 4,
            q5 = 3,
            totalScore = 18,
            createdAt = "2026-02-10T10:00:00Z",
        )
        val olderAssessment = Who5Assessment(
            id = "who5-older",
            userId = "student-wellness-1",
            q1 = 2,
            q2 = 3,
            q3 = 2,
            q4 = 2,
            q5 = 2,
            totalScore = 11,
            createdAt = "2026-02-01T10:00:00Z",
        )

        composeTestRule.setContent {
            KeBenTheme(appearance = AppAppearance.LIGHT) {
                CompositionLocalProvider(LocalReduceMotion provides true) {
                    Column(
                        modifier = Modifier
                            .fillMaxSize()
                            .verticalScroll(rememberScrollState())
                            .padding(16.dp),
                        verticalArrangement = Arrangement.spacedBy(20.dp),
                    ) {
                        Who5RingGauge(
                            score = 18,
                            suggestCounselor = false,
                        )
                        MoodTrendStrip(buckets = trendBuckets)
                        Who5HistoryChart(assessments = listOf(latestAssessment, olderAssessment))
                    }
                }
            }
        }

        composeTestRule
            .onNodeWithContentDescription("Điểm Nhìn lại 2 tuần: 18 trên 25, tương đương 72 phần trăm")
            .performScrollTo()
            .assertIsDisplayed()

        composeTestRule
            .onNode(
                hasContentDescription(
                    "Biểu đồ 7 ngày qua, đã ghi nhận 2 ngày",
                    substring = true,
                ),
            )
            .performScrollTo()
            .assertIsDisplayed()

        val todayBucketNode = composeTestRule.onNodeWithContentDescription(
            "Ngày ${todayBucket.fullDayLabel}, hôm nay: Khá ổn, mức 4 trên 5",
        )
        todayBucketNode
            .performScrollTo()
            .assertIsDisplayed()
            .assert(SemanticsMatcher.expectValue(SemanticsProperties.Role, Role.Button))
            .assertHasClickAction()
            .assertIsNotSelected()
            .performClick()

        todayBucketNode.assertIsSelected()
        composeTestRule
            .onNode(
                hasText("${todayBucket.fullDayLabel} · Khá ổn") and
                    SemanticsMatcher.expectValue(
                        SemanticsProperties.LiveRegion,
                        LiveRegionMode.Polite,
                    ),
            )
            .performScrollTo()
            .assertIsDisplayed()

        val chartNode = composeTestRule.onNode(
            hasContentDescription("Biểu đồ Nhìn lại 2 tuần gồm 2 lần ghi nhận.", substring = true),
        )
        chartNode
            .performScrollTo()
            .assertIsDisplayed()
            .assert(
                SemanticsMatcher.expectValue(
                    SemanticsProperties.LiveRegion,
                    LiveRegionMode.Polite,
                ),
            )

        val initialStateDescription = chartNode
            .fetchSemanticsNode()
            .config[SemanticsProperties.StateDescription]
        assertTrue(initialStateDescription.startsWith("Lần 2 trên 2, ngày "))
        assertTrue(initialStateDescription.endsWith(": 18 trên 25 điểm (72 phần trăm), mức Tích cực"))

        val previousAction = chartNode
            .fetchSemanticsNode()
            .config[SemanticsActions.CustomActions]
            .first { action -> action.label == "Xem lần đánh giá trước" }
        composeTestRule.runOnIdle {
            assertTrue(previousAction.action())
        }
        composeTestRule.waitForIdle()

        val olderStateDescription = chartNode
            .fetchSemanticsNode()
            .config[SemanticsProperties.StateDescription]
        assertTrue(olderStateDescription.startsWith("Lần 1 trên 2, ngày "))
        assertTrue(olderStateDescription.endsWith(": 11 trên 25 điểm (44 phần trăm), mức Cần chú ý"))
        val updatedActionLabels = chartNode
            .fetchSemanticsNode()
            .config[SemanticsActions.CustomActions]
            .map { action -> action.label }
        assertTrue("Xem lần đánh giá sau" in updatedActionLabels)

        val breakdownToggle = composeTestRule.onNodeWithText("Chi tiết 5 mục")
        breakdownToggle
            .performScrollTo()
            .assertIsDisplayed()
            .assert(SemanticsMatcher.expectValue(SemanticsProperties.Role, Role.Button))
            .assert(hasStateDescription("Đang đóng"))
            .assertHasClickAction()
            .performClick()

        composeTestRule
            .onNodeWithText("Ẩn chi tiết 5 mục")
            .performScrollTo()
            .assertIsDisplayed()
            .assert(hasStateDescription("Đang mở"))

        val expectedPillars = listOf(
            "Vui vẻ: 2 trên 5 điểm",
            "Bình tĩnh: 3 trên 5 điểm",
            "Năng động: 2 trên 5 điểm",
            "Tươi tỉnh: 2 trên 5 điểm",
            "Hứng thú: 2 trên 5 điểm",
        )
        expectedPillars.forEach { pillarDescription ->
            composeTestRule
                .onNodeWithContentDescription(pillarDescription)
                .performScrollTo()
                .assertIsDisplayed()
        }
    }

    @Test
    fun friendsReactionPaletteAndSummaryExposeAccessibilityLabels() {
        val reactionUpdateRequests = AtomicInteger(0)
        val fixture = createFriendChatFixture(reactionUpdateRequests = reactionUpdateRequests)
        val draftStore = mutableMapOf<String, String>()

        composeTestRule.setContent {
            KeBenTheme(appearance = AppAppearance.LIGHT) {
                CompositionLocalProvider(LocalReduceMotion provides true) {
                    FriendChatScreen(
                        friendshipId = fixture.entry.friendshipId,
                        initialEntry = fixture.entry,
                        appState = fixture.appState,
                        notifications = fixture.notifications,
                        draftStore = draftStore,
                        onBack = {},
                        onFriendshipRemoved = {},
                    )
                }
            }
        }

        val messageBubbleMatcher = hasContentDescription(
            "Hôm nay mình thấy nhẹ lòng hơn nhiều.",
            substring = true,
        )
        composeTestRule.waitUntil(timeoutMillis = 5_000L) {
            composeTestRule
                .onAllNodes(messageBubbleMatcher)
                .fetchSemanticsNodes()
                .isNotEmpty()
        }

        val bubbleCustomActionLabels = composeTestRule
            .onNode(messageBubbleMatcher)
            .fetchSemanticsNode()
            .config[SemanticsActions.CustomActions]
            .map { action -> action.label }
        FriendReactionPalette.emojis.forEach { emoji ->
            val expectedActionLabel = "Thả cảm xúc ${FriendReactionPalette.accessibilityLabel(emoji)}"
            assertTrue(expectedActionLabel in bubbleCustomActionLabels)
        }

        composeTestRule
            .onNodeWithContentDescription("Yêu thích, 2, bạn đã chọn")
            .assertIsDisplayed()
            .assert(SemanticsMatcher.expectValue(SemanticsProperties.Role, Role.Button))
            .assert(hasStateDescription("Đã chọn"))
            .assertHasClickAction()

        composeTestRule
            .onNodeWithContentDescription("Thả biểu cảm")
            .assertIsDisplayed()
            .assertHasClickAction()
            .performClick()

        val expectedQuickPaletteDescriptions = listOf(
            "Thích",
            "Yêu thích, đã chọn",
            "Haha",
            "Bất ngờ",
            "Buồn",
            "Cảm ơn",
        )
        expectedQuickPaletteDescriptions.forEach { description ->
            composeTestRule
                .onNodeWithContentDescription(description)
                .performScrollTo()
                .assertIsDisplayed()
                .assert(SemanticsMatcher.expectValue(SemanticsProperties.Role, Role.Button))
                .assertHasClickAction()
        }

        composeTestRule
            .onNodeWithContentDescription("Thích")
            .performScrollTo()
            .performClick()

        composeTestRule.waitUntil(timeoutMillis = 5_000L) {
            composeTestRule
                .onAllNodesWithContentDescription("Thích, 1, bạn đã chọn")
                .fetchSemanticsNodes()
                .isNotEmpty()
        }

        composeTestRule
            .onNodeWithContentDescription("Thích, 1, bạn đã chọn")
            .assertIsDisplayed()
            .assert(hasStateDescription("Đã chọn"))
        composeTestRule
            .onNodeWithContentDescription("Yêu thích, 1")
            .assertIsDisplayed()
            .assert(hasStateDescription("Chưa chọn"))
        assertEquals(1, reactionUpdateRequests.get())
    }

    @Test
    fun wellnessAndFriendsRenderInLightAndDarkThemes() {
        val (wellnessState, vaultStore) = createStudentStateAndVault()
        val friendFixture = createFriendChatFixture(reactionUpdateRequests = AtomicInteger(0))
        val draftStore = mutableMapOf<String, String>()
        var activeAppearance by mutableStateOf(AppAppearance.LIGHT)
        var showFriendChat by mutableStateOf(false)
        var observedDarkTheme = false

        composeTestRule.setContent {
            KeBenTheme(appearance = activeAppearance) {
                observedDarkTheme = KeBenTheme.isDark
                CompositionLocalProvider(LocalReduceMotion provides true) {
                    if (showFriendChat) {
                        FriendChatScreen(
                            friendshipId = friendFixture.entry.friendshipId,
                            initialEntry = friendFixture.entry,
                            appState = friendFixture.appState,
                            notifications = friendFixture.notifications,
                            draftStore = draftStore,
                            onBack = {},
                            onFriendshipRemoved = {},
                        )
                    } else {
                        WellnessScreen(
                            appState = wellnessState,
                            vault = vaultStore,
                            biometrics = unavailableBiometrics,
                            onOpenSettings = {},
                            onOpenCompanion = {},
                            onOpenReport = {},
                        )
                    }
                }
            }
        }

        composeTestRule.waitForIdle()
        assertFalse(observedDarkTheme)
        composeTestRule.onNode(hasText("Cảm xúc") and isHeading()).assertIsDisplayed()

        composeTestRule.runOnIdle {
            activeAppearance = AppAppearance.DARK
        }
        composeTestRule.waitForIdle()
        assertTrue(observedDarkTheme)
        composeTestRule.onNode(hasText("Cảm xúc") and isHeading()).assertIsDisplayed()

        composeTestRule.runOnIdle {
            showFriendChat = true
            activeAppearance = AppAppearance.LIGHT
        }
        composeTestRule.waitUntil(timeoutMillis = 5_000L) {
            composeTestRule
                .onAllNodesWithContentDescription("Thả biểu cảm")
                .fetchSemanticsNodes()
                .isNotEmpty()
        }
        assertFalse(observedDarkTheme)
        composeTestRule.onNodeWithContentDescription("Thả biểu cảm").assertIsDisplayed()

        composeTestRule.runOnIdle {
            activeAppearance = AppAppearance.DARK
        }
        composeTestRule.waitForIdle()
        assertTrue(observedDarkTheme)
        composeTestRule.onNodeWithContentDescription("Thả biểu cảm").assertIsDisplayed()

        vaultStore.lock()
    }

    private fun createStudentStateAndVault(): Pair<AppState, EvidenceVaultStore> {
        val keyValueStore = WellnessTestKeyValueStore()
        val sessionStore = SessionStore(keyValueStore)
        sessionStore.save(createStudentSession())
        val appState = AppState(
            sessionStore = sessionStore,
            friendRealtime = FriendRealtimeHub(externalScope = testScope),
            externalScope = testScope,
        )
        val vaultStore = EvidenceVaultStore(
            rootDir = File(sandboxRoot, "vault-${UUID.randomUUID()}"),
            tempDir = File(sandboxRoot, "temp-${UUID.randomUUID()}"),
            secureStore = keyValueStore,
            userScope = "student-wellness-1",
            biometricsAvailable = { false },
        )
        return appState to vaultStore
    }

    private fun createFriendChatFixture(
        reactionUpdateRequests: AtomicInteger,
    ): FriendChatFixture {
        val session = createStudentSession()
        val entry = FriendEntry(
            friendshipId = "fr-1",
            friendCode = "MINH24",
            displayName = "Minh Anh",
            status = "accepted",
            lastMessageBody = "Hôm nay mình thấy nhẹ lòng hơn nhiều.",
            lastMessageAt = "2026-01-15T10:00:00Z",
            createdAt = "2026-01-10T08:00:00Z",
            updatedAt = "2026-01-15T10:00:00Z",
        )
        val initialMessage = FriendMessage(
            id = "msg-1",
            friendshipId = entry.friendshipId,
            isMine = true,
            senderName = "Bạn",
            body = "Hôm nay mình thấy nhẹ lòng hơn nhiều.",
            createdAt = "2026-01-15T10:00:00Z",
            reactions = listOf(
                FriendMessageReaction(
                    emoji = "❤️",
                    count = 2,
                    reactedByMe = true,
                ),
            ),
        )
        val jsonMediaType = "application/json".toMediaType()
        val stubInterceptor = Interceptor { chain ->
            val request = chain.request()
            val path = request.url.encodedPath
            when {
                request.method == "GET" && path == "/api/friends/fr-1/messages" -> {
                    val payload = KeBenJson.encodeToString(
                        FriendMessagesResponse.serializer(),
                        FriendMessagesResponse(
                            friendship = entry,
                            messages = listOf(initialMessage),
                            hasMore = false,
                        ),
                    )
                    Response.Builder()
                        .request(request)
                        .protocol(Protocol.HTTP_1_1)
                        .code(200)
                        .message("OK")
                        .body(payload.toResponseBody(jsonMediaType))
                        .build()
                }

                request.method == "PUT" && path == "/api/friends/fr-1/messages/msg-1/reaction" -> {
                    reactionUpdateRequests.incrementAndGet()
                    val payload = KeBenJson.encodeToString(
                        FriendMessageReactionResult.serializer(),
                        FriendMessageReactionResult(
                            friendshipId = entry.friendshipId,
                            messageId = initialMessage.id,
                            myReaction = "👍",
                            reactions = listOf(
                                FriendMessageReaction(
                                    emoji = "👍",
                                    count = 1,
                                    reactedByMe = true,
                                ),
                                FriendMessageReaction(
                                    emoji = "❤️",
                                    count = 1,
                                    reactedByMe = false,
                                ),
                            ),
                        ),
                    )
                    Response.Builder()
                        .request(request)
                        .protocol(Protocol.HTTP_1_1)
                        .code(200)
                        .message("OK")
                        .body(payload.toResponseBody(jsonMediaType))
                        .build()
                }

                else -> {
                    Response.Builder()
                        .request(request)
                        .protocol(Protocol.HTTP_1_1)
                        .code(404)
                        .message("Not Found")
                        .body("{}".toResponseBody(jsonMediaType))
                        .build()
                }
            }
        }
        val stubApiClient = APIClient(
            baseClient = OkHttpClient.Builder()
                .addInterceptor(stubInterceptor)
                .build(),
        )
        val keyValueStore = WellnessTestKeyValueStore()
        val sessionStore = SessionStore(keyValueStore)
        sessionStore.save(session)
        val realtimeHub = FriendRealtimeHub(externalScope = testScope)
        realtimeHub.prepareForStream(userId = session.userId)
        realtimeHub.handleConnected(isReconnect = false)

        val appState = AppState(
            sessionStore = sessionStore,
            api = stubApiClient,
            friendRealtime = realtimeHub,
            externalScope = testScope,
        )
        val targetContext = InstrumentationRegistry.getInstrumentation().targetContext
        val notifications = MessageNotificationCenter(
            context = targetContext,
            api = stubApiClient,
            soundPlayer = soundPlayer,
            scope = testScope,
        )
        return FriendChatFixture(
            entry = entry,
            appState = appState,
            notifications = notifications,
        )
    }

    private fun createStudentSession(): AuthSession {
        return AuthSession(
            userId = "student-wellness-1",
            username = "hocsinh_camxuc",
            name = "Học sinh Cảm xúc",
            role = AppState.STUDENT_ROLE,
            token = "wellness-test-token",
            serverHost = "https://local.test",
        )
    }

    private data class FriendChatFixture(
        val entry: FriendEntry,
        val appState: AppState,
        val notifications: MessageNotificationCenter,
    )
}
