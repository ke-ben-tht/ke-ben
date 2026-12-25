package store

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"strings"
	"sync"
	"time"
)

const (
	MaxWebPushSubscriptionsPerUser = 10
	maxWebPushUserAgentRunes       = 256
	pushSubShardCount              = 16
)

type pushSubCountShard struct {
	mu     sync.RWMutex
	counts map[string]uint16
	_      [32]byte
}

type VAPIDKeyPair struct {
	PublicKey  string
	PrivateKey string
}

type WebPushSubscription struct {
	ID        string
	UserID    string
	Endpoint  string
	P256DH    string
	Auth      string
	UserAgent string
	CreatedAt string
	UpdatedAt string
	Prefs     UserPreferences
}

func (s *Store) hydratePushSubCounts(ctx context.Context) {
	if s == nil || s.stmts == nil || s.stmts.countPushSubsByUser == nil {
		return
	}
	extGen := s.externalGen.Load()
	_ = s.reconcilePushSubCounts(ctx, extGen)
}

func (s *Store) reconcilePushSubCounts(ctx context.Context, extGen uint64) bool {
	if s == nil || s.stmts == nil || s.stmts.countPushSubsByUser == nil {
		return false
	}
	if ctx == nil {
		ctx = context.Background()
	}
	s.pushSubReconcileMu.Lock()
	defer s.pushSubReconcileMu.Unlock()
	if extGen != 0 && s.pushSubHydratedExt.Load() == extGen {
		return true
	}
	if s.localWriteInFlight.Load() {
		return false
	}
	mutSeqBefore := s.pushSubMutationSeq.Load()

	rows, err := s.stmts.countPushSubsByUser.QueryContext(ctx)
	if err != nil {
		return false
	}
	var perShard [pushSubShardCount]map[string]uint16
	var total int64
	var userID string
	var count int64
	dest := [2]any{&userID, &count}
	destSlice := dest[:]
	for rows.Next() {
		if scanErr := rows.Scan(destSlice...); scanErr != nil {
			_ = rows.Close()
			return false
		}
		if userID == "" || count <= 0 {
			continue
		}
		idx := stringShardIndex(userID, pushSubShardCount-1)
		if perShard[idx] == nil {
			perShard[idx] = make(map[string]uint16, 4)
		}
		if count > 65535 {
			perShard[idx][userID] = 65535
		} else {
			perShard[idx][userID] = uint16(count)
		}
		total += count
	}
	rowsErr := rows.Err()
	_ = rows.Close()
	if rowsErr != nil {
		return false
	}
	if s.localWriteInFlight.Load() || s.pushSubMutationSeq.Load() != mutSeqBefore || (extGen != 0 && s.externalGen.Load() != extGen) || !s.stampMatchesKnown() {
		return false
	}
	for i := range s.pushSubShards {
		s.pushSubShards[i].mu.Lock()
	}
	if s.localWriteInFlight.Load() || s.pushSubMutationSeq.Load() != mutSeqBefore || (extGen != 0 && s.externalGen.Load() != extGen) || !s.stampMatchesKnownNoSyscall(cacheDomainPush) {
		for i := len(s.pushSubShards) - 1; i >= 0; i-- {
			s.pushSubShards[i].mu.Unlock()
		}
		return false
	}
	for i := range s.pushSubShards {
		s.pushSubShards[i].counts = perShard[i]
	}
	s.totalPushSubs.Store(total)
	if extGen != 0 {
		s.pushSubHydratedExt.Store(extGen)
	}
	for i := len(s.pushSubShards) - 1; i >= 0; i-- {
		s.pushSubShards[i].mu.Unlock()
	}
	return true
}

func (s *Store) setUserPushSubCount(userID string, newCount int64) {
	if s == nil || userID == "" {
		return
	}
	if newCount < 0 {
		newCount = 0
	}
	if newCount > 65535 {
		newCount = 65535
	}
	shard := &s.pushSubShards[stringShardIndex(userID, pushSubShardCount-1)]
	shard.mu.Lock()
	s.pushSubMutationSeq.Add(1)
	var oldCount uint16
	if shard.counts != nil {
		oldCount = shard.counts[userID]
	}
	if newCount == 0 {
		if shard.counts != nil {
			delete(shard.counts, userID)
		}
	} else {
		if shard.counts == nil {
			shard.counts = make(map[string]uint16, 4)
		}
		shard.counts[userID] = uint16(newCount)
	}
	delta := newCount - int64(oldCount)
	if delta != 0 {
		s.totalPushSubs.Add(delta)
	}
	shard.mu.Unlock()
}

