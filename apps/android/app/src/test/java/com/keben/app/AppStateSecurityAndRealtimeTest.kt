package com.keben.app

import com.keben.app.app.ActiveStudentSheet
import com.keben.app.app.AppNotificationCoordinator
import com.keben.app.app.AppState
import com.keben.app.app.CaseMutationEvent
import com.keben.app.app.FriendLookupPreflight
import com.keben.app.app.FriendRealtimeHub
import com.keben.app.app.MessageSyncOutcome
import com.keben.app.app.isSensitivePasscodeSheet
import com.keben.app.app.resolveProfilePresentationSheet
import com.keben.app.app.shouldPromotePendingStudentSheet
import com.keben.app.core.models.AuthSession
import com.keben.app.core.models.CaseCategory
import com.keben.app.core.models.CaseItem
import com.keben.app.core.models.CaseLane
import com.keben.app.core.models.CaseSseEvent
import com.keben.app.core.models.CaseStatus
import com.keben.app.core.models.FriendMessage
import com.keben.app.core.models.UserPreferences
import com.keben.app.core.networking.APIClient
import com.keben.app.core.networking.ApiError
import com.keben.app.core.security.ClipboardAccess
import com.keben.app.core.security.KeystoreLockedException
import com.keben.app.core.security.PrivateClipboard
import com.keben.app.core.security.SecureKeyValueStore
import com.keben.app.core.security.SessionLoadResult
import com.keben.app.core.security.SessionStore
import com.keben.app.features.report.CrossTabReportDraft
import com.keben.app.features.staff.StaffRestorativeProgressStore
import java.io.PipedInputStream
import java.io.PipedOutputStream
import java.net.InetAddress
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.CountDownLatch
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicInteger
import java.util.concurrent.atomic.AtomicReference
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.asCoroutineDispatcher
import kotlinx.coroutines.cancel
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.runBlocking
import okhttp3.Interceptor
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Protocol
import okhttp3.Response
import okhttp3.ResponseBody.Companion.asResponseBody
import okhttp3.ResponseBody.Companion.toResponseBody
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okio.buffer
import okio.source
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

private class InMemoryKeyValueStore : SecureKeyValueStore {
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

private class ReconcileTrackingNotificationCoordinator(
    override val isEnabled: Boolean = true,
    override val isInAppTrackingEnabled: Boolean = true,
) : AppNotificationCoordinator {
    private val reconcileCallCounter = AtomicInteger(0)
    val firstReconcileStarted = CountDownLatch(1)
    val firstReconcileCancelled = AtomicBoolean(false)
    val secondReconcileStarted = CountDownLatch(1)
    val secondReconcileCancelled = AtomicBoolean(false)
    val releaseSecondReconcile = CompletableDeferred<Unit>()
    val realtimeMessages = CopyOnWriteArrayList<String>()
    val realtimeCaseEvents = CopyOnWriteArrayList<CaseSseEvent>()
    val passcodeLockEvents = CopyOnWriteArrayList<Boolean>()
    val boundSessions = CopyOnWriteArrayList<AuthSession?>()

    override val hasFriendsBaseline: Boolean = false
    override val isSyncInProgress: Boolean = false
    override var requiresFriendsReconcile: Boolean = true
        private set

    override fun bindSession(session: AuthSession?) {
        boundSessions.add(session)
    }

    override fun syncUserPreferences(prefs: UserPreferences) = Unit

    override fun setPasscodeLocked(locked: Boolean) {
        passcodeLockEvents.add(locked)
    }

    override fun clearForSignOut(userId: String?) = Unit

    override fun requestFriendsReconcile() {
        requiresFriendsReconcile = true
    }

    override suspend fun awaitInFlightSync(): MessageSyncOutcome? = null

    override suspend fun handleRealtimeFriendMessage(
        message: FriendMessage,
        friendshipId: String,
        userId: String,
    ) {
        realtimeMessages.add(message.id)
    }

    override suspend fun handleRealtimeFriendMessageRecalled(
        friendshipId: String,
        messageId: String?,
        isLatestMessage: Boolean,
        userId: String,
    ) = Unit

    override suspend fun handleRealtimeFriendshipRemoved(
        friendshipId: String,
        userId: String,
    ) = Unit

    override suspend fun handleRealtimeCaseEvent(
        event: CaseSseEvent,
        session: AuthSession,
        api: APIClient,
    ) {
        realtimeCaseEvents.add(event)
    }

    override suspend fun syncNow(
        api: APIClient,
        session: AuthSession,
        force: Boolean,
        skipFriendsFetch: Boolean,
        skipCasesFetch: Boolean,
        casesProvider: (suspend () -> List<CaseItem>)?,
        onAuthError: ((ApiError) -> Unit)?,
    ): MessageSyncOutcome {
        val callIndex = reconcileCallCounter.incrementAndGet()
        if (callIndex == 1) {
            firstReconcileStarted.countDown()
            try {
                CompletableDeferred<Unit>().await()
            } catch (cancellation: CancellationException) {
                firstReconcileCancelled.set(true)
                throw cancellation
            }
        } else if (callIndex == 2) {
            secondReconcileStarted.countDown()
            try {
                releaseSecondReconcile.await()
            } catch (cancellation: CancellationException) {
                secondReconcileCancelled.set(true)
                throw cancellation
            }
            requiresFriendsReconcile = false
        }
        return MessageSyncOutcome(
            hadAnySuccess = true,
            reconciledFriends = true,
            hasMoreChangedFriends = false,
            failed = false,
        )
    }
}

class AppStateSecurityAndRealtimeTest {
    @Test
    fun studentSheetPasscodeGatingAndLockDismissalRulesProtectProfileAndFriendSearch() {
        assertEquals(
            ActiveStudentSheet.PasscodeForProfile,
            resolveProfilePresentationSheet(
                role = AppState.STUDENT_ROLE,
                isPasscodeUnlocked = false,
            ),
        )
        assertEquals(
            ActiveStudentSheet.Profile,
            resolveProfilePresentationSheet(
                role = AppState.STUDENT_ROLE,
                isPasscodeUnlocked = true,
            ),
        )
        assertNull(
            resolveProfilePresentationSheet(
                role = "counselor",
                isPasscodeUnlocked = true,
            ),
        )

        val friendSearchSheet = ActiveStudentSheet.FriendSearch(
            initialQuery = "FR-AB1234",
            autoOpenScanner = false,
        )
        val reportSheet = ActiveStudentSheet.Report(
            draft = CrossTabReportDraft(),
            openedFromHomeRoot = true,
        )

        assertTrue(isSensitivePasscodeSheet(ActiveStudentSheet.Profile))
        assertTrue(isSensitivePasscodeSheet(ActiveStudentSheet.PasscodeForProfile))
        assertTrue(isSensitivePasscodeSheet(friendSearchSheet))
        assertFalse(isSensitivePasscodeSheet(ActiveStudentSheet.Settings))
        assertFalse(isSensitivePasscodeSheet(reportSheet))
        assertFalse(isSensitivePasscodeSheet(null))

        assertFalse(shouldPromotePendingStudentSheet(ActiveStudentSheet.Profile, isPasscodeUnlocked = false))
        assertTrue(shouldPromotePendingStudentSheet(ActiveStudentSheet.Profile, isPasscodeUnlocked = true))
        assertFalse(shouldPromotePendingStudentSheet(friendSearchSheet, isPasscodeUnlocked = false))
        assertTrue(shouldPromotePendingStudentSheet(friendSearchSheet, isPasscodeUnlocked = true))
        assertTrue(shouldPromotePendingStudentSheet(ActiveStudentSheet.PasscodeForProfile, isPasscodeUnlocked = false))
        assertTrue(shouldPromotePendingStudentSheet(ActiveStudentSheet.Settings, isPasscodeUnlocked = false))
        assertTrue(shouldPromotePendingStudentSheet(reportSheet, isPasscodeUnlocked = false))
    }

