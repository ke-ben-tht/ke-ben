package com.keben.app.core.models

import androidx.compose.runtime.Immutable
import java.time.Duration
import java.time.Instant
import kotlinx.serialization.ExperimentalSerializationApi
import kotlinx.serialization.KSerializer
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.SerializationException
import kotlinx.serialization.builtins.ListSerializer
import kotlinx.serialization.builtins.nullable
import kotlinx.serialization.builtins.serializer
import kotlinx.serialization.descriptors.SerialDescriptor
import kotlinx.serialization.descriptors.buildClassSerialDescriptor
import kotlinx.serialization.encoding.CompositeDecoder
import kotlinx.serialization.encoding.Decoder
import kotlinx.serialization.encoding.Encoder
import kotlinx.serialization.encoding.decodeStructure
import kotlinx.serialization.encoding.encodeStructure

@Immutable
@Serializable
data class FriendLookupResult(
    @SerialName("friend_code")
    val friendCode: String,
    @SerialName("display_name")
    val displayName: String,
    val relation: String,
    @SerialName("friendship_id")
    val friendshipId: String? = null,
)

@Immutable
@Serializable
data class FriendEntry(
    @SerialName("friendship_id")
    val friendshipId: String,
    @SerialName("friend_code")
    val friendCode: String,
    @SerialName("display_name")
    val displayName: String,
    val status: String,
    val direction: String? = null,
    @SerialName("last_message_body")
    val lastMessageBody: String? = null,
    @SerialName("last_message_at")
    val lastMessageAt: String? = null,
    @SerialName("last_message_recalled")
    val lastMessageRecalled: Boolean? = null,
    @SerialName("created_at")
    val createdAt: String,
    @SerialName("updated_at")
    val updatedAt: String,
) {
    val id: String
        get() = friendshipId
}

@Serializable
data class FriendsListResponse(
    val friends: List<FriendEntry> = emptyList(),
)

@Immutable
@Serializable
data class FriendMessageReaction(
    val emoji: String,
    val count: Int,
    @SerialName("reacted_by_me")
    val reactedByMe: Boolean = false,
)

@Immutable
@Serializable(with = FriendMessageReplySerializer::class)
class FriendMessageReply(
    val messageId: String,
    val senderName: String = "",
    body: String = "",
    val recalled: Boolean = false,
) {
    val body: String = if (recalled) "" else body

    fun copy(
        messageId: String = this.messageId,
        senderName: String = this.senderName,
        body: String = this.body,
        recalled: Boolean = this.recalled,
    ): FriendMessageReply = FriendMessageReply(
        messageId = messageId,
        senderName = senderName,
        body = body,
        recalled = recalled,
    )

    override fun equals(other: Any?): Boolean {
        if (this === other) return true
        if (other !is FriendMessageReply) return false
        return messageId == other.messageId &&
            senderName == other.senderName &&
            body == other.body &&
            recalled == other.recalled
    }

    override fun hashCode(): Int {
        var result = messageId.hashCode()
        result = 31 * result + senderName.hashCode()
        result = 31 * result + body.hashCode()
        result = 31 * result + recalled.hashCode()
        return result
    }

    override fun toString(): String =
        "FriendMessageReply(messageId=$messageId, senderName=$senderName, body=$body, recalled=$recalled)"
}

@OptIn(ExperimentalSerializationApi::class)
object FriendMessageReplySerializer : KSerializer<FriendMessageReply> {
    private val stringSerializer = String.serializer()
    private val booleanSerializer = Boolean.serializer()
    private val nullableStringSerializer = stringSerializer.nullable
    private val nullableBooleanSerializer = booleanSerializer.nullable

    override val descriptor: SerialDescriptor = buildClassSerialDescriptor(
        "com.keben.app.core.models.FriendMessageReply",
    ) {
        element("message_id", stringSerializer.descriptor)
        element("sender_name", nullableStringSerializer.descriptor, isOptional = true)
        element("body", nullableStringSerializer.descriptor, isOptional = true)
        element("recalled", nullableBooleanSerializer.descriptor, isOptional = true)
    }

