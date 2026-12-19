package com.keben.app.core.networking

import com.keben.app.core.models.CaseSseEvent
import com.keben.app.core.models.FriendSseEvent
import com.keben.app.core.models.KeBenJson
import java.io.ByteArrayInputStream
import kotlinx.serialization.ExperimentalSerializationApi
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.decodeFromStream

data class FriendSseFrame(
    val eventId: String?,
    val event: FriendSseEvent,
)

data class CaseSseFrame(
    val eventId: String?,
    val event: CaseSseEvent,
)

sealed class FriendStreamUpdate {
    data object Connected : FriendStreamUpdate()

    data class Event(
        val frame: FriendSseFrame,
    ) : FriendStreamUpdate()

    data object Disconnected : FriendStreamUpdate()

    data class Unauthorized(
        val error: ApiError,
    ) : FriendStreamUpdate()
}

sealed class CaseStreamUpdate {
    data object Connected : CaseStreamUpdate()

    data class Event(
        val frame: CaseSseFrame,
    ) : CaseStreamUpdate()

    data object Disconnected : CaseStreamUpdate()

    data class Unauthorized(
        val error: ApiError,
    ) : CaseStreamUpdate()
}

class FriendSseParser(
    initialLastEventId: String? = null,
    private val json: Json = KeBenJson,
) {
    private val decoder = SseLineDecoder(
        maxLineBytes = maxLineBytes,
        maxEventDataBytes = maxEventDataBytes,
        allowColonlessFields = true,
        trimEventType = false,
        initialLastEventId = initialLastEventId,
        dispatch = ::decodeFriendFrame,
    )

    var lastEventId: String?
        get() = decoder.lastEventId
        set(value) {
            decoder.lastEventId = value
        }

    fun feed(chunk: ByteArray): List<FriendSseFrame> =
        decoder.feed(chunk, 0, chunk.size)

    fun feed(
        chunk: ByteArray,
        offset: Int,
        length: Int,
    ): List<FriendSseFrame> = decoder.feed(chunk, offset, length)

    fun flush(): FriendSseFrame? = decoder.flush()

    @OptIn(ExperimentalSerializationApi::class)
    private fun decodeFriendFrame(
        eventId: String?,
        eventType: String,
        payloadBytes: ByteArray,
        payloadOffset: Int,
        payloadLength: Int,
    ): FriendSseFrame? {
        val decodedEvent = try {
            json.decodeFromStream(
                FriendSseEvent.serializer(),
                ByteArrayInputStream(payloadBytes, payloadOffset, payloadLength),
            )
        } catch (_: Exception) {
            return null
        }
        val resolvedEvent = if (decodedEvent.type.isEmpty() && eventType.isNotEmpty()) {
            decodedEvent.copy(type = eventType)
        } else {
            decodedEvent
        }
        return FriendSseFrame(
            eventId = eventId,
            event = resolvedEvent,
        )
    }

    companion object {
        const val maxLineBytes: Int = 256 * 1024
        const val maxEventDataBytes: Int = 512 * 1024
    }
}

class CaseSseParser(
    initialLastEventId: String? = null,
    private val json: Json = KeBenJson,
) {
    private val decoder = SseLineDecoder(
        maxLineBytes = maxLineBytes,
        maxEventDataBytes = maxEventDataBytes,
        allowColonlessFields = false,
        trimEventType = true,
        initialLastEventId = initialLastEventId,
        dispatch = ::decodeCaseFrame,
    )

    var lastEventId: String?
        get() = decoder.lastEventId
        set(value) {
            decoder.lastEventId = value
        }

    fun feed(chunk: ByteArray): List<CaseSseFrame> =
        decoder.feed(chunk, 0, chunk.size)

    fun feed(
        chunk: ByteArray,
        offset: Int,
        length: Int,
    ): List<CaseSseFrame> = decoder.feed(chunk, offset, length)

    fun flush(): CaseSseFrame? = decoder.flush()

    @OptIn(ExperimentalSerializationApi::class)
    private fun decodeCaseFrame(
        eventId: String?,
        eventType: String,
        payloadBytes: ByteArray,
        payloadOffset: Int,
        payloadLength: Int,
    ): CaseSseFrame? {
        val decodedEvent = try {
            json.decodeFromStream(
                CaseSseEvent.serializer(),
                ByteArrayInputStream(payloadBytes, payloadOffset, payloadLength),
            )
        } catch (_: Exception) {
            return null
        }
        val resolvedEvent = if (decodedEvent.type.isEmpty() && eventType.isNotEmpty()) {
            decodedEvent.copy(type = eventType)
        } else {
            decodedEvent
        }
        return CaseSseFrame(
            eventId = eventId,
            event = resolvedEvent,
        )
    }

    companion object {
        const val maxLineBytes: Int = 64 * 1024
        const val maxEventDataBytes: Int = 64 * 1024
    }
}

