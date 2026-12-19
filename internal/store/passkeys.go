package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

const MaxPasskeysPerRP = 10

type PasskeyRecord struct {
	ID   []byte
	JSON []byte
}

func (s *Store) Passkeys(ctx context.Context, userID, rpID string) ([]PasskeyRecord, error) {
	rows, err := s.stmts.listPasskeys.QueryContext(ctx, userID, rpID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var records []PasskeyRecord
	for rows.Next() {
		var record PasskeyRecord
		if err := rows.Scan(&record.ID, &record.JSON); err != nil {
			return nil, err
		}
		records = append(records, record)
	}
	return records, rows.Err()
}

func (s *Store) PasscodeRevision(ctx context.Context, userID string) (string, error) {
	var hash string
	err := s.stmts.passcodeRevision.QueryRowContext(ctx, userID).Scan(&hash)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && hash == "") {
		return "", ErrNotFound
	}
	return hash, err
}

func (s *Store) AddPasskey(ctx context.Context, userID, rpID, passcodeRevision string, record PasskeyRecord) error {
	return s.withWriteConn(ctx, 0, func(ctx context.Context, _ *sql.Conn) error {
		result, err := s.stmts.insertPasskeyTx.ExecContext(
			ctx,
			rpID,
			record.ID,
			record.JSON,
			userID,
			passcodeRevision,
			userID,
			rpID,
			MaxPasskeysPerRP,
		)
		if err != nil {
			return err
		}
		changed, err := result.RowsAffected()
		if err == nil && changed != 1 {
			return ErrValidation
		}
		return err
	})
}

func (s *Store) UpdatePasskey(ctx context.Context, userID, rpID string, previous PasskeyRecord, updatedJSON []byte) error {
	return s.withWriteConn(ctx, 0, func(ctx context.Context, _ *sql.Conn) error {
		result, err := s.stmts.updatePasskeyTx.ExecContext(
			ctx,
			updatedJSON,
			userID,
			rpID,
			previous.ID,
			previous.JSON,
			userID,
		)
		if err != nil {
			return err
		}
		changed, err := result.RowsAffected()
		if err == nil && changed != 1 {
			return ErrValidation
		}
		return err
	})
}

func (s *Store) DeleteUserPasskeys(ctx context.Context, userID string) error {
	trimmedUserID := strings.TrimSpace(userID)
	if trimmedUserID == "" {
		return ErrNotFound
	}
	return s.withWriteConnDomains(ctx, cacheDomainPasscode, 0, func(ctx context.Context, _ *sql.Conn) error {
		var status string
		scanErr := s.stmts.userStatusByIDTx.QueryRowContext(ctx, trimmedUserID).Scan(&status)
		if errors.Is(scanErr, sql.ErrNoRows) {
			return ErrNotFound
		}
		if scanErr != nil {
			return scanErr
		}
		if status == UserStatusDisabled {
			return ErrAccountDisabled
		}
		if _, execErr := s.stmts.deletePasskeysByUserTx.ExecContext(ctx, trimmedUserID); execErr != nil {
			return execErr
		}
		return s.insertAuditLogConnRaw(
			ctx,
			trimmedUserID,
			RoleStudent,
			"passkeys_revoked",
			"user",
			trimmedUserID,
			"{}",
		)
	}, func() {
		s.passcodeGen.Add(1)
	})
}
