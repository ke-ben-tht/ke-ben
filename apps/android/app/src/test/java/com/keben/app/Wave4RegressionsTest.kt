package com.keben.app

import android.content.ContextWrapper
import androidx.biometric.BiometricManager
import androidx.biometric.BiometricPrompt
import com.keben.app.app.AppState
import com.keben.app.app.FriendRealtimeHub
import com.keben.app.core.media.MediaBitmapSupport
import com.keben.app.core.models.AuthSession
import com.keben.app.core.networking.APIClient
import com.keben.app.core.security.AndroidBiometricAuthenticator
import com.keben.app.core.security.BiometricCryptoPrepareResult
import com.keben.app.core.security.BiometricGateDomain
import com.keben.app.core.security.BiometricOutcome
import com.keben.app.core.security.BiometricPromptExecutionResult
import com.keben.app.core.security.BiometricStrongGate
import com.keben.app.core.security.SecureKeyValueStore
import com.keben.app.core.security.SessionStore
import com.keben.app.features.friends.CameraPermissionStatus
import com.keben.app.features.friends.QrCameraInfoObserverBridge
import com.keben.app.features.friends.reconcileCameraPermissionOnResume
import com.keben.app.features.settings.PasscodeBackgroundResumeAction
import com.keben.app.features.settings.PasscodeSheetMode
import com.keben.app.features.settings.PasscodeStep
import com.keben.app.features.settings.isPasscodeStepStrandedWithoutInput
import com.keben.app.features.settings.resolvePasscodeResumeAction
import com.keben.app.features.vault.EvidenceVaultStore
import com.keben.app.features.vault.resolvePickedMime
import com.keben.app.features.vault.streamPickedStreamDigest
import com.keben.app.features.wellness.MoodWeatherMorphState
import java.io.ByteArrayInputStream
import java.io.ByteArrayOutputStream
import java.io.File
import java.net.InetAddress
import java.nio.file.Files
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.CountDownLatch
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicReference
import javax.crypto.Cipher
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.asCoroutineDispatcher
import kotlinx.coroutines.async
import kotlinx.coroutines.cancel
import kotlinx.coroutines.runBlocking
import okhttp3.Interceptor
import okhttp3.OkHttpClient
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

private class Wave4InMemoryKeyValueStore : SecureKeyValueStore {
    private val storageLock = Any()
    private val values = HashMap<String, ByteArray>()

    override fun loadItem(service: String, account: String): ByteArray? =
        synchronized(storageLock) { values["$service|$account"]?.copyOf() }

    override fun saveItem(data: ByteArray, service: String, account: String) {
        synchronized(storageLock) { values["$service|$account"] = data.copyOf() }
    }

    override fun deleteItem(service: String, account: String) {
        synchronized(storageLock) { values.remove("$service|$account") }
    }
}

private class DomainTrackingBiometricStrongGate : BiometricStrongGate {
    private val lock = Any()
    private val invalidatedDomains = mutableSetOf<BiometricGateDomain>()
    private val reAnchoredDomains = mutableListOf<BiometricGateDomain>()
    val prepareThreadNames = CopyOnWriteArrayList<String>()
    val verifyThreadNames = CopyOnWriteArrayList<String>()
    val preparedDomains = CopyOnWriteArrayList<Pair<BiometricGateDomain, Boolean>>()

    fun invalidateDomain(domain: BiometricGateDomain) {
        synchronized(lock) {
            invalidatedDomains.add(domain)
        }
    }

    fun reAnchoredHistory(): List<BiometricGateDomain> = synchronized(lock) {
        reAnchoredDomains.toList()
    }