func (s *Store) decrementUserPushSubCount(userID string, delta int64) {
	if s == nil || userID == "" || delta <= 0 {
		return
	}
	shard := &s.pushSubShards[stringShardIndex(userID, pushSubShardCount-1)]
	shard.mu.Lock()
	s.pushSubMutationSeq.Add(1)
	if shard.counts != nil {
		oldCount := int64(shard.counts[userID])
		if oldCount > 0 {
			newCount := oldCount - delta
			if newCount <= 0 {
				delete(shard.counts, userID)
				s.totalPushSubs.Add(-oldCount)
			} else {
				shard.counts[userID] = uint16(newCount)
				s.totalPushSubs.Add(-delta)
			}
		}
	}
	shard.mu.Unlock()
}

func (s *Store) clearUserPushSubCount(userID string) {
	s.setUserPushSubCount(userID, 0)
}

func (s *Store) HasAnyWebPushSubscriptions(ctx context.Context) bool {
	if s == nil {
		return false
	}
	extGen, ok := s.syncExternalStamp(cacheDomainPush)
	if !ok {
		return true
	}
	if s.pushSubHydratedExt.Load() != extGen {
		if !s.reconcilePushSubCounts(ctx, extGen) {
			return true
		}
	}
	return s.totalPushSubs.Load() > 0
}

func (s *Store) HasWebPushSubscriptionForUser(ctx context.Context, userID string) bool {
	if s == nil {
		return false
	}
	cleanUserID := strings.TrimSpace(userID)
	if cleanUserID == "" {
		return false
	}
	extGen, ok := s.syncExternalStamp(cacheDomainPush)
	if !ok {
		return true
	}
	if s.pushSubHydratedExt.Load() != extGen {
		if !s.reconcilePushSubCounts(ctx, extGen) {
			return true
		}
	}
	if s.totalPushSubs.Load() <= 0 {
		return false
	}
	shard := &s.pushSubShards[stringShardIndex(cleanUserID, pushSubShardCount-1)]
	shard.mu.RLock()
	has := shard.counts != nil && shard.counts[cleanUserID] > 0
	shard.mu.RUnlock()
	return has
}

func generateVAPIDKeys() (VAPIDKeyPair, error) {
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return VAPIDKeyPair{}, err
	}
	pubRaw := make([]byte, 65)
	pubRaw[0] = 0x04
	priv.X.FillBytes(pubRaw[1:33])
	priv.Y.FillBytes(pubRaw[33:65])
	privRaw := make([]byte, 32)
	priv.D.FillBytes(privRaw)
	return VAPIDKeyPair{
		PublicKey:  base64.RawURLEncoding.EncodeToString(pubRaw),
		PrivateKey: base64.RawURLEncoding.EncodeToString(privRaw),
	}, nil
}

func (s *Store) GetOrCreateVAPIDKeys(ctx context.Context) (VAPIDKeyPair, error) {
	var existing VAPIDKeyPair
	err := s.stmts.getVAPIDKeys.QueryRowContext(ctx).Scan(&existing.PublicKey, &existing.PrivateKey)
	if err == nil && existing.PublicKey != "" && existing.PrivateKey != "" {
		return existing, nil
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return VAPIDKeyPair{}, err
	}

	generated, genErr := generateVAPIDKeys()
	if genErr != nil {
		return VAPIDKeyPair{}, genErr
	}
	var out VAPIDKeyPair
	err = s.withWriteConn(ctx, 0, func(ctx context.Context, _ *sql.Conn) error {
		nowStr := FormatTime(time.Now().UTC())
		res, execErr := s.stmts.insertVAPIDKeysIgnoreTx.ExecContext(
			ctx,
			generated.PublicKey,
			generated.PrivateKey,
			nowStr,
		)
		if execErr != nil {
			return execErr
		}
		if scanErr := s.stmts.getVAPIDKeysTx.QueryRowContext(ctx).Scan(&out.PublicKey, &out.PrivateKey); scanErr != nil {
			return scanErr
		}
		affected, affErr := res.RowsAffected()
		if affErr != nil {
			return affErr
		}
		if affected == 0 {
			return errNoOpTx
		}
		return nil
	})
	if err != nil {
		return VAPIDKeyPair{}, err
	}
	return out, nil
}

func (s *Store) UpsertWebPushSubscription(
	ctx context.Context,
	userID, endpoint, p256dh, auth, userAgent string,
) (WebPushSubscription, error) {
	return s.UpsertWebPushSubscriptionWithSession(ctx, userID, endpoint, p256dh, auth, userAgent, "")
}

