package com.keben.app.core.models

object FriendReactionPalette {
    val emojis: List<String> = listOf("👍", "❤️", "😂", "😮", "😢", "🙏")

    private val reactionComparator: Comparator<FriendMessageReaction> =
        Comparator { left, right ->
            val countComparison = right.count.compareTo(left.count)
            if (countComparison != 0) {
                return@Comparator countComparison
            }
            val sortIndexComparison = sortIndex(left.emoji).compareTo(sortIndex(right.emoji))
            if (sortIndexComparison != 0) {
                return@Comparator sortIndexComparison
            }
            left.emoji.compareTo(right.emoji)
        }

    fun sortIndex(emoji: String): Int = when (emoji) {
        "👍" -> 0
        "❤️" -> 1
        "😂" -> 2
        "😮" -> 3
        "😢" -> 4
        "🙏" -> 5
        else -> 6
    }

    fun accessibilityLabel(emoji: String): String = when (emoji) {
        "👍" -> "Thích"
        "❤️" -> "Yêu thích"
        "😂" -> "Haha"
        "😮" -> "Bất ngờ"
        "😢" -> "Buồn"
        "🙏" -> "Cảm ơn"
        else -> emoji
    }

    fun ordered(reactions: List<FriendMessageReaction>): List<FriendMessageReaction> {
        if (reactions.isEmpty()) {
            return emptyList()
        }
        if (reactions.size == 1) {
            val single = reactions[0]
            return if (single.count > 0) listOf(single) else emptyList()
        }
        val filtered = ArrayList<FriendMessageReaction>(reactions.size)
        for (reaction in reactions) {
            if (reaction.count > 0) {
                filtered.add(reaction)
            }
        }
        if (filtered.isEmpty()) {
            return emptyList()
        }
        if (filtered.size > 1) {
            filtered.sortWith(reactionComparator)
        }
        return filtered
    }

    fun applyingOptimisticToggle(
        emoji: String,
        current: List<FriendMessageReaction>,
    ): List<FriendMessageReaction> {
        val counts = LinkedHashMap<String, MutableReactionCount>(current.size + 1)
        var previousMine: String? = null
        for (item in current) {
            if (item.count <= 0) {
                continue
            }
            counts[item.emoji] = MutableReactionCount(
                count = item.count,
                reactedByMe = item.reactedByMe,
            )
            if (item.reactedByMe) {
                previousMine = item.emoji
            }
        }

        if (previousMine == emoji) {
            val existing = counts[emoji]
            if (existing != null) {
                existing.count -= 1
                if (existing.count > 0) {
                    existing.reactedByMe = false
                } else {
                    counts.remove(emoji)
                }
            }
        } else {
            if (previousMine != null) {
                val existingPrevious = counts[previousMine]
                if (existingPrevious != null) {
                    existingPrevious.count -= 1
                    if (existingPrevious.count > 0) {
                        existingPrevious.reactedByMe = false
                    } else {
                        counts.remove(previousMine)
                    }
                }
            }
            val existingTarget = counts[emoji]
            if (existingTarget != null) {
                existingTarget.count += 1
                existingTarget.reactedByMe = true
            } else {
                counts[emoji] = MutableReactionCount(count = 1, reactedByMe = true)
            }
        }

        if (counts.isEmpty()) {
            return emptyList()
        }
        val result = ArrayList<FriendMessageReaction>(counts.size)
        for ((reactionEmoji, state) in counts) {
            result.add(
                FriendMessageReaction(
                    emoji = reactionEmoji,
                    count = state.count,
                    reactedByMe = state.reactedByMe,
                ),
            )
        }
        if (result.size > 1) {
            result.sortWith(reactionComparator)
        }
        return result
    }

    private class MutableReactionCount(
        var count: Int,
        var reactedByMe: Boolean,
    )
}