    @Test
    fun passcodeLockEpochIncrementsOnEveryLockExpireAndSignOutEvenWhenAlreadyLocked() {
        val testScope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
        val okHttp = OkHttpClient.Builder().build()
        try {
            val session = AuthSession(
                userId = "usr_epoch_1",
                username = "hs_epoch",
                name = "Học sinh",
                hasPasscode = true,
                token = "tok_epoch",
                serverHost = "https://example.invalid",
            )
            val keyValueStore = InMemoryKeyValueStore()
            val sessionStore = SessionStore(keyValueStore)
            sessionStore.save(session)

            val appState = AppState(
                sessionStore = sessionStore,
                api = APIClient(baseClient = okHttp),
                friendRealtime = FriendRealtimeHub(externalScope = testScope),
                externalScope = testScope,
            )

            assertFalse(appState.isPasscodeUnlocked.value)
            assertEquals(0, appState.passcodeLockEpoch.value)

            appState.lockPasscodeSession(manual = false)
            assertFalse(appState.isPasscodeUnlocked.value)
            assertEquals(1, appState.passcodeLockEpoch.value)

            appState.lockPasscodeSession(manual = false)
            assertEquals(2, appState.passcodeLockEpoch.value)

            appState.unlockPasscodeSession()
            assertTrue(appState.isPasscodeUnlocked.value)
            assertEquals(2, appState.passcodeLockEpoch.value)

            appState.lockPasscodeSession(manual = true)
            assertFalse(appState.isPasscodeUnlocked.value)
            assertEquals(3, appState.passcodeLockEpoch.value)

            appState.expireSession()
            assertEquals(4, appState.passcodeLockEpoch.value)
            assertTrue(appState.lastLockWasManual.value)

            val signOutStore = SessionStore(InMemoryKeyValueStore())
            signOutStore.save(session)
            val signOutState = AppState(
                sessionStore = signOutStore,
                api = APIClient(baseClient = okHttp),
                friendRealtime = FriendRealtimeHub(externalScope = testScope),
                externalScope = testScope,
            )
            assertEquals(0, signOutState.passcodeLockEpoch.value)
            assertFalse(signOutState.lastLockWasManual.value)
            signOutState.signOut()
            assertEquals(1, signOutState.passcodeLockEpoch.value)
            assertTrue(signOutState.lastLockWasManual.value)
        } finally {
            testScope.cancel()
            okHttp.connectionPool.evictAll()
        }
    }

