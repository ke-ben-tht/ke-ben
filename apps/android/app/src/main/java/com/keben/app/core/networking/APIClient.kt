package com.keben.app.core.networking

import androidx.compose.runtime.Stable
import com.keben.app.BuildConfig
import com.keben.app.core.models.AdminManagedUser
import com.keben.app.core.models.AiTurnRequest
import com.keben.app.core.models.AiTurnResponse
import com.keben.app.core.models.AuthResponse
import com.keben.app.core.models.AuthSession
import com.keben.app.core.models.CaseAttachment
import com.keben.app.core.models.CaseDetail
import com.keben.app.core.models.CaseItem
import com.keben.app.core.models.CaseMessage
import com.keben.app.core.models.CounselorCaseFilter
import com.keben.app.core.models.CounselorCasePatch
import com.keben.app.core.models.CreateAdminUserRequest
import com.keben.app.core.models.CreateCaseRequest
import com.keben.app.core.models.CreateInviteCodeRequest
import com.keben.app.core.models.CreateSchoolRequest
import com.keben.app.core.models.CreateSchoolResponse
import com.keben.app.core.models.FriendEntry
import com.keben.app.core.models.FriendLookupResult
import com.keben.app.core.models.FriendMessage
import com.keben.app.core.models.FriendMessageReactionResult
import com.keben.app.core.models.FriendMessagesResponse
import com.keben.app.core.models.FriendsListResponse
import com.keben.app.core.models.InviteCode
import com.keben.app.core.models.KeBenJson
import com.keben.app.core.models.LoginRequest
import com.keben.app.core.models.MoodCheckin
import com.keben.app.core.models.MoodCheckinRequest
import com.keben.app.core.models.MoodCheckinResult
import com.keben.app.core.models.MoodCheckinsResponse
import com.keben.app.core.models.RegisterStudentRequest
import com.keben.app.core.models.ResetUserPasswordRequest
import com.keben.app.core.models.School
import com.keben.app.core.models.SchoolHeatmap
import com.keben.app.core.models.SchoolMoodSummary
import com.keben.app.core.models.SetCounselorSchoolsRequest
import com.keben.app.core.models.SetPasscodeRequest
import com.keben.app.core.models.UpdateSchoolRequest
import com.keben.app.core.models.UpdateUserStatusRequest
import com.keben.app.core.models.UserPreferences
import com.keben.app.core.models.UserProfile
import com.keben.app.core.models.VerifyPasscodeRequest
import com.keben.app.core.models.VerifyPasscodeResponse
import com.keben.app.core.models.Who5AnalysisResult
import com.keben.app.core.models.Who5Assessment
import com.keben.app.core.models.Who5ListResponse
import com.keben.app.core.models.Who5Request
import com.keben.app.core.models.Who5Result
import java.io.ByteArrayInputStream
import java.io.ByteArrayOutputStream
import java.io.File
import java.io.IOException
import java.io.InputStream
import java.util.Locale
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicLong
import kotlin.coroutines.resume
import kotlin.coroutines.resumeWithException
import kotlin.math.pow
import kotlin.random.Random
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.delay
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.flow
import kotlinx.coroutines.flow.flowOn
import kotlinx.coroutines.isActive
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.withContext
import kotlinx.serialization.DeserializationStrategy
import kotlinx.serialization.ExperimentalSerializationApi
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.SerializationException
import kotlinx.serialization.SerializationStrategy
import kotlinx.serialization.builtins.ListSerializer
import kotlinx.serialization.json.decodeFromStream
import kotlinx.serialization.json.encodeToStream
import okhttp3.Call
import okhttp3.Callback
import okhttp3.ConnectionSpec
import okhttp3.CookieJar
import okhttp3.Dispatcher
import okhttp3.Headers
import okhttp3.HttpUrl
import okhttp3.HttpUrl.Companion.toHttpUrlOrNull
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.MediaType.Companion.toMediaTypeOrNull
import okhttp3.MultipartBody
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody
import okhttp3.RequestBody.Companion.asRequestBody
import okhttp3.RequestBody.Companion.toRequestBody
import okhttp3.Response

@Serializable
private data class CaseMessageRequest(
    val body: String,
)

@Serializable
private data class CloseCaseRequest(
    val note: String,
)

@Serializable
private data class ReopenCaseRequest(
    val note: String,
    @SerialName("imminent_danger")
    val imminentDanger: Boolean,
)

@Serializable
private data class DeleteCaseRequest(
    @SerialName("confirm_case_code")
    val confirmCaseCode: String,
)

@Serializable
private data class AttachmentMetadataRequest(
    @SerialName("mime_type")
    val mimeType: String,
    @SerialName("metadata_note")
    val metadataNote: String,
    @SerialName("sha256_hash")
    val sha256Hash: String,
    @SerialName("sensitive_under_18")
    val sensitiveUnder18: Boolean,
)

@Serializable
private data class FriendRequestBody(
    @SerialName("friend_code")
    val friendCode: String,
)

@Serializable
private data class FriendMessageRequest(
    val body: String,
    @SerialName("reply_to_message_id")
    val replyToMessageId: String? = null,
)

@Serializable
private data class FriendReactionRequest(
    val emoji: String,
)

@Serializable
private data class FriendTypingRequest(
    @SerialName("is_typing")
    val isTyping: Boolean,
)

private class ExposedByteArrayOutputStream(
    initialCapacity: Int = 256,
) : ByteArrayOutputStream(initialCapacity) {
    fun rawBuffer(): ByteArray = buf

    fun rawCount(): Int = count
}

private enum class ClientKind {
    DEFAULT,
    AI,
    MULTIPART,
    TYPING,
}

private class RawHttpResponse(
    val statusCode: Int,
    val bodyBytes: ByteArray,
    val etag: String?,
    val retryAfter: String?,
) {
    fun bodyText(): String = String(bodyBytes, Charsets.UTF_8)
}

private sealed class SseAttemptOutcome {
    data object Terminated : SseAttemptOutcome()

    data class RetryAfter(
        val waitMillis: Long,
    ) : SseAttemptOutcome()

    data object RetryWithBackoff : SseAttemptOutcome()
}

