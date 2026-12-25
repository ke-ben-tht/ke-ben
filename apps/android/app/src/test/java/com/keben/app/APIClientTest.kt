package com.keben.app

import com.keben.app.app.FriendRealtimeHub
import com.keben.app.core.models.AiTurnRequest
import com.keben.app.core.models.AuthSession
import com.keben.app.core.models.CaseLane
import com.keben.app.core.models.CaseStatus
import com.keben.app.core.models.CounselorCaseFilter
import com.keben.app.core.models.CounselorCasePatch
import com.keben.app.core.models.CreateAdminUserRequest
import com.keben.app.core.models.CreateInviteCodeRequest
import com.keben.app.core.models.CreateSchoolRequest
import com.keben.app.core.models.FriendCodeParser
import com.keben.app.core.models.FriendMessage
import com.keben.app.core.models.FriendMessageReaction
import com.keben.app.core.models.FriendMessageReply
import com.keben.app.core.models.FriendReactionPalette
import com.keben.app.core.models.FriendSseEvent
import com.keben.app.core.models.KeBenJson
import com.keben.app.core.models.MoodCheckinRequest
import com.keben.app.core.models.SchoolLevel
import com.keben.app.core.models.UpdateSchoolRequest
import com.keben.app.core.models.UserPreferences
import com.keben.app.core.models.UserProfile
import com.keben.app.core.models.Who5Request
import com.keben.app.core.networking.APIClient
import com.keben.app.core.networking.ApiError
import com.keben.app.core.networking.CaseSseParser
import com.keben.app.core.networking.CaseStreamUpdate
import com.keben.app.core.networking.ETagCache
import com.keben.app.core.networking.FriendSseParser
import com.keben.app.core.networking.FriendStreamUpdate
import com.keben.app.core.security.AndroidBiometricAuthenticator
import com.keben.app.core.security.BiometricOutcome
import androidx.biometric.BiometricPrompt
import java.io.File
import java.io.IOException
import java.net.InetAddress
import java.time.Instant
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicInteger
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.flow.take
import kotlinx.coroutines.flow.toList
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.yield
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.boolean
import kotlinx.serialization.json.int
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonPrimitive
import okhttp3.ConnectionSpec
import okhttp3.Interceptor
import okhttp3.OkHttpClient
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Before
import org.junit.Test

class APIClientTest {
    private lateinit var server: MockWebServer
    private lateinit var baseOkHttpClient: OkHttpClient
    private lateinit var client: APIClient
    private lateinit var serverBaseUrl: String

    @Before
    fun setUp() {
        server = MockWebServer()
        server.start(InetAddress.getByName("127.0.0.1"), 0)
        serverBaseUrl = "http://127.0.0.1:${server.port}"
        baseOkHttpClient = OkHttpClient.Builder().build()
        client = APIClient(baseClient = baseOkHttpClient)
    }

    @After
    fun tearDown() {
        baseOkHttpClient.connectionPool.evictAll()
        server.shutdown()
    }

    private fun createSession(
        userId: String = "usr_1",
        username: String = "hs01",
        name: String = "HS 01",
        friendCode: String? = null,
        token: String = "secret-token",
        serverHost: String = serverBaseUrl,
    ): AuthSession = AuthSession(
        userId = userId,
        username = username,
        name = name,
        friendCode = friendCode,
        token = token,
        serverHost = serverHost,
    )

    @Test
    fun testApiErrorLocalizedDescriptions() {
        val turnUsedMessage = ApiError.Server(409, "chat turn ID already used").message
        assertTrue(turnUsedMessage.contains("Gửi lại"))

        val interruptedMessage = ApiError.Server(409, "chat session interrupted").message
        assertTrue(interruptedMessage.contains("phiên mới"))

        val disabledError = ApiError.Server(403, "account disabled")
        assertTrue(disabledError.message.contains("tạm khóa"))
        assertTrue(disabledError.isAccountDisabled)
        assertTrue(disabledError.isAuthTermination)

        val transitionMessage = ApiError.Server(400, "invalid case status transition").message
        assertEquals("Không chuyển được sang trạng thái này.", transitionMessage)

        val aiBusyMessage = ApiError.Server(503, "ai companion unavailable").message
        assertTrue(aiBusyMessage.contains("Trợ lý"))

        val genericBusyMessage = ApiError.Server(503, "service temporarily unavailable").message
        assertFalse(genericBusyMessage.contains("Trợ lý"))
        assertTrue(genericBusyMessage.contains("Hệ thống"))

        val passcodeLockedTenMinutes = ApiError.RateLimited(
            serverMessage = "rate limited: passcode temporarily locked",
            retryAfterSeconds = 600,
        ).message
        assertTrue(passcodeLockedTenMinutes.contains("10 phút"))

        assertEquals(
            "Nhập sai mã khóa quá nhiều lần. Vui lòng thử lại sau 45 giây.",
            ApiError.RateLimited("rate limited: passcode temporarily locked", 45).message,
        )
        assertEquals(
            "Nhập sai mã khóa quá nhiều lần. Vui lòng thử lại sau 15 phút.",
            ApiError.RateLimited("rate limited: passcode temporarily locked", 900).message,
        )
        assertEquals(
            "Nhập sai mã khóa quá nhiều lần. Vui lòng thử lại sau 1 giờ.",
            ApiError.RateLimited("rate limited: passcode temporarily locked", 3600).message,
        )
        assertEquals(
            "Nhập sai mã khóa quá nhiều lần. Vui lòng thử lại sau ít phút.",
            ApiError.RateLimited("rate limited: passcode temporarily locked", null).message,
        )
        assertEquals(
            "Nhập sai mã khóa quá nhiều lần. Vui lòng thử lại sau ít phút.",
            ApiError.RateLimited("rate limited: passcode temporarily locked", 0).message,
        )

        val fastChatMessage = ApiError.RateLimited("sending too fast", 5).message
        assertTrue(fastChatMessage.contains("nhắn hơi nhanh"))

        val genericRateLimitMessage = ApiError.RateLimited("too many requests", 8).message
        assertFalse(genericRateLimitMessage.contains("nhắn hơi nhanh"))
        assertTrue(genericRateLimitMessage.contains("thao tác quá nhanh"))

        val maxLenMessage = ApiError.Server(
            400,
            "invalid input: message must be at most 2000 characters",
        ).message
        assertEquals("Tin nhắn tối đa 2.000 ký tự.", maxLenMessage)
    }

    @Test
    fun testCaseDetailDecodesSensitiveUnder18AndAuthHeader() = runTest {
        val session = createSession()
        val payload = """
            {
                "case": {
                    "id": "case_1",
                    "case_code": "KB-1001",
                    "school_id": "sch_1",
                    "reporter_anon_code": "HS-01",
                    "is_witness": false,
                    "category": "sensitive_media",
                    "imminent_danger": true,
                    "repeated": false,
                    "sleep_or_school_fear": false,
                    "lane": "red",
                    "status": "pending_verification",
                    "escalated_to_school": false,
                    "flagged_unreliable": false,
                    "created_at": "2026-12-04T09:00:00+07:00",
                    "updated_at": "2026-12-04T09:00:00+07:00"
                },
                "messages": [],
                "attachments": [
                    {
                        "id": "att_1",
                        "case_id": "case_1",
                        "sha256_hash": "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
                        "mime_type": "image/jpeg",
                        "metadata_note": "[Cảnh báo]",
                        "sensitive_under_18": true,
                        "created_at": "2026-12-04T09:00:00+07:00"
                    }
                ]
            }
        """.trimIndent()
        server.enqueue(MockResponse().setResponseCode(200).setBody(payload))

        val detail = client.caseDetail(id = "case_1", auth = session)
        val recordedRequest = server.takeRequest()

        assertEquals("GET", recordedRequest.method)
        assertEquals("Bearer secret-token", recordedRequest.getHeader("Authorization"))
        assertEquals("/api/cases/case_1", recordedRequest.requestUrl?.encodedPath)
        assertEquals(CaseStatus.PENDING_VERIFICATION, detail.caseItem.status)
        assertEquals("Chờ xác minh", detail.caseItem.status.label)
        assertEquals(1, detail.attachments.size)
        assertTrue(detail.attachments[0].isSensitiveUnder18)
    }

    @Test
    fun testServer409ErrorMappingFromMockResponse() = runTest {
        val session = createSession()
        server.enqueue(
            MockResponse()
                .setResponseCode(409)
                .setBody("""{"error":"chat session interrupted"}"""),
        )

        try {
            client.aiTurn(
                input = AiTurnRequest(sessionId = "s1", turnId = "t1", message = "hi"),
                auth = session,
            )
            fail("Expected ApiError.Server")
        } catch (error: ApiError) {
            assertEquals(ApiError.Server(409, "chat session interrupted"), error)
        }
    }

    @Test
    fun testCloseCaseSendsNoteAndDecodesClosedCase() = runTest {
        val session = createSession()
        val payload = """
            {
                "id": "case_close_1",
                "case_code": "KB-2048",
                "school_id": "sch_1",
                "reporter_anon_code": "HS-01",
                "is_witness": false,
                "category": "cyberbullying",
                "imminent_danger": false,
                "repeated": false,
                "sleep_or_school_fear": false,
                "lane": "yellow",
                "status": "closed",
                "escalated_to_school": false,
                "flagged_unreliable": false,
                "created_at": "2026-12-04T09:00:00+07:00",
                "updated_at": "2026-12-06T10:30:00+07:00"
            }
        """.trimIndent()
        server.enqueue(MockResponse().setResponseCode(200).setBody(payload))

        val closedCase = client.closeCase(
            id = "case_close_1",
            note = "Mọi việc đã ổn hơn",
            auth = session,
        )
        val recordedRequest = server.takeRequest()
        val decodedBody = Json.decodeFromString(JsonObject.serializer(), recordedRequest.body.readUtf8())

        assertEquals("POST", recordedRequest.method)
        assertEquals("/api/cases/case_close_1/close", recordedRequest.requestUrl?.encodedPath)
        assertEquals("Bearer secret-token", recordedRequest.getHeader("Authorization"))
        assertEquals("Mọi việc đã ổn hơn", decodedBody["note"]?.jsonPrimitive?.content)
        assertEquals("case_close_1", closedCase.id)
        assertEquals(CaseStatus.CLOSED, closedCase.status)
        assertEquals("Đã đóng", closedCase.status.label)
    }

    @Test
    fun testCloseCaseMapsInvalidTransitionError() = runTest {
        val session = createSession()
        server.enqueue(
            MockResponse()
                .setResponseCode(400)
                .setBody("""{"error":"invalid case status transition"}"""),
        )

        try {
            client.closeCase(id = "case_closed", note = "", auth = session)
            fail("Expected ApiError.Server")
        } catch (error: ApiError) {
            assertEquals(ApiError.Server(400, "invalid case status transition"), error)
            assertEquals("Không chuyển được sang trạng thái này.", error.message)
        }
    }

    @Test
    fun testDeleteCaseSendsConfirmCodeAndMapsErrors() = runTest {
        val session = createSession()
        server.enqueue(
            MockResponse()
                .setResponseCode(200)
                .setBody("""{"status":"deleted","case_id":"case_del_1","case_code":"KB-2048"}"""),
        )

        client.deleteCase(id = "case_del_1", confirmCaseCode = " KB-2048 ", auth = session)
        val recordedRequest = server.takeRequest()
        val deleteBody = Json.decodeFromString(JsonObject.serializer(), recordedRequest.body.readUtf8())

        assertEquals("DELETE", recordedRequest.method)
        assertEquals("/api/cases/case_del_1", recordedRequest.requestUrl?.encodedPath)
        assertEquals("Bearer secret-token", recordedRequest.getHeader("Authorization"))
        assertNull(recordedRequest.requestUrl?.queryParameter("confirm_case_code"))
        assertNull(recordedRequest.requestUrl?.query)
        assertEquals("KB-2048", deleteBody["confirm_case_code"]?.jsonPrimitive?.content)

        server.enqueue(
            MockResponse()
                .setResponseCode(400)
                .setBody("""{"error":"invalid case status transition: only closed cases can be deleted"}"""),
        )
        try {
            client.deleteCase(id = "case_open_1", confirmCaseCode = "KB-2048", auth = session)
            fail("Expected ApiError.Server")
        } catch (error: ApiError) {
            assertEquals("Chỉ có thể xóa hồ sơ đã đóng.", error.message)
        }

        server.enqueue(
            MockResponse()
                .setResponseCode(400)
                .setBody("""{"error":"invalid input: confirm_case_code does not match"}"""),
        )
        try {
            client.deleteCase(id = "case_del_1", confirmCaseCode = "KB-WRONG", auth = session)
            fail("Expected ApiError.Server")
        } catch (error: ApiError) {
            assertEquals("Mã hồ sơ xác nhận không khớp.", error.message)
        }
    }