    @Test
    fun authenticateLocksNotificationsAndCaseCacheMutationsAndFriendPreflightWork() = runBlocking {
        val server = MockWebServer()
        val okHttp = OkHttpClient.Builder().build()
        val testScope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
        server.start(InetAddress.getByName("127.0.0.1"), 0)
        try {
            val host = "http://127.0.0.1:${server.port}"
            val coordinator = ReconcileTrackingNotificationCoordinator(
                isEnabled = false,
                isInAppTrackingEnabled = true,
            )
            val appState = AppState(
                sessionStore = SessionStore(InMemoryKeyValueStore()),
                api = APIClient(baseClient = okHttp),
                notifications = coordinator,
                friendRealtime = FriendRealtimeHub(externalScope = testScope),
                defaultHost = host,
                externalScope = testScope,
            )

            server.enqueue(
                MockResponse()
                    .setResponseCode(200)
                    .setBody(
                        """
                        {
                            "user": {
                                "id": "usr_login_1",
                                "username": "hs01",
                                "name": "Học sinh 01",
                                "role": "student",
                                "has_passcode": true
                            },
                            "token": "tok_login_1"
                        }
                        """.trimIndent(),
                    ),
            )

            appState.login(username = "hs01", password = "Password123!")
            assertEquals("usr_login_1", appState.currentSession?.userId)
            assertFalse(appState.lastLockWasManual.value)
            assertEquals(listOf(true), coordinator.passcodeLockEvents.toList())

            val firstCase = CaseItem(
                id = "case_1",
                caseCode = "KB-1",
                schoolId = "sch_1",
                reporterAnonCode = "HS-01",
                isWitness = false,
                category = CaseCategory.CYBERBULLYING,
                imminentDanger = false,
                repeated = false,
                sleepOrSchoolFear = false,
                lane = CaseLane.YELLOW,
                status = CaseStatus.NEW,
                escalatedToSchool = false,
                flaggedUnreliable = false,
                createdAt = "2026-12-16T08:00:00Z",
                updatedAt = "2026-12-16T08:00:00Z",
            )
            val secondCase = firstCase.copy(id = "case_2", caseCode = "KB-2")
            appState.recordFetchedCases(listOf(firstCase))
            assertEquals(listOf(firstCase), appState.cachedCasesSnapshot())

            val updatedFirst = firstCase.copy(status = CaseStatus.CLOSED)
            appState.upsertCachedCase(updatedFirst)
            assertEquals(listOf(updatedFirst), appState.cachedCasesSnapshot())
            val upsertSignal = appState.caseMutationSignal.value as CaseMutationEvent.Upserted
            assertEquals("case_1", upsertSignal.item.id)
            assertEquals(CaseStatus.CLOSED, upsertSignal.item.status)

            appState.upsertCachedCase(secondCase)
            assertEquals(listOf(secondCase, updatedFirst), appState.cachedCasesSnapshot())

            appState.removeCachedCase("case_1")
            assertEquals(listOf(secondCase), appState.cachedCasesSnapshot())
            val removeSignal = appState.caseMutationSignal.value as CaseMutationEvent.Removed
            assertEquals("case_1", removeSignal.caseId)
            assertTrue(removeSignal.sequence > upsertSignal.sequence)

            server.enqueue(
                MockResponse()
                    .setResponseCode(200)
                    .setBody(
                        """
                        {
                            "friend_code": "FR-PRE123",
                            "display_name": "Lan Anh",
                            "relation": "none"
                        }
                        """.trimIndent(),
                    ),
            )
            val preflight = requireNotNull(appState.startFriendLookupPreflight("FR-PRE123"))
            val lookupResult = preflight.await()
            assertEquals("FR-PRE123", lookupResult.friendCode)
            assertEquals("Lan Anh", lookupResult.displayName)
            val lookupRequest = server.takeRequest(2, TimeUnit.SECONDS)
            assertEquals("/api/auth/login", lookupRequest?.requestUrl?.encodedPath)
            val friendLookupRequest = server.takeRequest(2, TimeUnit.SECONDS)
            assertEquals("/api/friends/lookup", friendLookupRequest?.requestUrl?.encodedPath)
            assertEquals("FR-PRE123", friendLookupRequest?.requestUrl?.queryParameter("code"))

            server.enqueue(
                MockResponse()
                    .setResponseCode(200)
                    .setBodyDelay(250L, TimeUnit.MILLISECONDS)
                    .setBody("""{"friend_code":"FR-SLOW","display_name":"Slow","relation":"none"}"""),
            )
            val cancellablePreflight = FriendLookupPreflight(
                code = "FR-SLOW",
                userId = "usr_login_1",
                appState = appState,
            )
            cancellablePreflight.cancel()
            assertTrue(cancellablePreflight.isCancelled)

            appState.signOut()
            assertNull(appState.caseMutationSignal.value)
            assertTrue(appState.lastLockWasManual.value)
        } finally {
            testScope.cancel()
            okHttp.connectionPool.evictAll()
            server.shutdown()
        }
    }

    @Test
    fun supersededFriendRealtimeStreamDoesNotCancelNewerReconcileOrDisconnectHub() = runBlocking {
        val testScope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
        val firstStreamWriter = PipedOutputStream()
        val firstStreamReader = PipedInputStream(firstStreamWriter)
        val secondStreamWriter = PipedOutputStream()
        val secondStreamReader = PipedInputStream(secondStreamWriter)
        val streamConnectionCount = AtomicInteger(0)
        val firstStreamOpened = CountDownLatch(1)
        val secondStreamOpened = CountDownLatch(1)

        val sseInterceptor = Interceptor { chain ->
            val request = chain.request()
            if (request.url.encodedPath == "/api/friends/events") {
                val connectionNumber = streamConnectionCount.incrementAndGet()
                val reader = if (connectionNumber == 1) {
                    firstStreamOpened.countDown()
                    firstStreamReader
                } else {
                    secondStreamOpened.countDown()
                    secondStreamReader
                }
                Response.Builder()
                    .request(request)
                    .protocol(Protocol.HTTP_1_1)
                    .code(200)
                    .message("OK")
                    .header("Content-Type", "text/event-stream")
                    .body(
                        reader.source().buffer().asResponseBody(
                            contentType = "text/event-stream".toMediaType(),
                            contentLength = -1L,
                        ),
                    )
                    .build()
            } else {
                Response.Builder()
                    .request(request)
                    .protocol(Protocol.HTTP_1_1)
                    .code(200)
                    .message("OK")
                    .body("{}".toResponseBody("application/json".toMediaType()))
                    .build()
            }
        }

        val okHttp = OkHttpClient.Builder()
            .addInterceptor(sseInterceptor)
            .build()

        val coordinator = ReconcileTrackingNotificationCoordinator(
            isEnabled = false,
            isInAppTrackingEnabled = true,
        )
        val session = AuthSession(
            userId = "usr_rt_1",
            username = "hs_rt",
            name = "Học sinh",
            token = "tok_rt",
            serverHost = "https://realtime.invalid",
        )
        val sessionStore = SessionStore(InMemoryKeyValueStore())
        sessionStore.save(session)

        val appState = AppState(
            sessionStore = sessionStore,
            api = APIClient(baseClient = okHttp),
            notifications = coordinator,
            friendRealtime = FriendRealtimeHub(externalScope = testScope),
            externalScope = testScope,
        )

        try {
            val firstStreamJob = launch(Dispatchers.Default) {
                appState.runFriendRealtime(auth = session)
            }
            assertTrue(firstStreamOpened.await(3, TimeUnit.SECONDS))
            assertTrue(coordinator.firstReconcileStarted.await(3, TimeUnit.SECONDS))
            waitUntilTrue { appState.friendRealtime.isConnected.value }

            val secondStreamJob = launch(Dispatchers.Default) {
                appState.runFriendRealtime(auth = session)
            }
            assertTrue(secondStreamOpened.await(3, TimeUnit.SECONDS))
            assertTrue(coordinator.secondReconcileStarted.await(3, TimeUnit.SECONDS))
            waitUntilTrue { coordinator.firstReconcileCancelled.get() }
            assertTrue(appState.friendRealtime.isConnected.value)

            val stalePayload =
                "id: stale-1\nevent: friend_message\ndata: {\"type\":\"friend_message\",\"friendship_id\":\"frd_1\",\"message\":{\"id\":\"fmsg_stale\",\"friendship_id\":\"frd_1\",\"is_mine\":false,\"sender_name\":\"Minh\",\"body\":\"Old\",\"created_at\":\"2026-12-16T08:00:00Z\"}}\n\n"
            firstStreamWriter.write(stalePayload.toByteArray(Charsets.UTF_8))
            firstStreamWriter.flush()
            firstStreamWriter.close()
            firstStreamJob.join()

            assertTrue(appState.friendRealtime.isConnected.value)
            assertFalse(coordinator.secondReconcileCancelled.get())
            assertTrue(coordinator.realtimeMessages.isEmpty())

            coordinator.releaseSecondReconcile.complete(Unit)
            secondStreamJob.cancel()
            secondStreamWriter.close()
            secondStreamJob.join()

            assertFalse(appState.friendRealtime.isConnected.value)
        } finally {
            runCatching { firstStreamWriter.close() }
            runCatching { secondStreamWriter.close() }
            runCatching { firstStreamReader.close() }
            runCatching { secondStreamReader.close() }
            appState.close()
            testScope.cancel()
            okHttp.connectionPool.evictAll()
        }
    }

