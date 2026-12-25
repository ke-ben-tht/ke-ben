import {
    FRIEND_REACTION_EMOJIS,
    type FriendEntry,
    type FriendMessage,
    type FriendMessageReaction,
} from '../../../shared/types/api';

const REACTION_EMOJI_ORDER = new Map<string, number>(
    FRIEND_REACTION_EMOJIS.map((emoji, index) => [emoji, index]),
);

const MAX_PARSED_TIMESTAMP_CACHE = 2000;
const parsedTimestampCache = new Map<string, Date>();

export function getCachedMessageDate(raw: string): Date {
    const existing = parsedTimestampCache.get(raw);
    if (existing) {
        parsedTimestampCache.delete(raw);
        parsedTimestampCache.set(raw, existing);
        return existing;
    }
    const parsed = new Date(raw);
    if (parsedTimestampCache.size >= MAX_PARSED_TIMESTAMP_CACHE) {
        const oldestKey = parsedTimestampCache.keys().next().value;
        if (oldestKey !== undefined) {
            parsedTimestampCache.delete(oldestKey);
        }
    }
    parsedTimestampCache.set(raw, parsed);
    return parsed;
}

export function getCachedTimestampMs(raw: string): number {
    if (!raw) {
        return Number.NaN;
    }
    return getCachedMessageDate(raw).getTime();
}

export function areFriendEntriesEqual(left: FriendEntry, right: FriendEntry): boolean {
    return (
        left.friendship_id === right.friendship_id &&
        left.friend_code === right.friend_code &&
        left.display_name === right.display_name &&
        left.status === right.status &&
        left.direction === right.direction &&
        left.last_message_body === right.last_message_body &&
        left.last_message_at === right.last_message_at &&
        Boolean(left.last_message_recalled) === Boolean(right.last_message_recalled) &&
        left.updated_at === right.updated_at
    );
}

export function areFriendListsEqual(
    left: readonly FriendEntry[],
    right: readonly FriendEntry[],
): boolean {
    if (left === right) {
        return true;
    }
    if (left.length !== right.length) {
        return false;
    }
    for (let index = 0; index < left.length; index += 1) {
        if (!areFriendEntriesEqual(left[index], right[index])) {
            return false;
        }
    }
    return true;
}

export function areFriendReactionsEqual(
    left?: readonly FriendMessageReaction[],
    right?: readonly FriendMessageReaction[],
): boolean {
    const leftReactions = left ?? [];
    const rightReactions = right ?? [];
    if (leftReactions === rightReactions) {
        return true;
    }
    if (leftReactions.length !== rightReactions.length) {
        return false;
    }
    for (let index = 0; index < leftReactions.length; index += 1) {
        if (
            leftReactions[index].emoji !== rightReactions[index].emoji ||
            leftReactions[index].count !== rightReactions[index].count ||
            leftReactions[index].reacted_by_me !== rightReactions[index].reacted_by_me
        ) {
            return false;
        }
    }
    return true;
}

export function isFriendMessageRecalled(
    message: Pick<FriendMessage, 'recalled' | 'recalled_at'>,
): boolean {
    return Boolean(message.recalled || message.recalled_at);
}

export function areFriendMessageItemsEqual(left: FriendMessage, right: FriendMessage): boolean {
    if (left === right) {
        return true;
    }
    return (
        left.id === right.id &&
        left.friendship_id === right.friendship_id &&
        left.is_mine === right.is_mine &&
        left.sender_name === right.sender_name &&
        left.body === right.body &&
        left.created_at === right.created_at &&
        isFriendMessageRecalled(left) === isFriendMessageRecalled(right) &&
        (left.recalled_at ?? '') === (right.recalled_at ?? '') &&
        left.reply_to?.message_id === right.reply_to?.message_id &&
        left.reply_to?.sender_name === right.reply_to?.sender_name &&
        left.reply_to?.body === right.reply_to?.body &&
        Boolean(left.reply_to?.recalled) === Boolean(right.reply_to?.recalled) &&
        areFriendReactionsEqual(left.reactions, right.reactions)
    );
}