    private fun createFailOnNetworkClient(
        allowDebugEmulatorHost: Boolean = false,
    ): APIClient {
        val failingClient = OkHttpClient.Builder()
            .addInterceptor(
                Interceptor {
                    fail("Network request must not be attempted")
                    throw AssertionError("Unreachable")
                },
            )
            .build()
        return APIClient(
            baseClient = failingClient,
            allowDebugEmulatorHost = allowDebugEmulatorHost,
        )
    }

    @Test
    fun testRejectsNonLoopbackHttpHost() = runTest {
        val strictClient = createFailOnNetworkClient(allowDebugEmulatorHost = false)
        val insecureSession = createSession(serverHost = "http://kebenba.example.com")

        try {
            strictClient.profile(auth = insecureSession)
            fail("Expected ApiError.BadUrl")
        } catch (error: ApiError) {
            assertEquals(ApiError.BadUrl, error)
        }
        assertEquals(0, server.requestCount)

        val emulatorSession = createSession(serverHost = "http://10.0.2.2:8080")
        try {
            strictClient.profile(auth = emulatorSession)
            fail("Expected ApiError.BadUrl for 10.0.2.2 in release mode")
        } catch (error: ApiError) {
            assertEquals(ApiError.BadUrl, error)
        }
        assertEquals(0, server.requestCount)

        for (loopbackHost in listOf("http://127.0.0.1:8080", "http://localhost:8080", "http://[::1]:8080")) {
            val loopbackSession = createSession(serverHost = loopbackHost)
            try {
                strictClient.profile(auth = loopbackSession)
                fail("Expected ApiError.BadUrl for $loopbackHost in release mode")
            } catch (error: ApiError) {
                assertEquals(ApiError.BadUrl, error)
            }
        }
        assertFalse(ConnectionSpec.CLEARTEXT in strictClient.connectionSpecsForTesting())
        assertTrue(ConnectionSpec.MODERN_TLS in strictClient.connectionSpecsForTesting())
        assertTrue(ConnectionSpec.CLEARTEXT in client.connectionSpecsForTesting())
    }

    @Test
    fun testDoesNotFollowHttpRedirects() = runTest {
        val session = createSession()
        server.enqueue(
            MockResponse()
                .setResponseCode(302)
                .addHeader("Location", "https://attacker.example.com/steal"),
        )

        try {
            client.profile(auth = session)
            fail("Expected 302 server error without following redirect")
        } catch (error: ApiError) {
            assertEquals(ApiError.Server(302, ""), error)
        }
        assertEquals(1, server.requestCount)

        server.enqueue(
            MockResponse()
                .setResponseCode(302)
                .addHeader("Location", "$serverBaseUrl/steal"),
        )
        server.enqueue(
            MockResponse()
                .setResponseCode(200)
                .setBody("""{"id":"usr_1"}"""),
        )

        try {
            client.profile(auth = session)
            fail("Expected 302 server error without following same-host redirect")
        } catch (error: ApiError) {
            assertEquals(ApiError.Server(302, ""), error)
        }
        assertEquals(2, server.requestCount)
    }

    @Test
    fun testRejectsUnsafePathIds() = runTest {
        val strictClient = createFailOnNetworkClient()
        val session = createSession(serverHost = "https://kebenba.example.com")
        val unsafeIds = listOf(
            "../other",
            "case?admin=1",
            "case#frag",
            "case%2f1",
            "case\n1",
            "",
            ".",
            "case\\1",
        )

        for (unsafeId in unsafeIds) {
            try {
                strictClient.caseDetail(id = unsafeId, auth = session)
                fail("Expected ApiError.BadUrl for $unsafeId")
            } catch (error: ApiError) {
                assertEquals(ApiError.BadUrl, error)
            }
        }
        assertEquals(0, server.requestCount)
    }

    @Test
    fun testUserProfileAndAuthSessionFriendCodeDecodingAndBackwardCompatibility() {
        val profileJson = """
            {
                "id": "usr_42",
                "username": "minh",
                "name": "Minh An",
                "role": "student",
                "school_id": "sch_1",
                "school_name": "THPT Nguyễn Du",
                "anon_code": "HS-9999",
                "friend_code": "FR-7K8M2P",
                "has_passcode": true
            }
        """.trimIndent()
        val profile = KeBenJson.decodeFromString(UserProfile.serializer(), profileJson)
        assertEquals("FR-7K8M2P", profile.friendCode)
        assertEquals("HS-9999", profile.anonCode)
        assertEquals("THPT Nguyễn Du", profile.schoolName)

        val legacySessionJson = """
            {
                "userID": "usr_42",
                "username": "minh",
                "name": "Minh An",
                "role": "student",
                "anonCode": "HS-9999",
                "hasPasscode": true,
                "token": "tok_123",
                "serverHost": "http://localhost:8080"
            }
        """.trimIndent()
        val legacySession = KeBenJson.decodeFromString(AuthSession.serializer(), legacySessionJson)
        assertNull(legacySession.friendCode)
        assertNull(legacySession.schoolName)
        assertEquals("HS-9999", legacySession.anonCode)

        val updatedSession = AuthSession(
            userId = "usr_42",
            username = "minh",
            name = "Minh An",
            schoolId = "sch_1",
            schoolName = "THPT Nguyễn Du",
            anonCode = "HS-9999",
            friendCode = "FR-7K8M2P",
            hasPasscode = true,
            token = "tok_123",
            serverHost = "http://localhost:8080",
        )
        val encoded = KeBenJson.encodeToString(AuthSession.serializer(), updatedSession)
        val decoded = KeBenJson.decodeFromString(AuthSession.serializer(), encoded)
        assertEquals("FR-7K8M2P", decoded.friendCode)
        assertEquals("THPT Nguyễn Du", decoded.schoolName)
        assertEquals(updatedSession, decoded)
    }

    @Test
    fun testFriendCodeParserEncodeAndParse() {
        assertEquals("keben://friend/FR-7K8M2P", FriendCodeParser.encodeQrPayload("  fr-7k8m2p \n"))
        assertEquals("FR-7K8M2P", FriendCodeParser.parse("keben://friend/fr-7k8m2p"))
        assertEquals("FR-7K8M2P", FriendCodeParser.parse("KEBEN://FRIEND/FR-7K8M2P/"))
        assertEquals("FR-9A2B3C", FriendCodeParser.parse("  fr-9a2b3c\n"))
        assertEquals("AB_12", FriendCodeParser.parse("keben://friend/  ab_12/ "))
        assertNull(FriendCodeParser.parse(""))
        assertNull(FriendCodeParser.parse("   "))
        assertNull(FriendCodeParser.parse("A"))
        assertNull(FriendCodeParser.parse("-AB12"))
        assertNull(FriendCodeParser.parse("_AB12"))
        assertNull(FriendCodeParser.parse("A".repeat(33)))
        assertNull(FriendCodeParser.parse("keben://friend/"))
        assertNull(FriendCodeParser.parse("https://example.com/friend/FR-7K8M2P"))

        assertEquals("FR-7K8M2P", FriendCodeParser.parseQrPayload("keben://friend/fr-7k8m2p"))
        assertEquals("CUSTOM_01", FriendCodeParser.parseQrPayload("KEBEN://FRIEND/custom_01/"))
        assertEquals("FR-AB12", FriendCodeParser.parseQrPayload("  fr-ab12 "))
        assertNull(FriendCodeParser.parseQrPayload("FR-AB1"))
        assertNull(FriendCodeParser.parseQrPayload("FR-AB_12"))
        assertNull(FriendCodeParser.parseQrPayload("CUSTOM01"))
        assertNull(FriendCodeParser.parseQrPayload("https://example.com/friend/FR-7K8M2P"))
    }

    @Test
    fun testLookupFriendQueryEncodingAndFriendErrorMapping() = runTest {
        val session = createSession(friendCode = "FR-111111")
        val payload = """
            {
                "friend_code": "FR-AB12",
                "display_name": "Lan Anh",
                "relation": "none",
                "friendship_id": null
            }
        """.trimIndent()
        server.enqueue(MockResponse().setResponseCode(200).setBody(payload))

        val lookup = client.lookupFriend(code = "FR-AB12", auth = session)
        val recordedRequest = server.takeRequest()

        assertEquals("GET", recordedRequest.method)
        assertEquals("/api/friends/lookup", recordedRequest.requestUrl?.encodedPath)
        assertEquals("FR-AB12", recordedRequest.requestUrl?.queryParameter("code"))
        assertEquals("Bearer secret-token", recordedRequest.getHeader("Authorization"))
        assertEquals("FR-AB12", lookup.friendCode)
        assertEquals("Lan Anh", lookup.displayName)
        assertEquals("none", lookup.relation)
        assertNull(lookup.friendshipId)

        assertTrue(ApiError.Server(400, "cannot add yourself").message.contains("chính mình"))
        assertTrue(ApiError.Server(409, "already friends").message.contains("bạn bè"))
        assertTrue(ApiError.Server(409, "friend request already pending").message.contains("chờ phản hồi"))
        assertTrue(ApiError.Server(400, "cannot accept own friend request").message.contains("chấp nhận"))
        assertTrue(ApiError.Server(404, "friend not found").message.contains("mã kết bạn"))
        assertTrue(ApiError.Server(409, "friendship already accepted").message.contains("bạn bè"))
        assertTrue(ApiError.Server(403, "friendship is not accepted").message.contains("chưa phải bạn bè"))
        assertTrue(ApiError.Server(400, "maximum friendships limit reached").message.contains("giới hạn"))
        assertTrue(ApiError.Server(400, "message body contains invalid characters").message.contains("ký tự không hợp lệ"))
        assertTrue(ApiError.Server(400, "ai_nickname contains invalid characters").message.contains("ký tự không hợp lệ"))
        assertTrue(ApiError.Server(400, "name contains invalid characters").message.contains("ký tự không hợp lệ"))
        assertEquals(
            "Tin nhắn tối đa 2.000 ký tự.",
            ApiError.Server(400, "message body must be 1 to 2000 characters").message,
        )
        assertTrue(ApiError.Server(400, "body is required").message.contains("nhập nội dung"))
        assertTrue(ApiError.Server(400, "invalid json body").message.contains("định dạng"))
        assertTrue(ApiError.Server(400, "unsupported mime_type").message.contains("Định dạng tệp"))
        assertTrue(ApiError.Server(400, "unsupported attachment content type").message.contains("Định dạng tệp"))
        assertEquals(
            "Tin nhắn gốc không còn để trả lời. Bạn có thể sửa và gửi lại.",
            ApiError.Server(400, "invalid input: reply target unavailable").message,
        )
        assertEquals(
            "Mật khẩu cần từ 6 ký tự đến tối đa 72 byte UTF-8.",
            ApiError.Server(400, "invalid input: password too short").message,
        )
    }

    @Test
    fun testProfanityBlockedMappingFromCodeStatusAndMessage() = runTest {
        val session = createSession()
        val expectedDescription = "Tin nhắn chứa từ ngữ tục tĩu hoặc không phù hợp nên không thể gửi."

        server.enqueue(
            MockResponse()
                .setResponseCode(400)
                .setBody("""{"error":"blocked","code":"profanity_blocked"}"""),
        )
        try {
            client.sendFriendMessage(friendshipId = "frd_1", body = "test", auth = session)
            fail("Expected ApiError.ProfanityBlocked")
        } catch (error: ApiError) {
            assertEquals(ApiError.ProfanityBlocked("blocked"), error)
            assertEquals(expectedDescription, error.message)
        }

        server.enqueue(
            MockResponse()
                .setResponseCode(422)
                .setBody("""{"error":"rejected"}"""),
        )
        try {
            client.sendFriendMessage(friendshipId = "frd_1", body = "test", auth = session)
            fail("Expected ApiError.Server for bare 422 without profanity marker")
        } catch (error: ApiError) {
            assertEquals(ApiError.Server(422, "rejected"), error)
            assertFalse(error is ApiError.ProfanityBlocked)
        }

        server.enqueue(
            MockResponse()
                .setResponseCode(422)
                .setBody("""{"error":"blocked","code":"profanity_blocked"}"""),
        )
        try {
            client.sendFriendMessage(friendshipId = "frd_1", body = "test", auth = session)
            fail("Expected ApiError.ProfanityBlocked for 422 with profanity_blocked code")
        } catch (error: ApiError) {
            assertEquals(ApiError.ProfanityBlocked("blocked"), error)
            assertEquals(expectedDescription, error.message)
        }

        server.enqueue(
            MockResponse()
                .setResponseCode(400)
                .setBody("""{"error":"message contains profanity"}"""),
        )
        try {
            client.sendFriendMessage(friendshipId = "frd_1", body = "test", auth = session)
            fail("Expected ApiError.ProfanityBlocked for profanity message")
        } catch (error: ApiError) {
            assertEquals(ApiError.ProfanityBlocked("message contains profanity"), error)
            assertEquals(expectedDescription, error.message)
        }
    }