    @Test
    fun clearPasscodeFlagPersistsOffCallerThreadAndRecordFetchedCasesHonorsEpoch() {
        val ioExecutor = Executors.newSingleThreadExecutor()
        val ioDispatcher = ioExecutor.asCoroutineDispatcher()
        val testScope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
        val okHttp = OkHttpClient.Builder().build()
        try {
            val backingStore = InMemoryKeyValueStore()
            val savedThread = AtomicReference<Thread?>(null)
            val saveCompleted = CountDownLatch(1)
            val trackingStore = object : SecureKeyValueStore {
                override fun loadItem(service: String, account: String): ByteArray? =
                    backingStore.loadItem(service, account)

                override fun saveItem(data: ByteArray, service: String, account: String) {
                    backingStore.saveItem(data, service, account)
                    savedThread.set(Thread.currentThread())
                    saveCompleted.countDown()
                }

                override fun deleteItem(service: String, account: String) {
                    backingStore.deleteItem(service, account)
                }
            }
            val session = AuthSession(
                userId = "usr_passcode_reset",
                username = "hs_reset",
                name = "Học sinh",
                hasPasscode = true,
                token = "tok_reset",
                serverHost = "https://example.invalid",
            )
            val initialSessionStore = SessionStore(backingStore)
            initialSessionStore.save(session)

            val appState = AppState(
                sessionStore = SessionStore(trackingStore),
                api = APIClient(baseClient = okHttp),
                friendRealtime = FriendRealtimeHub(externalScope = testScope),
                ioDispatcher = ioDispatcher,
                externalScope = testScope,
            )

            val callerThread = Thread.currentThread()
            appState.clearPasscodeFlagAfterServerReset(session.userId)
            assertEquals(false, appState.currentSession?.hasPasscode)
            assertTrue(saveCompleted.await(3, TimeUnit.SECONDS))
            val persistedOnThread = savedThread.get()
            assertTrue(persistedOnThread != null)
            assertTrue(persistedOnThread !== callerThread)
            assertEquals(false, initialSessionStore.load()?.hasPasscode)

            val baseCase = CaseItem(
                id = "case_epoch_1",
                caseCode = "KB-101",
                schoolId = "sch_1",
                reporterAnonCode = "HS-01",
                isWitness = false,
                category = CaseCategory.CYBERBULLYING,
                imminentDanger = false,
                repeated = false,
                sleepOrSchoolFear = false,
                lane = CaseLane.YELLOW,
                status = CaseStatus.NEW,
                escalatedToSchool = false,
                flaggedUnreliable = false,
                createdAt = "2026-12-16T08:00:00Z",
                updatedAt = "2026-12-16T08:00:00Z",
            )
            val epochBeforeMutation = appState.currentCasesCacheEpoch()
            appState.recordFetchedCases(
                items = listOf(baseCase),
                expectedEpoch = epochBeforeMutation,
            )
            val epochAfterInitialRecord = appState.currentCasesCacheEpoch()
            assertTrue(epochAfterInitialRecord > epochBeforeMutation)
            assertEquals(listOf(baseCase), appState.cachedCasesSnapshot())

            val mutatedCase = baseCase.copy(status = CaseStatus.CLOSED)
            appState.upsertCachedCase(mutatedCase)
            val epochAfterUpsert = appState.currentCasesCacheEpoch()
            assertTrue(epochAfterUpsert > epochAfterInitialRecord)

            appState.recordFetchedCases(
                items = listOf(baseCase),
                expectedEpoch = epochAfterInitialRecord,
            )
            assertEquals(listOf(mutatedCase), appState.cachedCasesSnapshot())
            assertEquals(epochAfterUpsert, appState.currentCasesCacheEpoch())

            val freshCase = baseCase.copy(id = "case_epoch_2", caseCode = "KB-102")
            appState.recordFetchedCases(
                items = listOf(freshCase),
                expectedEpoch = epochAfterUpsert,
            )
            assertEquals(listOf(freshCase), appState.cachedCasesSnapshot())
            assertTrue(appState.currentCasesCacheEpoch() > epochAfterUpsert)

            appState.close()
        } finally {
            testScope.cancel()
            ioDispatcher.close()
            ioExecutor.shutdownNow()
            okHttp.connectionPool.evictAll()
        }
    }