    override fun serialize(encoder: Encoder, value: FriendMessageReply) {
        encoder.encodeStructure(descriptor) {
            encodeStringElement(descriptor, 0, value.messageId)
            if (shouldEncodeElementDefault(descriptor, 1) || value.senderName.isNotEmpty()) {
                encodeStringElement(descriptor, 1, value.senderName)
            }
            if (shouldEncodeElementDefault(descriptor, 2) || value.body.isNotEmpty()) {
                encodeStringElement(descriptor, 2, value.body)
            }
            if (shouldEncodeElementDefault(descriptor, 3) || value.recalled) {
                encodeBooleanElement(descriptor, 3, value.recalled)
            }
        }
    }

    override fun deserialize(decoder: Decoder): FriendMessageReply = decoder.decodeStructure(descriptor) {
        var messageId: String? = null
        var senderName = ""
        var body = ""
        var recalled = false

        if (decodeSequentially()) {
            messageId = decodeStringElement(descriptor, 0)
            senderName = decodeNullableSerializableElement(descriptor, 1, nullableStringSerializer).orEmpty()
            body = decodeNullableSerializableElement(descriptor, 2, nullableStringSerializer).orEmpty()
            recalled = decodeNullableSerializableElement(descriptor, 3, nullableBooleanSerializer) ?: false
        } else {
            while (true) {
                when (val index = decodeElementIndex(descriptor)) {
                    0 -> messageId = decodeStringElement(descriptor, 0)
                    1 -> senderName = decodeNullableSerializableElement(
                        descriptor,
                        1,
                        nullableStringSerializer,
                    ).orEmpty()
                    2 -> body = decodeNullableSerializableElement(
                        descriptor,
                        2,
                        nullableStringSerializer,
                    ).orEmpty()
                    3 -> recalled = decodeNullableSerializableElement(
                        descriptor,
                        3,
                        nullableBooleanSerializer,
                    ) ?: false
                    CompositeDecoder.DECODE_DONE -> break
                    else -> throw SerializationException("Unexpected index $index")
                }
            }
        }

        FriendMessageReply(
            messageId = messageId ?: throw SerializationException("Missing required field 'message_id'"),
            senderName = senderName,
            body = body,
            recalled = recalled,
        )
    }
}

@Immutable
@Serializable(with = FriendMessageSerializer::class)
class FriendMessage(
    val id: String,
    val friendshipId: String,
    val isMine: Boolean,
    val senderName: String,
    body: String,
    val createdAt: String,
    recalled: Boolean = false,
    val recalledAt: String? = null,
    reactions: List<FriendMessageReaction> = emptyList(),
    replyTo: FriendMessageReply? = null,
) {
    val recalled: Boolean = recalled || !recalledAt.isNullOrBlank()
    val body: String = if (this.recalled) "" else body
    val reactions: List<FriendMessageReaction> = if (this.recalled) emptyList() else reactions
    val replyTo: FriendMessageReply? = if (this.recalled) null else replyTo

    fun copy(
        id: String = this.id,
        friendshipId: String = this.friendshipId,
        isMine: Boolean = this.isMine,
        senderName: String = this.senderName,
        body: String = this.body,
        createdAt: String = this.createdAt,
        recalled: Boolean = this.recalled,
        recalledAt: String? = this.recalledAt,
        reactions: List<FriendMessageReaction> = this.reactions,
        replyTo: FriendMessageReply? = this.replyTo,
    ): FriendMessage = FriendMessage(
        id = id,
        friendshipId = friendshipId,
        isMine = isMine,
        senderName = senderName,
        body = body,
        createdAt = createdAt,
        recalled = recalled,
        recalledAt = recalledAt,
        reactions = reactions,
        replyTo = replyTo,
    )

    fun isWithinRecallWindow(nowInstant: Instant = Instant.now()): Boolean {
        if (!isMine || recalled) {
            return false
        }
        val createdInstant = CaseTextFormat.parseTimestamp(createdAt) ?: return false
        val elapsed = Duration.between(createdInstant, nowInstant)
        return elapsed <= recallWindowDuration
    }

    override fun equals(other: Any?): Boolean {
        if (this === other) return true
        if (other !is FriendMessage) return false
        return id == other.id &&
            friendshipId == other.friendshipId &&
            isMine == other.isMine &&
            senderName == other.senderName &&
            body == other.body &&
            createdAt == other.createdAt &&
            recalled == other.recalled &&
            recalledAt == other.recalledAt &&
            reactions == other.reactions &&
            replyTo == other.replyTo
    }

    override fun hashCode(): Int {
        var result = id.hashCode()
        result = 31 * result + friendshipId.hashCode()
        result = 31 * result + isMine.hashCode()
        result = 31 * result + senderName.hashCode()
        result = 31 * result + body.hashCode()
        result = 31 * result + createdAt.hashCode()
        result = 31 * result + recalled.hashCode()
        result = 31 * result + (recalledAt?.hashCode() ?: 0)
        result = 31 * result + reactions.hashCode()
        result = 31 * result + (replyTo?.hashCode() ?: 0)
        return result
    }

    override fun toString(): String =
        "FriendMessage(id=$id, friendshipId=$friendshipId, isMine=$isMine, " +
            "senderName=$senderName, body=$body, createdAt=$createdAt, " +
            "recalled=$recalled, recalledAt=$recalledAt, reactions=$reactions, replyTo=$replyTo)"

    companion object {
        const val recallWindowSeconds: Long = 900L
        const val recalledPlaceholder: String = "Tin nhắn đã được thu hồi"
        private val recallWindowDuration: Duration = Duration.ofSeconds(recallWindowSeconds)
    }
}

