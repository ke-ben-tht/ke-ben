package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

var (
	staticAuditSessionsRevoked    = json.RawMessage(`{"sessions_revoked":true}`)
	staticAuditUserStatusActive   = json.RawMessage(`{"status":"active"}`)
	staticAuditUserStatusDisabled = json.RawMessage(`{"status":"disabled"}`)
)

func mapUsernameUniqueError(err error) error {
	if err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed: users.username") {
		return fmt.Errorf("%w: username already exists", ErrConflict)
	}
	return err
}

const (
	defaultSLAOrangeMins     = 240
	defaultSLAYellowMins     = 1440
	maxSLAMins               = 43200
	defaultInviteMaxUses     = 100
	maxInviteUses            = 100000
	defaultInviteTTL         = 90 * 24 * time.Hour
	maxInviteExpiryDays      = 3650
	inviteCodeLength         = 8
	maxInviteCodeRunes       = 64
	maxPrefLabelRunes        = 40
	maxDisplayNameRunes      = 120
	maxSchoolNameRunes       = 120
	maxAdminUserListRows     = 200
	maxSchoolListRows        = 500
	maxInviteListRows        = 500
	minPasswordBytes         = 6
	minPasswordRunes         = 6
	maxPasswordBytes         = 72
	passcodeLockoutThreshold = 5
)

type RegisterStudentInput struct {
	InviteCode string `json:"invite_code"`
	Username   string `json:"username"`
	Password   string `json:"password"`
	Name       string `json:"name"`
}

type CreateManagedUserInput struct {
	Username  string   `json:"username"`
	Name      string   `json:"name"`
	Password  string   `json:"password"`
	Role      string   `json:"role"`
	SchoolID  string   `json:"school_id,omitempty"`
	SchoolIDs []string `json:"school_ids,omitempty"`
}

type CreateSchoolInput struct {
	Name          string `json:"name"`
	Level         string `json:"level"`
	SLAOrangeMins int    `json:"sla_orange_mins,omitempty"`
	SLAYellowMins int    `json:"sla_yellow_mins,omitempty"`
	InviteCode    string `json:"invite_code,omitempty"`
	MaxUses       int    `json:"max_uses,omitempty"`
	ExpiresDays   int    `json:"expires_days,omitempty"`
}

type CreateSchoolResult struct {
	School     School     `json:"school"`
	InviteCode InviteCode `json:"invite_code"`
}

type UpdateSchoolInput struct {
	Name          *string `json:"name,omitempty"`
	Level         *string `json:"level,omitempty"`
	SLAOrangeMins *int    `json:"sla_orange_mins,omitempty"`
	SLAYellowMins *int    `json:"sla_yellow_mins,omitempty"`
}

type CreateInviteCodeInput struct {
	Code        string `json:"code,omitempty"`
	MaxUses     int    `json:"max_uses,omitempty"`
	ExpiresDays int    `json:"expires_days,omitempty"`
}

type UpdateManagedUserStatusInput struct {
	Status string `json:"status"`
}

type ResetManagedUserPasswordInput struct {
	Password string `json:"password"`
}

type SetCounselorSchoolsInput struct {
	SchoolIDs []string `json:"school_ids"`
}

func (s *Store) Logout(ctx context.Context, rawToken string) error {
	trimmed := strings.TrimSpace(rawToken)
	if trimmed == "" {
		return nil
	}

	tokenDigest, tokenHash := hashTokenDigestAndHex(trimmed)

	var revokedUserID string
	var deletedPushSubs int64
	return s.withWriteConnDomains(ctx, cacheDomainAuth|cacheDomainPush, 0, func(ctx context.Context, _ *sql.Conn) error {
		revokedUserID = ""
		deletedPushSubs = 0
		now := FormatTime(time.Now())
		err := s.stmts.revokeSession.QueryRowContext(
			ctx,
			now,
			tokenHash,
		).Scan(&revokedUserID)
		if errors.Is(err, sql.ErrNoRows) {
			return errNoOpTx
		}
		if err != nil {
			return err
		}
		delRes, delErr := s.stmts.deleteWebPushSubsBySessionTx.ExecContext(
			ctx,
			revokedUserID,
			tokenHash,
		)
		if delErr != nil {
			return delErr
		}
		deletedCount, affErr := delRes.RowsAffected()
		if affErr != nil {
			return affErr
		}
		deletedPushSubs = deletedCount
		return nil
	}, func() {
		s.authMutationSeq.Add(1)
		s.readCache.evictAuthToken(tokenDigest)
		if deletedPushSubs > 0 && revokedUserID != "" {
			s.decrementUserPushSubCount(revokedUserID, deletedPushSubs)
		}
	})
}

func (s *Store) RegisterStudent(ctx context.Context, in RegisterStudentInput) (User, string, error) {
	inviteCode := strings.TrimSpace(in.InviteCode)
	if inviteCode == "" {
		return User{}, "", fmt.Errorf("%w: invite_code is required", ErrValidation)
	}

	username, err := validateUsername(in.Username)
	if err != nil {
		return User{}, "", err
	}
	if err := validatePassword(in.Password); err != nil {
		return User{}, "", err
	}
	name := strings.TrimSpace(in.Name)
	if utf8.RuneCountInString(name) > maxDisplayNameRunes {
		return User{}, "", fmt.Errorf("%w: name must be at most %d characters", ErrValidation, maxDisplayNameRunes)
	}
	if hasForbiddenDisplayRune(name) {
		return User{}, "", fmt.Errorf("%w: name contains invalid characters", ErrValidation)
	}

	if _, _, _, err := s.lookupValidInviteCodeRead(ctx, inviteCode, time.Now().UTC()); err != nil {
		return User{}, "", err
	}
	if err := s.ensureUsernameAvailableRead(ctx, username); err != nil {
		return User{}, "", err
	}

	passHash, err := s.generatePasswordHash(ctx, []byte(in.Password))
	if err != nil {
		return User{}, "", err
	}

	userID, err := NewID("usr")
	if err != nil {
		return User{}, "", err
	}
	rawToken, err := randomHex(32)
	if err != nil {
		return User{}, "", err
	}
	tokenDigest, tokenHash := hashTokenDigestAndHex(rawToken)
	var createdUser User
	var sessionCreatedAt time.Time

	err = s.withWriteConnPostCommit(ctx, cacheDomainAdminUsers|cacheDomainInvites, func(ctx context.Context, _ *sql.Conn) error {
		now := time.Now().UTC()
		sessionCreatedAt = now
		matchedCode, schoolID, schoolName, err := s.lookupValidInviteCodeConn(ctx, inviteCode, now)
		if err != nil {
			return err
		}

		execResult, err := s.stmts.incrementInviteCodeUsedTx.ExecContext(ctx, matchedCode)
		if err != nil {
			return err
		}
		affected, err := execResult.RowsAffected()
		if err != nil {
			return err
		}
		if affected != 1 {
			return ErrInvalidInviteCode
		}

		if err := s.ensureUsernameAvailableConn(ctx, username); err != nil {
			return err
		}

		anonCode, err := s.allocateUniqueAnonCodeConn(ctx)
		if err != nil {
			return err
		}
		friendCode, err := s.allocateUniqueFriendCodeConn(ctx, anonCode)
		if err != nil {
			return err
		}

		createdAt := FormatTime(now)
		_, err = s.stmts.insertStudentUserTx.ExecContext(
			ctx,
			userID,
			username,
			name,
			string(passHash),
			RoleStudent,
			schoolID,
			anonCode,
			friendCode,
			UserStatusActive,
			createdAt,
		)
		if err != nil {
			return mapUsernameUniqueError(err)
		}

		if err := s.insertSessionHashConn(ctx, tokenHash, userID, now); err != nil {
			return err
		}

		var regDetailBuf [128]byte
		regDetail := append(regDetailBuf[:0], `{"school_id":`...)
		regDetail = appendJSONString(regDetail, schoolID)
		regDetail = append(regDetail, '}')
		if err := s.insertAuditLogConnRawAt(
			ctx,
			userID,
			RoleStudent,
			"student_registered",
			"user",
			userID,
			string(regDetail),
			createdAt,
		); err != nil {
			return err
		}

		createdUser = User{
			ID:         userID,
			Username:   username,
			Name:       name,
			Role:       RoleStudent,
			SchoolID:   schoolID,
			SchoolName: schoolName,
			AnonCode:   anonCode,
			FriendCode: friendCode,
			Prefs:      UserPreferences{},
			Status:     UserStatusActive,
			CreatedAt:  createdAt,
		}
		return nil
	}, func() {
		if s.readCache != nil {
			s.readCache.putAuth(tokenDigest, cachedAuthEntry{
				extGen:    s.externalGen.Load(),
				authGen:   s.authGen.Load(),
				user:      createdUser,
				expiresAt: sessionCreatedAt.Add(sessionTTL),
			}, sessionCreatedAt, nil)
		}
	})
	if err != nil {
		return User{}, "", err
	}

	return createdUser, rawToken, nil
}

type UserPreferencesPatch struct {
	AvatarID              *string `json:"avatar_id"`
	QuickReportLabel      *string `json:"quick_report_label"`
	AINickname            *string `json:"ai_nickname"`
	SilentVibrate         *bool   `json:"silent_vibrate"`
	NotificationSoundOff  *bool   `json:"notification_sound_off"`
	DiscreetNotifications *bool   `json:"discreet_notifications"`
}

func (s *Store) UpdatePreferences(ctx context.Context, userID string, prefs UserPreferences) (User, error) {
	return s.PatchPreferences(ctx, userID, UserPreferencesPatch{
		QuickReportLabel:      &prefs.QuickReportLabel,
		AINickname:            &prefs.AINickname,
		SilentVibrate:         &prefs.SilentVibrate,
		NotificationSoundOff:  &prefs.NotificationSoundOff,
		DiscreetNotifications: &prefs.DiscreetNotifications,
	})
}

func (s *Store) PatchPreferences(ctx context.Context, userID string, patch UserPreferencesPatch) (User, error) {
	trimmedUserID := strings.TrimSpace(userID)
	if trimmedUserID == "" {
		return User{}, ErrNotFound
	}

	if patch.AvatarID == nil && patch.QuickReportLabel == nil && patch.AINickname == nil && patch.SilentVibrate == nil &&
		patch.NotificationSoundOff == nil && patch.DiscreetNotifications == nil {
		user, err := s.scanUserRow(s.stmts.userByID.QueryRowContext(ctx, trimmedUserID))
		if err != nil {
			return User{}, err
		}
		if user.Status == UserStatusDisabled {
			return User{}, ErrAccountDisabled
		}
		return user, nil
	}

	if patch.QuickReportLabel != nil {
		trimmedLabel := strings.TrimSpace(*patch.QuickReportLabel)
		if utf8.RuneCountInString(trimmedLabel) > maxPrefLabelRunes {
			return User{}, fmt.Errorf("%w: quick_report_label must be at most 40 characters", ErrValidation)
		}
		if hasForbiddenDisplayRune(trimmedLabel) {
			return User{}, fmt.Errorf("%w: quick_report_label contains invalid characters", ErrValidation)
		}
	}
	if patch.AINickname != nil {
		trimmedNickname := strings.TrimSpace(*patch.AINickname)
		if utf8.RuneCountInString(trimmedNickname) > maxPrefLabelRunes {
			return User{}, fmt.Errorf("%w: ai_nickname must be at most 40 characters", ErrValidation)
		}
		if hasForbiddenDisplayRune(trimmedNickname) {
			return User{}, fmt.Errorf("%w: ai_nickname contains invalid characters", ErrValidation)
		}
	}
	if patch.AvatarID != nil {
		switch *patch.AvatarID {
		case "", "cat", "fox", "panda", "sprout", "moon", "rainbow":
		default:
			return User{}, fmt.Errorf("%w: avatar_id must be a preset", ErrValidation)
		}
	}

	var updated User
	err := s.withWriteConnDomains(ctx, cacheDomainAuth, 0, func(ctx context.Context, _ *sql.Conn) error {
		user, err := s.scanUserRow(s.stmts.userByIDTx.QueryRowContext(ctx, trimmedUserID))
		if err != nil {
			return err
		}
		if user.Status == UserStatusDisabled {
			return ErrAccountDisabled
		}

		merged := user.Prefs
		if patch.AvatarID != nil {
			merged.AvatarID = *patch.AvatarID
		}
		if patch.QuickReportLabel != nil {
			merged.QuickReportLabel = strings.TrimSpace(*patch.QuickReportLabel)
		}
		if patch.AINickname != nil {
			merged.AINickname = strings.TrimSpace(*patch.AINickname)
		}
		if patch.SilentVibrate != nil {
			merged.SilentVibrate = *patch.SilentVibrate
		}
		if patch.NotificationSoundOff != nil {
			merged.NotificationSoundOff = *patch.NotificationSoundOff
		}
		if patch.DiscreetNotifications != nil {
			merged.DiscreetNotifications = *patch.DiscreetNotifications
		}

		prefsBytes, err := json.Marshal(merged)
		if err != nil {
			return err
		}
		if _, execErr := s.stmts.updateUserPrefsTx.ExecContext(ctx, string(prefsBytes), user.ID); execErr != nil {
			return execErr
		}

		if err := s.insertAuditLogConnRaw(
			ctx,
			user.ID,
			user.Role,
			"preferences_updated",
			"user",
			user.ID,
			string(prefsBytes),
		); err != nil {
			return err
		}

		user.Prefs = merged
		updated = user
		return nil
	}, func() {
		s.authMutationSeq.Add(1)
		s.readCache.evictAuthUser(trimmedUserID)
	})
	if err != nil {
		return User{}, err
	}

	return updated, nil
}

