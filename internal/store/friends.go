package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"keben/internal/safety"
)

const (
	FriendshipStatusPending  = "pending"
	FriendshipStatusAccepted = "accepted"

	FriendRelationSelf            = "self"
	FriendRelationNone            = "none"
	FriendRelationOutgoingPending = "outgoing_pending"
	FriendRelationIncomingPending = "incoming_pending"
	FriendRelationFriends         = "friends"

	friendDirectionOutgoing    = "outgoing"
	friendDirectionIncoming    = "incoming"
	friendCodeURIPrefix        = "keben://friend/"
	maxFriendCodeRunes         = 32
	maxFriendshipsPerUser      = 200
	defaultFriendMessagesLimit = 100
	maxFriendMessagesLimit     = 200
	maxFriendMessageRunes      = 2000
	FriendMessageRecallWindow  = 15 * time.Minute
)

var canonicalFriendReactionEmojis = [...]string{
	"👍",
	"\u2764\ufe0f",
	"😂",
	"😮",
	"😢",
	"🙏",
}

const staticAuditAutoAccepted = `{"auto_accepted":true}`

type FriendLookupResult struct {
	FriendCode   string `json:"friend_code"`
	DisplayName  string `json:"display_name"`
	Relation     string `json:"relation"`
	FriendshipID string `json:"friendship_id,omitempty"`
}

type FriendEntry struct {
	FriendshipID        string `json:"friendship_id"`
	FriendCode          string `json:"friend_code"`
	DisplayName         string `json:"display_name"`
	Status              string `json:"status"`
	Direction           string `json:"direction,omitempty"`
	LastMessageBody     string `json:"last_message_body,omitempty"`
	LastMessageAt       string `json:"last_message_at,omitempty"`
	LastMessageRecalled bool   `json:"last_message_recalled,omitempty"`
	CreatedAt           string `json:"created_at"`
	UpdatedAt           string `json:"updated_at"`
}

type FriendMessageReaction struct {
	Emoji       string `json:"emoji"`
	Count       int    `json:"count"`
	ReactedByMe bool   `json:"reacted_by_me"`
}

type FriendMessageReply struct {
	MessageID  string `json:"message_id"`
	SenderName string `json:"sender_name"`
	Body       string `json:"body"`
	Recalled   bool   `json:"recalled,omitempty"`
}

type FriendMessage struct {
	ID           string                  `json:"id"`
	FriendshipID string                  `json:"friendship_id"`
	SenderID     string                  `json:"-"`
	IsMine       bool                    `json:"is_mine"`
	SenderName   string                  `json:"sender_name"`
	Body         string                  `json:"body"`
	CreatedAt    string                  `json:"created_at"`
	Recalled     bool                    `json:"recalled,omitempty"`
	RecalledAt   string                  `json:"recalled_at,omitempty"`
	Reactions    []FriendMessageReaction `json:"reactions,omitempty"`
	ReplyTo      *FriendMessageReply     `json:"reply_to,omitempty"`
}

type FriendMessagesResult struct {
	Friendship FriendEntry     `json:"friendship"`
	Messages   []FriendMessage `json:"messages"`
	HasMore    bool            `json:"has_more"`
}

type FriendMessagesQuery struct {
	Limit    int
	AfterID  string
	BeforeID string
}

type FriendMessageReactionResult struct {
	FriendshipID string                  `json:"friendship_id"`
	MessageID    string                  `json:"message_id"`
	MyReaction   string                  `json:"my_reaction,omitempty"`
	Reactions    []FriendMessageReaction `json:"reactions"`
}

type FriendRequestMutation struct {
	Entry        FriendEntry
	PeerEntry    FriendEntry
	PeerUserID   string
	AutoAccepted bool
}

type FriendAcceptMutation struct {
	Entry      FriendEntry
	PeerEntry  FriendEntry
	PeerUserID string
}

type FriendMessageMutation struct {
	Message     FriendMessage
	PeerMessage FriendMessage
	PeerUserID  string
}

type FriendMessageRecallMutation struct {
	Message         FriendMessage
	PeerMessage     FriendMessage
	PeerUserID      string
	IsLatestMessage bool
	AlreadyRecalled bool
}

type friendshipRecord struct {
	id                  string
	userLowID           string
	userHighID          string
	requesterID         string
	status              string
	createdAt           string
	updatedAt           string
	lastMessageBody     string
	lastMessageAt       string
	lastMessageRecalled bool
	peerFriendCode      string
	peerName            string
	peerUsername        string
	peerStatus          string
	peerRole            string
}

func NormalizeFriendCode(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if len(trimmed) >= len(friendCodeURIPrefix) && strings.EqualFold(trimmed[:len(friendCodeURIPrefix)], friendCodeURIPrefix) {
		trimmed = strings.TrimSpace(trimmed[len(friendCodeURIPrefix):])
		trimmed = strings.TrimRight(trimmed, "/")
		trimmed = strings.TrimSpace(trimmed)
	}
	return strings.ToUpper(trimmed)
}

func NormalizeFriendReactionEmoji(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", true
	}
	if trimmed == "\u2764" {
		trimmed = "\u2764\ufe0f"
	}
	for _, allowed := range canonicalFriendReactionEmojis {
		if trimmed == allowed {
			return allowed, true
		}
	}
	return "", false
}

func friendReactionPaletteIndex(emoji string) int {
	for idx, allowed := range canonicalFriendReactionEmojis {
		if emoji == allowed {
			return idx
		}
	}
	return len(canonicalFriendReactionEmojis)
}

func sortFriendReactions(reactions []FriendMessageReaction) {
	if len(reactions) <= 1 {
		return
	}
	slices.SortFunc(reactions, func(left, right FriendMessageReaction) int {
		if left.Count != right.Count {
			if left.Count > right.Count {
				return -1
			}
			return 1
		}
		leftIdx := friendReactionPaletteIndex(left.Emoji)
		rightIdx := friendReactionPaletteIndex(right.Emoji)
		if leftIdx != rightIdx {
			if leftIdx < rightIdx {
				return -1
			}
			return 1
		}
		return strings.Compare(left.Emoji, right.Emoji)
	})
}

func appendReactionAggregate(reactions []FriendMessageReaction, emoji string, byMe bool) []FriendMessageReaction {
	for idx := range reactions {
		if reactions[idx].Emoji == emoji {
			reactions[idx].Count++
			if byMe {
				reactions[idx].ReactedByMe = true
			}
			return reactions
		}
	}
	return append(reactions, FriendMessageReaction{
		Emoji:       emoji,
		Count:       1,
		ReactedByMe: byMe,
	})
}

func canonicalUserPair(firstID, secondID string) (string, string) {
	if firstID < secondID {
		return firstID, secondID
	}
	return secondID, firstID
}

func friendDisplayName(name, username string) string {
	if trimmed := strings.TrimSpace(name); trimmed != "" {
		return trimmed
	}
	return strings.TrimSpace(username)
}

func friendshipDirection(status, requesterID, actorID string) string {
	if status != FriendshipStatusPending {
		return ""
	}
	if requesterID == actorID {
		return friendDirectionOutgoing
	}
	return friendDirectionIncoming
}

func hasForbiddenFriendMessageRune(value string) bool {
	for _, r := range value {
		if r == '\n' || r == '\r' || r == '\t' {
			continue
		}
		if unicode.IsControl(r) {
			return true
		}
		if (r >= '\u202A' && r <= '\u202E') || (r >= '\u2066' && r <= '\u2069') {
			return true
		}
	}
	return false
}

func ValidateFriendMessageBody(rawBody string) error {
	body := strings.TrimSpace(rawBody)
	if body == "" || utf8.RuneCountInString(body) > maxFriendMessageRunes || safety.IsVisuallyBlankText(body) {
		return fmt.Errorf("%w: message body must be 1 to %d characters", ErrValidation, maxFriendMessageRunes)
	}
	if hasForbiddenFriendMessageRune(body) {
		return fmt.Errorf("%w: message body contains invalid characters", ErrValidation)
	}
	return nil
}

func ValidateFriendMessageText(rawBody string) (string, error) {
	body := strings.TrimSpace(rawBody)
	if body == "" || utf8.RuneCountInString(body) > maxFriendMessageRunes || safety.IsVisuallyBlankText(body) {
		return "", fmt.Errorf("%w: message body must be 1 to %d characters", ErrValidation, maxFriendMessageRunes)
	}
	if hasForbiddenFriendMessageRune(body) {
		return "", fmt.Errorf("%w: message body contains invalid characters", ErrValidation)
	}
	if safety.ContainsProfanity(body) {
		return "", ErrMessageProfanity
	}
	return body, nil
}

const (
	recentFriendProfanityWindow  = 2 * time.Hour
	recentFriendProfanityMaxKeep = 23
)

var dvRecentFriendProfanityLimit driver.Value = int64(recentFriendProfanityMaxKeep)