func (s *Store) UpsertWebPushSubscriptionWithSession(
	ctx context.Context,
	userID, endpoint, p256dh, auth, userAgent, sessionTokenHash string,
) (WebPushSubscription, error) {
	cleanUserID := strings.TrimSpace(userID)
	cleanEndpoint := strings.TrimSpace(endpoint)
	cleanP256DH := strings.TrimSpace(p256dh)
	cleanAuth := strings.TrimSpace(auth)
	cleanSessionHash := strings.TrimSpace(sessionTokenHash)
	if cleanUserID == "" || cleanEndpoint == "" || cleanP256DH == "" || cleanAuth == "" {
		return WebPushSubscription{}, ErrValidation
	}
	cleanUA := strings.TrimSpace(userAgent)
	if len(cleanUA) > maxWebPushUserAgentRunes {
		uaRunes := []rune(cleanUA)
		if len(uaRunes) > maxWebPushUserAgentRunes {
			cleanUA = string(uaRunes[:maxWebPushUserAgentRunes])
		}
	}

	subID, err := NewID("wpush")
	if err != nil {
		return WebPushSubscription{}, err
	}
	var saved WebPushSubscription
	var prevUserID string
	var newUserCount int64
	var prevUserCount int64
	err = s.withWriteConnPostCommit(ctx, cacheDomainPush, func(ctx context.Context, _ *sql.Conn) error {
		var status string
		scanErr := s.stmts.userStatusByIDTx.QueryRowContext(ctx, cleanUserID).Scan(&status)
		if errors.Is(scanErr, sql.ErrNoRows) {
			return ErrNotFound
		}
		if scanErr != nil {
			return scanErr
		}
		if status != UserStatusActive {
			return ErrAccountDisabled
		}
		nowStr := FormatTime(time.Now().UTC())
		if cleanSessionHash != "" {
			var activeSession int
			sessionErr := s.stmts.activeSessionByHashAndUserTx.QueryRowContext(
				ctx,
				cleanSessionHash,
				cleanUserID,
				nowStr,
			).Scan(&activeSession)
			if errors.Is(sessionErr, sql.ErrNoRows) {
				return ErrInvalidCredentials
			}
			if sessionErr != nil {
				return sessionErr
			}
		}

		prevUserID = ""
		if oldErr := s.stmts.lookupWebPushEndpointUserTx.QueryRowContext(ctx, cleanEndpoint).Scan(&prevUserID); oldErr != nil && !errors.Is(oldErr, sql.ErrNoRows) {
			return oldErr
		}

		if scanErr := s.stmts.upsertWebPushSubTx.QueryRowContext(
			ctx,
			subID,
			cleanUserID,
			cleanEndpoint,
			cleanP256DH,
			cleanAuth,
			cleanUA,
			cleanSessionHash,
			nowStr,
			nowStr,
		).Scan(
			&saved.ID,
			&saved.UserID,
			&saved.Endpoint,
			&saved.P256DH,
			&saved.Auth,
			&saved.UserAgent,
			&saved.CreatedAt,
			&saved.UpdatedAt,
		); scanErr != nil {
			return scanErr
		}

		if _, pruneErr := s.stmts.pruneOrphanedUserWebPushSubsTx.ExecContext(ctx, cleanUserID, nowStr); pruneErr != nil {
			return pruneErr
		}

		if err := s.stmts.countUserWebPushSubsTx.QueryRowContext(ctx, cleanUserID).Scan(&newUserCount); err != nil {
			return err
		}
		if newUserCount > MaxWebPushSubscriptionsPerUser {
			res, execErr := s.stmts.pruneWebPushSubsTx.ExecContext(
				ctx,
				cleanUserID,
				cleanEndpoint,
				cleanUserID,
				cleanEndpoint,
				max(MaxWebPushSubscriptionsPerUser-1, 0),
			)
			if execErr != nil {
				return execErr
			}
			prunedCount, affErr := res.RowsAffected()
			if affErr != nil {
				return affErr
			}
			newUserCount -= prunedCount
		}
		if prevUserID != "" && prevUserID != cleanUserID {
			if err := s.stmts.countUserWebPushSubsTx.QueryRowContext(ctx, prevUserID).Scan(&prevUserCount); err != nil {
				return err
			}
		}
		return nil
	}, func() {
		s.setUserPushSubCount(cleanUserID, newUserCount)
		if prevUserID != "" && prevUserID != cleanUserID {
			s.setUserPushSubCount(prevUserID, prevUserCount)
		}
	})
	if err != nil {
		return WebPushSubscription{}, err
	}
	return saved, nil
}

