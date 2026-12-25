package com.keben.app

import com.keben.app.app.AppState
import com.keben.app.app.FriendRealtimeHub
import com.keben.app.core.design.ReactionShieldKind
import com.keben.app.core.design.ReactionShieldTone
import com.keben.app.core.design.StrandsOrbConfig
import com.keben.app.core.design.StrandsOrbSimulation
import com.keben.app.core.design.precomputeStrandsPalette
import com.keben.app.core.models.AiTurnRequest
import com.keben.app.core.models.AuthSession
import com.keben.app.core.models.KeBenJson
import com.keben.app.core.models.Who5AnalysisResult
import com.keben.app.core.models.Who5Assessment
import com.keben.app.core.models.Who5ChatHandoff
import com.keben.app.core.models.Who5Request
import com.keben.app.core.models.Who5Result
import com.keben.app.core.networking.APIClient
import com.keben.app.core.networking.ApiError
import com.keben.app.core.security.SecureKeyValueStore
import com.keben.app.core.security.SessionStore
import com.keben.app.features.companion.CompanionMessageRole
import com.keben.app.features.companion.CompanionSessionState
import com.keben.app.features.wellness.WHO5_MIN_ANALYSIS_DURATION_MS
import com.keben.app.features.wellness.WHO5_STEP_THREE_START_MS
import com.keben.app.features.wellness.WHO5_STEP_TWO_START_MS
import com.keben.app.features.wellness.Who5AnalysisFallback
import com.keben.app.features.wellness.Who5DraftViewModel
import com.keben.app.features.wellness.who5AnalyzingSteps
import java.net.InetAddress
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.withTimeout
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.jsonPrimitive
import okhttp3.OkHttpClient
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Before
import org.junit.Test

private class InMemoryWho5KeyValueStore : SecureKeyValueStore {
    private val map = HashMap<String, ByteArray>()

    override fun loadItem(service: String, account: String): ByteArray? =
        map["$service|$account"]?.copyOf()

    override fun saveItem(data: ByteArray, service: String, account: String) {
        map["$service|$account"] = data.copyOf()
    }

    override fun deleteItem(service: String, account: String) {
        map.remove("$service|$account")
    }
}

class Who5AnalysisAndHandoffTest {
    private lateinit var server: MockWebServer
    private lateinit var baseOkHttpClient: OkHttpClient
    private lateinit var apiClient: APIClient
    private lateinit var serverBaseUrl: String

    @Before
    fun setUp() {
        server = MockWebServer()
        server.start(InetAddress.getByName("127.0.0.1"), 0)
        serverBaseUrl = "http://127.0.0.1:${server.port}"
        baseOkHttpClient = OkHttpClient.Builder().build()
        apiClient = APIClient(baseClient = baseOkHttpClient)
    }

    @After
    fun tearDown() {
        baseOkHttpClient.connectionPool.evictAll()
        server.shutdown()
    }

    private fun createSession(): AuthSession = AuthSession(
        userId = "student-who5-1",
        username = "hs01",
        name = "Minh An",
        role = "student",
        token = "who5-token",
        serverHost = serverBaseUrl,
    )

    @Test
    fun who5ResultAndAnalysisSerializationSupportsOptionalComparisonFields() {
        val enrichedResultJson = """
            {
                "assessment": {
                    "id": "who5_1",
                    "user_id": "usr_1",
                    "q1": 2,
                    "q2": 3,
                    "q3": 2,
                    "q4": 1,
                    "q5": 3,
                    "total_score": 11,
                    "created_at": "2026-12-19T08:00:00Z"
                },
                "suggest_counselor": true,
                "guidance_note": "Bạn nên nghỉ ngơi nhiều hơn.",
                "previous_total_score": 19,
                "previous_created_at": "2026-12-05T08:00:00Z",
                "score_delta": -8,
                "deteriorated": true
            }
        """.trimIndent()
        val decodedResult = KeBenJson.decodeFromString(Who5Result.serializer(), enrichedResultJson)
        assertEquals(19, decodedResult.previousTotalScore)
        assertEquals("2026-12-05T08:00:00Z", decodedResult.previousCreatedAt)
        assertEquals(-8, decodedResult.scoreDelta)
        assertTrue(decodedResult.deteriorated)

        val minimalResultJson = """
            {
                "assessment": {
                    "id": "who5_2",
                    "user_id": "usr_1",
                    "q1": 4,
                    "q2": 4,
                    "q3": 4,
                    "q4": 4,
                    "q5": 4,
                    "total_score": 20,
                    "created_at": "2026-12-19T08:00:00Z"
                },
                "suggest_counselor": false,
                "guidance_note": "Ổn định."
            }
        """.trimIndent()
        val decodedMinimal = KeBenJson.decodeFromString(Who5Result.serializer(), minimalResultJson)
        assertNull(decodedMinimal.previousTotalScore)
        assertNull(decodedMinimal.previousCreatedAt)
        assertNull(decodedMinimal.scoreDelta)
        assertFalse(decodedMinimal.deteriorated)

        val requestWithWho5 = AiTurnRequest(
            sessionId = "sess-1",
            turnId = "turn-1",
            message = "Mình muốn nói chuyện thêm.",
            flow = "auto",
            aiNickname = "Bạn đồng hành",
            who5AssessmentId = "who5_1",
        )
        val encodedWithWho5 = Json.decodeFromString(
            JsonObject.serializer(),
            KeBenJson.encodeToString(AiTurnRequest.serializer(), requestWithWho5),
        )
        assertEquals("who5_1", encodedWithWho5["who5_assessment_id"]?.jsonPrimitive?.content)

        val requestWithoutWho5 = AiTurnRequest(
            sessionId = "sess-2",
            turnId = "turn-2",
            message = "Xin chào",
        )
        val encodedWithoutWho5 = Json.decodeFromString(
            JsonObject.serializer(),
            KeBenJson.encodeToString(AiTurnRequest.serializer(), requestWithoutWho5),
        )
        assertFalse(encodedWithoutWho5.containsKey("who5_assessment_id"))
    }