type SetPasscodeInput struct {
	CurrentPasscode string `json:"current_passcode,omitempty"`
	NewPasscode     string `json:"new_passcode"`
}

type VerifyPasscodeInput struct {
	Passcode string `json:"passcode"`
}

func validatePasscode(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if len(trimmed) != 4 {
		return "", fmt.Errorf("%w: passcode must be 4 digits", ErrValidation)
	}
	for i := 0; i < len(trimmed); i++ {
		if trimmed[i] < '0' || trimmed[i] > '9' {
			return "", fmt.Errorf("%w: passcode must be 4 digits", ErrValidation)
		}
	}
	return trimmed, nil
}

func passcodeLockoutDuration(failedAttempts int) time.Duration {
	switch {
	case failedAttempts < passcodeLockoutThreshold:
		return 0
	case failedAttempts == passcodeLockoutThreshold:
		return time.Minute
	case failedAttempts == passcodeLockoutThreshold+1:
		return 5 * time.Minute
	case failedAttempts == passcodeLockoutThreshold+2:
		return 15 * time.Minute
	default:
		return time.Hour
	}
}

func passcodeLockedRemainingSeconds(lockedUntilRaw string, now time.Time) int {
	trimmed := strings.TrimSpace(lockedUntilRaw)
	if trimmed == "" {
		return 0
	}
	lockedUntil, err := ParseTime(trimmed)
	if err != nil || !now.Before(lockedUntil) {
		return 0
	}
	return max(1, int(math.Ceil(lockedUntil.Sub(now).Seconds())))
}

func (s *Store) lockUserPasscode(ctx context.Context, userID string) (func(), error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
	stripe := s.passcodeLocks[stringShardIndex(userID, uint32(len(s.passcodeLocks)-1))]
	if stripe == nil {
		return func() {}, nil
	}
	select {
	case stripe <- struct{}{}:
		return func() { <-stripe }, nil
	default:
	}
	if ctx == nil {
		stripe <- struct{}{}
		return func() { <-stripe }, nil
	}
	select {
	case stripe <- struct{}{}:
		return func() { <-stripe }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (s *Store) recordPasscodeFailure(ctx context.Context, userID string) (int, error) {
	var retryAfterSeconds int
	err := s.withWriteConnDomains(ctx, cacheDomainPasscode, 0, func(ctx context.Context, _ *sql.Conn) error {
		var existingHash string
		var role string
		var status string
		var failedAttempts int
		var lockedUntilRaw string
		scanErr := s.stmts.passcodeFailureSelectTx.QueryRowContext(ctx, userID).Scan(&existingHash, &role, &status, &failedAttempts, &lockedUntilRaw)
		if scanErr != nil {
			if errors.Is(scanErr, sql.ErrNoRows) {
				return ErrNotFound
			}
			return scanErr
		}
		if status == UserStatusDisabled {
			return ErrAccountDisabled
		}
		if existingHash == "" {
			return ErrNotFound
		}
		now := time.Now().UTC()
		if remainingSecs := passcodeLockedRemainingSeconds(lockedUntilRaw, now); remainingSecs > 0 {
			retryAfterSeconds = remainingSecs
			return errNoOpTx
		}
		nextAttempts := failedAttempts + 1
		lockDur := passcodeLockoutDuration(nextAttempts)
		nextLockedUntil := ""
		if lockDur > 0 {
			nextLockedUntil = FormatTime(now.Add(lockDur))
			retryAfterSeconds = max(1, int(math.Ceil(lockDur.Seconds())))
		}
		if _, execErr := s.stmts.passcodeUpdateFailureTx.ExecContext(ctx, nextAttempts, nextLockedUntil, userID); execErr != nil {
			return execErr
		}
		if lockDur > 0 {
			var lockDetailBuf [128]byte
			lockDetail := append(lockDetailBuf[:0], `{"failed_attempts":`...)
			lockDetail = strconv.AppendInt(lockDetail, int64(nextAttempts), 10)
			lockDetail = append(lockDetail, `,"locked_until":`...)
			lockDetail = appendJSONString(lockDetail, nextLockedUntil)
			lockDetail = append(lockDetail, '}')
			return s.insertAuditLogConnRawAt(
				ctx,
				userID,
				role,
				"passcode_locked",
				"user",
				userID,
				string(lockDetail),
				FormatTime(now),
			)
		}
		return nil
	}, func() {
		s.passcodeGen.Add(1)
	})
	return retryAfterSeconds, err
}

func (s *Store) SetPasscode(ctx context.Context, userID string, in SetPasscodeInput) (User, error) {
	trimmedUserID := strings.TrimSpace(userID)
	if trimmedUserID == "" {
		return User{}, ErrNotFound
	}
	newPasscode, err := validatePasscode(in.NewPasscode)
	if err != nil {
		return User{}, err
	}
	unlockPasscode, err := s.lockUserPasscode(ctx, trimmedUserID)
	if err != nil {
		return User{}, err
	}
	defer unlockPasscode()

	var existingHash string
	var failedAttempts int
	var lockedUntilRaw string
	var status string
	if err := s.stmts.passcodeCheckRead.QueryRowContext(ctx, trimmedUserID).Scan(
		&existingHash,
		&failedAttempts,
		&lockedUntilRaw,
		&status,
	); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return User{}, ErrNotFound
		}
		return User{}, err
	}
	if status == UserStatusDisabled {
		return User{}, ErrAccountDisabled
	}

	if existingHash != "" {
		if remainingSecs := passcodeLockedRemainingSeconds(lockedUntilRaw, time.Now().UTC()); remainingSecs > 0 {
			return User{}, PasscodeLockedError{RetryAfterSeconds: remainingSecs}
		}
		current := strings.TrimSpace(in.CurrentPasscode)
		if current == "" {
			retryAfterSecs, recErr := s.recordPasscodeFailure(ctx, trimmedUserID)
			if recErr != nil {
				return User{}, recErr
			}
			if retryAfterSecs > 0 {
				return User{}, PasscodeLockedError{RetryAfterSeconds: retryAfterSecs}
			}
			return User{}, fmt.Errorf("%w: invalid current passcode", ErrValidation)
		}
		if cmpErr := s.comparePasswordHash(ctx, []byte(existingHash), []byte(current)); cmpErr != nil {
			if errors.Is(cmpErr, context.Canceled) || errors.Is(cmpErr, context.DeadlineExceeded) || errors.Is(cmpErr, ErrServerBusy) {
				return User{}, cmpErr
			}
			retryAfterSecs, recErr := s.recordPasscodeFailure(ctx, trimmedUserID)
			if recErr != nil {
				return User{}, recErr
			}
			if retryAfterSecs > 0 {
				return User{}, PasscodeLockedError{RetryAfterSeconds: retryAfterSecs}
			}
			return User{}, fmt.Errorf("%w: invalid current passcode", ErrValidation)
		}
	}

	newHash, err := s.generatePasswordHash(ctx, []byte(newPasscode))
	if err != nil {
		return User{}, err
	}

	var updated User
	err = s.withWriteConnDomains(ctx, cacheDomainAuth|cacheDomainPasscode, 0, func(ctx context.Context, _ *sql.Conn) error {
		var user User
		var schoolID sql.NullString
		var schoolName sql.NullString
		var anonCode sql.NullString
		var friendCode sql.NullString
		var prefsJSON string
		var txHash string
		var txLockedUntil string
		scanErr := s.stmts.setPasscodeSelectTx.QueryRowContext(ctx, trimmedUserID).Scan(
			&user.ID,
			&user.Username,
			&user.Name,
			&user.Role,
			&schoolID,
			&schoolName,
			&anonCode,
			&friendCode,
			&prefsJSON,
			&txHash,
			&txLockedUntil,
			&user.Status,
			&user.CreatedAt,
		)
		if scanErr != nil {
			if errors.Is(scanErr, sql.ErrNoRows) {
				return ErrNotFound
			}
			return scanErr
		}
		if user.Status == UserStatusDisabled {
			return ErrAccountDisabled
		}
		if txHash != existingHash {
			return ErrConflict
		}
		if existingHash != "" {
			if remainingSecs := passcodeLockedRemainingSeconds(txLockedUntil, time.Now().UTC()); remainingSecs > 0 {
				return PasscodeLockedError{RetryAfterSeconds: remainingSecs}
			}
		}
		if err := s.hydrateUserFields(&user, schoolID, schoolName, anonCode, friendCode, prefsJSON); err != nil {
			return err
		}
		execResult, execErr := s.stmts.setPasscodeUpdateTx.ExecContext(ctx, string(newHash), user.ID, existingHash)
		if execErr != nil {
			return execErr
		}
		rowsAffected, err := execResult.RowsAffected()
		if err != nil {
			return err
		}
		if rowsAffected == 0 {
			return ErrConflict
		}
		if existingHash != "" {
			if _, execErr := s.stmts.deletePasskeysByUserTx.ExecContext(ctx, user.ID); execErr != nil {
				return execErr
			}
		}
		if err := s.insertAuditLogConnRaw(
			ctx,
			user.ID,
			user.Role,
			"passcode_updated",
			"user",
			user.ID,
			"{}",
		); err != nil {
			return err
		}
		user.HasPasscode = true
		updated = user
		return nil
	}, func() {
		s.passcodeGen.Add(1)
		s.authMutationSeq.Add(1)
		s.readCache.evictAuthUser(trimmedUserID)
	})
	if err != nil {
		return User{}, err
	}
	return updated, nil
}

