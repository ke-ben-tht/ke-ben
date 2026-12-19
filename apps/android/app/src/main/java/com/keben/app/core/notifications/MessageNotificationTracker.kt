package com.keben.app.core.notifications

import com.keben.app.core.models.CaseDetail
import com.keben.app.core.models.CaseItem
import com.keben.app.core.models.CaseTextFormat
import com.keben.app.core.models.FriendEntry
import com.keben.app.core.models.FriendMessage
import java.text.BreakIterator
import java.util.Collections
import java.util.Locale
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable

@Serializable
sealed class MessageThreadKey {
    abstract val kindRawValue: String
    abstract val targetId: String

    val notificationIdentifier: String
        get() = "$messageNotificationPrefix$kindRawValue.$targetId"

    @Serializable
    @SerialName("friend")
    data class Friend(
        @SerialName("friendship_id")
        val friendshipId: String,
    ) : MessageThreadKey() {
        override val kindRawValue: String
            get() = kindFriend

        override val targetId: String
            get() = friendshipId
    }

    @Serializable
    @SerialName("case")
    data class CaseThread(
        @SerialName("case_id")
        val caseId: String,
    ) : MessageThreadKey() {
        override val kindRawValue: String
            get() = kindCase

        override val targetId: String
            get() = caseId
    }

    companion object {
        const val messageNotificationPrefix: String = "keben.msg."
        const val kindFriend: String = "friend"
        const val kindCase: String = "case"
    }
}

@Serializable
data class MessageNotificationRoute(
    val userId: String,
    val thread: MessageThreadKey,
) {
    val routeExtras: Map<String, String>
        get() = mapOf(
            kindKey to thread.kindRawValue,
            targetIdKey to thread.targetId,
            userIdKey to userId,
        )

    companion object {
        const val kindKey: String = "keben_notif_kind"
        const val targetIdKey: String = "keben_notif_target_id"
        const val userIdKey: String = "keben_notif_user_id"
        const val serverTimestampKey: String = "keben_notif_server_ts"
        const val messageIdKey: String = "keben_notif_msg_id"

        fun fromRouteExtras(routeExtras: Map<String, Any?>): MessageNotificationRoute? {
            val kind = routeExtras[kindKey] as? String ?: return null
            val rawTargetId = routeExtras[targetIdKey] as? String ?: return null
            val rawUserId = routeExtras[userIdKey] as? String ?: return null
            val targetId = trimWhitespace(rawTargetId)
            val userId = trimWhitespace(rawUserId)
            if (targetId.isEmpty() || userId.isEmpty()) {
                return null
            }
            val thread = when (kind) {
                MessageThreadKey.kindFriend -> MessageThreadKey.Friend(targetId)
                MessageThreadKey.kindCase -> MessageThreadKey.CaseThread(targetId)
                else -> return null
            }
            return MessageNotificationRoute(
                userId = userId,
                thread = thread,
            )
        }
    }
}

data class MessageNotificationPayload(
    val identifier: String,
    val threadIdentifier: String,
    val categoryIdentifier: String,
    val title: String,
    val body: String,
    val routeExtras: Map<String, String>,
) {
    companion object {
        const val messageCategoryIdentifier: String = "keben.message"
        const val discreetMessageCategoryIdentifier: String = "keben.message.discreet"
        const val caseCategoryIdentifier: String = "keben.case"
        const val replyActionIdentifier: String = "keben.action.reply"
        const val markReadActionIdentifier: String = "keben.action.mark_read"
        const val discreetFriendBody: String = "Bạn có tin nhắn mới."
        const val discreetCaseBody: String = "Bạn có phản hồi mới."
        const val recalledFriendBody: String = "Đã thu hồi một tin nhắn."
        const val emptyFriendBody: String = "Đã gửi một tin nhắn mới."
        const val defaultFriendTitle: String = "Bạn bè"
        const val maxBodyCharacters: Int = 140

        fun make(
            route: MessageNotificationRoute,
            senderName: String? = null,
            messageBody: String? = null,
            isRecalled: Boolean = false,
            isDiscreet: Boolean = false,
            serverTimestamp: String? = null,
            messageId: String? = null,
        ): MessageNotificationPayload {
            val identifier = route.thread.notificationIdentifier
            val categoryIdentifier: String
            val title: String
            val body: String

            when (route.thread) {
                is MessageThreadKey.Friend -> {
                    categoryIdentifier = if (isDiscreet) {
                        discreetMessageCategoryIdentifier
                    } else {
                        messageCategoryIdentifier
                    }
                    val cleanSender = trimWhitespace(senderName)
                    val cleanBody = trimWhitespace(messageBody)
                    if (isDiscreet || (cleanSender.isEmpty() && cleanBody.isEmpty())) {
                        title = ""
                        body = discreetFriendBody
                    } else {
                        title = cleanSender.ifEmpty { defaultFriendTitle }
                        body = when {
                            isRecalled -> recalledFriendBody
                            cleanBody.isEmpty() -> emptyFriendBody
                            else -> truncateCharacters(cleanBody, maxBodyCharacters)
                        }
                    }
                }

                is MessageThreadKey.CaseThread -> {
                    categoryIdentifier = if (isDiscreet) {
                        discreetMessageCategoryIdentifier
                    } else {
                        caseCategoryIdentifier
                    }
                    title = ""
                    body = discreetCaseBody
                }
            }

            val extras = LinkedHashMap<String, String>(route.routeExtras.size + 2)
            extras.putAll(route.routeExtras)
            val cleanTimestamp = nonEmptyOrNull(serverTimestamp)
            if (cleanTimestamp != null) {
                extras[MessageNotificationRoute.serverTimestampKey] = cleanTimestamp
            }
            val cleanMessageId = nonEmptyOrNull(messageId)
            if (cleanMessageId != null) {
                extras[MessageNotificationRoute.messageIdKey] = cleanMessageId
            }

            return MessageNotificationPayload(
                identifier = identifier,
                threadIdentifier = identifier,
                categoryIdentifier = categoryIdentifier,
                title = title,
                body = body,
                routeExtras = Collections.unmodifiableMap(extras),
            )
        }
    }
}