    @Test
    fun analyzeWho5CallsPostEndpointAndCreateWho5Maps429RetryAfterSeconds() = runTest {
        val session = createSession()
        val analysisPayload = """
            {
                "assessment_id": "who5_99",
                "source": "ai",
                "tone": "balanced",
                "headline": "Tinh thần nhìn chung ổn định, giấc ngủ cần chú ý thêm",
                "summary": "Chỉ số hai tuần qua đạt 16/25 điểm (64%), giữ mức ổn định ở sự bình tĩnh. Cảm giác tươi tỉnh khi thức dậy đang thấp hơn phần còn lại và nên được chăm chút thêm.",
                "chat_opener": "Mình vừa làm xong bài nhìn lại 2 tuần, dạo này sáng dậy hơi mệt nên muốn nói chuyện thêm.",
                "suggest_counselor": false,
                "previous_total_score": 17,
                "previous_created_at": "2026-12-04T08:00:00Z",
                "score_delta": -1
            }
        """.trimIndent()
        server.enqueue(MockResponse().setResponseCode(200).setBody(analysisPayload))

        val analysis = apiClient.analyzeWho5(assessmentId = "who5_99", auth = session)
        val recordedRequest = server.takeRequest()
        assertEquals("POST", recordedRequest.method)
        assertEquals("/api/assessments/who5/who5_99/analyze", recordedRequest.requestUrl?.encodedPath)
        assertEquals("Bearer who5-token", recordedRequest.getHeader("Authorization"))
        assertEquals(0L, recordedRequest.bodySize)
        assertEquals("ai", analysis.source)
        assertEquals("balanced", analysis.tone)
        assertEquals(-1, analysis.scoreDelta)

        server.enqueue(
            MockResponse()
                .setResponseCode(429)
                .addHeader("Retry-After", "10")
                .setBody("""{"error":"who5 cooldown"}"""),
        )
        try {
            apiClient.createWho5(
                input = Who5Request(q1 = 3, q2 = 3, q3 = 3, q4 = 3, q5 = 3),
                auth = session,
            )
            fail("Expected ApiError.RateLimited")
        } catch (error: ApiError) {
            assertTrue(error.isRateLimited)
            assertEquals(10, error.retryAfterSeconds)
            assertEquals(10, error.retryAfter)
            assertTrue(error.message.contains("10 giây"))
        }
    }

