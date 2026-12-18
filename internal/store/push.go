package store

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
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
	for rows.Next() {
		var uid string
		var cnt int64
		if scanErr := rows.Scan(&uid, &cnt); scanErr != nil {
			_ = rows.Close()
			return false
		}
		if uid == "" || cnt <= 0 {
			continue
		}
		idx := stringShardIndex(uid, pushSubShardCount-1)
		if perShard[idx] == nil {
			perShard[idx] = make(map[string]uint16, 4)
		}
		if cnt > 65535 {
			perShard[idx][uid] = 65535
		} else {
			perShard[idx][uid] = uint16(cnt)
		}
		total += cnt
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
	if s.localWriteInFlight.Load() || s.pushSubMutationSeq.Load() != mutSeqBefore || (extGen != 0 && s.externalGen.Load() != extGen) || !s.stampMatchesKnown() {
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

func (s *Store) decUserPushSubCount(userID string, delta int64) {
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
	extGen, ok := s.syncExternalStamp(domPush)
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
	extGen, ok := s.syncExternalStamp(domPush)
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
	uaRunes := []rune(strings.TrimSpace(userAgent))
	if len(uaRunes) > maxWebPushUserAgentRunes {
		uaRunes = uaRunes[:maxWebPushUserAgentRunes]
	}
	cleanUA := string(uaRunes)

	subID, err := NewID("wpush")
	if err != nil {
		return WebPushSubscription{}, err
	}
	var saved WebPushSubscription
	var prevUserID string
	var newUserCount int64
	var prevUserCount int64
	err = s.withWriteConnPostCommit(ctx, domPush, func(ctx context.Context, _ *sql.Conn) error {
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
	return s.withWriteConnPostCommit(ctx, domPush, func(ctx context.Context, _ *sql.Conn) error {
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
			s.decUserPushSubCount(cleanUserID, deletedCount)
		}
	})
}

func (s *Store) DeleteWebPushEndpoint(ctx context.Context, endpoint string) error {
	cleanEndpoint := strings.TrimSpace(endpoint)
	if cleanEndpoint == "" {
		return nil
	}
	var deletedUserID string
	return s.withWriteConnPostCommit(ctx, domPush, func(ctx context.Context, _ *sql.Conn) error {
		deletedUserID = ""
		err := s.stmts.deleteWebPushEndpointReturningTx.QueryRowContext(ctx, cleanEndpoint).Scan(&deletedUserID)
		if errors.Is(err, sql.ErrNoRows) {
			return errNoOpTx
		}
		return err
	}, func() {
		if deletedUserID != "" {
			s.decUserPushSubCount(deletedUserID, 1)
		}
	})
}

func (s *Store) GetUserPrefsRead(ctx context.Context, userID string) (UserPreferences, bool, error) {
	cleanUserID := strings.TrimSpace(userID)
	if cleanUserID == "" {
		return UserPreferences{}, false, nil
	}
	var rawPrefs string
	var status string
	err := s.stmts.getUserPrefsRead.QueryRowContext(ctx, cleanUserID).Scan(&rawPrefs, &status)
	if errors.Is(err, sql.ErrNoRows) || status != UserStatusActive {
		return UserPreferences{}, false, nil
	}
	if err != nil {
		return UserPreferences{}, false, err
	}
	prefs, parseErr := parseCachedUserPreferences(rawPrefs)
	if parseErr != nil {
		return UserPreferences{}, true, nil
	}
	return prefs, true, nil
}

func scanWebPushSubRows(rows *sql.Rows) ([]WebPushSubscription, error) {
	var subs []WebPushSubscription
	var rawPrefs string
	for rows.Next() {
		var sub WebPushSubscription
		if scanErr := rows.Scan(
			&sub.ID,
			&sub.UserID,
			&sub.Endpoint,
			&sub.P256DH,
			&sub.Auth,
			&sub.UpdatedAt,
			&rawPrefs,
		); scanErr != nil {
			return nil, scanErr
		}
		prefs, parseErr := parseCachedUserPreferences(rawPrefs)
		if parseErr != nil {
			prefs = UserPreferences{DiscreetNotifications: true}
		}
		sub.Prefs = prefs
		subs = append(subs, sub)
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
		return scanWebPushSubRows(rows)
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
		idsJSON, marshalErr := json.Marshal(unique)
		if marshalErr != nil {
			return nil, marshalErr
		}
		rows, err = s.stmts.listWebPushSubsMulti.QueryContext(ctx, UserStatusActive, string(idsJSON), nowStr)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanWebPushSubRows(rows)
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
	return scanWebPushSubRows(rows)
}

func (s *Store) ListCaseStaffRecipientUserIDs(
	ctx context.Context,
	schoolID, assignedTo string,
	includeSchoolStaff bool,
) ([]string, error) {
	cleanSchool := strings.TrimSpace(schoolID)
	cleanAssigned := strings.TrimSpace(assignedTo)
	if cleanSchool == "" {
		return nil, nil
	}
	seen := make(map[string]struct{})
	recipients := make([]string, 0, 8)
	addID := func(id string) {
		trimmed := strings.TrimSpace(id)
		if trimmed == "" {
			return
		}
		if _, ok := seen[trimmed]; ok {
			return
		}
		seen[trimmed] = struct{}{}
		recipients = append(recipients, trimmed)
	}

	if cleanAssigned != "" {
		var verifiedID string
		err := s.readerDB().QueryRowContext(
			ctx,
			`SELECT u.id
			 FROM users u
			 JOIN counselor_schools cs ON cs.user_id = u.id
			 WHERE u.id = ? AND u.role = ? AND u.status = ? AND cs.school_id = ?`,
			cleanAssigned,
			RoleCounselor,
			UserStatusActive,
			cleanSchool,
		).Scan(&verifiedID)
		if err == nil {
			addID(verifiedID)
		} else if !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
	}

	if len(recipients) == 0 {
		rows, err := s.readerDB().QueryContext(
			ctx,
			`SELECT u.id
			 FROM users u
			 JOIN counselor_schools cs ON cs.user_id = u.id
			 WHERE u.role = ? AND u.status = ? AND cs.school_id = ?`,
			RoleCounselor,
			UserStatusActive,
			cleanSchool,
		)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var counselorID string
			if scanErr := rows.Scan(&counselorID); scanErr != nil {
				rows.Close()
				return nil, scanErr
			}
			addID(counselorID)
		}
		if rowsErr := rows.Err(); rowsErr != nil {
			rows.Close()
			return nil, rowsErr
		}
		rows.Close()
	}

	if includeSchoolStaff {
		rows, err := s.readerDB().QueryContext(
			ctx,
			`SELECT id FROM users WHERE role = ? AND status = ? AND school_id = ?`,
			RoleSchoolStaff,
			UserStatusActive,
			cleanSchool,
		)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var staffID string
			if scanErr := rows.Scan(&staffID); scanErr != nil {
				rows.Close()
				return nil, scanErr
			}
			addID(staffID)
		}
		if rowsErr := rows.Err(); rowsErr != nil {
			rows.Close()
			return nil, rowsErr
		}
		rows.Close()
	}

	return recipients, nil
}