private class ByteBufferBuilder(initialCapacity: Int = defaultInitialCapacity) {
    var buffer: ByteArray = ByteArray(initialCapacity)
        private set
    var size: Int = 0
        private set

    val isEmpty: Boolean
        get() = size == 0

    fun append(byte: Byte) {
        ensureCapacity(size + 1)
        buffer[size] = byte
        size += 1
    }

    fun append(
        source: ByteArray,
        offset: Int,
        length: Int,
    ) {
        if (length <= 0) {
            return
        }
        ensureCapacity(size + length)
        source.copyInto(
            destination = buffer,
            destinationOffset = size,
            startIndex = offset,
            endIndex = offset + length,
        )
        size += length
    }

    fun clear() {
        size = 0
        if (buffer.size > maxRetainedCapacity) {
            buffer = ByteArray(defaultInitialCapacity)
        }
    }

    private fun ensureCapacity(required: Int) {
        if (required <= buffer.size) {
            return
        }
        var nextCapacity = maxOf(buffer.size, defaultInitialCapacity)
        while (nextCapacity < required) {
            nextCapacity *= 2
        }
        buffer = buffer.copyOf(nextCapacity)
    }

    companion object {
        private const val defaultInitialCapacity: Int = 256
        private const val maxRetainedCapacity: Int = 4096
    }
}