    @Test
    fun localFallbackCoversAllTonesWithoutForbiddenHotlineOrDiagnosisWords() {
        val forbiddenPhrases = listOf(
            "111",
            "113",
            "114",
            "115",
            "đường dây nóng",
            "tổng đài",
            "trầm cảm",
            "chẩn đoán",
            "rối loạn",
        )

        val cases = listOf(
            Who5Result(
                assessment = Who5Assessment("a1", "u1", 4, 4, 4, 4, 5, 21, "2026-12-19T08:00:00Z"),
                suggestCounselor = false,
                guidanceNote = "",
                previousTotalScore = 16,
                scoreDelta = 5,
            ) to "positive",
            Who5Result(
                assessment = Who5Assessment("a2", "u1", 4, 4, 3, 1, 4, 16, "2026-12-19T08:00:00Z"),
                suggestCounselor = false,
                guidanceNote = "",
            ) to "balanced",
            Who5Result(
                assessment = Who5Assessment("a3", "u1", 2, 3, 2, 1, 3, 11, "2026-12-19T08:00:00Z"),
                suggestCounselor = true,
                guidanceNote = "",
                previousTotalScore = 19,
                scoreDelta = -8,
                deteriorated = true,
            ) to "supportive",
        )

        for ((result, expectedTone) in cases) {
            val fallback = Who5AnalysisFallback.build(result)
            assertEquals(expectedTone, fallback.tone)
            assertEquals("fallback", fallback.source)
            assertEquals(result.suggestCounselor, fallback.suggestCounselor)
            assertTrue(fallback.headline.isNotBlank())
            assertTrue(fallback.summary.isNotBlank())
            assertTrue(fallback.chatOpener.isNotBlank())
            val combinedLower = "${fallback.headline} ${fallback.summary} ${fallback.chatOpener}".lowercase()
            for (phrase in forbiddenPhrases) {
                assertFalse("Unexpected forbidden phrase '$phrase' in fallback", combinedLower.contains(phrase))
            }
        }

        val partialRemote = Who5AnalysisResult(
            assessmentId = "a2",
            source = "ai",
            tone = "invalid_tone",
            headline = "   ",
            summary = "Nhận xét từ máy chủ ngắn gọn và rõ ràng.",
            chatOpener = "",
            suggestCounselor = false,
        )
        val merged = Who5AnalysisFallback.resolveSafe(cases[1].first, partialRemote)
        assertEquals("balanced", merged.tone)
        assertTrue(merged.headline.isNotBlank())
        assertEquals("Nhận xét từ máy chủ ngắn gọn và rõ ràng.", merged.summary)
        assertTrue(merged.chatOpener.isNotBlank())

        assertEquals(10_000L, WHO5_MIN_ANALYSIS_DURATION_MS)
        assertEquals(0, Who5AnalysisFallback.analyzingStepIndexForElapsed(0L))
        assertEquals(0, Who5AnalysisFallback.analyzingStepIndexForElapsed(WHO5_STEP_TWO_START_MS - 1L))
        assertEquals(1, Who5AnalysisFallback.analyzingStepIndexForElapsed(WHO5_STEP_TWO_START_MS))
        assertEquals(1, Who5AnalysisFallback.analyzingStepIndexForElapsed(WHO5_STEP_THREE_START_MS - 1L))
        assertEquals(2, Who5AnalysisFallback.analyzingStepIndexForElapsed(WHO5_STEP_THREE_START_MS))
        assertEquals(2, Who5AnalysisFallback.analyzingStepIndexForElapsed(WHO5_MIN_ANALYSIS_DURATION_MS))
    }

    @Test
    fun companionWho5HandoffStartsFreshSessionAndSendsAssessmentIdSilently() = runBlocking {
        val testScope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
        try {
            val keyValueStore = InMemoryWho5KeyValueStore()
            val sessionStore = SessionStore(keyValueStore)
            sessionStore.save(createSession())
            val appState = AppState(
                sessionStore = sessionStore,
                api = apiClient,
                friendRealtime = FriendRealtimeHub(externalScope = testScope),
                ioDispatcher = Dispatchers.IO,
                defaultDispatcher = Dispatchers.Default,
                externalScope = testScope,
            )
            val companionState = CompanionSessionState(
                monotonicClockMillis = { 10_000L },
                externalScope = testScope,
            )

            server.enqueue(
                MockResponse().setResponseCode(200).setBody(
                    """
                    {
                        "session_id": "sess-who5-fresh",
                        "reply": "Mình nghe rồi, hai tuần qua có điều gì khiến bạn thấy mệt nhất vậy?",
                        "level": "yellow",
                        "flow": "auto",
                        "turn": 1,
                        "max_turns": 15,
                        "turn_limit_reached": false,
                        "suggest_counselor": false,
                        "create_red_case": false
                    }
                    """.trimIndent(),
                ),
            )

            val handoff = Who5ChatHandoff(
                assessmentId = "who5_handoff_77",
                openerMessage = "Hai tuần vừa rồi mình thấy hơi đuối nên muốn tâm sự một chút.",
            )
            val rateLimitNotice = companionState.startWho5Handoff(
                handoff = handoff,
                appState = appState,
                nickname = "Bạn đồng hành",
            )
            assertNull(rateLimitNotice)

            val turnRequest = server.takeRequest(5, TimeUnit.SECONDS)
            assertNotNull(turnRequest)
            val recorded = requireNotNull(turnRequest)
            assertEquals("POST", recorded.method)
            assertEquals("/api/ai/turn", recorded.requestUrl?.encodedPath)
            val bodyJson = Json.decodeFromString(JsonObject.serializer(), recorded.body.readUtf8())
            assertEquals("who5_handoff_77", bodyJson["who5_assessment_id"]?.jsonPrimitive?.content)
            assertEquals(handoff.openerMessage, bodyJson["message"]?.jsonPrimitive?.content)

            val snapshot = withTimeout(5_000L) {
                companionState.uiState.first { state ->
                    state.pendingMessageId == null && state.messages.size == 2
                }
            }
            assertEquals(2, snapshot.messages.size)
            assertEquals(CompanionMessageRole.USER, snapshot.messages[0].role)
            assertEquals(handoff.openerMessage, snapshot.messages[0].text)
            assertEquals(CompanionMessageRole.ASSISTANT, snapshot.messages[1].role)
            assertEquals("sess-who5-fresh", snapshot.sessionId)
        } finally {
            testScope.cancel()
        }
    }