@Serializable
data class MessageNotificationSnapshot(
    @SerialName("has_friends_baseline")
    val hasFriendsBaseline: Boolean = false,
    @SerialName("has_cases_baseline")
    val hasCasesBaseline: Boolean = false,
    @SerialName("friend_last_message_at")
    val friendLastMessageAt: Map<String, String> = emptyMap(),
    @SerialName("last_notified_friend_message_id")
    val lastNotifiedFriendMessageId: Map<String, String> = emptyMap(),
    @SerialName("unread_friend_ids")
    val unreadFriendIds: Set<String> = emptySet(),
    @SerialName("case_updated_at")
    val caseUpdatedAt: Map<String, String> = emptyMap(),
    @SerialName("last_seen_case_message_id")
    val lastSeenCaseMessageId: Map<String, String> = emptyMap(),
    @SerialName("last_notified_case_message_id")
    val lastNotifiedCaseMessageId: Map<String, String> = emptyMap(),
    @SerialName("unread_case_ids")
    val unreadCaseIds: Set<String> = emptySet(),
)

data class FriendReconcileResult(
    val changedFriendIds: List<String>,
    val prunedFriendIds: List<String>,
)

data class FriendRecallResult(
    val matchesNotifiedOrLatest: Boolean,
    val unreadChanged: Boolean,
    val snapshotChanged: Boolean,
)

data class CaseReconcileResult(
    val changedCaseIds: List<String>,
    val prunedCaseIds: List<String>,
)

