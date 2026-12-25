import { describe, expect, it } from 'vitest';
import {
    FRIEND_REACTION_EMOJIS,
    type FriendEntry,
    type FriendMessage,
    type FriendMessageReaction,
} from '../../../shared/types/api';
import {
    applyOptimisticReactionToggle,
    mergeDeltaFriendMessages,
    mergePeerReactionsIntoConfirmed,
    normalizeMessageReactions,
    patchMessageReactions,
    patchMessageRecalled,
    prependOlderFriendMessages,
    reconcileFriendMessages,
    sortReactionsCanonically,
    upsertFriendEntry,
} from './friendsReconcile';

function createSeededRng(seed: number): () => number {
    let state = seed >>> 0;
    return () => {
        state = (state + 0x6d2b79f5) >>> 0;
        let t = Math.imul(state ^ (state >>> 15), 1 | state);
        t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
        return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
    };
}

function pick<T>(rng: () => number, items: readonly T[]): T {
    return items[Math.floor(rng() * items.length)];
}

function makeMessage(
    id: string,
    minuteOffset: number,
    options?: Partial<FriendMessage>,
): FriendMessage {
    const createdAt = new Date(Date.UTC(2026, 11, 10, 8, minuteOffset, 0)).toISOString();
    return {
        id,
        friendship_id: 'fr_fuzz',
        is_mine: minuteOffset % 2 === 0,
        sender_name: minuteOffset % 2 === 0 ? 'Minh An' : 'Lan Chi',
        body: `Tin nhắn ${id}`,
        created_at: createdAt,
        ...options,
    };
}

const REACTION_EMOJI_RANK = new Map<string, number>(
    FRIEND_REACTION_EMOJIS.map((emoji, index) => [emoji, index]),
);

function isReactionPairCanonical(
    left: FriendMessageReaction,
    right: FriendMessageReaction,
): boolean {
    if (left.count !== right.count) {
        return left.count > right.count;
    }
    const leftRank = REACTION_EMOJI_RANK.get(left.emoji) ?? 999;
    const rightRank = REACTION_EMOJI_RANK.get(right.emoji) ?? 999;
    if (leftRank !== rightRank) {
        return leftRank <= rightRank;
    }
    return left.emoji.localeCompare(right.emoji) <= 0;
}

function assertMessageListInvariants(messages: readonly FriendMessage[]): void {
    const seenIds = new Set<string>();
    const recalledIds = new Set<string>();
    for (const msg of messages) {
        if (seenIds.has(msg.id)) {
            expect.fail(`duplicate message id: ${msg.id}`);
        }
        seenIds.add(msg.id);
        if (msg.recalled || msg.recalled_at) {
            recalledIds.add(msg.id);
            if (msg.body !== '' || msg.reactions !== undefined || msg.reply_to !== undefined) {
                expect.fail(`recalled message ${msg.id} retained sensitive fields`);
            }
        }
        if (msg.reactions) {
            const reactions: readonly FriendMessageReaction[] = msg.reactions;
            const seenEmojis = new Set<string>();
            let myCount = 0;
            for (let idx = 0; idx < reactions.length; idx += 1) {
                const reaction = reactions[idx];
                if (reaction.count <= 0) {
                    expect.fail(`non-positive reaction count on ${msg.id}: ${reaction.count}`);
                }
                if (seenEmojis.has(reaction.emoji)) {
                    expect.fail(`duplicate reaction emoji ${reaction.emoji} on ${msg.id}`);
                }
                seenEmojis.add(reaction.emoji);
                if (reaction.reacted_by_me) {
                    myCount += 1;
                }
                if (idx > 0 && !isReactionPairCanonical(reactions[idx - 1], reaction)) {
                    expect(reactions).toEqual(sortReactionsCanonically(reactions));
                }
            }
            if (myCount > 1) {
                expect.fail(`multiple reacted_by_me entries on ${msg.id}: ${myCount}`);
            }
        }
    }
    for (const msg of messages) {
        if (msg.reply_to && recalledIds.has(msg.reply_to.message_id)) {
            if (msg.reply_to.recalled !== true || msg.reply_to.body !== '') {
                expect.fail(`reply_to on ${msg.id} did not mask recalled target ${msg.reply_to.message_id}`);
            }
        }
    }
}

interface PendingDrainOp {
    drainId: number;
    startEpoch: number;
    sentVersion: number;
    emojiToSend: string;
    serverSnapshotAfterToggle: FriendMessageReaction[];
    succeeds: boolean;
}

