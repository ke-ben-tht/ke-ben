package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/crypto/bcrypt"
)

const (
	maxCachedUserPrefs      = 512
	maxCachedUserPrefsBytes = 512
	bcryptSlotWaitTimeout   = 3 * time.Second
)

var (
	userPrefsEvictMu sync.Mutex
	userPrefsCount   atomic.Int32
	userPrefsCache   sync.Map
)

var dummyLoginPasswordHash = sync.OnceValue(mustDummyLoginPasswordHash)

func mustDummyLoginPasswordHash() []byte {
	hash, err := bcrypt.GenerateFromPassword([]byte("keben-timing-dummy-password"), bcrypt.DefaultCost)
	if err != nil {
		panic(err)
	}
	return hash
}

func (s *Store) acquireBcryptSlot(ctx context.Context) error {
	if s == nil || s.bcryptSem == nil {
		return nil
	}
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	select {
	case s.bcryptSem <- struct{}{}:
		return nil
	default:
	}
	timer := time.NewTimer(bcryptSlotWaitTimeout)
	defer timer.Stop()
	if ctx == nil {
		select {
		case s.bcryptSem <- struct{}{}:
			return nil
		case <-timer.C:
			return ErrServerBusy
		}
	}
	select {
	case s.bcryptSem <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return ErrServerBusy
	}
}

func (s *Store) releaseBcryptSlot() {
	if s == nil || s.bcryptSem == nil {
		return
	}
	<-s.bcryptSem
}

func (s *Store) comparePasswordHash(ctx context.Context, hashedPassword, password []byte) error {
	if err := s.acquireBcryptSlot(ctx); err != nil {
		return err
	}
	defer s.releaseBcryptSlot()
	return bcrypt.CompareHashAndPassword(hashedPassword, password)
}

func (s *Store) generatePasswordHash(ctx context.Context, password []byte) ([]byte, error) {
	if err := s.acquireBcryptSlot(ctx); err != nil {
		return nil, err
	}
	defer s.releaseBcryptSlot()
	return bcrypt.GenerateFromPassword(password, bcrypt.DefaultCost)
}

func (s *Store) LoginContext(ctx context.Context, username, password string) (User, string, error) {
	username = NormalizeUsername(username)
	if len(username) < 3 || len(username) > 32 || len(password) < minPasswordBytes || len(password) > maxPasswordBytes {
		return User{}, "", ErrInvalidCredentials
	}

	var user User
	var passHash string
	var schoolID sql.NullString
	var schoolName sql.NullString
	var anonCode sql.NullString
	var friendCode sql.NullString
	var prefsJSON string

	err := s.stmts.loginUser.QueryRowContext(
		ctx,
		username,
	).Scan(
		&user.ID,
		&user.Username,
		&user.Name,
		&passHash,
		&user.Role,
		&schoolID,
		&schoolName,
		&anonCode,
		&friendCode,
		&prefsJSON,
		&user.HasPasscode,
		&user.Status,
		&user.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		if cmpErr := s.comparePasswordHash(ctx, dummyLoginPasswordHash(), []byte(password)); errors.Is(cmpErr, context.Canceled) || errors.Is(cmpErr, context.DeadlineExceeded) || errors.Is(cmpErr, ErrServerBusy) {
			return User{}, "", cmpErr
		}
		return User{}, "", ErrInvalidCredentials
	}
	if err != nil {
		return User{}, "", err
	}

	if err := hydrateUserFields(&user, schoolID, schoolName, anonCode, friendCode, prefsJSON); err != nil {
		return User{}, "", err
	}

	if cmpErr := s.comparePasswordHash(ctx, []byte(passHash), []byte(password)); cmpErr != nil {
		if errors.Is(cmpErr, context.Canceled) || errors.Is(cmpErr, context.DeadlineExceeded) || errors.Is(cmpErr, ErrServerBusy) {
			return User{}, "", cmpErr
		}
		return User{}, "", ErrInvalidCredentials
	}
	if user.Status == UserStatusDisabled {
		return User{}, "", ErrAccountDisabled
	}

	token, err := randomHex(32)
	if err != nil {
		return User{}, "", err
	}
	tokenHash := HashToken(token)

	var prunedSessions bool
	var prunedAtNano int64
	var deletedPushByUser map[string]int64
	inFlightMask := cacheDomain(0)
	lastPrune := s.lastSessionPrune.Load()
	if lastPrune == 0 || time.Now().UTC().UnixNano()-lastPrune >= int64(sessionPruneInterval)-int64(time.Minute) {
		inFlightMask = domPush
	}
	if err := s.withWriteConnDomains(ctx, inFlightMask, 0, func(ctx context.Context, _ *sql.Conn) error {
		prunedSessions = false
		prunedAtNano = 0
		deletedPushByUser = nil
		var currentPassHash string
		var currentStatus string
		if err := s.stmts.loginUserVerifyTx.QueryRowContext(ctx, user.ID).Scan(&currentPassHash, &currentStatus); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrInvalidCredentials
			}
			return err
		}
		if currentPassHash != passHash {
			return ErrInvalidCredentials
		}
		if currentStatus == UserStatusDisabled {
			return ErrAccountDisabled
		}
		now := time.Now().UTC()
		if err := s.insertSessionHashConn(ctx, tokenHash, user.ID, now); err != nil {
			return err
		}
		if inFlightMask&domPush != 0 {
			pruned, prunedPush, err := s.pruneExpiredSessionsAndPushConn(ctx, now)
			if err != nil {
				return err
			}
			if pruned {
				prunedSessions = true
				prunedAtNano = now.UnixNano()
				deletedPushByUser = prunedPush
			}
		}
		return nil
	}, func() {
		if prunedSessions {
			s.lastSessionPrune.Store(prunedAtNano)
		}
		for prunedUserID, deletedCount := range deletedPushByUser {
			s.decUserPushSubCount(prunedUserID, deletedCount)
		}
	}); err != nil {
		return User{}, "", err
	}

	return user, token, nil
}