@OptIn(ExperimentalSerializationApi::class)
object FriendMessageSerializer : KSerializer<FriendMessage> {
    private val stringSerializer = String.serializer()
    private val booleanSerializer = Boolean.serializer()
    private val nullableStringSerializer = stringSerializer.nullable
    private val reactionsListSerializer = ListSerializer(FriendMessageReaction.serializer())
    private val replySerializer = FriendMessageReply.serializer()
    private val nullableReplySerializer = replySerializer.nullable

    override val descriptor: SerialDescriptor = buildClassSerialDescriptor(
        "com.keben.app.core.models.FriendMessage",
    ) {
        element("id", stringSerializer.descriptor)
        element("friendship_id", stringSerializer.descriptor)
        element("is_mine", booleanSerializer.descriptor)
        element("sender_name", stringSerializer.descriptor)
        element("body", stringSerializer.descriptor, isOptional = true)
        element("created_at", stringSerializer.descriptor)
        element("recalled", booleanSerializer.descriptor, isOptional = true)
        element("recalled_at", nullableStringSerializer.descriptor, isOptional = true)
        element("reactions", reactionsListSerializer.descriptor, isOptional = true)
        element("reply_to", nullableReplySerializer.descriptor, isOptional = true)
    }

    override fun serialize(encoder: Encoder, value: FriendMessage) {
        encoder.encodeStructure(descriptor) {
            encodeStringElement(descriptor, 0, value.id)
            encodeStringElement(descriptor, 1, value.friendshipId)
            encodeBooleanElement(descriptor, 2, value.isMine)
            encodeStringElement(descriptor, 3, value.senderName)
            if (shouldEncodeElementDefault(descriptor, 4) || value.body.isNotEmpty()) {
                encodeStringElement(descriptor, 4, value.body)
            }
            encodeStringElement(descriptor, 5, value.createdAt)
            if (shouldEncodeElementDefault(descriptor, 6) || value.recalled) {
                encodeBooleanElement(descriptor, 6, value.recalled)
            }
            if (shouldEncodeElementDefault(descriptor, 7) || value.recalledAt != null) {
                encodeNullableSerializableElement(
                    descriptor,
                    7,
                    stringSerializer,
                    value.recalledAt,
                )
            }
            if (shouldEncodeElementDefault(descriptor, 8) || value.reactions.isNotEmpty()) {
                encodeSerializableElement(
                    descriptor,
                    8,
                    reactionsListSerializer,
                    value.reactions,
                )
            }
            if (shouldEncodeElementDefault(descriptor, 9) || value.replyTo != null) {
                encodeNullableSerializableElement(
                    descriptor,
                    9,
                    replySerializer,
                    value.replyTo,
                )
            }
        }
    }