describe('friendsReconcile deterministic seeded fuzz and property tests', () => {
    it('preserves uniqueness, canonical reactions, and recall invariants across 250 seeded reconciliation sequences', () => {
        const rng = createSeededRng(20261219);

        for (let trial = 0; trial < 250; trial += 1) {
            let messages: FriendMessage[] = [];
            let nextSeq = 1;

            for (let step = 0; step < 30; step += 1) {
                const action = Math.floor(rng() * 6);
                if (action === 0) {
                    const count = 1 + Math.floor(rng() * 4);
                    const delta: FriendMessage[] = [];
                    for (let idx = 0; idx < count; idx += 1) {
                        const seq = nextSeq++;
                        const replyTarget =
                            messages.length > 0 && rng() < 0.35 ? pick(rng, messages) : undefined;
                        delta.push(
                            normalizeMessageReactions(
                                makeMessage(`m_${seq}`, seq, {
                                    reply_to:
                                        replyTarget && !replyTarget.recalled
                                            ? {
                                                  message_id: replyTarget.id,
                                                  sender_name: replyTarget.sender_name,
                                                  body: replyTarget.body,
                                              }
                                            : undefined,
                                }),
                            ),
                        );
                    }
                    messages = mergeDeltaFriendMessages(messages, delta).messages;
                } else if (action === 1) {
                    const olderCount = 1 + Math.floor(rng() * 3);
                    const older: FriendMessage[] = [];
                    for (let idx = 0; idx < olderCount; idx += 1) {
                        const reuseExisting = messages.length > 0 && rng() < 0.25;
                        older.push(
                            reuseExisting
                                ? pick(rng, messages)
                                : makeMessage(`old_${trial}_${step}_${idx}`, -(step * 10 + idx)),
                        );
                    }
                    messages = prependOlderFriendMessages(messages, older).messages;
                } else if (action === 2 && messages.length > 0) {
                    const sliceStart = Math.floor(rng() * messages.length);
                    const incomingWindow = messages.slice(sliceStart).map((item) => {
                        if (item.recalled || rng() < 0.5) {
                            return item;
                        }
                        const emoji = pick(rng, FRIEND_REACTION_EMOJIS);
                        return normalizeMessageReactions({
                            ...item,
                            reactions: applyOptimisticReactionToggle(item.reactions, emoji),
                        });
                    });
                    const extraNew = makeMessage(`win_${nextSeq}`, nextSeq++);
                    const preserveIds = new Set<string>();
                    if (messages.length > 0 && rng() < 0.4) {
                        preserveIds.add(pick(rng, messages).id);
                    }
                    messages = reconcileFriendMessages(
                        messages,
                        [...incomingWindow, extraNew],
                        preserveIds,
                    ).messages;
                } else if (action === 3 && messages.length > 0) {
                    const target = pick(rng, messages);
                    const emoji = pick(rng, FRIEND_REACTION_EMOJIS);
                    const toggled = applyOptimisticReactionToggle(target.reactions, emoji);
                    messages = patchMessageReactions(messages, target.id, toggled);
                } else if (action === 4 && messages.length > 0) {
                    const target = pick(rng, messages);
                    const peerEmoji = pick(rng, FRIEND_REACTION_EMOJIS);
                    const peerPayload: FriendMessageReaction[] = [
                        { emoji: peerEmoji, count: 1 + Math.floor(rng() * 2), reacted_by_me: rng() < 0.5 },
                    ];
                    const merged = mergePeerReactionsIntoConfirmed(
                        target.reactions ?? [],
                        peerPayload,
                    );
                    messages = patchMessageReactions(messages, target.id, merged);
                } else if (action === 5 && messages.length > 0) {
                    const target = pick(rng, messages);
                    messages = patchMessageRecalled(
                        messages,
                        target.id,
                        '2026-12-10T09:00:00Z',
                    );
                }
                assertMessageListInvariants(messages);
            }
        }
    });

    it('never downgrades accepted friendships to pending or overwrites newer updated_at entries', () => {
        const rng = createSeededRng(998877);
        let list: FriendEntry[] = [];
        for (let step = 0; step < 120; step += 1) {
            const id = `fr_${Math.floor(rng() * 5)}`;
            const existing = list.find((entry) => entry.friendship_id === id);
            const minute = Math.floor(rng() * 60);
            const candidate: FriendEntry = {
                friendship_id: id,
                friend_code: `FR-${id.toUpperCase()}`,
                display_name: `Bạn ${id}`,
                status: rng() < 0.5 ? 'accepted' : 'pending',
                created_at: '2026-12-10T08:00:00Z',
                updated_at: new Date(Date.UTC(2026, 11, 10, 8, minute, 0)).toISOString(),
            };
            const next = upsertFriendEntry(list, candidate);
            const after = next.find((entry) => entry.friendship_id === id);
            expect(after).toBeDefined();
            if (existing?.status === 'accepted') {
                expect(after!.status).toBe('accepted');
            }
            if (existing) {
                expect(Date.parse(after!.updated_at)).toBeGreaterThanOrEqual(
                    Date.parse(existing.updated_at),
                );
            }
            list = next;
        }
    });

    it('converges reaction drain queue with empty tracking maps across seeded eviction, SSE, and out-of-order HTTP interleavings', () => {
        const rng = createSeededRng(77112233);
        const messageId = 'msg_fuzz';

        for (let trial = 0; trial < 200; trial += 1) {
            let nextEpoch = 0;
            const inFlight = new Map<string, number>();
            const epochByMsg = new Map<string, number>();
            const draining = new Set<string>();
            const pending = new Map<string, FriendMessageReaction[]>();
            const confirmed = new Map<string, FriendMessageReaction[]>();
            const desired = new Map<string, string | null>();
            const intentVersion = new Map<string, number>();
            const sseDuringPending = new Map<string, FriendMessageReaction[]>();
            const queue: PendingDrainOp[] = [];

            let serverMyEmoji: string | null = null;
            let serverPeerEmoji: string | null = null;
            let uiReactions: FriendMessageReaction[] = [];
            let nextDrainId = 1;

            const buildServerReactions = (): FriendMessageReaction[] => {
                const counts = new Map<string, { count: number; mine: boolean }>();
                if (serverPeerEmoji) {
                    counts.set(serverPeerEmoji, { count: 1, mine: false });
                }
                if (serverMyEmoji) {
                    const prev = counts.get(serverMyEmoji);
                    counts.set(serverMyEmoji, {
                        count: (prev?.count ?? 0) + 1,
                        mine: true,
                    });
                }
                return sortReactionsCanonically(
                    Array.from(counts.entries()).map(([emoji, info]) => ({
                        emoji,
                        count: info.count,
                        reacted_by_me: info.mine,
                    })),
                );
            };

            const clearForEviction = () => {
                if ((inFlight.get(messageId) ?? 0) > 0) {
                    nextEpoch += 1;
                    epochByMsg.set(messageId, nextEpoch);
                } else {
                    epochByMsg.delete(messageId);
                }
                pending.delete(messageId);
                confirmed.delete(messageId);
                desired.delete(messageId);
                intentVersion.delete(messageId);
                draining.delete(messageId);
                sseDuringPending.delete(messageId);
            };

            const startDrainIfIdle = () => {
                if (draining.has(messageId)) {
                    return;
                }
                const target = desired.get(messageId);
                if (target === undefined) {
                    return;
                }
                const currentConfirmed = confirmed.get(messageId) ?? [];
                const confirmedMine =
                    currentConfirmed.find((item) => item.reacted_by_me)?.emoji ?? null;
                const emojiToSend = target ?? confirmedMine;
                if (!emojiToSend || target === confirmedMine) {
                    pending.delete(messageId);
                    desired.delete(messageId);
                    return;
                }
                const startEpoch = epochByMsg.get(messageId) ?? 0;
                inFlight.set(messageId, (inFlight.get(messageId) ?? 0) + 1);
                draining.add(messageId);
                const sentVersion = intentVersion.get(messageId) ?? 0;
                sseDuringPending.delete(messageId);

                const succeeds = rng() > 0.2;
                let snapshot = buildServerReactions();
                if (succeeds) {
                    serverMyEmoji = serverMyEmoji === emojiToSend ? null : emojiToSend;
                    snapshot = buildServerReactions();
                }
                queue.push({
                    drainId: nextDrainId++,
                    startEpoch,
                    sentVersion,
                    emojiToSend,
                    serverSnapshotAfterToggle: snapshot,
                    succeeds,
                });
            };

            const settleOp = (opIndex: number) => {
                const [op] = queue.splice(opIndex, 1);
                const isAborted = () => (epochByMsg.get(messageId) ?? 0) !== op.startEpoch;
                const abortedAtStart = isAborted();

                if (!abortedAtStart) {
                    if (op.succeeds) {
                        const serverReactions = sortReactionsCanonically(
                            op.serverSnapshotAfterToggle,
                        );
                        const sseOverlay = sseDuringPending.get(messageId);
                        sseDuringPending.delete(messageId);
                        const reconciled = sseOverlay
                            ? mergePeerReactionsIntoConfirmed(serverReactions, sseOverlay)
                            : serverReactions;
                        confirmed.set(messageId, reconciled);
                    }
                    const currentVersion = intentVersion.get(messageId) ?? 0;
                    const desiredEmoji = desired.get(messageId);
                    const confirmedMine =
                        (confirmed.get(messageId) ?? []).find((item) => item.reacted_by_me)
                            ?.emoji ?? null;
                    if (
                        currentVersion !== op.sentVersion &&
                        desiredEmoji !== undefined &&
                        desiredEmoji !== confirmedMine
                    ) {
                        const nextEmoji = desiredEmoji ?? confirmedMine;
                        if (nextEmoji) {
                            const succeeds = rng() > 0.15;
                            let snapshot = buildServerReactions();
                            if (succeeds) {
                                serverMyEmoji = serverMyEmoji === nextEmoji ? null : nextEmoji;
                                snapshot = buildServerReactions();
                            }
                            queue.push({
                                drainId: nextDrainId++,
                                startEpoch: op.startEpoch,
                                sentVersion: currentVersion,
                                emojiToSend: nextEmoji,
                                serverSnapshotAfterToggle: snapshot,
                                succeeds,
                            });
                            return;
                        }
                    }
                }

                const abortedBeforeCleanup = isAborted();
                const remainingDrains = (inFlight.get(messageId) ?? 1) - 1;
                if (remainingDrains <= 0) {
                    inFlight.delete(messageId);
                    epochByMsg.delete(messageId);
                } else {
                    inFlight.set(messageId, remainingDrains);
                }
                if (!abortedBeforeCleanup) {
                    draining.delete(messageId);
                    pending.delete(messageId);
                    sseDuringPending.delete(messageId);
                    desired.delete(messageId);
                    uiReactions = confirmed.get(messageId) ?? [];
                }
            };

            for (let step = 0; step < 35; step += 1) {
                const action = Math.floor(rng() * 4);
                if (action === 0) {
                    const emoji = pick(rng, FRIEND_REACTION_EMOJIS);
                    const baseConfirmed = confirmed.get(messageId) ?? uiReactions;
                    if (!confirmed.has(messageId)) {
                        confirmed.set(messageId, baseConfirmed);
                    }
                    const currentVisible = pending.get(messageId) ?? baseConfirmed;
                    const optimistic = applyOptimisticReactionToggle(currentVisible, emoji);
                    const nextMine =
                        optimistic.find((item) => item.reacted_by_me)?.emoji ?? null;
                    pending.set(messageId, optimistic);
                    desired.set(messageId, nextMine);
                    intentVersion.set(messageId, (intentVersion.get(messageId) ?? 0) + 1);
                    uiReactions = optimistic;
                    startDrainIfIdle();
                } else if (action === 1) {
                    serverPeerEmoji = rng() < 0.3 ? null : pick(rng, FRIEND_REACTION_EMOJIS);
                    const ssePayload = buildServerReactions();
                    if (pending.has(messageId)) {
                        sseDuringPending.set(messageId, ssePayload);
                        const merged = mergePeerReactionsIntoConfirmed(
                            pending.get(messageId)!,
                            ssePayload,
                        );
                        pending.set(messageId, merged);
                        uiReactions = merged;
                    } else {
                        confirmed.set(messageId, ssePayload);
                        uiReactions = ssePayload;
                    }
                } else if (action === 2) {
                    clearForEviction();
                    uiReactions = buildServerReactions();
                } else if (queue.length > 0) {
                    settleOp(Math.floor(rng() * queue.length));
                }
            }

            while (queue.length > 0) {
                settleOp(Math.floor(rng() * queue.length));
            }

            expect(inFlight.size).toBe(0);
            expect(epochByMsg.size).toBe(0);
            expect(draining.size).toBe(0);
            expect(pending.size).toBe(0);
            expect(desired.size).toBe(0);
            expect(sseDuringPending.size).toBe(0);

            const postSettleEmoji = pick(rng, FRIEND_REACTION_EMOJIS);
            const postBase = buildServerReactions();
            confirmed.set(messageId, postBase);
            const postOptimistic = applyOptimisticReactionToggle(postBase, postSettleEmoji);
            pending.set(messageId, postOptimistic);
            desired.set(
                messageId,
                postOptimistic.find((item) => item.reacted_by_me)?.emoji ?? null,
            );
            intentVersion.set(messageId, (intentVersion.get(messageId) ?? 0) + 1);
            startDrainIfIdle();
            expect(queue.length).toBeGreaterThan(0);
            while (queue.length > 0) {
                settleOp(0);
            }
            expect(draining.size).toBe(0);
            expect(pending.size).toBe(0);
            expect(uiReactions).toEqual(sortReactionsCanonically(uiReactions));
        }
    });
});