class MessageNotificationTracker(
    snapshot: MessageNotificationSnapshot = MessageNotificationSnapshot(),
) {
    private val stateLock = Any()

    private var currentSnapshot: MessageNotificationSnapshot = freezeSnapshot(snapshot)

    val snapshot: MessageNotificationSnapshot
        get() = synchronized(stateLock) { currentSnapshot }

    val unreadFriendIds: Set<String>
        get() = synchronized(stateLock) { currentSnapshot.unreadFriendIds }

    val unreadCaseIds: Set<String>
        get() = synchronized(stateLock) { currentSnapshot.unreadCaseIds }

    val totalUnreadCount: Int
        get() = synchronized(stateLock) {
            currentSnapshot.unreadFriendIds.size + currentSnapshot.unreadCaseIds.size
        }

    fun reconcileFriends(
        friends: List<FriendEntry>,
        activeThread: MessageThreadKey? = null,
    ): FriendReconcileResult = synchronized(stateLock) {
        val current = currentSnapshot
        val activeIds = HashSet<String>(friends.size)
        for (entry in friends) {
            if (entry.status == acceptedFriendStatus) {
                activeIds.add(entry.friendshipId)
            }
        }

        var pruned: ArrayList<String>? = null
        var prunedSeen: HashSet<String>? = null

        fun collectPruned(id: String) {
            if (id !in activeIds) {
                val seen = prunedSeen ?: HashSet<String>().also { prunedSeen = it }
                if (seen.add(id)) {
                    val list = pruned ?: ArrayList<String>().also { pruned = it }
                    list.add(id)
                }
            }
        }

        for (id in current.friendLastMessageAt.keys) {
            collectPruned(id)
        }
        for (id in current.lastNotifiedFriendMessageId.keys) {
            collectPruned(id)
        }
        for (id in current.unreadFriendIds) {
            collectPruned(id)
        }

        var nextFriendLastMessageAt: LinkedHashMap<String, String>? = null
        var nextLastNotifiedFriendMessageId: LinkedHashMap<String, String>? = null
        var nextUnreadFriendIds: LinkedHashSet<String>? = null

        val prunedList = pruned
        if (prunedList != null) {
            for (removedId in prunedList) {
                if (removedId in (nextFriendLastMessageAt ?: current.friendLastMessageAt)) {
                    val map = nextFriendLastMessageAt
                        ?: LinkedHashMap(current.friendLastMessageAt).also { nextFriendLastMessageAt = it }
                    map.remove(removedId)
                }
                if (removedId in (nextLastNotifiedFriendMessageId ?: current.lastNotifiedFriendMessageId)) {
                    val map = nextLastNotifiedFriendMessageId
                        ?: LinkedHashMap(current.lastNotifiedFriendMessageId).also {
                            nextLastNotifiedFriendMessageId = it
                        }
                    map.remove(removedId)
                }
                if (removedId in (nextUnreadFriendIds ?: current.unreadFriendIds)) {
                    val set = nextUnreadFriendIds
                        ?: LinkedHashSet(current.unreadFriendIds).also { nextUnreadFriendIds = it }
                    set.remove(removedId)
                }
            }
        }

        if (!current.hasFriendsBaseline) {
            for (entry in friends) {
                if (entry.status != acceptedFriendStatus) {
                    continue
                }
                val lastAt = nonEmptyOrNull(entry.lastMessageAt) ?: continue
                val currentMap = nextFriendLastMessageAt ?: current.friendLastMessageAt
                if (currentMap[entry.friendshipId] != lastAt) {
                    val map = nextFriendLastMessageAt
                        ?: LinkedHashMap(current.friendLastMessageAt).also { nextFriendLastMessageAt = it }
                    map[entry.friendshipId] = lastAt
                }
            }
            currentSnapshot = current.copy(
                hasFriendsBaseline = true,
                friendLastMessageAt = nextFriendLastMessageAt?.let(Collections::unmodifiableMap)
                    ?: current.friendLastMessageAt,
                lastNotifiedFriendMessageId = nextLastNotifiedFriendMessageId?.let(Collections::unmodifiableMap)
                    ?: current.lastNotifiedFriendMessageId,
                unreadFriendIds = nextUnreadFriendIds?.let(Collections::unmodifiableSet)
                    ?: current.unreadFriendIds,
            )
            return@synchronized FriendReconcileResult(
                changedFriendIds = emptyList(),
                prunedFriendIds = pruned ?: emptyList(),
            )
        }

        val activeFriendId = (activeThread as? MessageThreadKey.Friend)?.friendshipId
        var changedIds: LinkedHashSet<String>? = null
        for (entry in friends) {
            if (entry.status != acceptedFriendStatus) {
                continue
            }
            val friendshipId = entry.friendshipId
            val lastAt = nonEmptyOrNull(entry.lastMessageAt) ?: continue
            val currentMap = nextFriendLastMessageAt ?: current.friendLastMessageAt
            if (!isNewerTimestamp(lastAt, currentMap[friendshipId])) {
                continue
            }
            if (activeFriendId == friendshipId) {
                val map = nextFriendLastMessageAt
                    ?: LinkedHashMap(current.friendLastMessageAt).also { nextFriendLastMessageAt = it }
                map[friendshipId] = lastAt
                if (friendshipId in (nextUnreadFriendIds ?: current.unreadFriendIds)) {
                    val set = nextUnreadFriendIds
                        ?: LinkedHashSet(current.unreadFriendIds).also { nextUnreadFriendIds = it }
                    set.remove(friendshipId)
                }
                continue
            }
            val ids = changedIds ?: LinkedHashSet<String>().also { changedIds = it }
            ids.add(friendshipId)
        }

        if (
            nextFriendLastMessageAt != null ||
            nextLastNotifiedFriendMessageId != null ||
            nextUnreadFriendIds != null
        ) {
            currentSnapshot = current.copy(
                friendLastMessageAt = nextFriendLastMessageAt?.let(Collections::unmodifiableMap)
                    ?: current.friendLastMessageAt,
                lastNotifiedFriendMessageId = nextLastNotifiedFriendMessageId?.let(Collections::unmodifiableMap)
                    ?: current.lastNotifiedFriendMessageId,
                unreadFriendIds = nextUnreadFriendIds?.let(Collections::unmodifiableSet)
                    ?: current.unreadFriendIds,
            )
        }

        FriendReconcileResult(
            changedFriendIds = changedIds?.toList() ?: emptyList(),
            prunedFriendIds = pruned ?: emptyList(),
        )
    }

    fun applyLatestFriendMessage(
        message: FriendMessage?,
        friendshipId: String,
        lastMessageAt: String? = message?.createdAt,
        activeThread: MessageThreadKey? = null,
    ): Boolean = synchronized(stateLock) {
        val current = currentSnapshot
        val existingWatermark = current.friendLastMessageAt[friendshipId]
        var nextFriendLastMessageAt: LinkedHashMap<String, String>? = null
        var nextLastNotifiedFriendMessageId: LinkedHashMap<String, String>? = null
        var nextUnreadFriendIds: LinkedHashSet<String>? = null

        val watermark = nonEmptyOrNull(lastMessageAt) ?: nonEmptyOrNull(message?.createdAt)
        if (watermark != null && isNewerTimestamp(watermark, existingWatermark)) {
            nextFriendLastMessageAt = LinkedHashMap(current.friendLastMessageAt).apply {
                put(friendshipId, watermark)
            }
        }

        if (message == null) {
            if (nextFriendLastMessageAt != null) {
                currentSnapshot = current.copy(
                    friendLastMessageAt = Collections.unmodifiableMap(nextFriendLastMessageAt),
                )
            }
            return@synchronized false
        }

        val messageTimestamp = nonEmptyOrNull(message.createdAt)
        if (
            existingWatermark != null &&
            messageTimestamp != null &&
            isNewerTimestamp(existingWatermark, messageTimestamp)
        ) {
            if (nextFriendLastMessageAt != null) {
                currentSnapshot = current.copy(
                    friendLastMessageAt = Collections.unmodifiableMap(nextFriendLastMessageAt),
                )
            }
            return@synchronized false
        }

        val isActiveFriendThread =
            activeThread is MessageThreadKey.Friend && activeThread.friendshipId == friendshipId
        if (message.isMine || message.recalled || isActiveFriendThread) {
            if (current.lastNotifiedFriendMessageId[friendshipId] != message.id) {
                nextLastNotifiedFriendMessageId = LinkedHashMap(current.lastNotifiedFriendMessageId).apply {
                    put(friendshipId, message.id)
                }
            }
            if (friendshipId in current.unreadFriendIds) {
                nextUnreadFriendIds = LinkedHashSet(current.unreadFriendIds).apply {
                    remove(friendshipId)
                }
            }
            if (
                nextFriendLastMessageAt != null ||
                nextLastNotifiedFriendMessageId != null ||
                nextUnreadFriendIds != null
            ) {
                currentSnapshot = current.copy(
                    friendLastMessageAt = nextFriendLastMessageAt?.let(Collections::unmodifiableMap)
                        ?: current.friendLastMessageAt,
                    lastNotifiedFriendMessageId = nextLastNotifiedFriendMessageId?.let(Collections::unmodifiableMap)
                        ?: current.lastNotifiedFriendMessageId,
                    unreadFriendIds = nextUnreadFriendIds?.let(Collections::unmodifiableSet)
                        ?: current.unreadFriendIds,
                )
            }
            return@synchronized false
        }

        if (current.lastNotifiedFriendMessageId[friendshipId] == message.id) {
            if (nextFriendLastMessageAt != null) {
                currentSnapshot = current.copy(
                    friendLastMessageAt = Collections.unmodifiableMap(nextFriendLastMessageAt),
                )
            }
            return@synchronized false
        }

        nextLastNotifiedFriendMessageId = LinkedHashMap(current.lastNotifiedFriendMessageId).apply {
            put(friendshipId, message.id)
        }
        if (friendshipId !in current.unreadFriendIds) {
            nextUnreadFriendIds = LinkedHashSet(current.unreadFriendIds).apply {
                add(friendshipId)
            }
        }
        currentSnapshot = current.copy(
            friendLastMessageAt = nextFriendLastMessageAt?.let(Collections::unmodifiableMap)
                ?: current.friendLastMessageAt,
            lastNotifiedFriendMessageId = Collections.unmodifiableMap(nextLastNotifiedFriendMessageId),
            unreadFriendIds = nextUnreadFriendIds?.let(Collections::unmodifiableSet)
                ?: current.unreadFriendIds,
        )
        true
    }

    fun removeFriendship(friendshipId: String): Boolean = synchronized(stateLock) {
        val current = currentSnapshot
        val hasWatermark = friendshipId in current.friendLastMessageAt
        val hasNotified = friendshipId in current.lastNotifiedFriendMessageId
        val hasUnread = friendshipId in current.unreadFriendIds

        if (!hasWatermark && !hasNotified && !hasUnread) {
            return@synchronized false
        }

        val nextFriendLastMessageAt = if (hasWatermark) {
            Collections.unmodifiableMap(
                LinkedHashMap(current.friendLastMessageAt).apply { remove(friendshipId) },
            )
        } else {
            current.friendLastMessageAt
        }
        val nextLastNotifiedFriendMessageId = if (hasNotified) {
            Collections.unmodifiableMap(
                LinkedHashMap(current.lastNotifiedFriendMessageId).apply { remove(friendshipId) },
            )
        } else {
            current.lastNotifiedFriendMessageId
        }
        val nextUnreadFriendIds = if (hasUnread) {
            Collections.unmodifiableSet(
                LinkedHashSet(current.unreadFriendIds).apply { remove(friendshipId) },
            )
        } else {
            current.unreadFriendIds
        }

        currentSnapshot = current.copy(
            friendLastMessageAt = nextFriendLastMessageAt,
            lastNotifiedFriendMessageId = nextLastNotifiedFriendMessageId,
            unreadFriendIds = nextUnreadFriendIds,
        )
        true
    }

    fun applyFriendMessageRecalled(
        friendshipId: String,
        messageId: String?,
        isLatestMessage: Boolean,
    ): FriendRecallResult = synchronized(stateLock) {
        val current = currentSnapshot
        val cleanMessageId = nonEmptyOrNull(messageId)
        val matchesNotified = cleanMessageId != null &&
            current.lastNotifiedFriendMessageId[friendshipId] == cleanMessageId
        val matchesNotifiedOrLatest = isLatestMessage || matchesNotified
        if (!matchesNotifiedOrLatest) {
            return@synchronized FriendRecallResult(
                matchesNotifiedOrLatest = false,
                unreadChanged = false,
                snapshotChanged = false,
            )
        }

        var nextLastNotifiedFriendMessageId: LinkedHashMap<String, String>? = null
        if (
            isLatestMessage &&
            cleanMessageId != null &&
            current.lastNotifiedFriendMessageId[friendshipId] != cleanMessageId
        ) {
            nextLastNotifiedFriendMessageId = LinkedHashMap(current.lastNotifiedFriendMessageId).apply {
                put(friendshipId, cleanMessageId)
            }
        }
        val unreadChanged = friendshipId in current.unreadFriendIds
        val nextUnreadFriendIds = if (unreadChanged) {
            LinkedHashSet(current.unreadFriendIds).apply { remove(friendshipId) }
        } else {
            null
        }

        val snapshotChanged = nextLastNotifiedFriendMessageId != null || nextUnreadFriendIds != null
        if (snapshotChanged) {
            currentSnapshot = current.copy(
                lastNotifiedFriendMessageId = nextLastNotifiedFriendMessageId?.let(Collections::unmodifiableMap)
                    ?: current.lastNotifiedFriendMessageId,
                unreadFriendIds = nextUnreadFriendIds?.let(Collections::unmodifiableSet)
                    ?: current.unreadFriendIds,
            )
        }

        FriendRecallResult(
            matchesNotifiedOrLatest = true,
            unreadChanged = unreadChanged,
            snapshotChanged = snapshotChanged,
        )
    }

    fun markFriendSeen(
        friendshipId: String,
        lastMessageAt: String? = null,
        latestMessageId: String? = null,
    ): Boolean = synchronized(stateLock) {
        val current = currentSnapshot
        var nextFriendLastMessageAt: LinkedHashMap<String, String>? = null
        var nextLastNotifiedFriendMessageId: LinkedHashMap<String, String>? = null

        val watermark = nonEmptyOrNull(lastMessageAt)
        if (watermark != null && isNewerTimestamp(watermark, current.friendLastMessageAt[friendshipId])) {
            nextFriendLastMessageAt = LinkedHashMap(current.friendLastMessageAt).apply {
                put(friendshipId, watermark)
            }
        }
        val cleanMessageId = nonEmptyOrNull(latestMessageId)
        if (cleanMessageId != null && current.lastNotifiedFriendMessageId[friendshipId] != cleanMessageId) {
            nextLastNotifiedFriendMessageId = LinkedHashMap(current.lastNotifiedFriendMessageId).apply {
                put(friendshipId, cleanMessageId)
            }
        }
        val unreadChanged = friendshipId in current.unreadFriendIds
        val nextUnreadFriendIds = if (unreadChanged) {
            LinkedHashSet(current.unreadFriendIds).apply { remove(friendshipId) }
        } else {
            null
        }

        if (
            nextFriendLastMessageAt != null ||
            nextLastNotifiedFriendMessageId != null ||
            nextUnreadFriendIds != null
        ) {
            currentSnapshot = current.copy(
                friendLastMessageAt = nextFriendLastMessageAt?.let(Collections::unmodifiableMap)
                    ?: current.friendLastMessageAt,
                lastNotifiedFriendMessageId = nextLastNotifiedFriendMessageId?.let(Collections::unmodifiableMap)
                    ?: current.lastNotifiedFriendMessageId,
                unreadFriendIds = nextUnreadFriendIds?.let(Collections::unmodifiableSet)
                    ?: current.unreadFriendIds,
            )
        }
        unreadChanged
    }

    fun reconcileCases(
        cases: List<CaseItem>,
        activeThread: MessageThreadKey? = null,
    ): CaseReconcileResult = synchronized(stateLock) {
        val current = currentSnapshot
        val activeIds = HashSet<String>(cases.size)
        for (item in cases) {
            activeIds.add(item.id)
        }

        var pruned: ArrayList<String>? = null
        var prunedSeen: HashSet<String>? = null

        fun collectPruned(id: String) {
            if (id !in activeIds) {
                val seen = prunedSeen ?: HashSet<String>().also { prunedSeen = it }
                if (seen.add(id)) {
                    val list = pruned ?: ArrayList<String>().also { pruned = it }
                    list.add(id)
                }
            }
        }

        for (id in current.caseUpdatedAt.keys) {
            collectPruned(id)
        }
        for (id in current.lastSeenCaseMessageId.keys) {
            collectPruned(id)
        }
        for (id in current.lastNotifiedCaseMessageId.keys) {
            collectPruned(id)
        }
        for (id in current.unreadCaseIds) {
            collectPruned(id)
        }

        var nextCaseUpdatedAt: LinkedHashMap<String, String>? = null
        var nextLastSeenCaseMessageId: LinkedHashMap<String, String>? = null
        var nextLastNotifiedCaseMessageId: LinkedHashMap<String, String>? = null
        var nextUnreadCaseIds: LinkedHashSet<String>? = null

        val prunedList = pruned
        if (prunedList != null) {
            for (removedId in prunedList) {
                if (removedId in (nextCaseUpdatedAt ?: current.caseUpdatedAt)) {
                    val map = nextCaseUpdatedAt
                        ?: LinkedHashMap(current.caseUpdatedAt).also { nextCaseUpdatedAt = it }
                    map.remove(removedId)
                }
                if (removedId in (nextLastSeenCaseMessageId ?: current.lastSeenCaseMessageId)) {
                    val map = nextLastSeenCaseMessageId
                        ?: LinkedHashMap(current.lastSeenCaseMessageId).also { nextLastSeenCaseMessageId = it }
                    map.remove(removedId)
                }
                if (removedId in (nextLastNotifiedCaseMessageId ?: current.lastNotifiedCaseMessageId)) {
                    val map = nextLastNotifiedCaseMessageId
                        ?: LinkedHashMap(current.lastNotifiedCaseMessageId).also {
                            nextLastNotifiedCaseMessageId = it
                        }
                    map.remove(removedId)
                }
                if (removedId in (nextUnreadCaseIds ?: current.unreadCaseIds)) {
                    val set = nextUnreadCaseIds
                        ?: LinkedHashSet(current.unreadCaseIds).also { nextUnreadCaseIds = it }
                    set.remove(removedId)
                }
            }
        }

        if (!current.hasCasesBaseline) {
            for (item in cases) {
                val updatedAt = nonEmptyOrNull(item.updatedAt) ?: continue
                val currentMap = nextCaseUpdatedAt ?: current.caseUpdatedAt
                if (currentMap[item.id] != updatedAt) {
                    val map = nextCaseUpdatedAt
                        ?: LinkedHashMap(current.caseUpdatedAt).also { nextCaseUpdatedAt = it }
                    map[item.id] = updatedAt
                }
            }
            currentSnapshot = current.copy(
                hasCasesBaseline = true,
                caseUpdatedAt = nextCaseUpdatedAt?.let(Collections::unmodifiableMap)
                    ?: current.caseUpdatedAt,
                lastSeenCaseMessageId = nextLastSeenCaseMessageId?.let(Collections::unmodifiableMap)
                    ?: current.lastSeenCaseMessageId,
                lastNotifiedCaseMessageId = nextLastNotifiedCaseMessageId?.let(Collections::unmodifiableMap)
                    ?: current.lastNotifiedCaseMessageId,
                unreadCaseIds = nextUnreadCaseIds?.let(Collections::unmodifiableSet)
                    ?: current.unreadCaseIds,
            )
            return@synchronized CaseReconcileResult(
                changedCaseIds = emptyList(),
                prunedCaseIds = pruned ?: emptyList(),
            )
        }

        val activeCaseId = (activeThread as? MessageThreadKey.CaseThread)?.caseId
        var changedIds: LinkedHashSet<String>? = null
        for (item in cases) {
            val updatedAt = nonEmptyOrNull(item.updatedAt) ?: continue
            val currentMap = nextCaseUpdatedAt ?: current.caseUpdatedAt
            if (!isNewerTimestamp(updatedAt, currentMap[item.id])) {
                continue
            }
            if (activeCaseId == item.id) {
                val map = nextCaseUpdatedAt
                    ?: LinkedHashMap(current.caseUpdatedAt).also { nextCaseUpdatedAt = it }
                map[item.id] = updatedAt
                if (item.id in (nextUnreadCaseIds ?: current.unreadCaseIds)) {
                    val set = nextUnreadCaseIds
                        ?: LinkedHashSet(current.unreadCaseIds).also { nextUnreadCaseIds = it }
                    set.remove(item.id)
                }
                continue
            }
            val ids = changedIds ?: LinkedHashSet<String>().also { changedIds = it }
            ids.add(item.id)
        }

        if (
            nextCaseUpdatedAt != null ||
            nextLastSeenCaseMessageId != null ||
            nextLastNotifiedCaseMessageId != null ||
            nextUnreadCaseIds != null
        ) {
            currentSnapshot = current.copy(
                caseUpdatedAt = nextCaseUpdatedAt?.let(Collections::unmodifiableMap)
                    ?: current.caseUpdatedAt,
                lastSeenCaseMessageId = nextLastSeenCaseMessageId?.let(Collections::unmodifiableMap)
                    ?: current.lastSeenCaseMessageId,
                lastNotifiedCaseMessageId = nextLastNotifiedCaseMessageId?.let(Collections::unmodifiableMap)
                    ?: current.lastNotifiedCaseMessageId,
                unreadCaseIds = nextUnreadCaseIds?.let(Collections::unmodifiableSet)
                    ?: current.unreadCaseIds,
            )
        }

        CaseReconcileResult(
            changedCaseIds = changedIds?.toList() ?: emptyList(),
            prunedCaseIds = pruned ?: emptyList(),
        )
    }

    fun applyCaseDetail(
        detail: CaseDetail,
        activeThread: MessageThreadKey? = null,
    ): Boolean = synchronized(stateLock) {
        val current = currentSnapshot
        val caseId = detail.caseItem.id
        val previousWatermark = current.caseUpdatedAt[caseId]

        var nextCaseUpdatedAt: LinkedHashMap<String, String>? = null
        var nextLastSeenCaseMessageId: LinkedHashMap<String, String>? = null
        var nextLastNotifiedCaseMessageId: LinkedHashMap<String, String>? = null
        var nextUnreadCaseIds: LinkedHashSet<String>? = null

        val updatedAt = nonEmptyOrNull(detail.caseItem.updatedAt)
        if (updatedAt != null && isNewerTimestamp(updatedAt, previousWatermark)) {
            nextCaseUpdatedAt = LinkedHashMap(current.caseUpdatedAt).apply {
                put(caseId, updatedAt)
            }
        }

        val latestIncoming = detail.messages.lastOrNull { message ->
            message.senderRole != studentSenderRole
        }

        if (detail.messages.lastOrNull()?.senderRole == studentSenderRole) {
            if (latestIncoming != null) {
                if (current.lastSeenCaseMessageId[caseId] != latestIncoming.id) {
                    nextLastSeenCaseMessageId = LinkedHashMap(current.lastSeenCaseMessageId).apply {
                        put(caseId, latestIncoming.id)
                    }
                }
                if (current.lastNotifiedCaseMessageId[caseId] != latestIncoming.id) {
                    nextLastNotifiedCaseMessageId = LinkedHashMap(current.lastNotifiedCaseMessageId).apply {
                        put(caseId, latestIncoming.id)
                    }
                }
            }
            if (caseId in current.unreadCaseIds) {
                nextUnreadCaseIds = LinkedHashSet(current.unreadCaseIds).apply {
                    remove(caseId)
                }
            }
            if (
                nextCaseUpdatedAt != null ||
                nextLastSeenCaseMessageId != null ||
                nextLastNotifiedCaseMessageId != null ||
                nextUnreadCaseIds != null
            ) {
                currentSnapshot = current.copy(
                    caseUpdatedAt = nextCaseUpdatedAt?.let(Collections::unmodifiableMap)
                        ?: current.caseUpdatedAt,
                    lastSeenCaseMessageId = nextLastSeenCaseMessageId?.let(Collections::unmodifiableMap)
                        ?: current.lastSeenCaseMessageId,
                    lastNotifiedCaseMessageId = nextLastNotifiedCaseMessageId?.let(Collections::unmodifiableMap)
                        ?: current.lastNotifiedCaseMessageId,
                    unreadCaseIds = nextUnreadCaseIds?.let(Collections::unmodifiableSet)
                        ?: current.unreadCaseIds,
                )
            }
            return@synchronized false
        }

        if (latestIncoming == null) {
            if (nextCaseUpdatedAt != null) {
                currentSnapshot = current.copy(
                    caseUpdatedAt = Collections.unmodifiableMap(nextCaseUpdatedAt),
                )
            }
            return@synchronized false
        }

        if (previousWatermark != null && !isNewerTimestamp(latestIncoming.createdAt, previousWatermark)) {
            if (current.lastSeenCaseMessageId[caseId] != latestIncoming.id) {
                nextLastSeenCaseMessageId = LinkedHashMap(current.lastSeenCaseMessageId).apply {
                    put(caseId, latestIncoming.id)
                }
            }
            if (current.lastNotifiedCaseMessageId[caseId] != latestIncoming.id) {
                nextLastNotifiedCaseMessageId = LinkedHashMap(current.lastNotifiedCaseMessageId).apply {
                    put(caseId, latestIncoming.id)
                }
            }
            if (
                nextCaseUpdatedAt != null ||
                nextLastSeenCaseMessageId != null ||
                nextLastNotifiedCaseMessageId != null
            ) {
                currentSnapshot = current.copy(
                    caseUpdatedAt = nextCaseUpdatedAt?.let(Collections::unmodifiableMap)
                        ?: current.caseUpdatedAt,
                    lastSeenCaseMessageId = nextLastSeenCaseMessageId?.let(Collections::unmodifiableMap)
                        ?: current.lastSeenCaseMessageId,
                    lastNotifiedCaseMessageId = nextLastNotifiedCaseMessageId?.let(Collections::unmodifiableMap)
                        ?: current.lastNotifiedCaseMessageId,
                )
            }
            return@synchronized false
        }

        if (activeThread is MessageThreadKey.CaseThread && activeThread.caseId == caseId) {
            if (current.lastSeenCaseMessageId[caseId] != latestIncoming.id) {
                nextLastSeenCaseMessageId = LinkedHashMap(current.lastSeenCaseMessageId).apply {
                    put(caseId, latestIncoming.id)
                }
            }
            if (current.lastNotifiedCaseMessageId[caseId] != latestIncoming.id) {
                nextLastNotifiedCaseMessageId = LinkedHashMap(current.lastNotifiedCaseMessageId).apply {
                    put(caseId, latestIncoming.id)
                }
            }
            if (caseId in current.unreadCaseIds) {
                nextUnreadCaseIds = LinkedHashSet(current.unreadCaseIds).apply {
                    remove(caseId)
                }
            }
            if (
                nextCaseUpdatedAt != null ||
                nextLastSeenCaseMessageId != null ||
                nextLastNotifiedCaseMessageId != null ||
                nextUnreadCaseIds != null
            ) {
                currentSnapshot = current.copy(
                    caseUpdatedAt = nextCaseUpdatedAt?.let(Collections::unmodifiableMap)
                        ?: current.caseUpdatedAt,
                    lastSeenCaseMessageId = nextLastSeenCaseMessageId?.let(Collections::unmodifiableMap)
                        ?: current.lastSeenCaseMessageId,
                    lastNotifiedCaseMessageId = nextLastNotifiedCaseMessageId?.let(Collections::unmodifiableMap)
                        ?: current.lastNotifiedCaseMessageId,
                    unreadCaseIds = nextUnreadCaseIds?.let(Collections::unmodifiableSet)
                        ?: current.unreadCaseIds,
                )
            }
            return@synchronized false
        }

        if (
            current.lastSeenCaseMessageId[caseId] == latestIncoming.id ||
            current.lastNotifiedCaseMessageId[caseId] == latestIncoming.id
        ) {
            if (nextCaseUpdatedAt != null) {
                currentSnapshot = current.copy(
                    caseUpdatedAt = Collections.unmodifiableMap(nextCaseUpdatedAt),
                )
            }
            return@synchronized false
        }

        nextLastNotifiedCaseMessageId = LinkedHashMap(current.lastNotifiedCaseMessageId).apply {
            put(caseId, latestIncoming.id)
        }
        if (caseId !in current.unreadCaseIds) {
            nextUnreadCaseIds = LinkedHashSet(current.unreadCaseIds).apply {
                add(caseId)
            }
        }
        currentSnapshot = current.copy(
            caseUpdatedAt = nextCaseUpdatedAt?.let(Collections::unmodifiableMap)
                ?: current.caseUpdatedAt,
            lastNotifiedCaseMessageId = Collections.unmodifiableMap(nextLastNotifiedCaseMessageId),
            unreadCaseIds = nextUnreadCaseIds?.let(Collections::unmodifiableSet)
                ?: current.unreadCaseIds,
        )
        true
    }

    fun markCaseSeen(
        caseId: String,
        updatedAt: String? = null,
        latestIncomingMessageId: String? = null,
    ): Boolean = synchronized(stateLock) {
        val current = currentSnapshot
        var nextCaseUpdatedAt: LinkedHashMap<String, String>? = null
        var nextLastSeenCaseMessageId: LinkedHashMap<String, String>? = null
        var nextLastNotifiedCaseMessageId: LinkedHashMap<String, String>? = null

        val watermark = nonEmptyOrNull(updatedAt)
        if (watermark != null && isNewerTimestamp(watermark, current.caseUpdatedAt[caseId])) {
            nextCaseUpdatedAt = LinkedHashMap(current.caseUpdatedAt).apply {
                put(caseId, watermark)
            }
        }
        val cleanMessageId = nonEmptyOrNull(latestIncomingMessageId)
        if (cleanMessageId != null) {
            if (current.lastSeenCaseMessageId[caseId] != cleanMessageId) {
                nextLastSeenCaseMessageId = LinkedHashMap(current.lastSeenCaseMessageId).apply {
                    put(caseId, cleanMessageId)
                }
            }
            if (current.lastNotifiedCaseMessageId[caseId] != cleanMessageId) {
                nextLastNotifiedCaseMessageId = LinkedHashMap(current.lastNotifiedCaseMessageId).apply {
                    put(caseId, cleanMessageId)
                }
            }
        }
        val unreadChanged = caseId in current.unreadCaseIds
        val nextUnreadCaseIds = if (unreadChanged) {
            LinkedHashSet(current.unreadCaseIds).apply { remove(caseId) }
        } else {
            null
        }

        if (
            nextCaseUpdatedAt != null ||
            nextLastSeenCaseMessageId != null ||
            nextLastNotifiedCaseMessageId != null ||
            nextUnreadCaseIds != null
        ) {
            currentSnapshot = current.copy(
                caseUpdatedAt = nextCaseUpdatedAt?.let(Collections::unmodifiableMap)
                    ?: current.caseUpdatedAt,
                lastSeenCaseMessageId = nextLastSeenCaseMessageId?.let(Collections::unmodifiableMap)
                    ?: current.lastSeenCaseMessageId,
                lastNotifiedCaseMessageId = nextLastNotifiedCaseMessageId?.let(Collections::unmodifiableMap)
                    ?: current.lastNotifiedCaseMessageId,
                unreadCaseIds = nextUnreadCaseIds?.let(Collections::unmodifiableSet)
                    ?: current.unreadCaseIds,
            )
        }
        unreadChanged
    }

    fun removeCase(caseId: String): Boolean = synchronized(stateLock) {
        val current = currentSnapshot
        val hasWatermark = caseId in current.caseUpdatedAt
        val hasSeen = caseId in current.lastSeenCaseMessageId
        val hasNotified = caseId in current.lastNotifiedCaseMessageId
        val hasUnread = caseId in current.unreadCaseIds

        if (!hasWatermark && !hasSeen && !hasNotified && !hasUnread) {
            return@synchronized false
        }

        val nextCaseUpdatedAt = if (hasWatermark) {
            Collections.unmodifiableMap(
                LinkedHashMap(current.caseUpdatedAt).apply { remove(caseId) },
            )
        } else {
            current.caseUpdatedAt
        }
        val nextLastSeenCaseMessageId = if (hasSeen) {
            Collections.unmodifiableMap(
                LinkedHashMap(current.lastSeenCaseMessageId).apply { remove(caseId) },
            )
        } else {
            current.lastSeenCaseMessageId
        }
        val nextLastNotifiedCaseMessageId = if (hasNotified) {
            Collections.unmodifiableMap(
                LinkedHashMap(current.lastNotifiedCaseMessageId).apply { remove(caseId) },
            )
        } else {
            current.lastNotifiedCaseMessageId
        }
        val nextUnreadCaseIds = if (hasUnread) {
            Collections.unmodifiableSet(
                LinkedHashSet(current.unreadCaseIds).apply { remove(caseId) },
            )
        } else {
            current.unreadCaseIds
        }

        currentSnapshot = current.copy(
            caseUpdatedAt = nextCaseUpdatedAt,
            lastSeenCaseMessageId = nextLastSeenCaseMessageId,
            lastNotifiedCaseMessageId = nextLastNotifiedCaseMessageId,
            unreadCaseIds = nextUnreadCaseIds,
        )
        true
    }

    override fun equals(other: Any?): Boolean {
        if (this === other) {
            return true
        }
        if (other !is MessageNotificationTracker) {
            return false
        }
        return snapshot == other.snapshot
    }

    override fun hashCode(): Int = snapshot.hashCode()

    override fun toString(): String = "MessageNotificationTracker(snapshot=$snapshot)"

    companion object {
        private const val acceptedFriendStatus: String = "accepted"
        private const val studentSenderRole: String = "student"

        fun isNewerTimestamp(candidate: String?, baseline: String?): Boolean {
            val trimmedCandidate = trimWhitespace(candidate)
            if (trimmedCandidate.isEmpty()) {
                return false
            }
            val trimmedBaseline = trimWhitespace(baseline)
            if (trimmedBaseline.isEmpty()) {
                return true
            }
            if (trimmedCandidate == trimmedBaseline) {
                return false
            }
            val candidateInstant = CaseTextFormat.parseTimestamp(trimmedCandidate)
            val baselineInstant = CaseTextFormat.parseTimestamp(trimmedBaseline)
            if (candidateInstant != null && baselineInstant != null) {
                return candidateInstant.isAfter(baselineInstant)
            }
            return trimmedCandidate > trimmedBaseline
        }

        private fun freezeSnapshot(source: MessageNotificationSnapshot): MessageNotificationSnapshot =
            MessageNotificationSnapshot(
                hasFriendsBaseline = source.hasFriendsBaseline,
                hasCasesBaseline = source.hasCasesBaseline,
                friendLastMessageAt = Collections.unmodifiableMap(LinkedHashMap(source.friendLastMessageAt)),
                lastNotifiedFriendMessageId = Collections.unmodifiableMap(
                    LinkedHashMap(source.lastNotifiedFriendMessageId),
                ),
                unreadFriendIds = Collections.unmodifiableSet(LinkedHashSet(source.unreadFriendIds)),
                caseUpdatedAt = Collections.unmodifiableMap(LinkedHashMap(source.caseUpdatedAt)),
                lastSeenCaseMessageId = Collections.unmodifiableMap(LinkedHashMap(source.lastSeenCaseMessageId)),
                lastNotifiedCaseMessageId = Collections.unmodifiableMap(
                    LinkedHashMap(source.lastNotifiedCaseMessageId),
                ),
                unreadCaseIds = Collections.unmodifiableSet(LinkedHashSet(source.unreadCaseIds)),
            )
    }
}

private fun trimWhitespace(raw: String?): String =
    raw?.trim { character -> character.isWhitespace() || Character.isSpaceChar(character) }.orEmpty()

private fun nonEmptyOrNull(raw: String?): String? {
    val trimmed = trimWhitespace(raw)
    return trimmed.ifEmpty { null }
}

private fun truncateCharacters(text: String, maxCharacters: Int): String {
    if (maxCharacters <= 0 || text.isEmpty()) {
        return ""
    }
    if (text.length <= maxCharacters) {
        return text
    }
    val iterator = BreakIterator.getCharacterInstance(Locale.ROOT)
    iterator.setText(text)
    var count = 0
    var boundary = iterator.first()
    while (count < maxCharacters) {
        val nextBoundary = iterator.next()
        if (nextBoundary == BreakIterator.DONE) {
            return text
        }
        boundary = nextBoundary
        count += 1
    }
    return text.substring(0, boundary)
}