export function sortReactionsCanonically(
    reactions: readonly FriendMessageReaction[],
): FriendMessageReaction[] {
    return reactions
        .filter((item) => item.count > 0)
        .slice()
        .sort((left, right) => {
            if (left.count !== right.count) {
                return right.count - left.count;
            }
            const leftRank = REACTION_EMOJI_ORDER.get(left.emoji) ?? 999;
            const rightRank = REACTION_EMOJI_ORDER.get(right.emoji) ?? 999;
            if (leftRank !== rightRank) {
                return leftRank - rightRank;
            }
            return left.emoji.localeCompare(right.emoji);
        });
}

export function applyOptimisticReactionToggle(
    reactions: readonly FriendMessageReaction[] | undefined,
    emoji: string,
): FriendMessageReaction[] {
    const current = reactions ?? [];
    const alreadyMine = current.some((item) => item.emoji === emoji && item.reacted_by_me);
    const next: FriendMessageReaction[] = [];

    for (const item of current) {
        if (item.reacted_by_me) {
            const reduced = item.count - 1;
            if (reduced > 0) {
                next.push({ emoji: item.emoji, count: reduced, reacted_by_me: false });
            }
        } else if (item.count > 0) {
            next.push(item);
        }
    }

    if (!alreadyMine) {
        const existingIndex = next.findIndex((item) => item.emoji === emoji);
        if (existingIndex !== -1) {
            next[existingIndex] = {
                emoji,
                count: next[existingIndex].count + 1,
                reacted_by_me: true,
            };
        } else {
            next.push({ emoji, count: 1, reacted_by_me: true });
        }
    }

    return sortReactionsCanonically(next);
}

export function mergePeerReactionsIntoConfirmed(
    confirmed: readonly FriendMessageReaction[],
    incoming: readonly FriendMessageReaction[],
): FriendMessageReaction[] {
    const myConfirmedEmoji = confirmed.find((item) => item.reacted_by_me)?.emoji ?? null;
    const merged: FriendMessageReaction[] = [];

    for (const item of incoming) {
        const peerCount = item.count - (item.reacted_by_me ? 1 : 0);
        if (peerCount > 0) {
            merged.push({
                emoji: item.emoji,
                count: peerCount,
                reacted_by_me: false,
            });
        }
    }

    if (myConfirmedEmoji) {
        const existingIndex = merged.findIndex((item) => item.emoji === myConfirmedEmoji);
        if (existingIndex !== -1) {
            merged[existingIndex] = {
                emoji: myConfirmedEmoji,
                count: merged[existingIndex].count + 1,
                reacted_by_me: true,
            };
        } else {
            merged.push({
                emoji: myConfirmedEmoji,
                count: 1,
                reacted_by_me: true,
            });
        }
    }

    return sortReactionsCanonically(merged);
}

export function normalizeMessageReactions(message: FriendMessage): FriendMessage {
    if (isFriendMessageRecalled(message)) {
        if (message.recalled && message.body === '' && !message.reactions && !message.reply_to) {
            return message;
        }
        return {
            ...message,
            body: '',
            recalled: true,
            reactions: undefined,
            reply_to: undefined,
        };
    }
    if (!message.reactions || message.reactions.length === 0) {
        return message;
    }
    const sorted = sortReactionsCanonically(message.reactions);
    if (areFriendReactionsEqual(message.reactions, sorted)) {
        return message;
    }
    return {
        ...message,
        reactions: sorted.length > 0 ? sorted : undefined,
    };
}

export function patchMessageReactions(
    list: readonly FriendMessage[],
    messageId: string,
    reactions: FriendMessageReaction[],
): FriendMessage[] {
    const index = list.findIndex((item) => item.id === messageId);
    if (index === -1 || isFriendMessageRecalled(list[index])) {
        return list as FriendMessage[];
    }
    const sorted = sortReactionsCanonically(reactions);
    if (areFriendReactionsEqual(list[index].reactions, sorted)) {
        return list as FriendMessage[];
    }
    const next = list.slice();
    next[index] = {
        ...list[index],
        reactions: sorted.length > 0 ? sorted : undefined,
    };
    return next;
}