func (s *Store) VerifyPasscode(ctx context.Context, userID, rawPasscode string) (bool, error) {
	trimmedUserID := strings.TrimSpace(userID)
	if trimmedUserID == "" {
		return false, ErrNotFound
	}
	unlockPasscode, err := s.lockUserPasscode(ctx, trimmedUserID)
	if err != nil {
		return false, err
	}
	defer unlockPasscode()

	snapExt, snapOK := s.syncExternalStamp(cacheDomainAuth | cacheDomainPasscode)
	snapAuth := s.authGen.Load()
	snapAuthMut := s.authMutationSeq.Load()
	snapPasscode := s.passcodeGen.Load()

	var existingHash string
	var failedAttempts int
	var lockedUntilRaw string
	var status string
	if err := s.stmts.passcodeCheckRead.QueryRowContext(ctx, trimmedUserID).Scan(
		&existingHash,
		&failedAttempts,
		&lockedUntilRaw,
		&status,
	); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, ErrNotFound
		}
		return false, err
	}
	if status == UserStatusDisabled {
		return false, ErrAccountDisabled
	}
	if existingHash == "" {
		return false, ErrNotFound
	}
	if remainingSecs := passcodeLockedRemainingSeconds(lockedUntilRaw, time.Now().UTC()); remainingSecs > 0 {
		return false, PasscodeLockedError{RetryAfterSeconds: remainingSecs}
	}
	candidate, err := validatePasscode(rawPasscode)
	if err != nil {
		retryAfterSecs, recErr := s.recordPasscodeFailure(ctx, trimmedUserID)
		if recErr != nil {
			return false, recErr
		}
		if retryAfterSecs > 0 {
			return false, PasscodeLockedError{RetryAfterSeconds: retryAfterSecs}
		}
		return false, nil
	}
	if cmpErr := s.comparePasswordHash(ctx, []byte(existingHash), []byte(candidate)); cmpErr != nil {
		if errors.Is(cmpErr, context.Canceled) || errors.Is(cmpErr, context.DeadlineExceeded) || errors.Is(cmpErr, ErrServerBusy) {
			return false, cmpErr
		}
		retryAfterSecs, recErr := s.recordPasscodeFailure(ctx, trimmedUserID)
		if recErr != nil {
			return false, recErr
		}
		if retryAfterSecs > 0 {
			return false, PasscodeLockedError{RetryAfterSeconds: retryAfterSecs}
		}
		return false, nil
	}

	needClear := failedAttempts > 0 || lockedUntilRaw != ""
	if !needClear {
		unchanged := snapOK &&
			(s.localWritingMask.Load()&uint32(cacheDomainAuth|cacheDomainPasscode)) == 0 &&
			s.passcodeGen.Load() == snapPasscode &&
			s.authGen.Load() == snapAuth &&
			s.authMutationSeq.Load() == snapAuthMut &&
			s.externalGen.Load() == snapExt &&
			s.stampMatchesKnown()
		if unchanged {
			return true, nil
		}

		var afterHash string
		var afterAttempts int
		var afterLockedUntil string
		var afterStatus string
		if err := s.stmts.passcodeCheckRead.QueryRowContext(ctx, trimmedUserID).Scan(
			&afterHash,
			&afterAttempts,
			&afterLockedUntil,
			&afterStatus,
		); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return false, ErrNotFound
			}
			return false, err
		}
		if afterStatus == UserStatusDisabled {
			return false, ErrAccountDisabled
		}
		if afterHash == "" {
			return false, ErrNotFound
		}
		if remainingSecs := passcodeLockedRemainingSeconds(afterLockedUntil, time.Now().UTC()); remainingSecs > 0 {
			return false, PasscodeLockedError{RetryAfterSeconds: remainingSecs}
		}
		if afterHash != existingHash {
			return false, nil
		}
		needClear = afterAttempts > 0 || afterLockedUntil != ""
	}

	if needClear {
		valid := false
		if err := s.withWriteConnDomains(ctx, cacheDomainPasscode, 0, func(ctx context.Context, _ *sql.Conn) error {
			var txHash string
			var txLockedUntil string
			var txStatus string
			scanErr := s.stmts.verifyPasscodeTx.QueryRowContext(ctx, trimmedUserID).Scan(&txHash, &txLockedUntil, &txStatus)
			if scanErr != nil {
				if errors.Is(scanErr, sql.ErrNoRows) {
					return ErrNotFound
				}
				return scanErr
			}
			if txStatus == UserStatusDisabled {
				return ErrAccountDisabled
			}
			if txHash == "" {
				return ErrNotFound
			}
			if remainingSecs := passcodeLockedRemainingSeconds(txLockedUntil, time.Now().UTC()); remainingSecs > 0 {
				return PasscodeLockedError{RetryAfterSeconds: remainingSecs}
			}
			if txHash != existingHash {
				valid = false
				return errNoOpTx
			}
			if _, execErr := s.stmts.clearPasscodeFailuresTx.ExecContext(ctx, trimmedUserID); execErr != nil {
				return execErr
			}
			valid = true
			return nil
		}, func() {
			s.passcodeGen.Add(1)
		}); err != nil {
			return false, err
		}
		return valid, nil
	}
	return true, nil
}

func (s *Store) CreateSchool(
	ctx context.Context,
	name, level string,
	slaOrangeMins, slaYellowMins int,
	inviteCode string,
	maxUses int,
	expiresAt time.Time,
) (School, InviteCode, error) {
	return s.createSchoolWithActor(ctx, "", name, level, slaOrangeMins, slaYellowMins, inviteCode, maxUses, expiresAt)
}

func (s *Store) CreateManagedSchool(ctx context.Context, actor User, in CreateSchoolInput) (CreateSchoolResult, error) {
	if actor.Role != RoleAdmin {
		return CreateSchoolResult{}, ErrForbidden
	}
	if strings.TrimSpace(actor.SchoolID) != "" {
		return CreateSchoolResult{}, fmt.Errorf("%w: school-scoped admin cannot create schools", ErrForbidden)
	}
	if in.ExpiresDays < 0 || in.ExpiresDays > maxInviteExpiryDays {
		return CreateSchoolResult{}, fmt.Errorf("%w: expires_days must be between 1 and %d", ErrValidation, maxInviteExpiryDays)
	}

	var expiresAt time.Time
	if in.ExpiresDays > 0 {
		expiresAt = time.Now().UTC().Add(time.Duration(in.ExpiresDays) * 24 * time.Hour)
	}

	school, invite, err := s.createSchoolWithActor(
		ctx,
		actor.ID,
		in.Name,
		in.Level,
		in.SLAOrangeMins,
		in.SLAYellowMins,
		in.InviteCode,
		in.MaxUses,
		expiresAt,
	)
	if err != nil {
		return CreateSchoolResult{}, err
	}
	return CreateSchoolResult{School: school, InviteCode: invite}, nil
}

func (s *Store) UpdateManagedSchool(ctx context.Context, actor User, schoolID string, in UpdateSchoolInput) (School, error) {
	if actor.Role != RoleAdmin {
		return School{}, ErrForbidden
	}
	if strings.TrimSpace(actor.SchoolID) != "" {
		return School{}, fmt.Errorf("%w: school-scoped admin cannot update schools", ErrForbidden)
	}
	schoolID = strings.TrimSpace(schoolID)
	if schoolID == "" {
		return School{}, ErrNotFound
	}
	if in.Name == nil && in.Level == nil && in.SLAOrangeMins == nil && in.SLAYellowMins == nil {
		return School{}, fmt.Errorf("%w: at least one field is required", ErrValidation)
	}

	var cleanName string
	if in.Name != nil {
		cleanName = strings.TrimSpace(*in.Name)
		if cleanName == "" {
			return School{}, fmt.Errorf("%w: school name is required", ErrValidation)
		}
		if utf8.RuneCountInString(cleanName) > maxSchoolNameRunes {
			return School{}, fmt.Errorf("%w: school name must be at most %d characters", ErrValidation, maxSchoolNameRunes)
		}
		if hasForbiddenDisplayRune(cleanName) {
			return School{}, fmt.Errorf("%w: school name contains invalid characters", ErrValidation)
		}
	}

	var cleanLevel string
	if in.Level != nil {
		cleanLevel = strings.ToLower(strings.TrimSpace(*in.Level))
		if cleanLevel != SchoolLevelTHCS && cleanLevel != SchoolLevelTHPT {
			return School{}, fmt.Errorf("%w: school level must be thcs or thpt", ErrValidation)
		}
	}

	if in.SLAOrangeMins != nil && (*in.SLAOrangeMins <= 0 || *in.SLAOrangeMins > maxSLAMins) {
		return School{}, fmt.Errorf("%w: sla_orange_mins must be between 1 and %d", ErrValidation, maxSLAMins)
	}
	if in.SLAYellowMins != nil && (*in.SLAYellowMins <= 0 || *in.SLAYellowMins > maxSLAMins) {
		return School{}, fmt.Errorf("%w: sla_yellow_mins must be between 1 and %d", ErrValidation, maxSLAMins)
	}
	if in.SLAOrangeMins != nil && in.SLAYellowMins != nil && *in.SLAOrangeMins > *in.SLAYellowMins {
		return School{}, fmt.Errorf("%w: sla_orange_mins must be less than or equal to sla_yellow_mins", ErrValidation)
	}

	var updated School
	err := s.withWriteTx(ctx, cacheDomainAuth|cacheDomainSchool, func(tx *sql.Tx) error {
		var school School
		err := tx.QueryRowContext(
			ctx,
			`SELECT id, name, level, sla_orange_mins, sla_yellow_mins, created_at
			 FROM schools
			 WHERE id = ?`,
			schoolID,
		).Scan(
			&school.ID,
			&school.Name,
			&school.Level,
			&school.SLAOrangeMins,
			&school.SLAYellowMins,
			&school.CreatedAt,
		)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%w: school %s not found", ErrNotFound, schoolID)
		}
		if err != nil {
			return err
		}

		if in.Name != nil {
			school.Name = cleanName
		}
		if in.Level != nil {
			school.Level = cleanLevel
		}
		if in.SLAOrangeMins != nil {
			school.SLAOrangeMins = *in.SLAOrangeMins
		}
		if in.SLAYellowMins != nil {
			school.SLAYellowMins = *in.SLAYellowMins
		}
		if school.SLAOrangeMins > school.SLAYellowMins {
			return fmt.Errorf("%w: sla_orange_mins must be less than or equal to sla_yellow_mins", ErrValidation)
		}

		if _, err := tx.ExecContext(
			ctx,
			`UPDATE schools
			 SET name = ?, level = ?, sla_orange_mins = ?, sla_yellow_mins = ?
			 WHERE id = ?`,
			school.Name,
			school.Level,
			school.SLAOrangeMins,
			school.SLAYellowMins,
			school.ID,
		); err != nil {
			return err
		}

		if err := s.insertAuditLogTx(
			ctx,
			tx,
			actor.ID,
			RoleAdmin,
			"school_updated",
			"school",
			school.ID,
			map[string]any{
				"name":            school.Name,
				"level":           school.Level,
				"sla_orange_mins": school.SLAOrangeMins,
				"sla_yellow_mins": school.SLAYellowMins,
			},
		); err != nil {
			return err
		}

		updated = school
		return nil
	})
	if err != nil {
		return School{}, err
	}
	return updated, nil
}

func (s *Store) createSchoolWithActor(
	ctx context.Context,
	actorID string,
	name, level string,
	slaOrangeMins, slaYellowMins int,
	inviteCode string,
	maxUses int,
	expiresAt time.Time,
) (School, InviteCode, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return School{}, InviteCode{}, fmt.Errorf("%w: school name is required", ErrValidation)
	}
	if utf8.RuneCountInString(name) > maxSchoolNameRunes {
		return School{}, InviteCode{}, fmt.Errorf("%w: school name must be at most %d characters", ErrValidation, maxSchoolNameRunes)
	}
	if hasForbiddenDisplayRune(name) {
		return School{}, InviteCode{}, fmt.Errorf("%w: school name contains invalid characters", ErrValidation)
	}

	level = strings.ToLower(strings.TrimSpace(level))
	if level != SchoolLevelTHCS && level != SchoolLevelTHPT {
		return School{}, InviteCode{}, fmt.Errorf("%w: school level must be thcs or thpt", ErrValidation)
	}

	if slaOrangeMins < 0 || slaYellowMins < 0 || maxUses < 0 {
		return School{}, InviteCode{}, fmt.Errorf("%w: numeric limits must be non-negative", ErrValidation)
	}
	if slaOrangeMins > maxSLAMins || slaYellowMins > maxSLAMins {
		return School{}, InviteCode{}, fmt.Errorf("%w: sla minutes must be at most %d", ErrValidation, maxSLAMins)
	}
	if maxUses > maxInviteUses {
		return School{}, InviteCode{}, fmt.Errorf("%w: max_uses must be at most %d", ErrValidation, maxInviteUses)
	}
	if slaOrangeMins == 0 {
		slaOrangeMins = defaultSLAOrangeMins
	}
	if slaYellowMins == 0 {
		slaYellowMins = defaultSLAYellowMins
	}
	if slaOrangeMins > slaYellowMins {
		return School{}, InviteCode{}, fmt.Errorf("%w: sla_orange_mins must be less than or equal to sla_yellow_mins", ErrValidation)
	}
	if maxUses == 0 {
		maxUses = defaultInviteMaxUses
	}

	now := time.Now().UTC()
	if expiresAt.IsZero() {
		expiresAt = now.Add(defaultInviteTTL)
	} else {
		expiresAt = expiresAt.UTC()
	}

	explicitInviteCode, err := validateOptionalInviteCode(inviteCode)
	if err != nil {
		return School{}, InviteCode{}, err
	}

	schoolID, err := NewID("sch")
	if err != nil {
		return School{}, InviteCode{}, err
	}

	createdAt := FormatTime(now)
	expiresAtStr := FormatTime(expiresAt)

	err = s.withWriteTx(ctx, cacheDomainSchool, func(tx *sql.Tx) error {
		allocatedCode, err := reserveInviteCodeTx(ctx, tx, explicitInviteCode)
		if err != nil {
			return err
		}
		inviteCode = allocatedCode

		if _, err := tx.ExecContext(
			ctx,
			`INSERT INTO schools (id, name, level, sla_orange_mins, sla_yellow_mins, created_at)
			 VALUES (?, ?, ?, ?, ?, ?)`,
			schoolID,
			name,
			level,
			slaOrangeMins,
			slaYellowMins,
			createdAt,
		); err != nil {
			return err
		}

		if _, err := tx.ExecContext(
			ctx,
			`INSERT INTO school_invite_codes (code, school_id, max_uses, used_count, expires_at, created_at)
			 VALUES (?, ?, ?, 0, ?, ?)`,
			inviteCode,
			schoolID,
			maxUses,
			expiresAtStr,
			createdAt,
		); err != nil {
			return err
		}

		return s.insertAuditLogTx(
			ctx,
			tx,
			strings.TrimSpace(actorID),
			RoleAdmin,
			"school_created",
			"school",
			schoolID,
			map[string]any{
				"name":        name,
				"level":       level,
				"invite_code": inviteCode,
			},
		)
	})
	if err != nil {
		return School{}, InviteCode{}, err
	}

	school := School{
		ID:            schoolID,
		Name:          name,
		Level:         level,
		SLAOrangeMins: slaOrangeMins,
		SLAYellowMins: slaYellowMins,
		CreatedAt:     createdAt,
	}
	invite := InviteCode{
		Code:      inviteCode,
		SchoolID:  schoolID,
		MaxUses:   maxUses,
		UsedCount: 0,
		ExpiresAt: expiresAtStr,
		CreatedAt: createdAt,
	}
	return school, invite, nil
}