    @Test
    fun testFriendListETag304ReturnsCachedPayloadAndResetsOnTokenChange() = runTest {
        val sessionOne = createSession(userId = "usr_1", username = "hs01", name = "HS 01", token = "token-one")
        val sessionTwo = createSession(userId = "usr_2", username = "hs02", name = "HS 02", token = "token-two")

        val firstPayload = """
            {
                "friends": [
                    {
                        "friendship_id": "frd_1",
                        "friend_code": "FR-1111",
                        "display_name": "Lan Anh",
                        "status": "accepted",
                        "direction": null,
                        "last_message_body": "Chào cậu",
                        "last_message_at": "2026-12-08T01:00:00Z",
                        "created_at": "2026-12-08T00:00:00Z",
                        "updated_at": "2026-12-08T01:00:00Z"
                    }
                ]
            }
        """.trimIndent()
        server.enqueue(
            MockResponse()
                .setResponseCode(200)
                .addHeader("ETag", "\"friends-v1\"")
                .setBody(firstPayload),
        )
        server.enqueue(
            MockResponse()
                .setResponseCode(304)
                .addHeader("ETag", "\"friends-v1\""),
        )
        server.enqueue(
            MockResponse()
                .setResponseCode(200)
                .setBody("""{"friends":[]}"""),
        )

        val first = client.listFriends(auth = sessionOne)
        val firstRequest = server.takeRequest()
        assertNull(firstRequest.getHeader("If-None-Match"))
        assertEquals(1, first.size)
        assertEquals("frd_1", first[0].friendshipId)

        val second = client.listFriends(auth = sessionOne)
        val secondRequest = server.takeRequest()
        assertEquals("\"friends-v1\"", secondRequest.getHeader("If-None-Match"))
        assertEquals(first, second)

        val third = client.listFriends(auth = sessionTwo)
        val thirdRequest = server.takeRequest()
        assertNull(thirdRequest.getHeader("If-None-Match"))
        assertTrue(third.isEmpty())
    }

    @Test
    fun testFriendMessagesReactionsTypingAndOptimisticToggle() = runTest {
        val session = createSession()
        val messagesPayload = """
            {
                "friendship": {
                    "friendship_id": "frd_1",
                    "friend_code": "FR-1111",
                    "display_name": "Lan Anh",
                    "status": "accepted",
                    "created_at": "2026-12-08T00:00:00Z",
                    "updated_at": "2026-12-08T01:00:00Z"
                },
                "messages": [
                    {
                        "id": "m_2",
                        "friendship_id": "frd_1",
                        "is_mine": false,
                        "sender_name": "Lan Anh",
                        "body": "Không có reactions",
                        "created_at": "2026-12-08T01:00:00Z"
                    },
                    {
                        "id": "m_3",
                        "friendship_id": "frd_1",
                        "is_mine": true,
                        "sender_name": "HS 01",
                        "body": "Có reactions",
                        "created_at": "2026-12-08T01:01:00Z",
                        "reactions": [
                            {"emoji": "❤️", "count": 2, "reacted_by_me": true}
                        ]
                    }
                ],
                "has_more": true
            }
        """.trimIndent()
        server.enqueue(MockResponse().setResponseCode(200).setBody(messagesPayload))

        val listed = client.listFriendMessages(
            friendshipId = "frd_1",
            limit = 50,
            afterId = "m_1",
            beforeId = "m_9",
            auth = session,
        )
        val listRequest = server.takeRequest()
        assertEquals("GET", listRequest.method)
        assertEquals("/api/friends/frd_1/messages", listRequest.requestUrl?.encodedPath)
        assertEquals("50", listRequest.requestUrl?.queryParameter("limit"))
        assertEquals("m_1", listRequest.requestUrl?.queryParameter("after_id"))
        assertEquals("m_9", listRequest.requestUrl?.queryParameter("before_id"))
        assertEquals(true, listed.hasMore)
        assertEquals(2, listed.messages.size)
        assertTrue(listed.messages[0].reactions.isEmpty())
        assertEquals(
            listOf(FriendMessageReaction(emoji = "❤️", count = 2, reactedByMe = true)),
            listed.messages[1].reactions,
        )

        val reactionPayload = """
            {
                "friendship_id": "frd_1",
                "message_id": "m_3",
                "my_reaction": "👍",
                "reactions": [
                    {"emoji": "👍", "count": 1, "reacted_by_me": true},
                    {"emoji": "❤️", "count": 1, "reacted_by_me": false}
                ]
            }
        """.trimIndent()
        server.enqueue(MockResponse().setResponseCode(200).setBody(reactionPayload))

        val reacted = client.toggleFriendMessageReaction(
            friendshipId = "frd_1",
            messageId = "m_3",
            emoji = "👍",
            auth = session,
        )
        val reactionRequest = server.takeRequest()
        val reactionBody = Json.decodeFromString(JsonObject.serializer(), reactionRequest.body.readUtf8())
        assertEquals("PUT", reactionRequest.method)
        assertEquals("/api/friends/frd_1/messages/m_3/reaction", reactionRequest.requestUrl?.encodedPath)
        assertEquals("👍", reactionBody["emoji"]?.jsonPrimitive?.content)
        assertEquals("👍", reacted.myReaction)
        assertEquals(2, reacted.reactions.size)

        server.enqueue(MockResponse().setResponseCode(204))
        client.sendFriendTyping(friendshipId = "frd_1", isTyping = true, auth = session)
        val typingRequest = server.takeRequest()
        val typingBody = Json.decodeFromString(JsonObject.serializer(), typingRequest.body.readUtf8())
        assertEquals("POST", typingRequest.method)
        assertEquals("/api/friends/frd_1/typing", typingRequest.requestUrl?.encodedPath)
        assertEquals(true, typingBody["is_typing"]?.jsonPrimitive?.boolean)

        val peerHeart = listOf(FriendMessageReaction(emoji = "❤️", count = 1, reactedByMe = false))
        val added = FriendReactionPalette.applyingOptimisticToggle(emoji = "👍", current = peerHeart)
        assertEquals(listOf("👍", "❤️"), added.map { reaction -> reaction.emoji })
        val switched = FriendReactionPalette.applyingOptimisticToggle(emoji = "❤️", current = added)
        assertEquals(
            listOf(FriendMessageReaction(emoji = "❤️", count = 2, reactedByMe = true)),
            switched,
        )
        val removed = FriendReactionPalette.applyingOptimisticToggle(emoji = "❤️", current = switched)
        assertEquals(
            listOf(FriendMessageReaction(emoji = "❤️", count = 1, reactedByMe = false)),
            removed,
        )

        val orderedByCount = FriendReactionPalette.ordered(
            listOf(
                FriendMessageReaction(emoji = "👍", count = 1, reactedByMe = false),
                FriendMessageReaction(emoji = "🙏", count = 3, reactedByMe = true),
                FriendMessageReaction(emoji = "😂", count = 3, reactedByMe = false),
            ),
        )
        assertEquals(listOf("😂", "🙏", "👍"), orderedByCount.map { reaction -> reaction.emoji })
        assertEquals("Thích", FriendReactionPalette.accessibilityLabel("👍"))
        assertEquals("Yêu thích", FriendReactionPalette.accessibilityLabel("❤️"))
        assertEquals("Haha", FriendReactionPalette.accessibilityLabel("😂"))
        assertEquals("Bất ngờ", FriendReactionPalette.accessibilityLabel("😮"))
        assertEquals("Buồn", FriendReactionPalette.accessibilityLabel("😢"))
        assertEquals("Cảm ơn", FriendReactionPalette.accessibilityLabel("🙏"))
    }

    @Test
    fun testFriendSseParserHandlesMultiEventUtf8AndKeepalives() {
        val parser = FriendSseParser()
        val rawStream =
            ": keepalive\n\n" +
                "id: 101\n" +
                "event: friend_typing\n" +
                "data: {\"type\":\"friend_typing\",\"friendship_id\":\"frd_1\",\"is_typing\":true,\"expires_in_ms\":4500}\n\n" +
                "id: 102\n" +
                "event: friend_reaction\n" +
                "data: {\"type\":\"friend_reaction\",\"friendship_id\":\"frd_1\",\"message_id\":\"m_9\",\"reactions\":[{\"emoji\":\"🙏\",\"count\":1,\"reacted_by_me\":false}]}\n\n"

        val frames = parser.feed(rawStream.toByteArray(Charsets.UTF_8))
        assertEquals(2, frames.size)
        assertEquals("101", frames[0].eventId)
        assertEquals("friend_typing", frames[0].event.type)
        assertEquals(true, frames[0].event.isTyping)
        assertEquals(4500, frames[0].event.expiresInMs)
        assertEquals("102", frames[1].eventId)
        assertEquals("friend_reaction", frames[1].event.type)
        assertEquals(
            listOf(FriendMessageReaction(emoji = "🙏", count = 1, reactedByMe = false)),
            frames[1].event.reactions,
        )
        assertEquals("102", parser.lastEventId)
    }

    @Test
    fun testFriendMessageRecallRequestWindowSseAndErrorMapping() = runTest {
        val session = createSession()
        val referenceNow = Instant.parse("2026-12-10T03:15:00Z")

        val withinWindow = FriendMessage(
            id = "m_in",
            friendshipId = "frd_1",
            isMine = true,
            senderName = "HS 01",
            body = "Còn trong hạn",
            createdAt = "2026-12-10T03:00:01Z",
        )
        val expiredWindow = FriendMessage(
            id = "m_out",
            friendshipId = "frd_1",
            isMine = true,
            senderName = "HS 01",
            body = "Hết hạn",
            createdAt = "2026-12-10T02:59:59Z",
        )
        val peerRecent = FriendMessage(
            id = "m_peer",
            friendshipId = "frd_1",
            isMine = false,
            senderName = "Lan Anh",
            body = "Tin của bạn",
            createdAt = "2026-12-10T03:14:00Z",
        )
        assertTrue(withinWindow.isWithinRecallWindow(referenceNow))
        assertFalse(expiredWindow.isWithinRecallWindow(referenceNow))
        assertFalse(peerRecent.isWithinRecallWindow(referenceNow))

        val recallPayload = """
            {
                "id": "m_in",
                "friendship_id": "frd_1",
                "is_mine": true,
                "sender_name": "HS 01",
                "body": "should be cleared",
                "created_at": "2026-12-10T03:00:01Z",
                "recalled": true,
                "recalled_at": "2026-12-10T03:05:00Z",
                "reactions": [{"emoji": "👍", "count": 1, "reacted_by_me": true}]
            }
        """.trimIndent()
        server.enqueue(MockResponse().setResponseCode(200).setBody(recallPayload))

        val recalled = client.recallFriendMessage(
            friendshipId = "frd_1",
            messageId = "m_in",
            auth = session,
        )
        val recordedRequest = server.takeRequest()
        assertEquals("DELETE", recordedRequest.method)
        assertEquals("/api/friends/frd_1/messages/m_in", recordedRequest.requestUrl?.encodedPath)
        assertEquals("Bearer secret-token", recordedRequest.getHeader("Authorization"))
        assertTrue(recalled.recalled)
        assertEquals("", recalled.body)
        assertEquals("2026-12-10T03:05:00Z", recalled.recalledAt)
        assertTrue(recalled.reactions.isEmpty())
        assertFalse(recalled.isWithinRecallWindow(referenceNow))

        val parser = FriendSseParser()
        val rawRecallSse =
            "id: 205\n" +
                "event: friend_message_recalled\n" +
                "data: {\"type\":\"friend_message_recalled\",\"friendship_id\":\"frd_1\",\"message_id\":\"m_in\",\"message\":{\"id\":\"m_in\",\"friendship_id\":\"frd_1\",\"is_mine\":false,\"sender_name\":\"Lan Anh\",\"body\":\"\",\"created_at\":\"2026-12-10T03:00:01Z\",\"recalled\":true,\"recalled_at\":\"2026-12-10T03:05:00Z\"},\"is_latest_message\":true,\"recalled_at\":\"2026-12-10T03:05:00Z\"}\n\n"
        val recallFrames = parser.feed(rawRecallSse.toByteArray(Charsets.UTF_8))
        assertEquals(1, recallFrames.size)
        assertEquals("friend_message_recalled", recallFrames[0].event.type)
        assertEquals("m_in", recallFrames[0].event.messageId)
        assertEquals(true, recallFrames[0].event.isLatestMessage)
        assertEquals("2026-12-10T03:05:00Z", recallFrames[0].event.recalledAt)
        assertEquals(true, recallFrames[0].event.message?.recalled)

        assertEquals(
            "Chỉ có thể thu hồi tin nhắn trong vòng 15 phút sau khi gửi.",
            ApiError.Server(400, "invalid input: recall window expired").message,
        )
        assertEquals(
            "Bạn chỉ có thể thu hồi tin nhắn do chính mình gửi.",
            ApiError.Server(403, "forbidden: cannot recall another user's message").message,
        )
        assertEquals(
            "Tin nhắn đã được thu hồi nên không thể thả biểu cảm.",
            ApiError.Server(409, "conflict: cannot react to recalled message").message,
        )
    }