    @Test
    fun reducedMotionMatchesWebStrandPositionsAndWidthsAcrossSteps() {
        val phase = floatArrayOf(0.3658220f, 0.3463705f, 0.3301610f)
        val warmHeight = floatArrayOf(0.4302721f, 0.5822687f, 0.6384427f)
        val coolSpread = floatArrayOf(0.6788778f, 1.0542629f, 1.2598629f)
        val simulation = StrandsOrbSimulation(who5AnalyzingSteps.first().orbConfig)
        val uniforms = FloatArray(24)
        who5AnalyzingSteps.forEachIndexed { index, step ->
            simulation.triggerPulse()
            simulation.advance(0.016f, step.orbConfig, reducedMotion = false)
            assertTrue(simulation.pulseAmount > 0f)
            simulation.advance(0.016f, step.orbConfig, reducedMotion = true)
            simulation.writeUniforms(343f, 343f, step.orbConfig, uniforms)
            assertEquals(0.4368f, uniforms[0], 0.00001f)
            assertEquals(0.0066746f, uniforms[1], 0.00001f)
            assertEquals(phase[index], uniforms[6], 0.00001f)
            assertEquals(warmHeight[index], uniforms[12], 0.00001f)
            assertEquals(coolSpread[index], uniforms[13], 0.00001f)
            assertEquals(0f, simulation.pulseAmount, 0f)
            assertEquals(0f, simulation.burst, 0f)
        }
    }

    @Test
    fun speakingShieldTonesAndStrandsOrbSimulationRespectBoundsAndReducedMotion() {
        val positivePose = ReactionShieldKind.Speak(ReactionShieldTone.POSITIVE, isSpeaking = true).targetPose
        val balancedPose = ReactionShieldKind.Speak(ReactionShieldTone.BALANCED, isSpeaking = false).targetPose
        val supportivePose = ReactionShieldKind.Speak(ReactionShieldTone.SUPPORTIVE, isSpeaking = true).targetPose

        assertTrue(positivePose.smileCurve > balancedPose.smileCurve)
        assertTrue(balancedPose.smileCurve > supportivePose.smileCurve)
        assertTrue(positivePose.bodyTiltDegrees > 0f)
        assertTrue(supportivePose.bodyTiltDegrees < 0f)
        assertEquals(ReactionShieldTone.POSITIVE, ReactionShieldTone.fromRaw("positive"))
        assertEquals(ReactionShieldTone.SUPPORTIVE, ReactionShieldTone.fromRaw("SUPPORTIVE"))
        assertEquals(ReactionShieldTone.BALANCED, ReactionShieldTone.fromRaw("unknown"))

        val palette = precomputeStrandsPalette()
        assertEquals(36, palette.size)
        assertTrue(palette.all { value -> value.isFinite() && value in 0f..1f })

        val config = StrandsOrbConfig(energy = 0.74f, speed = 1.15f, flowSpeed = 1.5f)
        val simulation = StrandsOrbSimulation(config)
        simulation.applyReducedMotionStatic(config)
        assertEquals(1f, simulation.introProgress, 0.001f)
        assertEquals(0f, simulation.leanX, 0.001f)
        assertEquals(0f, simulation.leanY, 0.001f)

        val uniforms = FloatArray(24)
        simulation.writeUniforms(
            widthPx = 600f,
            heightPx = 600f,
            config = config,
            output = uniforms,
        )
        assertTrue(uniforms.all { value -> value.isFinite() })
        assertTrue(uniforms[0] > 0f)
        assertTrue(uniforms[1] > 0f)
        assertEquals(1f, uniforms[2], 0.001f)

        val draftViewModel = Who5DraftViewModel()
        val state = draftViewModel.stateFor("student-1")
        state.analyzingStartedAtElapsedMillisState.longValue = 12345L
        state.cooldownExpiresAtElapsedMillisState.longValue = 67890L
        draftViewModel.clear()
        assertEquals(0L, state.analyzingStartedAtElapsedMillisState.longValue)
        assertEquals(0L, state.cooldownExpiresAtElapsedMillisState.longValue)
        assertNull(state.analysisResultState.value)
        assertNotNull(state.answersState.value)
    }
}