export function patchMessageRecalled(
    list: readonly FriendMessage[],
    messageId: string,
    recalledAt?: string,
): FriendMessage[] {
    let next: FriendMessage[] | undefined;
    for (let index = 0; index < list.length; index += 1) {
        const message = list[index];
        if (message.id === messageId) {
            const patched = normalizeMessageReactions({
                ...message,
                recalled: true,
                recalled_at: recalledAt || message.recalled_at,
            });
            if (!areFriendMessageItemsEqual(message, patched)) {
                next ??= list.slice();
                next[index] = patched;
            }
        } else if (message.reply_to?.message_id === messageId && !message.reply_to.recalled) {
            next ??= list.slice();
            next[index] = {
                ...message,
                reply_to: { ...message.reply_to, body: '', recalled: true },
            };
        }
    }
    return next ?? (list as FriendMessage[]);
}

export function reconcileFriendMessages(
    existing: readonly FriendMessage[],
    incoming: readonly FriendMessage[],
    preserveIds?: ReadonlySet<string>,
): { messages: FriendMessage[]; addedIds: string[]; changed: boolean } {
    if (existing.length === 0) {
        if (incoming.length === 0) {
            return { messages: existing as FriendMessage[], addedIds: [], changed: false };
        }
        return {
            messages: incoming.slice(),
            addedIds: incoming.map((item) => item.id),
            changed: true,
        };
    }

    const incomingIds = new Set<string>();
    for (const item of incoming) {
        incomingIds.add(item.id);
    }

    const earliestIncomingTimestamp =
        incoming.length > 0 ? getCachedTimestampMs(incoming[0].created_at) : Number.NaN;
    const hasEarliestIncomingTimestamp = !Number.isNaN(earliestIncomingTimestamp);
    const latestIncomingTimestamp =
        incoming.length > 0
            ? getCachedTimestampMs(incoming[incoming.length - 1].created_at)
            : Number.NaN;
    const hasLatestIncomingTimestamp = !Number.isNaN(latestIncomingTimestamp);

    const existingById = new Map<string, FriendMessage>();
    const olderPrefix: FriendMessage[] = [];
    const newerSuffix: FriendMessage[] = [];
    let firstOverlapIndex = -1;

    for (let index = 0; index < existing.length; index += 1) {
        const item = existing[index];
        if (incomingIds.has(item.id)) {
            if (firstOverlapIndex === -1) {
                firstOverlapIndex = index;
            }
            existingById.set(item.id, item);
        }
    }

    if (firstOverlapIndex > 0) {
        for (let index = 0; index < firstOverlapIndex; index += 1) {
            olderPrefix.push(existing[index]);
        }
    }

    const scanStartIndex = firstOverlapIndex > 0 ? firstOverlapIndex : 0;
    for (let index = scanStartIndex; index < existing.length; index += 1) {
        const item = existing[index];
        if (incomingIds.has(item.id)) {
            continue;
        }
        const itemTimestamp = getCachedTimestampMs(item.created_at);
        const isOlderBeforeWindow =
            firstOverlapIndex === -1 &&
            hasEarliestIncomingTimestamp &&
            !Number.isNaN(itemTimestamp) &&
            itemTimestamp < earliestIncomingTimestamp;
        if (isOlderBeforeWindow) {
            olderPrefix.push(item);
            continue;
        }
        const isNewerOrEqual =
            hasLatestIncomingTimestamp &&
            !Number.isNaN(itemTimestamp) &&
            itemTimestamp >= latestIncomingTimestamp;
        if (preserveIds?.has(item.id) || isNewerOrEqual) {
            newerSuffix.push(item);
        }
    }

    const next: FriendMessage[] = olderPrefix;
    const addedIds: string[] = [];

    for (const item of incoming) {
        const prev = existingById.get(item.id);
        if (prev && areFriendMessageItemsEqual(prev, item)) {
            next.push(prev);
        } else {
            next.push(item);
            if (!prev) {
                addedIds.push(item.id);
            }
        }
    }
    for (const item of newerSuffix) {
        next.push(item);
    }

    let changed = next.length !== existing.length;
    if (!changed) {
        for (let index = 0; index < next.length; index += 1) {
            if (next[index] !== existing[index]) {
                changed = true;
                break;
            }
        }
    }

    if (!changed) {
        return { messages: existing as FriendMessage[], addedIds: [], changed: false };
    }
    return { messages: next, addedIds, changed: true };
}