    override fun deserialize(decoder: Decoder): FriendMessage = decoder.decodeStructure(descriptor) {
        var id: String? = null
        var friendshipId: String? = null
        var isMine = false
        var hasIsMine = false
        var senderName: String? = null
        var body = ""
        var createdAt: String? = null
        var recalled = false
        var recalledAt: String? = null
        var reactions: List<FriendMessageReaction> = emptyList()
        var replyTo: FriendMessageReply? = null

        if (decodeSequentially()) {
            id = decodeStringElement(descriptor, 0)
            friendshipId = decodeStringElement(descriptor, 1)
            isMine = decodeBooleanElement(descriptor, 2)
            hasIsMine = true
            senderName = decodeStringElement(descriptor, 3)
            body = decodeStringElement(descriptor, 4)
            createdAt = decodeStringElement(descriptor, 5)
            recalled = decodeBooleanElement(descriptor, 6)
            recalledAt = decodeNullableSerializableElement(descriptor, 7, nullableStringSerializer)
            reactions = decodeSerializableElement(descriptor, 8, reactionsListSerializer)
            replyTo = decodeNullableSerializableElement(descriptor, 9, nullableReplySerializer)
        } else {
            while (true) {
                when (val index = decodeElementIndex(descriptor)) {
                    0 -> id = decodeStringElement(descriptor, 0)
                    1 -> friendshipId = decodeStringElement(descriptor, 1)
                    2 -> {
                        isMine = decodeBooleanElement(descriptor, 2)
                        hasIsMine = true
                    }
                    3 -> senderName = decodeStringElement(descriptor, 3)
                    4 -> body = decodeStringElement(descriptor, 4)
                    5 -> createdAt = decodeStringElement(descriptor, 5)
                    6 -> recalled = decodeBooleanElement(descriptor, 6)
                    7 -> recalledAt = decodeNullableSerializableElement(
                        descriptor,
                        7,
                        nullableStringSerializer,
                    )
                    8 -> reactions = decodeSerializableElement(descriptor, 8, reactionsListSerializer)
                    9 -> replyTo = decodeNullableSerializableElement(
                        descriptor,
                        9,
                        nullableReplySerializer,
                    )
                    CompositeDecoder.DECODE_DONE -> break
                    else -> throw SerializationException("Unexpected index $index")
                }
            }
        }

        FriendMessage(
            id = id ?: throw SerializationException("Missing required field 'id'"),
            friendshipId = friendshipId ?: throw SerializationException("Missing required field 'friendship_id'"),
            isMine = if (hasIsMine) {
                isMine
            } else {
                throw SerializationException("Missing required field 'is_mine'")
            },
            senderName = senderName ?: throw SerializationException("Missing required field 'sender_name'"),
            body = body,
            createdAt = createdAt ?: throw SerializationException("Missing required field 'created_at'"),
            recalled = recalled,
            recalledAt = recalledAt,
            reactions = reactions,
            replyTo = replyTo,
        )
    }
}

@Serializable
data class FriendMessageReactionResult(
    @SerialName("friendship_id")
    val friendshipId: String,
    @SerialName("message_id")
    val messageId: String,
    @SerialName("my_reaction")
    val myReaction: String? = null,
    val reactions: List<FriendMessageReaction> = emptyList(),
)

@Serializable
data class FriendMessagesResponse(
    val friendship: FriendEntry,
    val messages: List<FriendMessage> = emptyList(),
    @SerialName("has_more")
    val hasMore: Boolean? = null,
)

@Serializable
data class FriendSseEvent(
    val type: String = "",
    @SerialName("friendship_id")
    val friendshipId: String? = null,
    val action: String? = null,
    val message: FriendMessage? = null,
    @SerialName("message_id")
    val messageId: String? = null,
    val reactions: List<FriendMessageReaction>? = null,
    @SerialName("is_latest_message")
    val isLatestMessage: Boolean? = null,
    @SerialName("recalled_at")
    val recalledAt: String? = null,
    @SerialName("is_typing")
    val isTyping: Boolean? = null,
    @SerialName("expires_in_ms")
    val expiresInMs: Int? = null,
    val friendship: FriendEntry? = null,
    @SerialName("created_at")
    val createdAt: String? = null,
)