    @Test
    fun testCaseSseParserHandlesSliceScanningCrlfSplitChunksAndOversizedLines() {
        val parser = CaseSseParser()
        val firstPart = ": ping\r\nid: 7\r\nevent: case_updated\r\ndata: {\"case_id\":\"cas_1\""
            .toByteArray(Charsets.UTF_8)
        val secondPart = ",\"school_id\":\"sch_1\"}\r"
            .toByteArray(Charsets.UTF_8)
        val thirdPart = "\n\nid: 8\revent: case_message\rdata: {\"case_id\":\"cas_2\"}\r"
            .toByteArray(Charsets.UTF_8)
        val fourthPart = "\rid: 9\ndata: {\"case_id\":\"cas_3\",\"lane\":\"red\"}\n\n"
            .toByteArray(Charsets.UTF_8)

        assertTrue(parser.feed(firstPart).isEmpty())
        assertTrue(parser.feed(secondPart).isEmpty())

        val framesAfterThird = parser.feed(thirdPart)
        assertEquals(1, framesAfterThird.size)
        assertEquals("7", framesAfterThird[0].eventId)
        assertEquals("case_updated", framesAfterThird[0].event.type)
        assertEquals("cas_1", framesAfterThird[0].event.caseId)
        assertEquals("sch_1", framesAfterThird[0].event.schoolId)

        val framesAfterFourth = parser.feed(fourthPart)
        assertEquals(2, framesAfterFourth.size)
        assertEquals("8", framesAfterFourth[0].eventId)
        assertEquals("case_message", framesAfterFourth[0].event.type)
        assertEquals("cas_2", framesAfterFourth[0].event.caseId)
        assertEquals("9", framesAfterFourth[1].eventId)
        assertEquals("cas_3", framesAfterFourth[1].event.caseId)
        assertEquals("red", framesAfterFourth[1].event.lane)

        val oversizedLine = ("data: " + "a".repeat(70_000) + "\n\nid: 10\ndata: {\"case_id\":\"cas_4\"}\n\n")
            .toByteArray(Charsets.UTF_8)
        val recovered = parser.feed(oversizedLine)
        assertEquals(1, recovered.size)
        assertEquals("10", recovered[0].eventId)
        assertEquals("cas_4", recovered[0].event.caseId)

        val splitOversizedFirst = ("data: " + "b".repeat(40_000)).toByteArray(Charsets.UTF_8)
        val splitOversizedSecond = ("b".repeat(35_000) + "\n\nid: 11\ndata: {\"case_id\":\"cas_5\"}\n\n")
            .toByteArray(Charsets.UTF_8)
        assertTrue(parser.feed(splitOversizedFirst).isEmpty())
        val recoveredAfterSplit = parser.feed(splitOversizedSecond)
        assertEquals(1, recoveredAfterSplit.size)
        assertEquals("11", recoveredAfterSplit[0].eventId)
        assertEquals("cas_5", recoveredAfterSplit[0].event.caseId)
        assertEquals("11", parser.lastEventId)
    }

    @Test
    fun testRateLimited429ParsesRetryAfterHeaderFromServerResponse() = runTest {
        val session = createSession()
        server.enqueue(
            MockResponse()
                .setResponseCode(429)
                .addHeader("Retry-After", "45")
                .setBody("""{"error":"rate limited: passcode temporarily locked"}"""),
        )

        try {
            client.verifyPasscode(passcode = "1234", auth = session)
            fail("Expected ApiError.RateLimited")
        } catch (error: ApiError) {
            assertEquals(
                ApiError.RateLimited("rate limited: passcode temporarily locked", 45),
                error,
            )
            assertTrue(error.isRateLimited)
            assertEquals(45, error.retryAfter)
            assertEquals(
                "Nhập sai mã khóa quá nhiều lần. Vui lòng thử lại sau 45 giây.",
                error.message,
            )
        }
    }

    @Test
    fun testCoalescesConcurrentGetRequestsAndDiscardsCookies() = runTest {
        val session = createSession()
        val profilePayload = """
            {
                "id": "usr_1",
                "username": "hs01",
                "name": "HS 01",
                "role": "student"
            }
        """.trimIndent()
        server.enqueue(
            MockResponse()
                .setResponseCode(200)
                .addHeader("Set-Cookie", "keben_session=should-not-persist; Path=/")
                .setBodyDelay(120L, TimeUnit.MILLISECONDS)
                .setBody(profilePayload),
        )
        server.enqueue(
            MockResponse()
                .setResponseCode(200)
                .setBody(profilePayload),
        )

        val firstCall = async { client.profile(auth = session) }
        val secondCall = async { client.profile(auth = session) }
        val profiles = awaitAll(firstCall, secondCall)

        assertEquals(2, profiles.size)
        assertEquals(profiles[0], profiles[1])
        assertEquals(1, server.requestCount)
        server.takeRequest()

        client.profile(auth = session)
        val followUpRequest = server.takeRequest()
        assertNull(followUpRequest.getHeader("Cookie"))
    }

    @Test
    fun testFriendRealtimeHubEventsAfterTailSliceAcrossRingWraparound() = runTest {
        val hub = FriendRealtimeHub(externalScope = backgroundScope)
        val totalEvents = FriendRealtimeHub.MAX_BUFFERED_EVENTS + 40
        val oldestExpectedSequence = totalEvents - FriendRealtimeHub.MAX_BUFFERED_EVENTS + 1
        hub.prepareForStream(userId = "usr_1")

        assertTrue(hub.eventsAfter(0).isEmpty())

        for (eventNumber in 1..totalEvents) {
            val event = when {
                eventNumber == totalEvents - 3 -> FriendSseEvent(type = "resync")
                eventNumber == totalEvents - 2 -> FriendSseEvent(type = "friendship_updated", friendshipId = null)
                eventNumber % 2 == 0 -> FriendSseEvent(type = "friend_message", friendshipId = "frd_even")
                else -> FriendSseEvent(type = "friend_message", friendshipId = "frd_odd")
            }
            hub.handleIncoming(
                event = event,
                eventId = "evt_$eventNumber",
                userId = "usr_1",
            )
        }

        assertEquals(totalEvents, hub.eventSequence.value)
        assertEquals("evt_$totalEvents", hub.lastEventIdFor("usr_1"))

        val fullBuffered = hub.eventsAfter(0)
        assertEquals(FriendRealtimeHub.MAX_BUFFERED_EVENTS, fullBuffered.size)
        assertEquals(oldestExpectedSequence, fullBuffered.first().sequence)
        assertEquals(totalEvents, fullBuffered.last().sequence)
        assertEquals(fullBuffered, hub.eventsAfter(oldestExpectedSequence - 1))
        assertEquals(fullBuffered, hub.eventsAfter(-10))

        val skippedOldest = hub.eventsAfter(oldestExpectedSequence)
        assertEquals(FriendRealtimeHub.MAX_BUFFERED_EVENTS - 1, skippedOldest.size)
        assertEquals(oldestExpectedSequence + 1, skippedOldest.first().sequence)
        assertEquals(totalEvents, skippedOldest.last().sequence)

        val tailFive = hub.eventsAfter(totalEvents - 5)
        assertEquals(
            ((totalEvents - 4)..totalEvents).toList(),
            tailFive.map { envelope -> envelope.sequence },
        )
        assertEquals(
            listOf(totalEvents),
            hub.eventsAfter(totalEvents - 1).map { envelope -> envelope.sequence },
        )
        assertTrue(hub.eventsAfter(totalEvents).isEmpty())
        assertTrue(hub.eventsAfter(totalEvents + 50).isEmpty())

        val filteredEvenTail = hub.eventsAfter(sequence = totalEvents - 5, friendshipId = "frd_even")
        assertEquals(
            listOf(totalEvents - 4, totalEvents - 3, totalEvents - 2, totalEvents),
            filteredEvenTail.map { envelope -> envelope.sequence },
        )

        val filteredOddTail = hub.eventsAfter(sequence = totalEvents - 5, friendshipId = "frd_odd")
        assertEquals(
            listOf(totalEvents - 3, totalEvents - 2, totalEvents - 1),
            filteredOddTail.map { envelope -> envelope.sequence },
        )

        hub.resetForSignOut()
        assertTrue(hub.eventsAfter(0).isEmpty())
    }

    @Test
    fun testFriendMessageReplyWireContractAndRecalledClearing() = runTest {
        val session = createSession()
        val replyResponse = """
            {
                "id": "m_reply_1",
                "friendship_id": "frd_1",
                "is_mine": true,
                "sender_name": "HS 01",
                "body": "Mình sẽ đến",
                "created_at": "2026-12-16T08:00:00Z",
                "reply_to": {
                    "message_id": "m_orig_1",
                    "sender_name": "Lan Anh",
                    "body": "Hẹn gặp sau buổi học"
                }
            }
        """.trimIndent()
        server.enqueue(MockResponse().setResponseCode(201).setBody(replyResponse))

        val sent = client.sendFriendMessage(
            friendshipId = "frd_1",
            body = "Mình sẽ đến",
            auth = session,
            replyToMessageId = " m_orig_1 ",
        )
        val recordedRequest = server.takeRequest()
        val requestJson = Json.decodeFromString(JsonObject.serializer(), recordedRequest.body.readUtf8())
        assertEquals("m_orig_1", requestJson["reply_to_message_id"]?.jsonPrimitive?.content)
        assertEquals(
            FriendMessageReply(
                messageId = "m_orig_1",
                senderName = "Lan Anh",
                body = "Hẹn gặp sau buổi học",
                recalled = false,
            ),
            sent.replyTo,
        )

        val recalledJson = """
            {
                "id": "m_reply_2",
                "friendship_id": "frd_1",
                "is_mine": true,
                "sender_name": "HS 01",
                "body": "Đã xóa",
                "created_at": "2026-12-16T08:01:00Z",
                "recalled": true,
                "reply_to": {
                    "message_id": "m_orig_1",
                    "sender_name": "Lan Anh",
                    "body": "Không được lộ"
                }
            }
        """.trimIndent()
        val decodedRecalled = KeBenJson.decodeFromString(FriendMessage.serializer(), recalledJson)
        assertTrue(decodedRecalled.recalled)
        assertNull(decodedRecalled.replyTo)
    }

    @Test
    fun testSseStreamRejectsNonEventStreamAndTerminatesOn403() = runTest {
        val session = createSession()
        server.enqueue(
            MockResponse()
                .setResponseCode(200)
                .addHeader("Content-Type", "text/html; charset=utf-8")
                .setBody("<html>captive portal</html>"),
        )
        server.enqueue(
            MockResponse()
                .setResponseCode(403)
                .addHeader("Content-Type", "application/json")
                .setBody("""{"error":"forbidden"}"""),
        )

        val updates = client.friendEventStream(auth = session).toList()
        assertEquals(2, updates.size)
        assertEquals(FriendStreamUpdate.Disconnected, updates[0])
        assertEquals(FriendStreamUpdate.Unauthorized(ApiError.Server(403, "forbidden")), updates[1])
        assertEquals(2, server.requestCount)

        server.enqueue(
            MockResponse()
                .setResponseCode(200)
                .addHeader("Content-Type", "TEXT/EVENT-STREAM; charset=utf-8")
                .setBody("id: 1\nevent: friend_typing\ndata: {\"type\":\"friend_typing\",\"friendship_id\":\"frd_1\",\"is_typing\":true}\n\n"),
        )
        val streamUpdates = client.friendEventStream(auth = session).take(2).toList()
        assertEquals(FriendStreamUpdate.Connected, streamUpdates[0])
        val eventUpdate = streamUpdates[1] as FriendStreamUpdate.Event
        assertEquals("friend_typing", eventUpdate.frame.event.type)
    }