    @Test
    fun supersededCaseRealtimeStreamIgnoresStaleEventsAndCancelsReconnectSyncOnSignOut() = runBlocking {
        val testScope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
        val firstStreamWriter = PipedOutputStream()
        val firstStreamReader = PipedInputStream(firstStreamWriter)
        val secondStreamWriter = PipedOutputStream()
        val secondStreamReader = PipedInputStream(secondStreamWriter)
        val reconnectStreamWriter = PipedOutputStream()
        val reconnectStreamReader = PipedInputStream(reconnectStreamWriter)
        val streamConnectionCount = AtomicInteger(0)
        val firstStreamOpened = CountDownLatch(1)
        val secondStreamOpened = CountDownLatch(1)
        val reconnectStreamOpened = CountDownLatch(1)

        val sseInterceptor = Interceptor { chain ->
            val request = chain.request()
            if (request.url.encodedPath == "/api/cases/events") {
                val connectionNumber = streamConnectionCount.incrementAndGet()
                val responseBody = when (connectionNumber) {
                    1 -> {
                        firstStreamOpened.countDown()
                        firstStreamReader.source().buffer().asResponseBody(
                            contentType = "text/event-stream".toMediaType(),
                            contentLength = -1L,
                        )
                    }

                    2 -> {
                        secondStreamOpened.countDown()
                        secondStreamReader.source().buffer().asResponseBody(
                            contentType = "text/event-stream".toMediaType(),
                            contentLength = -1L,
                        )
                    }

                    else -> {
                        reconnectStreamOpened.countDown()
                        reconnectStreamReader.source().buffer().asResponseBody(
                            contentType = "text/event-stream".toMediaType(),
                            contentLength = -1L,
                        )
                    }
                }
                Response.Builder()
                    .request(request)
                    .protocol(Protocol.HTTP_1_1)
                    .code(200)
                    .message("OK")
                    .header("Content-Type", "text/event-stream")
                    .body(responseBody)
                    .build()
            } else {
                Response.Builder()
                    .request(request)
                    .protocol(Protocol.HTTP_1_1)
                    .code(200)
                    .message("OK")
                    .body("{}".toResponseBody("application/json".toMediaType()))
                    .build()
            }
        }

        val okHttp = OkHttpClient.Builder()
            .addInterceptor(sseInterceptor)
            .build()
        val coordinator = ReconcileTrackingNotificationCoordinator()
        val session = AuthSession(
            userId = "usr_case_rt",
            username = "hs_case_rt",
            name = "Học sinh",
            token = "tok_case_rt",
            serverHost = "https://case-realtime.invalid",
        )
        val sessionStore = SessionStore(InMemoryKeyValueStore())
        sessionStore.save(session)
        val appState = AppState(
            sessionStore = sessionStore,
            api = APIClient(baseClient = okHttp),
            notifications = coordinator,
            friendRealtime = FriendRealtimeHub(externalScope = testScope),
            externalScope = testScope,
        )
        val observedCaseEvents = CopyOnWriteArrayList<CaseSseEvent>()
        val eventCollector = launch(start = CoroutineStart.UNDISPATCHED) {
            appState.caseSseEvents.collect { event -> observedCaseEvents.add(event) }
        }

        try {
            val firstStreamJob = launch(Dispatchers.Default) {
                appState.runCaseRealtime(auth = session)
            }
            assertTrue(firstStreamOpened.await(3, TimeUnit.SECONDS))

            val secondStreamJob = launch(Dispatchers.Default) {
                appState.runCaseRealtime(auth = session)
            }
            assertTrue(secondStreamOpened.await(3, TimeUnit.SECONDS))

            val staleCasePayload =
                "id: stale-case-1\nevent: case_updated\ndata: {\"type\":\"case_updated\",\"case_id\":\"cas_stale\"}\n\n"
            firstStreamWriter.write(staleCasePayload.toByteArray(Charsets.UTF_8))
            firstStreamWriter.flush()
            firstStreamWriter.close()
            firstStreamJob.join()

            assertTrue(observedCaseEvents.isEmpty())
            assertTrue(coordinator.realtimeCaseEvents.isEmpty())

            val liveCasePayload =
                "id: live-case-2\nevent: case_updated\ndata: {\"type\":\"case_updated\",\"case_id\":\"cas_live\"}\n\n"
            secondStreamWriter.write(liveCasePayload.toByteArray(Charsets.UTF_8))
            secondStreamWriter.flush()
            waitUntilTrue {
                observedCaseEvents.any { event -> event.caseId == "cas_live" } &&
                    coordinator.realtimeCaseEvents.any { event -> event.caseId == "cas_live" }
            }

            secondStreamWriter.close()
            assertTrue(reconnectStreamOpened.await(4, TimeUnit.SECONDS))
            assertTrue(coordinator.firstReconcileStarted.await(3, TimeUnit.SECONDS))

            appState.signOut()
            waitUntilTrue { coordinator.firstReconcileCancelled.get() }

            reconnectStreamWriter.close()
            secondStreamJob.join()
        } finally {
            eventCollector.cancel()
            runCatching { firstStreamWriter.close() }
            runCatching { secondStreamWriter.close() }
            runCatching { reconnectStreamWriter.close() }
            runCatching { firstStreamReader.close() }
            runCatching { secondStreamReader.close() }
            runCatching { reconnectStreamReader.close() }
            appState.close()
            testScope.cancel()
            okHttp.connectionPool.evictAll()
        }
    }