func (s *Store) DeleteWebPushSubscription(ctx context.Context, userID, endpoint string) error {
	cleanUserID := strings.TrimSpace(userID)
	cleanEndpoint := strings.TrimSpace(endpoint)
	if cleanUserID == "" || cleanEndpoint == "" {
		return ErrValidation
	}
	var deletedCount int64
	return s.withWriteConnPostCommit(ctx, cacheDomainPush, func(ctx context.Context, _ *sql.Conn) error {
		deletedCount = 0
		res, err := s.stmts.deleteWebPushSubTx.ExecContext(ctx, cleanUserID, cleanEndpoint)
		if err != nil {
			return err
		}
		affected, affErr := res.RowsAffected()
		if affErr != nil {
			return affErr
		}
		if affected == 0 {
			return errNoOpTx
		}
		deletedCount = affected
		return nil
	}, func() {
		if deletedCount > 0 {
			s.decrementUserPushSubCount(cleanUserID, deletedCount)
		}
	})
}

func (s *Store) DeleteWebPushEndpoint(ctx context.Context, endpoint string) error {
	cleanEndpoint := strings.TrimSpace(endpoint)
	if cleanEndpoint == "" {
		return nil
	}
	var deletedUserID string
	return s.withWriteConnPostCommit(ctx, cacheDomainPush, func(ctx context.Context, _ *sql.Conn) error {
		deletedUserID = ""
		err := s.stmts.deleteWebPushEndpointReturningTx.QueryRowContext(ctx, cleanEndpoint).Scan(&deletedUserID)
		if errors.Is(err, sql.ErrNoRows) {
			return errNoOpTx
		}
		return err
	}, func() {
		if deletedUserID != "" {
			s.decrementUserPushSubCount(deletedUserID, 1)
		}
	})
}

func (s *Store) scanWebPushSubRows(rows *sql.Rows) ([]WebPushSubscription, error) {
	subs := make([]WebPushSubscription, 0, 4)
	var subscription WebPushSubscription
	var rawPrefs string
	dest := [7]any{
		&subscription.ID,
		&subscription.UserID,
		&subscription.Endpoint,
		&subscription.P256DH,
		&subscription.Auth,
		&subscription.UpdatedAt,
		&rawPrefs,
	}
	destSlice := dest[:]
	for rows.Next() {
		subscription = WebPushSubscription{}
		if scanErr := rows.Scan(destSlice...); scanErr != nil {
			return nil, scanErr
		}
		prefs, parseErr := s.parseCachedUserPreferences(rawPrefs)
		if parseErr != nil {
			prefs = UserPreferences{DiscreetNotifications: true}
		}
		subscription.Prefs = prefs
		subs = append(subs, subscription)
	}
	return subs, rows.Err()
}

func (s *Store) ListWebPushSubscriptionsForUserIDs(ctx context.Context, userIDs []string) ([]WebPushSubscription, error) {
	if len(userIDs) == 0 {
		return nil, nil
	}
	var singleID string
	if len(userIDs) == 1 {
		singleID = strings.TrimSpace(userIDs[0])
		if singleID == "" {
			return nil, nil
		}
		nowStr := FormatTime(time.Now().UTC())
		rows, err := s.stmts.listWebPushSubsSingle.QueryContext(ctx, UserStatusActive, singleID, nowStr)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		return s.scanWebPushSubRows(rows)
	}

	seen := make(map[string]struct{}, len(userIDs))
	unique := make([]string, 0, len(userIDs))
	for _, id := range userIDs {
		trimmed := strings.TrimSpace(id)
		if trimmed == "" {
			continue
		}
		if _, ok := seen[trimmed]; ok {
			continue
		}
		seen[trimmed] = struct{}{}
		unique = append(unique, trimmed)
	}
	if len(unique) == 0 {
		return nil, nil
	}
	nowStr := FormatTime(time.Now().UTC())
	var rows *sql.Rows
	var err error
	if len(unique) == 1 {
		rows, err = s.stmts.listWebPushSubsSingle.QueryContext(ctx, UserStatusActive, unique[0], nowStr)
	} else {
		var idsBuf [512]byte
		idsJSON := appendJSONStringArray(idsBuf[:0], unique)
		rows, err = s.stmts.listWebPushSubsMulti.QueryContext(ctx, string(idsJSON), UserStatusActive, nowStr)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return s.scanWebPushSubRows(rows)
}

func (s *Store) ListCaseStaffWebPushSubscriptions(
	ctx context.Context,
	schoolID, assignedTo string,
	includeSchoolStaff bool,
) ([]WebPushSubscription, error) {
	cleanSchool := strings.TrimSpace(schoolID)
	cleanAssigned := strings.TrimSpace(assignedTo)
	if cleanSchool == "" {
		return nil, nil
	}
	includeFlag := 0
	if includeSchoolStaff {
		includeFlag = 1
	}
	nowStr := FormatTime(time.Now().UTC())
	rows, err := s.stmts.listCaseStaffWebPushSubs.QueryContext(
		ctx,
		cleanAssigned,
		cleanAssigned,
		cleanSchool,
		cleanSchool,
		includeFlag,
		cleanSchool,
		nowStr,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return s.scanWebPushSubRows(rows)
}