    @Test
    fun testBoundedResponseBodyLimitsAndBiometricLockoutMapping() = runTest {
        val session = createSession()
        val boundedClient = APIClient(
            baseClient = baseOkHttpClient,
            maxResponseBodyBytes = 64,
        )
        val oversizedPayload = """{"friends":[],"padding":"${"a".repeat(128)}"}"""
        server.enqueue(
            MockResponse()
                .setResponseCode(200)
                .setBody(oversizedPayload),
        )
        try {
            boundedClient.listFriends(auth = session)
            fail("Expected IOException for oversized response body")
        } catch (error: IOException) {
            assertTrue(error.message.orEmpty().contains("exceeds maximum"))
        }

        val hugeErrorBody = """{"error":"${"x".repeat(10_000)}"}"""
        server.enqueue(
            MockResponse()
                .setResponseCode(500)
                .setBody(hugeErrorBody),
        )
        try {
            boundedClient.sendFriendMessage(friendshipId = "frd_1", body = "hi", auth = session)
            fail("Expected ApiError.Server for bounded 500 error body")
        } catch (error: ApiError.Server) {
            assertEquals(500, error.statusCode)
        }

        assertEquals(
            BiometricOutcome.FAILED,
            AndroidBiometricAuthenticator.mapErrorCode(BiometricPrompt.ERROR_LOCKOUT),
        )
        assertEquals(
            BiometricOutcome.FAILED,
            AndroidBiometricAuthenticator.mapErrorCode(BiometricPrompt.ERROR_LOCKOUT_PERMANENT),
        )
    }

    @Test
    fun testExecuteStreamingJsonEnforcesMaxResponseBodyBytesForContentLengthAndChunked() = runTest {
        val session = createSession()
        val boundedClient = APIClient(
            baseClient = baseOkHttpClient,
            maxResponseBodyBytes = 64,
        )
        val oversizedProfilePayload = """{"id":"usr_1","username":"hs01","name":"${"a".repeat(96)}","role":"student"}"""

        server.enqueue(
            MockResponse()
                .setResponseCode(200)
                .setBody(oversizedProfilePayload),
        )
        try {
            boundedClient.profile(auth = session)
            fail("Expected IOException when streaming JSON Content-Length exceeds maxResponseBodyBytes")
        } catch (error: IOException) {
            assertTrue(error.message.orEmpty().contains("exceeds maximum"))
        }

        server.enqueue(
            MockResponse()
                .setResponseCode(200)
                .setChunkedBody(oversizedProfilePayload, 16),
        )
        try {
            boundedClient.profile(auth = session)
            fail("Expected IOException when chunked streaming JSON exceeds maxResponseBodyBytes")
        } catch (error: IOException) {
            assertTrue(error.message.orEmpty().contains("exceeds maximum"))
        }

        val exactFitPayload = """{"id":"usr_1","username":"hs01","name":"HS","role":"student"}"""
        val exactFitClient = APIClient(
            baseClient = baseOkHttpClient,
            maxResponseBodyBytes = exactFitPayload.toByteArray(Charsets.UTF_8).size,
        )
        server.enqueue(
            MockResponse()
                .setResponseCode(200)
                .setChunkedBody(exactFitPayload, 16),
        )
        val decodedProfile = exactFitClient.profile(auth = session)
        assertEquals("usr_1", decodedProfile.id)
        assertEquals("HS", decodedProfile.name)
    }

    @Test
    fun testFriendMessageReplyRedactsBodyWhenRecalledInConstructorCopyAndJson() {
        val constructedRecalled = FriendMessageReply(
            messageId = "m_orig_1",
            senderName = "Lan Anh",
            body = "Nội dung nhạy cảm",
            recalled = true,
        )
        assertTrue(constructedRecalled.recalled)
        assertEquals("", constructedRecalled.body)

        val visibleReply = FriendMessageReply(
            messageId = "m_orig_2",
            senderName = "Lan Anh",
            body = "Đang hiện",
            recalled = false,
        )
        assertEquals("Đang hiện", visibleReply.body)
        val copiedRecalled = visibleReply.copy(recalled = true)
        assertTrue(copiedRecalled.recalled)
        assertEquals("", copiedRecalled.body)

        val recalledReplyJson = """
            {
                "message_id": "m_orig_3",
                "sender_name": "Lan Anh",
                "body": "Không được lộ",
                "recalled": true
            }
        """.trimIndent()
        val decodedRecalledReply = KeBenJson.decodeFromString(FriendMessageReply.serializer(), recalledReplyJson)
        assertTrue(decodedRecalledReply.recalled)
        assertEquals("", decodedRecalledReply.body)

        val messageWithRecalledReplyJson = """
            {
                "id": "m_wrap_1",
                "friendship_id": "frd_1",
                "is_mine": false,
                "sender_name": "Minh",
                "body": "Trả lời tin đã thu hồi",
                "created_at": "2026-12-16T08:05:00Z",
                "reply_to": {
                    "message_id": "m_orig_4",
                    "sender_name": "Lan Anh",
                    "body": "Bí mật phải bị ẩn",
                    "recalled": true
                }
            }
        """.trimIndent()
        val decodedWrap = KeBenJson.decodeFromString(FriendMessage.serializer(), messageWithRecalledReplyJson)
        assertEquals(true, decodedWrap.replyTo?.recalled)
        assertEquals("", decodedWrap.replyTo?.body)

        val nullableFieldsJson = """
            {
                "message_id": "m_orig_5",
                "sender_name": null,
                "body": null,
                "recalled": null
            }
        """.trimIndent()
        val decodedNulls = KeBenJson.decodeFromString(FriendMessageReply.serializer(), nullableFieldsJson)
        assertEquals("m_orig_5", decodedNulls.messageId)
        assertEquals("", decodedNulls.senderName)
        assertEquals("", decodedNulls.body)
        assertFalse(decodedNulls.recalled)
    }