func hashTokenDigest(trimmed string) [sha256.Size]byte {
	if len(trimmed) <= 128 {
		var stackToken [128]byte
		copiedLen := copy(stackToken[:], trimmed)
		return sha256.Sum256(stackToken[:copiedLen])
	}
	return sha256.Sum256([]byte(trimmed))
}

func (s *Store) AuthenticateTokenCachedOnly(token string) (User, bool) {
	trimmed := strings.TrimSpace(token)
	if trimmed == "" {
		return User{}, false
	}
	return s.AuthenticateTokenDigestCachedOnly(hashTokenDigest(trimmed))
}

func (s *Store) AuthenticateTokenDigestCachedOnly(tokenDigest [sha256.Size]byte) (User, bool) {
	snapExt, cacheable := s.syncExternalStamp(domAuth)
	if !cacheable {
		return User{}, false
	}
	snapAuth := s.authGen.Load()
	cached, ok := s.readCache.getAuth(tokenDigest, snapExt, snapAuth)
	if !ok {
		return User{}, false
	}
	expNS := cached.expiresAtNano
	if expNS == 0 {
		expNS = cached.expiresAt.UnixNano()
	}
	if time.Now().UnixNano() >= expNS {
		return User{}, false
	}
	if cached.user.Status != UserStatusActive {
		return User{}, false
	}
	return cached.user, true
}

func (s *Store) AuthenticateToken(ctx context.Context, token string) (User, error) {
	trimmed := strings.TrimSpace(token)
	if trimmed == "" {
		return User{}, ErrInvalidCredentials
	}
	return s.AuthenticateTokenDigest(ctx, hashTokenDigest(trimmed))
}