export function mergeDeltaFriendMessages(
    existing: readonly FriendMessage[],
    delta: readonly FriendMessage[],
): { messages: FriendMessage[]; addedIds: string[]; changed: boolean } {
    if (delta.length === 0) {
        return { messages: existing as FriendMessage[], addedIds: [], changed: false };
    }
    if (delta.length === 1) {
        const single = delta[0];
        for (let index = existing.length - 1; index >= 0; index -= 1) {
            if (existing[index].id === single.id) {
                if (areFriendMessageItemsEqual(existing[index], single)) {
                    return { messages: existing as FriendMessage[], addedIds: [], changed: false };
                }
                const next = existing.slice();
                next[index] = single;
                return { messages: next, addedIds: [], changed: true };
            }
        }
        return {
            messages: [...existing, single],
            addedIds: [single.id],
            changed: true,
        };
    }
    const indexById = new Map<string, number>();
    for (let index = 0; index < existing.length; index += 1) {
        indexById.set(existing[index].id, index);
    }
    let next: FriendMessage[] | null = null;
    const addedIds: string[] = [];

    for (const item of delta) {
        const existingIndex = indexById.get(item.id);
        if (existingIndex !== undefined) {
            const currentItem = (next ?? existing)[existingIndex];
            if (!areFriendMessageItemsEqual(currentItem, item)) {
                if (!next) {
                    next = existing.slice();
                }
                next[existingIndex] = item;
            }
        } else {
            if (!next) {
                next = existing.slice();
            }
            indexById.set(item.id, next.length);
            next.push(item);
            addedIds.push(item.id);
        }
    }

    if (!next) {
        return { messages: existing as FriendMessage[], addedIds: [], changed: false };
    }
    return { messages: next, addedIds, changed: true };
}

export function prependOlderFriendMessages(
    existing: readonly FriendMessage[],
    older: readonly FriendMessage[],
): { messages: FriendMessage[]; changed: boolean } {
    if (older.length === 0) {
        return { messages: existing as FriendMessage[], changed: false };
    }
    const existingIds = new Set<string>();
    for (const item of existing) {
        existingIds.add(item.id);
    }
    const prefix: FriendMessage[] = [];
    for (const item of older) {
        if (!existingIds.has(item.id)) {
            existingIds.add(item.id);
            prefix.push(item);
        }
    }
    if (prefix.length === 0) {
        return { messages: existing as FriendMessage[], changed: false };
    }
    return {
        messages: prefix.concat(existing as FriendMessage[]),
        changed: true,
    };
}

export function upsertFriendEntry(
    list: readonly FriendEntry[],
    entry: FriendEntry,
): FriendEntry[] {
    const index = list.findIndex((item) => item.friendship_id === entry.friendship_id);
    if (index === -1) {
        return [entry, ...list];
    }
    const existing = list[index];
    if (existing.status === 'accepted' && entry.status === 'pending') {
        return list as FriendEntry[];
    }
    const existingUpdatedAt = getCachedTimestampMs(existing.updated_at);
    const incomingUpdatedAt = getCachedTimestampMs(entry.updated_at);
    if (
        !Number.isNaN(existingUpdatedAt) &&
        !Number.isNaN(incomingUpdatedAt) &&
        incomingUpdatedAt < existingUpdatedAt
    ) {
        return list as FriendEntry[];
    }
    if (areFriendEntriesEqual(existing, entry)) {
        return list as FriendEntry[];
    }
    const next = list.slice();
    next[index] = entry;
    return next;
}