private class SseLineDecoder<Frame>(
    private val maxLineBytes: Int,
    private val maxEventDataBytes: Int,
    private val allowColonlessFields: Boolean,
    private val trimEventType: Boolean,
    initialLastEventId: String?,
    private val dispatch: (
        eventId: String?,
        eventType: String,
        payloadBytes: ByteArray,
        payloadOffset: Int,
        payloadLength: Int,
    ) -> Frame?,
) {
    private val lineBuffer = ByteBufferBuilder()
    private val dataBuffer = ByteBufferBuilder()
    private var lineTooLong: Boolean = false
    private var eventDataTooLarge: Boolean = false
    private var currentEventType: String = ""
    private var currentEventId: String? = null
    private var hasDataLine: Boolean = false
    private var accumulatedDataBytes: Int = 0
    private var pendingChunkBytes: ByteArray? = null
    private var pendingChunkStart: Int = 0
    private var pendingChunkLength: Int = 0
    private var pendingCarriageReturn: Boolean = false
    private var hasConsumedAnyByte: Boolean = false
    private var pendingBomBytes: Int = 0
    var lastEventId: String? = initialLastEventId

    fun feed(
        chunk: ByteArray,
        offset: Int,
        length: Int,
    ): List<Frame> {
        require(offset >= 0 && length >= 0 && offset + length <= chunk.size)
        if (length == 0) {
            return emptyList()
        }

        var frames: ArrayList<Frame>? = null
        var cursor = offset
        val end = offset + length

        if (!hasConsumedAnyByte) {
            while (cursor < end && pendingBomBytes < utf8BomBytes.size) {
                if (chunk[cursor] == utf8BomBytes[pendingBomBytes]) {
                    cursor += 1
                    pendingBomBytes += 1
                } else {
                    if (pendingBomBytes > 0) {
                        lineBuffer.append(utf8BomBytes, 0, pendingBomBytes)
                        pendingBomBytes = 0
                    }
                    hasConsumedAnyByte = true
                    break
                }
            }
            if (pendingBomBytes == utf8BomBytes.size) {
                pendingBomBytes = 0
                hasConsumedAnyByte = true
            }
            if (cursor >= end) {
                return emptyList()
            }
        }

        if (pendingCarriageReturn && cursor < end) {
            pendingCarriageReturn = false
            if (chunk[cursor] == lineFeedByte) {
                cursor += 1
            }
        }

        try {
            while (cursor < end) {
                val newlineIndex = findLineTerminator(chunk, cursor, end)
                if (newlineIndex < 0) {
                    val tailLength = end - cursor
                    if (!lineTooLong) {
                        if (lineBuffer.size + tailLength <= maxLineBytes) {
                            lineBuffer.append(chunk, cursor, tailLength)
                        } else {
                            lineTooLong = true
                            lineBuffer.clear()
                        }
                    }
                    break
                }

                val segmentLength = newlineIndex - cursor
                if (lineTooLong) {
                    lineTooLong = false
                    lineBuffer.clear()
                    resetPendingEvent()
                    eventDataTooLarge = true
                } else if (lineBuffer.isEmpty) {
                    if (segmentLength <= maxLineBytes) {
                        val frame = parseLine(
                            bytes = chunk,
                            start = cursor,
                            end = newlineIndex,
                            isDirectChunkSlice = true,
                        )
                        if (frame != null) {
                            val targetList = frames ?: ArrayList<Frame>(2).also { created ->
                                frames = created
                            }
                            targetList.add(frame)
                        }
                    } else {
                        resetPendingEvent()
                        eventDataTooLarge = true
                    }
                } else if (lineBuffer.size + segmentLength <= maxLineBytes) {
                    lineBuffer.append(chunk, cursor, segmentLength)
                    val frame = parseLine(
                        bytes = lineBuffer.buffer,
                        start = 0,
                        end = lineBuffer.size,
                        isDirectChunkSlice = false,
                    )
                    lineBuffer.clear()
                    if (frame != null) {
                        val targetList = frames ?: ArrayList<Frame>(2).also { created ->
                            frames = created
                        }
                        targetList.add(frame)
                    }
                } else {
                    lineBuffer.clear()
                    resetPendingEvent()
                    eventDataTooLarge = true
                }

                val terminatorByte = chunk[newlineIndex]
                cursor = newlineIndex + 1
                if (terminatorByte == carriageReturnByte) {
                    if (cursor < end && chunk[cursor] == lineFeedByte) {
                        cursor += 1
                    } else if (cursor == end) {
                        pendingCarriageReturn = true
                    }
                }
            }
        } finally {
            materializePendingChunkData()
        }

        return frames ?: emptyList()
    }

    fun flush(): Frame? {
        pendingCarriageReturn = false
        if (pendingBomBytes > 0) {
            lineBuffer.append(utf8BomBytes, 0, pendingBomBytes)
            pendingBomBytes = 0
            hasConsumedAnyByte = true
        }
        if (!lineBuffer.isEmpty || lineTooLong) {
            val finalizedFrame = finalizeLine()
            if (finalizedFrame != null) {
                return finalizedFrame
            }
        }
        if (eventDataTooLarge || !hasDataLine) {
            resetPendingEvent()
            return null
        }
        return dispatchPendingEvent()
    }

    private fun finalizeLine(): Frame? {
        if (lineTooLong) {
            lineTooLong = false
            lineBuffer.clear()
            resetPendingEvent()
            eventDataTooLarge = true
            return null
        }
        val frame = parseLine(
            bytes = lineBuffer.buffer,
            start = 0,
            end = lineBuffer.size,
            isDirectChunkSlice = false,
        )
        lineBuffer.clear()
        return frame
    }

    private fun parseLine(
        bytes: ByteArray,
        start: Int,
        end: Int,
        isDirectChunkSlice: Boolean,
    ): Frame? {
        if (start == end) {
            return dispatchPendingEvent()
        }
        if (bytes[start] == colonByte || eventDataTooLarge) {
            return null
        }

        val colonIndex = findByte(bytes, start, end, colonByte)
        val fieldEnd: Int
        val valueStart: Int
        if (colonIndex >= 0) {
            fieldEnd = colonIndex
            val afterColon = colonIndex + 1
            valueStart = if (afterColon < end && bytes[afterColon] == spaceByte) {
                afterColon + 1
            } else {
                afterColon
            }
        } else if (allowColonlessFields) {
            fieldEnd = end
            valueStart = end
        } else {
            return null
        }

        when {
            matchesAscii(bytes, start, fieldEnd, fieldIdBytes) -> {
                if (findByte(bytes, valueStart, end, nulByte) < 0) {
                    val decodedId = String(bytes, valueStart, end - valueStart, Charsets.UTF_8)
                    currentEventId = decodedId
                }
            }

            matchesAscii(bytes, start, fieldEnd, fieldEventBytes) -> {
                currentEventType = resolveEventType(
                    bytes = bytes,
                    start = valueStart,
                    end = end,
                    trim = trimEventType,
                )
            }

            matchesAscii(bytes, start, fieldEnd, fieldDataBytes) -> {
                val valueLength = end - valueStart
                val extraByte = if (hasDataLine) 1 else 0
                if (accumulatedDataBytes + extraByte + valueLength <= maxEventDataBytes) {
                    accumulatedDataBytes += extraByte + valueLength
                    if (!hasDataLine) {
                        hasDataLine = true
                        if (isDirectChunkSlice) {
                            pendingChunkBytes = bytes
                            pendingChunkStart = valueStart
                            pendingChunkLength = valueLength
                        } else {
                            dataBuffer.append(bytes, valueStart, valueLength)
                        }
                    } else {
                        materializePendingChunkData()
                        dataBuffer.append(lineFeedByte)
                        dataBuffer.append(bytes, valueStart, valueLength)
                    }
                } else {
                    resetPendingEvent()
                    eventDataTooLarge = true
                }
            }
        }
        return null
    }

    private fun materializePendingChunkData() {
        val bufferedChunk = pendingChunkBytes ?: return
        dataBuffer.append(bufferedChunk, pendingChunkStart, pendingChunkLength)
        pendingChunkBytes = null
        pendingChunkStart = 0
        pendingChunkLength = 0
    }

    private fun dispatchPendingEvent(): Frame? {
        return try {
            if (eventDataTooLarge || !hasDataLine) {
                null
            } else {
                val resolvedEventId = currentEventId ?: lastEventId
                val directChunk = pendingChunkBytes
                val frame = if (directChunk != null) {
                    dispatch(
                        resolvedEventId,
                        currentEventType,
                        directChunk,
                        pendingChunkStart,
                        pendingChunkLength,
                    )
                } else {
                    dispatch(
                        resolvedEventId,
                        currentEventType,
                        dataBuffer.buffer,
                        0,
                        dataBuffer.size,
                    )
                }
                if (frame != null && currentEventId != null) {
                    lastEventId = currentEventId
                }
                frame
            }
        } finally {
            resetPendingEvent()
        }
    }

    private fun resetPendingEvent() {
        currentEventType = ""
        currentEventId = null
        pendingChunkBytes = null
        pendingChunkStart = 0
        pendingChunkLength = 0
        dataBuffer.clear()
        hasDataLine = false
        accumulatedDataBytes = 0
        eventDataTooLarge = false
    }

    companion object {
        private const val nulByte: Byte = 0x00
        private const val lineFeedByte: Byte = 0x0A
        private const val carriageReturnByte: Byte = 0x0D
        private const val spaceByte: Byte = 0x20
        private const val colonByte: Byte = 0x3A

        private const val eventFriendMessage: String = "friend_message"
        private const val eventFriendMessageRecalled: String = "friend_message_recalled"
        private const val eventFriendReaction: String = "friend_reaction"
        private const val eventFriendTyping: String = "friend_typing"
        private const val eventFriendshipUpdated: String = "friendship_updated"
        private const val eventResync: String = "resync"
        private const val eventCaseMessage: String = "case_message"
        private const val eventCaseUpdated: String = "case_updated"
        private const val eventCaseDeleted: String = "case_deleted"
        private const val eventRedCaseCreated: String = "red_case_created"
        private const val eventRedCaseEscalated: String = "red_case_escalated"

        private val utf8BomBytes: ByteArray = byteArrayOf(0xEF.toByte(), 0xBB.toByte(), 0xBF.toByte())
        private val fieldIdBytes: ByteArray = byteArrayOf(0x69, 0x64)
        private val fieldEventBytes: ByteArray = byteArrayOf(0x65, 0x76, 0x65, 0x6E, 0x74)
        private val fieldDataBytes: ByteArray = byteArrayOf(0x64, 0x61, 0x74, 0x61)

        private fun resolveEventType(
            bytes: ByteArray,
            start: Int,
            end: Int,
            trim: Boolean,
        ): String {
            var sliceStart = start
            var sliceEnd = end
            if (trim) {
                while (sliceStart < sliceEnd && isAsciiWhitespace(bytes[sliceStart])) {
                    sliceStart += 1
                }
                while (sliceEnd > sliceStart && isAsciiWhitespace(bytes[sliceEnd - 1])) {
                    sliceEnd -= 1
                }
            }
            val sliceLength = sliceEnd - sliceStart
            if (sliceLength == 0) {
                return ""
            }
            val matchedEvent = matchKnownEventType(bytes, sliceStart, sliceEnd)
            if (matchedEvent != null) {
                return matchedEvent
            }
            val decoded = String(bytes, sliceStart, sliceLength, Charsets.UTF_8)
            return if (trim) decoded.trim() else decoded
        }

        private fun matchKnownEventType(
            bytes: ByteArray,
            start: Int,
            end: Int,
        ): String? = when (end - start) {
            6 -> if (matchesAsciiLiteral(bytes, start, end, eventResync)) eventResync else null
            12 -> when {
                matchesAsciiLiteral(bytes, start, end, eventCaseMessage) -> eventCaseMessage
                matchesAsciiLiteral(bytes, start, end, eventCaseUpdated) -> eventCaseUpdated
                matchesAsciiLiteral(bytes, start, end, eventCaseDeleted) -> eventCaseDeleted
                else -> null
            }
            13 -> if (matchesAsciiLiteral(bytes, start, end, eventFriendTyping)) eventFriendTyping else null
            14 -> if (matchesAsciiLiteral(bytes, start, end, eventFriendMessage)) eventFriendMessage else null
            15 -> if (matchesAsciiLiteral(bytes, start, end, eventFriendReaction)) eventFriendReaction else null
            16 -> if (matchesAsciiLiteral(bytes, start, end, eventRedCaseCreated)) eventRedCaseCreated else null
            18 -> when {
                matchesAsciiLiteral(bytes, start, end, eventFriendshipUpdated) -> eventFriendshipUpdated
                matchesAsciiLiteral(bytes, start, end, eventRedCaseEscalated) -> eventRedCaseEscalated
                else -> null
            }
            23 -> if (matchesAsciiLiteral(bytes, start, end, eventFriendMessageRecalled)) {
                eventFriendMessageRecalled
            } else {
                null
            }
            else -> null
        }

        private fun isAsciiWhitespace(value: Byte): Boolean {
            val code = value.toInt()
            return code == 0x20 || code in 0x09..0x0D || code in 0x1C..0x1F
        }

        private fun findLineTerminator(
            bytes: ByteArray,
            start: Int,
            end: Int,
        ): Int {
            for (index in start until end) {
                val candidate = bytes[index]
                if (candidate == lineFeedByte || candidate == carriageReturnByte) {
                    return index
                }
            }
            return -1
        }

        private fun findByte(
            bytes: ByteArray,
            start: Int,
            end: Int,
            target: Byte,
        ): Int {
            for (index in start until end) {
                if (bytes[index] == target) {
                    return index
                }
            }
            return -1
        }

        private fun matchesAscii(
            bytes: ByteArray,
            start: Int,
            end: Int,
            expected: ByteArray,
        ): Boolean {
            if (end - start != expected.size) {
                return false
            }
            for (index in expected.indices) {
                if (bytes[start + index] != expected[index]) {
                    return false
                }
            }
            return true
        }

        private fun matchesAsciiLiteral(
            bytes: ByteArray,
            start: Int,
            end: Int,
            expected: String,
        ): Boolean {
            if (end - start != expected.length) {
                return false
            }
            for (index in expected.indices) {
                if (bytes[start + index].toInt() != expected[index].code) {
                    return false
                }
            }
            return true
        }
    }
}