    @Test
    fun testStaffAdminEndpointsCounselorCasePatchAndSseStreams() = runTest {
        val adminSession = createSession(userId = "usr_admin", username = "admin", name = "Admin", token = "tok_admin")
        val counselorSession = createSession(userId = "usr_c1", username = "tvv01", name = "TVV 01", token = "tok_c1")
        val schoolSession = createSession(userId = "usr_s1", username = "nt01", name = "NT 01", token = "tok_s1")

        val sampleSchoolJson = """
            {
                "id": "sch_1",
                "name": "THPT Nguyễn Du",
                "level": "thpt",
                "sla_orange_mins": 240,
                "sla_yellow_mins": 1440,
                "created_at": "2026-12-01T00:00:00Z"
            }
        """.trimIndent()
        val sampleInviteJson = """
            {
                "code": "INV-ND01",
                "school_id": "sch_1",
                "max_uses": 500,
                "used_count": 12,
                "expires_at": "2027-01-01T00:00:00Z",
                "created_at": "2026-12-01T00:00:00Z"
            }
        """.trimIndent()
        val sampleManagedUserJson = """
            {
                "id": "usr_staff_1",
                "username": "tvv01",
                "name": "Cô Minh",
                "role": "counselor",
                "school_id": "sch_1",
                "school_ids": ["sch_1", "sch_2"],
                "status": "active",
                "created_at": "2026-12-01T00:00:00Z"
            }
        """.trimIndent()
        val sampleCaseJson = """
            {
                "id": "case_staff_1",
                "case_code": "KB-5001",
                "school_id": "sch_1",
                "reporter_anon_code": "HS-01",
                "is_witness": false,
                "category": "cyberbullying",
                "imminent_danger": false,
                "repeated": true,
                "sleep_or_school_fear": false,
                "lane": "yellow",
                "status": "in_progress",
                "assigned_to": "",
                "escalated_to_school": true,
                "flagged_unreliable": false,
                "created_at": "2026-12-16T08:00:00Z",
                "updated_at": "2026-12-16T08:10:00Z"
            }
        """.trimIndent()
        val sampleDetailJson = """{"case":$sampleCaseJson,"messages":[],"attachments":[]}"""
        val sampleMessageJson = """
            {
                "id": "cmsg_1",
                "case_id": "case_staff_1",
                "sender_role": "counselor",
                "body": "Thầy cô đã tiếp nhận",
                "created_at": "2026-12-16T08:11:00Z"
            }
        """.trimIndent()

        val shapedUnassign = CounselorCasePatch(
            status = CaseStatus.IN_PROGRESS,
            laneReason = "   ",
            assignedTo = "  ",
            resolutionNote = "  Đang theo dõi  ",
            escalatedToSchool = true,
        ).shaped()
        val encodedUnassign = KeBenJson.encodeToString(CounselorCasePatch.serializer(), shapedUnassign)
        val unassignJson = Json.decodeFromString(JsonObject.serializer(), encodedUnassign)
        assertEquals("in_progress", unassignJson["status"]?.jsonPrimitive?.content)
        assertEquals("", unassignJson["assigned_to"]?.jsonPrimitive?.content)
        assertEquals("Đang theo dõi", unassignJson["resolution_note"]?.jsonPrimitive?.content)
        assertEquals(true, unassignJson["escalated_to_school"]?.jsonPrimitive?.boolean)
        assertNull(unassignJson["lane_reason"])
        assertNull(unassignJson["lane"])

        val encodedStatusOnly = KeBenJson.encodeToString(
            CounselorCasePatch.serializer(),
            CounselorCasePatch(status = CaseStatus.ACCEPTED),
        )
        val statusOnlyJson = Json.decodeFromString(JsonObject.serializer(), encodedStatusOnly)
        assertEquals("accepted", statusOnlyJson["status"]?.jsonPrimitive?.content)
        assertNull(statusOnlyJson["assigned_to"])

        server.enqueue(MockResponse().setResponseCode(200).addHeader("ETag", "\"schools-1\"").setBody("[$sampleSchoolJson]"))
        server.enqueue(MockResponse().setResponseCode(304).addHeader("ETag", "\"schools-1\""))
        val schoolsFirst = client.listAdminSchools(auth = adminSession)
        val schoolsSecond = client.listAdminSchools(auth = adminSession)
        assertEquals(schoolsFirst, schoolsSecond)
        assertEquals("/api/admin/schools", server.takeRequest().requestUrl?.encodedPath)
        assertEquals("\"schools-1\"", server.takeRequest().getHeader("If-None-Match"))

        server.enqueue(MockResponse().setResponseCode(201).setBody("""{"school":$sampleSchoolJson,"invite_code":$sampleInviteJson}"""))
        val createdSchool = client.createAdminSchool(
            auth = adminSession,
            request = CreateSchoolRequest(
                name = "THPT Nguyễn Du",
                level = SchoolLevel.THPT,
                slaOrangeMins = 240,
                slaYellowMins = 1440,
            ),
        )
        assertEquals("sch_1", createdSchool.school.id)
        val createSchoolRequest = server.takeRequest()
        assertEquals("POST", createSchoolRequest.method)
        assertEquals("/api/admin/schools", createSchoolRequest.requestUrl?.encodedPath)
        val createSchoolBody = Json.decodeFromString(JsonObject.serializer(), createSchoolRequest.body.readUtf8())
        assertEquals("thpt", createSchoolBody["level"]?.jsonPrimitive?.content)
        assertEquals(240, createSchoolBody["sla_orange_mins"]?.jsonPrimitive?.int)

        server.enqueue(MockResponse().setResponseCode(200).setBody(sampleSchoolJson))
        client.updateAdminSchool(
            auth = adminSession,
            schoolId = "sch_1",
            request = UpdateSchoolRequest(name = "THPT Nguyễn Du Mới", level = SchoolLevel.THPT),
        )
        val updateSchoolRequest = server.takeRequest()
        assertEquals("PATCH", updateSchoolRequest.method)
        assertEquals("/api/admin/schools/sch_1", updateSchoolRequest.requestUrl?.encodedPath)

        server.enqueue(MockResponse().setResponseCode(200).setBody("[$sampleInviteJson]"))
        val invites = client.listAdminInvites(auth = adminSession, schoolId = "sch_1")
        assertEquals(1, invites.size)
        val listInvitesRequest = server.takeRequest()
        assertEquals("/api/admin/invites", listInvitesRequest.requestUrl?.encodedPath)
        assertEquals("sch_1", listInvitesRequest.requestUrl?.queryParameter("school_id"))

        server.enqueue(MockResponse().setResponseCode(201).setBody(sampleInviteJson))
        client.createAdminSchoolInvite(
            auth = adminSession,
            schoolId = "sch_1",
            request = CreateInviteCodeRequest(code = "INV-ND01", maxUses = 500, expiresDays = 30),
        )
        val createInviteRequest = server.takeRequest()
        assertEquals("POST", createInviteRequest.method)
        assertEquals("/api/admin/schools/sch_1/invites", createInviteRequest.requestUrl?.encodedPath)

        server.enqueue(MockResponse().setResponseCode(200).setBody("[$sampleManagedUserJson]"))
        val adminUsers = client.listAdminUsers(auth = adminSession, role = "counselor", schoolId = "sch_1")
        assertEquals(listOf("sch_1", "sch_2"), adminUsers.first().schoolIds)
        val listUsersRequest = server.takeRequest()
        assertEquals("/api/admin/users", listUsersRequest.requestUrl?.encodedPath)
        assertEquals("counselor", listUsersRequest.requestUrl?.queryParameter("role"))
        assertEquals("sch_1", listUsersRequest.requestUrl?.queryParameter("school_id"))

        server.enqueue(MockResponse().setResponseCode(201).setBody(sampleManagedUserJson))
        client.createAdminUser(
            auth = adminSession,
            request = CreateAdminUserRequest(
                username = "tvv01",
                name = "Cô Minh",
                password = "Password123!",
                role = "counselor",
                schoolIds = listOf("sch_1", "sch_2"),
            ),
        )
        val createUserRequest = server.takeRequest()
        assertEquals("POST", createUserRequest.method)
        assertEquals("/api/admin/users", createUserRequest.requestUrl?.encodedPath)

        server.enqueue(MockResponse().setResponseCode(200).setBody(sampleManagedUserJson))
        client.updateAdminUserStatus(auth = adminSession, userId = "usr_staff_1", status = "disabled")
        val statusRequest = server.takeRequest()
        assertEquals("PATCH", statusRequest.method)
        assertEquals("/api/admin/users/usr_staff_1/status", statusRequest.requestUrl?.encodedPath)
        assertEquals(
            "disabled",
            Json.decodeFromString(JsonObject.serializer(), statusRequest.body.readUtf8())["status"]?.jsonPrimitive?.content,
        )

        server.enqueue(MockResponse().setResponseCode(200).setBody(sampleManagedUserJson))
        client.resetAdminUserPassword(auth = adminSession, userId = "usr_staff_1", password = "NewPassword123!")
        val resetPasswordRequest = server.takeRequest()
        assertEquals("POST", resetPasswordRequest.method)
        assertEquals("/api/admin/users/usr_staff_1/reset-password", resetPasswordRequest.requestUrl?.encodedPath)
        assertEquals(
            "NewPassword123!",
            Json.decodeFromString(JsonObject.serializer(), resetPasswordRequest.body.readUtf8())["password"]?.jsonPrimitive?.content,
        )

        server.enqueue(MockResponse().setResponseCode(200).setBody(sampleManagedUserJson))
        client.setAdminCounselorSchools(auth = adminSession, userId = "usr_staff_1", schoolIds = listOf("sch_1", "sch_2"))
        val setSchoolsRequest = server.takeRequest()
        assertEquals("PUT", setSchoolsRequest.method)
        assertEquals("/api/admin/users/usr_staff_1/schools", setSchoolsRequest.requestUrl?.encodedPath)
        assertEquals(
            2,
            Json.decodeFromString(JsonObject.serializer(), setSchoolsRequest.body.readUtf8())["school_ids"]?.jsonArray?.size,
        )

        server.enqueue(MockResponse().setResponseCode(200).setBody("[$sampleSchoolJson]"))
        assertEquals(1, client.listCounselorSchools(auth = counselorSession).size)
        assertEquals("/api/counselor/schools", server.takeRequest().requestUrl?.encodedPath)

        server.enqueue(MockResponse().setResponseCode(200).addHeader("ETag", "\"c-cases-1\"").setBody("[$sampleCaseJson]"))
        val filteredCases = client.listCounselorCases(
            auth = counselorSession,
            filter = CounselorCaseFilter(
                schoolId = "sch_1",
                lane = CaseLane.YELLOW,
                status = CaseStatus.IN_PROGRESS,
                limit = 20,
                offset = 0,
            ),
        )
        assertEquals(1, filteredCases.size)
        val counselorCasesRequest = server.takeRequest()
        assertEquals("/api/counselor/cases", counselorCasesRequest.requestUrl?.encodedPath)
        assertEquals("sch_1", counselorCasesRequest.requestUrl?.queryParameter("school_id"))
        assertEquals("yellow", counselorCasesRequest.requestUrl?.queryParameter("lane"))
        assertEquals("in_progress", counselorCasesRequest.requestUrl?.queryParameter("status"))
        assertEquals("20", counselorCasesRequest.requestUrl?.queryParameter("limit"))
        assertNull(counselorCasesRequest.requestUrl?.queryParameter("offset"))

        server.enqueue(MockResponse().setResponseCode(200).addHeader("ETag", "\"c-cases-after\"").setBody("[$sampleCaseJson]"))
        server.enqueue(MockResponse().setResponseCode(200).setBody("[$sampleCaseJson]"))
        client.listCounselorCases(
            auth = counselorSession,
            filter = CounselorCaseFilter(afterId = "case_0"),
        )
        client.listCounselorCases(
            auth = counselorSession,
            filter = CounselorCaseFilter(afterId = "case_0"),
        )
        val firstCursorRequest = server.takeRequest()
        assertEquals("case_0", firstCursorRequest.requestUrl?.queryParameter("after_id"))
        assertNull(firstCursorRequest.getHeader("If-None-Match"))
        val secondCursorRequest = server.takeRequest()
        assertEquals("case_0", secondCursorRequest.requestUrl?.queryParameter("after_id"))
        assertNull(secondCursorRequest.getHeader("If-None-Match"))

        server.enqueue(MockResponse().setResponseCode(200).addHeader("ETag", "\"cd-1\"").setBody(sampleDetailJson))
        server.enqueue(MockResponse().setResponseCode(200).addHeader("ETag", "\"cd-2\"").setBody(sampleDetailJson))
        client.getCounselorCase(auth = counselorSession, caseId = "case_staff_1", skipCache = false)
        client.getCounselorCase(auth = counselorSession, caseId = "case_staff_1", skipCache = true)
        assertNull(server.takeRequest().getHeader("If-None-Match"))
        assertNull(server.takeRequest().getHeader("If-None-Match"))

        server.enqueue(MockResponse().setResponseCode(200).setBody(sampleCaseJson))
        client.patchCounselorCase(
            auth = counselorSession,
            caseId = "case_staff_1",
            patch = CounselorCasePatch(assignedTo = ""),
        )
        val patchCaseRequest = server.takeRequest()
        assertEquals("PATCH", patchCaseRequest.method)
        assertEquals("/api/counselor/cases/case_staff_1", patchCaseRequest.requestUrl?.encodedPath)
        assertEquals(
            "",
            Json.decodeFromString(JsonObject.serializer(), patchCaseRequest.body.readUtf8())["assigned_to"]?.jsonPrimitive?.content,
        )

        server.enqueue(MockResponse().setResponseCode(201).setBody(sampleMessageJson))
        client.sendCounselorMessage(auth = counselorSession, caseId = "case_staff_1", body = "Thầy cô đã tiếp nhận")
        val counselorMessageRequest = server.takeRequest()
        assertEquals("POST", counselorMessageRequest.method)
        assertEquals("/api/counselor/cases/case_staff_1/messages", counselorMessageRequest.requestUrl?.encodedPath)

        server.enqueue(MockResponse().setResponseCode(200).setBody("[$sampleCaseJson]"))
        client.listSchoolCases(auth = schoolSession, schoolId = "sch_1")
        val schoolCasesRequest = server.takeRequest()
        assertEquals("/api/school/cases", schoolCasesRequest.requestUrl?.encodedPath)
        assertEquals("sch_1", schoolCasesRequest.requestUrl?.queryParameter("school_id"))

        server.enqueue(MockResponse().setResponseCode(200).setBody(sampleDetailJson))
        client.getSchoolCase(auth = schoolSession, caseId = "case_staff_1", skipCache = true)
        assertEquals("/api/school/cases/case_staff_1", server.takeRequest().requestUrl?.encodedPath)

        server.enqueue(MockResponse().setResponseCode(201).setBody(sampleMessageJson))
        client.sendSchoolMessage(auth = schoolSession, caseId = "case_staff_1", body = "Nhà trường đã nhận")
        val schoolMessageRequest = server.takeRequest()
        assertEquals("POST", schoolMessageRequest.method)
        assertEquals("/api/school/cases/case_staff_1/messages", schoolMessageRequest.requestUrl?.encodedPath)

        server.enqueue(
            MockResponse().setResponseCode(200).setBody(
                """
                {
                    "school_id": "sch_1",
                    "days": 30,
                    "min_reporters": 5,
                    "sufficient_sample": false,
                    "distinct_reporters": 2,
                    "total_cases": 2,
                    "by_location": null,
                    "by_time_bucket": null,
                    "by_category": null
                }
                """.trimIndent(),
            ),
        )
        val heatmap = client.getSchoolHeatmap(auth = schoolSession, days = 30, schoolId = "sch_1")
        assertFalse(heatmap.sufficientSample)
        assertTrue(heatmap.byLocation.isEmpty())
        val heatmapRequest = server.takeRequest()
        assertEquals("/api/school/heatmap", heatmapRequest.requestUrl?.encodedPath)
        assertEquals("30", heatmapRequest.requestUrl?.queryParameter("days"))
        assertEquals("sch_1", heatmapRequest.requestUrl?.queryParameter("school_id"))

        server.enqueue(
            MockResponse().setResponseCode(200).setBody(
                """
                {
                    "school_id": "sch_1",
                    "days": 14,
                    "min_students": 5,
                    "sufficient_sample": false,
                    "daily": null
                }
                """.trimIndent(),
            ),
        )
        val moodSummary = client.getSchoolMoodSummary(auth = schoolSession, days = 14, schoolId = "sch_1")
        assertFalse(moodSummary.sufficientSample)
        assertTrue(moodSummary.daily.isEmpty())
        val moodSummaryRequest = server.takeRequest()
        assertEquals("/api/school/mood-summary", moodSummaryRequest.requestUrl?.encodedPath)
        assertEquals("14", moodSummaryRequest.requestUrl?.queryParameter("days"))
        assertEquals("sch_1", moodSummaryRequest.requestUrl?.queryParameter("school_id"))

        server.enqueue(
            MockResponse()
                .setResponseCode(200)
                .addHeader("Content-Type", "text/event-stream")
                .setBody("id: 51\nevent: red_case_created\ndata: {\"type\":\"red_case_created\",\"case_id\":\"case_staff_1\",\"lane\":\"red\"}\n\n"),
        )
        val counselorStreamUpdates = client.counselorEventStream(auth = counselorSession).take(2).toList()
        assertEquals(CaseStreamUpdate.Connected, counselorStreamUpdates[0])
        val counselorEvent = counselorStreamUpdates[1] as CaseStreamUpdate.Event
        assertEquals("red_case_created", counselorEvent.frame.event.type)
        assertEquals("/api/counselor/events", server.takeRequest().requestUrl?.encodedPath)

        server.enqueue(
            MockResponse()
                .setResponseCode(403)
                .addHeader("Content-Type", "application/json")
                .setBody("""{"error":"forbidden"}"""),
        )
        val schoolStreamUpdates = client.schoolEventStream(auth = schoolSession).toList()
        assertEquals(1, schoolStreamUpdates.size)
        assertEquals(CaseStreamUpdate.Unauthorized(ApiError.Server(403, "forbidden")), schoolStreamUpdates[0])
        assertEquals("/api/school/events", server.takeRequest().requestUrl?.encodedPath)
    }