    private suspend fun waitUntilTrue(
        timeoutMillis: Long = 2_000L,
        predicate: () -> Boolean,
    ) {
        val deadline = System.currentTimeMillis() + timeoutMillis
        while (!predicate() && System.currentTimeMillis() < deadline) {
            delay(15L)
        }
        assertTrue(predicate())
    }

    @Test
    fun testLoginPersistsSessionAndBindsNotificationsWhenCallerScopeCancelsOnSessionEmit() = runBlocking {
        val server = MockWebServer()
        server.start(InetAddress.getByName("127.0.0.1"), 0)
        val okHttp = OkHttpClient.Builder().build()
        val testScope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
        val keyValueStore = InMemoryKeyValueStore()
        val persistDelayEntered = CountDownLatch(1)
        val allowPersistComplete = CountDownLatch(1)
        val slowKeyValueStore = object : SecureKeyValueStore {
            override fun loadItem(service: String, account: String): ByteArray? =
                keyValueStore.loadItem(service, account)

            override fun saveItem(data: ByteArray, service: String, account: String) {
                persistDelayEntered.countDown()
                allowPersistComplete.await(5, TimeUnit.SECONDS)
                keyValueStore.saveItem(data, service, account)
            }

            override fun deleteItem(service: String, account: String) =
                keyValueStore.deleteItem(service, account)
        }
        val sessionStore = SessionStore(slowKeyValueStore)
        val coordinator = ReconcileTrackingNotificationCoordinator()
        val appState = AppState(
            sessionStore = sessionStore,
            api = APIClient(baseClient = okHttp),
            notifications = coordinator,
            friendRealtime = FriendRealtimeHub(externalScope = testScope),
            defaultHost = "http://127.0.0.1:${server.port}",
            externalScope = testScope,
        )

        server.enqueue(
            MockResponse()
                .setResponseCode(200)
                .addHeader("Content-Type", "application/json")
                .setBody(
                    """
                    {
                        "token": "tok_login_persist",
                        "user": {
                            "id": "usr_login_1",
                            "username": "hs_login",
                            "name": "Học sinh",
                            "role": "student"
                        }
                    }
                    """.trimIndent(),
                ),
        )

        val callerScope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
        val cancelOnEmitJob = launch(start = CoroutineStart.UNDISPATCHED) {
            appState.session.collect { currentSession ->
                if (currentSession != null) {
                    callerScope.cancel()
                }
            }
        }
        try {
            val loginJob = callerScope.launch {
                appState.login(username = "hs_login", password = "Password123!")
            }
            assertTrue(persistDelayEntered.await(3, TimeUnit.SECONDS))
            allowPersistComplete.countDown()
            loginJob.join()

            val persisted = SessionStore(keyValueStore).load()
            assertEquals("tok_login_persist", persisted?.token)
            assertTrue(coordinator.boundSessions.any { session -> session?.token == "tok_login_persist" })
        } finally {
            cancelOnEmitJob.cancel()
            callerScope.cancel()
            appState.close()
            testScope.cancel()
            okHttp.connectionPool.evictAll()
            server.shutdown()
        }
    }

    @Test
    fun testSessionStoreClearSurvivesLockedKeystoreAndPreventsResurrection() {
        val backingStore = InMemoryKeyValueStore()
        val keystoreLocked = AtomicBoolean(false)
        val flakyStore = object : SecureKeyValueStore {
            override fun loadItem(service: String, account: String): ByteArray? {
                if (keystoreLocked.get()) {
                    throw KeystoreLockedException("locked")
                }
                return backingStore.loadItem(service, account)
            }

            override fun saveItem(data: ByteArray, service: String, account: String) =
                backingStore.saveItem(data, service, account)

            override fun deleteItem(service: String, account: String) {
                if (keystoreLocked.get()) {
                    throw KeystoreLockedException("locked")
                }
                backingStore.deleteItem(service, account)
            }
        }

        val sessionStore = SessionStore(flakyStore)
        val session = AuthSession(
            userId = "usr_clear_1",
            username = "hs_clear",
            name = "Học sinh",
            token = "tok_clear_1",
            serverHost = "https://clear.invalid",
        )
        assertTrue(sessionStore.save(session))

        keystoreLocked.set(true)
        assertFalse(sessionStore.clear())
        assertEquals(SessionLoadResult.NotFound, sessionStore.loadWithStatus())

        keystoreLocked.set(false)
        assertEquals(SessionLoadResult.NotFound, sessionStore.loadWithStatus())
        assertNull(backingStore.loadItem(SessionStore.SERVICE, SessionStore.ACCOUNT))
    }

