package com.keben.app.app

import androidx.compose.runtime.Stable
import com.keben.app.core.models.FriendSseEvent
import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

data class FriendRealtimeEnvelope(
    val sequence: Int,
    val eventId: String?,
    val event: FriendSseEvent,
)

data class FriendRealtimeEventsBatch(
    val events: List<FriendRealtimeEnvelope>,
    val gapDetected: Boolean,
)

private class PeerFriendshipState {
    val isTyping = MutableStateFlow(false)
    val isTypingFlow: StateFlow<Boolean> = isTyping.asStateFlow()
    val eventSequence = MutableStateFlow(0)
    val eventSequenceFlow: StateFlow<Int> = eventSequence.asStateFlow()
    var typingFlag: Boolean = false
    var sequenceNumber: Int = 0

    fun hasNoSubscribers(): Boolean =
        isTyping.subscriptionCount.value == 0 && eventSequence.subscriptionCount.value == 0
}

@Stable
class FriendRealtimeHub(
    dispatcher: CoroutineDispatcher = Dispatchers.Default,
    externalScope: CoroutineScope? = null,
) {
    private val ownsScope: Boolean = externalScope == null
    private val scope: CoroutineScope = externalScope ?: CoroutineScope(SupervisorJob() + dispatcher)
    private val stateLock = Any()

    private val _isConnected = MutableStateFlow(false)
    val isConnected: StateFlow<Boolean> = _isConnected.asStateFlow()

    private val _eventSequence = MutableStateFlow(0)
    val eventSequence: StateFlow<Int> = _eventSequence.asStateFlow()

    private val _reconnectNonce = MutableStateFlow(0)
    val reconnectNonce: StateFlow<Int> = _reconnectNonce.asStateFlow()

    private var connectedState: Boolean = false
    private var currentEventSequence: Int = 0
    private var currentReconnectNonce: Int = 0
    private var activeUserId: String? = null
    private var lastEventId: String? = null
    private var hasConnectedOnceForActiveUser: Boolean = false
    private val recentEvents = ArrayDeque<FriendRealtimeEnvelope>()
    private val typingExpiryJobs = HashMap<String, Job>()
    private val typingExpiryGenerations = HashMap<String, Long>()
    private var nextTypingGeneration: Long = 0L
    private val friendshipStates = HashMap<String, PeerFriendshipState>()
    private val removedFriendshipIds = HashSet<String>()

    fun isPeerTypingFlow(friendshipId: String): StateFlow<Boolean> =
        synchronized(stateLock) {
            friendshipStateLocked(friendshipId).isTypingFlow
        }

    fun isPeerTyping(friendshipId: String): Boolean =
        synchronized(stateLock) {
            friendshipStates[friendshipId]?.typingFlag == true
        }

    fun eventSequenceFlow(friendshipId: String): StateFlow<Int> =
        synchronized(stateLock) {
            friendshipStateLocked(friendshipId).eventSequenceFlow
        }

    fun eventSequenceFor(friendshipId: String): Int =
        synchronized(stateLock) {
            friendshipStates[friendshipId]?.sequenceNumber ?: 0
        }

    fun eventsAfter(sequence: Int): List<FriendRealtimeEnvelope> =
        synchronized(stateLock) {
            collectEventsAfterLocked(sequence = sequence, friendshipId = null)
        }

    fun eventsAfter(sequence: Int, friendshipId: String): List<FriendRealtimeEnvelope> =
        synchronized(stateLock) {
            collectEventsAfterLocked(sequence = sequence, friendshipId = friendshipId)
        }

    fun eventsAfterWithGap(
        sequence: Int,
        friendshipId: String? = null,
    ): FriendRealtimeEventsBatch = synchronized(stateLock) {
        if (recentEvents.isEmpty() || sequence >= currentEventSequence) {
            FriendRealtimeEventsBatch(
                events = emptyList(),
                gapDetected = false,
            )
        } else {
            val gapDetected =
                sequence > 0 && recentEvents.first().sequence.toLong() > sequence.toLong() + 1L
            FriendRealtimeEventsBatch(
                events = collectEventsAfterLocked(sequence = sequence, friendshipId = friendshipId),
                gapDetected = gapDetected,
            )
        }
    }

    fun lastEventIdFor(userId: String): String? =
        synchronized(stateLock) {
            if (activeUserId == userId) lastEventId else null
        }

    fun prepareForStream(userId: String) {
        val cleanup = synchronized(stateLock) {
            if (activeUserId == userId) {
                null
            } else {
                activeUserId = userId
                lastEventId = null
                hasConnectedOnceForActiveUser = false
                recentEvents.clear()
                removedFriendshipIds.clear()
                val typingReset = clearAllTypingLocked()
                val iterator = friendshipStates.entries.iterator()
                while (iterator.hasNext()) {
                    val entry = iterator.next()
                    val state = entry.value
                    if (state.hasNoSubscribers()) {
                        iterator.remove()
                    } else {
                        state.typingFlag = false
                        state.sequenceNumber = 0
                    }
                }
                typingReset
            }
        } ?: return

        publishTypingStates(cleanup.typingStatesToClear)
        cancelJobs(cleanup.jobsToCancel)
    }

    fun handleConnected(isReconnect: Boolean) {
        val bumpedReconnectNonce: Int? = synchronized(stateLock) {
            connectedState = true
            val nextNonce = if ((isReconnect || hasConnectedOnceForActiveUser) && lastEventId == null) {
                currentReconnectNonce += 1
                currentReconnectNonce
            } else {
                null
            }
            hasConnectedOnceForActiveUser = true
            nextNonce
        }
        publishConnectedState()
        if (bumpedReconnectNonce != null) {
            _reconnectNonce.update { current -> maxOf(current, bumpedReconnectNonce) }
        }
    }

    fun handleDisconnected() {
        val typingReset = synchronized(stateLock) {
            connectedState = false
            clearAllTypingLocked()
        }
        publishConnectedState()
        publishTypingStates(typingReset.typingStatesToClear)
        cancelJobs(typingReset.jobsToCancel)
    }

    fun handleStreamEnded(userId: String) {
        val typingReset = synchronized(stateLock) {
            if (activeUserId != userId && activeUserId != null) {
                null
            } else {
                connectedState = false
                clearAllTypingLocked()
            }
        } ?: return

        publishConnectedState()
        publishTypingStates(typingReset.typingStatesToClear)
        cancelJobs(typingReset.jobsToCancel)
    }

    fun resetForSignOut() {
        val typingReset = synchronized(stateLock) {
            connectedState = false
            activeUserId = null
            lastEventId = null
            hasConnectedOnceForActiveUser = false
            recentEvents.clear()
            removedFriendshipIds.clear()
            val reset = clearAllTypingLocked()
            friendshipStates.clear()
            reset
        }
        publishConnectedState()
        publishTypingStates(typingReset.typingStatesToClear)
        cancelJobs(typingReset.jobsToCancel)
    }

    fun handleIncoming(
        event: FriendSseEvent,
        eventId: String?,
        userId: String,
    ) {
        var typingSchedulePlan: TypingSchedulePlan? = null
        var typingClearPlan: TypingClearPlan? = null
        var emittedSequence: Int? = null
        var singleSequenceTarget: PeerFriendshipState? = null
        var broadcastSequenceTargets: List<PeerFriendshipState>? = null

        synchronized(stateLock) {
            if (activeUserId != userId) {
                return
            }
            if (!eventId.isNullOrEmpty()) {
                lastEventId = eventId
            }
            if (removedFriendshipIds.isNotEmpty()) {
                pruneRemovedFriendshipsLocked()
            }

            when (event.type) {
                EVENT_TYPE_FRIEND_TYPING -> {
                    val friendshipId = event.friendshipId
                    if (!friendshipId.isNullOrEmpty()) {
                        if (event.isTyping == true) {
                            typingSchedulePlan = preparePeerTypingLocked(
                                friendshipId = friendshipId,
                                expiresInMs = event.expiresInMs,
                            )
                        } else {
                            typingClearPlan = clearPeerTypingLocked(friendshipId)
                        }
                    }
                    return@synchronized
                }

                EVENT_TYPE_FRIEND_MESSAGE -> {
                    val message = event.message
                    if (message != null && !message.isMine) {
                        val targetFriendshipId = event.friendshipId ?: message.friendshipId
                        typingClearPlan = clearPeerTypingLocked(targetFriendshipId)
                    }
                }

                EVENT_TYPE_FRIENDSHIP_UPDATED -> {
                    val targetFriendshipId = event.friendshipId
                    if (event.action == ACTION_REMOVED && targetFriendshipId != null) {
                        typingClearPlan = clearPeerTypingLocked(targetFriendshipId)
                    }
                }
            }

            val nextSequence = currentEventSequence + 1
            currentEventSequence = nextSequence
            emittedSequence = nextSequence
            recentEvents.addLast(
                FriendRealtimeEnvelope(
                    sequence = nextSequence,
                    eventId = eventId,
                    event = event,
                ),
            )
            while (recentEvents.size > MAX_BUFFERED_EVENTS) {
                recentEvents.removeFirst()
            }

            val targetId = event.friendshipId ?: event.message?.friendshipId
            val isRemovedFriendshipEvent =
                event.type == EVENT_TYPE_FRIENDSHIP_UPDATED && event.action == ACTION_REMOVED
            if (event.type == EVENT_TYPE_RESYNC || targetId == null) {
                val snapshotTargets = ArrayList<PeerFriendshipState>(friendshipStates.size)
                for (state in friendshipStates.values) {
                    state.sequenceNumber = nextSequence
                    snapshotTargets.add(state)
                }
                broadcastSequenceTargets = snapshotTargets
            } else if (isRemovedFriendshipEvent) {
                val existingState = friendshipStates[targetId]
                if (existingState != null) {
                    if (existingState.hasNoSubscribers()) {
                        friendshipStates.remove(targetId)
                        removedFriendshipIds.remove(targetId)
                    } else {
                        existingState.sequenceNumber = nextSequence
                        singleSequenceTarget = existingState
                        removedFriendshipIds.add(targetId)
                    }
                }
            } else {
                removedFriendshipIds.remove(targetId)
                val existingState = friendshipStates[targetId]
                if (existingState != null) {
                    existingState.sequenceNumber = nextSequence
                    singleSequenceTarget = existingState
                }
            }
        }

        typingSchedulePlan?.let { plan ->
            plan.previousJob?.cancel()
            if (plan.typingChanged) {
                publishTypingState(plan.state)
            }
            launchTypingExpiryJob(
                friendshipId = plan.friendshipId,
                generation = plan.generation,
                ttlMillis = plan.ttlMillis,
            )
            return
        }

        typingClearPlan?.let { plan ->
            plan.jobToCancel?.cancel()
            plan.stateToPublish?.let { state -> publishTypingState(state) }
        }

        val nextSequence = emittedSequence ?: return
        _eventSequence.update { current -> maxOf(current, nextSequence) }
        singleSequenceTarget?.eventSequence?.update { current -> maxOf(current, nextSequence) }
        broadcastSequenceTargets?.forEach { state ->
            state.eventSequence.update { current -> maxOf(current, nextSequence) }
        }
    }

    fun close() {
        val typingReset = synchronized(stateLock) {
            clearAllTypingLocked()
        }
        publishTypingStates(typingReset.typingStatesToClear)
        cancelJobs(typingReset.jobsToCancel)
        if (ownsScope) {
            scope.cancel()
        }
    }

    private fun collectEventsAfterLocked(
        sequence: Int,
        friendshipId: String?,
    ): List<FriendRealtimeEnvelope> {
        if (recentEvents.isEmpty() || sequence >= currentEventSequence) {
            return emptyList()
        }
        val startIndex = computeStartIndexLocked(sequence)
        if (startIndex >= recentEvents.size) {
            return emptyList()
        }
        val result = ArrayList<FriendRealtimeEnvelope>(recentEvents.size - startIndex)
        if (friendshipId == null) {
            for (index in startIndex until recentEvents.size) {
                result.add(recentEvents[index])
            }
            return result
        }
        for (index in startIndex until recentEvents.size) {
            val envelope = recentEvents[index]
            if (envelope.event.type == EVENT_TYPE_RESYNC) {
                result.add(envelope)
                continue
            }
            val targetId = envelope.event.friendshipId ?: envelope.event.message?.friendshipId
            if (targetId == null || targetId == friendshipId) {
                result.add(envelope)
            }
        }
        return result
    }

    private fun computeStartIndexLocked(sequence: Int): Int {
        val firstSequence = recentEvents.first().sequence
        return (sequence.toLong() + 1L - firstSequence.toLong())
            .coerceIn(0L, recentEvents.size.toLong())
            .toInt()
    }

    private fun friendshipStateLocked(friendshipId: String): PeerFriendshipState {
        return friendshipStates.getOrPut(friendshipId) { PeerFriendshipState() }
    }

    private fun pruneRemovedFriendshipsLocked() {
        val iterator = removedFriendshipIds.iterator()
        while (iterator.hasNext()) {
            val friendshipId = iterator.next()
            val state = friendshipStates[friendshipId]
            if (state == null) {
                iterator.remove()
            } else if (state.hasNoSubscribers()) {
                friendshipStates.remove(friendshipId)
                iterator.remove()
            }
        }
    }

    private fun preparePeerTypingLocked(
        friendshipId: String,
        expiresInMs: Int?,
    ): TypingSchedulePlan? {
        val state = friendshipStates[friendshipId] ?: return null
        val previousJob = typingExpiryJobs.remove(friendshipId)
        val typingChanged = !state.typingFlag
        state.typingFlag = true
        nextTypingGeneration += 1L
        val generation = nextTypingGeneration
        typingExpiryGenerations[friendshipId] = generation

        val ttlMillis = (expiresInMs ?: DEFAULT_TYPING_TTL_MS)
            .coerceIn(MIN_TYPING_TTL_MS, MAX_TYPING_TTL_MS)
            .toLong()

        return TypingSchedulePlan(
            friendshipId = friendshipId,
            state = state,
            typingChanged = typingChanged,
            generation = generation,
            ttlMillis = ttlMillis,
            previousJob = previousJob,
        )
    }

    private fun launchTypingExpiryJob(
        friendshipId: String,
        generation: Long,
        ttlMillis: Long,
    ) {
        val expiryJob = scope.launch(start = CoroutineStart.LAZY) {
            delay(ttlMillis)
            clearPeerTypingIfGenerationMatches(
                friendshipId = friendshipId,
                expectedGeneration = generation,
            )
        }
        val shouldStart = synchronized(stateLock) {
            if (typingExpiryGenerations[friendshipId] == generation) {
                typingExpiryJobs[friendshipId] = expiryJob
                true
            } else {
                false
            }
        }
        if (shouldStart) {
            expiryJob.start()
        } else {
            expiryJob.cancel()
        }
    }

    private fun clearPeerTypingIfGenerationMatches(
        friendshipId: String,
        expectedGeneration: Long,
    ) {
        val stateToPublish = synchronized(stateLock) {
            if (typingExpiryGenerations[friendshipId] != expectedGeneration) {
                return
            }
            typingExpiryGenerations.remove(friendshipId)
            typingExpiryJobs.remove(friendshipId)
            val state = friendshipStates[friendshipId]
            if (state != null && state.typingFlag) {
                state.typingFlag = false
                state
            } else {
                null
            }
        }
        if (stateToPublish != null) {
            publishTypingState(stateToPublish)
        }
    }

    private fun clearPeerTypingLocked(friendshipId: String): TypingClearPlan {
        typingExpiryGenerations.remove(friendshipId)
        val existingJob = typingExpiryJobs.remove(friendshipId)
        val state = friendshipStates[friendshipId]
        val stateToPublish = if (state != null && state.typingFlag) {
            state.typingFlag = false
            state
        } else {
            null
        }
        return TypingClearPlan(
            jobToCancel = existingJob,
            stateToPublish = stateToPublish,
        )
    }

    private fun clearAllTypingLocked(): TypingResetBatch {
        val jobsToCancel = typingExpiryJobs.values.toList()
        typingExpiryJobs.clear()
        typingExpiryGenerations.clear()
        val statesToClear = ArrayList<PeerFriendshipState>()
        for (state in friendshipStates.values) {
            if (state.typingFlag) {
                state.typingFlag = false
                statesToClear.add(state)
            }
        }
        return TypingResetBatch(
            jobsToCancel = jobsToCancel,
            typingStatesToClear = statesToClear,
        )
    }

    private fun publishConnectedState() {
        while (true) {
            val target = synchronized(stateLock) { connectedState }
            _isConnected.value = target
            val confirmed = synchronized(stateLock) { connectedState }
            if (confirmed == target) {
                return
            }
        }
    }

    private fun publishTypingState(state: PeerFriendshipState) {
        while (true) {
            val target = synchronized(stateLock) { state.typingFlag }
            state.isTyping.value = target
            val confirmed = synchronized(stateLock) { state.typingFlag }
            if (confirmed == target) {
                return
            }
        }
    }

    private fun publishTypingStates(states: List<PeerFriendshipState>) {
        for (state in states) {
            publishTypingState(state)
        }
    }

    private fun cancelJobs(jobs: List<Job>) {
        for (job in jobs) {
            job.cancel()
        }
    }

    private data class TypingSchedulePlan(
        val friendshipId: String,
        val state: PeerFriendshipState,
        val typingChanged: Boolean,
        val generation: Long,
        val ttlMillis: Long,
        val previousJob: Job?,
    )

    private data class TypingClearPlan(
        val jobToCancel: Job?,
        val stateToPublish: PeerFriendshipState?,
    )

    private data class TypingResetBatch(
        val jobsToCancel: List<Job>,
        val typingStatesToClear: List<PeerFriendshipState>,
    )

    companion object {
        const val MAX_BUFFERED_EVENTS: Int = 128
        const val MIN_TYPING_TTL_MS: Int = 1_000
        const val MAX_TYPING_TTL_MS: Int = 15_000
        const val DEFAULT_TYPING_TTL_MS: Int = 4_500

        private const val EVENT_TYPE_FRIEND_TYPING: String = "friend_typing"
        private const val EVENT_TYPE_FRIEND_MESSAGE: String = "friend_message"
        private const val EVENT_TYPE_FRIENDSHIP_UPDATED: String = "friendship_updated"
        private const val EVENT_TYPE_RESYNC: String = "resync"
        private const val ACTION_REMOVED: String = "removed"
    }
}
