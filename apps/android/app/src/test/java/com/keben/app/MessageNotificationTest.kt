package com.keben.app

import androidx.datastore.preferences.core.PreferenceDataStoreFactory
import androidx.datastore.preferences.core.edit
import androidx.datastore.preferences.core.stringPreferencesKey
import com.keben.app.app.FriendRealtimeHub
import com.keben.app.app.MessageSyncOutcome
import com.keben.app.core.models.AuthSession
import com.keben.app.core.models.CaseCategory
import com.keben.app.core.models.CaseDetail
import com.keben.app.core.models.CaseItem
import com.keben.app.core.models.CaseLane
import com.keben.app.core.models.CaseMessage
import com.keben.app.core.models.CaseSseEvent
import com.keben.app.core.models.CaseStatus
import com.keben.app.core.models.FriendEntry
import com.keben.app.core.models.FriendMessage
import com.keben.app.core.models.FriendSseEvent
import com.keben.app.core.models.KeBenJson
import com.keben.app.core.models.UserPreferences
import com.keben.app.core.networking.APIClient
import com.keben.app.core.notifications.MESSAGE_NOTIFICATION_ID
import com.keben.app.core.notifications.MessageNotificationCenter
import com.keben.app.core.notifications.MessageNotificationPayload
import com.keben.app.core.notifications.MessageNotificationRoute
import com.keben.app.core.notifications.MessageNotificationSnapshot
import com.keben.app.core.notifications.MessageNotificationTracker
import com.keben.app.core.notifications.MessageThreadKey
import com.keben.app.core.notifications.NotificationSoundPlayer
import com.keben.app.core.security.SecureKeyValueStore
import kotlinx.coroutines.flow.first
import java.io.File
import java.net.InetAddress
import java.nio.file.Files
import java.util.Locale
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicInteger
import java.util.concurrent.atomic.AtomicReference
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.cancel
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.yield
import okhttp3.OkHttpClient
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class MessageNotificationTest {
    @Test
    fun discreetPayloadPrivacyAndRouteRoundTrip() {
        val friendRoute = MessageNotificationRoute(
            userId = "usr_1",
            thread = MessageThreadKey.Friend("frd_secret_42"),
        )
        val friendPayload = MessageNotificationPayload.make(route = friendRoute)

        assertEquals("keben.msg.friend.frd_secret_42", friendPayload.identifier)
        assertEquals(friendPayload.identifier, friendPayload.threadIdentifier)
        assertEquals(
            MessageNotificationPayload.messageCategoryIdentifier,
            friendPayload.categoryIdentifier,
        )
        assertEquals("", friendPayload.title)
        assertEquals("Bạn có tin nhắn mới.", friendPayload.body)
        assertFalse(friendPayload.body.contains("frd_secret_42"))
        assertEquals(friendRoute, MessageNotificationRoute.fromRouteExtras(friendPayload.routeExtras))

        val caseRoute = MessageNotificationRoute(
            userId = "usr_1",
            thread = MessageThreadKey.CaseThread("case_kb_99"),
        )
        val casePayload = MessageNotificationPayload.make(route = caseRoute)

        assertEquals("keben.msg.case.case_kb_99", casePayload.identifier)
        assertEquals(casePayload.identifier, casePayload.threadIdentifier)
        assertEquals(
            MessageNotificationPayload.caseCategoryIdentifier,
            casePayload.categoryIdentifier,
        )
        assertEquals("", casePayload.title)
        assertEquals("Bạn có phản hồi mới.", casePayload.body)
        assertFalse(casePayload.body.lowercase(Locale.ROOT).contains("hồ sơ"))
        assertFalse(casePayload.body.lowercase(Locale.ROOT).contains("tư vấn"))
        assertFalse(casePayload.body.contains("case_kb_99"))
        assertEquals(caseRoute, MessageNotificationRoute.fromRouteExtras(casePayload.routeExtras))

        val casePayloadWithSensitiveArgs = MessageNotificationPayload.make(
            route = caseRoute,
            senderName = "Tư vấn viên",
            messageBody = "Chi tiết hồ sơ case_kb_99",
            isRecalled = false,
            isDiscreet = false,
        )
        assertEquals("", casePayloadWithSensitiveArgs.title)
        assertEquals("Bạn có phản hồi mới.", casePayloadWithSensitiveArgs.body)
        assertFalse(casePayloadWithSensitiveArgs.body.lowercase(Locale.ROOT).contains("hồ sơ"))
        assertFalse(casePayloadWithSensitiveArgs.body.lowercase(Locale.ROOT).contains("tư vấn"))
        assertFalse(casePayloadWithSensitiveArgs.body.contains("case_kb_99"))

        assertNull(MessageNotificationRoute.fromRouteExtras(emptyMap()))
        assertNull(
            MessageNotificationRoute.fromRouteExtras(
                mapOf(
                    MessageNotificationRoute.kindKey to "unknown",
                    MessageNotificationRoute.targetIdKey to "id_1",
                    MessageNotificationRoute.userIdKey to "usr_1",
                ),
            ),
        )
        assertNull(
            MessageNotificationRoute.fromRouteExtras(
                mapOf(
                    MessageNotificationRoute.kindKey to "friend",
                    MessageNotificationRoute.targetIdKey to "   ",
                    MessageNotificationRoute.userIdKey to "usr_1",
                ),
            ),
        )
        assertNull(
            MessageNotificationRoute.fromRouteExtras(
                mapOf(
                    MessageNotificationRoute.kindKey to "friend",
                    MessageNotificationRoute.targetIdKey to "frd_1",
                    MessageNotificationRoute.userIdKey to "   ",
                ),
            ),
        )

        val friendMessagePayload = MessageNotificationPayload.make(
            route = friendRoute,
            senderName = "Minh Anh",
            messageBody = "Cậu ơi tan học chưa?",
            isRecalled = false,
            isDiscreet = false,
        )
        assertEquals("Minh Anh", friendMessagePayload.title)
        assertEquals("Cậu ơi tan học chưa?", friendMessagePayload.body)

        val recalledPayload = MessageNotificationPayload.make(
            route = friendRoute,
            senderName = "Minh Anh",
            messageBody = "Ẩn đi",
            isRecalled = true,
            isDiscreet = false,
        )
        assertEquals("Minh Anh", recalledPayload.title)
        assertEquals("Đã thu hồi một tin nhắn.", recalledPayload.body)

        val forcedDiscreetPayload = MessageNotificationPayload.make(
            route = friendRoute,
            senderName = "Minh Anh",
            messageBody = "Tin nhắn riêng tư",
            isRecalled = false,
            isDiscreet = true,
        )
        assertEquals("", forcedDiscreetPayload.title)
        assertEquals("Bạn có tin nhắn mới.", forcedDiscreetPayload.body)
        assertEquals(
            MessageNotificationPayload.discreetMessageCategoryIdentifier,
            forcedDiscreetPayload.categoryIdentifier,
        )

        val discreetCasePayload = MessageNotificationPayload.make(
            route = caseRoute,
            isDiscreet = true,
        )
        assertEquals(
            MessageNotificationPayload.discreetMessageCategoryIdentifier,
            discreetCasePayload.categoryIdentifier,
        )

        val longBody = "a".repeat(MessageNotificationPayload.maxBodyCharacters + 25)
        val truncatedPayload = MessageNotificationPayload.make(
            route = friendRoute,
            senderName = "Minh Anh",
            messageBody = longBody,
            isRecalled = false,
            isDiscreet = false,
        )
        assertEquals(MessageNotificationPayload.maxBodyCharacters, truncatedPayload.body.length)
    }

    @Test
    fun friendTrackerBaselineIncomingDeduplicationAndSuppression() {
        val tracker = MessageNotificationTracker()
        val initialFriend = makeFriend(id = "frd_1", lastMessageAt = "2026-12-08T01:00:00.000000Z")

        val baseline = tracker.reconcileFriends(listOf(initialFriend), activeThread = null)
        assertTrue(baseline.changedFriendIds.isEmpty())
        assertTrue(tracker.unreadFriendIds.isEmpty())

        val updatedFriend = makeFriend(id = "frd_1", lastMessageAt = "2026-12-08T01:05:00.000000Z")
        val next = tracker.reconcileFriends(listOf(updatedFriend), activeThread = null)
        assertEquals(listOf("frd_1"), next.changedFriendIds)

        val incoming = FriendMessage(
            id = "fmsg_1",
            friendshipId = "frd_1",
            isMine = false,
            senderName = "Minh",
            body = "Chào cậu",
            createdAt = "2026-12-08T01:05:00.000000Z",
        )
        assertTrue(
            tracker.applyLatestFriendMessage(
                message = incoming,
                friendshipId = "frd_1",
                lastMessageAt = incoming.createdAt,
                activeThread = null,
            ),
        )
        assertEquals(setOf("frd_1"), tracker.unreadFriendIds)
        assertEquals(1, tracker.totalUnreadCount)

        assertFalse(
            tracker.applyLatestFriendMessage(
                message = incoming,
                friendshipId = "frd_1",
                lastMessageAt = incoming.createdAt,
                activeThread = null,
            ),
        )

        val incomingWhileActive = FriendMessage(
            id = "fmsg_2",
            friendshipId = "frd_1",
            isMine = false,
            senderName = "Minh",
            body = "Đang mở chat",
            createdAt = "2026-12-08T01:06:00.000000Z",
        )
        assertFalse(
            tracker.applyLatestFriendMessage(
                message = incomingWhileActive,
                friendshipId = "frd_1",
                lastMessageAt = incomingWhileActive.createdAt,
                activeThread = MessageThreadKey.Friend("frd_1"),
            ),
        )
        assertTrue(tracker.unreadFriendIds.isEmpty())

        val incomingAgain = FriendMessage(
            id = "fmsg_3",
            friendshipId = "frd_1",
            isMine = false,
            senderName = "Minh",
            body = "Tin mới",
            createdAt = "2026-12-08T01:07:00.000000Z",
        )
        assertTrue(
            tracker.applyLatestFriendMessage(
                message = incomingAgain,
                friendshipId = "frd_1",
                lastMessageAt = incomingAgain.createdAt,
                activeThread = null,
            ),
        )
        assertEquals(setOf("frd_1"), tracker.unreadFriendIds)

        val outgoingFromWeb = FriendMessage(
            id = "fmsg_4",
            friendshipId = "frd_1",
            isMine = true,
            senderName = "Bạn",
            body = "Trả lời từ Web",
            createdAt = "2026-12-08T01:08:00.000000Z",
        )
        assertFalse(
            tracker.applyLatestFriendMessage(
                message = outgoingFromWeb,
                friendshipId = "frd_1",
                lastMessageAt = outgoingFromWeb.createdAt,
                activeThread = null,
            ),
        )
        assertTrue(tracker.unreadFriendIds.isEmpty())

        val incomingBeforeUnfriend = FriendMessage(
            id = "fmsg_5",
            friendshipId = "frd_1",
            isMine = false,
            senderName = "Minh",
            body = "Tạm biệt",
            createdAt = "2026-12-08T01:09:00.000000Z",
        )
        assertTrue(
            tracker.applyLatestFriendMessage(
                message = incomingBeforeUnfriend,
                friendshipId = "frd_1",
                lastMessageAt = incomingBeforeUnfriend.createdAt,
                activeThread = null,
            ),
        )
        val pruned = tracker.reconcileFriends(emptyList(), activeThread = null)
        assertEquals(listOf("frd_1"), pruned.prunedFriendIds)
        assertTrue(tracker.unreadFriendIds.isEmpty())

        val incomingForSeen = FriendMessage(
            id = "fmsg_6",
            friendshipId = "frd_2",
            isMine = false,
            senderName = "An",
            body = "Chào",
            createdAt = "2026-12-08T01:10:00.000000Z",
        )
        assertTrue(
            tracker.applyLatestFriendMessage(
                message = incomingForSeen,
                friendshipId = "frd_2",
                lastMessageAt = incomingForSeen.createdAt,
                activeThread = null,
            ),
        )
        assertTrue(
            tracker.markFriendSeen(
                friendshipId = "frd_2",
                lastMessageAt = incomingForSeen.createdAt,
                latestMessageId = incomingForSeen.id,
            ),
        )
        val snapshotAfterFirstSeen = tracker.snapshot
        assertFalse(
            tracker.markFriendSeen(
                friendshipId = "frd_2",
                lastMessageAt = incomingForSeen.createdAt,
                latestMessageId = incomingForSeen.id,
            ),
        )
        assertEquals(snapshotAfterFirstSeen, tracker.snapshot)
        assertTrue(tracker.removeFriendship(friendshipId = "frd_2"))
        assertFalse(tracker.removeFriendship(friendshipId = "frd_2"))

        val recalledIncoming = FriendMessage(
            id = "fmsg_recalled",
            friendshipId = "frd_3",
            isMine = false,
            senderName = "Minh",
            body = "",
            createdAt = "2026-12-08T01:12:00.000000Z",
            recalled = true,
            recalledAt = "2026-12-08T01:13:00.000000Z",
        )
        assertFalse(
            tracker.applyLatestFriendMessage(
                message = recalledIncoming,
                friendshipId = "frd_3",
                lastMessageAt = recalledIncoming.createdAt,
                activeThread = null,
            ),
        )
        assertTrue(tracker.unreadFriendIds.isEmpty())
    }

    @Test
    fun outOfOrderOlderFriendMessageDoesNotRegressWatermarkOrTriggerUnread() {
        val tracker = MessageNotificationTracker()
        val baselineFriend = makeFriend(id = "frd_order", lastMessageAt = "2026-12-08T01:00:00.000000Z")
        tracker.reconcileFriends(listOf(baselineFriend), activeThread = null)

        val advancedFriend = makeFriend(id = "frd_order", lastMessageAt = "2026-12-08T01:10:00.000000Z")
        val changed = tracker.reconcileFriends(listOf(advancedFriend), activeThread = null)
        assertEquals(listOf("frd_order"), changed.changedFriendIds)

        val latestIncoming = FriendMessage(
            id = "fmsg_latest",
            friendshipId = "frd_order",
            isMine = false,
            senderName = "Minh",
            body = "Tin mới nhất",
            createdAt = "2026-12-08T01:10:00.000000Z",
        )
        assertTrue(
            tracker.applyLatestFriendMessage(
                message = latestIncoming,
                friendshipId = "frd_order",
                lastMessageAt = latestIncoming.createdAt,
                activeThread = null,
            ),
        )
        assertEquals(setOf("frd_order"), tracker.unreadFriendIds)
        assertEquals("fmsg_latest", tracker.snapshot.lastNotifiedFriendMessageId["frd_order"])

        val olderMineMessage = FriendMessage(
            id = "fmsg_older_mine",
            friendshipId = "frd_order",
            isMine = true,
            senderName = "Bạn",
            body = "Tin cũ của mình",
            createdAt = "2026-12-08T01:04:00.000000Z",
        )
        assertFalse(
            tracker.applyLatestFriendMessage(
                message = olderMineMessage,
                friendshipId = "frd_order",
                lastMessageAt = olderMineMessage.createdAt,
                activeThread = null,
            ),
        )
        assertEquals(setOf("frd_order"), tracker.unreadFriendIds)
        assertEquals("fmsg_latest", tracker.snapshot.lastNotifiedFriendMessageId["frd_order"])

        assertTrue(
            tracker.markFriendSeen(
                friendshipId = "frd_order",
                lastMessageAt = latestIncoming.createdAt,
                latestMessageId = latestIncoming.id,
            ),
        )
        assertTrue(tracker.unreadFriendIds.isEmpty())

        val olderPeerMessage = FriendMessage(
            id = "fmsg_older_peer",
            friendshipId = "frd_order",
            isMine = false,
            senderName = "Minh",
            body = "Tin cũ đến trễ",
            createdAt = "2026-12-08T01:05:00.000000Z",
        )
        assertFalse(
            tracker.applyLatestFriendMessage(
                message = olderPeerMessage,
                friendshipId = "frd_order",
                lastMessageAt = olderPeerMessage.createdAt,
                activeThread = null,
            ),
        )
        assertTrue(tracker.unreadFriendIds.isEmpty())
        assertEquals("fmsg_latest", tracker.snapshot.lastNotifiedFriendMessageId["frd_order"])
        assertEquals("2026-12-08T01:10:00.000000Z", tracker.snapshot.friendLastMessageAt["frd_order"])

        val sameTimestampNewMessage = FriendMessage(
            id = "fmsg_same_ts",
            friendshipId = "frd_order",
            isMine = false,
            senderName = "Minh",
            body = "Cùng mốc thời gian",
            createdAt = "2026-12-08T01:10:00.000000Z",
        )
        assertTrue(
            tracker.applyLatestFriendMessage(
                message = sameTimestampNewMessage,
                friendshipId = "frd_order",
                lastMessageAt = sameTimestampNewMessage.createdAt,
                activeThread = null,
            ),
        )
        assertEquals(setOf("frd_order"), tracker.unreadFriendIds)
        assertEquals("fmsg_same_ts", tracker.snapshot.lastNotifiedFriendMessageId["frd_order"])
    }

    @Test
    fun caseTrackerBaselineStatusOnlySuppressionAndCounselorReply() {
        val tracker = MessageNotificationTracker()
        val initialCase = makeCase(id = "case_1", updatedAt = "2026-12-08T02:00:00.000000Z")

        val baseline = tracker.reconcileCases(listOf(initialCase), activeThread = null)
        assertTrue(baseline.changedCaseIds.isEmpty())
        assertTrue(tracker.unreadCaseIds.isEmpty())

        val statusOnlyUpdate = makeCase(id = "case_1", updatedAt = "2026-12-08T02:05:00.000000Z")
        val changedForStatus = tracker.reconcileCases(listOf(statusOnlyUpdate), activeThread = null)
        assertEquals(listOf("case_1"), changedForStatus.changedCaseIds)

        val olderCounselorMessage = CaseMessage(
            id = "msg_old",
            caseId = "case_1",
            senderRole = "counselor",
            body = "Tin nhắn cũ trước baseline",
            createdAt = "2026-12-08T01:55:00.000000Z",
        )
        assertFalse(
            tracker.applyCaseDetail(
                detail = CaseDetail(
                    caseItem = statusOnlyUpdate,
                    messages = listOf(olderCounselorMessage),
                    attachments = emptyList(),
                ),
                activeThread = null,
            ),
        )
        assertTrue(tracker.unreadCaseIds.isEmpty())

        val repliedCase = makeCase(id = "case_1", updatedAt = "2026-12-08T02:10:00.000000Z")
        val newerCounselorMessage = CaseMessage(
            id = "msg_new",
            caseId = "case_1",
            senderRole = "counselor",
            body = "Cô đã nhận được thông tin của em.",
            createdAt = "2026-12-08T02:10:00.000000Z",
        )
        assertTrue(
            tracker.applyCaseDetail(
                detail = CaseDetail(
                    caseItem = repliedCase,
                    messages = listOf(olderCounselorMessage, newerCounselorMessage),
                    attachments = emptyList(),
                ),
                activeThread = null,
            ),
        )
        assertEquals(setOf("case_1"), tracker.unreadCaseIds)

        assertFalse(
            tracker.applyCaseDetail(
                detail = CaseDetail(
                    caseItem = repliedCase,
                    messages = listOf(olderCounselorMessage, newerCounselorMessage),
                    attachments = emptyList(),
                ),
                activeThread = null,
            ),
        )

        assertTrue(
            tracker.markCaseSeen(
                caseId = "case_1",
                updatedAt = repliedCase.updatedAt,
                latestIncomingMessageId = newerCounselorMessage.id,
            ),
        )
        assertTrue(tracker.unreadCaseIds.isEmpty())

        val secondReplyCase = makeCase(id = "case_1", updatedAt = "2026-12-08T02:15:00.000000Z")
        val staffReply = CaseMessage(
            id = "msg_staff",
            caseId = "case_1",
            senderRole = "school_staff",
            body = "Phản hồi từ nhà trường",
            createdAt = "2026-12-08T02:15:00.000000Z",
        )
        assertFalse(
            tracker.applyCaseDetail(
                detail = CaseDetail(
                    caseItem = secondReplyCase,
                    messages = listOf(olderCounselorMessage, newerCounselorMessage, staffReply),
                    attachments = emptyList(),
                ),
                activeThread = MessageThreadKey.CaseThread("case_1"),
            ),
        )
        assertTrue(tracker.unreadCaseIds.isEmpty())

        val thirdReplyCase = makeCase(id = "case_1", updatedAt = "2026-12-08T02:20:00.000000Z")
        val thirdReply = CaseMessage(
            id = "msg_third",
            caseId = "case_1",
            senderRole = "counselor",
            body = "Em ổn chứ?",
            createdAt = "2026-12-08T02:20:00.000000Z",
        )
        assertTrue(
            tracker.applyCaseDetail(
                detail = CaseDetail(
                    caseItem = thirdReplyCase,
                    messages = listOf(olderCounselorMessage, newerCounselorMessage, staffReply, thirdReply),
                    attachments = emptyList(),
                ),
                activeThread = null,
            ),
        )
        assertEquals(setOf("case_1"), tracker.unreadCaseIds)

        val studentReplyCase = makeCase(id = "case_1", updatedAt = "2026-12-08T02:22:00.000000Z")
        val studentReply = CaseMessage(
            id = "msg_student",
            caseId = "case_1",
            senderRole = "student",
            body = "Em ổn rồi ạ.",
            createdAt = "2026-12-08T02:22:00.000000Z",
        )
        assertFalse(
            tracker.applyCaseDetail(
                detail = CaseDetail(
                    caseItem = studentReplyCase,
                    messages = listOf(olderCounselorMessage, newerCounselorMessage, staffReply, thirdReply, studentReply),
                    attachments = emptyList(),
                ),
                activeThread = null,
            ),
        )
        assertTrue(tracker.unreadCaseIds.isEmpty())

        val fourthReplyCase = makeCase(id = "case_1", updatedAt = "2026-12-08T02:25:00.000000Z")
        val fourthReply = CaseMessage(
            id = "msg_fourth",
            caseId = "case_1",
            senderRole = "counselor",
            body = "Có gì nhắn cô nhé.",
            createdAt = "2026-12-08T02:25:00.000000Z",
        )
        assertTrue(
            tracker.applyCaseDetail(
                detail = CaseDetail(
                    caseItem = fourthReplyCase,
                    messages = listOf(
                        olderCounselorMessage,
                        newerCounselorMessage,
                        staffReply,
                        thirdReply,
                        studentReply,
                        fourthReply,
                    ),
                    attachments = emptyList(),
                ),
                activeThread = null,
            ),
        )
        val pruned = tracker.reconcileCases(emptyList(), activeThread = null)
        assertEquals(listOf("case_1"), pruned.prunedCaseIds)
        assertTrue(tracker.unreadCaseIds.isEmpty())
    }

    @Test
    fun payloadPreservesServerTimestampAndMessageIdInRouteExtras() {
        val route = MessageNotificationRoute(
            userId = "usr_1",
            thread = MessageThreadKey.Friend("frd_42"),
        )
        val payload = MessageNotificationPayload.make(
            route = route,
            senderName = "Minh",
            messageBody = "Chào cậu",
            serverTimestamp = "2026-12-16T08:00:00Z",
            messageId = "fmsg_42",
        )
        assertEquals(route, MessageNotificationRoute.fromRouteExtras(payload.routeExtras))
        assertEquals(
            "2026-12-16T08:00:00Z",
            payload.routeExtras[MessageNotificationRoute.serverTimestampKey],
        )
        assertEquals("fmsg_42", payload.routeExtras[MessageNotificationRoute.messageIdKey])
    }

    @Test
    fun trackerRecallAndNullWatermarkMarkSeenPreserveServerWatermarks() {
        val tracker = MessageNotificationTracker()
        val firstIncoming = FriendMessage(
            id = "fmsg_1",
            friendshipId = "frd_1",
            isMine = false,
            senderName = "Minh",
            body = "Tin 1",
            createdAt = "2026-12-16T08:00:00.000000Z",
        )
        assertTrue(
            tracker.applyLatestFriendMessage(
                message = firstIncoming,
                friendshipId = "frd_1",
                lastMessageAt = firstIncoming.createdAt,
                activeThread = null,
            ),
        )
        assertEquals(setOf("frd_1"), tracker.unreadFriendIds)

        val olderRecall = tracker.applyFriendMessageRecalled(
            friendshipId = "frd_1",
            messageId = "fmsg_0",
            isLatestMessage = false,
        )
        assertFalse(olderRecall.matchesNotifiedOrLatest)
        assertFalse(olderRecall.unreadChanged)
        assertFalse(olderRecall.snapshotChanged)
        assertEquals(setOf("frd_1"), tracker.unreadFriendIds)

        val matchingRecall = tracker.applyFriendMessageRecalled(
            friendshipId = "frd_1",
            messageId = "fmsg_1",
            isLatestMessage = true,
        )
        assertTrue(matchingRecall.matchesNotifiedOrLatest)
        assertTrue(matchingRecall.unreadChanged)
        assertTrue(matchingRecall.snapshotChanged)
        assertTrue(tracker.unreadFriendIds.isEmpty())

        val secondIncoming = FriendMessage(
            id = "fmsg_2",
            friendshipId = "frd_1",
            isMine = false,
            senderName = "Minh",
            body = "Tin 2",
            createdAt = "2026-12-16T08:05:00.000000Z",
        )
        assertTrue(
            tracker.applyLatestFriendMessage(
                message = secondIncoming,
                friendshipId = "frd_1",
                lastMessageAt = secondIncoming.createdAt,
                activeThread = null,
            ),
        )
        assertTrue(
            tracker.markFriendSeen(
                friendshipId = "frd_1",
                lastMessageAt = null,
                latestMessageId = null,
            ),
        )
        assertTrue(tracker.unreadFriendIds.isEmpty())
        assertEquals(
            "2026-12-16T08:05:00.000000Z",
            tracker.snapshot.friendLastMessageAt["frd_1"],
        )

        val caseItem = makeCase(id = "case_1", updatedAt = "2026-12-16T09:00:00.000000Z")
        val caseReply = CaseMessage(
            id = "cmsg_1",
            caseId = "case_1",
            senderRole = "counselor",
            body = "Phản hồi",
            createdAt = "2026-12-16T09:00:00.000000Z",
        )
        assertTrue(
            tracker.applyCaseDetail(
                detail = CaseDetail(
                    caseItem = caseItem,
                    messages = listOf(caseReply),
                    attachments = emptyList(),
                ),
                activeThread = null,
            ),
        )
        assertTrue(
            tracker.markCaseSeen(
                caseId = "case_1",
                updatedAt = null,
                latestIncomingMessageId = "cmsg_1",
            ),
        )
        assertTrue(tracker.unreadCaseIds.isEmpty())
        assertEquals(
            "2026-12-16T09:00:00.000000Z",
            tracker.snapshot.caseUpdatedAt["case_1"],
        )
        assertEquals(
            "cmsg_1",
            tracker.snapshot.lastSeenCaseMessageId["case_1"],
        )
    }

    @Test
    fun friendRealtimeHubPrepareForStreamPreservesActiveSubscribers() = runBlocking {
        val hub = FriendRealtimeHub(dispatcher = Dispatchers.Unconfined)
        try {
            val sequenceFlow = hub.eventSequenceFlow("frd_live")
            val typingFlow = hub.isPeerTypingFlow("frd_live")
            val observedSequences = ArrayList<Int>()
            val observedTyping = ArrayList<Boolean>()

            val seqJob = launch(start = CoroutineStart.UNDISPATCHED) {
                sequenceFlow.collect { value -> observedSequences.add(value) }
            }
            val typingJob = launch(start = CoroutineStart.UNDISPATCHED) {
                typingFlow.collect { value -> observedTyping.add(value) }
            }

            hub.prepareForStream(userId = "usr_1")
            hub.handleConnected(isReconnect = false)

            hub.handleIncoming(
                event = FriendSseEvent(
                    type = "friend_typing",
                    friendshipId = "frd_live",
                    isTyping = true,
                    expiresInMs = 3_000,
                ),
                eventId = "1",
                userId = "usr_1",
            )
            yield()
            assertTrue(typingFlow.value)
            assertTrue(observedTyping.last())

            hub.handleIncoming(
                event = FriendSseEvent(
                    type = "friend_message",
                    friendshipId = "frd_live",
                    message = FriendMessage(
                        id = "fmsg_live",
                        friendshipId = "frd_live",
                        isMine = false,
                        senderName = "Minh",
                        body = "Alo",
                        createdAt = "2026-12-16T10:00:00Z",
                    ),
                ),
                eventId = "2",
                userId = "usr_1",
            )
            yield()
            assertFalse(typingFlow.value)
            assertTrue(sequenceFlow.value > 0)
            assertEquals(sequenceFlow.value, observedSequences.last())

            seqJob.cancel()
            typingJob.cancel()
        } finally {
            hub.close()
        }
    }

    @Test
    fun quickReplyBlockedWhenPasscodeLockedAndLockClearsBannerAndFriendShade() = runBlocking {
        val tempDir = Files.createTempDirectory("keben-notif-lock-test-").toFile()
        val server = MockWebServer()
        val okHttp = OkHttpClient.Builder().build()
        val centerScope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
        val soundPlayer = createSilentTestSoundPlayer()
        server.start(InetAddress.getByName("127.0.0.1"), 0)
        try {
            val api = APIClient(baseClient = okHttp)
            val dataStore = PreferenceDataStoreFactory.create(
                scope = centerScope,
                produceFile = { File(tempDir, "notif_lock.preferences_pb") },
            )
            val delivered = CopyOnWriteArrayList<MessageNotificationPayload>()
            val cancelledTags = CopyOnWriteArrayList<String>()
            val friendShadeCancels = AtomicInteger(0)
            val lockedSession = AuthSession(
                userId = "usr_locked",
                username = "hs_locked",
                name = "Học sinh",
                hasPasscode = true,
                token = "tok_locked",
                serverHost = "http://127.0.0.1:${server.port}",
            )

            val center = MessageNotificationCenter(
                dataStore = dataStore,
                apiProvider = { api },
                soundPlayer = soundPlayer,
                scope = centerScope,
                storedSessionLoader = { lockedSession },
                permissionChecker = { true },
                foregroundChecker = { true },
                notificationDeliverer = { payload, _, _, _ -> delivered.add(payload) },
                notificationTagCanceller = { tag -> cancelledTags.add(tag) },
                notificationTagAndIdCanceller = { tag, _ -> cancelledTags.add(tag) },
                friendNotificationsCanceller = { friendShadeCancels.incrementAndGet() },
            )

            val route = MessageNotificationRoute(
                userId = lockedSession.userId,
                thread = MessageThreadKey.Friend("frd_locked"),
            )

            center.handleQuickReplyAction(
                route = route,
                text = "Trả lời khi cold start",
                notificationTag = route.thread.notificationIdentifier,
                notificationId = MESSAGE_NOTIFICATION_ID,
            )
            assertEquals(0, server.requestCount)
            assertTrue(cancelledTags.contains(route.thread.notificationIdentifier))
            assertEquals(1, delivered.size)
            assertEquals("", delivered.last().title)
            assertTrue(delivered.last().body.contains("Mở khóa"))

            center.bindSession(lockedSession)
            center.ensureHydratedForSession(lockedSession.userId)
            center.setPasscodeLocked(false)
            center.handleRealtimeFriendMessage(
                message = FriendMessage(
                    id = "fmsg_visible",
                    friendshipId = "frd_locked",
                    isMine = false,
                    senderName = "Minh Anh",
                    body = "Nội dung riêng tư",
                    createdAt = "2026-12-16T08:00:00Z",
                ),
                friendshipId = "frd_locked",
                userId = lockedSession.userId,
            )
            assertTrue(center.activeBanner.value != null)

            center.setPasscodeLocked(true)
            assertNull(center.activeBanner.value)
            val deadlineMs = System.currentTimeMillis() + 2_000L
            while (friendShadeCancels.get() == 0 && System.currentTimeMillis() < deadlineMs) {
                delay(15L)
            }
            assertTrue(friendShadeCancels.get() >= 1)

            delivered.clear()
            center.handleQuickReplyAction(
                route = route,
                text = "Trả lời khi đã khóa",
                notificationTag = route.thread.notificationIdentifier,
                notificationId = MESSAGE_NOTIFICATION_ID,
            )
            assertEquals(0, server.requestCount)
            assertEquals(1, delivered.size)
            assertEquals("", delivered.last().title)
            assertTrue(delivered.last().body.contains("Mở khóa"))

            center.setPasscodeLocked(false)
            server.enqueue(
                MockResponse()
                    .setResponseCode(201)
                    .setBody(
                        """
                        {
                            "id": "fmsg_reply_ok",
                            "friendship_id": "frd_locked",
                            "is_mine": true,
                            "sender_name": "Học sinh",
                            "body": "Trả lời hợp lệ",
                            "created_at": "2026-12-16T08:05:00Z"
                        }
                        """.trimIndent(),
                    ),
            )
            center.handleQuickReplyAction(
                route = route,
                text = "Trả lời hợp lệ",
                notificationTag = route.thread.notificationIdentifier,
                notificationId = MESSAGE_NOTIFICATION_ID,
            )
            assertEquals(1, server.requestCount)
            val sentRequest = server.takeRequest(2, TimeUnit.SECONDS)
            assertEquals("POST", sentRequest?.method)
            assertEquals("/api/friends/frd_locked/messages", sentRequest?.path)
            assertTrue(center.unreadFriendIds.value.isEmpty())
        } finally {
            soundPlayer.release()
            centerScope.cancel()
            okHttp.connectionPool.evictAll()
            server.shutdown()
            tempDir.deleteRecursively()
        }
    }

    @Test
    fun coldStartQuickReplyAllowedWhenAccountHasNoPasscode() = runBlocking {
        val tempDir = Files.createTempDirectory("keben-notif-nopass-test-").toFile()
        val server = MockWebServer()
        val okHttp = OkHttpClient.Builder().build()
        val centerScope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
        val soundPlayer = createSilentTestSoundPlayer()
        server.start(InetAddress.getByName("127.0.0.1"), 0)
        try {
            val api = APIClient(baseClient = okHttp)
            val dataStore = PreferenceDataStoreFactory.create(
                scope = centerScope,
                produceFile = { File(tempDir, "notif_nopass.preferences_pb") },
            )
            val noPassSession = AuthSession(
                userId = "usr_nopass",
                username = "hs_nopass",
                name = "Học sinh",
                hasPasscode = false,
                token = "tok_nopass",
                serverHost = "http://127.0.0.1:${server.port}",
            )
            server.enqueue(
                MockResponse()
                    .setResponseCode(201)
                    .setBody(
                        """
                        {
                            "id": "fmsg_cold_ok",
                            "friendship_id": "frd_nopass",
                            "is_mine": true,
                            "sender_name": "Học sinh",
                            "body": "Chào bạn",
                            "created_at": "2026-12-16T08:10:00Z"
                        }
                        """.trimIndent(),
                    ),
            )
            val center = MessageNotificationCenter(
                dataStore = dataStore,
                apiProvider = { api },
                soundPlayer = soundPlayer,
                scope = centerScope,
                storedSessionLoader = { noPassSession },
                permissionChecker = { true },
                foregroundChecker = { true },
                notificationDeliverer = { _, _, _, _ -> },
                notificationTagCanceller = { _ -> },
                notificationTagAndIdCanceller = { _, _ -> },
                friendNotificationsCanceller = { },
            )
            val route = MessageNotificationRoute(
                userId = noPassSession.userId,
                thread = MessageThreadKey.Friend("frd_nopass"),
            )
            center.handleQuickReplyAction(
                route = route,
                text = "Chào bạn",
                notificationTag = route.thread.notificationIdentifier,
                notificationId = MESSAGE_NOTIFICATION_ID,
            )
            assertEquals(1, server.requestCount)
            val sentRequest = server.takeRequest(2, TimeUnit.SECONDS)
            assertEquals("POST", sentRequest?.method)
            assertEquals("/api/friends/frd_nopass/messages", sentRequest?.path)
        } finally {
            soundPlayer.release()
            centerScope.cancel()
            okHttp.connectionPool.evictAll()
            server.shutdown()
            tempDir.deleteRecursively()
        }
    }

    @Test
    fun accountSwitchDuringInFlightSyncAndConcurrentMutationsNeverCorruptTracker() = runBlocking {
        val tempDir = Files.createTempDirectory("keben-notif-race-test-").toFile()
        val server = MockWebServer()
        val okHttp = OkHttpClient.Builder().build()
        val centerScope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
        val soundPlayer = createSilentTestSoundPlayer()
        server.start(InetAddress.getByName("127.0.0.1"), 0)
        try {
            val api = APIClient(baseClient = okHttp)
            val dataStore = PreferenceDataStoreFactory.create(
                scope = centerScope,
                produceFile = { File(tempDir, "notif_race.preferences_pb") },
            )
            val center = MessageNotificationCenter(
                dataStore = dataStore,
                apiProvider = { api },
                soundPlayer = soundPlayer,
                scope = centerScope,
                permissionChecker = { true },
                foregroundChecker = { false },
                notificationDeliverer = { _, _, _, _ -> },
                notificationTagCanceller = {},
                notificationTagAndIdCanceller = { _, _ -> },
                friendNotificationsCanceller = {},
                allNotificationsCanceller = {},
            )

            val sessionA = AuthSession(
                userId = "usr_a",
                username = "student_a",
                name = "Student A",
                token = "tok_a",
                serverHost = "http://127.0.0.1:${server.port}",
            )
            val sessionB = AuthSession(
                userId = "usr_b",
                username = "student_b",
                name = "Student B",
                token = "tok_b",
                serverHost = "http://127.0.0.1:${server.port}",
            )

            center.bindSession(sessionA)
            center.setPasscodeLocked(false)
            center.ensureHydratedForSession(sessionA.userId)

            val friendsRequestStarted = CountDownLatch(1)
            val releaseSyncResponses = CountDownLatch(1)
            server.dispatcher = object : Dispatcher() {
                override fun dispatch(request: RecordedRequest): MockResponse {
                    return when (request.path) {
                        "/api/friends" -> {
                            friendsRequestStarted.countDown()
                            releaseSyncResponses.await(3, TimeUnit.SECONDS)
                            MockResponse()
                                .setResponseCode(200)
                                .setBody(
                                    """
                                    {
                                        "friends": [
                                            {
                                                "friendship_id": "frd_a_only",
                                                "friend_code": "FR-AAAA11",
                                                "display_name": "Friend A",
                                                "status": "accepted",
                                                "last_message_body": "Hi A",
                                                "last_message_at": "2026-12-16T08:00:00Z",
                                                "created_at": "2026-12-16T07:00:00Z",
                                                "updated_at": "2026-12-16T08:00:00Z"
                                            }
                                        ]
                                    }
                                    """.trimIndent(),
                                )
                        }

                        "/api/cases" -> {
                            releaseSyncResponses.await(3, TimeUnit.SECONDS)
                            MockResponse()
                                .setResponseCode(200)
                                .setBody("[]")
                        }

                        else -> MockResponse().setResponseCode(404)
                    }
                }
            }

            val syncJobA = async(Dispatchers.IO) {
                center.syncNow(session = sessionA, force = true, api = api)
            }
            assertTrue(friendsRequestStarted.await(3, TimeUnit.SECONDS))
            center.bindSession(sessionB)
            center.ensureHydratedForSession(sessionB.userId)
            releaseSyncResponses.countDown()

            val outcomeA = syncJobA.await()
            assertEquals(MessageSyncOutcome.Skipped, outcomeA)
            assertFalse(center.unreadFriendIds.value.contains("frd_a_only"))

            val concurrentJobs = (1..16).map { index ->
                async(Dispatchers.Default) {
                    val userForMessage = if (index % 2 == 0) sessionB.userId else sessionA.userId
                    val friendshipForMessage = if (index % 2 == 0) "frd_b_$index" else "frd_a_$index"
                    center.handleRealtimeFriendMessage(
                        message = FriendMessage(
                            id = "fmsg_$index",
                            friendshipId = friendshipForMessage,
                            isMine = false,
                            senderName = "Peer $index",
                            body = "Body $index",
                            createdAt = "2026-12-16T09:${String.format(Locale.ROOT, "%02d", index)}:00Z",
                        ),
                        friendshipId = friendshipForMessage,
                        userId = userForMessage,
                    )
                }
            }
            concurrentJobs.awaitAll()

            val finalUnread = center.unreadFriendIds.value
            assertTrue(finalUnread.all { id -> id.startsWith("frd_b_") })
            assertEquals(8, finalUnread.size)
        } finally {
            soundPlayer.release()
            centerScope.cancel()
            okHttp.connectionPool.evictAll()
            server.shutdown()
            tempDir.deleteRecursively()
        }
    }

    @Test
    fun markReadActionBlockedWhenPasscodeLockedOnColdStartAndBoundSession() = runBlocking {
        val tempDir = Files.createTempDirectory("keben-notif-markread-lock-test-").toFile()
        val server = MockWebServer()
        val okHttp = OkHttpClient.Builder().build()
        val centerScope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
        val soundPlayer = createSilentTestSoundPlayer()
        server.start(InetAddress.getByName("127.0.0.1"), 0)
        try {
            val api = APIClient(baseClient = okHttp)
            val dataStore = PreferenceDataStoreFactory.create(
                scope = centerScope,
                produceFile = { File(tempDir, "notif_markread_lock.preferences_pb") },
            )
            val cancelledTags = CopyOnWriteArrayList<String>()
            val allShadeCancels = AtomicInteger(0)
            val lockedSession = AuthSession(
                userId = "usr_mark_locked",
                username = "hs_mark_locked",
                name = "Học sinh",
                hasPasscode = true,
                token = "tok_mark_locked",
                serverHost = "http://127.0.0.1:${server.port}",
            )

            val center = MessageNotificationCenter(
                dataStore = dataStore,
                apiProvider = { api },
                soundPlayer = soundPlayer,
                scope = centerScope,
                storedSessionLoader = { lockedSession },
                permissionChecker = { true },
                foregroundChecker = { false },
                notificationDeliverer = { _, _, _, _ -> },
                notificationTagCanceller = { tag -> cancelledTags.add(tag) },
                notificationTagAndIdCanceller = { tag, _ -> cancelledTags.add(tag) },
                friendNotificationsCanceller = {},
                allNotificationsCanceller = { allShadeCancels.incrementAndGet() },
            )

            assertFalse(center.shouldAttachAuthenticatedNotificationActions())
            center.bindSession(lockedSession)
            center.ensureHydratedForSession(lockedSession.userId)
            center.setPasscodeLocked(false)
            assertTrue(center.shouldAttachAuthenticatedNotificationActions())

            center.handleRealtimeFriendMessage(
                message = FriendMessage(
                    id = "fmsg_mark_1",
                    friendshipId = "frd_mark_locked",
                    isMine = false,
                    senderName = "Minh Anh",
                    body = "Chào bạn",
                    createdAt = "2026-12-16T08:00:00Z",
                ),
                friendshipId = "frd_mark_locked",
                userId = lockedSession.userId,
            )

            server.enqueue(
                MockResponse()
                    .setResponseCode(200)
                    .setBody(
                        """
                        {
                            "case": {
                                "id": "case_mark_locked",
                                "case_code": "KB-2001",
                                "school_id": "sch_1",
                                "reporter_anon_code": "KB-ANON01",
                                "is_witness": false,
                                "category": "cyberbullying",
                                "imminent_danger": false,
                                "repeated": false,
                                "sleep_or_school_fear": false,
                                "lane": "yellow",
                                "status": "accepted",
                                "escalated_to_school": false,
                                "description": "Mô tả",
                                "flagged_unreliable": false,
                                "created_at": "2026-12-16T07:00:00Z",
                                "updated_at": "2026-12-16T08:01:00Z"
                            },
                            "messages": [
                                {
                                    "id": "cmsg_mark_1",
                                    "case_id": "case_mark_locked",
                                    "sender_role": "counselor",
                                    "body": "Cô đã xem",
                                    "created_at": "2026-12-16T08:01:00Z"
                                }
                            ],
                            "attachments": []
                        }
                        """.trimIndent(),
                    ),
            )
            center.handleRealtimeCaseEvent(
                event = CaseSseEvent(
                    type = "case_message",
                    caseId = "case_mark_locked",
                    senderRole = "counselor",
                ),
                session = lockedSession,
                api = api,
            )
            center.flushSnapshotNow()

            assertEquals(setOf("frd_mark_locked"), center.unreadFriendIds.value)
            assertEquals(setOf("case_mark_locked"), center.unreadCaseIds.value)

            val friendRoute = MessageNotificationRoute(
                userId = lockedSession.userId,
                thread = MessageThreadKey.Friend("frd_mark_locked"),
            )
            val caseRoute = MessageNotificationRoute(
                userId = lockedSession.userId,
                thread = MessageThreadKey.CaseThread("case_mark_locked"),
            )

            center.setPasscodeLocked(true)
            assertFalse(center.shouldAttachAuthenticatedNotificationActions())
            val cancelDeadlineMs = System.currentTimeMillis() + 2_000L
            while (allShadeCancels.get() == 0 && System.currentTimeMillis() < cancelDeadlineMs) {
                delay(15L)
            }
            assertTrue(allShadeCancels.get() >= 1)
            assertTrue(MessageNotificationCenter.isMessageNotificationTag(friendRoute.thread.notificationIdentifier))
            assertTrue(MessageNotificationCenter.isMessageNotificationTag(caseRoute.thread.notificationIdentifier))
            assertFalse(MessageNotificationCenter.isMessageNotificationTag("keben.daily.reminder"))
            assertFalse(MessageNotificationCenter.isMessageNotificationTag(null))

            center.handleMarkReadAction(
                route = friendRoute,
                serverTimestamp = "2026-12-16T08:00:00Z",
                messageId = "fmsg_mark_1",
                notificationTag = friendRoute.thread.notificationIdentifier,
                notificationId = MESSAGE_NOTIFICATION_ID,
            )
            center.handleMarkReadAction(
                route = caseRoute,
                serverTimestamp = "2026-12-16T08:01:00Z",
                messageId = "cmsg_mark_1",
                notificationTag = caseRoute.thread.notificationIdentifier,
                notificationId = MESSAGE_NOTIFICATION_ID,
            )
            assertEquals(setOf("frd_mark_locked"), center.unreadFriendIds.value)
            assertEquals(setOf("case_mark_locked"), center.unreadCaseIds.value)
            assertTrue(cancelledTags.contains(friendRoute.thread.notificationIdentifier))
            assertTrue(cancelledTags.contains(caseRoute.thread.notificationIdentifier))

            val coldStartCenter = MessageNotificationCenter(
                dataStore = dataStore,
                apiProvider = { api },
                soundPlayer = soundPlayer,
                scope = centerScope,
                storedSessionLoader = { lockedSession },
                permissionChecker = { true },
                foregroundChecker = { false },
                notificationDeliverer = { _, _, _, _ -> },
                notificationTagCanceller = {},
                notificationTagAndIdCanceller = { _, _ -> },
                friendNotificationsCanceller = {},
            )
            coldStartCenter.handleMarkReadAction(
                route = friendRoute,
                serverTimestamp = "2026-12-16T08:00:00Z",
                messageId = "fmsg_mark_1",
                notificationTag = friendRoute.thread.notificationIdentifier,
                notificationId = MESSAGE_NOTIFICATION_ID,
            )
            coldStartCenter.handleMarkReadAction(
                route = caseRoute,
                serverTimestamp = "2026-12-16T08:01:00Z",
                messageId = "cmsg_mark_1",
                notificationTag = caseRoute.thread.notificationIdentifier,
                notificationId = MESSAGE_NOTIFICATION_ID,
            )
            coldStartCenter.bindSession(lockedSession)
            coldStartCenter.ensureHydratedForSession(lockedSession.userId)
            assertEquals(setOf("frd_mark_locked"), coldStartCenter.unreadFriendIds.value)
            assertEquals(setOf("case_mark_locked"), coldStartCenter.unreadCaseIds.value)

            coldStartCenter.setPasscodeLocked(false)
            assertTrue(coldStartCenter.shouldAttachAuthenticatedNotificationActions())
            coldStartCenter.handleMarkReadAction(
                route = friendRoute,
                serverTimestamp = "2026-12-16T08:00:00Z",
                messageId = "fmsg_mark_1",
                notificationTag = friendRoute.thread.notificationIdentifier,
                notificationId = MESSAGE_NOTIFICATION_ID,
            )
            coldStartCenter.handleMarkReadAction(
                route = caseRoute,
                serverTimestamp = "2026-12-16T08:01:00Z",
                messageId = "cmsg_mark_1",
                notificationTag = caseRoute.thread.notificationIdentifier,
                notificationId = MESSAGE_NOTIFICATION_ID,
            )
            assertTrue(coldStartCenter.unreadFriendIds.value.isEmpty())
            assertTrue(coldStartCenter.unreadCaseIds.value.isEmpty())
        } finally {
            soundPlayer.release()
            centerScope.cancel()
            okHttp.connectionPool.evictAll()
            server.shutdown()
            tempDir.deleteRecursively()
        }
    }

    @Test
    fun passcodeLockAndSignOutRacingPresentationNeverLeakPlaintextBannerOrNotification() = runBlocking {
        val tempDir = Files.createTempDirectory("keben-notif-toctou-test-").toFile()
        val okHttp = OkHttpClient.Builder().build()
        val centerScope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
        val soundPlayer = createSilentTestSoundPlayer()
        try {
            val api = APIClient(baseClient = okHttp)
            val dataStore = PreferenceDataStoreFactory.create(
                scope = centerScope,
                produceFile = { File(tempDir, "notif_toctou.preferences_pb") },
            )
            val delivered = CopyOnWriteArrayList<MessageNotificationPayload>()
            val eventOrder = CopyOnWriteArrayList<String>()
            val foregroundGate = AtomicReference<Pair<CountDownLatch, CountDownLatch>?>(null)
            val delivererGate = AtomicReference<Pair<CountDownLatch, CountDownLatch>?>(null)
            val cancelSignal = AtomicReference<CountDownLatch?>(null)

            val center = MessageNotificationCenter(
                dataStore = dataStore,
                apiProvider = { api },
                soundPlayer = soundPlayer,
                scope = centerScope,
                permissionChecker = { true },
                foregroundChecker = {
                    foregroundGate.get()?.let { (entered, release) ->
                        entered.countDown()
                        release.await(3, TimeUnit.SECONDS)
                    }
                    true
                },
                notificationDeliverer = { payload, _, _, _ ->
                    delivered.add(payload)
                    eventOrder.add("deliver")
                    delivererGate.get()?.let { (entered, release) ->
                        entered.countDown()
                        release.await(3, TimeUnit.SECONDS)
                    }
                },
                notificationTagCanceller = {},
                notificationTagAndIdCanceller = { _, _ -> },
                allNotificationsCanceller = {
                    eventOrder.add("cancel")
                    cancelSignal.get()?.countDown()
                },
            )

            val session = AuthSession(
                userId = "usr_toctou",
                username = "hs_toctou",
                name = "Học sinh",
                hasPasscode = true,
                token = "tok_toctou",
                serverHost = "http://127.0.0.1:8080",
            )
            center.bindSession(session)
            center.ensureHydratedForSession(session.userId)
            center.setPasscodeLocked(false)

            val lockEntered = CountDownLatch(1)
            val lockRelease = CountDownLatch(1)
            val lockCancelled = CountDownLatch(1)
            foregroundGate.set(lockEntered to lockRelease)
            cancelSignal.set(lockCancelled)

            val lockRaceJob = async(Dispatchers.Default) {
                center.handleRealtimeFriendMessage(
                    message = FriendMessage(
                        id = "fmsg_lock_race",
                        friendshipId = "frd_toctou",
                        isMine = false,
                        senderName = "Minh Anh",
                        body = "Nội dung nhạy cảm trước khi khóa",
                        createdAt = "2026-12-16T08:00:00Z",
                    ),
                    friendshipId = "frd_toctou",
                    userId = session.userId,
                )
            }
            assertTrue(lockEntered.await(3, TimeUnit.SECONDS))
            center.setPasscodeLocked(true)
            assertTrue(lockCancelled.await(3, TimeUnit.SECONDS))
            lockRelease.countDown()
            lockRaceJob.await()

            assertNull(center.activeBanner.value)
            assertTrue(delivered.isEmpty())

            foregroundGate.set(null)
            delivered.clear()
            eventOrder.clear()
            center.setPasscodeLocked(false)

            val delivererEntered = CountDownLatch(1)
            val delivererRelease = CountDownLatch(1)
            val midDeliveryCancel = CountDownLatch(1)
            delivererGate.set(delivererEntered to delivererRelease)
            cancelSignal.set(midDeliveryCancel)

            val midDeliveryJob = async(Dispatchers.Default) {
                center.handleRealtimeFriendMessage(
                    message = FriendMessage(
                        id = "fmsg_mutex_race",
                        friendshipId = "frd_toctou",
                        isMine = false,
                        senderName = "Minh Anh",
                        body = "Tin nhắn đang hiển thị khi khóa",
                        createdAt = "2026-12-16T08:01:00Z",
                    ),
                    friendshipId = "frd_toctou",
                    userId = session.userId,
                )
            }
            assertTrue(delivererEntered.await(3, TimeUnit.SECONDS))
            center.setPasscodeLocked(true)
            assertNull(center.activeBanner.value)
            assertFalse(midDeliveryCancel.await(150, TimeUnit.MILLISECONDS))
            delivererRelease.countDown()
            midDeliveryJob.await()
            assertTrue(midDeliveryCancel.await(3, TimeUnit.SECONDS))
            assertEquals(listOf("deliver", "cancel"), eventOrder.toList())

            delivererGate.set(null)
            delivered.clear()
            center.setPasscodeLocked(false)

            val discreetEntered = CountDownLatch(1)
            val discreetRelease = CountDownLatch(1)
            foregroundGate.set(discreetEntered to discreetRelease)

            val discreetRaceJob = async(Dispatchers.Default) {
                center.handleRealtimeFriendMessage(
                    message = FriendMessage(
                        id = "fmsg_discreet_race",
                        friendshipId = "frd_toctou",
                        isMine = false,
                        senderName = "Minh Anh",
                        body = "Nội dung cần ẩn khi bật kín đáo",
                        createdAt = "2026-12-16T08:02:00Z",
                    ),
                    friendshipId = "frd_toctou",
                    userId = session.userId,
                )
            }
            assertTrue(discreetEntered.await(3, TimeUnit.SECONDS))
            center.syncUserPreferences(UserPreferences(discreetNotifications = true))
            discreetRelease.countDown()
            discreetRaceJob.await()

            val redactedBanner = center.activeBanner.value
            assertTrue(redactedBanner != null)
            assertEquals("Kề Bên", redactedBanner?.title)
            assertEquals(MessageNotificationPayload.discreetFriendBody, redactedBanner?.body)
            assertEquals(1, delivered.size)
            assertEquals("", delivered.last().title)
            assertEquals(MessageNotificationPayload.discreetFriendBody, delivered.last().body)

            delivered.clear()
            center.syncUserPreferences(UserPreferences(discreetNotifications = false))
            val signOutEntered = CountDownLatch(1)
            val signOutRelease = CountDownLatch(1)
            val signOutCancelled = CountDownLatch(1)
            foregroundGate.set(signOutEntered to signOutRelease)
            cancelSignal.set(signOutCancelled)

            val signOutRaceJob = async(Dispatchers.Default) {
                center.handleRealtimeFriendMessage(
                    message = FriendMessage(
                        id = "fmsg_signout_race",
                        friendshipId = "frd_toctou",
                        isMine = false,
                        senderName = "Minh Anh",
                        body = "Nội dung sau khi đăng xuất",
                        createdAt = "2026-12-16T08:03:00Z",
                    ),
                    friendshipId = "frd_toctou",
                    userId = session.userId,
                )
            }
            assertTrue(signOutEntered.await(3, TimeUnit.SECONDS))
            center.clearForSignOut(session.userId)
            assertTrue(signOutCancelled.await(3, TimeUnit.SECONDS))
            signOutRelease.countDown()
            signOutRaceJob.await()

            assertNull(center.activeBanner.value)
            assertTrue(delivered.isEmpty())
        } finally {
            soundPlayer.release()
            centerScope.cancel()
            okHttp.connectionPool.evictAll()
            tempDir.deleteRecursively()
        }
    }

    @Test
    fun inAppTrackingWorksWhenOsPermissionDeniedAndDiscreetModeStripsActions() = runBlocking {
        val tempDir = Files.createTempDirectory("keben-notif-inapp-discreet-test-").toFile()
        val server = MockWebServer()
        val okHttp = OkHttpClient.Builder().build()
        val centerScope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
        val soundPlayer = createSilentTestSoundPlayer()
        server.start(InetAddress.getByName("127.0.0.1"), 0)
        try {
            val api = APIClient(baseClient = okHttp)
            val dataStore = PreferenceDataStoreFactory.create(
                scope = centerScope,
                produceFile = { File(tempDir, "notif_inapp_discreet.preferences_pb") },
            )
            val deliveredDenied = CopyOnWriteArrayList<MessageNotificationPayload>()
            val deniedCenter = MessageNotificationCenter(
                dataStore = dataStore,
                apiProvider = { api },
                soundPlayer = soundPlayer,
                scope = centerScope,
                permissionChecker = { false },
                foregroundChecker = { true },
                notificationDeliverer = { payload, _, _, _ -> deliveredDenied.add(payload) },
                notificationTagCanceller = {},
                notificationTagAndIdCanceller = { _, _ -> },
                allNotificationsCanceller = {},
            )

            val session = AuthSession(
                userId = "usr_denied",
                username = "hs_denied",
                name = "Học sinh",
                token = "tok_denied",
                serverHost = "http://127.0.0.1:${server.port}",
            )
            deniedCenter.bindSession(session)
            deniedCenter.ensureHydratedForSession(session.userId)
            deniedCenter.setPasscodeLocked(false)

            assertFalse(deniedCenter.isEnabled.value)
            assertTrue(deniedCenter.isInAppTrackingEnabled.value)
            val coordinator = deniedCenter.asAppNotificationCoordinator()
            assertFalse(coordinator.isEnabled)
            assertTrue(coordinator.isInAppTrackingEnabled)

            deniedCenter.handleRealtimeFriendMessage(
                message = FriendMessage(
                    id = "fmsg_denied_1",
                    friendshipId = "frd_denied",
                    isMine = false,
                    senderName = "Lan Anh",
                    body = "Chào bạn nhé",
                    createdAt = "2026-12-16T08:00:00Z",
                ),
                friendshipId = "frd_denied",
                userId = session.userId,
            )

            assertEquals(setOf("frd_denied"), deniedCenter.unreadFriendIds.value)
            assertEquals("Lan Anh", deniedCenter.activeBanner.value?.title)
            assertEquals("Chào bạn nhé", deniedCenter.activeBanner.value?.body)
            assertTrue(deliveredDenied.isEmpty())

            deniedCenter.setNotificationsEnabled(enabled = false, session = session)
            assertFalse(deniedCenter.isEnabled.value)
            assertFalse(deniedCenter.isInAppTrackingEnabled.value)
            assertTrue(deniedCenter.unreadFriendIds.value.isEmpty())
            assertNull(deniedCenter.activeBanner.value)

            val discreetDataStore = PreferenceDataStoreFactory.create(
                scope = centerScope,
                produceFile = { File(tempDir, "notif_discreet_actions.preferences_pb") },
            )
            val deliveredDiscreet = CopyOnWriteArrayList<MessageNotificationPayload>()
            val discreetCenter = MessageNotificationCenter(
                dataStore = discreetDataStore,
                apiProvider = { api },
                soundPlayer = soundPlayer,
                scope = centerScope,
                permissionChecker = { true },
                foregroundChecker = { false },
                notificationDeliverer = { payload, _, _, _ -> deliveredDiscreet.add(payload) },
                notificationTagCanceller = {},
                notificationTagAndIdCanceller = { _, _ -> },
                allNotificationsCanceller = {},
            )

            val discreetSession = session.copy(
                userId = "usr_discreet",
                prefs = UserPreferences(discreetNotifications = true),
            )
            discreetCenter.bindSession(discreetSession)
            discreetCenter.ensureHydratedForSession(discreetSession.userId)
            discreetCenter.setPasscodeLocked(false)

            assertFalse(discreetCenter.shouldAttachAuthenticatedNotificationActions())
            discreetCenter.handleRealtimeFriendMessage(
                message = FriendMessage(
                    id = "fmsg_discreet_1",
                    friendshipId = "frd_discreet",
                    isMine = false,
                    senderName = "Minh Anh",
                    body = "Nội dung nhạy cảm",
                    createdAt = "2026-12-16T09:00:00Z",
                ),
                friendshipId = "frd_discreet",
                userId = discreetSession.userId,
            )

            assertEquals(1, deliveredDiscreet.size)
            assertEquals(
                MessageNotificationPayload.discreetMessageCategoryIdentifier,
                deliveredDiscreet.first().categoryIdentifier,
            )
            assertEquals("", deliveredDiscreet.first().title)
            assertEquals(MessageNotificationPayload.discreetFriendBody, deliveredDiscreet.first().body)
            assertFalse(discreetCenter.shouldAttachAuthenticatedNotificationActions(deliveredDiscreet.first()))

            discreetCenter.syncUserPreferences(UserPreferences(discreetNotifications = false))
            assertTrue(discreetCenter.shouldAttachAuthenticatedNotificationActions())
            assertFalse(discreetCenter.shouldAttachAuthenticatedNotificationActions(deliveredDiscreet.first()))
        } finally {
            soundPlayer.release()
            centerScope.cancel()
            okHttp.connectionPool.evictAll()
            server.shutdown()
            tempDir.deleteRecursively()
        }
    }

    @Test
    fun encryptedNotificationSnapshotMigratesFromDataStoreAndClearsOnSignOut() = runBlocking {
        val tempDir = Files.createTempDirectory("keben-notif-encrypted-snapshot-").toFile()
        val okHttp = OkHttpClient.Builder().build()
        val centerScope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
        val soundPlayer = createSilentTestSoundPlayer()
        val memorySecureStore = object : SecureKeyValueStore {
            private val lock = Any()
            private val items = HashMap<String, ByteArray>()

            override fun loadItem(service: String, account: String): ByteArray? =
                synchronized(lock) { items["$service|$account"]?.copyOf() }

            override fun saveItem(data: ByteArray, service: String, account: String) {
                synchronized(lock) { items["$service|$account"] = data.copyOf() }
            }

            override fun deleteItem(service: String, account: String) {
                synchronized(lock) { items.remove("$service|$account") }
            }
        }
        try {
            val api = APIClient(baseClient = okHttp)
            val dataStore = PreferenceDataStoreFactory.create(
                scope = centerScope,
                produceFile = { File(tempDir, "notif_migrate.preferences_pb") },
            )
            val userId = "usr_mig_notif"
            val legacyKey = stringPreferencesKey("keben.msg.snapshot.$userId")
            val legacySnapshot = MessageNotificationSnapshot(
                hasFriendsBaseline = true,
                unreadFriendIds = setOf("frd_migrated_1"),
                unreadCaseIds = setOf("case_migrated_1"),
            )
            dataStore.edit { prefs ->
                prefs[legacyKey] = KeBenJson.encodeToString(
                    MessageNotificationSnapshot.serializer(),
                    legacySnapshot,
                )
            }

            val center = MessageNotificationCenter(
                dataStore = dataStore,
                apiProvider = { api },
                soundPlayer = soundPlayer,
                scope = centerScope,
                secureStore = memorySecureStore,
                permissionChecker = { true },
                foregroundChecker = { true },
                notificationDeliverer = { _, _, _, _ -> },
                notificationTagCanceller = {},
                notificationTagAndIdCanceller = { _, _ -> },
                allNotificationsCanceller = {},
            )

            val session = AuthSession(
                userId = userId,
                username = "hs_mig",
                name = "Học sinh",
                token = "tok_mig",
                serverHost = "http://127.0.0.1:8080",
            )
            center.bindSession(session)
            center.ensureHydratedForSession(userId)

            assertEquals(setOf("frd_migrated_1"), center.unreadFriendIds.value)
            assertEquals(setOf("case_migrated_1"), center.unreadCaseIds.value)
            assertNull(dataStore.data.first()[legacyKey])
            val encryptedEntry = memorySecureStore.loadItem(
                MessageNotificationCenter.NOTIFICATION_KEYSTORE_SERVICE,
                MessageNotificationCenter.snapshotAccount(userId),
            )
            assertTrue(encryptedEntry != null && encryptedEntry.isNotEmpty())

            center.clearForSignOut(userId)
            var cleared = false
            repeat(40) {
                if (
                    memorySecureStore.loadItem(
                        MessageNotificationCenter.NOTIFICATION_KEYSTORE_SERVICE,
                        MessageNotificationCenter.snapshotAccount(userId),
                    ) == null
                ) {
                    cleared = true
                    return@repeat
                }
                delay(25L)
            }
            assertTrue(cleared)
        } finally {
            soundPlayer.release()
            centerScope.cancel()
            okHttp.connectionPool.evictAll()
            tempDir.deleteRecursively()
        }
    }

    @Test
    fun notificationIntentRequiresValidInstallNonce() = runBlocking {
        val tempDir = Files.createTempDirectory("keben-notif-nonce-").toFile()
        val okHttp = OkHttpClient.Builder().build()
        val centerScope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
        val soundPlayer = createSilentTestSoundPlayer()
        val memorySecureStore = object : SecureKeyValueStore {
            private val lock = Any()
            private val items = HashMap<String, ByteArray>()

            override fun loadItem(service: String, account: String): ByteArray? =
                synchronized(lock) { items["$service|$account"]?.copyOf() }

            override fun saveItem(data: ByteArray, service: String, account: String) {
                synchronized(lock) { items["$service|$account"] = data.copyOf() }
            }

            override fun deleteItem(service: String, account: String) {
                synchronized(lock) { items.remove("$service|$account") }
            }
        }
        try {
            val api = APIClient(baseClient = okHttp)
            val dataStore = PreferenceDataStoreFactory.create(
                scope = centerScope,
                produceFile = { File(tempDir, "notif_nonce.preferences_pb") },
            )
            val center = MessageNotificationCenter(
                dataStore = dataStore,
                apiProvider = { api },
                soundPlayer = soundPlayer,
                scope = centerScope,
                secureStore = memorySecureStore,
            )
            val route = MessageNotificationRoute(
                userId = "usr_1",
                thread = MessageThreadKey.Friend("frd_1"),
            )

            assertFalse(center.handleNotificationRouteWithNonce(route, nonceCandidate = null))
            assertFalse(center.handleNotificationRouteWithNonce(route, nonceCandidate = "forged-nonce"))
            assertNull(center.pendingRoute.value)

            val issuedNonce = requireNotNull(center.getOrCreateIntentNonce())
            assertTrue(issuedNonce.length >= 32)
            assertFalse(center.handleNotificationRouteWithNonce(route, nonceCandidate = "${issuedNonce}x"))
            assertNull(center.pendingRoute.value)

            assertTrue(center.handleNotificationRouteWithNonce(route, nonceCandidate = issuedNonce))
            assertEquals(route, center.pendingRoute.value)
        } finally {
            soundPlayer.release()
            centerScope.cancel()
            okHttp.connectionPool.evictAll()
            tempDir.deleteRecursively()
        }
    }

    private fun createSilentTestSoundPlayer(): NotificationSoundPlayer {
        return NotificationSoundPlayer(
            appContext = null,
            clockElapsedMs = { 0L },
            isRingerNormalProvider = { false },
            backendFactory = { null },
            injectedExecutor = { runnable -> runnable.run() },
        )
    }

    private fun makeFriend(id: String, lastMessageAt: String?): FriendEntry {
        return FriendEntry(
            friendshipId = id,
            friendCode = "FR-TEST1234",
            displayName = "Minh",
            status = "accepted",
            direction = null,
            lastMessageBody = "Xin chào",
            lastMessageAt = lastMessageAt,
            createdAt = "2026-12-08T00:00:00.000000Z",
            updatedAt = lastMessageAt ?: "2026-12-08T00:00:00.000000Z",
        )
    }

    private fun makeCase(id: String, updatedAt: String): CaseItem {
        return CaseItem(
            id = id,
            caseCode = "KB-1001",
            schoolId = "sch_1",
            reporterAnonCode = "KB-ANON01",
            isWitness = false,
            category = CaseCategory.CYBERBULLYING,
            imminentDanger = false,
            repeated = false,
            sleepOrSchoolFear = false,
            lane = CaseLane.YELLOW,
            status = CaseStatus.ACCEPTED,
            assignedTo = null,
            escalatedToSchool = false,
            description = "Mô tả",
            incidentLocation = null,
            occurredAt = null,
            slaDueAt = null,
            resolutionNote = null,
            flaggedUnreliable = false,
            createdAt = "2026-12-08T00:00:00.000000Z",
            updatedAt = updatedAt,
            closedAt = null,
        )
    }
}