    @Test
    fun testSseParsersSuppressOversizedMultilineEventsAndStripLeadingUtf8Bom() {
        val utf8Bom = byteArrayOf(0xEF.toByte(), 0xBB.toByte(), 0xBF.toByte())
        val bomFriendParser = FriendSseParser()
        val singleChunkBomPayload = utf8Bom + (
            "id: 1\n" +
                "event: friend_typing\n" +
                "data: {\"type\":\"friend_typing\",\"friendship_id\":\"frd_bom\",\"is_typing\":true}\n\n"
            ).toByteArray(Charsets.UTF_8)
        assertTrue(bomFriendParser.feed(ByteArray(0)).isEmpty())
        val singleChunkFrames = bomFriendParser.feed(singleChunkBomPayload)
        assertEquals(1, singleChunkFrames.size)
        assertEquals("1", singleChunkFrames[0].eventId)
        assertEquals("friend_typing", singleChunkFrames[0].event.type)
        assertEquals("frd_bom", singleChunkFrames[0].event.friendshipId)

        val splitBomParser = CaseSseParser()
        assertTrue(splitBomParser.feed(byteArrayOf(0xEF.toByte())).isEmpty())
        assertTrue(splitBomParser.feed(byteArrayOf(0xBB.toByte())).isEmpty())
        val splitBomFrames = splitBomParser.feed(
            byteArrayOf(0xBF.toByte()) +
                "id: 19\nevent: case_updated\ndata: {\"case_id\":\"cas_bom\"}\n\n".toByteArray(Charsets.UTF_8),
        )
        assertEquals(1, splitBomFrames.size)
        assertEquals("19", splitBomFrames[0].eventId)
        assertEquals("case_updated", splitBomFrames[0].event.type)
        assertEquals("cas_bom", splitBomFrames[0].event.caseId)
        assertEquals("19", splitBomParser.lastEventId)

        val directOversizedCorruptedEvent = (
            "data: " + "a".repeat(70_000) +
                "\nid: 999\nevent: case_deleted\ndata: {\"case_id\":\"corrupted_direct\"}\n\n"
            ).toByteArray(Charsets.UTF_8)
        assertTrue(splitBomParser.feed(directOversizedCorruptedEvent).isEmpty())
        assertEquals("19", splitBomParser.lastEventId)

        val lineTooLongPartOne = ("data: " + "b".repeat(40_000)).toByteArray(Charsets.UTF_8)
        val lineTooLongPartTwo = "b".repeat(30_000).toByteArray(Charsets.UTF_8)
        val lineTooLongPartThree = (
            "b\nid: 998\nevent: case_deleted\ndata: {\"case_id\":\"corrupted_long\"}\n\n"
            ).toByteArray(Charsets.UTF_8)
        assertTrue(splitBomParser.feed(lineTooLongPartOne).isEmpty())
        assertTrue(splitBomParser.feed(lineTooLongPartTwo).isEmpty())
        assertTrue(splitBomParser.feed(lineTooLongPartThree).isEmpty())
        assertEquals("19", splitBomParser.lastEventId)

        val bufferedOverflowPartOne = ("data: " + "c".repeat(40_000)).toByteArray(Charsets.UTF_8)
        val bufferedOverflowPartTwo = (
            "c".repeat(30_000) +
                "\nid: 997\nevent: case_deleted\ndata: {\"case_id\":\"corrupted_buf\"}\n\n"
            ).toByteArray(Charsets.UTF_8)
        assertTrue(splitBomParser.feed(bufferedOverflowPartOne).isEmpty())
        assertTrue(splitBomParser.feed(bufferedOverflowPartTwo).isEmpty())
        assertEquals("19", splitBomParser.lastEventId)

        val recoveryEvent = "id: 20\nevent: case_message\ndata: {\"case_id\":\"cas_ok\"}\n\n"
            .toByteArray(Charsets.UTF_8)
        val recoveredFrames = splitBomParser.feed(recoveryEvent)
        assertEquals(1, recoveredFrames.size)
        assertEquals("20", recoveredFrames[0].eventId)
        assertEquals("case_message", recoveredFrames[0].event.type)
        assertEquals("cas_ok", recoveredFrames[0].event.caseId)
        assertEquals("20", splitBomParser.lastEventId)

        val nonBomParser = CaseSseParser()
        val nonBomPrefixThenValid = byteArrayOf(0xEF.toByte(), 0xBB.toByte()) +
            byteArrayOf(0x80.toByte()) +
            "\n\nid: 21\ndata: {\"case_id\":\"cas_after_non_bom\"}\n\n".toByteArray(Charsets.UTF_8)
        val nonBomFrames = nonBomParser.feed(nonBomPrefixThenValid)
        assertEquals(1, nonBomFrames.size)
        assertEquals("21", nonBomFrames[0].eventId)
        assertEquals("cas_after_non_bom", nonBomFrames[0].event.caseId)
    }

    @Test
    fun testFriendRealtimeHubEventsAfterWithGapAndBoundedFriendshipStates() = runTest {
        val hub = FriendRealtimeHub(externalScope = backgroundScope)
        val subscribedSequenceFlow = hub.eventSequenceFlow("frd_sub")
        val subscribedTypingFlow = hub.isPeerTypingFlow("frd_sub")
        val sequenceCollector = launch(start = CoroutineStart.UNDISPATCHED) {
            subscribedSequenceFlow.collect {}
        }
        val typingCollector = launch(start = CoroutineStart.UNDISPATCHED) {
            subscribedTypingFlow.collect {}
        }
        try {
            hub.prepareForStream(userId = "usr_1")

            hub.handleIncoming(
                event = FriendSseEvent(type = "friend_message", friendshipId = "frd_sub"),
                eventId = "evt_1",
                userId = "usr_1",
            )
            hub.handleIncoming(
                event = FriendSseEvent(type = "friend_message", friendshipId = "frd_unobserved"),
                eventId = "evt_2",
                userId = "usr_1",
            )
            hub.handleIncoming(
                event = FriendSseEvent(type = "friend_typing", friendshipId = "frd_unobserved", isTyping = true),
                eventId = "evt_typing_unobserved",
                userId = "usr_1",
            )
            hub.handleIncoming(
                event = FriendSseEvent(type = "friend_message", friendshipId = "frd_sub"),
                eventId = "evt_3",
                userId = "usr_1",
            )
            hub.handleIncoming(
                event = FriendSseEvent(type = "friend_typing", friendshipId = "frd_sub", isTyping = true),
                eventId = "evt_typing_sub",
                userId = "usr_1",
            )
            yield()

            assertEquals(3, hub.eventSequence.value)
            assertEquals(3, hub.eventSequenceFor("frd_sub"))
            assertEquals(0, hub.eventSequenceFor("frd_unobserved"))
            assertTrue(hub.isPeerTyping("frd_sub"))
            assertTrue(subscribedTypingFlow.value)
            assertFalse(hub.isPeerTyping("frd_unobserved"))

            val nonGapBatch = hub.eventsAfterWithGap(sequence = 1, friendshipId = "frd_sub")
            assertFalse(nonGapBatch.gapDetected)
            assertEquals(listOf(3), nonGapBatch.events.map { envelope -> envelope.sequence })

            val extraEvents = FriendRealtimeHub.MAX_BUFFERED_EVENTS + 10
            for (index in 4..(3 + extraEvents)) {
                val targetFriendship = if (index % 2 == 0) "frd_sub" else "frd_other_$index"
                hub.handleIncoming(
                    event = FriendSseEvent(type = "friend_message", friendshipId = targetFriendship),
                    eventId = "evt_$index",
                    userId = "usr_1",
                )
            }
            val totalSequence = 3 + extraEvents
            val oldestBufferedSequence = totalSequence - FriendRealtimeHub.MAX_BUFFERED_EVENTS + 1

            assertEquals(0, hub.eventSequenceFor("frd_other_5"))
            assertEquals(totalSequence, hub.eventSequence.value)

            val initialZeroBatch = hub.eventsAfterWithGap(sequence = 0, friendshipId = "frd_sub")
            assertFalse(initialZeroBatch.gapDetected)

            val exactBoundaryBatch = hub.eventsAfterWithGap(
                sequence = oldestBufferedSequence - 1,
                friendshipId = "frd_sub",
            )
            assertFalse(exactBoundaryBatch.gapDetected)

            val evictedGapBatch = hub.eventsAfterWithGap(
                sequence = oldestBufferedSequence - 2,
                friendshipId = "frd_sub",
            )
            assertTrue(evictedGapBatch.gapDetected)
            assertTrue(evictedGapBatch.events.isNotEmpty())

            val caughtUpBatch = hub.eventsAfterWithGap(
                sequence = totalSequence,
                friendshipId = "frd_sub",
            )
            assertFalse(caughtUpBatch.gapDetected)
            assertTrue(caughtUpBatch.events.isEmpty())

            hub.prepareForStream(userId = "usr_2")
            assertFalse(subscribedTypingFlow.value)
            hub.handleIncoming(
                event = FriendSseEvent(type = "friend_typing", friendshipId = "frd_sub", isTyping = true),
                eventId = "evt_usr2_typing",
                userId = "usr_2",
            )
            assertTrue(subscribedTypingFlow.value)
        } finally {
            sequenceCollector.cancel()
            typingCollector.cancel()
        }
    }