    @Test
    fun testPrivateClipboardRetainsExpiryOnBackgroundDenialAndClearsOnForeground() {
        PrivateClipboard.resetForTesting()
        try {
            var nowElapsed = 1_000L
            PrivateClipboard.elapsedRealtimeProvider = { nowElapsed }

            val secret = "FR-9999-SECRET"
            PrivateClipboard.recordPendingCopyForTesting(text = secret, expiresAfterMs = 120_000L)

            var clipText: String? = secret
            var hasFocus = false
            var clearCalls = 0
            val simulatedClipboard = object : ClipboardAccess {
                override fun hasGuaranteedClipboardAccess(): Boolean = hasFocus

                override fun hasPrimaryClip(): Boolean = hasFocus && clipText != null

                override fun readPrimaryClipText(): String? = if (hasFocus) clipText else null

                override fun readPrimaryClipLabel(): String? = if (hasFocus && clipText != null) {
                    PrivateClipboard.CLIP_LABEL
                } else {
                    null
                }

                override fun clearPrimaryClip(): Boolean {
                    clearCalls += 1
                    clipText = null
                    return true
                }
            }

            nowElapsed = 125_000L
            assertFalse(
                PrivateClipboard.clearWithAccess(
                    access = simulatedClipboard,
                    forceImmediate = false,
                    nowElapsedMs = nowElapsed,
                ),
            )
            assertTrue(PrivateClipboard.hasPendingClearForTesting())
            assertEquals(0, clearCalls)

            hasFocus = true
            assertTrue(
                PrivateClipboard.clearWithAccess(
                    access = simulatedClipboard,
                    forceImmediate = false,
                    nowElapsedMs = nowElapsed,
                ),
            )
            assertFalse(PrivateClipboard.hasPendingClearForTesting())
            assertEquals(1, clearCalls)
            assertNull(clipText)

            PrivateClipboard.recordPendingCopyForTesting(text = "secret-two", expiresAfterMs = 120_000L)
            clipText = "user-copied-something-else"
            nowElapsed = 260_000L
            assertFalse(
                PrivateClipboard.clearWithAccess(
                    access = simulatedClipboard,
                    forceImmediate = false,
                    nowElapsedMs = nowElapsed,
                ),
            )
            assertFalse(PrivateClipboard.hasPendingClearForTesting())
            assertEquals("user-copied-something-else", clipText)

            PrivateClipboard.recordPendingCopyForTesting(text = "secret-three", expiresAfterMs = 120_000L)
            var textReads = 0
            val foreignClipboard = object : ClipboardAccess {
                override fun hasGuaranteedClipboardAccess(): Boolean = true

                override fun hasPrimaryClip(): Boolean = true

                override fun readPrimaryClipText(): String? {
                    textReads += 1
                    return "foreign-app-clipboard"
                }

                override fun readPrimaryClipLabel(): String? = "OtherAppLabel"

                override fun clearPrimaryClip(): Boolean {
                    clearCalls += 1
                    return true
                }
            }
            nowElapsed = 400_000L
            assertFalse(
                PrivateClipboard.clearWithAccess(
                    access = foreignClipboard,
                    forceImmediate = false,
                    nowElapsedMs = nowElapsed,
                ),
            )
            assertEquals(0, textReads)
            assertEquals(1, clearCalls)
            assertFalse(PrivateClipboard.hasPendingClearForTesting())
        } finally {
            PrivateClipboard.resetForTesting()
        }
    }

    @Test
    fun testAppStateCloseCancelsSessionTaskJobWithExternalScope() = runBlocking {
        val testScope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
        val okHttp = OkHttpClient.Builder().build()
        val appState = AppState(
            sessionStore = SessionStore(InMemoryKeyValueStore()),
            api = APIClient(baseClient = okHttp),
            notifications = ReconcileTrackingNotificationCoordinator(),
            friendRealtime = FriendRealtimeHub(externalScope = testScope),
            externalScope = testScope,
        )
        val taskStarted = CountDownLatch(1)
        val taskCancelled = AtomicBoolean(false)
        val sessionJob = appState.launchSessionTask(context = Dispatchers.Default) {
            taskStarted.countDown()
            try {
                CompletableDeferred<Unit>().await()
            } catch (cancellation: CancellationException) {
                taskCancelled.set(true)
                throw cancellation
            }
        }
        try {
            assertTrue(taskStarted.await(3, TimeUnit.SECONDS))
            appState.close()
            sessionJob.join()
            assertTrue(taskCancelled.get())
            assertTrue(sessionJob.isCancelled)
        } finally {
            testScope.cancel()
            okHttp.connectionPool.evictAll()
        }
    }

    @Test
    fun testStaffRestorativeProgressEncryptsSanitizesLegacyNameAndClearsOnSignOutAndExpiry() = runBlocking {
        val secureStore = InMemoryKeyValueStore()
        assertEquals("keben_staff_restorative_usr_staff_1", StaffRestorativeProgressStore.legacyPrefsName("usr_staff_1"))
        assertNull(StaffRestorativeProgressStore.legacyPrefsName("../escape"))
        assertNull(StaffRestorativeProgressStore.legacyPrefsName("dir/sub"))
        assertNull(StaffRestorativeProgressStore.legacyPrefsName("bad\nname"))

        val steps = mapOf("case_1" to setOf("step_listen", "step_plan"))
        StaffRestorativeProgressStore.save(
            secureStore = secureStore,
            userId = "usr_staff_1",
            stepsByCase = steps,
        )
        assertEquals(
            steps,
            StaffRestorativeProgressStore.loadAndMigrate(
                context = null,
                secureStore = secureStore,
                userId = "usr_staff_1",
            ),
        )

        val clearedLatch = CountDownLatch(1)
        val okHttp = OkHttpClient.Builder().build()
        val testScope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
        val sessionStore = SessionStore(secureStore)
        val staffSession = AuthSession(
            userId = "usr_staff_1",
            username = "counselor_1",
            role = "counselor",
            name = "Tư vấn viên",
            token = "tok_staff_1",
            serverHost = "https://keben.example.com",
        )
        sessionStore.save(staffSession)
        val appState = AppState(
            sessionStore = sessionStore,
            apiProvider = { APIClient(baseClient = okHttp) },
            notifications = ReconcileTrackingNotificationCoordinator(),
            friendRealtime = FriendRealtimeHub(externalScope = testScope),
            clearStaffRestorativeProgressAction = { userId ->
                StaffRestorativeProgressStore.clear(
                    context = null,
                    secureStore = secureStore,
                    userId = userId,
                )
                clearedLatch.countDown()
            },
            externalScope = testScope,
        )
        try {
            appState.signOut()
            assertTrue(clearedLatch.await(3, TimeUnit.SECONDS))
            assertTrue(
                StaffRestorativeProgressStore.loadAndMigrate(
                    context = null,
                    secureStore = secureStore,
                    userId = "usr_staff_1",
                ).isEmpty(),
            )

            StaffRestorativeProgressStore.save(
                secureStore = secureStore,
                userId = "usr_staff_2",
                stepsByCase = steps,
            )
            val expiredLatch = CountDownLatch(1)
            val secondSessionStore = SessionStore(secureStore)
            secondSessionStore.save(staffSession.copy(userId = "usr_staff_2"))
            val expiringAppState = AppState(
                sessionStore = secondSessionStore,
                apiProvider = { APIClient(baseClient = okHttp) },
                notifications = ReconcileTrackingNotificationCoordinator(),
                friendRealtime = FriendRealtimeHub(externalScope = testScope),
                clearStaffRestorativeProgressAction = { userId ->
                    StaffRestorativeProgressStore.clear(
                        context = null,
                        secureStore = secureStore,
                        userId = userId,
                    )
                    expiredLatch.countDown()
                },
                externalScope = testScope,
            )
            expiringAppState.expireSession()
            assertTrue(expiredLatch.await(3, TimeUnit.SECONDS))
            assertTrue(
                StaffRestorativeProgressStore.loadAndMigrate(
                    context = null,
                    secureStore = secureStore,
                    userId = "usr_staff_2",
                ).isEmpty(),
            )
        } finally {
            testScope.cancel()
            okHttp.connectionPool.evictAll()
        }
    }