func (s *Store) loadRecentSenderFriendMessageBodiesConn(ctx context.Context, friendshipID, senderID, cutoff string, dst []string) ([]string, error) {
	descBodies := dst[:0]
	if raw := s.stmts.rawRecentFriendMessagesForWrite; raw != nil {
		raw.args[0].Value = friendshipID
		raw.args[1].Value = senderID
		raw.args[2].Value = cutoff
		raw.args[3].Value = dvRecentFriendProfanityLimit
		rows, err := raw.queryContext(ctx, 4)
		if err != nil {
			return nil, err
		}
		var nextErr error
		for len(descBodies) < recentFriendProfanityMaxKeep {
			nextErr = rows.Next(raw.dest[:1])
			if nextErr != nil {
				break
			}
			descBodies = append(descBodies, driverValueString(raw.dest[0]))
			raw.dest[0] = nil
		}
		raw.dest[0] = nil
		closeErr := rows.Close()
		if nextErr != nil && nextErr != io.EOF {
			return nil, nextErr
		}
		if closeErr != nil {
			return nil, closeErr
		}
		return descBodies, nil
	}

	rows, err := s.stmts.recentFriendMessagesForWriteTx.QueryContext(ctx, friendshipID, senderID, cutoff, recentFriendProfanityMaxKeep)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var rowBody string
	dest := [1]any{&rowBody}
	destSlice := dest[:]
	for rows.Next() {
		if scanErr := rows.Scan(destSlice...); scanErr != nil {
			return nil, scanErr
		}
		descBodies = append(descBodies, rowBody)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return descBodies, nil
}

func scanFriendshipForActor(row *sql.Row) (friendshipRecord, error) {
	var rec friendshipRecord
	var lastMessageRecalledInt int
	err := row.Scan(
		&rec.id,
		&rec.userLowID,
		&rec.userHighID,
		&rec.requesterID,
		&rec.status,
		&rec.createdAt,
		&rec.updatedAt,
		&rec.lastMessageBody,
		&rec.lastMessageAt,
		&lastMessageRecalledInt,
		&rec.peerFriendCode,
		&rec.peerName,
		&rec.peerUsername,
		&rec.peerStatus,
		&rec.peerRole,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return friendshipRecord{}, ErrNotFound
	}
	if err != nil {
		return friendshipRecord{}, err
	}
	rec.lastMessageRecalled = lastMessageRecalledInt != 0
	if rec.lastMessageRecalled {
		rec.lastMessageBody = ""
	}
	return rec, nil
}

func (s *Store) loadFriendshipForActorSnapshot(ctx context.Context, snap *readSnapshot, actorID, friendshipID string) (friendshipRecord, error) {
	if snap.pinned != nil {
		return scanFriendshipForActor(
			snap.pinned.loadFriendshipForActor.QueryRowContext(ctx, actorID, friendshipID, actorID, actorID),
		)
	}
	stmt := snap.tx.StmtContext(ctx, s.stmts.loadFriendshipForActor)
	defer stmt.Close()
	return scanFriendshipForActor(
		stmt.QueryRowContext(ctx, actorID, friendshipID, actorID, actorID),
	)
}

func (s *Store) loadFriendshipForActorConn(ctx context.Context, actorID, friendshipID string) (friendshipRecord, error) {
	return scanFriendshipForActor(
		s.stmts.loadFriendshipForActorTx.QueryRowContext(ctx, actorID, friendshipID, actorID, actorID),
	)
}

func (r friendshipRecord) peerID(actorID string) string {
	if r.userLowID == actorID {
		return r.userHighID
	}
	return r.userLowID
}

func (s *Store) countActiveAcceptedPairConn(ctx context.Context, firstUserID, secondUserID string) (int, int, error) {
	if s.stmts.rawCountActiveAcceptedPairTx != nil {
		raw := s.stmts.rawCountActiveAcceptedPairTx
		raw.args[0].Value = firstUserID
		raw.args[1].Value = secondUserID
		if err := raw.queryOne(ctx, 2, raw.dest[:2]); err != nil {
			raw.clearDest(2)
			return 0, 0, err
		}
		firstCount := driverValueInt(raw.dest[0])
		secondCount := driverValueInt(raw.dest[1])
		raw.clearDest(2)
		return firstCount, secondCount, nil
	}
	var firstCount int
	var secondCount int
	err := s.stmts.countActiveAcceptedPairTx.QueryRowContext(
		ctx,
		firstUserID,
		firstUserID,
		secondUserID,
		secondUserID,
	).Scan(&firstCount, &secondCount)
	return firstCount, secondCount, err
}

func driverValueString(raw driver.Value) string {
	if raw == nil {
		return ""
	}
	str, _ := raw.(string)
	return str
}

func driverValueNullString(raw driver.Value) sql.NullString {
	if raw == nil {
		return sql.NullString{}
	}
	str, ok := raw.(string)
	if !ok {
		return sql.NullString{}
	}
	return sql.NullString{String: str, Valid: true}
}

func driverValueInt(raw driver.Value) int {
	if raw == nil {
		return 0
	}
	switch typed := raw.(type) {
	case int64:
		return int(typed)
	case int:
		return typed
	default:
		return 0
	}
}

func (s *Store) countFriendPairLimitsFallback(ctx context.Context, actorID, targetID string) (int, int, error) {
	var actorCount int
	var targetIncomingCount int
	err := s.stmts.countFriendPairLimitsTx.QueryRowContext(
		ctx,
		actorID,
		actorID, actorID,
		actorID,
		actorID, actorID,
		targetID, targetID,
		targetID, targetID,
	).Scan(&actorCount, &targetIncomingCount)
	return actorCount, targetIncomingCount, err
}

func (s *Store) lookupActiveStudentAndPairFallback(ctx context.Context, actorID, code string) (
	targetID, targetUsername, targetName, targetFriendCode string,
	existingID, requesterID, status, createdAt, updatedAt sql.NullString,
	err error,
) {
	err = s.stmts.lookupActiveStudentAndPairTx.QueryRowContext(
		ctx,
		actorID, actorID, actorID, actorID,
		code, UserStatusActive, RoleStudent,
	).Scan(
		&targetID,
		&targetUsername,
		&targetName,
		&targetFriendCode,
		&existingID,
		&requesterID,
		&status,
		&createdAt,
		&updatedAt,
	)
	return
}

func (s *Store) loadFriendshipForMessageWriteFallback(ctx context.Context, actorID, friendshipID string) (
	recID, userLowID, userHighID, status, updatedAt, lastMessageAt, peerStatus, peerRole string,
	err error,
) {
	err = s.stmts.loadFriendshipForMessageWriteTx.QueryRowContext(ctx, actorID, friendshipID, actorID, actorID).Scan(
		&recID,
		&userLowID,
		&userHighID,
		&status,
		&updatedAt,
		&lastMessageAt,
		&peerStatus,
		&peerRole,
	)
	return
}

func (r friendshipRecord) toEntry(actorID string) FriendEntry {
	return FriendEntry{
		FriendshipID: r.id,
		FriendCode:   r.peerFriendCode,
		DisplayName:  friendDisplayName(r.peerName, r.peerUsername),
		Status:       r.status,
		Direction:    friendshipDirection(r.status, r.requesterID, actorID),
		CreatedAt:    r.createdAt,
		UpdatedAt:    r.updatedAt,
	}
}

func (s *Store) LookupAcceptedFriendshipPeer(ctx context.Context, actor User, friendshipID string) (string, error) {
	peerID, _, _, _, _, _, err := s.lookupAcceptedFriendshipPeerWithToken(ctx, actor, friendshipID, false)
	return peerID, err
}

func (s *Store) FriendMessagesAuthAndCacheToken(ctx context.Context, actor User, friendshipID string) (peerID string, extGen, authGen, friendGen, msgVer uint64, cacheable bool, err error) {
	return s.lookupAcceptedFriendshipPeerWithToken(ctx, actor, friendshipID, true)
}

func (s *Store) lookupAcceptedFriendshipPeerWithToken(ctx context.Context, actor User, friendshipID string, wantToken bool) (string, uint64, uint64, uint64, uint64, bool, error) {
	if actor.Role != RoleStudent {
		return "", 0, 0, 0, 0, false, ErrForbidden
	}
	trimmedID := strings.TrimSpace(friendshipID)
	if strings.TrimSpace(actor.ID) == "" || trimmedID == "" {
		return "", 0, 0, 0, 0, false, ErrNotFound
	}

	snapExt, cacheable := s.syncExternalStamp(cacheDomainAuth | cacheDomainFriend)
	snapAuth := s.authGen.Load()
	snapFriend := s.friendGen.Load()
	snapMetaGen := s.friendshipMetaGen.Load()
	if cacheable {
		if wantToken {
			if lowID, highID, msgVer, ok := s.readCache.getFriendshipMetaAndMsgVer(trimmedID, snapExt, snapAuth, snapFriend, snapMetaGen); ok {
				if actor.ID == lowID {
					return highID, snapExt, snapAuth, snapFriend, msgVer, true, nil
				}
				if actor.ID == highID {
					return lowID, snapExt, snapAuth, snapFriend, msgVer, true, nil
				}
				return "", 0, 0, 0, 0, false, ErrNotFound
			}
		} else {
			if lowID, highID, ok := s.readCache.getFriendshipMeta(trimmedID, snapExt, snapAuth, snapFriend, snapMetaGen); ok {
				if actor.ID == lowID {
					return highID, 0, 0, 0, 0, false, nil
				}
				if actor.ID == highID {
					return lowID, 0, 0, 0, 0, false, nil
				}
				return "", 0, 0, 0, 0, false, ErrNotFound
			}
		}
	}

	var userLowID string
	var userHighID string
	var status string
	var lowStatus string
	var lowRole string
	var highStatus string
	var highRole string
	err := s.stmts.lookupFriendshipPairMeta.QueryRowContext(ctx, trimmedID).Scan(
		&userLowID,
		&userHighID,
		&status,
		&lowStatus,
		&lowRole,
		&highStatus,
		&highRole,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return "", 0, 0, 0, 0, false, ErrNotFound
	}
	if err != nil {
		return "", 0, 0, 0, 0, false, err
	}

	var peerID string
	var peerStatus string
	var peerRole string
	switch actor.ID {
	case userLowID:
		peerID = userHighID
		peerStatus = highStatus
		peerRole = highRole
	case userHighID:
		peerID = userLowID
		peerStatus = lowStatus
		peerRole = lowRole
	default:
		return "", 0, 0, 0, 0, false, ErrNotFound
	}

	if peerStatus != UserStatusActive || peerRole != RoleStudent {
		return "", 0, 0, 0, 0, false, ErrNotFound
	}
	if status != FriendshipStatusAccepted {
		return "", 0, 0, 0, 0, false, fmt.Errorf("%w: friendship is not accepted", ErrForbidden)
	}

	if lowStatus == UserStatusActive && lowRole == RoleStudent &&
		highStatus == UserStatusActive && highRole == RoleStudent &&
		cacheable && s.canCommitFriendshipMetaCache(snapExt, snapAuth, snapFriend, snapMetaGen) {
		s.readCache.putFriendshipMeta(trimmedID, snapExt, snapAuth, snapFriend, snapMetaGen, userLowID, userHighID, func() bool {
			return s.canCommitFriendshipMetaCacheLocked(snapExt, snapAuth, snapFriend, snapMetaGen)
		})
	}
	if !wantToken {
		return peerID, 0, 0, 0, 0, false, nil
	}
	tokExt, tokAuth, tokFriend, tokMsgVer, tokOK := s.FriendMessagesCacheToken(trimmedID)
	return peerID, tokExt, tokAuth, tokFriend, tokMsgVer, tokOK, nil
}

func (s *Store) LookupFriendByCode(ctx context.Context, actor User, rawCode string) (FriendLookupResult, error) {
	if actor.Role != RoleStudent {
		return FriendLookupResult{}, ErrForbidden
	}
	if strings.TrimSpace(actor.ID) == "" {
		return FriendLookupResult{}, ErrValidation
	}

	code := NormalizeFriendCode(rawCode)
	if code == "" || utf8.RuneCountInString(code) > maxFriendCodeRunes {
		return FriendLookupResult{}, fmt.Errorf("%w: invalid friend_code", ErrValidation)
	}

	snapExt, authCacheable := s.syncExternalStamp(cacheDomainAuth)
	snapAuth := s.authGen.Load()
	friendCacheable := authCacheable && (s.localWritingMask.Load()&uint32(cacheDomainFriend)) == 0

	if authCacheable {
		if profile, codeHit := s.readCache.getFriendCode(code, snapExt, snapAuth); codeHit {
			displayName := friendDisplayName(profile.name, profile.username)
			if profile.id == actor.ID {
				return FriendLookupResult{
					FriendCode:  profile.friendCode,
					DisplayName: displayName,
					Relation:    FriendRelationSelf,
				}, nil
			}
			lowID, highID := canonicalUserPair(actor.ID, profile.id)
			var lowVer uint64
			var highVer uint64
			var snapFriend uint64
			if friendCacheable {
				snapFriend = s.friendGen.Load()
				relation, fid, actorVer, ok := s.readCache.lookupRelationInFriendsList(actor.ID, profile.friendCode, snapExt, snapAuth, snapFriend)
				if ok {
					return FriendLookupResult{
						FriendCode:   profile.friendCode,
						DisplayName:  displayName,
						Relation:     relation,
						FriendshipID: fid,
					}, nil
				}
				peerVer := s.readCache.getUserFriendVer(profile.id)
				if actor.ID == lowID {
					lowVer, highVer = actorVer, peerVer
				} else {
					lowVer, highVer = peerVer, actorVer
				}
				snapFriend = s.friendGen.Load()
				if pair, pairHit := s.readCache.getFriendPair(friendPairKey{lowID: lowID, highID: highID}, snapExt, snapFriend, lowVer, highVer); pairHit {
					if !pair.exists {
						return FriendLookupResult{
							FriendCode:  profile.friendCode,
							DisplayName: displayName,
							Relation:    FriendRelationNone,
						}, nil
					}
					relation := FriendRelationFriends
					if pair.status == FriendshipStatusPending {
						if pair.requesterID == actor.ID {
							relation = FriendRelationOutgoingPending
						} else {
							relation = FriendRelationIncomingPending
						}
					}
					return FriendLookupResult{
						FriendCode:   profile.friendCode,
						DisplayName:  displayName,
						Relation:     relation,
						FriendshipID: pair.friendshipID,
					}, nil
				}
			}

			var friendshipID string
			var requesterID string
			var status string
			err := s.stmts.lookupFriendshipByPair.QueryRowContext(ctx, lowID, highID).Scan(&friendshipID, &requesterID, &status)
			if errors.Is(err, sql.ErrNoRows) {
				if friendCacheable &&
					s.canCommitFriendDomainAtomics(snapExt, snapAuth, snapFriend) &&
					s.readCache.getUserFriendVer(lowID) == lowVer &&
					s.readCache.getUserFriendVer(highID) == highVer {
					s.readCache.putFriendPair(friendPairKey{lowID: lowID, highID: highID}, cachedFriendPairEntry{
						extGen:    snapExt,
						friendGen: snapFriend,
						lowVer:    lowVer,
						highVer:   highVer,
						exists:    false,
					}, func() bool {
						return s.canCommitFriendDomainAtomicsLocked(snapExt, snapAuth, snapFriend) &&
							s.readCache.getUserFriendVer(lowID) == lowVer &&
							s.readCache.getUserFriendVer(highID) == highVer
					})
				}
				return FriendLookupResult{
					FriendCode:  profile.friendCode,
					DisplayName: displayName,
					Relation:    FriendRelationNone,
				}, nil
			}
			if err != nil {
				return FriendLookupResult{}, err
			}
			if friendCacheable &&
				s.canCommitFriendDomainAtomics(snapExt, snapAuth, snapFriend) &&
				s.readCache.getUserFriendVer(lowID) == lowVer &&
				s.readCache.getUserFriendVer(highID) == highVer {
				s.readCache.putFriendPair(friendPairKey{lowID: lowID, highID: highID}, cachedFriendPairEntry{
					extGen:       snapExt,
					friendGen:    snapFriend,
					lowVer:       lowVer,
					highVer:      highVer,
					exists:       true,
					friendshipID: friendshipID,
					requesterID:  requesterID,
					status:       status,
				}, func() bool {
					return s.canCommitFriendDomainAtomicsLocked(snapExt, snapAuth, snapFriend) &&
						s.readCache.getUserFriendVer(lowID) == lowVer &&
						s.readCache.getUserFriendVer(highID) == highVer
				})
			}
			relation := FriendRelationFriends
			if status == FriendshipStatusPending {
				if requesterID == actor.ID {
					relation = FriendRelationOutgoingPending
				} else {
					relation = FriendRelationIncomingPending
				}
			}
			return FriendLookupResult{
				FriendCode:   profile.friendCode,
				DisplayName:  displayName,
				Relation:     relation,
				FriendshipID: friendshipID,
			}, nil
		}
	}

	var snapActorVer uint64
	var snapFriend uint64
	if friendCacheable {
		snapActorVer = s.readCache.getUserFriendVer(actor.ID)
		snapFriend = s.friendGen.Load()
	}

	var targetID string
	var targetUsername string
	var targetName string
	var targetFriendCode string
	var friendshipID sql.NullString
	var requesterID sql.NullString
	var status sql.NullString
	err := s.stmts.lookupFriendByCodeWithPair.QueryRowContext(
		ctx,
		actor.ID, actor.ID, actor.ID, actor.ID,
		code, UserStatusActive, RoleStudent,
	).Scan(
		&targetID,
		&targetUsername,
		&targetName,
		&targetFriendCode,
		&friendshipID,
		&requesterID,
		&status,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return FriendLookupResult{}, fmt.Errorf("%w: friend not found", ErrNotFound)
	}
	if err != nil {
		return FriendLookupResult{}, err
	}

	if authCacheable && s.canCommitCacheWrite(cacheDomainAuth, snapExt, snapAuth, &s.authGen) {
		s.readCache.putFriendCode(targetFriendCode, cachedFriendCodeEntry{
			extGen:  snapExt,
			authGen: snapAuth,
			profile: activeStudentProfile{
				id:         targetID,
				username:   targetUsername,
				name:       targetName,
				friendCode: targetFriendCode,
			},
		}, func() bool {
			return s.canCommitCacheWriteLocked(cacheDomainAuth, snapExt, snapAuth, &s.authGen)
		})
	}

	displayName := friendDisplayName(targetName, targetUsername)
	if targetID == actor.ID {
		return FriendLookupResult{
			FriendCode:  targetFriendCode,
			DisplayName: displayName,
			Relation:    FriendRelationSelf,
		}, nil
	}

	if friendCacheable {
		lowID, highID := canonicalUserPair(actor.ID, targetID)
		targetVer := s.readCache.getUserFriendVer(targetID)
		lowVer, highVer := snapActorVer, targetVer
		if actor.ID != lowID {
			lowVer, highVer = targetVer, snapActorVer
		}
		if s.canCommitFriendDomainAtomics(snapExt, snapAuth, snapFriend) &&
			s.readCache.getUserFriendVer(actor.ID) == snapActorVer &&
			s.readCache.getUserFriendVer(targetID) == targetVer {
			s.readCache.putFriendPair(friendPairKey{lowID: lowID, highID: highID}, cachedFriendPairEntry{
				extGen:       snapExt,
				friendGen:    snapFriend,
				lowVer:       lowVer,
				highVer:      highVer,
				exists:       friendshipID.Valid,
				friendshipID: friendshipID.String,
				requesterID:  requesterID.String,
				status:       status.String,
			}, func() bool {
				return s.canCommitFriendDomainAtomicsLocked(snapExt, snapAuth, snapFriend) &&
					s.readCache.getUserFriendVer(actor.ID) == snapActorVer &&
					s.readCache.getUserFriendVer(targetID) == targetVer
			})
		}
	}

	if !friendshipID.Valid {
		return FriendLookupResult{
			FriendCode:  targetFriendCode,
			DisplayName: displayName,
			Relation:    FriendRelationNone,
		}, nil
	}

	relation := FriendRelationFriends
	if status.String == FriendshipStatusPending {
		if requesterID.String == actor.ID {
			relation = FriendRelationOutgoingPending
		} else {
			relation = FriendRelationIncomingPending
		}
	}

	return FriendLookupResult{
		FriendCode:   targetFriendCode,
		DisplayName:  displayName,
		Relation:     relation,
		FriendshipID: friendshipID.String,
	}, nil
}

func (s *Store) ListFriends(ctx context.Context, actor User) ([]FriendEntry, error) {
	return s.listFriends(ctx, actor, false)
}

func (s *Store) ListFriendsView(ctx context.Context, actor User) ([]FriendEntry, error) {
	return s.listFriends(ctx, actor, true)
}

func (s *Store) listFriends(ctx context.Context, actor User, readOnlyView bool) ([]FriendEntry, error) {
	if actor.Role != RoleStudent {
		return nil, ErrForbidden
	}
	if strings.TrimSpace(actor.ID) == "" {
		return nil, ErrValidation
	}

	snapExt, cacheable := s.syncExternalStamp(cacheDomainAuth | cacheDomainFriend)
	snapAuth := s.authGen.Load()
	snapFriend := s.friendGen.Load()
	var snapUserVer uint64
	if cacheable {
		var cached []FriendEntry
		var ok bool
		if readOnlyView {
			cached, snapUserVer, ok = s.readCache.getFriendsListViewAndVer(actor.ID, snapExt, snapAuth, snapFriend)
		} else {
			cached, snapUserVer, ok = s.readCache.getFriendsListAndVer(actor.ID, snapExt, snapAuth, snapFriend)
		}
		if ok {
			return cached, nil
		}
		snapUserVer, _ = s.readCache.getOrCreateUserFriendVer(actor.ID)
	}

	rows, err := s.stmts.listFriends.QueryContext(
		ctx,
		FriendshipStatusAccepted, FriendshipStatusAccepted, FriendshipStatusAccepted,
		actor.ID, UserStatusActive, RoleStudent,
		FriendshipStatusAccepted, FriendshipStatusAccepted, FriendshipStatusAccepted,
		actor.ID, UserStatusActive, RoleStudent,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	entries := make([]FriendEntry, 0, 16)
	var entry FriendEntry
	var requesterID string
	var peerName string
	var peerUsername string
	var lastMessageRecalledInt int
	dest := [11]any{
		&entry.FriendshipID,
		&requesterID,
		&entry.Status,
		&entry.CreatedAt,
		&entry.UpdatedAt,
		&entry.FriendCode,
		&peerName,
		&peerUsername,
		&entry.LastMessageBody,
		&entry.LastMessageAt,
		&lastMessageRecalledInt,
	}
	destSlice := dest[:]
	for rows.Next() {
		entry = FriendEntry{}
		if err := rows.Scan(destSlice...); err != nil {
			return nil, err
		}
		entry.LastMessageRecalled = lastMessageRecalledInt != 0
		if entry.LastMessageRecalled {
			entry.LastMessageBody = ""
		}
		entry.DisplayName = friendDisplayName(peerName, peerUsername)
		entry.Direction = friendshipDirection(entry.Status, requesterID, actor.ID)
		entries = append(entries, entry)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if cacheable && s.canCommitFriendDomainAtomics(snapExt, snapAuth, snapFriend) {
		canCommitLocked := func() bool {
			return s.canCommitFriendDomainAtomicsLocked(snapExt, snapAuth, snapFriend)
		}
		if readOnlyView {
			entries = trimOwnedSlice(entries)
			s.readCache.putFriendsListOwned(actor.ID, snapExt, snapAuth, snapFriend, snapUserVer, entries, canCommitLocked)
		} else {
			s.readCache.putFriendsList(actor.ID, snapExt, snapAuth, snapFriend, snapUserVer, entries, canCommitLocked)
		}
	}
	return entries, nil
}

func (s *Store) SendFriendRequest(ctx context.Context, actor User, rawCode string) (FriendEntry, bool, error) {
	mutation, err := s.SendFriendRequestWithMeta(ctx, actor, rawCode)
	if err != nil {
		return FriendEntry{}, false, err
	}
	return mutation.Entry, mutation.AutoAccepted, nil
}

type sendFriendRequestOp struct {
	actor            User
	code             string
	newFriendshipID  string
	actorDisplayName string
	mutation         FriendRequestMutation
}

func (s *Store) execSendFriendRequestConn(ctx context.Context, _ *sql.Conn, op *sendFriendRequestOp) error {
	op.mutation = FriendRequestMutation{}
	var targetID string
	var targetUsername string
	var targetName string
	var targetFriendCode string
	var existingID sql.NullString
	var requesterID sql.NullString
	var status sql.NullString
	var createdAt sql.NullString
	var updatedAt sql.NullString
	var actorFriendshipCount int
	var targetIncomingCount int
	var haveLimits bool
	var scanErr error
	var actorIDVal driver.Value = op.actor.ID

	if s.stmts.rawLookupActiveStudentAndPairTx != nil {
		raw := s.stmts.rawLookupActiveStudentAndPairTx
		raw.args[0].Value = actorIDVal
		raw.args[1].Value = op.code
		scanErr = raw.queryOne(ctx, 2, raw.dest[:10])
		if scanErr == nil {
			targetID = driverValueString(raw.dest[0])
			targetUsername = driverValueString(raw.dest[1])
			targetName = driverValueString(raw.dest[2])
			targetFriendCode = op.code
			existingID = driverValueNullString(raw.dest[3])
			requesterID = driverValueNullString(raw.dest[4])
			status = driverValueNullString(raw.dest[5])
			createdAt = driverValueNullString(raw.dest[6])
			updatedAt = driverValueNullString(raw.dest[7])
			actorFriendshipCount = driverValueInt(raw.dest[8])
			targetIncomingCount = driverValueInt(raw.dest[9])
			haveLimits = true
		}
		raw.clearDest(10)
	} else {
		targetID, targetUsername, targetName, targetFriendCode, existingID, requesterID, status, createdAt, updatedAt, scanErr =
			s.lookupActiveStudentAndPairFallback(ctx, op.actor.ID, op.code)
	}
	if errors.Is(scanErr, sql.ErrNoRows) {
		return fmt.Errorf("%w: friend not found", ErrNotFound)
	}
	if scanErr != nil {
		return scanErr
	}
	if targetID == op.actor.ID {
		return fmt.Errorf("%w: cannot add yourself as a friend", ErrValidation)
	}

	displayName := friendDisplayName(targetName, targetUsername)
	lowID, highID := canonicalUserPair(op.actor.ID, targetID)

	if existingID.Valid {
		if status.String == FriendshipStatusAccepted {
			return fmt.Errorf("%w: already friends", ErrConflict)
		}
		if requesterID.String == op.actor.ID {
			return fmt.Errorf("%w: friend request already pending", ErrConflict)
		}

		actorAccepted, targetAccepted, err := s.countActiveAcceptedPairConn(ctx, op.actor.ID, targetID)
		if err != nil {
			return err
		}
		if actorAccepted >= maxFriendshipsPerUser || targetAccepted >= maxFriendshipsPerUser {
			return fmt.Errorf("%w: maximum friendships limit reached", ErrValidation)
		}

		now := clampMonotonicTime(time.Now().UTC(), createdAt.String)
		now = clampMonotonicTime(now, updatedAt.String)
		nowStr := FormatTime(now)

		if _, execErr := s.stmts.acceptFriendshipTx.ExecContext(
			ctx,
			FriendshipStatusAccepted,
			nowStr,
			nowStr,
			existingID.String,
		); execErr != nil {
			return execErr
		}

		if err := s.insertAuditLogConnRawAt(
			ctx,
			op.actor.ID,
			RoleStudent,
			"friend_request_accepted",
			"friendship",
			existingID.String,
			staticAuditAutoAccepted,
			nowStr,
		); err != nil {
			return err
		}

		op.mutation = FriendRequestMutation{
			Entry: FriendEntry{
				FriendshipID: existingID.String,
				FriendCode:   targetFriendCode,
				DisplayName:  displayName,
				Status:       FriendshipStatusAccepted,
				CreatedAt:    createdAt.String,
				UpdatedAt:    nowStr,
			},
			PeerEntry: FriendEntry{
				FriendshipID: existingID.String,
				FriendCode:   op.actor.FriendCode,
				DisplayName:  op.actorDisplayName,
				Status:       FriendshipStatusAccepted,
				CreatedAt:    createdAt.String,
				UpdatedAt:    nowStr,
			},
			PeerUserID:   targetID,
			AutoAccepted: true,
		}
		return nil
	}

	if !haveLimits {
		var limitErr error
		actorFriendshipCount, targetIncomingCount, limitErr = s.countFriendPairLimitsFallback(ctx, op.actor.ID, targetID)
		if limitErr != nil {
			return limitErr
		}
	}
	if actorFriendshipCount >= maxFriendshipsPerUser || targetIncomingCount >= maxFriendshipsPerUser {
		return fmt.Errorf("%w: maximum friendships limit reached", ErrValidation)
	}

	nowStr := FormatTime(time.Now().UTC())
	var targetIDVal driver.Value = targetID
	var newFriendshipIDVal driver.Value = op.newFriendshipID
	var nowVal driver.Value = nowStr
	lowIDVal := actorIDVal
	highIDVal := targetIDVal
	if lowID != op.actor.ID {
		lowIDVal = targetIDVal
		highIDVal = actorIDVal
	}
	if s.stmts.rawInsertFriendshipTx != nil {
		raw := s.stmts.rawInsertFriendshipTx
		raw.args[0].Value = newFriendshipIDVal
		raw.args[1].Value = lowIDVal
		raw.args[2].Value = highIDVal
		raw.args[3].Value = actorIDVal
		raw.args[4].Value = nowVal
		if execErr := raw.execArgs(ctx, 5); execErr != nil {
			return execErr
		}
	} else if _, execErr := s.stmts.insertFriendshipTx.ExecContext(
		ctx,
		op.newFriendshipID,
		lowID,
		highID,
		op.actor.ID,
		FriendshipStatusPending,
		nowStr,
		nowStr,
	); execErr != nil {
		return execErr
	}

	if err := s.insertAuditLogConnValuesAt(
		ctx,
		actorIDVal,
		dvRoleStudent,
		dvActionFriendReqSent,
		dvTargetFriendship,
		newFriendshipIDVal,
		dvEmptyJSON,
		nowVal,
	); err != nil {
		return err
	}

	op.mutation = FriendRequestMutation{
		Entry: FriendEntry{
			FriendshipID: op.newFriendshipID,
			FriendCode:   targetFriendCode,
			DisplayName:  displayName,
			Status:       FriendshipStatusPending,
			Direction:    friendDirectionOutgoing,
			CreatedAt:    nowStr,
			UpdatedAt:    nowStr,
		},
		PeerEntry: FriendEntry{
			FriendshipID: op.newFriendshipID,
			FriendCode:   op.actor.FriendCode,
			DisplayName:  op.actorDisplayName,
			Status:       FriendshipStatusPending,
			Direction:    friendDirectionIncoming,
			CreatedAt:    nowStr,
			UpdatedAt:    nowStr,
		},
		PeerUserID:   targetID,
		AutoAccepted: false,
	}
	return nil
}

func (s *Store) postCommitSendFriendRequest(op *sendFriendRequestOp) {
	s.readCache.bumpUserFriendVersions(op.actor.ID, op.mutation.PeerUserID)
	if op.mutation.AutoAccepted {
		s.readCache.bumpFriendshipMsgVersion(op.mutation.Entry.FriendshipID)
	}
}

func (s *Store) SendFriendRequestWithMeta(ctx context.Context, actor User, rawCode string) (FriendRequestMutation, error) {
	if actor.Role != RoleStudent {
		return FriendRequestMutation{}, ErrForbidden
	}
	if strings.TrimSpace(actor.ID) == "" {
		return FriendRequestMutation{}, ErrValidation
	}

	code := NormalizeFriendCode(rawCode)
	if code == "" || utf8.RuneCountInString(code) > maxFriendCodeRunes {
		return FriendRequestMutation{}, fmt.Errorf("%w: invalid friend_code", ErrValidation)
	}

	newFriendshipID, err := NewID("frd")
	if err != nil {
		return FriendRequestMutation{}, err
	}

	op := sendFriendRequestOp{
		actor:            actor,
		code:             code,
		newFriendshipID:  newFriendshipID,
		actorDisplayName: friendDisplayName(actor.Name, actor.Username),
	}

	const inFlightDomains = cacheDomainFriend | cacheDomainAudit
	var lb leaderWriteBatch
	started, beginErr := s.tryBeginLeaderWrite(ctx, &lb, inFlightDomains)
	if beginErr != nil {
		return FriendRequestMutation{}, beginErr
	}
	if started {
		defer s.finishLeaderWrite(&lb)
		opErr := s.execSendFriendRequestConn(ctx, s.writeConn, &op)
		committed, commitErr := s.commitLeaderWrite(ctx, &lb, 0, opErr)
		if commitErr != nil {
			return FriendRequestMutation{}, commitErr
		}
		if committed {
			s.postCommitSendFriendRequest(&op)
		}
		s.finishLeaderWrite(&lb)
		return op.mutation, nil
	}

	if err := enqueueWriteConnOp(s, ctx, inFlightDomains, 0, &op, (*Store).execSendFriendRequestConn, (*Store).postCommitSendFriendRequest); err != nil {
		return FriendRequestMutation{}, err
	}
	return op.mutation, nil
}

func (s *Store) AcceptFriendRequest(ctx context.Context, actor User, friendshipID string) (FriendEntry, error) {
	mutation, err := s.AcceptFriendRequestWithMeta(ctx, actor, friendshipID)
	if err != nil {
		return FriendEntry{}, err
	}
	return mutation.Entry, nil
}

func (s *Store) AcceptFriendRequestWithMeta(ctx context.Context, actor User, friendshipID string) (FriendAcceptMutation, error) {
	if actor.Role != RoleStudent {
		return FriendAcceptMutation{}, ErrForbidden
	}
	trimmedID := strings.TrimSpace(friendshipID)
	if strings.TrimSpace(actor.ID) == "" || trimmedID == "" {
		return FriendAcceptMutation{}, ErrNotFound
	}

	var mutation FriendAcceptMutation
	actorDisplayName := friendDisplayName(actor.Name, actor.Username)

	err := s.withWriteConnDomains(ctx, cacheDomainFriend, 0, func(ctx context.Context, _ *sql.Conn) error {
		rec, err := s.loadFriendshipForActorConn(ctx, actor.ID, trimmedID)
		if err != nil {
			return err
		}
		if rec.peerStatus != UserStatusActive || rec.peerRole != RoleStudent {
			return ErrNotFound
		}
		if rec.status == FriendshipStatusAccepted {
			return fmt.Errorf("%w: friendship already accepted", ErrConflict)
		}
		if rec.requesterID == actor.ID {
			return fmt.Errorf("%w: cannot accept own friend request", ErrForbidden)
		}

		peerID := rec.peerID(actor.ID)
		actorAccepted, peerAccepted, err := s.countActiveAcceptedPairConn(ctx, actor.ID, peerID)
		if err != nil {
			return err
		}
		if actorAccepted >= maxFriendshipsPerUser || peerAccepted >= maxFriendshipsPerUser {
			return fmt.Errorf("%w: maximum friendships limit reached", ErrValidation)
		}

		now := clampMonotonicTime(time.Now().UTC(), rec.createdAt)
		now = clampMonotonicTime(now, rec.updatedAt)
		nowStr := FormatTime(now)

		if s.stmts.rawAcceptFriendshipTx != nil {
			raw := s.stmts.rawAcceptFriendshipTx
			raw.args[0].Value = FriendshipStatusAccepted
			raw.args[1].Value = nowStr
			raw.args[2].Value = nowStr
			raw.args[3].Value = rec.id
			if execErr := raw.execArgs(ctx, 4); execErr != nil {
				return execErr
			}
		} else if _, execErr := s.stmts.acceptFriendshipTx.ExecContext(
			ctx,
			FriendshipStatusAccepted,
			nowStr,
			nowStr,
			rec.id,
		); execErr != nil {
			return execErr
		}

		if err := s.insertAuditLogConnRawAt(
			ctx,
			actor.ID,
			RoleStudent,
			"friend_request_accepted",
			"friendship",
			rec.id,
			"{}",
			nowStr,
		); err != nil {
			return err
		}

		rec.status = FriendshipStatusAccepted
		rec.updatedAt = nowStr
		mutation = FriendAcceptMutation{
			Entry: rec.toEntry(actor.ID),
			PeerEntry: FriendEntry{
				FriendshipID: rec.id,
				FriendCode:   actor.FriendCode,
				DisplayName:  actorDisplayName,
				Status:       FriendshipStatusAccepted,
				CreatedAt:    rec.createdAt,
				UpdatedAt:    nowStr,
			},
			PeerUserID: peerID,
		}
		return nil
	}, func() {
		s.readCache.bumpUserFriendVersions(actor.ID, mutation.PeerUserID)
		s.readCache.bumpFriendshipMsgVersion(mutation.Entry.FriendshipID)
	})
	if err != nil {
		return FriendAcceptMutation{}, err
	}
	return mutation, nil
}

func (s *Store) DeleteFriendship(ctx context.Context, actor User, friendshipID string) error {
	_, err := s.DeleteFriendshipWithPeer(ctx, actor, friendshipID)
	return err
}

func (s *Store) DeleteFriendshipWithPeer(ctx context.Context, actor User, friendshipID string) (string, error) {
	if actor.Role != RoleStudent {
		return "", ErrForbidden
	}
	trimmedID := strings.TrimSpace(friendshipID)
	if strings.TrimSpace(actor.ID) == "" || trimmedID == "" {
		return "", ErrNotFound
	}

	var userLowID string
	var userHighID string
	var peerUserID string

	err := s.withWriteConnDomains(ctx, cacheDomainFriend, 0, func(ctx context.Context, _ *sql.Conn) error {
		err := s.stmts.deleteFriendshipReturningTx.QueryRowContext(ctx, trimmedID, actor.ID, actor.ID).Scan(&userLowID, &userHighID)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if actor.ID == userLowID {
			peerUserID = userHighID
		} else {
			peerUserID = userLowID
		}

		return s.insertAuditLogConnRaw(
			ctx,
			actor.ID,
			RoleStudent,
			"friendship_removed",
			"friendship",
			trimmedID,
			"{}",
		)
	}, func() {
		s.friendshipMetaGen.Add(1)
		s.readCache.deleteFriendshipMeta(trimmedID)
		s.readCache.bumpFriendshipMsgVersion(trimmedID)
		s.readCache.bumpUserFriendVersions(userLowID, userHighID)
	})
	if err != nil {
		return "", err
	}
	return peerUserID, nil
}

func (s *Store) ListFriendMessages(ctx context.Context, actor User, friendshipID string, limit int) (FriendMessagesResult, error) {
	return s.ListFriendMessagesPage(ctx, actor, friendshipID, FriendMessagesQuery{Limit: limit})
}

func (s *Store) ListFriendMessagesPage(ctx context.Context, actor User, friendshipID string, query FriendMessagesQuery) (FriendMessagesResult, error) {
	return s.listFriendMessagesPage(ctx, actor, friendshipID, query, false)
}

func (s *Store) ListFriendMessagesPageView(ctx context.Context, actor User, friendshipID string, query FriendMessagesQuery) (FriendMessagesResult, error) {
	return s.listFriendMessagesPage(ctx, actor, friendshipID, query, true)
}

func (s *Store) listFriendMessagesPage(ctx context.Context, actor User, friendshipID string, query FriendMessagesQuery, readOnlyView bool) (FriendMessagesResult, error) {
	if actor.Role != RoleStudent {
		return FriendMessagesResult{}, ErrForbidden
	}
	trimmedID := strings.TrimSpace(friendshipID)
	if strings.TrimSpace(actor.ID) == "" || trimmedID == "" {
		return FriendMessagesResult{}, ErrNotFound
	}
	afterID := strings.TrimSpace(query.AfterID)
	beforeID := strings.TrimSpace(query.BeforeID)
	if afterID != "" && beforeID != "" {
		return FriendMessagesResult{}, fmt.Errorf("%w: after_id and before_id cannot be used together", ErrValidation)
	}

	limit := ClampFriendMessagesLimit(query.Limit)

	isDefaultWindow := afterID == "" && beforeID == ""
	var snapExt uint64
	var snapAuth uint64
	var snapFriend uint64
	var snapMsgVer uint64
	var cacheable bool
	cacheKey := friendMessagesCacheKey{
		actorID:      actor.ID,
		friendshipID: trimmedID,
		limit:        limit,
	}
	if isDefaultWindow {
		snapExt, cacheable = s.syncExternalStamp(cacheDomainAuth | cacheDomainFriend)
		snapAuth = s.authGen.Load()
		snapFriend = s.friendGen.Load()
		if cacheable {
			var cached FriendMessagesResult
			var ok bool
			if readOnlyView {
				cached, snapMsgVer, ok = s.readCache.getFriendMessagesViewAndVer(cacheKey, snapExt, snapAuth, snapFriend)
			} else {
				cached, snapMsgVer, ok = s.readCache.getFriendMessagesAndVer(cacheKey, snapExt, snapAuth, snapFriend)
			}
			if ok {
				return cached, nil
			}
		}
	} else if afterID != "" && beforeID == "" {
		snapExt, cacheable = s.syncExternalStamp(cacheDomainAuth | cacheDomainFriend)
		if cacheable {
			snapAuth = s.authGen.Load()
			snapFriend = s.friendGen.Load()
			if friendship, matched := s.readCache.matchLatestFriendMessageID(actor.ID, trimmedID, afterID, limit, snapExt, snapAuth, snapFriend); matched {
				return FriendMessagesResult{
					Friendship: friendship,
					Messages:   []FriendMessage{},
					HasMore:    false,
				}, nil
			}
		}
	}

	var rec friendshipRecord
	var messages []FriendMessage
	var hasMore bool

	err := s.withReadSnapshot(ctx, func(snap *readSnapshot) error {
		if snap.pinned != nil {
			if prepErr := snap.pinned.ensureFriendMsgStmts(ctx); prepErr != nil {
				return prepErr
			}
		}

		var loadErr error
		rec, loadErr = s.loadFriendshipForActorSnapshot(ctx, snap, actor.ID, trimmedID)
		if loadErr != nil {
			return loadErr
		}
		if rec.peerStatus != UserStatusActive || rec.peerRole != RoleStudent {
			return ErrNotFound
		}
		if rec.status != FriendshipStatusAccepted {
			return fmt.Errorf("%w: friendship is not accepted", ErrForbidden)
		}

		actorName := friendDisplayName(actor.Name, actor.Username)
		peerName := friendDisplayName(rec.peerName, rec.peerUsername)

		scanRows := func(rows *sql.Rows, capHint int) ([]FriendMessage, error) {
			defer rows.Close()
			out := make([]FriendMessage, 0, min(capHint, 32))
			var msg FriendMessage
			var recalledAt string
			var replyID string
			var replySenderID string
			var replyBody string
			var replyRecalledAt string
			var replySlab []FriendMessageReply
			var replyMsgIndices []int
			dest := [10]any{
				&msg.ID,
				&msg.FriendshipID,
				&msg.SenderID,
				&msg.Body,
				&msg.CreatedAt,
				&recalledAt,
				&replyID,
				&replySenderID,
				&replyBody,
				&replyRecalledAt,
			}
			destSlice := dest[:]
			for rows.Next() {
				msg = FriendMessage{}
				if scanErr := rows.Scan(destSlice...); scanErr != nil {
					return nil, scanErr
				}
				if recalledAt != "" {
					msg.Recalled = true
					msg.RecalledAt = recalledAt
					msg.Body = ""
				}
				if msg.SenderID == actor.ID {
					msg.IsMine = true
					msg.SenderName = actorName
				} else {
					msg.IsMine = false
					msg.SenderName = peerName
				}
				if replyID != "" {
					if replySlab == nil {
						replySlab = make([]FriendMessageReply, 0, min(capHint, 8))
						replyMsgIndices = make([]int, 0, min(capHint, 8))
					}
					replySenderName := peerName
					if replySenderID == actor.ID {
						replySenderName = actorName
					}
					replySlab = append(replySlab, FriendMessageReply{
						MessageID:  replyID,
						SenderName: replySenderName,
						Body:       replyBody,
						Recalled:   replyRecalledAt != "",
					})
					replyMsgIndices = append(replyMsgIndices, len(out))
				}
				out = append(out, msg)
			}
			if rowsErr := rows.Err(); rowsErr != nil {
				return nil, rowsErr
			}
			for i, msgIdx := range replyMsgIndices {
				out[msgIdx].ReplyTo = &replySlab[i]
			}
			return out, nil
		}

		queryLatestWindow := func() ([]FriendMessage, bool, error) {
			var rows *sql.Rows
			var qErr error
			if snap.pinned != nil {
				rows, qErr = snap.pinned.listFriendMessages.QueryContext(ctx, rec.id, limit+1)
			} else {
				msgStmt := snap.tx.StmtContext(ctx, s.stmts.listFriendMessages)
				defer msgStmt.Close()
				rows, qErr = msgStmt.QueryContext(ctx, rec.id, limit+1)
			}
			if qErr != nil {
				return nil, false, qErr
			}
			msgs, scanErr := scanRows(rows, limit+1)
			if scanErr != nil {
				return nil, false, scanErr
			}
			more := len(msgs) > limit
			if more {
				msgs = msgs[:limit]
			}
			slices.Reverse(msgs)
			return msgs, more, nil
		}

		queryAnchor := func(targetID string) (string, string, error) {
			var anchorCreatedAt string
			var anchorID string
			var anchorErr error
			if snap.pinned != nil {
				anchorErr = snap.pinned.lookupFriendMsgAnchor.QueryRowContext(ctx, rec.id, targetID).Scan(&anchorCreatedAt, &anchorID)
			} else {
				anchorStmt := snap.tx.StmtContext(ctx, s.stmts.lookupFriendMessageAnchor)
				anchorErr = anchorStmt.QueryRowContext(ctx, rec.id, targetID).Scan(&anchorCreatedAt, &anchorID)
				_ = anchorStmt.Close()
			}
			return anchorCreatedAt, anchorID, anchorErr
		}

		switch {
		case afterID != "":
			anchorCreatedAt, anchorID, anchorErr := queryAnchor(afterID)
			if errors.Is(anchorErr, sql.ErrNoRows) {
				var winErr error
				messages, hasMore, winErr = queryLatestWindow()
				if winErr != nil {
					return winErr
				}
			} else if anchorErr != nil {
				return anchorErr
			} else {
				var rows *sql.Rows
				var queryErr error
				if snap.pinned != nil {
					rows, queryErr = snap.pinned.listFriendMessagesAfter.QueryContext(ctx, rec.id, anchorCreatedAt, anchorID, limit+1)
					if queryErr != nil {
						return queryErr
					}
					messages, queryErr = scanRows(rows, limit+1)
				} else {
					afterStmt := snap.tx.StmtContext(ctx, s.stmts.listFriendMessagesAfter)
					rows, queryErr = afterStmt.QueryContext(ctx, rec.id, anchorCreatedAt, anchorID, limit+1)
					if queryErr != nil {
						_ = afterStmt.Close()
						return queryErr
					}
					messages, queryErr = scanRows(rows, limit+1)
					_ = afterStmt.Close()
				}
				if queryErr != nil {
					return queryErr
				}
				if len(messages) > limit {
					hasMore = true
					messages = messages[:limit]
				}
			}
		case beforeID != "":
			anchorCreatedAt, anchorID, anchorErr := queryAnchor(beforeID)
			if errors.Is(anchorErr, sql.ErrNoRows) {
				messages = []FriendMessage{}
			} else if anchorErr != nil {
				return anchorErr
			} else {
				var rows *sql.Rows
				var queryErr error
				if snap.pinned != nil {
					rows, queryErr = snap.pinned.listFriendMessagesBef.QueryContext(ctx, rec.id, anchorCreatedAt, anchorID, limit+1)
					if queryErr != nil {
						return queryErr
					}
					messages, queryErr = scanRows(rows, limit+1)
				} else {
					beforeStmt := snap.tx.StmtContext(ctx, s.stmts.listFriendMessagesBefore)
					rows, queryErr = beforeStmt.QueryContext(ctx, rec.id, anchorCreatedAt, anchorID, limit+1)
					if queryErr != nil {
						_ = beforeStmt.Close()
						return queryErr
					}
					messages, queryErr = scanRows(rows, limit+1)
					_ = beforeStmt.Close()
				}
				if queryErr != nil {
					return queryErr
				}
				if len(messages) > limit {
					hasMore = true
					messages = messages[:limit]
				}
				slices.Reverse(messages)
			}
		default:
			var winErr error
			messages, hasMore, winErr = queryLatestWindow()
			if winErr != nil {
				return winErr
			}
		}

		if len(messages) > 0 {
			if reactErr := s.attachFriendMessageReactionsSnapshot(ctx, snap, rec.id, actor.ID, messages); reactErr != nil {
				return reactErr
			}
		}
		return nil
	})
	if err != nil {
		return FriendMessagesResult{}, err
	}

	entry := rec.toEntry(actor.ID)
	if isDefaultWindow && len(messages) > 0 {
		last := messages[len(messages)-1]
		entry.LastMessageBody = last.Body
		entry.LastMessageAt = last.CreatedAt
		entry.LastMessageRecalled = last.Recalled
		if last.Recalled {
			entry.LastMessageBody = ""
		}
	} else if rec.lastMessageAt != "" {
		entry.LastMessageBody = rec.lastMessageBody
		entry.LastMessageAt = rec.lastMessageAt
		entry.LastMessageRecalled = rec.lastMessageRecalled
		if rec.lastMessageRecalled {
			entry.LastMessageBody = ""
		}
	}

	result := FriendMessagesResult{
		Friendship: entry,
		Messages:   messages,
		HasMore:    hasMore,
	}
	if isDefaultWindow && cacheable && s.canCommitFriendDomainAtomics(snapExt, snapAuth, snapFriend) {
		canCommitLocked := func() bool {
			return s.canCommitFriendDomainAtomicsLocked(snapExt, snapAuth, snapFriend)
		}
		if readOnlyView {
			result = trimOwnedFriendMessagesResult(result)
			s.readCache.putFriendMessagesOwned(cacheKey, snapExt, snapAuth, snapFriend, snapMsgVer, result, canCommitLocked)
		} else {
			s.readCache.putFriendMessages(cacheKey, snapExt, snapAuth, snapFriend, snapMsgVer, result, canCommitLocked)
		}
	}
	return result, nil
}

func (s *Store) attachFriendMessageReactionsSnapshot(
	ctx context.Context,
	snap *readSnapshot,
	friendshipID, actorID string,
	messages []FriendMessage,
) error {
	msgIndex := make(map[string]int, len(messages))
	var stack [1024]byte
	idsJSON := stack[:0]
	idsJSON = append(idsJSON, '[')
	for idx := range messages {
		id := messages[idx].ID
		msgIndex[id] = idx
		if idx > 0 {
			idsJSON = append(idsJSON, ',')
		}
		idsJSON = appendJSONString(idsJSON, id)
	}
	idsJSON = append(idsJSON, ']')

	var rows *sql.Rows
	var err error
	if snap.pinned != nil {
		rows, err = snap.pinned.listFriendMsgReactions.QueryContext(ctx, string(idsJSON), friendshipID)
	} else {
		stmt := snap.tx.StmtContext(ctx, s.stmts.listFriendMessageReactionsBatch)
		defer stmt.Close()
		rows, err = stmt.QueryContext(ctx, string(idsJSON), friendshipID)
	}
	if err != nil {
		return err
	}
	defer rows.Close()

	var messageID string
	var userID string
	var emoji string
	dest := [3]any{&messageID, &userID, &emoji}
	destSlice := dest[:]
	for rows.Next() {
		if err := rows.Scan(destSlice...); err != nil {
			return err
		}
		idx, ok := msgIndex[messageID]
		if !ok || messages[idx].Recalled {
			continue
		}
		messages[idx].Reactions = appendReactionAggregate(messages[idx].Reactions, emoji, userID == actorID)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for idx := range messages {
		if len(messages[idx].Reactions) > 1 {
			sortFriendReactions(messages[idx].Reactions)
		}
	}
	return nil
}

func (s *Store) SendFriendMessage(ctx context.Context, actor User, friendshipID, rawBody string) (FriendMessage, error) {
	mutation, err := s.SendFriendMessageWithMeta(ctx, actor, friendshipID, rawBody, "")
	if err != nil {
		return FriendMessage{}, err
	}
	return mutation.Message, nil
}

type sendFriendMessageOp struct {
	actor                   User
	friendshipID            string
	body                    string
	replyToMessageID        string
	msgID                   string
	senderName              string
	needCrossProfanityCheck bool
	mutation                FriendMessageMutation
}

func (s *Store) execSendFriendMessageConn(ctx context.Context, _ *sql.Conn, op *sendFriendMessageOp) error {
	op.mutation = FriendMessageMutation{}
	var recID string
	var userLowID string
	var userHighID string
	var status string
	var updatedAt string
	var lastMessageAt string
	var peerStatus string
	var peerRole string
	var loadErr error
	if s.stmts.rawLoadFriendshipForMessageWrite != nil {
		raw := s.stmts.rawLoadFriendshipForMessageWrite
		raw.args[0].Value = op.actor.ID
		raw.args[1].Value = op.friendshipID
		loadErr = raw.queryOne(ctx, 2, raw.dest[:8])
		if loadErr == nil {
			recID = driverValueString(raw.dest[0])
			userLowID = driverValueString(raw.dest[1])
			userHighID = driverValueString(raw.dest[2])
			status = driverValueString(raw.dest[3])
			updatedAt = driverValueString(raw.dest[4])
			lastMessageAt = driverValueString(raw.dest[5])
			peerStatus = driverValueString(raw.dest[6])
			peerRole = driverValueString(raw.dest[7])
		}
		raw.clearDest(8)
	} else {
		recID, userLowID, userHighID, status, updatedAt, lastMessageAt, peerStatus, peerRole, loadErr =
			s.loadFriendshipForMessageWriteFallback(ctx, op.actor.ID, op.friendshipID)
	}
	if errors.Is(loadErr, sql.ErrNoRows) {
		return ErrNotFound
	}
	if loadErr != nil {
		return loadErr
	}
	if peerStatus != UserStatusActive || peerRole != RoleStudent {
		return ErrNotFound
	}
	if status != FriendshipStatusAccepted {
		return fmt.Errorf("%w: friendship is not accepted", ErrForbidden)
	}

	var reply *FriendMessageReply
	if op.replyToMessageID != "" {
		var name, username string
		reply = &FriendMessageReply{MessageID: op.replyToMessageID}
		err := s.stmts.loadFriendMessageReplyTargetTx.QueryRowContext(ctx, recID, op.replyToMessageID).Scan(&name, &username, &reply.Body)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%w: reply target unavailable", ErrValidation)
		}
		if err != nil {
			return err
		}
		reply.SenderName = friendDisplayName(name, username)
	}

	now := clampMonotonicTime(time.Now().UTC(), lastMessageAt)
	now = clampMonotonicTime(now, updatedAt)
	nowStr := FormatTime(now)

	if op.needCrossProfanityCheck {
		var recentBodiesBuf [recentFriendProfanityMaxKeep]string
		recentBodies, recentErr := s.loadRecentSenderFriendMessageBodiesConn(
			ctx,
			recID,
			op.actor.ID,
			FormatTime(now.Add(-recentFriendProfanityWindow)),
			recentBodiesBuf[:0],
		)
		if recentErr != nil {
			return recentErr
		}
		if safety.ContainsCrossMessageProfanityDescending(op.body, recentBodies) {
			return ErrMessageProfanity
		}
	}

	if s.stmts.rawInsertFriendMessage != nil {
		rawMsg := s.stmts.rawInsertFriendMessage
		rawMsg.args[0].Value = op.msgID
		rawMsg.args[1].Value = recID
		rawMsg.args[2].Value = op.actor.ID
		rawMsg.args[3].Value = op.body
		rawMsg.args[4].Value = nowStr
		rawMsg.args[5].Value = op.replyToMessageID
		if execErr := rawMsg.execArgs(ctx, 6); execErr != nil {
			return execErr
		}
	} else if _, execErr := s.stmts.insertFriendMessage.ExecContext(ctx, op.msgID, recID, op.actor.ID, op.body, nowStr, op.replyToMessageID); execErr != nil {
		return execErr
	}

	if s.stmts.rawTouchFriendshipUpdatedAt != nil {
		rawTouch := s.stmts.rawTouchFriendshipUpdatedAt
		rawTouch.args[0].Value = nowStr
		rawTouch.args[1].Value = op.body
		rawTouch.args[2].Value = nowStr
		rawTouch.args[3].Value = recID
		if execErr := rawTouch.execArgs(ctx, 4); execErr != nil {
			return execErr
		}
	} else if _, execErr := s.stmts.touchFriendshipUpdatedAt.ExecContext(ctx, nowStr, op.body, nowStr, recID); execErr != nil {
		return execErr
	}

	peerID := userLowID
	if userLowID == op.actor.ID {
		peerID = userHighID
	}
	created := FriendMessage{
		ID:           op.msgID,
		FriendshipID: recID,
		SenderID:     op.actor.ID,
		IsMine:       true,
		SenderName:   op.senderName,
		Body:         op.body,
		CreatedAt:    nowStr,
		ReplyTo:      reply,
	}
	peerMsg := created
	peerMsg.IsMine = false

	op.mutation = FriendMessageMutation{
		Message:     created,
		PeerMessage: peerMsg,
		PeerUserID:  peerID,
	}
	return nil
}

func (s *Store) postCommitSendFriendMessage(op *sendFriendMessageOp) {
	s.readCache.bumpFriendshipMsgVersion(op.mutation.Message.FriendshipID)
	s.readCache.bumpUserFriendVersions(op.actor.ID, op.mutation.PeerUserID)
}

func (s *Store) SendFriendMessageWithMeta(ctx context.Context, actor User, friendshipID, rawBody, replyToMessageID string) (FriendMessageMutation, error) {
	if actor.Role != RoleStudent {
		return FriendMessageMutation{}, ErrForbidden
	}
	trimmedID := strings.TrimSpace(friendshipID)
	if strings.TrimSpace(actor.ID) == "" || trimmedID == "" {
		return FriendMessageMutation{}, ErrNotFound
	}

	body, err := ValidateFriendMessageText(rawBody)
	if err != nil {
		return FriendMessageMutation{}, err
	}
	replyToMessageID = strings.TrimSpace(replyToMessageID)
	needCrossProfanityCheck := safety.CanTriggerCrossMessageProfanity(body)

	msgID, err := NewID("fmsg")
	if err != nil {
		return FriendMessageMutation{}, err
	}

	op := sendFriendMessageOp{
		actor:                   actor,
		friendshipID:            trimmedID,
		body:                    body,
		replyToMessageID:        replyToMessageID,
		msgID:                   msgID,
		senderName:              friendDisplayName(actor.Name, actor.Username),
		needCrossProfanityCheck: needCrossProfanityCheck,
	}

	const inFlightDomains = cacheDomainFriend
	var lb leaderWriteBatch
	started, beginErr := s.tryBeginLeaderWrite(ctx, &lb, inFlightDomains)
	if beginErr != nil {
		return FriendMessageMutation{}, beginErr
	}
	if started {
		defer s.finishLeaderWrite(&lb)
		opErr := s.execSendFriendMessageConn(ctx, s.writeConn, &op)
		committed, commitErr := s.commitLeaderWrite(ctx, &lb, 0, opErr)
		if commitErr != nil {
			return FriendMessageMutation{}, commitErr
		}
		if committed {
			s.postCommitSendFriendMessage(&op)
		}
		s.finishLeaderWrite(&lb)
		return op.mutation, nil
	}

	if err := enqueueWriteConnOp(s, ctx, inFlightDomains, 0, &op, (*Store).execSendFriendMessageConn, (*Store).postCommitSendFriendMessage); err != nil {
		return FriendMessageMutation{}, err
	}
	return op.mutation, nil
}

func (s *Store) ToggleFriendMessageReaction(
	ctx context.Context,
	actor User,
	friendshipID, messageID, rawEmoji string,
) (FriendMessageReactionResult, string, []FriendMessageReaction, error) {
	if actor.Role != RoleStudent {
		return FriendMessageReactionResult{}, "", nil, ErrForbidden
	}
	trimmedFriendshipID := strings.TrimSpace(friendshipID)
	trimmedMessageID := strings.TrimSpace(messageID)
	if strings.TrimSpace(actor.ID) == "" || trimmedFriendshipID == "" || trimmedMessageID == "" {
		return FriendMessageReactionResult{}, "", nil, ErrNotFound
	}

	emoji, ok := NormalizeFriendReactionEmoji(rawEmoji)
	if !ok {
		return FriendMessageReactionResult{}, "", nil, fmt.Errorf("%w: invalid reaction emoji", ErrValidation)
	}

	var result FriendMessageReactionResult
	var peerUserID string
	var peerReactions []FriendMessageReaction

	err := s.withWriteConnDomains(ctx, cacheDomainFriend, 0, func(ctx context.Context, _ *sql.Conn) error {
		var recID string
		var userLowID string
		var userHighID string
		var status string
		var peerStatus string
		var peerRole string
		var msgExists int
		var msgRecalledAt string
		loadErr := s.stmts.loadFriendshipAndMessageForReactionTx.QueryRowContext(
			ctx,
			actor.ID,
			trimmedMessageID,
			trimmedFriendshipID,
			actor.ID,
			actor.ID,
		).Scan(
			&recID,
			&userLowID,
			&userHighID,
			&status,
			&peerStatus,
			&peerRole,
			&msgExists,
			&msgRecalledAt,
		)
		if errors.Is(loadErr, sql.ErrNoRows) {
			return ErrNotFound
		}
		if loadErr != nil {
			return loadErr
		}
		if peerStatus != UserStatusActive || peerRole != RoleStudent {
			return ErrNotFound
		}
		if status != FriendshipStatusAccepted {
			return fmt.Errorf("%w: friendship is not accepted", ErrForbidden)
		}
		if msgExists == 0 {
			return ErrNotFound
		}
		if msgRecalledAt != "" {
			return fmt.Errorf("%w: cannot react to recalled message", ErrConflict)
		}

		type reactionRow struct {
			userID string
			emoji  string
		}
		existingRows := make([]reactionRow, 0, 2)
		actorExistingEmoji := ""
		actorHadReaction := false

		rows, listErr := s.stmts.listFriendMessageReactionsByMessageTx.QueryContext(ctx, trimmedMessageID)
		if listErr != nil {
			return listErr
		}
		var uid string
		var em string
		dest := [2]any{&uid, &em}
		destSlice := dest[:]
		for rows.Next() {
			if scanErr := rows.Scan(destSlice...); scanErr != nil {
				_ = rows.Close()
				return scanErr
			}
			if uid == actor.ID {
				actorHadReaction = true
				actorExistingEmoji = em
			} else {
				existingRows = append(existingRows, reactionRow{userID: uid, emoji: em})
			}
		}
		rowsErr := rows.Err()
		_ = rows.Close()
		if rowsErr != nil {
			return rowsErr
		}

		myReaction := ""
		wrote := true
		if emoji == "" || (actorHadReaction && actorExistingEmoji == emoji) {
			if actorHadReaction {
				if _, delErr := s.stmts.deleteFriendMessageReactionTx.ExecContext(ctx, trimmedMessageID, actor.ID); delErr != nil {
					return delErr
				}
			} else {
				wrote = false
			}
		} else {
			nowStr := FormatTime(time.Now().UTC())
			if _, upsertErr := s.stmts.upsertFriendMessageReactionTx.ExecContext(ctx, trimmedMessageID, recID, actor.ID, emoji, nowStr); upsertErr != nil {
				return upsertErr
			}
			myReaction = emoji
		}

		if userLowID == actor.ID {
			peerUserID = userHighID
		} else {
			peerUserID = userLowID
		}
		actorReactions := make([]FriendMessageReaction, 0, 2)
		peerReactions = make([]FriendMessageReaction, 0, 2)
		for _, row := range existingRows {
			actorReactions = appendReactionAggregate(actorReactions, row.emoji, false)
			peerReactions = appendReactionAggregate(peerReactions, row.emoji, row.userID == peerUserID)
		}
		if myReaction != "" {
			actorReactions = appendReactionAggregate(actorReactions, myReaction, true)
			peerReactions = appendReactionAggregate(peerReactions, myReaction, false)
		}

		sortFriendReactions(actorReactions)
		sortFriendReactions(peerReactions)

		result = FriendMessageReactionResult{
			FriendshipID: recID,
			MessageID:    trimmedMessageID,
			MyReaction:   myReaction,
			Reactions:    actorReactions,
		}
		if !wrote {
			return errNoOpTx
		}
		return nil
	}, func() {
		s.readCache.bumpFriendshipMsgVersion(trimmedFriendshipID)
	})
	if err != nil {
		return FriendMessageReactionResult{}, "", nil, err
	}
	return result, peerUserID, peerReactions, nil
}

func (s *Store) RecallFriendMessageWithMeta(
	ctx context.Context,
	actor User,
	friendshipID, messageID string,
) (FriendMessageRecallMutation, error) {
	if actor.Role != RoleStudent {
		return FriendMessageRecallMutation{}, ErrForbidden
	}
	trimmedFriendshipID := strings.TrimSpace(friendshipID)
	trimmedMessageID := strings.TrimSpace(messageID)
	if strings.TrimSpace(actor.ID) == "" || trimmedFriendshipID == "" || trimmedMessageID == "" {
		return FriendMessageRecallMutation{}, ErrNotFound
	}

	var mutation FriendMessageRecallMutation
	err := s.withWriteConnDomains(ctx, cacheDomainFriend, 0, func(ctx context.Context, _ *sql.Conn) error {
		mutation = FriendMessageRecallMutation{}
		var recID string
		var userLowID string
		var userHighID string
		var status string
		var friendshipUpdatedAt string
		var peerStatus string
		var peerRole string
		var msgID string
		var msgSenderID string
		var msgCreatedAt string
		var msgRecalledAt string
		loadErr := s.stmts.loadFriendshipAndMessageForRecallTx.QueryRowContext(
			ctx,
			actor.ID,
			trimmedMessageID,
			trimmedFriendshipID,
			actor.ID,
			actor.ID,
		).Scan(
			&recID,
			&userLowID,
			&userHighID,
			&status,
			&friendshipUpdatedAt,
			&peerStatus,
			&peerRole,
			&msgID,
			&msgSenderID,
			&msgCreatedAt,
			&msgRecalledAt,
		)
		if errors.Is(loadErr, sql.ErrNoRows) {
			return ErrNotFound
		}
		if loadErr != nil {
			return loadErr
		}
		if peerStatus != UserStatusActive || peerRole != RoleStudent {
			return ErrNotFound
		}
		if status != FriendshipStatusAccepted {
			return fmt.Errorf("%w: friendship is not accepted", ErrForbidden)
		}
		if msgID == "" {
			return ErrNotFound
		}
		if msgSenderID != actor.ID {
			return fmt.Errorf("%w: cannot recall another user's message", ErrForbidden)
		}

		peerID := userLowID
		if userLowID == actor.ID {
			peerID = userHighID
		}
		senderName := friendDisplayName(actor.Name, actor.Username)

		if msgRecalledAt != "" {
			recalled := FriendMessage{
				ID:           msgID,
				FriendshipID: recID,
				SenderID:     actor.ID,
				IsMine:       true,
				SenderName:   senderName,
				Body:         "",
				CreatedAt:    msgCreatedAt,
				Recalled:     true,
				RecalledAt:   msgRecalledAt,
			}
			peerMsg := recalled
			peerMsg.IsMine = false
			mutation = FriendMessageRecallMutation{
				Message:         recalled,
				PeerMessage:     peerMsg,
				PeerUserID:      peerID,
				AlreadyRecalled: true,
			}
			return errNoOpTx
		}

		now := time.Now().UTC()
		createdTime, parseErr := ParseTime(msgCreatedAt)
		if parseErr != nil {
			return fmt.Errorf("%w: invalid message timestamp", ErrValidation)
		}
		if now.Sub(createdTime) > FriendMessageRecallWindow {
			return fmt.Errorf("%w: recall window expired", ErrValidation)
		}

		recalledAt := clampMonotonicTime(now, msgCreatedAt)
		recalledAtStr := FormatTime(recalledAt)
		if _, execErr := s.stmts.recallFriendMessageTx.ExecContext(ctx, recalledAtStr, msgID, recID, actor.ID); execErr != nil {
			return execErr
		}
		if _, delErr := s.stmts.deleteFriendMessageReactionsByMessageTx.ExecContext(ctx, msgID); delErr != nil {
			return delErr
		}

		isLatest := false
		var latestID string
		latestErr := s.stmts.latestFriendMessageIDTx.QueryRowContext(ctx, recID).Scan(&latestID)
		if latestErr != nil && !errors.Is(latestErr, sql.ErrNoRows) {
			return latestErr
		}
		if latestErr == nil && latestID == msgID {
			isLatest = true
			nextUpdatedAt := FormatTime(clampMonotonicTime(recalledAt, friendshipUpdatedAt))
			if _, updErr := s.stmts.markFriendshipLastMessageRecalledTx.ExecContext(ctx, nextUpdatedAt, recID); updErr != nil {
				return updErr
			}
		}

		recalled := FriendMessage{
			ID:           msgID,
			FriendshipID: recID,
			SenderID:     actor.ID,
			IsMine:       true,
			SenderName:   senderName,
			Body:         "",
			CreatedAt:    msgCreatedAt,
			Recalled:     true,
			RecalledAt:   recalledAtStr,
		}
		peerMsg := recalled
		peerMsg.IsMine = false

		mutation = FriendMessageRecallMutation{
			Message:         recalled,
			PeerMessage:     peerMsg,
			PeerUserID:      peerID,
			IsLatestMessage: isLatest,
			AlreadyRecalled: false,
		}
		return nil
	}, func() {
		if mutation.AlreadyRecalled {
			return
		}
		s.readCache.bumpFriendshipMsgVersion(mutation.Message.FriendshipID)
		if mutation.IsLatestMessage {
			s.readCache.bumpUserFriendVersions(actor.ID, mutation.PeerUserID)
		}
	})
	if err != nil {
		return FriendMessageRecallMutation{}, err
	}
	return mutation, nil
}

func ClampFriendMessagesLimit(limit int) int {
	if limit <= 0 {
		return defaultFriendMessagesLimit
	}
	if limit > maxFriendMessagesLimit {
		return maxFriendMessagesLimit
	}
	return limit
}