    @Test
    fun testETagCacheConditionalClearProtectsActiveSessionAndPrunesMutationBuckets() = runTest {
        val cache = ETagCache()
        cache.put(
            token = "tok_a",
            key = "http://127.0.0.1/api/friends",
            etag = "\"v1\"",
            rawBytes = "{}".toByteArray(Charsets.UTF_8),
            decoded = "payload-a",
        )
        assertFalse(cache.clear(matchingToken = "tok_b"))
        assertEquals("payload-a", cache.get("tok_a", "http://127.0.0.1/api/friends")?.decoded)
        assertTrue(cache.clear(matchingToken = "tok_a"))
        assertFalse(cache.clear(matchingToken = "tok_a"))
        assertNull(cache.get("tok_a", "http://127.0.0.1/api/friends"))
        assertTrue(cache.clear(matchingToken = null))

        val sessionA = createSession(userId = "usr_a", username = "hs_a", token = "tok_a")
        val sessionB = createSession(userId = "usr_b", username = "hs_b", token = "tok_b")
        val sessionBRequestArrived = CountDownLatch(1)
        val releaseSessionBResponse = CountDownLatch(1)
        val sessionBIfNoneMatchHeaders = CopyOnWriteArrayList<String>()
        val sessionBFriendsCount = AtomicInteger(0)

        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val authHeader = request.getHeader("Authorization")
                return when (request.requestUrl?.encodedPath) {
                    "/api/friends" -> {
                        if (authHeader == "Bearer tok_a") {
                            MockResponse()
                                .setResponseCode(200)
                                .addHeader("ETag", "\"friends-a\"")
                                .setBody("""{"friends":[]}""")
                        } else {
                            val requestIndex = sessionBFriendsCount.incrementAndGet()
                            sessionBIfNoneMatchHeaders.add(request.getHeader("If-None-Match").orEmpty())
                            if (requestIndex == 1) {
                                sessionBRequestArrived.countDown()
                                releaseSessionBResponse.await(3, TimeUnit.SECONDS)
                                MockResponse()
                                    .setResponseCode(200)
                                    .addHeader("ETag", "\"friends-b\"")
                                    .setBody("""{"friends":[]}""")
                            } else if (request.getHeader("If-None-Match") == "\"friends-b\"") {
                                MockResponse()
                                    .setResponseCode(304)
                                    .addHeader("ETag", "\"friends-b\"")
                            } else {
                                MockResponse()
                                    .setResponseCode(200)
                                    .addHeader("ETag", "\"friends-b2\"")
                                    .setBody("""{"friends":[]}""")
                            }
                        }
                    }

                    "/api/friends/frd_bucket_1/messages" -> {
                        MockResponse()
                            .setResponseCode(200)
                            .addHeader("ETag", "\"msgs-a\"")
                            .setBody(
                                """
                                {
                                    "friendship": {
                                        "friendship_id": "frd_bucket_1",
                                        "friend_code": "FR-1111",
                                        "display_name": "Lan Anh",
                                        "status": "accepted",
                                        "created_at": "2026-12-08T00:00:00Z",
                                        "updated_at": "2026-12-08T01:00:00Z"
                                    },
                                    "messages": [],
                                    "has_more": false
                                }
                                """.trimIndent(),
                            )
                    }

                    else -> MockResponse().setResponseCode(404)
                }
            }
        }

        client.listFriends(auth = sessionA)
        client.listFriendMessages(friendshipId = "frd_bucket_1", auth = sessionA)
        assertTrue(client.trackedMutationBucketCount() >= 2)

        val sessionBFirstFetch = async(Dispatchers.IO) {
            client.listFriends(auth = sessionB)
        }
        assertTrue(sessionBRequestArrived.await(3, TimeUnit.SECONDS))
        client.clearETagCache(matchingToken = sessionA.token)
        assertTrue(client.trackedMutationBucketCount() >= 2)
        releaseSessionBResponse.countDown()
        sessionBFirstFetch.await()

        client.listFriends(auth = sessionB)
        assertEquals(listOf("", "\"friends-b\""), sessionBIfNoneMatchHeaders.toList())

        client.clearETagCache(matchingToken = sessionB.token)
        assertEquals(0, client.trackedMutationBucketCount())

        client.listFriends(auth = sessionB)
        assertEquals(listOf("", "\"friends-b\"", ""), sessionBIfNoneMatchHeaders.toList())
    }

    @Test
    fun testSseParsersOnlyAdvanceLastEventIdAfterValidDecodedFrame() = runTest {
        val caseParser = CaseSseParser()
        val initialFrames = caseParser.feed(
            "id: 41\nevent: case_updated\ndata: {\"type\":\"case_updated\",\"case_id\":\"cas_41\"}\n\n"
                .toByteArray(Charsets.UTF_8),
        )
        assertEquals(1, initialFrames.size)
        assertEquals("41", caseParser.lastEventId)

        val truncatedFrames = caseParser.feed(
            "id: 99\nevent: case_message\n".toByteArray(Charsets.UTF_8),
        )
        assertTrue(truncatedFrames.isEmpty())
        assertEquals("41", caseParser.lastEventId)

        val malformedFrames = caseParser.feed(
            "\nid: 100\nevent: case_message\ndata: {invalid-json\n\n".toByteArray(Charsets.UTF_8),
        )
        assertTrue(malformedFrames.isEmpty())
        assertEquals("41", caseParser.lastEventId)

        val friendParser = FriendSseParser()
        val friendOk = friendParser.feed(
            "id: 12\nevent: message_recalled\ndata: {\"type\":\"message_recalled\",\"friendship_id\":\"frd_1\"}\n\n"
                .toByteArray(Charsets.UTF_8),
        )
        assertEquals(1, friendOk.size)
        assertEquals("12", friendParser.lastEventId)
        assertTrue(
            friendParser.feed(
                "id: 13\nevent: message_created\ndata: {broken-json\n\n".toByteArray(Charsets.UTF_8),
            ).isEmpty(),
        )
        assertEquals("12", friendParser.lastEventId)

        val observedLastEventIds = CopyOnWriteArrayList<String>()
        val attemptCount = AtomicInteger(0)
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                observedLastEventIds.add(request.getHeader("Last-Event-ID").orEmpty())
                val attempt = attemptCount.incrementAndGet()
                return if (attempt == 1) {
                    MockResponse()
                        .setResponseCode(200)
                        .addHeader("Content-Type", "text/event-stream")
                        .setBody(
                            "id: 41\nevent: case_updated\ndata: {\"type\":\"case_updated\",\"case_id\":\"cas_41\"}\n\n" +
                                "id: 42\nevent: case_updated\n",
                        )
                } else {
                    MockResponse()
                        .setResponseCode(200)
                        .addHeader("Content-Type", "text/event-stream")
                        .setBody(
                            "id: 42\nevent: case_updated\ndata: {\"type\":\"case_updated\",\"case_id\":\"cas_42\"}\n\n",
                        )
                }
            }
        }

        val updates = client.caseEventStream(auth = createSession())
            .take(5)
            .toList()
        val eventCaseIds = updates.filterIsInstance<CaseStreamUpdate.Event>().map { it.frame.event.caseId }
        assertEquals(listOf("cas_41", "cas_42"), eventCaseIds)
        assertEquals(listOf("", "41"), observedLastEventIds.take(2))
    }

    @Test
    fun testCounselorEventStreamRetriesOnTransientSchoolAssignmentsChanged403() = runTest {
        val attemptCount = AtomicInteger(0)
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val attempt = attemptCount.incrementAndGet()
                return if (attempt == 1) {
                    MockResponse()
                        .setResponseCode(403)
                        .addHeader("Content-Type", "application/json")
                        .setBody("""{"error":"counselor school assignments changed"}""")
                } else {
                    MockResponse()
                        .setResponseCode(200)
                        .addHeader("Content-Type", "text/event-stream")
                        .setBody(
                            "id: 7\nevent: case_updated\ndata: {\"type\":\"case_updated\",\"case_id\":\"cas_7\"}\n\n",
                        )
                }
            }
        }

        val counselorSession = AuthSession(
            userId = "usr_c1",
            username = "tvv01",
            name = "Tư vấn viên",
            role = "counselor",
            token = "tok_c1",
            serverHost = serverBaseUrl,
        )
        val updates = client.counselorEventStream(auth = counselorSession)
            .take(3)
            .toList()
        assertFalse(updates.any { update -> update is CaseStreamUpdate.Unauthorized })
        assertEquals(CaseStreamUpdate.Disconnected, updates[0])
        assertEquals(CaseStreamUpdate.Connected, updates[1])
        val receivedEvent = updates[2] as CaseStreamUpdate.Event
        assertEquals("cas_7", receivedEvent.frame.event.caseId)
        assertTrue(attemptCount.get() >= 2)
    }

    @Test
    fun testApiErrorMapsStaffAdminValidationAnd422Messages() {
        assertTrue(
            ApiError.fromHttpResponse(
                statusCode = 403,
                responseBody = """{"error":"counselor school assignments changed"}""",
            ).isCounselorAssignmentsChanged,
        )
        assertEquals(
            "Không chuyển được sang trạng thái này.",
            ApiError.fromHttpResponse(400, """{"error":"invalid case status transition"}""").message,
        )
        assertEquals(
            "Vui lòng nhập kết quả xử lý trước khi đóng hồ sơ.",
            ApiError.fromHttpResponse(400, """{"error":"resolution note is required to close case"}""").message,
        )
        assertEquals(
            "Tên trường cần từ 1 đến 120 ký tự.",
            ApiError.fromHttpResponse(400, """{"error":"school name is required"}""").message,
        )
        assertEquals(
            "Mã mời tối đa 64 ký tự và không chứa khoảng trắng.",
            ApiError.fromHttpResponse(400, """{"error":"invite code cannot contain whitespace"}""").message,
        )
        assertEquals(
            "Mã mời đã tồn tại. Hãy nhập mã khác hoặc để trống.",
            ApiError.fromHttpResponse(409, """{"error":"invite code already exists"}""").message,
        )
        assertEquals(
            "Không sửa được tài khoản Quản trị viên trên ứng dụng.",
            ApiError.fromHttpResponse(403, """{"error":"cannot modify admin accounts via web"}""").message,
        )
        assertEquals(
            "Chỉ thao tác được trong trường của bạn.",
            ApiError.fromHttpResponse(403, """{"error":"case is outside your school"}""").message,
        )
        assertEquals(
            "Không tìm thấy trường.",
            ApiError.fromHttpResponse(404, """{"error":"school not found"}""").message,
        )
        assertEquals(
            "Thông tin gửi lên chưa hợp lệ. Vui lòng kiểm tra lại.",
            ApiError.fromHttpResponse(422, """{"error":"unprocessable field"}""").message,
        )
        assertTrue(
            ApiError.fromHttpResponse(422, """{"error":"profanity detected"}""").message
                .contains("từ ngữ"),
        )
    }

    @Test
    fun testClearETagCachePreventsInFlightGetPollutionAndTrimMemoryEvicts() = runTest {
        val sessionA = createSession(userId = "usr_inflight_a", token = "token-inflight-a")
        val firstRequestArrived = CountDownLatch(1)
        val releaseFirstResponse = CountDownLatch(1)
        val observedIfNoneMatch = CopyOnWriteArrayList<String>()

        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                observedIfNoneMatch.add(request.getHeader("If-None-Match").orEmpty())
                if (observedIfNoneMatch.size == 1) {
                    firstRequestArrived.countDown()
                    releaseFirstResponse.await(5, TimeUnit.SECONDS)
                }
                return MockResponse()
                    .setResponseCode(200)
                    .addHeader("ETag", "\"etag-inflight-1\"")
                    .setBody("""{"friends":[]}""")
            }
        }

        val inFlightFetch = async(Dispatchers.IO) {
            client.listFriends(auth = sessionA)
        }
        assertTrue(firstRequestArrived.await(3, TimeUnit.SECONDS))
        client.clearETagCache(matchingToken = sessionA.token)
        releaseFirstResponse.countDown()
        inFlightFetch.await()

        client.listFriends(auth = sessionA)
        client.listFriends(auth = sessionA)
        assertEquals(listOf("", "", "\"etag-inflight-1\""), observedIfNoneMatch.toList())

        client.trimMemoryCaches()
        client.listFriends(auth = sessionA)
        assertEquals(listOf("", "", "\"etag-inflight-1\"", ""), observedIfNoneMatch.toList())
    }

    @Test
    fun testUploadCaseAttachmentMultipartFromFileStreamsContent() = runTest {
        val payloadText = "PDF-STREAM-UPLOAD-PAYLOAD-0123456789"
        val tempFile = File.createTempFile("keben-upload-test-", ".pdf")
        try {
            tempFile.writeBytes(payloadText.toByteArray(Charsets.UTF_8))
            server.enqueue(
                MockResponse()
                    .setResponseCode(201)
                    .addHeader("Content-Type", "application/json")
                    .setBody(
                        """
                        {
                            "id": "att_file_1",
                            "case_id": "cas_file_1",
                            "sha256_hash": "deadbeef",
                            "file_path": "/uploads/pack.pdf",
                            "mime_type": "application/pdf",
                            "metadata_note": "Gói PDF",
                            "sensitive_under_18": true,
                            "created_at": "2026-12-08T00:00:00Z"
                        }
                        """.trimIndent(),
                    ),
            )
            val uploaded = client.uploadCaseAttachmentMultipart(
                caseId = "cas_file_1",
                file = tempFile,
                filename = "pack.pdf",
                mimeType = "application/pdf",
                metadataNote = "Gói PDF",
                sha256Hash = "deadbeef",
                sensitiveUnder18 = true,
                auth = createSession(),
            )
            assertEquals("att_file_1", uploaded.id)
            val recorded = server.takeRequest(3, TimeUnit.SECONDS)
            val requestBody = recorded!!.body.readUtf8()
            assertTrue(requestBody.contains(payloadText))
            assertTrue(requestBody.contains("name=\"sensitive_under_18\""))
        } finally {
            tempFile.delete()
        }
    }

    @Test
    fun testConditionalEtagCachingAndInvalidationForProfileCheckinsAndWho5() = runTest {
        val session = createSession()
        val profileJson = """{"id":"usr_etag","username":"hs_etag","name":"Học sinh","role":"student"}"""
        val checkinJson = """
            {"checkins":[{"id":"chk_1","user_id":"usr_etag","mood_level":4,"created_at":"2026-12-20T08:00:00Z"}]}
        """.trimIndent()
        val who5Json = """
            {"assessments":[{"id":"who_1","user_id":"usr_etag","q1":4,"q2":4,"q3":3,"q4":4,"q5":4,"total_score":19,"created_at":"2026-12-20T08:00:00Z"}]}
        """.trimIndent()

        server.enqueue(MockResponse().setResponseCode(200).addHeader("ETag", "\"me-1\"").setBody(profileJson))
        server.enqueue(MockResponse().setResponseCode(304).addHeader("ETag", "\"me-1\""))
        server.enqueue(MockResponse().setResponseCode(200).setBody(profileJson))
        server.enqueue(MockResponse().setResponseCode(200).addHeader("ETag", "\"me-2\"").setBody(profileJson))

        assertEquals("usr_etag", client.profile(auth = session).id)
        assertEquals("usr_etag", client.profile(auth = session).id)
        client.updatePreferences(preferences = UserPreferences(aiNickname = "Mây"), auth = session)
        assertEquals("usr_etag", client.profile(auth = session).id)

        assertNull(server.takeRequest().getHeader("If-None-Match"))
        assertEquals("\"me-1\"", server.takeRequest().getHeader("If-None-Match"))
        assertEquals("PATCH", server.takeRequest().method)
        assertNull(server.takeRequest().getHeader("If-None-Match"))

        server.enqueue(MockResponse().setResponseCode(200).addHeader("ETag", "\"chk-1\"").setBody(checkinJson))
        server.enqueue(MockResponse().setResponseCode(304).addHeader("ETag", "\"chk-1\""))
        server.enqueue(
            MockResponse().setResponseCode(201).setBody(
                """{"checkin":{"id":"chk_2","user_id":"usr_etag","mood_level":5,"created_at":"2026-12-21T08:00:00Z"},"suggest_support":false}""",
            ),
        )
        server.enqueue(MockResponse().setResponseCode(200).addHeader("ETag", "\"chk-2\"").setBody(checkinJson))

        assertEquals(1, client.listMoodCheckins(auth = session).size)
        assertEquals(1, client.listMoodCheckins(auth = session).size)
        client.createMoodCheckin(input = MoodCheckinRequest(moodLevel = 5), auth = session)
        assertEquals(1, client.listMoodCheckins(auth = session).size)

        assertNull(server.takeRequest().getHeader("If-None-Match"))
        assertEquals("\"chk-1\"", server.takeRequest().getHeader("If-None-Match"))
        assertEquals("POST", server.takeRequest().method)
        assertNull(server.takeRequest().getHeader("If-None-Match"))

        server.enqueue(MockResponse().setResponseCode(200).addHeader("ETag", "\"who-1\"").setBody(who5Json))
        server.enqueue(MockResponse().setResponseCode(304).addHeader("ETag", "\"who-1\""))
        server.enqueue(
            MockResponse().setResponseCode(201).setBody(
                """{"assessment":{"id":"who_2","user_id":"usr_etag","q1":5,"q2":5,"q3":5,"q4":5,"q5":5,"total_score":25,"created_at":"2026-12-21T08:00:00Z"},"suggest_counselor":false,"guidance_note":"Ổn"}""",
            ),
        )
        server.enqueue(MockResponse().setResponseCode(200).addHeader("ETag", "\"who-2\"").setBody(who5Json))

        assertEquals(1, client.listWho5(auth = session).size)
        assertEquals(1, client.listWho5(auth = session).size)
        client.createWho5(input = Who5Request(q1 = 5, q2 = 5, q3 = 5, q4 = 5, q5 = 5), auth = session)
        assertEquals(1, client.listWho5(auth = session).size)

        assertNull(server.takeRequest().getHeader("If-None-Match"))
        assertEquals("\"who-1\"", server.takeRequest().getHeader("If-None-Match"))
        assertEquals("POST", server.takeRequest().method)
        assertNull(server.takeRequest().getHeader("If-None-Match"))

        assertTrue(client.trackedMutationBucketCount() >= 3)
        client.trimMemoryCaches()
        assertEquals(0, client.trackedMutationBucketCount())
    }
}