    override fun prepareCryptoObject(
        domain: BiometricGateDomain,
        allowRegenerateOnInvalidation: Boolean,
    ): BiometricCryptoPrepareResult {
        prepareThreadNames.add(Thread.currentThread().name)
        preparedDomains.add(domain to allowRegenerateOnInvalidation)
        synchronized(lock) {
            if (domain in invalidatedDomains) {
                if (!allowRegenerateOnInvalidation) {
                    return BiometricCryptoPrepareResult.InvalidatedByEnrollment
                }
                invalidatedDomains.remove(domain)
            }
        }
        val cipher = Cipher.getInstance("AES/GCM/NoPadding")
        return BiometricCryptoPrepareResult.Ready(BiometricPrompt.CryptoObject(cipher))
    }

    override fun verifyAuthenticatedResult(cryptoObject: BiometricPrompt.CryptoObject?): Boolean {
        verifyThreadNames.add(Thread.currentThread().name)
        return cryptoObject?.cipher != null
    }

    override fun resetGateKey(domain: BiometricGateDomain): Boolean {
        synchronized(lock) {
            invalidatedDomains.remove(domain)
            reAnchoredDomains.add(domain)
        }
        return true
    }
}

class Wave4RegressionsTest {
    @Test
    fun biometricGateDomainsStayIsolatedAndRunCryptoOffCallerThread() = runBlocking {
        val gate = DomainTrackingBiometricStrongGate()
        gate.invalidateDomain(BiometricGateDomain.VAULT)
        gate.invalidateDomain(BiometricGateDomain.PASSCODE)

        val ioExecutor = Executors.newSingleThreadExecutor { runnable ->
            Thread(runnable, "wave4-biometric-io")
        }
        val ioDispatcher = ioExecutor.asCoroutineDispatcher()
        try {
            val authenticator = AndroidBiometricAuthenticator(
                context = ContextWrapper(null),
                cryptoGate = gate,
                ioDispatcher = ioDispatcher,
                precheckStatusProvider = { BiometricManager.BIOMETRIC_SUCCESS },
            )

            val passcodeUnlockedWithoutPin = authenticator.runAuthentication(
                title = "Mở khóa",
                subtitle = "Kiểm tra",
                requireUnchangedEnrollment = false,
                domain = BiometricGateDomain.PASSCODE,
                promptRunner = { _, cryptoObject ->
                    BiometricPromptExecutionResult.Succeeded(cryptoObject)
                },
            )
            assertEquals(BiometricOutcome.SUCCESS, passcodeUnlockedWithoutPin)
            assertEquals(1, gate.prepareThreadNames.size)
            assertTrue(gate.prepareThreadNames[0].startsWith("wave4-biometric-io"))
            assertEquals(1, gate.verifyThreadNames.size)
            assertTrue(gate.verifyThreadNames[0].startsWith("wave4-biometric-io"))

            val vaultAttemptBeforePinReset = authenticator.runAuthentication(
                title = "Mở kho bằng chứng",
                subtitle = "Kiểm tra",
                requireUnchangedEnrollment = true,
                domain = BiometricGateDomain.VAULT,
                promptRunner = { _, cryptoObject ->
                    BiometricPromptExecutionResult.Succeeded(cryptoObject)
                },
            )
            assertEquals(BiometricOutcome.FAILED, vaultAttemptBeforePinReset)
            assertTrue(authenticator.lastErrorMessage().orEmpty().contains("PIN"))

            authenticator.resetEnrollmentInvalidation(BiometricGateDomain.VAULT)
            assertEquals(listOf(BiometricGateDomain.VAULT), gate.reAnchoredHistory())

            val vaultAttemptAfterPinReset = authenticator.runAuthentication(
                title = "Mở kho bằng chứng",
                subtitle = "Kiểm tra",
                requireUnchangedEnrollment = true,
                domain = BiometricGateDomain.VAULT,
                promptRunner = { _, cryptoObject ->
                    BiometricPromptExecutionResult.Succeeded(cryptoObject)
                },
            )
            assertEquals(BiometricOutcome.SUCCESS, vaultAttemptAfterPinReset)
            assertNull(authenticator.lastErrorMessage())
            assertTrue(gate.prepareThreadNames.all { name -> name.startsWith("wave4-biometric-io") })
            assertTrue(gate.verifyThreadNames.all { name -> name.startsWith("wave4-biometric-io") })
        } finally {
            ioDispatcher.close()
            ioExecutor.shutdownNow()
        }
    }