    @Test
    fun caseRealtimeTracksConnectionStateAndSkipsCasesSyncWhenReconciled() = runBlocking {
        val testScope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
        val streamOpened = CountDownLatch(1)
        val streamWriter = PipedOutputStream()
        val streamReader = PipedInputStream(streamWriter)
        val observedSkipCasesFlags = CopyOnWriteArrayList<Boolean>()

        val sseInterceptor = Interceptor { chain ->
            val request = chain.request()
            if (request.url.encodedPath == "/api/cases/events") {
                streamOpened.countDown()
                val responseBody = streamReader.source().buffer().asResponseBody(
                    contentType = "text/event-stream".toMediaType(),
                    contentLength = -1L,
                )
                Response.Builder()
                    .request(request)
                    .protocol(Protocol.HTTP_1_1)
                    .code(200)
                    .message("OK")
                    .header("Content-Type", "text/event-stream")
                    .body(responseBody)
                    .build()
            } else {
                Response.Builder()
                    .request(request)
                    .protocol(Protocol.HTTP_1_1)
                    .code(200)
                    .message("OK")
                    .body("{}".toResponseBody("application/json".toMediaType()))
                    .build()
            }
        }
        val okHttp = OkHttpClient.Builder()
            .addInterceptor(sseInterceptor)
            .build()

        val skipRecordingCoordinator = object : AppNotificationCoordinator {
            override val isEnabled: Boolean = true
            override val isInAppTrackingEnabled: Boolean = true
            override val hasFriendsBaseline: Boolean = true
            override val hasCasesBaseline: Boolean = true
            override val isSyncInProgress: Boolean = false
            override val requiresFriendsReconcile: Boolean = false
            override var requiresCasesReconcile: Boolean = false

            override fun bindSession(session: AuthSession?) = Unit
            override fun syncUserPreferences(prefs: UserPreferences) = Unit
            override fun clearForSignOut(userId: String?) = Unit
            override fun requestFriendsReconcile() = Unit
            override fun requestCasesReconcile() {
                requiresCasesReconcile = true
            }

            override suspend fun awaitInFlightSync(): MessageSyncOutcome? = null
            override suspend fun handleRealtimeFriendMessage(
                message: FriendMessage,
                friendshipId: String,
                userId: String,
            ) = Unit

            override suspend fun handleRealtimeFriendMessageRecalled(
                friendshipId: String,
                messageId: String?,
                isLatestMessage: Boolean,
                userId: String,
            ) = Unit

            override suspend fun handleRealtimeFriendshipRemoved(
                friendshipId: String,
                userId: String,
            ) = Unit

            override suspend fun handleRealtimeCaseEvent(
                event: CaseSseEvent,
                session: AuthSession,
                api: APIClient,
            ) = Unit

            override suspend fun syncNow(
                api: APIClient,
                session: AuthSession,
                force: Boolean,
                skipFriendsFetch: Boolean,
                skipCasesFetch: Boolean,
                casesProvider: (suspend () -> List<CaseItem>)?,
                onAuthError: ((ApiError) -> Unit)?,
            ): MessageSyncOutcome {
                observedSkipCasesFlags.add(skipCasesFetch)
                return MessageSyncOutcome.Skipped
            }
        }

        val session = AuthSession(
            userId = "usr_case_conn_1",
            username = "hs_case_conn",
            name = "Học sinh",
            hasPasscode = false,
            token = "tok_case_conn",
            serverHost = "https://case-conn.invalid",
        )
        val sessionStore = SessionStore(InMemoryKeyValueStore())
        sessionStore.save(session)
        val appState = AppState(
            sessionStore = sessionStore,
            api = APIClient(baseClient = okHttp),
            notifications = skipRecordingCoordinator,
            friendRealtime = FriendRealtimeHub(externalScope = testScope),
            externalScope = testScope,
        )

        try {
            assertFalse(appState.isCaseRealtimeConnected.value)
            appState.syncMessageNotificationsWithOutcome(force = false)
            assertEquals(listOf(false), observedSkipCasesFlags.toList())

            val streamJob = launch(Dispatchers.Default) {
                appState.runCaseRealtime(auth = session)
            }
            assertTrue(streamOpened.await(3, TimeUnit.SECONDS))
            waitUntilTrue { appState.isCaseRealtimeConnected.value }

            appState.syncMessageNotificationsWithOutcome(force = false)
            assertEquals(listOf(false, true), observedSkipCasesFlags.toList())

            appState.syncMessageNotificationsWithOutcome(force = true)
            assertEquals(listOf(false, true, false), observedSkipCasesFlags.toList())

            appState.signOut()
            assertFalse(appState.isCaseRealtimeConnected.value)
            streamWriter.close()
            streamJob.join()
        } finally {
            runCatching { streamWriter.close() }
            runCatching { streamReader.close() }
            testScope.cancel()
            okHttp.connectionPool.evictAll()
        }
    }
}