func (s *Store) AuthenticateTokenDigest(ctx context.Context, tokenDigest [sha256.Size]byte) (User, error) {
	snapExt, cacheable := s.syncExternalStamp(domAuth)
	snapAuth := s.authGen.Load()
	if cacheable {
		if cached, ok := s.readCache.getAuth(tokenDigest, snapExt, snapAuth); ok {
			expNS := cached.expiresAtNano
			if expNS == 0 {
				expNS = cached.expiresAt.UnixNano()
			}
			if time.Now().UnixNano() >= expNS {
				return User{}, ErrInvalidCredentials
			}
			if cached.user.Status == UserStatusDisabled {
				return User{}, ErrAccountDisabled
			}
			return cached.user, nil
		}
	}
	var snapAuthMut uint64
	if cacheable {
		snapAuthMut = s.authMutationSeq.Load()
	}

	var encoded [sha256.Size * 2]byte
	hex.Encode(encoded[:], tokenDigest[:])

	var user User
	var schoolID sql.NullString
	var schoolName sql.NullString
	var anonCode sql.NullString
	var friendCode sql.NullString
	var prefsJSON string
	var expiresAtRaw string
	var revokedAt sql.NullString

	err := s.stmts.authToken.QueryRowContext(
		ctx,
		string(encoded[:]),
	).Scan(
		&user.ID,
		&user.Username,
		&user.Name,
		&user.Role,
		&schoolID,
		&schoolName,
		&anonCode,
		&friendCode,
		&prefsJSON,
		&user.HasPasscode,
		&user.Status,
		&user.CreatedAt,
		&expiresAtRaw,
		&revokedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrInvalidCredentials
	}
	if err != nil {
		return User{}, err
	}

	if err := hydrateUserFields(&user, schoolID, schoolName, anonCode, friendCode, prefsJSON); err != nil {
		return User{}, err
	}

	if revokedAt.Valid && strings.TrimSpace(revokedAt.String) != "" {
		return User{}, ErrInvalidCredentials
	}

	now := time.Now().UTC()
	expiresAt, err := ParseTime(expiresAtRaw)
	if err != nil || !now.Before(expiresAt) {
		return User{}, ErrInvalidCredentials
	}

	if user.Status == UserStatusDisabled {
		return User{}, ErrAccountDisabled
	}

	if cacheable {
		s.readCache.putAuth(tokenDigest, cachedAuthEntry{
			extGen:    snapExt,
			authGen:   snapAuth,
			user:      user,
			expiresAt: expiresAt,
		}, now, func() bool {
			return s.canCommitAuthCacheWrite(snapExt, snapAuth, snapAuthMut)
		})
	}

	return user, nil
}

func parseCachedUserPreferences(raw string) (UserPreferences, error) {
	if raw == "" || raw == "{}" {
		return UserPreferences{}, nil
	}
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "{}" {
		return UserPreferences{}, nil
	}

	if rawCached, ok := userPrefsCache.Load(trimmed); ok {
		return *rawCached.(*UserPreferences), nil
	}

	var prefs UserPreferences
	if err := json.Unmarshal([]byte(trimmed), &prefs); err != nil {
		return UserPreferences{}, err
	}
	if len(trimmed) <= maxCachedUserPrefsBytes {
		stored := prefs
		userPrefsEvictMu.Lock()
		if _, exists := userPrefsCache.Load(trimmed); !exists && userPrefsCount.Load() >= maxCachedUserPrefs {
			toEvict := max(1, maxCachedUserPrefs/4)
			userPrefsCache.Range(func(k, _ any) bool {
				if _, loaded := userPrefsCache.LoadAndDelete(k); loaded {
					userPrefsCount.Add(-1)
					toEvict--
				}
				return toEvict > 0
			})
		}
		if _, loaded := userPrefsCache.LoadOrStore(trimmed, &stored); !loaded {
			userPrefsCount.Add(1)
		}
		userPrefsEvictMu.Unlock()
	}
	return prefs, nil
}

func hydrateUserFields(user *User, schoolID, schoolName, anonCode, friendCode sql.NullString, prefsJSON string) error {
	if schoolID.Valid {
		user.SchoolID = schoolID.String
	}
	if schoolName.Valid {
		user.SchoolName = schoolName.String
	}
	if anonCode.Valid {
		user.AnonCode = anonCode.String
	}
	if friendCode.Valid {
		user.FriendCode = friendCode.String
	}
	prefs, err := parseCachedUserPreferences(prefsJSON)
	if err != nil {
		return fmt.Errorf("decode prefs_json for user %s: %w", user.ID, err)
	}
	user.Prefs = prefs
	return nil
}