    @Test
    fun apiClientConcurrentMutationInvalidationPreventsStaleGetEtagPoisoning() = runBlocking {
        val server = MockWebServer()
        val firstGetInInterceptor = CountDownLatch(1)
        val releaseFirstGet = CountDownLatch(1)
        val secondGetIfNoneMatch = AtomicReference<String?>(null)
        val getCount = AtomicBoolean(false)

        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                return when {
                    request.method == "GET" && request.path == "/api/cases" -> {
                        val isSecond = getCount.getAndSet(true)
                        if (isSecond) {
                            secondGetIfNoneMatch.set(request.getHeader("If-None-Match"))
                        }
                        MockResponse()
                            .setResponseCode(200)
                            .addHeader("ETag", "\"etag-stale-v1\"")
                            .setBody("""[]""")
                    }

                    request.method == "POST" && request.path == "/api/cases/case_1/messages" -> {
                        MockResponse()
                            .setResponseCode(201)
                            .setBody(
                                """{"id":"msg_1","case_id":"case_1","sender_role":"STUDENT","body":"Xin chao","created_at":"2026-12-19T00:00:00Z"}""",
                            )
                    }

                    else -> MockResponse().setResponseCode(404)
                }
            }
        }
        server.start(InetAddress.getByName("127.0.0.1"), 0)
        val baseUrl = "http://127.0.0.1:${server.port}"
        val interceptor = Interceptor { chain ->
            val request = chain.request()
            val response = chain.proceed(request)
            if (request.method == "GET" && request.url.encodedPath == "/api/cases" && firstGetInInterceptor.count > 0) {
                firstGetInInterceptor.countDown()
                assertTrue(releaseFirstGet.await(5, TimeUnit.SECONDS))
            }
            response
        }
        val okHttp = OkHttpClient.Builder()
            .addInterceptor(interceptor)
            .build()
        val apiClient = APIClient(baseClient = okHttp)
        val session = AuthSession(
            userId = "usr_race",
            username = "hs_race",
            name = "HS Race",
            token = "tok_race",
            serverHost = baseUrl,
        )

        try {
            val firstGetDeferred = async(Dispatchers.IO) {
                apiClient.listCases(auth = session)
            }
            assertTrue(firstGetInInterceptor.await(5, TimeUnit.SECONDS))

            apiClient.sendCaseMessage(
                caseId = "case_1",
                body = "Xin chao",
                auth = session,
            )

            releaseFirstGet.countDown()
            firstGetDeferred.await()

            apiClient.listCases(auth = session)
            assertNull(secondGetIfNoneMatch.get())
        } finally {
            okHttp.connectionPool.evictAll()
            server.shutdown()
        }
    }

    @Test
    fun appStateManualLockCancelsSensitiveSessionTaskAndBlocksDraftPersistence() = runBlocking {
        val okHttp = OkHttpClient.Builder().build()
        val testScope = CoroutineScope(SupervisorJob() + Dispatchers.Unconfined)
        try {
            val session = AuthSession(
                userId = "usr_sensitive",
                username = "hs_sensitive",
                name = "HS Sensitive",
                token = "tok_sensitive",
                serverHost = "https://example.invalid",
            )
            val sessionStore = SessionStore(Wave4InMemoryKeyValueStore())
            sessionStore.save(session)
            val appState = AppState(
                sessionStore = sessionStore,
                api = APIClient(baseClient = okHttp),
                friendRealtime = FriendRealtimeHub(externalScope = testScope),
                externalScope = testScope,
            )
            appState.unlockPasscodeSession()
            appState.caseChatDrafts["case_99"] = "Bản nháp nhạy cảm"
            appState.friendChatDrafts["friend_99"] = "Tin nhắn bạn bè"
            assertTrue(appState.canPersistSensitiveDraft(session.userId))

            val started = CompletableDeferred<Unit>()
            val cancelled = AtomicBoolean(false)
            val inFlightSend = appState.launchSensitiveSessionTask(expectedUserId = session.userId) {
                started.complete(Unit)
                try {
                    CompletableDeferred<Unit>().await()
                } finally {
                    cancelled.set(true)
                }
            }
            assertNotNull(inFlightSend)
            started.await()

            appState.lockPasscodeSession(manual = true)

            assertTrue(inFlightSend.isCancelled)
            assertTrue(cancelled.get())
            assertFalse(appState.canPersistSensitiveDraft(session.userId))
            assertTrue(appState.caseChatDrafts.isEmpty())
            assertTrue(appState.friendChatDrafts.isEmpty())
        } finally {
            testScope.cancel()
            okHttp.connectionPool.evictAll()
        }
    }

    @Test
    fun passcodeSheetResumeResolutionRecoversFromBackgroundSubmitAndStrandedSteps() {
        assertEquals(
            PasscodeBackgroundResumeAction.FINISH_SUCCESS,
            resolvePasscodeResumeAction(
                pendingAction = PasscodeBackgroundResumeAction.FINISH_SUCCESS,
                isSubmitting = false,
                mode = PasscodeSheetMode.SETUP,
                step = PasscodeStep.CONFIRM,
                currentPasscode = "",
                draftPasscode = "",
            ),
        )
        assertEquals(
            PasscodeBackgroundResumeAction.FINISH_COMPLETED_WITHOUT_UNLOCK,
            resolvePasscodeResumeAction(
                pendingAction = PasscodeBackgroundResumeAction.FINISH_COMPLETED_WITHOUT_UNLOCK,
                isSubmitting = false,
                mode = PasscodeSheetMode.UNLOCK,
                step = PasscodeStep.UNLOCK,
                currentPasscode = "",
                draftPasscode = "",
            ),
        )
        assertEquals(
            PasscodeBackgroundResumeAction.RESET_FLOW,
            resolvePasscodeResumeAction(
                pendingAction = PasscodeBackgroundResumeAction.NONE,
                isSubmitting = false,
                mode = PasscodeSheetMode.SETUP,
                step = PasscodeStep.CONFIRM,
                currentPasscode = "",
                draftPasscode = "",
            ),
        )
        assertEquals(
            PasscodeBackgroundResumeAction.RESET_FLOW,
            resolvePasscodeResumeAction(
                pendingAction = PasscodeBackgroundResumeAction.NONE,
                isSubmitting = false,
                mode = PasscodeSheetMode.CHANGE,
                step = PasscodeStep.CREATE,
                currentPasscode = "",
                draftPasscode = "",
            ),
        )
        assertEquals(
            PasscodeBackgroundResumeAction.NONE,
            resolvePasscodeResumeAction(
                pendingAction = PasscodeBackgroundResumeAction.NONE,
                isSubmitting = true,
                mode = PasscodeSheetMode.SETUP,
                step = PasscodeStep.CONFIRM,
                currentPasscode = "",
                draftPasscode = "",
            ),
        )
        assertFalse(
            isPasscodeStepStrandedWithoutInput(
                mode = PasscodeSheetMode.SETUP,
                step = PasscodeStep.CONFIRM,
                currentPasscode = "",
                draftPasscode = "1234",
            ),
        )
    }

    @Test
    fun qrCameraObserverBridgeRetainsObserversAcrossRebindAndPermissionResumeRecovers() {
        val attached = mutableListOf<String>()
        val detached = mutableListOf<String>()
        var noCameraInfoCount = 0
        val bridge = QrCameraInfoObserverBridge<String>(
            onAttach = { info -> attached.add(info) },
            onDetach = { info -> detached.add(info) },
            onNoCameraInfo = { noCameraInfoCount += 1 },
        )

        val firstInfo = String(charArrayOf('c', 'a', 'm', '1'))
        val secondInfo = String(charArrayOf('c', 'a', 'm', '2'))

        bridge.sync(firstInfo)
        assertEquals(listOf("cam1"), attached)
        assertTrue(detached.isEmpty())

        bridge.detach()
        assertEquals(listOf("cam1"), detached)
        assertNull(bridge.currentObservedInfo)

        bridge.sync(firstInfo)
        assertEquals(listOf("cam1", "cam1"), attached)

        bridge.sync(secondInfo)
        assertEquals(listOf("cam1", "cam1"), detached)
        assertEquals(listOf("cam1", "cam1", "cam2"), attached)

        bridge.sync(null)
        assertEquals(listOf("cam1", "cam1", "cam2"), detached)
        assertEquals(1, noCameraInfoCount)

        assertEquals(
            CameraPermissionStatus.DENIED,
            reconcileCameraPermissionOnResume(
                currentStatus = CameraPermissionStatus.REQUESTING,
                hasPermission = false,
            ),
        )
        assertEquals(
            CameraPermissionStatus.GRANTED,
            reconcileCameraPermissionOnResume(
                currentStatus = CameraPermissionStatus.REQUESTING,
                hasPermission = true,
            ),
        )
        assertEquals(
            CameraPermissionStatus.DENIED,
            reconcileCameraPermissionOnResume(
                currentStatus = CameraPermissionStatus.GRANTED,
                hasPermission = false,
            ),
        )
        assertEquals(
            CameraPermissionStatus.NOT_REQUESTED,
            reconcileCameraPermissionOnResume(
                currentStatus = CameraPermissionStatus.NOT_REQUESTED,
                hasPermission = false,
            ),
        )
    }

    @Test
    fun pickedStreamDigestAndExifScannerHandleMisnamedJpegAndLargeIccHeader() = runBlocking {
        val jpegPayload = ByteArray(128) { index -> index.toByte() }.apply {
            this[0] = 0xFF.toByte()
            this[1] = 0xD8.toByte()
            this[2] = 0xFF.toByte()
            this[3] = 0xE0.toByte()
        }

        val nullMimeResult = streamPickedStreamDigest(
            stream = ByteArrayInputStream(jpegPayload),
            declaredMime = null,
            extension = "mp4",
            maxBufferBytes = 1024,
            maxLimitBytes = 4096,
            enforceLocalLimit = true,
            streamVideosWithoutBuffering = true,
        )
        assertEquals("image/jpeg", nullMimeResult.sniffedMime)
        assertArrayEquals(jpegPayload, nullMimeResult.capturedBytes)
        assertEquals(
            "image/jpeg",
            resolvePickedMime(
                declaredMime = null,
                extension = "mp4",
                sniffedMime = nullMimeResult.sniffedMime,
                isSensitive = false,
            ),
        )

        val octetStreamResult = streamPickedStreamDigest(
            stream = ByteArrayInputStream(jpegPayload),
            declaredMime = "application/octet-stream",
            extension = "mov",
            maxBufferBytes = 1024,
            maxLimitBytes = 4096,
            enforceLocalLimit = true,
            streamVideosWithoutBuffering = true,
        )
        assertEquals("image/jpeg", octetStreamResult.sniffedMime)
        assertArrayEquals(jpegPayload, octetStreamResult.capturedBytes)
        assertEquals(
            "image/jpeg",
            resolvePickedMime(
                declaredMime = "application/octet-stream",
                extension = "mov",
                sniffedMime = octetStreamResult.sniffedMime,
                isSensitive = false,
            ),
        )

        val jpegWithLargeIccBeforeExif = buildSyntheticJpegWithLargeApp2ThenExifOrientation(orientation = 6)
        assertTrue(jpegWithLargeIccBeforeExif.size > 70_000)
        assertEquals(
            6,
            MediaBitmapSupport.readJpegExifOrientation(ByteArrayInputStream(jpegWithLargeIccBeforeExif)),
        )
    }

    @Test
    fun vaultTempCleanupSweepsPlaintextPdfTmpAndDeletesAfterClose() = runBlocking {
        val sandbox = Files.createTempDirectory("keben-wave4-vault").toFile()
        try {
            val rootDir = File(sandbox, "vault")
            val tempDir = File(sandbox, "temp").apply { mkdirs() }
            val store = EvidenceVaultStore(
                rootDir = rootDir,
                tempDir = tempDir,
                secureStore = Wave4InMemoryKeyValueStore(),
                biometricsAvailable = { false },
            )
            val stalePdfTmp = File(tempDir, "KeBen-BangChung-20261219-010203-deadbeef.pdf.9999.tmp").apply {
                writeText("plaintext-pdf-temp")
            }
            val stalePdfImg = File(tempDir, "keben-pdfimg-1234.tmp").apply {
                writeText("plaintext-image-temp")
            }
            store.purgeAllTemporaryArtifacts()
            assertFalse(stalePdfTmp.exists())
            assertFalse(stalePdfImg.exists())

            val postCloseTemp = File(tempDir, "keben-upload-after-close.tmp").apply {
                writeText("temp-upload")
            }
            store.close()
            store.deleteTemporaryFileAsync(postCloseTemp)
            val deadline = System.nanoTime() + TimeUnit.SECONDS.toNanos(3)
            while (postCloseTemp.exists() && System.nanoTime() < deadline) {
                Thread.sleep(10)
            }
            assertFalse(postCloseTemp.exists())
        } finally {
            sandbox.deleteRecursively()
        }
    }

    @Test
    fun moodWeatherMorphRequiresSunCutoutOnlyDuringCloudSunOverlap() {
        assertFalse(MoodWeatherMorphState.requiresSunCutout(1f))
        assertFalse(MoodWeatherMorphState.requiresSunCutout(2f))
        assertFalse(MoodWeatherMorphState.requiresSunCutout(3f))
        assertTrue(MoodWeatherMorphState.requiresSunCutout(4f))
        assertFalse(MoodWeatherMorphState.requiresSunCutout(5f))

        val level4 = MoodWeatherMorphState.fromLevel(4f)
        assertTrue(level4.sunCutoutFillAlpha > 0.005f)
        val level5 = MoodWeatherMorphState.fromLevel(5f)
        assertEquals(0f, level5.sunCutoutFillAlpha, 0.0001f)
    }

    private fun buildSyntheticJpegWithLargeApp2ThenExifOrientation(orientation: Int): ByteArray {
        val output = ByteArrayOutputStream()
        output.write(0xFF)
        output.write(0xD8)

        repeat(2) {
            val payloadSize = 40_000
            val segmentLength = payloadSize + 2
            output.write(0xFF)
            output.write(0xE2)
            output.write((segmentLength ushr 8) and 0xFF)
            output.write(segmentLength and 0xFF)
            output.write(ByteArray(payloadSize))
        }

        val exifPayload = byteArrayOf(
            0x45, 0x78, 0x69, 0x66, 0x00, 0x00,
            0x4D, 0x4D,
            0x00, 0x2A,
            0x00, 0x00, 0x00, 0x08,
            0x00, 0x01,
            0x01, 0x12,
            0x00, 0x03,
            0x00, 0x00, 0x00, 0x01,
            ((orientation ushr 8) and 0xFF).toByte(), (orientation and 0xFF).toByte(),
            0x00, 0x00,
            0x00, 0x00, 0x00, 0x00,
        )
        val exifSegmentLength = exifPayload.size + 2
        output.write(0xFF)
        output.write(0xE1)
        output.write((exifSegmentLength ushr 8) and 0xFF)
        output.write(exifSegmentLength and 0xFF)
        output.write(exifPayload)

        output.write(0xFF)
        output.write(0xDA)
        output.write(0x00)
        output.write(0x02)
        output.write(0xFF)
        output.write(0xD9)
        return output.toByteArray()
    }
}
