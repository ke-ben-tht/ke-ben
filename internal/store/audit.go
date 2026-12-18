package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"time"
	"unicode/utf8"
)

func InsertAuditLogTx(ctx context.Context, tx *sql.Tx, actorID, actorRole, action, targetType, targetID string, detail any) error {
	detailJSON, err := encodeAuditDetail(detail)
	if err != nil {
		return err
	}

	var nullableActor sql.NullString
	if trimmedActor := strings.TrimSpace(actorID); trimmedActor != "" {
		nullableActor = sql.NullString{String: trimmedActor, Valid: true}
	}

	_, err = tx.ExecContext(
		ctx,
		`INSERT INTO audit_logs (actor_id, actor_role, action, target_type, target_id, detail_json, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		nullableActor,
		actorRole,
		action,
		targetType,
		targetID,
		detailJSON,
		FormatTime(time.Now()),
	)
	return err
}

func (s *Store) insertAuditLogTx(ctx context.Context, tx *sql.Tx, actorID, actorRole, action, targetType, targetID string, detail any) error {
	if s == nil || s.stmts == nil || s.stmts.insertAuditLog == nil {
		return InsertAuditLogTx(ctx, tx, actorID, actorRole, action, targetType, targetID, detail)
	}
	detailJSON, err := encodeAuditDetail(detail)
	if err != nil {
		return err
	}

	var nullableActor sql.NullString
	if trimmedActor := strings.TrimSpace(actorID); trimmedActor != "" {
		nullableActor = sql.NullString{String: trimmedActor, Valid: true}
	}

	_, err = tx.StmtContext(ctx, s.stmts.insertAuditLog).ExecContext(
		ctx,
		nullableActor,
		actorRole,
		action,
		targetType,
		targetID,
		detailJSON,
		FormatTime(time.Now()),
	)
	return err
}

func (s *Store) insertAuditLogConn(ctx context.Context, actorID, actorRole, action, targetType, targetID string, detail any) error {
	detailJSON, err := encodeAuditDetail(detail)
	if err != nil {
		return err
	}
	return s.insertAuditLogConnRaw(ctx, actorID, actorRole, action, targetType, targetID, detailJSON)
}

func (s *Store) insertAuditLogConnRaw(ctx context.Context, actorID, actorRole, action, targetType, targetID, detailJSON string) error {
	return s.insertAuditLogConnRawAt(ctx, actorID, actorRole, action, targetType, targetID, detailJSON, FormatTime(time.Now()))
}

func (s *Store) insertAuditLogConnRawAt(ctx context.Context, actorID, actorRole, action, targetType, targetID, detailJSON, createdAt string) error {
	trimmedActor := strings.TrimSpace(actorID)
	if createdAt == "" {
		createdAt = FormatTime(time.Now())
	}
	if s != nil && s.stmts != nil && s.stmts.rawInsertAuditLogConn != nil {
		raw := s.stmts.rawInsertAuditLogConn
		if trimmedActor != "" {
			raw.args[0].Value = trimmedActor
		} else {
			raw.args[0].Value = nil
		}
		raw.args[1].Value = actorRole
		raw.args[2].Value = action
		raw.args[3].Value = targetType
		raw.args[4].Value = targetID
		raw.args[5].Value = detailJSON
		raw.args[6].Value = createdAt
		return raw.execArgs(ctx, 7)
	}
	var nullableActor sql.NullString
	if trimmedActor != "" {
		nullableActor = sql.NullString{String: trimmedActor, Valid: true}
	}
	if s == nil || s.stmts == nil || s.stmts.insertAuditLogConn == nil {
		_, err := s.writeConn.ExecContext(
			ctx,
			`INSERT INTO audit_logs (actor_id, actor_role, action, target_type, target_id, detail_json, created_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?)`,
			nullableActor,
			actorRole,
			action,
			targetType,
			targetID,
			detailJSON,
			createdAt,
		)
		return err
	}
	_, err := s.stmts.insertAuditLogConn.ExecContext(
		ctx,
		nullableActor,
		actorRole,
		action,
		targetType,
		targetID,
		detailJSON,
		createdAt,
	)
	return err
}

func encodeAuditDetail(detail any) (string, error) {
	if detail == nil {
		return "{}", nil
	}
	if raw, ok := detail.(json.RawMessage); ok {
		if trimmed := strings.TrimSpace(string(raw)); trimmed != "" {
			return trimmed, nil
		}
		return "{}", nil
	}
	encoded, err := json.Marshal(detail)
	if err != nil {
		return "", err
	}
	return string(encoded), nil
}

const jsonHexDigitsLower = "0123456789abcdef"

func appendJSONString(dst []byte, raw string) []byte {
	dst = append(dst, '"')
	start := 0
	for index := 0; index < len(raw); {
		currentByte := raw[index]
		if currentByte < utf8.RuneSelf {
			if currentByte >= 0x20 && currentByte != '"' && currentByte != '\\' {
				index++
				continue
			}
			if start < index {
				dst = append(dst, raw[start:index]...)
			}
			switch currentByte {
			case '"', '\\':
				dst = append(dst, '\\', currentByte)
			case '\b':
				dst = append(dst, '\\', 'b')
			case '\f':
				dst = append(dst, '\\', 'f')
			case '\n':
				dst = append(dst, '\\', 'n')
			case '\r':
				dst = append(dst, '\\', 'r')
			case '\t':
				dst = append(dst, '\\', 't')
			default:
				dst = append(dst, '\\', 'u', '0', '0', jsonHexDigitsLower[currentByte>>4], jsonHexDigitsLower[currentByte&0x0f])
			}
			index++
			start = index
			continue
		}
		decodedRune, runeSize := utf8.DecodeRuneInString(raw[index:])
		if decodedRune == utf8.RuneError && runeSize == 1 {
			if start < index {
				dst = append(dst, raw[start:index]...)
			}
			dst = append(dst, `\ufffd`...)
			index += runeSize
			start = index
			continue
		}
		if decodedRune == '\u2028' || decodedRune == '\u2029' {
			if start < index {
				dst = append(dst, raw[start:index]...)
			}
			dst = append(dst, `\u202`...)
			dst = append(dst, jsonHexDigitsLower[decodedRune&0x0f])
			index += runeSize
			start = index
			continue
		}
		index += runeSize
	}
	if start < len(raw) {
		dst = append(dst, raw[start:]...)
	}
	return append(dst, '"')
}

func appendJSONStringArray(dst []byte, values []string) []byte {
	dst = append(dst, '[')
	for index, value := range values {
		if index > 0 {
			dst = append(dst, ',')
		}
		dst = appendJSONString(dst, value)
	}
	dst = append(dst, ']')
	return dst
}

func appendAuditCaseSchoolJSON(dst []byte, caseCode, schoolID string) []byte {
	dst = append(dst, `{"case_code":`...)
	dst = appendJSONString(dst, caseCode)
	dst = append(dst, `,"school_id":`...)
	dst = appendJSONString(dst, schoolID)
	dst = append(dst, '}')
	return dst
}

const maxAuditLogLimit = 500

func (s *Store) ListAuditLogs(ctx context.Context, targetType, targetID string, limit int) ([]AuditLog, error) {
	if limit <= 0 {
		limit = 100
	}
	if limit > maxAuditLogLimit {
		limit = maxAuditLogLimit
	}

	var rows *sql.Rows
	var err error
	if s.stmts != nil {
		switch {
		case targetType != "" && targetID != "":
			rows, err = s.stmts.listAuditLogsByTypeAndID.QueryContext(ctx, targetType, targetID, limit)
		case targetType != "":
			rows, err = s.stmts.listAuditLogsByType.QueryContext(ctx, targetType, limit)
		case targetID != "":
			rows, err = s.stmts.listAuditLogsByTargetID.QueryContext(ctx, targetID, limit)
		default:
			rows, err = s.stmts.listAuditLogsAll.QueryContext(ctx, limit)
		}
	} else {
		conditions := make([]string, 0, 2)
		args := make([]any, 0, 3)
		if targetType != "" {
			conditions = append(conditions, `target_type = ?`)
			args = append(args, targetType)
		}
		if targetID != "" {
			conditions = append(conditions, `target_id = ?`)
			args = append(args, targetID)
		}
		query := `SELECT id, actor_id, actor_role, action, target_type, target_id, detail_json, created_at FROM audit_logs`
		if len(conditions) > 0 {
			query += ` WHERE ` + strings.Join(conditions, ` AND `)
		}
		query += ` ORDER BY id DESC LIMIT ?`
		args = append(args, limit)
		rows, err = s.readerDB().QueryContext(ctx, query, args...)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	logs := make([]AuditLog, 0)
	for rows.Next() {
		var entry AuditLog
		var actorID sql.NullString
		var detailRaw string
		if err := rows.Scan(
			&entry.ID,
			&actorID,
			&entry.ActorRole,
			&entry.Action,
			&entry.TargetType,
			&entry.TargetID,
			&detailRaw,
			&entry.CreatedAt,
		); err != nil {
			return nil, err
		}
		if actorID.Valid {
			entry.ActorID = actorID.String
		}
		if strings.TrimSpace(detailRaw) == "" {
			detailRaw = "{}"
		}
		entry.Detail = json.RawMessage(detailRaw)
		logs = append(logs, entry)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return logs, nil
}