func (s *Store) CreateInviteCode(
	ctx context.Context,
	schoolID, code string,
	maxUses int,
	expiresAt time.Time,
) (InviteCode, error) {
	return s.createInviteCodeWithActor(ctx, "", schoolID, code, maxUses, expiresAt)
}

func (s *Store) ListSchoolInviteCodesView(ctx context.Context, actor User, schoolIDFilter string) ([]InviteCode, error) {
	return s.listSchoolInviteCodes(ctx, actor, schoolIDFilter, true)
}

func (s *Store) ListSchoolInviteCodes(ctx context.Context, actor User, schoolIDFilter string) ([]InviteCode, error) {
	return s.listSchoolInviteCodes(ctx, actor, schoolIDFilter, false)
}

func (s *Store) listSchoolInviteCodes(ctx context.Context, actor User, schoolIDFilter string, readOnlyView bool) ([]InviteCode, error) {
	if actor.Role != RoleAdmin {
		return nil, ErrForbidden
	}

	cleanFilter := strings.TrimSpace(schoolIDFilter)
	actorSchool := strings.TrimSpace(actor.SchoolID)
	if actorSchool != "" {
		if cleanFilter != "" && cleanFilter != actorSchool {
			return nil, fmt.Errorf("%w: cannot access invite codes outside your school", ErrForbidden)
		}
		cleanFilter = actorSchool
	}

	var extGen, snapInvitesGen, snapSchoolGen uint64
	var cacheAllowed bool
	if s.readCache != nil {
		extGen, snapInvitesGen, snapSchoolGen, cacheAllowed = s.AdminInvitesCacheToken()
		if cacheAllowed {
			if readOnlyView {
				if cached, ok := s.readCache.adminInvitesCache.getView(cleanFilter, extGen, snapInvitesGen, snapSchoolGen, 0); ok {
					return cached, nil
				}
			} else if cached, ok := s.readCache.adminInvitesCache.get(cleanFilter, extGen, snapInvitesGen, snapSchoolGen, 0); ok {
				return cached, nil
			}
		}
	}

	var rows *sql.Rows
	var err error
	if cleanFilter != "" {
		rows, err = s.stmts.listSchoolInviteCodesBySchool.QueryContext(ctx, cleanFilter, maxInviteListRows)
	} else {
		rows, err = s.stmts.listSchoolInviteCodesAll.QueryContext(ctx, maxInviteListRows)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	invites := make([]InviteCode, 0, 16)
	var invite InviteCode
	dest := [6]any{
		&invite.Code,
		&invite.SchoolID,
		&invite.MaxUses,
		&invite.UsedCount,
		&invite.ExpiresAt,
		&invite.CreatedAt,
	}
	destSlice := dest[:]
	for rows.Next() {
		if err := rows.Scan(destSlice...); err != nil {
			return nil, err
		}
		invites = append(invites, invite)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if cacheAllowed && s.canCommitCacheWritePair(cacheDomainInvites|cacheDomainSchool, extGen, snapInvitesGen, &s.invitesGen, snapSchoolGen, &s.schoolGen) {
		canCommitLocked := func() bool {
			return s.canCommitCacheWritePairLocked(cacheDomainInvites|cacheDomainSchool, extGen, snapInvitesGen, &s.invitesGen, snapSchoolGen, &s.schoolGen)
		}
		if readOnlyView {
			invites = trimOwnedSlice(invites)
			s.readCache.adminInvitesCache.putOwned(cleanFilter, extGen, snapInvitesGen, snapSchoolGen, 0, invites, canCommitLocked)
		} else {
			s.readCache.adminInvitesCache.put(cleanFilter, extGen, snapInvitesGen, snapSchoolGen, 0, invites, canCommitLocked)
		}
	}
	return invites, nil
}

func (s *Store) CreateManagedInviteCode(ctx context.Context, actor User, schoolID string, in CreateInviteCodeInput) (InviteCode, error) {
	if actor.Role != RoleAdmin {
		return InviteCode{}, ErrForbidden
	}
	schoolID = strings.TrimSpace(schoolID)
	if schoolID == "" {
		return InviteCode{}, fmt.Errorf("%w: school_id is required", ErrValidation)
	}
	if actorSchool := strings.TrimSpace(actor.SchoolID); actorSchool != "" && schoolID != actorSchool {
		return InviteCode{}, fmt.Errorf("%w: cannot create invite code outside your school", ErrForbidden)
	}
	if in.ExpiresDays < 0 || in.ExpiresDays > maxInviteExpiryDays {
		return InviteCode{}, fmt.Errorf("%w: expires_days must be between 1 and %d", ErrValidation, maxInviteExpiryDays)
	}

	var expiresAt time.Time
	if in.ExpiresDays > 0 {
		expiresAt = time.Now().UTC().Add(time.Duration(in.ExpiresDays) * 24 * time.Hour)
	}
	return s.createInviteCodeWithActor(ctx, actor.ID, schoolID, in.Code, in.MaxUses, expiresAt)
}

func (s *Store) createInviteCodeWithActor(
	ctx context.Context,
	actorID string,
	schoolID, code string,
	maxUses int,
	expiresAt time.Time,
) (InviteCode, error) {
	schoolID = strings.TrimSpace(schoolID)
	if schoolID == "" {
		return InviteCode{}, fmt.Errorf("%w: school_id is required", ErrValidation)
	}
	if maxUses < 0 {
		return InviteCode{}, fmt.Errorf("%w: max_uses must be non-negative", ErrValidation)
	}
	if maxUses > maxInviteUses {
		return InviteCode{}, fmt.Errorf("%w: max_uses must be at most %d", ErrValidation, maxInviteUses)
	}
	if maxUses == 0 {
		maxUses = defaultInviteMaxUses
	}

	now := time.Now().UTC()
	if expiresAt.IsZero() {
		expiresAt = now.Add(defaultInviteTTL)
	} else {
		expiresAt = expiresAt.UTC()
	}

	explicitInviteCode, err := validateOptionalInviteCode(code)
	if err != nil {
		return InviteCode{}, err
	}

	createdAt := FormatTime(now)
	expiresAtStr := FormatTime(expiresAt)
	var inviteCode string

	err = s.withWriteTx(ctx, cacheDomainInvites, func(tx *sql.Tx) error {
		var schoolExists int
		err := tx.QueryRowContext(ctx, "SELECT 1 FROM schools WHERE id = ?", schoolID).Scan(&schoolExists)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%w: school %s not found", ErrNotFound, schoolID)
		}
		if err != nil {
			return err
		}

		allocatedCode, err := reserveInviteCodeTx(ctx, tx, explicitInviteCode)
		if err != nil {
			return err
		}
		inviteCode = allocatedCode

		if _, err := tx.ExecContext(
			ctx,
			`INSERT INTO school_invite_codes (code, school_id, max_uses, used_count, expires_at, created_at)
			 VALUES (?, ?, ?, 0, ?, ?)`,
			inviteCode,
			schoolID,
			maxUses,
			expiresAtStr,
			createdAt,
		); err != nil {
			return err
		}

		return s.insertAuditLogTx(
			ctx,
			tx,
			strings.TrimSpace(actorID),
			RoleAdmin,
			"invite_code_created",
			"school",
			schoolID,
			map[string]any{
				"invite_code": inviteCode,
				"max_uses":    maxUses,
				"expires_at":  expiresAtStr,
			},
		)
	})
	if err != nil {
		return InviteCode{}, err
	}

	return InviteCode{
		Code:      inviteCode,
		SchoolID:  schoolID,
		MaxUses:   maxUses,
		UsedCount: 0,
		ExpiresAt: expiresAtStr,
		CreatedAt: createdAt,
	}, nil
}

func validateOptionalInviteCode(raw string) (string, error) {
	code := strings.TrimSpace(raw)
	if code == "" {
		return "", nil
	}
	if utf8.RuneCountInString(code) > maxInviteCodeRunes {
		return "", fmt.Errorf("%w: invite code must be at most %d characters", ErrValidation, maxInviteCodeRunes)
	}
	if strings.ContainsAny(code, " \t\r\n") {
		return "", fmt.Errorf("%w: invite code cannot contain whitespace", ErrValidation)
	}
	return code, nil
}

func reserveInviteCodeTx(ctx context.Context, tx *sql.Tx, explicitCode string) (string, error) {
	if explicitCode != "" {
		var existing int
		err := tx.QueryRowContext(
			ctx,
			"SELECT 1 FROM school_invite_codes WHERE UPPER(code) = UPPER(?)",
			explicitCode,
		).Scan(&existing)
		if err == nil {
			return "", fmt.Errorf("%w: invite code already exists", ErrConflict)
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return "", err
		}
		return explicitCode, nil
	}

	for attempt := 0; attempt < 8; attempt++ {
		candidate, err := randomBase32Code("", inviteCodeLength)
		if err != nil {
			return "", err
		}
		var existing int
		err = tx.QueryRowContext(
			ctx,
			"SELECT 1 FROM school_invite_codes WHERE UPPER(code) = UPPER(?)",
			candidate,
		).Scan(&existing)
		if errors.Is(err, sql.ErrNoRows) {
			return candidate, nil
		}
		if err != nil {
			return "", err
		}
	}
	return "", errors.New("failed to allocate unique invite code")
}

func (s *Store) CreateStaffUser(ctx context.Context, username, name, password, role, schoolID string) (User, error) {
	return s.createStaffUser(ctx, username, name, password, role, schoolID, "")
}

func (s *Store) ListSchools(ctx context.Context, actor User) ([]School, error) {
	return s.listSchools(ctx, actor, false)
}

func (s *Store) ListSchoolsView(ctx context.Context, actor User) ([]School, error) {
	return s.listSchools(ctx, actor, true)
}

func (s *Store) listSchools(ctx context.Context, actor User, readOnlyView bool) ([]School, error) {
	if actor.Role != RoleAdmin {
		return nil, ErrForbidden
	}

	actorSchool := strings.TrimSpace(actor.SchoolID)
	snapExt, cacheable := s.syncExternalStamp(cacheDomainSchool)
	snapSchool := s.schoolGen.Load()
	if cacheable {
		var cached []School
		var ok bool
		if readOnlyView {
			cached, ok = s.readCache.getSchoolsListView(actorSchool, snapExt, snapSchool)
		} else {
			cached, ok = s.readCache.getSchoolsList(actorSchool, snapExt, snapSchool)
		}
		if ok {
			return cached, nil
		}
	}

	var rows *sql.Rows
	var err error
	if actorSchool != "" {
		rows, err = s.stmts.listSchoolsSingle.QueryContext(ctx, actorSchool, maxSchoolListRows)
	} else {
		rows, err = s.stmts.listSchoolsAll.QueryContext(ctx, maxSchoolListRows)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	schools := make([]School, 0, 16)
	var school School
	dest := [6]any{
		&school.ID,
		&school.Name,
		&school.Level,
		&school.SLAOrangeMins,
		&school.SLAYellowMins,
		&school.CreatedAt,
	}
	destSlice := dest[:]
	for rows.Next() {
		if err := rows.Scan(destSlice...); err != nil {
			return nil, err
		}
		schools = append(schools, school)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if cacheable && s.canCommitCacheWrite(cacheDomainSchool, snapExt, snapSchool, &s.schoolGen) {
		canCommitLocked := func() bool {
			return s.canCommitCacheWriteLocked(cacheDomainSchool, snapExt, snapSchool, &s.schoolGen)
		}
		if readOnlyView {
			schools = trimOwnedSlice(schools)
			s.readCache.putSchoolsListOwned(actorSchool, snapExt, snapSchool, schools, canCommitLocked)
		} else {
			s.readCache.putSchoolsList(actorSchool, snapExt, snapSchool, schools, canCommitLocked)
		}
	}
	return schools, nil
}

func (s *Store) ListManagedUsers(ctx context.Context, actor User) ([]AdminManagedUser, error) {
	return s.ListManagedUsersFiltered(ctx, actor, "", "")
}

func (s *Store) ListManagedUsersView(ctx context.Context, actor User) ([]AdminManagedUser, error) {
	return s.ListManagedUsersFilteredView(ctx, actor, "", "")
}

func cloneAdminManagedUsers(src []AdminManagedUser) []AdminManagedUser {
	out := cloneSliceNonNil(src)
	for i := range out {
		if out[i].SchoolIDs != nil {
			out[i].SchoolIDs = cloneSliceNonNil(out[i].SchoolIDs)
		}
	}
	return out
}

func (s *Store) ListManagedUsersFilteredView(ctx context.Context, actor User, schoolFilter, roleFilter string) ([]AdminManagedUser, error) {
	return s.listManagedUsersFiltered(ctx, actor, schoolFilter, roleFilter, true)
}

func (s *Store) ListManagedUsersFiltered(ctx context.Context, actor User, schoolFilter, roleFilter string) ([]AdminManagedUser, error) {
	return s.listManagedUsersFiltered(ctx, actor, schoolFilter, roleFilter, false)
}

func (s *Store) listManagedUsersFiltered(ctx context.Context, actor User, schoolFilter, roleFilter string, readOnlyView bool) ([]AdminManagedUser, error) {
	if actor.Role != RoleAdmin {
		return nil, ErrForbidden
	}

	cleanRole := strings.ToLower(strings.TrimSpace(roleFilter))
	switch cleanRole {
	case "", RoleStudent, RoleCounselor, RoleSchoolStaff, RoleAdmin:
	default:
		return nil, fmt.Errorf("%w: invalid role %q", ErrValidation, roleFilter)
	}

	actorSchool := strings.TrimSpace(actor.SchoolID)
	filterSchool := strings.TrimSpace(schoolFilter)
	effectiveSchool := actorSchool
	if actorSchool != "" {
		if filterSchool != "" && filterSchool != actorSchool {
			return nil, ErrForbidden
		}
	} else {
		effectiveSchool = filterSchool
	}

	cacheKey := adminUsersCacheKey{
		schoolFilter: effectiveSchool,
		roleFilter:   cleanRole,
		scoped:       actorSchool != "",
	}
	var extGen, snapUsersGen, snapAssignGen, snapSchoolGen uint64
	var cacheAllowed bool
	if s.readCache != nil {
		extGen, snapUsersGen, snapAssignGen, snapSchoolGen, cacheAllowed = s.AdminUsersCacheToken()
		if cacheAllowed {
			if cached, ok := s.readCache.adminUsersCache.getView(cacheKey, extGen, snapUsersGen, snapAssignGen, snapSchoolGen); ok {
				if readOnlyView {
					return cached, nil
				}
				return cloneAdminManagedUsers(cached), nil
			}
		}
	}
	var rows *sql.Rows
	var err error
	switch {
	case effectiveSchool == "" && cleanRole == "":
		rows, err = s.stmts.listManagedUsersAll.QueryContext(
			ctx,
			RoleAdmin, maxAdminUserListRows,
			RoleCounselor, maxAdminUserListRows,
			RoleSchoolStaff, maxAdminUserListRows,
			RoleStudent, maxAdminUserListRows,
			RoleStudent, maxAdminUserListRows,
		)

	case effectiveSchool == "":
		rows, err = s.stmts.listManagedUsersByRole.QueryContext(ctx, cleanRole, maxAdminUserListRows)

	case cleanRole != "" && cleanRole != RoleCounselor:
		rows, err = s.stmts.listManagedUsersBySchoolAndRole.QueryContext(ctx, effectiveSchool, cleanRole, maxAdminUserListRows)

	case cleanRole == RoleCounselor:
		rows, err = s.stmts.listManagedUsersSchoolCounselors.QueryContext(
			ctx,
			effectiveSchool, RoleCounselor, maxAdminUserListRows,
			effectiveSchool, RoleCounselor, effectiveSchool, maxAdminUserListRows,
			maxAdminUserListRows,
		)

	default:
		rows, err = s.stmts.listManagedUsersBySchool.QueryContext(
			ctx,
			effectiveSchool, RoleAdmin, maxAdminUserListRows,
			effectiveSchool, RoleCounselor, maxAdminUserListRows,
			effectiveSchool, RoleSchoolStaff, maxAdminUserListRows,
			effectiveSchool, RoleCounselor, effectiveSchool, maxAdminUserListRows,
			effectiveSchool, RoleStudent, maxAdminUserListRows,
			RoleStudent, maxAdminUserListRows,
		)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	users := make([]AdminManagedUser, 0, 32)
	counselorIDs := make([]string, 0)
	var item AdminManagedUser
	var schoolID sql.NullString
	dest := [7]any{
		&item.ID,
		&item.Username,
		&item.Name,
		&item.Role,
		&schoolID,
		&item.Status,
		&item.CreatedAt,
	}
	destSlice := dest[:]
	for rows.Next() {
		item = AdminManagedUser{}
		schoolID = sql.NullString{}
		if err := rows.Scan(destSlice...); err != nil {
			return nil, err
		}
		if schoolID.Valid {
			item.SchoolID = schoolID.String
		}
		if item.Role == RoleCounselor {
			counselorIDs = append(counselorIDs, item.ID)
		}
		users = append(users, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	if len(counselorIDs) > 0 {
		schoolsByCounselor, err := s.loadCounselorSchoolMap(ctx, counselorIDs, actorSchool)
		if err != nil {
			return nil, err
		}
		for i := range users {
			if users[i].Role == RoleCounselor {
				users[i].SchoolIDs = schoolsByCounselor[users[i].ID]
			}
		}
	}

	if cacheAllowed && s.canCommitCacheWriteTriple(cacheDomainAdminUsers|cacheDomainCounselorAssign|cacheDomainSchool, extGen, snapUsersGen, &s.adminUsersGen, snapAssignGen, &s.counselorAssignGen, snapSchoolGen, &s.schoolGen) {
		var cachedCopy []AdminManagedUser
		if readOnlyView {
			users = trimOwnedSlice(users)
			cachedCopy = users
		} else {
			cachedCopy = cloneAdminManagedUsers(users)
		}
		s.readCache.adminUsersCache.putOwned(cacheKey, extGen, snapUsersGen, snapAssignGen, snapSchoolGen, cachedCopy, func() bool {
			return s.canCommitCacheWriteTripleLocked(cacheDomainAdminUsers|cacheDomainCounselorAssign|cacheDomainSchool, extGen, snapUsersGen, &s.adminUsersGen, snapAssignGen, &s.counselorAssignGen, snapSchoolGen, &s.schoolGen)
		})
	}
	return users, nil
}

func (s *Store) CreateManagedUser(ctx context.Context, actor User, in CreateManagedUserInput) (AdminManagedUser, error) {
	if actor.Role != RoleAdmin {
		return AdminManagedUser{}, ErrForbidden
	}

	normalizedUsername, err := validateUsername(in.Username)
	if err != nil {
		return AdminManagedUser{}, err
	}
	if err := validatePassword(in.Password); err != nil {
		return AdminManagedUser{}, err
	}
	name := strings.TrimSpace(in.Name)
	if utf8.RuneCountInString(name) > maxDisplayNameRunes {
		return AdminManagedUser{}, fmt.Errorf("%w: name must be at most %d characters", ErrValidation, maxDisplayNameRunes)
	}
	if hasForbiddenDisplayRune(name) {
		return AdminManagedUser{}, fmt.Errorf("%w: name contains invalid characters", ErrValidation)
	}

	role := strings.ToLower(strings.TrimSpace(in.Role))
	switch role {
	case RoleAdmin:
		return AdminManagedUser{}, fmt.Errorf("%w: cannot create admin accounts via web", ErrForbidden)
	case RoleSchoolStaff, RoleCounselor, RoleStudent:
	default:
		return AdminManagedUser{}, fmt.Errorf("%w: role must be school_staff, counselor, or student", ErrValidation)
	}

	actorSchool := strings.TrimSpace(actor.SchoolID)
	var schoolID string
	var counselorSchools []string

	switch role {
	case RoleSchoolStaff, RoleStudent:
		schoolID = strings.TrimSpace(in.SchoolID)
		if schoolID == "" && actorSchool != "" {
			schoolID = actorSchool
		}
		if schoolID == "" {
			return AdminManagedUser{}, fmt.Errorf("%w: school_id is required for %s", ErrValidation, role)
		}
		if actorSchool != "" && schoolID != actorSchool {
			return AdminManagedUser{}, fmt.Errorf("%w: cannot assign users outside your school", ErrForbidden)
		}
		counselorSchools = []string{schoolID}
	case RoleCounselor:
		counselorSchools, err = cleanSchoolIDList(in.SchoolID, in.SchoolIDs)
		if err != nil {
			return AdminManagedUser{}, err
		}
		if actorSchool != "" {
			if len(counselorSchools) == 0 {
				counselorSchools = []string{actorSchool}
			} else {
				for _, sid := range counselorSchools {
					if sid != actorSchool {
						return AdminManagedUser{}, fmt.Errorf("%w: cannot assign counselor outside your school", ErrForbidden)
					}
				}
			}
		}
		slices.Sort(counselorSchools)
	}

	if err := checkManagedUserTargets(ctx, s.readerDB(), normalizedUsername, counselorSchools); err != nil {
		return AdminManagedUser{}, err
	}

	passHash, err := s.generatePasswordHash(ctx, []byte(in.Password))
	if err != nil {
		return AdminManagedUser{}, err
	}

	userID, err := NewID("usr")
	if err != nil {
		return AdminManagedUser{}, err
	}

	var created AdminManagedUser
	writeDomains := cacheDomainAdminUsers
	bumpCounselorAssign := role == RoleCounselor && len(counselorSchools) > 0
	if bumpCounselorAssign {
		writeDomains |= cacheDomainCounselorAssign
	}
	err = s.withWriteTxPostCommit(ctx, writeDomains, func(tx *sql.Tx) error {
		if err := checkManagedUserTargets(ctx, tx, normalizedUsername, counselorSchools); err != nil {
			return err
		}

		var nullableSchool sql.NullString
		if schoolID != "" {
			nullableSchool = sql.NullString{String: schoolID, Valid: true}
		}
		var nullableAnon sql.NullString
		if role == RoleStudent {
			anonCode, err := allocateUniqueAnonCodeTx(ctx, tx)
			if err != nil {
				return err
			}
			nullableAnon = sql.NullString{String: anonCode, Valid: true}
		}
		friendCode, err := allocateUniqueFriendCodeTx(ctx, tx, nullableAnon.String)
		if err != nil {
			return err
		}

		createdAt := FormatTime(time.Now())
		if _, err := tx.ExecContext(
			ctx,
			`INSERT INTO users (id, username, name, pass_hash, role, school_id, anon_code, friend_code, prefs_json, status, created_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, '{}', ?, ?)`,
			userID,
			normalizedUsername,
			name,
			string(passHash),
			role,
			nullableSchool,
			nullableAnon,
			friendCode,
			UserStatusActive,
			createdAt,
		); err != nil {
			return mapUsernameUniqueError(err)
		}

		var assignedOut []string
		if role == RoleCounselor && len(counselorSchools) > 0 {
			for _, sid := range counselorSchools {
				if err := insertCounselorSchoolTx(ctx, tx, userID, sid, createdAt); err != nil {
					return err
				}
			}
			assignedOut = append([]string(nil), counselorSchools...)
		}

		auditDetail := map[string]any{
			"username":  normalizedUsername,
			"role":      role,
			"school_id": schoolID,
		}
		if len(assignedOut) > 0 {
			auditDetail["school_ids"] = assignedOut
		}
		if err := s.insertAuditLogTx(
			ctx,
			tx,
			actor.ID,
			RoleAdmin,
			"user_created",
			"user",
			userID,
			auditDetail,
		); err != nil {
			return err
		}

		created = AdminManagedUser{
			ID:        userID,
			Username:  normalizedUsername,
			Name:      name,
			Role:      role,
			SchoolID:  schoolID,
			SchoolIDs: assignedOut,
			Status:    UserStatusActive,
			CreatedAt: createdAt,
		}
		return nil
	}, func() {
		if bumpCounselorAssign && s.readCache != nil {
			s.readCache.counselorAssign.bump(userID)
		}
	})
	if err != nil {
		return AdminManagedUser{}, err
	}

	return created, nil
}

func (s *Store) SetManagedUserStatus(ctx context.Context, actor User, userID, status string) (AdminManagedUser, error) {
	if actor.Role != RoleAdmin {
		return AdminManagedUser{}, ErrForbidden
	}
	trimmedID := strings.TrimSpace(userID)
	if trimmedID == "" {
		return AdminManagedUser{}, ErrNotFound
	}
	cleanStatus := strings.ToLower(strings.TrimSpace(status))
	if cleanStatus != UserStatusActive && cleanStatus != UserStatusDisabled {
		return AdminManagedUser{}, fmt.Errorf("%w: status must be active or disabled", ErrValidation)
	}

	action := "user_enabled"
	statusAuditDetail := staticAuditUserStatusActive
	if cleanStatus == UserStatusDisabled {
		action = "user_disabled"
		statusAuditDetail = staticAuditUserStatusDisabled
	}

	inFlightDomains := cacheDomainAuth | cacheDomainFriend | cacheDomainAdminUsers
	if cleanStatus == UserStatusDisabled {
		inFlightDomains |= cacheDomainPush
	}

	var updated AdminManagedUser
	err := s.withWriteTxPostCommit(ctx, inFlightDomains, func(tx *sql.Tx) error {
		target, err := s.getUserByID(ctx, tx, trimmedID)
		if err != nil {
			return err
		}
		counselorSchools, err := authorizeManagedUserMutation(ctx, tx, actor, target)
		if err != nil {
			return err
		}

		if _, err := tx.ExecContext(
			ctx,
			`UPDATE users SET status = ? WHERE id = ?`,
			cleanStatus,
			target.ID,
		); err != nil {
			return err
		}

		if cleanStatus == UserStatusDisabled {
			if err := revokeUserSessionsTx(ctx, tx, target.ID); err != nil {
				return err
			}
		}

		if err := s.insertAuditLogTx(
			ctx,
			tx,
			actor.ID,
			RoleAdmin,
			action,
			"user",
			target.ID,
			statusAuditDetail,
		); err != nil {
			return err
		}

		target.Status = cleanStatus
		updated = toAdminManagedUser(target, counselorSchools)
		return nil
	}, func() {
		if cleanStatus == UserStatusDisabled {
			s.clearUserPushSubCount(updated.ID)
		}
	})
	if err != nil {
		return AdminManagedUser{}, err
	}
	return updated, nil
}

func (s *Store) ResetManagedUserPassword(ctx context.Context, actor User, userID, newPassword string) (AdminManagedUser, error) {
	if actor.Role != RoleAdmin {
		return AdminManagedUser{}, ErrForbidden
	}
	trimmedID := strings.TrimSpace(userID)
	if trimmedID == "" {
		return AdminManagedUser{}, ErrNotFound
	}
	if err := validatePassword(newPassword); err != nil {
		return AdminManagedUser{}, err
	}

	preTarget, err := s.getUserByID(ctx, s.readerDB(), trimmedID)
	if err != nil {
		return AdminManagedUser{}, err
	}
	if _, err := authorizeManagedUserMutation(ctx, s.readerDB(), actor, preTarget); err != nil {
		return AdminManagedUser{}, err
	}

	passHash, err := s.generatePasswordHash(ctx, []byte(newPassword))
	if err != nil {
		return AdminManagedUser{}, err
	}

	var updated AdminManagedUser
	err = s.withWriteTxDomains(ctx, cacheDomainAuth|cacheDomainPush, 0, func(tx *sql.Tx) error {
		target, err := s.getUserByID(ctx, tx, trimmedID)
		if err != nil {
			return err
		}
		counselorSchools, err := authorizeManagedUserMutation(ctx, tx, actor, target)
		if err != nil {
			return err
		}

		if _, err := tx.ExecContext(
			ctx,
			`UPDATE users SET pass_hash = ? WHERE id = ?`,
			string(passHash),
			target.ID,
		); err != nil {
			return err
		}

		if err := revokeUserSessionsTx(ctx, tx, target.ID); err != nil {
			return err
		}

		if err := s.insertAuditLogTx(
			ctx,
			tx,
			actor.ID,
			RoleAdmin,
			"user_password_reset",
			"user",
			target.ID,
			staticAuditSessionsRevoked,
		); err != nil {
			return err
		}

		updated = toAdminManagedUser(target, counselorSchools)
		return nil
	}, func() {
		s.authMutationSeq.Add(1)
		s.readCache.evictAuthUser(trimmedID)
		s.clearUserPushSubCount(updated.ID)
	})
	if err != nil {
		return AdminManagedUser{}, err
	}
	return updated, nil
}

func (s *Store) SetManagedCounselorSchools(ctx context.Context, actor User, userID string, schoolIDs []string) (AdminManagedUser, error) {
	if actor.Role != RoleAdmin {
		return AdminManagedUser{}, ErrForbidden
	}
	if strings.TrimSpace(actor.SchoolID) != "" {
		return AdminManagedUser{}, fmt.Errorf("%w: school-scoped admin cannot reassign counselor schools", ErrForbidden)
	}
	trimmedID := strings.TrimSpace(userID)
	if trimmedID == "" {
		return AdminManagedUser{}, ErrNotFound
	}
	if schoolIDs == nil {
		return AdminManagedUser{}, fmt.Errorf("%w: school_ids is required", ErrValidation)
	}

	cleanSchools, err := cleanSchoolIDList("", schoolIDs)
	if err != nil {
		return AdminManagedUser{}, err
	}
	slices.Sort(cleanSchools)

	var updated AdminManagedUser
	err = s.withWriteTxPostCommit(ctx, cacheDomainCounselorAssign|cacheDomainAdminUsers, func(tx *sql.Tx) error {
		target, err := s.getUserByID(ctx, tx, trimmedID)
		if err != nil {
			return err
		}
		if target.Role != RoleCounselor {
			return fmt.Errorf("%w: user must have role counselor", ErrValidation)
		}

		if err := ensureSchoolsExist(ctx, tx, cleanSchools, true); err != nil {
			return err
		}

		if _, err := tx.ExecContext(ctx, `DELETE FROM counselor_schools WHERE user_id = ?`, target.ID); err != nil {
			return err
		}
		now := FormatTime(time.Now())
		if err := s.insertCounselorSchoolsBatchTx(ctx, tx, target.ID, cleanSchools, now); err != nil {
			return err
		}

		if err := s.insertAuditLogTx(
			ctx,
			tx,
			actor.ID,
			RoleAdmin,
			"counselor_schools_updated",
			"user",
			target.ID,
			map[string]any{"school_ids": cleanSchools},
		); err != nil {
			return err
		}

		updated = toAdminManagedUser(target, cleanSchools)
		return nil
	}, func() {
		if s.readCache != nil {
			s.readCache.counselorAssign.bump(trimmedID)
		}
	})
	if err != nil {
		return AdminManagedUser{}, err
	}
	return updated, nil
}

func authorizeManagedUserMutation(ctx context.Context, runner queryRunner, actor, target User) ([]string, error) {
	if target.Role == RoleAdmin {
		return nil, fmt.Errorf("%w: cannot modify admin accounts via web", ErrForbidden)
	}

	var counselorSchools []string
	if target.Role == RoleCounselor {
		var err error
		counselorSchools, err = queryCounselorSchoolIDs(ctx, runner, target.ID)
		if err != nil {
			return nil, err
		}
	}

	if actorSchool := strings.TrimSpace(actor.SchoolID); actorSchool != "" {
		if target.Role == RoleCounselor {
			if len(counselorSchools) != 1 || counselorSchools[0] != actorSchool {
				return nil, fmt.Errorf("%w: cannot modify user outside your school", ErrForbidden)
			}
		} else if target.SchoolID != actorSchool {
			return nil, fmt.Errorf("%w: cannot modify user outside your school", ErrForbidden)
		}
	}

	return counselorSchools, nil
}

func queryCounselorSchoolIDs(ctx context.Context, runner queryRunner, userID string) ([]string, error) {
	rows, err := runner.QueryContext(
		ctx,
		`SELECT school_id
		 FROM counselor_schools
		 WHERE user_id = ?
		 ORDER BY school_id ASC`,
		userID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var assigned []string
	var sid string
	dest := [1]any{&sid}
	destSlice := dest[:]
	for rows.Next() {
		if err := rows.Scan(destSlice...); err != nil {
			return nil, err
		}
		assigned = append(assigned, sid)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return assigned, nil
}

func toAdminManagedUser(user User, counselorSchools []string) AdminManagedUser {
	var assignedOut []string
	if user.Role == RoleCounselor && len(counselorSchools) > 0 {
		assignedOut = append([]string(nil), counselorSchools...)
	}
	return AdminManagedUser{
		ID:        user.ID,
		Username:  user.Username,
		Name:      user.Name,
		Role:      user.Role,
		SchoolID:  user.SchoolID,
		SchoolIDs: assignedOut,
		Status:    user.Status,
		CreatedAt: user.CreatedAt,
	}
}

func (s *Store) CreateCounselorForSchool(ctx context.Context, username, name, password, schoolID string) (User, error) {
	schoolID = strings.TrimSpace(schoolID)
	if schoolID == "" {
		return User{}, fmt.Errorf("%w: school_id is required", ErrValidation)
	}
	return s.createStaffUser(ctx, username, name, password, RoleCounselor, "", schoolID)
}

func (s *Store) createStaffUser(ctx context.Context, username, name, password, role, schoolID, initialAssignment string) (User, error) {
	normalizedUsername, err := validateUsername(username)
	if err != nil {
		return User{}, err
	}
	if err := validatePassword(password); err != nil {
		return User{}, err
	}

	role = strings.ToLower(strings.TrimSpace(role))
	switch role {
	case RoleCounselor, RoleSchoolStaff, RoleAdmin:
	default:
		return User{}, fmt.Errorf("%w: role must be counselor, school_staff, or admin", ErrValidation)
	}

	schoolID = strings.TrimSpace(schoolID)
	initialAssignment = strings.TrimSpace(initialAssignment)
	if role == RoleCounselor && schoolID != "" && initialAssignment == "" {
		initialAssignment = schoolID
		schoolID = ""
	}
	if role == RoleSchoolStaff && schoolID == "" {
		return User{}, fmt.Errorf("%w: school_id is required for school_staff", ErrValidation)
	}

	name = strings.TrimSpace(name)
	if utf8.RuneCountInString(name) > maxDisplayNameRunes {
		return User{}, fmt.Errorf("%w: name must be at most %d characters", ErrValidation, maxDisplayNameRunes)
	}
	if hasForbiddenDisplayRune(name) {
		return User{}, fmt.Errorf("%w: name contains invalid characters", ErrValidation)
	}

	targetSchool := schoolID
	if initialAssignment != "" {
		targetSchool = initialAssignment
	}
	if err := checkStaffTarget(ctx, s.readerDB(), normalizedUsername, targetSchool); err != nil {
		return User{}, err
	}

	passHash, err := s.generatePasswordHash(ctx, []byte(password))
	if err != nil {
		return User{}, err
	}

	userID, err := NewID("usr")
	if err != nil {
		return User{}, err
	}

	var created User
	writeDomains := cacheDomainAdminUsers
	if initialAssignment != "" {
		writeDomains |= cacheDomainCounselorAssign
	}
	err = s.withWriteTxPostCommit(ctx, writeDomains, func(tx *sql.Tx) error {
		if err := checkStaffTarget(ctx, tx, normalizedUsername, targetSchool); err != nil {
			return err
		}

		var nullableSchool sql.NullString
		if schoolID != "" {
			nullableSchool = sql.NullString{String: schoolID, Valid: true}
		}
		friendCode, err := allocateUniqueFriendCodeTx(ctx, tx, "")
		if err != nil {
			return err
		}

		createdAt := FormatTime(time.Now())
		if _, err := tx.ExecContext(
			ctx,
			`INSERT INTO users (id, username, name, pass_hash, role, school_id, anon_code, friend_code, prefs_json, status, created_at)
			 VALUES (?, ?, ?, ?, ?, ?, NULL, ?, '{}', ?, ?)`,
			userID,
			normalizedUsername,
			name,
			string(passHash),
			role,
			nullableSchool,
			friendCode,
			UserStatusActive,
			createdAt,
		); err != nil {
			return mapUsernameUniqueError(err)
		}

		if err := s.insertAuditLogTx(
			ctx,
			tx,
			"",
			RoleAdmin,
			"user_created",
			"user",
			userID,
			map[string]any{
				"username":  normalizedUsername,
				"role":      role,
				"school_id": schoolID,
			},
		); err != nil {
			return err
		}

		if initialAssignment != "" {
			if err := insertCounselorSchoolTx(ctx, tx, userID, initialAssignment, createdAt); err != nil {
				return err
			}
			schools := []string{initialAssignment}
			if err := s.auditCounselorAssignmentTx(ctx, tx, userID, schools, schools); err != nil {
				return err
			}
		}

		created = User{
			ID:         userID,
			Username:   normalizedUsername,
			Name:       name,
			Role:       role,
			SchoolID:   schoolID,
			FriendCode: friendCode,
			Prefs:      UserPreferences{},
			Status:     UserStatusActive,
			CreatedAt:  createdAt,
		}
		return nil
	}, func() {
		if initialAssignment != "" && s.readCache != nil {
			s.readCache.counselorAssign.bump(userID)
		}
	})
	if err != nil {
		return User{}, err
	}

	return created, nil
}

func (s *Store) AssignCounselorSchools(ctx context.Context, usernameOrID string, schoolIDs []string) (User, []string, error) {
	if len(schoolIDs) == 0 {
		return User{}, nil, fmt.Errorf("%w: at least one school_id is required", ErrValidation)
	}

	seen := make(map[string]struct{}, len(schoolIDs))
	cleanSchools := make([]string, 0, len(schoolIDs))
	for _, rawID := range schoolIDs {
		trimmed := strings.TrimSpace(rawID)
		if trimmed == "" {
			return User{}, nil, fmt.Errorf("%w: school_id cannot be empty", ErrValidation)
		}
		if _, ok := seen[trimmed]; ok {
			continue
		}
		seen[trimmed] = struct{}{}
		cleanSchools = append(cleanSchools, trimmed)
	}

	var counselor User
	var allAssigned []string

	err := s.withWriteTxPostCommit(ctx, cacheDomainCounselorAssign|cacheDomainAdminUsers, func(tx *sql.Tx) error {
		user, err := s.resolveUser(ctx, tx, usernameOrID)
		if err != nil {
			return err
		}
		if user.Role != RoleCounselor {
			return fmt.Errorf("%w: user must have role counselor", ErrValidation)
		}

		if err := ensureSchoolsExist(ctx, tx, cleanSchools, true); err != nil {
			return err
		}

		now := FormatTime(time.Now())
		if err := s.insertCounselorSchoolsBatchTx(ctx, tx, user.ID, cleanSchools, now); err != nil {
			return err
		}

		rows, err := tx.QueryContext(
			ctx,
			`SELECT school_id
			 FROM counselor_schools
			 WHERE user_id = ?
			 ORDER BY school_id ASC`,
			user.ID,
		)
		if err != nil {
			return err
		}
		defer rows.Close()

		var assigned []string
		for rows.Next() {
			var sid string
			if err := rows.Scan(&sid); err != nil {
				return err
			}
			assigned = append(assigned, sid)
		}
		if err := rows.Err(); err != nil {
			return err
		}

		if err := s.auditCounselorAssignmentTx(ctx, tx, user.ID, cleanSchools, assigned); err != nil {
			return err
		}

		counselor = user
		allAssigned = assigned
		return nil
	}, func() {
		if s.readCache != nil && counselor.ID != "" {
			s.readCache.counselorAssign.bump(counselor.ID)
		}
	})
	if err != nil {
		return User{}, nil, err
	}

	return counselor, allAssigned, nil
}

func (s *Store) insertCounselorSchoolsBatchTx(ctx context.Context, tx *sql.Tx, userID string, schoolIDs []string, createdAt string) error {
	if len(schoolIDs) == 0 {
		return nil
	}
	if len(schoolIDs) == 1 {
		return insertCounselorSchoolTx(ctx, tx, userID, schoolIDs[0], createdAt)
	}
	var stack [512]byte
	schoolsJSON := string(appendJSONStringArray(stack[:0], schoolIDs))
	_, err := tx.ExecContext(ctx,
		`INSERT INTO counselor_schools (user_id, school_id, created_at)
		 SELECT ?, j.value, ?
		 FROM json_each(?) j
		 WHERE j.value != ''
		 ON CONFLICT (user_id, school_id) DO NOTHING`,
		userID, createdAt, schoolsJSON,
	)
	return err
}

func insertCounselorSchoolTx(ctx context.Context, tx *sql.Tx, userID, schoolID, createdAt string) error {
	_, err := tx.ExecContext(ctx,
		`INSERT INTO counselor_schools (user_id, school_id, created_at)
		 VALUES (?, ?, ?)
		 ON CONFLICT (user_id, school_id) DO NOTHING`,
		userID, schoolID, createdAt,
	)
	return err
}

func (s *Store) auditCounselorAssignmentTx(ctx context.Context, tx *sql.Tx, userID string, schools, allSchools []string) error {
	return s.insertAuditLogTx(ctx, tx, "", RoleAdmin, "counselor_schools_assigned", "user", userID, map[string]any{
		"school_ids":     schools,
		"all_school_ids": allSchools,
	})
}

func (s *Store) SetUserDisabled(ctx context.Context, usernameOrID string, disabled bool) (User, error) {
	newStatus := UserStatusActive
	action := "user_enabled"
	statusAuditDetail := staticAuditUserStatusActive
	if disabled {
		newStatus = UserStatusDisabled
		action = "user_disabled"
		statusAuditDetail = staticAuditUserStatusDisabled
	}

	inFlightDomains := cacheDomainAuth | cacheDomainFriend | cacheDomainAdminUsers
	if disabled {
		inFlightDomains |= cacheDomainPush
	}

	var updated User
	err := s.withWriteTxPostCommit(ctx, inFlightDomains, func(tx *sql.Tx) error {
		user, err := s.resolveUser(ctx, tx, usernameOrID)
		if err != nil {
			return err
		}

		if _, err := tx.ExecContext(
			ctx,
			`UPDATE users SET status = ? WHERE id = ?`,
			newStatus,
			user.ID,
		); err != nil {
			return err
		}

		if disabled {
			if err := revokeUserSessionsTx(ctx, tx, user.ID); err != nil {
				return err
			}
		}

		if err := s.insertAuditLogTx(
			ctx,
			tx,
			"",
			RoleAdmin,
			action,
			"user",
			user.ID,
			statusAuditDetail,
		); err != nil {
			return err
		}

		user.Status = newStatus
		updated = user
		return nil
	}, func() {
		if disabled {
			s.clearUserPushSubCount(updated.ID)
		}
	})
	if err != nil {
		return User{}, err
	}

	return updated, nil
}

func (s *Store) ResetUserPassword(ctx context.Context, usernameOrID, newPassword string) (User, error) {
	if err := validatePassword(newPassword); err != nil {
		return User{}, err
	}

	if _, err := s.resolveUser(ctx, s.readerDB(), usernameOrID); err != nil {
		return User{}, err
	}

	passHash, err := s.generatePasswordHash(ctx, []byte(newPassword))
	if err != nil {
		return User{}, err
	}

	var updated User
	err = s.withWriteTxDomains(ctx, cacheDomainAuth|cacheDomainPush, 0, func(tx *sql.Tx) error {
		user, err := s.resolveUser(ctx, tx, usernameOrID)
		if err != nil {
			return err
		}

		if _, err := tx.ExecContext(
			ctx,
			`UPDATE users SET pass_hash = ? WHERE id = ?`,
			string(passHash),
			user.ID,
		); err != nil {
			return err
		}

		if err := revokeUserSessionsTx(ctx, tx, user.ID); err != nil {
			return err
		}

		if err := s.insertAuditLogTx(
			ctx,
			tx,
			"",
			RoleAdmin,
			"user_password_reset",
			"user",
			user.ID,
			staticAuditSessionsRevoked,
		); err != nil {
			return err
		}

		updated = user
		return nil
	}, func() {
		s.authMutationSeq.Add(1)
		s.readCache.evictAuthUser(updated.ID)
		s.clearUserPushSubCount(updated.ID)
	})
	if err != nil {
		return User{}, err
	}

	return updated, nil
}

func validateUsername(raw string) (string, error) {
	username := NormalizeUsername(raw)
	if len(username) < 3 || len(username) > 32 {
		return "", fmt.Errorf("%w: username must be 3 to 32 characters", ErrValidation)
	}
	for i := 0; i < len(username); i++ {
		ch := username[i]
		isLower := ch >= 'a' && ch <= 'z'
		isDigit := ch >= '0' && ch <= '9'
		isAllowedPunct := ch == '_' || ch == '.' || ch == '-'
		if !isLower && !isDigit && !isAllowedPunct {
			return "", fmt.Errorf("%w: username may only contain a-z, 0-9, _, ., -", ErrValidation)
		}
	}
	return username, nil
}

func validatePassword(password string) error {
	if utf8.RuneCountInString(password) < minPasswordRunes || len(password) > maxPasswordBytes {
		return fmt.Errorf("%w: password must be at least 6 characters and at most 72 bytes", ErrValidation)
	}
	return nil
}

func hasForbiddenDisplayRune(value string) bool {
	for _, r := range value {
		if unicode.IsControl(r) {
			return true
		}
		if (r >= '\u202A' && r <= '\u202E') || (r >= '\u2066' && r <= '\u2069') ||
			r == '\u200E' || r == '\u200F' || r == '\u061C' {
			return true
		}
	}
	return false
}

func scanValidInviteCodeRow(row *sql.Row, now time.Time) (string, string, string, error) {
	var matchedCode string
	var schoolID string
	var schoolName sql.NullString
	var maxUses int
	var usedCount int
	var expiresAtRaw string

	err := row.Scan(&matchedCode, &schoolID, &schoolName, &maxUses, &usedCount, &expiresAtRaw)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", "", ErrInvalidInviteCode
	}
	if err != nil {
		return "", "", "", err
	}

	expiresAt, err := ParseTime(expiresAtRaw)
	if err != nil || !now.Before(expiresAt) || usedCount >= maxUses {
		return "", "", "", ErrInvalidInviteCode
	}
	return matchedCode, schoolID, schoolName.String, nil
}

func (s *Store) lookupValidInviteCodeRead(ctx context.Context, inviteCode string, now time.Time) (string, string, string, error) {
	return scanValidInviteCodeRow(s.stmts.lookupValidInviteCode.QueryRowContext(ctx, inviteCode), now)
}

func (s *Store) lookupValidInviteCodeConn(ctx context.Context, inviteCode string, now time.Time) (string, string, string, error) {
	return scanValidInviteCodeRow(s.stmts.lookupValidInviteCodeTx.QueryRowContext(ctx, inviteCode), now)
}

func (s *Store) ensureUsernameAvailableRead(ctx context.Context, normalizedUsername string) error {
	var existing int
	err := s.stmts.usernameExists.QueryRowContext(ctx, normalizedUsername).Scan(&existing)
	if err == nil {
		return fmt.Errorf("%w: username already exists", ErrConflict)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	return nil
}

func (s *Store) ensureUsernameAvailableConn(ctx context.Context, normalizedUsername string) error {
	var existing int
	err := s.stmts.usernameExistsTx.QueryRowContext(ctx, normalizedUsername).Scan(&existing)
	if err == nil {
		return fmt.Errorf("%w: username already exists", ErrConflict)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	return nil
}

func ensureUsernameAvailable(ctx context.Context, runner queryRunner, normalizedUsername string) error {
	var existing int
	err := runner.QueryRowContext(ctx, "SELECT 1 FROM users WHERE username = ?", normalizedUsername).Scan(&existing)
	if err == nil {
		return fmt.Errorf("%w: username already exists", ErrConflict)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	return nil
}

func checkStaffTarget(ctx context.Context, runner queryRunner, normalizedUsername, schoolID string) error {
	var schools []string
	if schoolID != "" {
		schools = []string{schoolID}
	}
	return checkManagedUserTargets(ctx, runner, normalizedUsername, schools)
}

func checkManagedUserTargets(ctx context.Context, runner queryRunner, normalizedUsername string, schoolIDs []string) error {
	if err := ensureSchoolsExist(ctx, runner, schoolIDs, false); err != nil {
		return err
	}
	return ensureUsernameAvailable(ctx, runner, normalizedUsername)
}

func ensureSchoolsExist(ctx context.Context, runner queryRunner, schoolIDs []string, includeIDInError bool) error {
	if len(schoolIDs) == 0 {
		return nil
	}
	if len(schoolIDs) == 1 {
		var schoolExists int
		err := runner.QueryRowContext(ctx, "SELECT 1 FROM schools WHERE id = ?", schoolIDs[0]).Scan(&schoolExists)
		if errors.Is(err, sql.ErrNoRows) {
			if includeIDInError {
				return fmt.Errorf("%w: school %s not found", ErrNotFound, schoolIDs[0])
			}
			return fmt.Errorf("%w: school not found", ErrNotFound)
		}
		return err
	}

	placeholders := make([]string, len(schoolIDs))
	args := make([]any, len(schoolIDs))
	for i, schoolID := range schoolIDs {
		placeholders[i] = "?"
		args[i] = schoolID
	}

	rows, err := runner.QueryContext(
		ctx,
		`SELECT id FROM schools WHERE id IN (`+strings.Join(placeholders, ",")+`)`,
		args...,
	)
	if err != nil {
		return err
	}
	defer rows.Close()

	existing := make(map[string]struct{}, len(schoolIDs))
	var foundID string
	dest := [1]any{&foundID}
	destSlice := dest[:]
	for rows.Next() {
		if err := rows.Scan(destSlice...); err != nil {
			return err
		}
		existing[foundID] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		return err
	}

	for _, schoolID := range schoolIDs {
		if _, ok := existing[schoolID]; !ok {
			if includeIDInError {
				return fmt.Errorf("%w: school %s not found", ErrNotFound, schoolID)
			}
			return fmt.Errorf("%w: school not found", ErrNotFound)
		}
	}
	return nil
}

func cleanSchoolIDList(schoolID string, schoolIDs []string) ([]string, error) {
	seen := make(map[string]struct{}, len(schoolIDs)+1)
	clean := make([]string, 0, len(schoolIDs)+1)
	if trimmed := strings.TrimSpace(schoolID); trimmed != "" {
		seen[trimmed] = struct{}{}
		clean = append(clean, trimmed)
	}
	for _, raw := range schoolIDs {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			return nil, fmt.Errorf("%w: school_ids cannot contain empty values", ErrValidation)
		}
		if _, ok := seen[trimmed]; ok {
			continue
		}
		seen[trimmed] = struct{}{}
		clean = append(clean, trimmed)
	}
	return clean, nil
}

func (s *Store) loadCounselorSchoolMap(ctx context.Context, counselorIDs []string, scopedSchoolID string) (map[string][]string, error) {
	result := make(map[string][]string, len(counselorIDs))
	if len(counselorIDs) == 0 {
		return result, nil
	}
	var stack [1024]byte
	idsJSON := string(appendJSONStringArray(stack[:0], counselorIDs))
	var rows *sql.Rows
	var err error
	if scopedSchoolID != "" {
		rows, err = s.stmts.loadCounselorSchoolMapScoped.QueryContext(ctx, idsJSON, scopedSchoolID)
	} else {
		rows, err = s.stmts.loadCounselorSchoolMapAll.QueryContext(ctx, idsJSON)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var userID string
	var schoolID string
	dest := [2]any{&userID, &schoolID}
	destSlice := dest[:]
	for rows.Next() {
		if err := rows.Scan(destSlice...); err != nil {
			return nil, err
		}
		result[userID] = append(result[userID], schoolID)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return result, nil
}

func (s *Store) allocateUniqueAnonCodeConn(ctx context.Context) (string, error) {
	for attempt := 0; attempt < 8; attempt++ {
		candidate, err := NewAnonCode()
		if err != nil {
			return "", err
		}
		var existing int
		err = s.stmts.anonCodeExistsTx.QueryRowContext(ctx, candidate, candidate).Scan(&existing)
		if errors.Is(err, sql.ErrNoRows) {
			return candidate, nil
		}
		if err != nil {
			return "", err
		}
	}
	return "", errors.New("failed to allocate unique anon_code")
}

func allocateUniqueAnonCodeTx(ctx context.Context, tx *sql.Tx) (string, error) {
	for attempt := 0; attempt < 8; attempt++ {
		candidate, err := NewAnonCode()
		if err != nil {
			return "", err
		}
		var existing int
		err = tx.QueryRowContext(
			ctx,
			`SELECT 1 FROM users WHERE anon_code = ?
			 UNION ALL
			 SELECT 1 FROM users WHERE friend_code IS NOT NULL AND friend_code = ?
			 LIMIT 1`,
			candidate,
			candidate,
		).Scan(&existing)
		if errors.Is(err, sql.ErrNoRows) {
			return candidate, nil
		}
		if err != nil {
			return "", err
		}
	}
	return "", errors.New("failed to allocate unique anon_code")
}

func (s *Store) allocateUniqueFriendCodeConn(ctx context.Context, excludedAnonCode string) (string, error) {
	trimmedAnon := strings.TrimSpace(excludedAnonCode)
	for attempt := 0; attempt < 8; attempt++ {
		candidate, err := NewFriendCode()
		if err != nil {
			return "", err
		}
		if trimmedAnon != "" && strings.EqualFold(candidate, trimmedAnon) {
			continue
		}
		var existing int
		err = s.stmts.friendCodeExistsTx.QueryRowContext(ctx, candidate, candidate).Scan(&existing)
		if errors.Is(err, sql.ErrNoRows) {
			return candidate, nil
		}
		if err != nil {
			return "", err
		}
	}
	return "", errors.New("failed to allocate unique friend_code")
}

func allocateUniqueFriendCodeTx(ctx context.Context, tx *sql.Tx, excludedAnonCode string) (string, error) {
	trimmedAnon := strings.TrimSpace(excludedAnonCode)
	for attempt := 0; attempt < 8; attempt++ {
		candidate, err := NewFriendCode()
		if err != nil {
			return "", err
		}
		if trimmedAnon != "" && strings.EqualFold(candidate, trimmedAnon) {
			continue
		}
		var existing int
		err = tx.QueryRowContext(
			ctx,
			`SELECT 1 FROM users WHERE friend_code IS NOT NULL AND friend_code = ?
			 UNION ALL
			 SELECT 1 FROM users WHERE anon_code = ?
			 LIMIT 1`,
			candidate,
			candidate,
		).Scan(&existing)
		if errors.Is(err, sql.ErrNoRows) {
			return candidate, nil
		}
		if err != nil {
			return "", err
		}
	}
	return "", errors.New("failed to allocate unique friend_code")
}

func (s *Store) insertSessionHashConn(ctx context.Context, tokenHash, userID string, now time.Time) error {
	createdAt := FormatTime(now)
	expiresAt := FormatTime(now.Add(sessionTTL))
	_, err := s.stmts.insertSession.ExecContext(ctx, tokenHash, userID, expiresAt, createdAt)
	return err
}

func revokeUserSessionsTx(ctx context.Context, tx *sql.Tx, userID string) error {
	if _, err := tx.ExecContext(
		ctx,
		`UPDATE sessions
		 SET revoked_at = ?
		 WHERE user_id = ? AND revoked_at IS NULL`,
		FormatTime(time.Now()),
		userID,
	); err != nil {
		return err
	}
	if _, err := tx.ExecContext(
		ctx,
		`DELETE FROM web_push_subscriptions WHERE user_id = ?`,
		userID,
	); err != nil {
		return err
	}
	_, err := tx.ExecContext(
		ctx,
		`DELETE FROM passkeys WHERE user_id = ?`,
		userID,
	)
	return err
}

func (s *Store) pruneExpiredSessionsAndPushConn(ctx context.Context, now time.Time) (bool, map[string]int64, error) {
	return s.pruneExpiredSessionsAndPushConnAt(ctx, now, sessionPruneInterval)
}

func (s *Store) pruneExpiredSessionsAndPushConnAt(ctx context.Context, now time.Time, minInterval time.Duration) (bool, map[string]int64, error) {
	if s.txPrunedSessions {
		return false, nil, nil
	}
	nowNano := now.UnixNano()
	lastNano := s.lastSessionPrune.Load()
	if lastNano != 0 && nowNano-lastNano < int64(minInterval) {
		return false, nil, nil
	}
	nowStr := FormatTime(now)
	var deletedPushByUser map[string]int64
	if s.pushSubHydratedExt.Load() != s.externalGen.Load() || s.totalPushSubs.Load() > 0 {
		rows, err := s.stmts.pruneOrphanedSessionWebPushSubsTx.QueryContext(ctx, nowStr)
		if err != nil {
			return false, nil, err
		}
		var prunedUserID string
		dest := [1]any{&prunedUserID}
		destSlice := dest[:]
		for rows.Next() {
			if scanErr := rows.Scan(destSlice...); scanErr != nil {
				_ = rows.Close()
				return false, nil, scanErr
			}
			if prunedUserID != "" {
				if deletedPushByUser == nil {
					deletedPushByUser = make(map[string]int64)
				}
				deletedPushByUser[prunedUserID]++
			}
		}
		rowsErr := rows.Err()
		if closeErr := rows.Close(); closeErr != nil && rowsErr == nil {
			rowsErr = closeErr
		}
		if rowsErr != nil {
			return false, nil, rowsErr
		}
	}
	cutoff := FormatTime(now.Add(-sessionPruneGrace))
	if _, err := s.stmts.pruneExpiredSessionsTx.ExecContext(ctx, cutoff); err != nil {
		return false, nil, err
	}
	if _, err := s.stmts.pruneRevokedSessionsTx.ExecContext(ctx, cutoff); err != nil {
		return false, nil, err
	}
	s.txPrunedSessions = true
	return true, deletedPushByUser, nil
}

func (s *Store) getUserByID(ctx context.Context, runner queryRunner, userID string) (User, error) {
	row := runner.QueryRowContext(
		ctx,
		`SELECT u.id, u.username, u.name, u.role, u.school_id, sch.name, u.anon_code, u.friend_code, u.prefs_json, u.passcode_hash != '', u.status, u.created_at
		 FROM users u
		 LEFT JOIN schools sch ON sch.id = u.school_id
		 WHERE u.id = ?`,
		userID,
	)
	return s.scanUserRow(row)
}

func (s *Store) resolveUser(ctx context.Context, runner queryRunner, usernameOrID string) (User, error) {
	trimmed := strings.TrimSpace(usernameOrID)
	if trimmed == "" {
		return User{}, ErrNotFound
	}
	user, err := s.getUserByID(ctx, runner, trimmed)
	if err == nil || !errors.Is(err, ErrNotFound) {
		return user, err
	}
	normalized := NormalizeUsername(trimmed)
	row := runner.QueryRowContext(
		ctx,
		`SELECT u.id, u.username, u.name, u.role, u.school_id, sch.name, u.anon_code, u.friend_code, u.prefs_json, u.passcode_hash != '', u.status, u.created_at
		 FROM users u
		 LEFT JOIN schools sch ON sch.id = u.school_id
		 WHERE u.username = ?
		 LIMIT 1`,
		normalized,
	)
	return s.scanUserRow(row)
}

func (s *Store) scanUserRow(row *sql.Row) (User, error) {
	var user User
	var schoolID sql.NullString
	var schoolName sql.NullString
	var anonCode sql.NullString
	var friendCode sql.NullString
	var prefsJSON string

	err := row.Scan(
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
	)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, err
	}
	if err := s.hydrateUserFields(&user, schoolID, schoolName, anonCode, friendCode, prefsJSON); err != nil {
		return User{}, err
	}
	return user, nil
}