@Stable
class APIClient(
    private val baseClient: OkHttpClient? = null,
    private val allowDebugEmulatorHost: Boolean = BuildConfig.DEBUG,
    private val maxResponseBodyBytes: Int = defaultMaxResponseBodyBytes,
) {
    private val defaultClient: OkHttpClient by lazy(LazyThreadSafetyMode.PUBLICATION) {
        val connectionSpecs = if (allowDebugEmulatorHost) {
            listOf(ConnectionSpec.MODERN_TLS, ConnectionSpec.CLEARTEXT)
        } else {
            listOf(ConnectionSpec.MODERN_TLS)
        }
        val builder = (baseClient?.newBuilder() ?: OkHttpClient.Builder())
            .cookieJar(CookieJar.NO_COOKIES)
            .followRedirects(false)
            .followSslRedirects(false)
            .cache(null)
            .connectionSpecs(connectionSpecs)
            .connectTimeout(defaultTimeoutSeconds, TimeUnit.SECONDS)
            .readTimeout(defaultTimeoutSeconds, TimeUnit.SECONDS)
            .writeTimeout(defaultTimeoutSeconds, TimeUnit.SECONDS)
            .callTimeout(resourceTimeoutSeconds, TimeUnit.SECONDS)
        if (baseClient == null) {
            builder.dispatcher(
                Dispatcher().apply {
                    maxRequestsPerHost = defaultMaxRequestsPerHost
                },
            )
        }
        builder.build().also { builtClient ->
            if (builtClient.dispatcher.maxRequestsPerHost < defaultMaxRequestsPerHost) {
                builtClient.dispatcher.maxRequestsPerHost = defaultMaxRequestsPerHost
            }
        }
    }

    private val aiClient: OkHttpClient by lazy(LazyThreadSafetyMode.PUBLICATION) {
        defaultClient.newBuilder()
            .connectTimeout(aiTimeoutSeconds, TimeUnit.SECONDS)
            .readTimeout(aiTimeoutSeconds, TimeUnit.SECONDS)
            .writeTimeout(aiTimeoutSeconds, TimeUnit.SECONDS)
            .build()
    }

    private val multipartClient: OkHttpClient by lazy(LazyThreadSafetyMode.PUBLICATION) {
        defaultClient.newBuilder()
            .connectTimeout(multipartTimeoutSeconds, TimeUnit.SECONDS)
            .readTimeout(multipartTimeoutSeconds, TimeUnit.SECONDS)
            .writeTimeout(multipartTimeoutSeconds, TimeUnit.SECONDS)
            .build()
    }

    private val typingClient: OkHttpClient by lazy(LazyThreadSafetyMode.PUBLICATION) {
        defaultClient.newBuilder()
            .connectTimeout(typingTimeoutSeconds, TimeUnit.SECONDS)
            .readTimeout(typingTimeoutSeconds, TimeUnit.SECONDS)
            .writeTimeout(typingTimeoutSeconds, TimeUnit.SECONDS)
            .callTimeout(typingTimeoutSeconds, TimeUnit.SECONDS)
            .build()
    }

    private val sseClient: OkHttpClient by lazy(LazyThreadSafetyMode.PUBLICATION) {
        defaultClient.newBuilder()
            .connectTimeout(sseConnectTimeoutSeconds, TimeUnit.SECONDS)
            .readTimeout(sseReadTimeoutSeconds, TimeUnit.SECONDS)
            .writeTimeout(defaultTimeoutSeconds, TimeUnit.SECONDS)
            .callTimeout(0L, TimeUnit.SECONDS)
            .build()
    }

    private val etagCache = ETagCache()
    private val inFlightGetCoordinator = InFlightGetCoordinator()
    private val cacheControlLock = Any()
    private val globalClearEpoch = AtomicLong(0L)
    private val tokenClearEpochs = LinkedHashMap<String, Long>(16, 0.75f, true)
    private val bucketMutationEpochs = ConcurrentHashMap<String, AtomicLong>()
    private val validatedHostCacheLock = Any()
    private val validatedHostCache = LinkedHashMap<String, HttpUrl>(16, 0.75f, true)

    suspend fun clearETagCache(matchingToken: String? = null) {
        synchronized(cacheControlLock) {
            if (matchingToken == null) {
                globalClearEpoch.incrementAndGet()
                tokenClearEpochs.clear()
                bucketMutationEpochs.clear()
                etagCache.clear(matchingToken = null)
                inFlightGetCoordinator.clear()
                return
            }
            val nextTokenEpoch = (tokenClearEpochs[matchingToken] ?: 0L) + 1L
            tokenClearEpochs[matchingToken] = nextTokenEpoch
            while (tokenClearEpochs.size > maxTrackedTokenClearEpochs) {
                val eldest = tokenClearEpochs.entries.iterator()
                if (!eldest.hasNext()) {
                    break
                }
                eldest.next()
                eldest.remove()
            }
            inFlightGetCoordinator.clearForAuthKey("Bearer $matchingToken")
            val cleared = etagCache.clear(matchingToken = matchingToken)
            if (cleared) {
                bucketMutationEpochs.clear()
            }
        }
    }

    fun trimMemoryCaches() {
        synchronized(cacheControlLock) {
            globalClearEpoch.incrementAndGet()
            bucketMutationEpochs.clear()
            etagCache.clear(matchingToken = null)
        }
        synchronized(validatedHostCacheLock) {
            validatedHostCache.clear()
        }
    }

    internal fun trackedMutationBucketCount(): Int = bucketMutationEpochs.size

    suspend fun clearCaches(matchingToken: String? = null) {
        clearETagCache(matchingToken = matchingToken)
    }

    fun validatedPathId(id: String): String = Companion.validatedPathId(id)

    fun validatedHostUrl(
        host: String,
        path: String = "",
        query: Map<String, String> = emptyMap(),
    ): HttpUrl {
        if (path.contains('?') || path.contains('#') || containsControlCharacter(path)) {
            throw ApiError.BadUrl
        }
        val normalizedPath = path.trimStart('/')
        val segments = if (normalizedPath.isEmpty()) {
            emptyList()
        } else {
            normalizedPath.split('/').also { parts ->
                for (segment in parts) {
                    if (segment.isEmpty() || segment == "." || segment == "..") {
                        throw ApiError.BadUrl
                    }
                }
            }
        }
        return validatedHostUrl(
            host = host,
            pathSegments = segments,
            query = query.entries.map { entry -> entry.key to entry.value },
        )
    }

    fun validatedHostUrl(
        host: String,
        pathSegments: List<String>,
        query: List<Pair<String, String>> = emptyList(),
    ): HttpUrl {
        val baseUrl = resolveValidatedBaseUrl(host)
        if (pathSegments.isEmpty() && query.isEmpty()) {
            return baseUrl
        }
        val builder = baseUrl.newBuilder()
        for (segment in pathSegments) {
            builder.addPathSegment(segment)
        }
        for ((name, value) in query) {
            builder.addQueryParameter(name, value)
        }
        return builder.build()
    }

    private fun resolveValidatedBaseUrl(host: String): HttpUrl {
        synchronized(validatedHostCacheLock) {
            validatedHostCache[host]?.let { cachedUrl ->
                return cachedUrl
            }
        }
        val trimmedHost = host.trim()
        if (trimmedHost.isEmpty() || containsControlCharacter(trimmedHost)) {
            throw ApiError.BadUrl
        }
        val baseUrl = trimmedHost.toHttpUrlOrNull() ?: throw ApiError.BadUrl
        if (
            baseUrl.host.isEmpty() ||
            baseUrl.username.isNotEmpty() ||
            baseUrl.password.isNotEmpty() ||
            baseUrl.query != null ||
            baseUrl.fragment != null
        ) {
            throw ApiError.BadUrl
        }
        val isAllowedScheme = when (baseUrl.scheme) {
            "https" -> true
            "http" -> allowDebugEmulatorHost && isAllowedLoopbackHost(baseUrl.host)
            else -> false
        }
        if (!isAllowedScheme) {
            throw ApiError.BadUrl
        }
        synchronized(validatedHostCacheLock) {
            if (
                validatedHostCache.size >= maxValidatedHostCacheEntries &&
                !validatedHostCache.containsKey(host)
            ) {
                val iterator = validatedHostCache.entries.iterator()
                if (iterator.hasNext()) {
                    iterator.next()
                    iterator.remove()
                }
            }
            validatedHostCache[host] = baseUrl
        }
        return baseUrl
    }

    private fun clientFor(kind: ClientKind): OkHttpClient = when (kind) {
        ClientKind.DEFAULT -> defaultClient
        ClientKind.AI -> aiClient
        ClientKind.MULTIPART -> multipartClient
        ClientKind.TYPING -> typingClient
    }

    suspend fun login(
        username: String,
        password: String,
        host: String = defaultHost,
    ): AuthResponse {
        val request = buildJsonRequest(
            host = host,
            pathSegments = listOf("api", "auth", "login"),
            method = "POST",
            body = LoginRequest(username = username, password = password),
            serializer = LoginRequest.serializer(),
        )
        return try {
            executeJson(ClientKind.DEFAULT, request, AuthResponse.serializer())
        } catch (error: ApiError.Server) {
            if (error.statusCode != 503) {
                throw error
            }
            delay(Random.nextLong(loginRetryMinMillis, loginRetryMaxMillis + 1L))
            executeJson(ClientKind.DEFAULT, request, AuthResponse.serializer())
        }
    }

    suspend fun registerStudent(
        inviteCode: String,
        username: String,
        password: String,
        name: String = "",
        host: String = defaultHost,
    ): AuthResponse {
        val payload = RegisterStudentRequest(
            inviteCode = inviteCode,
            username = username,
            password = password,
            name = name,
        )
        val request = buildJsonRequest(
            host = host,
            pathSegments = listOf("api", "auth", "register-student"),
            method = "POST",
            body = payload,
            serializer = RegisterStudentRequest.serializer(),
        )
        return executeJson(ClientKind.DEFAULT, request, AuthResponse.serializer())
    }

    suspend fun logout(auth: AuthSession) {
        clearCaches(matchingToken = auth.token)
        val request = buildRequest(
            host = auth.serverHost,
            pathSegments = listOf("api", "auth", "logout"),
            method = "POST",
            body = emptyPostBody,
            auth = auth,
        )
        sendChecked(ClientKind.DEFAULT, request)
    }

    suspend fun profile(auth: AuthSession): UserProfile {
        val request = buildRequest(
            host = auth.serverHost,
            pathSegments = listOf("api", "me"),
            auth = auth,
        )
        return executeConditionalJson(
            request = request,
            auth = auth,
            cacheBucket = profileCacheBucket,
            deserializer = UserProfile.serializer(),
            cachedVerifier = { cached -> cached as? UserProfile },
        )
    }

    suspend fun updatePreferences(
        preferences: UserPreferences,
        auth: AuthSession,
    ): UserProfile {
        val request = buildJsonRequest(
            host = auth.serverHost,
            pathSegments = listOf("api", "me", "preferences"),
            method = "PATCH",
            body = preferences,
            serializer = UserPreferences.serializer(),
            auth = auth,
        )
        val updatedProfile = executeJson(ClientKind.DEFAULT, request, UserProfile.serializer())
        invalidateCachedPath(
            path = apiPathFrom(request.url.encodedPath, "/api/me"),
            cacheBucket = profileCacheBucket,
        )
        return updatedProfile
    }

    suspend fun setPasscode(
        currentPasscode: String? = null,
        newPasscode: String,
        auth: AuthSession,
    ): UserProfile {
        val payload = SetPasscodeRequest(
            currentPasscode = currentPasscode,
            newPasscode = newPasscode,
        )
        val request = buildJsonRequest(
            host = auth.serverHost,
            pathSegments = listOf("api", "me", "passcode"),
            method = "PUT",
            body = payload,
            serializer = SetPasscodeRequest.serializer(),
            auth = auth,
        )
        val updatedProfile = executeJson(ClientKind.DEFAULT, request, UserProfile.serializer())
        invalidateCachedPath(
            path = apiPathFrom(request.url.encodedPath, "/api/me"),
            cacheBucket = profileCacheBucket,
        )
        return updatedProfile
    }

    suspend fun verifyPasscode(
        passcode: String,
        auth: AuthSession,
    ): Boolean {
        val payload = VerifyPasscodeRequest(passcode = passcode)
        val request = buildJsonRequest(
            host = auth.serverHost,
            pathSegments = listOf("api", "me", "passcode", "verify"),
            method = "POST",
            body = payload,
            serializer = VerifyPasscodeRequest.serializer(),
            auth = auth,
        )
        val result = executeJson(ClientKind.DEFAULT, request, VerifyPasscodeResponse.serializer())
        return result.valid
    }

    suspend fun createCase(
        input: CreateCaseRequest,
        auth: AuthSession,
    ): CaseItem {
        val request = buildJsonRequest(
            host = auth.serverHost,
            pathSegments = listOf("api", "cases"),
            method = "POST",
            body = input,
            serializer = CreateCaseRequest.serializer(),
            auth = auth,
        )
        val created = executeJson(ClientKind.DEFAULT, request, CaseItem.serializer())
        invalidateCachedPath(request.url.encodedPath, casesCacheBucket)
        return created
    }

    suspend fun listCases(auth: AuthSession): List<CaseItem> {
        val request = buildRequest(
            host = auth.serverHost,
            pathSegments = listOf("api", "cases"),
            auth = auth,
        )
        return executeConditionalJson(
            request = request,
            auth = auth,
            cacheBucket = casesCacheBucket,
            deserializer = caseListSerializer,
            cachedVerifier = ::verifyCachedCaseList,
        )
    }

    suspend fun caseDetail(
        id: String,
        auth: AuthSession,
    ): CaseDetail {
        val safeId = validatedPathId(id)
        val request = buildRequest(
            host = auth.serverHost,
            pathSegments = listOf("api", "cases", safeId),
            auth = auth,
        )
        return executeConditionalJson(
            request = request,
            auth = auth,
            cacheBucket = casesCacheBucket,
            deserializer = CaseDetail.serializer(),
            cachedVerifier = { candidate -> candidate as? CaseDetail },
        )
    }

    suspend fun closeCase(
        id: String,
        note: String = "",
        auth: AuthSession,
    ): CaseItem {
        val safeId = validatedPathId(id)
        val request = buildJsonRequest(
            host = auth.serverHost,
            pathSegments = listOf("api", "cases", safeId, "close"),
            method = "POST",
            body = CloseCaseRequest(note = note),
            serializer = CloseCaseRequest.serializer(),
            auth = auth,
        )
        val closed = executeJson(ClientKind.DEFAULT, request, CaseItem.serializer())
        val caseDetailPath = request.url.encodedPath.removeSuffix("/close")
        invalidateCaseCaches(
            casesListPath = caseDetailPath.substringBeforeLast('/'),
            caseDetailPath = caseDetailPath,
        )
        return closed
    }

    suspend fun reopenCase(
        id: String,
        note: String = "",
        imminentDanger: Boolean = false,
        auth: AuthSession,
    ): CaseDetail {
        val safeId = validatedPathId(id)
        val request = buildJsonRequest(
            host = auth.serverHost,
            pathSegments = listOf("api", "cases", safeId, "reopen"),
            method = "POST",
            body = ReopenCaseRequest(note = note, imminentDanger = imminentDanger),
            serializer = ReopenCaseRequest.serializer(),
            auth = auth,
        )
        val reopened = executeJson(ClientKind.DEFAULT, request, CaseDetail.serializer())
        val caseDetailPath = request.url.encodedPath.removeSuffix("/reopen")
        invalidateCaseCaches(
            casesListPath = caseDetailPath.substringBeforeLast('/'),
            caseDetailPath = caseDetailPath,
        )
        return reopened
    }

    suspend fun deleteCase(
        id: String,
        confirmCaseCode: String,
        auth: AuthSession,
    ) {
        val safeId = validatedPathId(id)
        val trimmedCode = confirmCaseCode.trim()
        val request = buildJsonRequest(
            host = auth.serverHost,
            pathSegments = listOf("api", "cases", safeId),
            method = "DELETE",
            body = DeleteCaseRequest(confirmCaseCode = trimmedCode),
            serializer = DeleteCaseRequest.serializer(),
            auth = auth,
        )
        sendChecked(ClientKind.DEFAULT, request)
        val caseDetailPath = request.url.encodedPath
        invalidateCaseCaches(
            casesListPath = caseDetailPath.substringBeforeLast('/'),
            caseDetailPath = caseDetailPath,
        )
    }

    suspend fun sendCaseMessage(
        caseId: String,
        body: String,
        auth: AuthSession,
    ): CaseMessage {
        val safeId = validatedPathId(caseId)
        val request = buildJsonRequest(
            host = auth.serverHost,
            pathSegments = listOf("api", "cases", safeId, "messages"),
            method = "POST",
            body = CaseMessageRequest(body = body),
            serializer = CaseMessageRequest.serializer(),
            auth = auth,
        )
        val sent = executeJson(ClientKind.DEFAULT, request, CaseMessage.serializer())
        val caseDetailPath = request.url.encodedPath.removeSuffix("/messages")
        invalidateCaseCaches(
            casesListPath = caseDetailPath.substringBeforeLast('/'),
            caseDetailPath = caseDetailPath,
        )
        return sent
    }

    suspend fun uploadCaseAttachmentMetadata(
        caseId: String,
        mimeType: String,
        metadataNote: String,
        sha256Hash: String,
        sensitiveUnder18: Boolean,
        auth: AuthSession,
    ): CaseAttachment {
        val safeId = validatedPathId(caseId)
        val payload = AttachmentMetadataRequest(
            mimeType = mimeType,
            metadataNote = metadataNote,
            sha256Hash = sha256Hash,
            sensitiveUnder18 = sensitiveUnder18,
        )
        val request = buildJsonRequest(
            host = auth.serverHost,
            pathSegments = listOf("api", "cases", safeId, "attachments"),
            method = "POST",
            body = payload,
            serializer = AttachmentMetadataRequest.serializer(),
            auth = auth,
        )
        val uploaded = executeJson(ClientKind.DEFAULT, request, CaseAttachment.serializer())
        val caseDetailPath = request.url.encodedPath.removeSuffix("/attachments")
        invalidateCaseCaches(
            casesListPath = caseDetailPath.substringBeforeLast('/'),
            caseDetailPath = caseDetailPath,
        )
        return uploaded
    }

    suspend fun uploadCaseAttachmentMultipart(
        caseId: String,
        fileData: ByteArray,
        filename: String,
        mimeType: String,
        metadataNote: String,
        sha256Hash: String,
        sensitiveUnder18: Boolean,
        auth: AuthSession,
    ): CaseAttachment {
        val safeId = validatedPathId(caseId)
        currentCoroutineContext().ensureActive()
        val multipartBody = buildMultipartAttachmentBody(
            fileData = fileData,
            filename = filename,
            mimeType = mimeType,
            metadataNote = metadataNote,
            sha256Hash = sha256Hash,
            sensitiveUnder18 = sensitiveUnder18,
        )
        val request = buildRequest(
            host = auth.serverHost,
            pathSegments = listOf("api", "cases", safeId, "attachments"),
            method = "POST",
            body = multipartBody,
            auth = auth,
        )
        val uploaded = executeJson(ClientKind.MULTIPART, request, CaseAttachment.serializer())
        val caseDetailPath = request.url.encodedPath.removeSuffix("/attachments")
        invalidateCaseCaches(
            casesListPath = caseDetailPath.substringBeforeLast('/'),
            caseDetailPath = caseDetailPath,
        )
        return uploaded
    }

    suspend fun uploadCaseAttachmentMultipart(
        caseId: String,
        file: File,
        filename: String,
        mimeType: String,
        metadataNote: String,
        sha256Hash: String,
        sensitiveUnder18: Boolean,
        auth: AuthSession,
    ): CaseAttachment {
        val safeId = validatedPathId(caseId)
        currentCoroutineContext().ensureActive()
        val multipartBody = buildMultipartAttachmentFileBody(
            file = file,
            filename = filename,
            mimeType = mimeType,
            metadataNote = metadataNote,
            sha256Hash = sha256Hash,
            sensitiveUnder18 = sensitiveUnder18,
        )
        val request = buildRequest(
            host = auth.serverHost,
            pathSegments = listOf("api", "cases", safeId, "attachments"),
            method = "POST",
            body = multipartBody,
            auth = auth,
        )
        val uploaded = executeJson(ClientKind.MULTIPART, request, CaseAttachment.serializer())
        val caseDetailPath = request.url.encodedPath.removeSuffix("/attachments")
        invalidateCaseCaches(
            casesListPath = caseDetailPath.substringBeforeLast('/'),
            caseDetailPath = caseDetailPath,
        )
        return uploaded
    }

    fun caseEventStream(
        auth: AuthSession,
        lastEventId: String? = null,
    ): Flow<CaseStreamUpdate> = runCaseEventStream(
        auth = auth,
        pathSegments = listOf("api", "cases", "events"),
        lastEventId = lastEventId,
    )

    suspend fun listAdminSchools(auth: AuthSession): List<School> {
        val request = buildRequest(
            host = auth.serverHost,
            pathSegments = listOf("api", "admin", "schools"),
            auth = auth,
        )
        return executeConditionalJson(
            request = request,
            auth = auth,
            cacheBucket = adminSchoolsCacheBucket,
            deserializer = schoolListSerializer,
            cachedVerifier = ::verifyCachedSchoolList,
        )
    }

    suspend fun createAdminSchool(
        auth: AuthSession,
        request: CreateSchoolRequest,
    ): CreateSchoolResponse {
        val httpRequest = buildJsonRequest(
            host = auth.serverHost,
            pathSegments = listOf("api", "admin", "schools"),
            method = "POST",
            body = request,
            serializer = CreateSchoolRequest.serializer(),
            auth = auth,
        )
        val created = executeJson(ClientKind.DEFAULT, httpRequest, CreateSchoolResponse.serializer())
        val basePath = httpRequest.url.encodedPath
        invalidateCachedPath(apiPathFrom(basePath, "/api/admin/schools"), adminSchoolsCacheBucket)
        invalidateCachedPath(apiPathFrom(basePath, "/api/admin/invites"), adminInvitesCacheBucket)
        invalidateCachedPath(apiPathFrom(basePath, "/api/counselor/schools"), counselorSchoolsCacheBucket)
        return created
    }

    suspend fun updateAdminSchool(
        auth: AuthSession,
        schoolId: String,
        request: UpdateSchoolRequest,
    ): School {
        val safeId = validatedPathId(schoolId)
        val httpRequest = buildJsonRequest(
            host = auth.serverHost,
            pathSegments = listOf("api", "admin", "schools", safeId),
            method = "PATCH",
            body = request,
            serializer = UpdateSchoolRequest.serializer(),
            auth = auth,
        )
        val updated = executeJson(ClientKind.DEFAULT, httpRequest, School.serializer())
        val basePath = httpRequest.url.encodedPath
        invalidateCachedPath(apiPathFrom(basePath, "/api/admin/schools"), adminSchoolsCacheBucket)
        invalidateCachedPath(apiPathFrom(basePath, "/api/counselor/schools"), counselorSchoolsCacheBucket)
        return updated
    }

    suspend fun listAdminInvites(
        auth: AuthSession,
        schoolId: String? = null,
    ): List<InviteCode> {
        val queryItems = ArrayList<Pair<String, String>>(1)
        val trimmedSchoolId = schoolId?.trim().orEmpty()
        if (trimmedSchoolId.isNotEmpty()) {
            queryItems.add("school_id" to trimmedSchoolId)
        }
        val request = buildRequest(
            host = auth.serverHost,
            pathSegments = listOf("api", "admin", "invites"),
            query = queryItems,
            auth = auth,
        )
        return executeConditionalJson(
            request = request,
            auth = auth,
            cacheBucket = adminInvitesCacheBucket,
            deserializer = inviteCodeListSerializer,
            cachedVerifier = ::verifyCachedInviteCodeList,
        )
    }

    suspend fun createAdminSchoolInvite(
        auth: AuthSession,
        schoolId: String,
        request: CreateInviteCodeRequest,
    ): InviteCode {
        val safeId = validatedPathId(schoolId)
        val httpRequest = buildJsonRequest(
            host = auth.serverHost,
            pathSegments = listOf("api", "admin", "schools", safeId, "invites"),
            method = "POST",
            body = request,
            serializer = CreateInviteCodeRequest.serializer(),
            auth = auth,
        )
        val created = executeJson(ClientKind.DEFAULT, httpRequest, InviteCode.serializer())
        invalidateCachedPath(
            path = apiPathFrom(httpRequest.url.encodedPath, "/api/admin/invites"),
            cacheBucket = adminInvitesCacheBucket,
        )
        return created
    }

    suspend fun listAdminUsers(
        auth: AuthSession,
        role: String? = null,
        schoolId: String? = null,
    ): List<AdminManagedUser> {
        val queryItems = ArrayList<Pair<String, String>>(2)
        val trimmedRole = role?.trim().orEmpty()
        if (trimmedRole.isNotEmpty()) {
            queryItems.add("role" to trimmedRole)
        }
        val trimmedSchoolId = schoolId?.trim().orEmpty()
        if (trimmedSchoolId.isNotEmpty()) {
            queryItems.add("school_id" to trimmedSchoolId)
        }
        val request = buildRequest(
            host = auth.serverHost,
            pathSegments = listOf("api", "admin", "users"),
            query = queryItems,
            auth = auth,
        )
        return executeConditionalJson(
            request = request,
            auth = auth,
            cacheBucket = adminUsersCacheBucket,
            deserializer = adminManagedUserListSerializer,
            cachedVerifier = ::verifyCachedAdminManagedUserList,
        )
    }

    suspend fun createAdminUser(
        auth: AuthSession,
        request: CreateAdminUserRequest,
    ): AdminManagedUser {
        val httpRequest = buildJsonRequest(
            host = auth.serverHost,
            pathSegments = listOf("api", "admin", "users"),
            method = "POST",
            body = request,
            serializer = CreateAdminUserRequest.serializer(),
            auth = auth,
        )
        val created = executeJson(ClientKind.DEFAULT, httpRequest, AdminManagedUser.serializer())
        invalidateCachedPath(
            path = apiPathFrom(httpRequest.url.encodedPath, "/api/admin/users"),
            cacheBucket = adminUsersCacheBucket,
        )
        return created
    }

    suspend fun updateAdminUserStatus(
        auth: AuthSession,
        userId: String,
        status: String,
    ): AdminManagedUser {
        val safeId = validatedPathId(userId)
        val httpRequest = buildJsonRequest(
            host = auth.serverHost,
            pathSegments = listOf("api", "admin", "users", safeId, "status"),
            method = "PATCH",
            body = UpdateUserStatusRequest(status = status),
            serializer = UpdateUserStatusRequest.serializer(),
            auth = auth,
        )
        val updated = executeJson(ClientKind.DEFAULT, httpRequest, AdminManagedUser.serializer())
        invalidateCachedPath(
            path = apiPathFrom(httpRequest.url.encodedPath, "/api/admin/users"),
            cacheBucket = adminUsersCacheBucket,
        )
        return updated
    }

    suspend fun resetAdminUserPassword(
        auth: AuthSession,
        userId: String,
        password: String,
    ): AdminManagedUser {
        val safeId = validatedPathId(userId)
        val httpRequest = buildJsonRequest(
            host = auth.serverHost,
            pathSegments = listOf("api", "admin", "users", safeId, "reset-password"),
            method = "POST",
            body = ResetUserPasswordRequest(password = password),
            serializer = ResetUserPasswordRequest.serializer(),
            auth = auth,
        )
        val updated = executeJson(ClientKind.DEFAULT, httpRequest, AdminManagedUser.serializer())
        invalidateCachedPath(
            path = apiPathFrom(httpRequest.url.encodedPath, "/api/admin/users"),
            cacheBucket = adminUsersCacheBucket,
        )
        return updated
    }

    suspend fun setAdminCounselorSchools(
        auth: AuthSession,
        userId: String,
        schoolIds: List<String>,
    ): AdminManagedUser {
        val safeId = validatedPathId(userId)
        val httpRequest = buildJsonRequest(
            host = auth.serverHost,
            pathSegments = listOf("api", "admin", "users", safeId, "schools"),
            method = "PUT",
            body = SetCounselorSchoolsRequest(schoolIds = schoolIds),
            serializer = SetCounselorSchoolsRequest.serializer(),
            auth = auth,
        )
        val updated = executeJson(ClientKind.DEFAULT, httpRequest, AdminManagedUser.serializer())
        val basePath = httpRequest.url.encodedPath
        invalidateCachedPath(apiPathFrom(basePath, "/api/admin/users"), adminUsersCacheBucket)
        invalidateCachedPath(apiPathFrom(basePath, "/api/counselor/schools"), counselorSchoolsCacheBucket)
        invalidateCachedPrefix(apiPathFrom(basePath, "/api/counselor/cases"), counselorCasesCacheBucket)
        return updated
    }

    suspend fun listCounselorSchools(auth: AuthSession): List<School> {
        val request = buildRequest(
            host = auth.serverHost,
            pathSegments = listOf("api", "counselor", "schools"),
            auth = auth,
        )
        return executeConditionalJson(
            request = request,
            auth = auth,
            cacheBucket = counselorSchoolsCacheBucket,
            deserializer = schoolListSerializer,
            cachedVerifier = ::verifyCachedSchoolList,
        )
    }

    suspend fun listCounselorCases(
        auth: AuthSession,
        filter: CounselorCaseFilter = CounselorCaseFilter(),
    ): List<CaseItem> {
        val queryItems = ArrayList<Pair<String, String>>(6)
        val trimmedSchoolId = filter.schoolId?.trim().orEmpty()
        if (trimmedSchoolId.isNotEmpty()) {
            queryItems.add("school_id" to trimmedSchoolId)
        }
        if (filter.lane != null) {
            queryItems.add("lane" to filter.lane.rawValue)
        }
        if (filter.status != null) {
            queryItems.add("status" to filter.status.rawValue)
        }
        if (filter.limit != null && filter.limit > 0) {
            queryItems.add("limit" to filter.limit.toString())
        }
        if (filter.offset != null && filter.offset > 0) {
            queryItems.add("offset" to filter.offset.toString())
        }
        val trimmedAfterId = filter.afterId?.trim().orEmpty()
        if (trimmedAfterId.isNotEmpty()) {
            queryItems.add("after_id" to trimmedAfterId)
        }
        val request = buildRequest(
            host = auth.serverHost,
            pathSegments = listOf("api", "counselor", "cases"),
            query = queryItems,
            auth = auth,
        )
        if (trimmedAfterId.isNotEmpty()) {
            return executeJson(ClientKind.DEFAULT, request, caseListSerializer)
        }
        return executeConditionalJson(
            request = request,
            auth = auth,
            cacheBucket = counselorCasesCacheBucket,
            deserializer = caseListSerializer,
            cachedVerifier = ::verifyCachedCaseList,
        )
    }

    suspend fun getCounselorCase(
        auth: AuthSession,
        caseId: String,
        skipCache: Boolean = false,
    ): CaseDetail {
        val safeId = validatedPathId(caseId)
        val request = buildRequest(
            host = auth.serverHost,
            pathSegments = listOf("api", "counselor", "cases", safeId),
            auth = auth,
        )
        return executeConditionalJson(
            request = request,
            auth = auth,
            cacheBucket = counselorCasesCacheBucket,
            deserializer = CaseDetail.serializer(),
            cachedVerifier = { candidate -> candidate as? CaseDetail },
            skipCache = skipCache,
        )
    }

    suspend fun patchCounselorCase(
        auth: AuthSession,
        caseId: String,
        patch: CounselorCasePatch,
    ): CaseItem {
        val safeId = validatedPathId(caseId)
        val request = buildJsonRequest(
            host = auth.serverHost,
            pathSegments = listOf("api", "counselor", "cases", safeId),
            method = "PATCH",
            body = patch.shaped(),
            serializer = CounselorCasePatch.serializer(),
            auth = auth,
        )
        val updated = executeJson(ClientKind.DEFAULT, request, CaseItem.serializer())
        invalidateStaffCaseCaches(
            encodedPath = request.url.encodedPath,
            safeCaseId = safeId,
            includeHeatmap = true,
        )
        return updated
    }

    suspend fun sendCounselorMessage(
        auth: AuthSession,
        caseId: String,
        body: String,
    ): CaseMessage {
        val safeId = validatedPathId(caseId)
        val request = buildJsonRequest(
            host = auth.serverHost,
            pathSegments = listOf("api", "counselor", "cases", safeId, "messages"),
            method = "POST",
            body = CaseMessageRequest(body = body),
            serializer = CaseMessageRequest.serializer(),
            auth = auth,
        )
        val sent = executeJson(ClientKind.DEFAULT, request, CaseMessage.serializer())
        invalidateStaffCaseCaches(
            encodedPath = request.url.encodedPath,
            safeCaseId = safeId,
            includeHeatmap = false,
        )
        return sent
    }

    suspend fun listSchoolCases(
        auth: AuthSession,
        schoolId: String? = null,
    ): List<CaseItem> {
        val queryItems = ArrayList<Pair<String, String>>(1)
        val trimmedSchoolId = schoolId?.trim().orEmpty()
        if (trimmedSchoolId.isNotEmpty()) {
            queryItems.add("school_id" to trimmedSchoolId)
        }
        val request = buildRequest(
            host = auth.serverHost,
            pathSegments = listOf("api", "school", "cases"),
            query = queryItems,
            auth = auth,
        )
        return executeConditionalJson(
            request = request,
            auth = auth,
            cacheBucket = schoolCasesCacheBucket,
            deserializer = caseListSerializer,
            cachedVerifier = ::verifyCachedCaseList,
        )
    }

    suspend fun getSchoolCase(
        auth: AuthSession,
        caseId: String,
        skipCache: Boolean = false,
    ): CaseDetail {
        val safeId = validatedPathId(caseId)
        val request = buildRequest(
            host = auth.serverHost,
            pathSegments = listOf("api", "school", "cases", safeId),
            auth = auth,
        )
        return executeConditionalJson(
            request = request,
            auth = auth,
            cacheBucket = schoolCasesCacheBucket,
            deserializer = CaseDetail.serializer(),
            cachedVerifier = { candidate -> candidate as? CaseDetail },
            skipCache = skipCache,
        )
    }

    suspend fun sendSchoolMessage(
        auth: AuthSession,
        caseId: String,
        body: String,
    ): CaseMessage {
        val safeId = validatedPathId(caseId)
        val request = buildJsonRequest(
            host = auth.serverHost,
            pathSegments = listOf("api", "school", "cases", safeId, "messages"),
            method = "POST",
            body = CaseMessageRequest(body = body),
            serializer = CaseMessageRequest.serializer(),
            auth = auth,
        )
        val sent = executeJson(ClientKind.DEFAULT, request, CaseMessage.serializer())
        invalidateStaffCaseCaches(
            encodedPath = request.url.encodedPath,
            safeCaseId = safeId,
            includeHeatmap = false,
        )
        return sent
    }

    suspend fun getSchoolHeatmap(
        auth: AuthSession,
        days: Int? = null,
        schoolId: String? = null,
    ): SchoolHeatmap {
        val queryItems = ArrayList<Pair<String, String>>(2)
        val trimmedSchoolId = schoolId?.trim().orEmpty()
        if (trimmedSchoolId.isNotEmpty()) {
            queryItems.add("school_id" to trimmedSchoolId)
        }
        if (days != null && days > 0) {
            queryItems.add("days" to days.toString())
        }
        val request = buildRequest(
            host = auth.serverHost,
            pathSegments = listOf("api", "school", "heatmap"),
            query = queryItems,
            auth = auth,
        )
        return executeConditionalJson(
            request = request,
            auth = auth,
            cacheBucket = schoolAnalyticsCacheBucket,
            deserializer = SchoolHeatmap.serializer(),
            cachedVerifier = { candidate -> candidate as? SchoolHeatmap },
        )
    }

    suspend fun getSchoolMoodSummary(
        auth: AuthSession,
        days: Int? = null,
        schoolId: String? = null,
    ): SchoolMoodSummary {
        val queryItems = ArrayList<Pair<String, String>>(2)
        val trimmedSchoolId = schoolId?.trim().orEmpty()
        if (trimmedSchoolId.isNotEmpty()) {
            queryItems.add("school_id" to trimmedSchoolId)
        }
        if (days != null && days > 0) {
            queryItems.add("days" to days.toString())
        }
        val request = buildRequest(
            host = auth.serverHost,
            pathSegments = listOf("api", "school", "mood-summary"),
            query = queryItems,
            auth = auth,
        )
        return executeConditionalJson(
            request = request,
            auth = auth,
            cacheBucket = schoolAnalyticsCacheBucket,
            deserializer = SchoolMoodSummary.serializer(),
            cachedVerifier = { candidate -> candidate as? SchoolMoodSummary },
        )
    }

    fun counselorEventStream(
        auth: AuthSession,
        lastEventId: String? = null,
    ): Flow<CaseStreamUpdate> = runCaseEventStream(
        auth = auth,
        pathSegments = listOf("api", "counselor", "events"),
        lastEventId = lastEventId,
    )

    fun schoolEventStream(
        auth: AuthSession,
        lastEventId: String? = null,
    ): Flow<CaseStreamUpdate> = runCaseEventStream(
        auth = auth,
        pathSegments = listOf("api", "school", "events"),
        lastEventId = lastEventId,
    )

    private fun runCaseEventStream(
        auth: AuthSession,
        pathSegments: List<String>,
        lastEventId: String?,
    ): Flow<CaseStreamUpdate> = runSseStream(
        auth = auth,
        pathSegments = pathSegments,
        initialLastEventId = lastEventId,
        makeConnected = { CaseStreamUpdate.Connected },
        makeDisconnected = { CaseStreamUpdate.Disconnected },
        makeUnauthorized = { error -> CaseStreamUpdate.Unauthorized(error) },
        createParser = { resumeId -> CaseSseParser(initialLastEventId = resumeId) },
        feedParser = { parser, buffer, length -> parser.feed(buffer, 0, length) },
        flushParser = { parser -> parser.flush() },
        readFrameId = { frame -> frame.eventId },
        makeEvent = { frame -> CaseStreamUpdate.Event(frame) },
    )

    suspend fun createMoodCheckin(
        input: MoodCheckinRequest,
        auth: AuthSession,
    ): MoodCheckinResult {
        val request = buildJsonRequest(
            host = auth.serverHost,
            pathSegments = listOf("api", "checkins"),
            method = "POST",
            body = input,
            serializer = MoodCheckinRequest.serializer(),
            auth = auth,
        )
        val created = executeJson(ClientKind.DEFAULT, request, MoodCheckinResult.serializer())
        invalidateCachedPath(
            path = request.url.encodedPath,
            cacheBucket = moodCheckinsCacheBucket,
        )
        return created
    }

    suspend fun listMoodCheckins(auth: AuthSession): List<MoodCheckin> {
        val request = buildRequest(
            host = auth.serverHost,
            pathSegments = listOf("api", "checkins"),
            auth = auth,
        )
        val response = executeConditionalJson(
            request = request,
            auth = auth,
            cacheBucket = moodCheckinsCacheBucket,
            deserializer = MoodCheckinsResponse.serializer(),
            cachedVerifier = { cached -> cached as? MoodCheckinsResponse },
        )
        return response.checkins
    }

    suspend fun createWho5(
        input: Who5Request,
        auth: AuthSession,
    ): Who5Result {
        val request = buildJsonRequest(
            host = auth.serverHost,
            pathSegments = listOf("api", "assessments", "who5"),
            method = "POST",
            body = input,
            serializer = Who5Request.serializer(),
            auth = auth,
        )
        val created = executeJson(ClientKind.DEFAULT, request, Who5Result.serializer())
        invalidateCachedPath(
            path = request.url.encodedPath,
            cacheBucket = who5CacheBucket,
        )
        return created
    }

    suspend fun analyzeWho5(
        assessmentId: String,
        auth: AuthSession,
    ): Who5AnalysisResult {
        val safeId = validatedPathId(assessmentId)
        val request = buildRequest(
            host = auth.serverHost,
            pathSegments = listOf("api", "assessments", "who5", safeId, "analyze"),
            method = "POST",
            body = emptyPostBody,
            auth = auth,
        )
        val analysis = executeJson(ClientKind.AI, request, Who5AnalysisResult.serializer())
        invalidateCachedPath(
            path = apiPathFrom(request.url.encodedPath, "/api/assessments/who5"),
            cacheBucket = who5CacheBucket,
        )
        return analysis
    }

    suspend fun listWho5(auth: AuthSession): List<Who5Assessment> {
        val request = buildRequest(
            host = auth.serverHost,
            pathSegments = listOf("api", "assessments", "who5"),
            auth = auth,
        )
        val response = executeConditionalJson(
            request = request,
            auth = auth,
            cacheBucket = who5CacheBucket,
            deserializer = Who5ListResponse.serializer(),
            cachedVerifier = { cached -> cached as? Who5ListResponse },
        )
        return response.assessments
    }

    suspend fun aiTurn(
        input: AiTurnRequest,
        auth: AuthSession,
    ): AiTurnResponse {
        val request = buildJsonRequest(
            host = auth.serverHost,
            pathSegments = listOf("api", "ai", "turn"),
            method = "POST",
            body = input,
            serializer = AiTurnRequest.serializer(),
            auth = auth,
        )
        return executeJson(ClientKind.AI, request, AiTurnResponse.serializer())
    }

    suspend fun lookupFriend(
        code: String,
        auth: AuthSession,
    ): FriendLookupResult {
        val request = buildRequest(
            host = auth.serverHost,
            pathSegments = listOf("api", "friends", "lookup"),
            query = listOf("code" to code),
            auth = auth,
        )
        return executeJson(ClientKind.DEFAULT, request, FriendLookupResult.serializer())
    }

    suspend fun listFriends(auth: AuthSession): List<FriendEntry> {
        val request = buildRequest(
            host = auth.serverHost,
            pathSegments = listOf("api", "friends"),
            auth = auth,
        )
        val response = executeConditionalJson(
            request = request,
            auth = auth,
            cacheBucket = friendsCacheBucket,
            deserializer = FriendsListResponse.serializer(),
            cachedVerifier = { candidate -> candidate as? FriendsListResponse },
        )
        return response.friends
    }

    suspend fun sendFriendRequest(
        friendCode: String,
        auth: AuthSession,
    ): FriendEntry {
        val request = buildJsonRequest(
            host = auth.serverHost,
            pathSegments = listOf("api", "friends", "requests"),
            method = "POST",
            body = FriendRequestBody(friendCode = friendCode),
            serializer = FriendRequestBody.serializer(),
            auth = auth,
        )
        val entry = executeJson(ClientKind.DEFAULT, request, FriendEntry.serializer())
        val friendsListPath = request.url.encodedPath.removeSuffix("/requests")
        invalidateCachedPath(friendsListPath, friendsCacheBucket)
        return entry
    }

    suspend fun acceptFriendRequest(
        friendshipId: String,
        auth: AuthSession,
    ): FriendEntry {
        val safeId = validatedPathId(friendshipId)
        val request = buildRequest(
            host = auth.serverHost,
            pathSegments = listOf("api", "friends", safeId, "accept"),
            method = "POST",
            body = emptyPostBody,
            auth = auth,
        )
        val entry = executeJson(ClientKind.DEFAULT, request, FriendEntry.serializer())
        val friendshipPath = request.url.encodedPath.removeSuffix("/accept")
        invalidateCachedPath(friendshipPath.substringBeforeLast('/'), friendsCacheBucket)
        invalidateCachedPrefix(
            prefix = "$friendshipPath/messages",
            cacheBucket = friendMessagesCacheBucket(safeId),
        )
        return entry
    }

    suspend fun deleteFriendship(
        friendshipId: String,
        auth: AuthSession,
    ) {
        val safeId = validatedPathId(friendshipId)
        val request = buildRequest(
            host = auth.serverHost,
            pathSegments = listOf("api", "friends", safeId),
            method = "DELETE",
            auth = auth,
        )
        sendChecked(ClientKind.DEFAULT, request)
        val friendshipPath = request.url.encodedPath
        invalidateCachedPath(friendshipPath.substringBeforeLast('/'), friendsCacheBucket)
        invalidateCachedPrefix(
            prefix = "$friendshipPath/messages",
            cacheBucket = friendMessagesCacheBucket(safeId),
        )
    }

    suspend fun listFriendMessages(
        friendshipId: String,
        limit: Int = 100,
        afterId: String? = null,
        beforeId: String? = null,
        auth: AuthSession,
    ): FriendMessagesResponse {
        val safeId = validatedPathId(friendshipId)
        val clampedLimit = limit.coerceIn(1, 200)
        val queryItems = ArrayList<Pair<String, String>>(3)
        queryItems.add("limit" to clampedLimit.toString())
        val trimmedAfterId = afterId?.trim().orEmpty()
        if (trimmedAfterId.isNotEmpty()) {
            queryItems.add("after_id" to trimmedAfterId)
        }
        val trimmedBeforeId = beforeId?.trim().orEmpty()
        if (trimmedBeforeId.isNotEmpty()) {
            queryItems.add("before_id" to trimmedBeforeId)
        }
        val request = buildRequest(
            host = auth.serverHost,
            pathSegments = listOf("api", "friends", safeId, "messages"),
            query = queryItems,
            auth = auth,
        )
        return executeConditionalJson(
            request = request,
            auth = auth,
            cacheBucket = friendMessagesCacheBucket(safeId),
            deserializer = FriendMessagesResponse.serializer(),
            cachedVerifier = { candidate -> candidate as? FriendMessagesResponse },
        )
    }

    suspend fun sendFriendMessage(
        friendshipId: String,
        body: String,
        auth: AuthSession,
        replyToMessageId: String? = null,
    ): FriendMessage {
        val safeId = validatedPathId(friendshipId)
        val cleanedReplyToId = replyToMessageId
            ?.trim()
            ?.ifEmpty { null }
        val request = buildJsonRequest(
            host = auth.serverHost,
            pathSegments = listOf("api", "friends", safeId, "messages"),
            method = "POST",
            body = FriendMessageRequest(
                body = body,
                replyToMessageId = cleanedReplyToId,
            ),
            serializer = FriendMessageRequest.serializer(),
            auth = auth,
        )
        val sent = executeJson(ClientKind.DEFAULT, request, FriendMessage.serializer())
        val messagesPath = request.url.encodedPath
        val friendsListPath = messagesPath.removeSuffix("/messages").substringBeforeLast('/')
        invalidateCachedPath(friendsListPath, friendsCacheBucket)
        invalidateCachedPrefix(
            prefix = messagesPath,
            cacheBucket = friendMessagesCacheBucket(safeId),
        )
        return sent
    }

    suspend fun recallFriendMessage(
        friendshipId: String,
        messageId: String,
        auth: AuthSession,
    ): FriendMessage {
        val safeFriendshipId = validatedPathId(friendshipId)
        val safeMessageId = validatedPathId(messageId)
        val request = buildRequest(
            host = auth.serverHost,
            pathSegments = listOf("api", "friends", safeFriendshipId, "messages", safeMessageId),
            method = "DELETE",
            auth = auth,
        )
        val recalled = executeJson(ClientKind.DEFAULT, request, FriendMessage.serializer())
        val messagesPath = request.url.encodedPath.substringBeforeLast('/')
        val friendsListPath = messagesPath.removeSuffix("/messages").substringBeforeLast('/')
        invalidateCachedPath(friendsListPath, friendsCacheBucket)
        invalidateCachedPrefix(
            prefix = messagesPath,
            cacheBucket = friendMessagesCacheBucket(safeFriendshipId),
        )
        return recalled
    }

    suspend fun toggleFriendMessageReaction(
        friendshipId: String,
        messageId: String,
        emoji: String,
        auth: AuthSession,
    ): FriendMessageReactionResult {
        val safeFriendshipId = validatedPathId(friendshipId)
        val safeMessageId = validatedPathId(messageId)
        val request = buildJsonRequest(
            host = auth.serverHost,
            pathSegments = listOf(
                "api",
                "friends",
                safeFriendshipId,
                "messages",
                safeMessageId,
                "reaction",
            ),
            method = "PUT",
            body = FriendReactionRequest(emoji = emoji),
            serializer = FriendReactionRequest.serializer(),
            auth = auth,
        )
        val result = executeJson(ClientKind.DEFAULT, request, FriendMessageReactionResult.serializer())
        val messagesPath = request.url.encodedPath.removeSuffix("/reaction").substringBeforeLast('/')
        invalidateCachedPrefix(
            prefix = messagesPath,
            cacheBucket = friendMessagesCacheBucket(safeFriendshipId),
        )
        return result
    }

    suspend fun sendFriendTyping(
        friendshipId: String,
        isTyping: Boolean,
        auth: AuthSession,
    ) {
        val safeId = validatedPathId(friendshipId)
        val request = buildJsonRequest(
            host = auth.serverHost,
            pathSegments = listOf("api", "friends", safeId, "typing"),
            method = "POST",
            body = FriendTypingRequest(isTyping = isTyping),
            serializer = FriendTypingRequest.serializer(),
            auth = auth,
        )
        sendChecked(ClientKind.TYPING, request)
    }

    fun friendEventStream(
        auth: AuthSession,
        lastEventId: String? = null,
    ): Flow<FriendStreamUpdate> = runSseStream(
        auth = auth,
        pathSegments = listOf("api", "friends", "events"),
        initialLastEventId = lastEventId,
        makeConnected = { FriendStreamUpdate.Connected },
        makeDisconnected = { FriendStreamUpdate.Disconnected },
        makeUnauthorized = { error -> FriendStreamUpdate.Unauthorized(error) },
        createParser = { resumeId -> FriendSseParser(initialLastEventId = resumeId) },
        feedParser = { parser, buffer, length -> parser.feed(buffer, 0, length) },
        flushParser = { parser -> parser.flush() },
        readFrameId = { frame -> frame.eventId },
        makeEvent = { frame -> FriendStreamUpdate.Event(frame) },
    )

    private fun <Update, Parser, Frame> runSseStream(
        auth: AuthSession,
        pathSegments: List<String>,
        initialLastEventId: String?,
        makeConnected: () -> Update,
        makeDisconnected: () -> Update,
        makeUnauthorized: (ApiError) -> Update,
        createParser: (String?) -> Parser,
        feedParser: (Parser, ByteArray, Int) -> List<Frame>,
        flushParser: (Parser) -> Frame?,
        readFrameId: (Frame) -> String?,
        makeEvent: (Frame) -> Update,
    ): Flow<Update> = flow {
        var lastEventId = initialLastEventId
        var attempt = 0
        val chunkBuffer = ByteArray(sseBufferSizeBytes)

        while (currentCoroutineContext().isActive) {
            val request = try {
                buildSseRequest(
                    auth = auth,
                    pathSegments = pathSegments,
                    lastEventId = lastEventId,
                )
            } catch (_: ApiError.BadUrl) {
                emit(makeDisconnected())
                return@flow
            }

            val call = sseClient.newCall(request)
            val cancelHandle = currentCoroutineContext()[Job]?.invokeOnCompletion {
                call.cancel()
            }

            val outcome = try {
                currentCoroutineContext().ensureActive()
                call.execute().use { response ->
                    val statusCode = response.code
                    when {
                        statusCode == 401 || statusCode == 403 -> {
                            val errorBody = readBoundedErrorBody(response)
                            val apiError = ApiError.fromHttpResponse(
                                statusCode = statusCode,
                                responseBody = errorBody,
                                retryAfterHeader = response.header("Retry-After"),
                            )
                            if (apiError.isCounselorAssignmentsChanged) {
                                SseAttemptOutcome.RetryWithBackoff
                            } else {
                                emit(makeUnauthorized(apiError))
                                SseAttemptOutcome.Terminated
                            }
                        }

                        statusCode == 429 || statusCode == 503 -> {
                            val retryAfterSeconds = response.header("Retry-After")
                                ?.trim()
                                ?.toDoubleOrNull()
                                ?.takeIf { seconds -> seconds.isFinite() && seconds > 0.0 }
                            val backoffSeconds = backoffDelaySeconds(attempt)
                            val minFloorSeconds = if (statusCode == 429) 2.0 else 0.5
                            val waitSeconds = minOf(
                                sseMaxBackoffSeconds,
                                maxOf(minFloorSeconds, maxOf(backoffSeconds, retryAfterSeconds ?: 0.0)),
                            )
                            SseAttemptOutcome.RetryAfter((waitSeconds * 1000.0).toLong())
                        }

                        statusCode != 200 || !isEventStreamContentType(response.header("Content-Type")) ->
                            SseAttemptOutcome.RetryWithBackoff

                        else -> {
                            val connectedAtNanos = System.nanoTime()
                            var receivedAnyEvent = false
                            emit(makeConnected())
                            val parser = createParser(lastEventId)
                            try {
                                val stream = response.body.byteStream()
                                while (currentCoroutineContext().isActive) {
                                    val bytesRead = stream.read(chunkBuffer)
                                    if (bytesRead < 0) {
                                        break
                                    }
                                    if (bytesRead == 0) {
                                        continue
                                    }
                                    val frames = feedParser(parser, chunkBuffer, bytesRead)
                                    for (frame in frames) {
                                        receivedAnyEvent = true
                                        attempt = 0
                                        emit(makeEvent(frame))
                                        val frameId = readFrameId(frame)
                                        if (!frameId.isNullOrEmpty()) {
                                            lastEventId = frameId
                                        }
                                    }
                                }
                                if (currentCoroutineContext().isActive) {
                                    val trailingFrame = flushParser(parser)
                                    if (trailingFrame != null) {
                                        receivedAnyEvent = true
                                        attempt = 0
                                        emit(makeEvent(trailingFrame))
                                        val trailingId = readFrameId(trailingFrame)
                                        if (!trailingId.isNullOrEmpty()) {
                                            lastEventId = trailingId
                                        }
                                    }
                                }
                            } catch (cancellation: CancellationException) {
                                throw cancellation
                            } catch (_: IOException) {
                                if (!currentCoroutineContext().isActive) {
                                    return@flow
                                }
                            } finally {
                                val connectedElapsedNanos = System.nanoTime() - connectedAtNanos
                                if (receivedAnyEvent || connectedElapsedNanos >= sseStableConnectionNanos) {
                                    attempt = 0
                                }
                            }
                            SseAttemptOutcome.RetryWithBackoff
                        }
                    }
                }
            } catch (cancellation: CancellationException) {
                throw cancellation
            } catch (_: IOException) {
                if (!currentCoroutineContext().isActive) {
                    return@flow
                }
                SseAttemptOutcome.RetryWithBackoff
            } finally {
                cancelHandle?.dispose()
                call.cancel()
            }

            if (!currentCoroutineContext().isActive) {
                break
            }

            when (outcome) {
                SseAttemptOutcome.Terminated -> return@flow

                is SseAttemptOutcome.RetryAfter -> {
                    attempt = minOf(attempt + 1, sseMaxBackoffAttempt)
                    emit(makeDisconnected())
                    delay(outcome.waitMillis)
                }

                SseAttemptOutcome.RetryWithBackoff -> {
                    emit(makeDisconnected())
                    val waitMillis = (backoffDelaySeconds(attempt) * 1000.0).toLong()
                    attempt = minOf(attempt + 1, sseMaxBackoffAttempt)
                    delay(waitMillis)
                }
            }
        }
    }.flowOn(Dispatchers.IO)

    private fun buildSseRequest(
        auth: AuthSession,
        pathSegments: List<String>,
        lastEventId: String?,
    ): Request {
        if (containsControlCharacter(auth.token)) {
            throw ApiError.BadUrl
        }
        val url = validatedHostUrl(host = auth.serverHost, pathSegments = pathSegments)
        val builder = Request.Builder()
            .url(url)
            .get()
            .header("Authorization", "Bearer ${auth.token}")
            .header("Accept", "text/event-stream")
            .header("Cache-Control", "no-cache")
            .header("Accept-Encoding", "identity")
        val cleanedLastEventId = lastEventId?.let(::stripControlCharacters).orEmpty()
        if (
            cleanedLastEventId.isNotEmpty() &&
            cleanedLastEventId.all { character -> character == '\t' || character.code in 0x20..0x7E }
        ) {
            builder.header("Last-Event-ID", cleanedLastEventId)
        }
        return builder.build()
    }

    private fun buildRequest(
        host: String,
        pathSegments: List<String>,
        query: List<Pair<String, String>> = emptyList(),
        method: String = "GET",
        body: RequestBody? = null,
        auth: AuthSession? = null,
    ): Request {
        val url = validatedHostUrl(
            host = host,
            pathSegments = pathSegments,
            query = query,
        )
        val builder = Request.Builder()
            .url(url)
            .method(method, body)
        if (auth != null) {
            if (containsControlCharacter(auth.token)) {
                throw ApiError.BadUrl
            }
            builder.header("Authorization", "Bearer ${auth.token}")
        }
        return builder.build()
    }

    @OptIn(ExperimentalSerializationApi::class)
    private suspend fun <Body> buildJsonRequest(
        host: String,
        pathSegments: List<String>,
        method: String,
        body: Body,
        serializer: SerializationStrategy<Body>,
        auth: AuthSession? = null,
    ): Request {
        val url = validatedHostUrl(
            host = host,
            pathSegments = pathSegments,
        )
        if (auth != null && containsControlCharacter(auth.token)) {
            throw ApiError.BadUrl
        }
        val requestBody = withContext(Dispatchers.Default) {
            val output = ExposedByteArrayOutputStream()
            KeBenJson.encodeToStream(serializer, body, output)
            output.rawBuffer().toRequestBody(
                contentType = jsonMediaType,
                offset = 0,
                byteCount = output.rawCount(),
            )
        }
        val builder = Request.Builder()
            .url(url)
            .method(method, requestBody)
        if (auth != null) {
            builder.header("Authorization", "Bearer ${auth.token}")
        }
        return builder.build()
    }

    private fun buildMultipartAttachmentBody(
        fileData: ByteArray,
        filename: String,
        mimeType: String,
        metadataNote: String,
        sha256Hash: String,
        sensitiveUnder18: Boolean,
    ): MultipartBody {
        val sanitizedMime = sanitizeHeaderValue(mimeType).ifEmpty { "application/octet-stream" }
        val fileMediaType = sanitizedMime.toMediaTypeOrNull() ?: octetStreamMediaType
        return buildMultipartAttachmentBodyWithPart(
            fileRequestBody = fileData.toRequestBody(fileMediaType),
            filename = filename,
            mimeType = mimeType,
            metadataNote = metadataNote,
            sha256Hash = sha256Hash,
            sensitiveUnder18 = sensitiveUnder18,
        )
    }

    private fun buildMultipartAttachmentFileBody(
        file: File,
        filename: String,
        mimeType: String,
        metadataNote: String,
        sha256Hash: String,
        sensitiveUnder18: Boolean,
    ): MultipartBody {
        val sanitizedMime = sanitizeHeaderValue(mimeType).ifEmpty { "application/octet-stream" }
        val fileMediaType = sanitizedMime.toMediaTypeOrNull() ?: octetStreamMediaType
        return buildMultipartAttachmentBodyWithPart(
            fileRequestBody = file.asRequestBody(fileMediaType),
            filename = filename,
            mimeType = mimeType,
            metadataNote = metadataNote,
            sha256Hash = sha256Hash,
            sensitiveUnder18 = sensitiveUnder18,
        )
    }

    private fun buildMultipartAttachmentBodyWithPart(
        fileRequestBody: RequestBody,
        filename: String,
        mimeType: String,
        metadataNote: String,
        sha256Hash: String,
        sensitiveUnder18: Boolean,
    ): MultipartBody {
        val builder = MultipartBody.Builder().setType(MultipartBody.FORM)
        if (mimeType.isNotEmpty()) {
            builder.addFormDataPart("mime_type", mimeType)
        }
        if (metadataNote.isNotEmpty()) {
            builder.addFormDataPart("metadata_note", metadataNote)
        }
        if (sha256Hash.isNotEmpty()) {
            builder.addFormDataPart("sha256_hash", sha256Hash)
        }
        builder.addFormDataPart(
            "sensitive_under_18",
            if (sensitiveUnder18) "true" else "false",
        )
        val sanitizedFilename = sanitizeHeaderValue(filename).ifEmpty { "evidence" }
        val partHeaders = Headers.Builder()
            .addUnsafeNonAscii(
                "Content-Disposition",
                "form-data; name=\"file\"; filename=\"$sanitizedFilename\"",
            )
            .build()
        builder.addPart(MultipartBody.Part.create(partHeaders, fileRequestBody))
        return builder.build()
    }

    private suspend fun <T> executeJson(
        clientKind: ClientKind,
        request: Request,
        deserializer: DeserializationStrategy<T>,
    ): T = coalescedGet(request) {
        executeStreamingJson(
            client = clientFor(clientKind),
            request = request,
            deserializer = deserializer,
        )
    }

    private suspend fun <T : Any> executeConditionalJson(
        request: Request,
        auth: AuthSession,
        cacheBucket: String,
        deserializer: DeserializationStrategy<T>,
        cachedVerifier: (Any) -> T?,
        clientKind: ClientKind = ClientKind.DEFAULT,
        skipCache: Boolean = false,
    ): T {
        val runRequest: suspend () -> T = {
            val cacheKey = request.url.toString()
            val requestEncodedPath = request.url.encodedPath
            val (globalEpochAtStart, tokenEpochAtStart, bucketCounter, bucketEpochAtStart) =
                captureCacheEpochSnapshot(auth.token, cacheBucket)
            val existingEntry = if (skipCache) null else etagCache.get(auth.token, cacheKey)
            val activeRequest = if (existingEntry != null) {
                request.newBuilder()
                    .header("If-None-Match", existingEntry.etag)
                    .build()
            } else {
                request
            }

            val activeClient = clientFor(clientKind)
            val streamResponse = executeConditionalStreamingJson(
                client = activeClient,
                request = activeRequest,
                deserializer = deserializer,
            )

            when (streamResponse) {
                is ConditionalStreamResponse.NotModified -> {
                    val cachedEntry = etagCache.get(auth.token, cacheKey)
                    val verifiedDecoded = cachedEntry?.let { entry -> cachedVerifier(entry.decoded) }
                    if (cachedEntry != null && verifiedDecoded != null) {
                        val refreshedEtag = streamResponse.etag?.trim().orEmpty()
                        if (refreshedEtag.isNotEmpty()) {
                            synchronized(cacheControlLock) {
                                if (
                                    isCacheEpochUnchangedLocked(
                                        token = auth.token,
                                        globalEpochAtStart = globalEpochAtStart,
                                        tokenEpochAtStart = tokenEpochAtStart,
                                        bucketCounter = bucketCounter,
                                        bucketEpochAtStart = bucketEpochAtStart,
                                    )
                                ) {
                                    etagCache.updateEtag(auth.token, cacheKey, refreshedEtag)
                                }
                            }
                        }
                        verifiedDecoded
                    } else if (cachedEntry != null && cachedEntry.rawBytes.isNotEmpty()) {
                        val refreshedEtag = streamResponse.etag?.trim().orEmpty()
                        val reparsed = decodeJson(cachedEntry.rawBytes, deserializer)
                        synchronized(cacheControlLock) {
                            if (
                                isCacheEpochUnchangedLocked(
                                    token = auth.token,
                                    globalEpochAtStart = globalEpochAtStart,
                                    tokenEpochAtStart = tokenEpochAtStart,
                                    bucketCounter = bucketCounter,
                                    bucketEpochAtStart = bucketEpochAtStart,
                                )
                            ) {
                                etagCache.putOwned(
                                    token = auth.token,
                                    key = cacheKey,
                                    encodedPath = requestEncodedPath,
                                    etag = refreshedEtag.ifEmpty { cachedEntry.etag },
                                    rawBytes = emptyByteArray,
                                    decoded = reparsed,
                                    estimatedBytes = estimateDecodedCacheBytes(cachedEntry.rawBytes.size.toLong()),
                                )
                            }
                        }
                        reparsed
                    } else {
                        val (freshGlobalEpoch, freshTokenEpoch, freshBucketCounter, freshBucketEpoch) =
                            captureCacheEpochSnapshot(auth.token, cacheBucket)
                        val freshResponse = executeConditionalStreamingJson(
                            client = activeClient,
                            request = request,
                            deserializer = deserializer,
                        )
                        if (freshResponse !is ConditionalStreamResponse.Decoded) {
                            throw ApiError.fromHttpResponse(
                                statusCode = 304,
                                responseBody = "",
                                retryAfterHeader = null,
                            )
                        }
                        val freshDecoded = freshResponse.value
                        val freshEtag = freshResponse.etag?.trim().orEmpty()
                        if (freshEtag.isNotEmpty()) {
                            synchronized(cacheControlLock) {
                                if (
                                    isCacheEpochUnchangedLocked(
                                        token = auth.token,
                                        globalEpochAtStart = freshGlobalEpoch,
                                        tokenEpochAtStart = freshTokenEpoch,
                                        bucketCounter = freshBucketCounter,
                                        bucketEpochAtStart = freshBucketEpoch,
                                    )
                                ) {
                                    etagCache.putOwned(
                                        token = auth.token,
                                        key = cacheKey,
                                        encodedPath = requestEncodedPath,
                                        etag = freshEtag,
                                        rawBytes = emptyByteArray,
                                        decoded = freshDecoded,
                                        estimatedBytes = estimateDecodedCacheBytes(freshResponse.responseBytes),
                                    )
                                }
                            }
                        }
                        freshDecoded
                    }
                }

                is ConditionalStreamResponse.Decoded -> {
                    val decoded = streamResponse.value
                    val responseEtag = streamResponse.etag?.trim().orEmpty()
                    synchronized(cacheControlLock) {
                        if (
                            isCacheEpochUnchangedLocked(
                                token = auth.token,
                                globalEpochAtStart = globalEpochAtStart,
                                tokenEpochAtStart = tokenEpochAtStart,
                                bucketCounter = bucketCounter,
                                bucketEpochAtStart = bucketEpochAtStart,
                            )
                        ) {
                            if (responseEtag.isNotEmpty()) {
                                etagCache.putOwned(
                                    token = auth.token,
                                    key = cacheKey,
                                    encodedPath = requestEncodedPath,
                                    etag = responseEtag,
                                    rawBytes = emptyByteArray,
                                    decoded = decoded,
                                    estimatedBytes = estimateDecodedCacheBytes(streamResponse.responseBytes),
                                )
                            } else {
                                etagCache.invalidate(cacheKey)
                            }
                        }
                    }
                    decoded
                }
            }
        }
        return if (skipCache) {
            withContext(Dispatchers.Default) {
                runRequest()
            }
        } else {
            coalescedGet(request, runRequest)
        }
    }

    private suspend fun <T> coalescedGet(
        request: Request,
        block: suspend () -> T,
    ): T {
        if (request.method != "GET") {
            return withContext(Dispatchers.Default) {
                block()
            }
        }
        val urlString = request.url.toString()
        if (urlString.isEmpty()) {
            return withContext(Dispatchers.Default) {
                block()
            }
        }
        val authKey = request.header("Authorization") ?: "anon"
        val coalescingKey = InFlightGetCoordinator.keyFor(authKey, urlString)
        return inFlightGetCoordinator.run(
            key = coalescingKey,
            encodedPath = request.url.encodedPath,
            block = block,
        )
    }

    private suspend fun sendChecked(
        clientKind: ClientKind,
        request: Request,
    ): RawHttpResponse = withContext(Dispatchers.Default) {
        sendCheckedRaw(clientFor(clientKind), request)
    }

    private suspend fun sendCheckedRaw(
        client: OkHttpClient,
        request: Request,
    ): RawHttpResponse {
        val rawResponse = executeRaw(client, request)
        if (rawResponse.statusCode !in 200..299) {
            throw ApiError.fromHttpResponse(
                statusCode = rawResponse.statusCode,
                responseBody = rawResponse.bodyText(),
                retryAfterHeader = rawResponse.retryAfter,
            )
        }
        return rawResponse
    }

    private sealed class ConditionalStreamResponse<out T> {
        data class NotModified(
            val etag: String?,
        ) : ConditionalStreamResponse<Nothing>()

        data class Decoded<out T>(
            val value: T,
            val etag: String?,
            val responseBytes: Long,
        ) : ConditionalStreamResponse<T>()
    }

    private suspend fun <T> executeConditionalStreamingJson(
        client: OkHttpClient,
        request: Request,
        deserializer: DeserializationStrategy<T>,
    ): ConditionalStreamResponse<T> = suspendCancellableCoroutine { continuation ->
        val call = client.newCall(request)
        val cancelledByCoroutine = AtomicBoolean(false)
        continuation.invokeOnCancellation {
            cancelledByCoroutine.set(true)
            call.cancel()
        }
        call.enqueue(
            object : Callback {
                override fun onFailure(
                    call: Call,
                    e: IOException,
                ) {
                    if (cancelledByCoroutine.get() || !continuation.isActive) {
                        return
                    }
                    continuation.resumeWithException(e)
                }

                override fun onResponse(
                    call: Call,
                    response: Response,
                ) {
                    try {
                        val result = response.use { httpResponse ->
                            val statusCode = httpResponse.code
                            if (statusCode == 304) {
                                return@use ConditionalStreamResponse.NotModified(
                                    etag = httpResponse.header("ETag"),
                                )
                            }
                            if (statusCode !in 200..299) {
                                val errorBody = readBoundedErrorBody(httpResponse)
                                throw ApiError.fromHttpResponse(
                                    statusCode = statusCode,
                                    responseBody = errorBody,
                                    retryAfterHeader = httpResponse.header("Retry-After"),
                                )
                            }
                            val declaredLength = httpResponse.body.contentLength()
                            if (declaredLength > maxResponseBodyBytes.toLong()) {
                                throw IOException(
                                    "Response body exceeds maximum allowed size of $maxResponseBodyBytes bytes",
                                )
                            }
                            val boundedStream = BoundedInputStream(
                                delegate = httpResponse.body.byteStream(),
                                maxBytes = maxResponseBodyBytes.toLong(),
                            )
                            val decoded = decodeJsonStream(boundedStream, deserializer)
                            ConditionalStreamResponse.Decoded(
                                value = decoded,
                                etag = httpResponse.header("ETag"),
                                responseBytes = boundedStream.totalBytesRead,
                            )
                        }
                        if (!cancelledByCoroutine.get() && continuation.isActive) {
                            continuation.resume(result)
                        }
                    } catch (error: IOException) {
                        if (cancelledByCoroutine.get() || !continuation.isActive) {
                            return
                        }
                        continuation.resumeWithException(error)
                    } catch (error: Throwable) {
                        if (!cancelledByCoroutine.get() && continuation.isActive) {
                            continuation.resumeWithException(error)
                        }
                    }
                }
            },
        )
    }

    private suspend fun <T> executeStreamingJson(
        client: OkHttpClient,
        request: Request,
        deserializer: DeserializationStrategy<T>,
    ): T = suspendCancellableCoroutine { continuation ->
        val call = client.newCall(request)
        val cancelledByCoroutine = AtomicBoolean(false)
        continuation.invokeOnCancellation {
            cancelledByCoroutine.set(true)
            call.cancel()
        }
        call.enqueue(
            object : Callback {
                override fun onFailure(
                    call: Call,
                    e: IOException,
                ) {
                    if (cancelledByCoroutine.get() || !continuation.isActive) {
                        return
                    }
                    continuation.resumeWithException(e)
                }

                override fun onResponse(
                    call: Call,
                    response: Response,
                ) {
                    try {
                        val decoded = response.use { httpResponse ->
                            val statusCode = httpResponse.code
                            if (statusCode !in 200..299) {
                                val errorBody = readBoundedErrorBody(httpResponse)
                                throw ApiError.fromHttpResponse(
                                    statusCode = statusCode,
                                    responseBody = errorBody,
                                    retryAfterHeader = httpResponse.header("Retry-After"),
                                )
                            }
                            val declaredLength = httpResponse.body.contentLength()
                            if (declaredLength > maxResponseBodyBytes.toLong()) {
                                throw IOException(
                                    "Response body exceeds maximum allowed size of $maxResponseBodyBytes bytes",
                                )
                            }
                            val boundedStream = BoundedInputStream(
                                delegate = httpResponse.body.byteStream(),
                                maxBytes = maxResponseBodyBytes.toLong(),
                            )
                            decodeJsonStream(boundedStream, deserializer)
                        }
                        if (!cancelledByCoroutine.get() && continuation.isActive) {
                            continuation.resume(decoded)
                        }
                    } catch (error: IOException) {
                        if (cancelledByCoroutine.get() || !continuation.isActive) {
                            return
                        }
                        continuation.resumeWithException(error)
                    } catch (error: Throwable) {
                        if (!cancelledByCoroutine.get() && continuation.isActive) {
                            continuation.resumeWithException(error)
                        }
                    }
                }
            },
        )
    }

    private suspend fun executeRaw(
        client: OkHttpClient,
        request: Request,
    ): RawHttpResponse = suspendCancellableCoroutine { continuation ->
        val call = client.newCall(request)
        val cancelledByCoroutine = AtomicBoolean(false)
        continuation.invokeOnCancellation {
            cancelledByCoroutine.set(true)
            call.cancel()
        }
        call.enqueue(
            object : Callback {
                override fun onFailure(
                    call: Call,
                    e: IOException,
                ) {
                    if (cancelledByCoroutine.get() || !continuation.isActive) {
                        return
                    }
                    continuation.resumeWithException(e)
                }

                override fun onResponse(
                    call: Call,
                    response: Response,
                ) {
                    try {
                        val rawResponse = response.use { httpResponse ->
                            val statusCode = httpResponse.code
                            val bodyBytes = if (statusCode !in 200..299 && statusCode != 304) {
                                readBoundedErrorBody(httpResponse).toByteArray(Charsets.UTF_8)
                            } else {
                                readBoundedBodyBytes(httpResponse, maxResponseBodyBytes)
                            }
                            RawHttpResponse(
                                statusCode = statusCode,
                                bodyBytes = bodyBytes,
                                etag = httpResponse.header("ETag"),
                                retryAfter = httpResponse.header("Retry-After"),
                            )
                        }
                        if (!cancelledByCoroutine.get() && continuation.isActive) {
                            continuation.resume(rawResponse)
                        }
                    } catch (error: IOException) {
                        if (cancelledByCoroutine.get() || !continuation.isActive) {
                            return
                        }
                        continuation.resumeWithException(error)
                    } catch (error: Throwable) {
                        if (!cancelledByCoroutine.get() && continuation.isActive) {
                            continuation.resumeWithException(error)
                        }
                    }
                }
            },
        )
    }

    private data class CacheEpochSnapshot(
        val globalEpoch: Long,
        val tokenEpoch: Long,
        val bucketCounter: AtomicLong,
        val bucketEpoch: Long,
    )

    private fun captureCacheEpochSnapshot(
        token: String,
        cacheBucket: String,
    ): CacheEpochSnapshot = synchronized(cacheControlLock) {
        val bucketCounter = bucketEpochCounter(cacheBucket)
        CacheEpochSnapshot(
            globalEpoch = globalClearEpoch.get(),
            tokenEpoch = tokenClearEpochs[token] ?: 0L,
            bucketCounter = bucketCounter,
            bucketEpoch = bucketCounter.get(),
        )
    }

    private fun bucketEpochCounter(bucket: String): AtomicLong {
        bucketMutationEpochs[bucket]?.let { existing -> return existing }
        if (bucketMutationEpochs.size >= maxTrackedMutationBuckets) {
            globalClearEpoch.incrementAndGet()
            bucketMutationEpochs.clear()
        }
        return bucketMutationEpochs.computeIfAbsent(bucket) { AtomicLong(0L) }
    }

    private fun isCacheEpochUnchangedLocked(
        token: String,
        globalEpochAtStart: Long,
        tokenEpochAtStart: Long,
        bucketCounter: AtomicLong,
        bucketEpochAtStart: Long,
    ): Boolean =
        globalClearEpoch.get() == globalEpochAtStart &&
            (tokenClearEpochs[token] ?: 0L) == tokenEpochAtStart &&
            bucketCounter.get() == bucketEpochAtStart

    private fun estimateDecodedCacheBytes(responseByteCount: Long): Long =
        maxOf(responseByteCount * 2L, minEstimatedCacheEntryBytes)

    private fun invalidateCaseCaches(
        casesListPath: String,
        caseDetailPath: String,
    ) {
        synchronized(cacheControlLock) {
            bucketEpochCounter(casesCacheBucket).incrementAndGet()
            etagCache.invalidatePath(casesListPath)
            etagCache.invalidatePath(caseDetailPath)
        }
        inFlightGetCoordinator.invalidatePath(casesListPath)
        inFlightGetCoordinator.invalidatePath(caseDetailPath)
    }

    private fun invalidateStaffCaseCaches(
        encodedPath: String,
        safeCaseId: String,
        includeHeatmap: Boolean,
    ) {
        val counselorCasesPath = apiPathFrom(encodedPath, "/api/counselor/cases")
        val counselorCaseDetailPath = apiPathFrom(encodedPath, "/api/counselor/cases/$safeCaseId")
        val schoolCasesPath = apiPathFrom(encodedPath, "/api/school/cases")
        val schoolCaseDetailPath = apiPathFrom(encodedPath, "/api/school/cases/$safeCaseId")
        val heatmapPath = if (includeHeatmap) {
            apiPathFrom(encodedPath, "/api/school/heatmap")
        } else {
            null
        }
        synchronized(cacheControlLock) {
            bucketEpochCounter(counselorCasesCacheBucket).incrementAndGet()
            etagCache.invalidatePath(counselorCasesPath)
            etagCache.invalidatePath(counselorCaseDetailPath)
            bucketEpochCounter(schoolCasesCacheBucket).incrementAndGet()
            etagCache.invalidatePath(schoolCasesPath)
            etagCache.invalidatePath(schoolCaseDetailPath)
            if (heatmapPath != null) {
                bucketEpochCounter(schoolAnalyticsCacheBucket).incrementAndGet()
                etagCache.invalidatePath(heatmapPath)
            }
        }
        inFlightGetCoordinator.invalidatePath(counselorCasesPath)
        inFlightGetCoordinator.invalidatePath(counselorCaseDetailPath)
        inFlightGetCoordinator.invalidatePath(schoolCasesPath)
        inFlightGetCoordinator.invalidatePath(schoolCaseDetailPath)
        if (heatmapPath != null) {
            inFlightGetCoordinator.invalidatePath(heatmapPath)
        }
    }

    private fun apiPathFrom(
        encodedPath: String,
        apiSuffix: String,
    ): String {
        val apiIndex = encodedPath.indexOf("/api/")
        return if (apiIndex > 0) {
            encodedPath.substring(0, apiIndex) + apiSuffix
        } else {
            apiSuffix
        }
    }

    private fun invalidateCachedPath(
        path: String,
        cacheBucket: String,
    ) {
        synchronized(cacheControlLock) {
            bucketEpochCounter(cacheBucket).incrementAndGet()
            etagCache.invalidatePath(path)
        }
        inFlightGetCoordinator.invalidatePath(path)
    }

    private fun invalidateCachedPrefix(
        prefix: String,
        cacheBucket: String,
    ) {
        synchronized(cacheControlLock) {
            bucketEpochCounter(cacheBucket).incrementAndGet()
            etagCache.invalidatePrefix(prefix)
        }
        inFlightGetCoordinator.invalidatePrefix(prefix)
    }

    private suspend fun <T> decodeJson(
        rawBytes: ByteArray,
        deserializer: DeserializationStrategy<T>,
    ): T = withContext(Dispatchers.Default) {
        decodeJsonStream(ByteArrayInputStream(rawBytes), deserializer)
    }

    @OptIn(ExperimentalSerializationApi::class)
    private fun <T> decodeJsonStream(
        stream: InputStream,
        deserializer: DeserializationStrategy<T>,
    ): T {
        return try {
            KeBenJson.decodeFromStream(deserializer, stream)
        } catch (_: SerializationException) {
            throw ApiError.Decode
        } catch (_: IllegalArgumentException) {
            throw ApiError.Decode
        }
    }

    internal fun connectionSpecsForTesting(): List<ConnectionSpec> = defaultClient.connectionSpecs

    private fun isAllowedLoopbackHost(rawHost: String): Boolean {
        if (!allowDebugEmulatorHost) {
            return false
        }
        val normalized = rawHost.trim().lowercase(Locale.ROOT)
        return normalized == "localhost" ||
            normalized == "127.0.0.1" ||
            normalized == "::1" ||
            normalized == "[::1]" ||
            normalized == "0:0:0:0:0:0:0:1" ||
            normalized == "10.0.2.2"
    }

    private fun verifyCachedCaseList(candidate: Any): List<CaseItem>? {
        val list = candidate as? List<*> ?: return null
        if (list.isNotEmpty() && list.first() !is CaseItem) {
            return null
        }
        @Suppress("UNCHECKED_CAST")
        return list as List<CaseItem>
    }

    private fun verifyCachedSchoolList(candidate: Any): List<School>? {
        val list = candidate as? List<*> ?: return null
        if (list.isNotEmpty() && list.first() !is School) {
            return null
        }
        @Suppress("UNCHECKED_CAST")
        return list as List<School>
    }

    private fun verifyCachedInviteCodeList(candidate: Any): List<InviteCode>? {
        val list = candidate as? List<*> ?: return null
        if (list.isNotEmpty() && list.first() !is InviteCode) {
            return null
        }
        @Suppress("UNCHECKED_CAST")
        return list as List<InviteCode>
    }

    private fun verifyCachedAdminManagedUserList(candidate: Any): List<AdminManagedUser>? {
        val list = candidate as? List<*> ?: return null
        if (list.isNotEmpty() && list.first() !is AdminManagedUser) {
            return null
        }
        @Suppress("UNCHECKED_CAST")
        return list as List<AdminManagedUser>
    }

    private fun readBoundedBodyBytes(
        response: Response,
        maxBytes: Int,
    ): ByteArray {
        val declaredLength = response.body.contentLength()
        if (declaredLength > maxBytes.toLong()) {
            throw IOException("Response body exceeds maximum allowed size of $maxBytes bytes")
        }
        val stream = response.body.byteStream()
        val initialCapacity = if (declaredLength in 1L..maxBytes.toLong()) {
            minOf(declaredLength.toInt(), 64 * 1024)
        } else {
            minOf(maxBytes, 4096)
        }
        val output = ByteArrayOutputStream(initialCapacity)
        val buffer = ByteArray(sseBufferSizeBytes)
        var totalRead = 0
        while (true) {
            val remainingPlusOne = (maxBytes - totalRead) + 1
            val count = stream.read(buffer, 0, minOf(buffer.size, remainingPlusOne))
            if (count <= 0) {
                break
            }
            totalRead += count
            if (totalRead > maxBytes) {
                throw IOException("Response body exceeds maximum allowed size of $maxBytes bytes")
            }
            output.write(buffer, 0, count)
        }
        return output.toByteArray()
    }

    private fun readBoundedErrorBody(
        response: Response,
        maxBytes: Int = sseErrorBodyMaxBytes,
    ): String {
        val stream = response.body.byteStream()
        val output = ByteArrayOutputStream(minOf(maxBytes, 512))
        val buffer = ByteArray(1024)
        var totalRead = 0
        while (totalRead < maxBytes) {
            val remaining = maxBytes - totalRead
            val count = stream.read(buffer, 0, minOf(buffer.size, remaining))
            if (count <= 0) {
                break
            }
            output.write(buffer, 0, count)
            totalRead += count
        }
        return String(output.toByteArray(), Charsets.UTF_8)
    }

    private class BoundedInputStream(
        private val delegate: InputStream,
        private val maxBytes: Long,
    ) : InputStream() {
        var totalBytesRead: Long = 0L
            private set

        override fun read(): Int {
            val byteValue = delegate.read()
            if (byteValue >= 0) {
                totalBytesRead += 1L
                if (totalBytesRead > maxBytes) {
                    throw IOException("Response body exceeds maximum allowed size of $maxBytes bytes")
                }
            }
            return byteValue
        }

        override fun read(buffer: ByteArray, offset: Int, length: Int): Int {
            if (length <= 0) {
                return delegate.read(buffer, offset, length)
            }
            val remaining = maxBytes - totalBytesRead
            val maxChunk = if (remaining >= Int.MAX_VALUE.toLong()) {
                length
            } else {
                minOf(length.toLong(), remaining.coerceAtLeast(0L) + 1L).toInt()
            }
            val bytesRead = delegate.read(buffer, offset, maxChunk)
            if (bytesRead > 0) {
                totalBytesRead += bytesRead.toLong()
                if (totalBytesRead > maxBytes) {
                    throw IOException("Response body exceeds maximum allowed size of $maxBytes bytes")
                }
            }
            return bytesRead
        }

        override fun skip(byteCount: Long): Long {
            if (byteCount <= 0L) {
                return 0L
            }
            val remaining = maxBytes - totalBytesRead
            val allowed = minOf(byteCount, remaining.coerceAtLeast(0L) + 1L)
            val skipped = delegate.skip(allowed)
            if (skipped > 0L) {
                totalBytesRead += skipped
                if (totalBytesRead > maxBytes) {
                    throw IOException("Response body exceeds maximum allowed size of $maxBytes bytes")
                }
            }
            return skipped
        }

        override fun available(): Int = delegate.available()

        override fun close() {
            delegate.close()
        }
    }

    private fun stripControlCharacters(value: String): String {
        val builder = StringBuilder(value.length)
        var index = 0
        while (index < value.length) {
            val codePoint = value.codePointAt(index)
            if (!Character.isISOControl(codePoint)) {
                builder.appendCodePoint(codePoint)
            }
            index += Character.charCount(codePoint)
        }
        return builder.toString()
    }

    private fun sanitizeHeaderValue(raw: String): String {
        val withoutControl = stripControlCharacters(raw)
        return withoutControl
            .replace("\"", "_")
            .replace("\\", "_")
    }

    companion object {
        private const val debugEmulatorDefaultHost: String = "http://10.0.2.2:8080"
        private const val defaultMaxRequestsPerHost: Int = 16
        private const val maxValidatedHostCacheEntries: Int = 8
        private const val maxTrackedMutationBuckets: Int = 256
        private const val profileCacheBucket: String = "profile"
        private const val moodCheckinsCacheBucket: String = "moodCheckins"
        private const val who5CacheBucket: String = "who5"
        private const val casesCacheBucket: String = "cases"
        private const val friendsCacheBucket: String = "friends"
        private const val adminSchoolsCacheBucket: String = "adminSchools"
        private const val adminInvitesCacheBucket: String = "adminInvites"
        private const val adminUsersCacheBucket: String = "adminUsers"
        private const val counselorSchoolsCacheBucket: String = "counselorSchools"
        private const val counselorCasesCacheBucket: String = "counselorCases"
        private const val schoolCasesCacheBucket: String = "schoolCases"
        private const val schoolAnalyticsCacheBucket: String = "schoolAnalytics"
        private const val defaultTimeoutSeconds: Long = 15L
        private const val aiTimeoutSeconds: Long = 25L
        private const val multipartTimeoutSeconds: Long = 30L
        private const val typingTimeoutSeconds: Long = 5L
        private const val resourceTimeoutSeconds: Long = 120L
        private const val sseConnectTimeoutSeconds: Long = 30L
        private const val sseReadTimeoutSeconds: Long = 90L
        private const val sseBufferSizeBytes: Int = 8192
        private const val sseErrorBodyMaxBytes: Int = 4096
        private const val defaultMaxResponseBodyBytes: Int = 8 * 1024 * 1024

        private fun isEventStreamContentType(contentType: String?): Boolean {
            return contentType?.contains("text/event-stream", ignoreCase = true) == true
        }
        private const val sseMaxBackoffAttempt: Int = 6
        private const val sseMaxBackoffSeconds: Double = 60.0
        private const val sseMinBackoffSeconds: Double = 0.5
        private const val sseStableConnectionNanos: Long = 15_000_000_000L
        private const val loginRetryMinMillis: Long = 1000L
        private const val loginRetryMaxMillis: Long = 3000L

        private val jsonMediaType = "application/json".toMediaType()
        private val octetStreamMediaType = "application/octet-stream".toMediaType()
        private val emptyPostBody = ByteArray(0).toRequestBody(null)
        private val caseListSerializer = ListSerializer(CaseItem.serializer())
        private val schoolListSerializer = ListSerializer(School.serializer())
        private val inviteCodeListSerializer = ListSerializer(InviteCode.serializer())
        private val adminManagedUserListSerializer = ListSerializer(AdminManagedUser.serializer())

        private fun friendMessagesCacheBucket(friendshipId: String): String =
            "friendMessages:$friendshipId"

        val defaultHost: String = normalizeConfiguredHost(
            rawHost = BuildConfig.KEBEN_API_HOST,
            isDebug = BuildConfig.DEBUG,
            fallbackDebugHost = debugEmulatorDefaultHost,
        )

        val legacyHost: String? = normalizeConfiguredHost(
            rawHost = BuildConfig.KEBEN_LEGACY_API_HOST,
            isDebug = BuildConfig.DEBUG,
            fallbackDebugHost = null,
        ).ifEmpty { null }

        val shared: APIClient by lazy { APIClient() }

        fun isAccountDisabledError(error: ApiError): Boolean = error.isAccountDisabled

        fun validatedPathId(id: String): String {
            val trimmed = id.trim()
            if (
                trimmed.isEmpty() ||
                trimmed == "." ||
                trimmed.contains('/') ||
                trimmed.contains('\\') ||
                trimmed.contains("..") ||
                trimmed.contains('?') ||
                trimmed.contains('#') ||
                trimmed.contains('%') ||
                containsControlCharacter(trimmed)
            ) {
                throw ApiError.BadUrl
            }
            return trimmed
        }

        private fun containsControlCharacter(value: String): Boolean {
            var index = 0
            while (index < value.length) {
                val codePoint = value.codePointAt(index)
                if (Character.isISOControl(codePoint)) {
                    return true
                }
                index += Character.charCount(codePoint)
            }
            return false
        }

        fun backoffDelaySeconds(
            attempt: Int,
            jitterFactor: Double = Random.nextDouble(0.8, 1.2),
        ): Double {
            val clampedAttempt = attempt.coerceIn(0, sseMaxBackoffAttempt)
            val base = minOf(sseMaxBackoffSeconds, 2.0.pow(clampedAttempt))
            val jittered = base * jitterFactor
            return jittered.coerceIn(sseMinBackoffSeconds, sseMaxBackoffSeconds)
        }

        private val emptyByteArray: ByteArray = ByteArray(0)
        private const val maxTrackedTokenClearEpochs: Int = 64
        private const val minEstimatedCacheEntryBytes: Long = 256L

        internal fun normalizeConfiguredHost(
            rawHost: String,
            isDebug: Boolean,
            fallbackDebugHost: String?,
        ): String {
            val trimmed = rawHost.trim().trimEnd('/')
            if (trimmed.isEmpty()) {
                return if (isDebug && fallbackDebugHost != null) fallbackDebugHost else ""
            }
            val normalizedScheme = trimmed.lowercase(Locale.ROOT)
            if (normalizedScheme.startsWith("https://") || normalizedScheme.startsWith("http://")) {
                return trimmed
            }
            return "https://$trimmed"
        }
    }
}
