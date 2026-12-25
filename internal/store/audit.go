package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"strings"
	"time"
	"unicode/utf8"
	"unsafe"
)

var staticEmptyJSONObject = json.RawMessage{'{', '}'}[:2:2]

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
	if s != nil {
		s.localWritingMask.Or(uint32(cacheDomainAudit))
		s.txWroteAudit = true
	}
	return InsertAuditLogTx(ctx, tx, actorID, actorRole, action, targetType, targetID, detail)
}

func (s *Store) insertAuditLogConnRaw(ctx context.Context, actorID, actorRole, action, targetType, targetID, detailJSON string) error {
	return s.insertAuditLogConnRawAt(ctx, actorID, actorRole, action, targetType, targetID, detailJSON, FormatTime(time.Now()))
}

func (s *Store) insertAuditLogConnValuesAt(
	ctx context.Context,
	actorIDVal, actorRoleVal, actionVal, targetTypeVal, targetIDVal, detailVal, createdAtVal driver.Value,
) error {
	if s != nil {
		s.localWritingMask.Or(uint32(cacheDomainAudit))
		s.txWroteAudit = true
	}
	if s != nil && s.stmts != nil && s.stmts.rawInsertAuditLogConn != nil {
		raw := s.stmts.rawInsertAuditLogConn
		raw.args[0].Value = actorIDVal
		raw.args[1].Value = actorRoleVal
		raw.args[2].Value = actionVal
		raw.args[3].Value = targetTypeVal
		raw.args[4].Value = targetIDVal
		raw.args[5].Value = detailVal
		raw.args[6].Value = createdAtVal
		return raw.execArgs(ctx, 7)
	}
	return s.insertAuditLogConnRawAt(
		ctx,
		driverValueString(actorIDVal),
		driverValueString(actorRoleVal),
		driverValueString(actionVal),
		driverValueString(targetTypeVal),
		driverValueString(targetIDVal),
		driverValueString(detailVal),
		driverValueString(createdAtVal),
	)
}

func (s *Store) insertAuditLogConnRawAt(ctx context.Context, actorID, actorRole, action, targetType, targetID, detailJSON, createdAt string) error {
	if s != nil {
		s.localWritingMask.Or(uint32(cacheDomainAudit))
		s.txWroteAudit = true
	}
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
		raw.args[1].Value = driverValueForRole(actorRole)
		raw.args[2].Value = driverValueForAuditAction(action)
		raw.args[3].Value = driverValueForAuditTarget(targetType)
		raw.args[4].Value = targetID
		raw.args[5].Value = driverValueForDetailJSON(detailJSON)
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

func estimateAuditLogsBytes(items []AuditLog) int {
	total := 64
	for i := range items {
		item := &items[i]
		total += int(unsafe.Sizeof(*item)) +
			len(item.ActorID) + len(item.ActorRole) + len(item.Action) +
			len(item.TargetType) + len(item.TargetID) + len(item.Detail) + len(item.CreatedAt)
	}
	return total
}

func cloneAuditLogs(src []AuditLog) []AuditLog {
	out := cloneSliceNonNil(src)
	totalDetailBytes := 0
	for i := range out {
		totalDetailBytes += len(out[i].Detail)
	}
	if totalDetailBytes == 0 {
		return out
	}
	arena := make([]byte, totalDetailBytes)
	offset := 0
	for i := range out {
		detailLen := len(out[i].Detail)
		if detailLen == 0 {
			continue
		}
		copy(arena[offset:offset+detailLen], out[i].Detail)
		out[i].Detail = arena[offset : offset+detailLen : offset+detailLen]
		offset += detailLen
	}
	return out
}

func (s *Store) ListAuditLogs(ctx context.Context, targetType, targetID string, limit int) ([]AuditLog, error) {
	return s.listAuditLogs(ctx, targetType, targetID, limit, false)
}

func (s *Store) ListAuditLogsView(ctx context.Context, targetType, targetID string, limit int) ([]AuditLog, error) {
	return s.listAuditLogs(ctx, targetType, targetID, limit, true)
}

func (s *Store) listAuditLogs(ctx context.Context, targetType, targetID string, limit int, readOnlyView bool) ([]AuditLog, error) {
	if limit <= 0 {
		limit = 100
	}
	if limit > maxAuditLogLimit {
		limit = maxAuditLogLimit
	}

	extGen, cacheAllowed := s.syncExternalStamp(cacheDomainAudit)
	var snapAuditGen uint64
	cacheKey := auditLogsCacheKey{
		targetType: targetType,
		targetID:   targetID,
		limit:      limit,
	}
	if cacheAllowed && s.readCache != nil {
		snapAuditGen = s.auditGen.Load()
		cached, ok := s.readCache.auditLogsCache.getView(cacheKey, extGen, snapAuditGen, 0, 0)
		if ok {
			if readOnlyView {
				return cached, nil
			}
			return cloneAuditLogs(cached), nil
		}
	}

	var rows *sql.Rows
	var err error
	scanMode := uint8(0)
	if s.stmts != nil {
		switch {
		case targetType != "" && targetID != "":
			scanMode = 3
			rows, err = s.stmts.listAuditLogsByTypeAndID.QueryContext(ctx, targetType, targetID, limit)
		case targetType != "":
			scanMode = 1
			rows, err = s.stmts.listAuditLogsByType.QueryContext(ctx, targetType, limit)
		case targetID != "":
			scanMode = 2
			rows, err = s.stmts.listAuditLogsByTargetID.QueryContext(ctx, targetID, limit)
		default:
			rows, err = s.stmts.listAuditLogsAll.QueryContext(ctx, limit)
		}
	} else {
		conditions := make([]string, 0, 2)
		args := make([]any, 0, 3)
		if targetType != "" && targetID != "" {
			conditions = append(conditions, `+target_type = ?`, `target_id = ?`)
			args = append(args, targetType, targetID)
		} else if targetType != "" {
			conditions = append(conditions, `target_type = ?`)
			args = append(args, targetType)
		} else if targetID != "" {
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

	logs := make([]AuditLog, 0, min(limit, 128))
	var entry AuditLog
	var actorID sql.NullString
	var detailRaw string
	var destBuf [8]any
	var destSlice []any
	switch scanMode {
	case 1:
		entry.TargetType = targetType
		destBuf = [8]any{
			&entry.ID,
			&actorID,
			&entry.ActorRole,
			&entry.Action,
			&entry.TargetID,
			&detailRaw,
			&entry.CreatedAt,
		}
		destSlice = destBuf[:7]
	case 2:
		entry.TargetID = targetID
		destBuf = [8]any{
			&entry.ID,
			&actorID,
			&entry.ActorRole,
			&entry.Action,
			&entry.TargetType,
			&detailRaw,
			&entry.CreatedAt,
		}
		destSlice = destBuf[:7]
	case 3:
		entry.TargetType = targetType
		entry.TargetID = targetID
		destBuf = [8]any{
			&entry.ID,
			&actorID,
			&entry.ActorRole,
			&entry.Action,
			&detailRaw,
			&entry.CreatedAt,
		}
		destSlice = destBuf[:6]
	default:
		destBuf = [8]any{
			&entry.ID,
			&actorID,
			&entry.ActorRole,
			&entry.Action,
			&entry.TargetType,
			&entry.TargetID,
			&detailRaw,
			&entry.CreatedAt,
		}
		destSlice = destBuf[:8]
	}

	type auditDetailSpan struct {
		logIdx int
		start  int
		end    int
	}
	var detailArena []byte
	var detailSpans []auditDetailSpan

	for rows.Next() {
		actorID = sql.NullString{}
		if err := rows.Scan(destSlice...); err != nil {
			return nil, err
		}
		if actorID.Valid {
			entry.ActorID = actorID.String
		} else {
			entry.ActorID = ""
		}
		if detailRaw == "" || detailRaw == "{}" || strings.TrimSpace(detailRaw) == "" {
			entry.Detail = staticEmptyJSONObject
		} else {
			if detailArena == nil {
				detailArena = make([]byte, 0, min(limit, 64)*64)
				detailSpans = make([]auditDetailSpan, 0, min(limit, 64))
			}
			start := len(detailArena)
			detailArena = append(detailArena, detailRaw...)
			detailSpans = append(detailSpans, auditDetailSpan{
				logIdx: len(logs),
				start:  start,
				end:    len(detailArena),
			})
			entry.Detail = nil
		}
		logs = append(logs, entry)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, span := range detailSpans {
		logs[span.logIdx].Detail = detailArena[span.start:span.end:span.end]
	}

	if cacheAllowed && s.readCache != nil {
		sizeBytes := estimateAuditLogsBytes(logs)
		if sizeBytes <= maxAuditLogsEntryBytes && s.canCommitCacheWrite(cacheDomainAudit, extGen, snapAuditGen, &s.auditGen) {
			logs = trimOwnedSlice(logs)
			s.readCache.auditLogsCache.putOwnedSized(cacheKey, extGen, snapAuditGen, 0, 0, logs, sizeBytes, func() bool {
				return s.canCommitCacheWriteLocked(cacheDomainAudit, extGen, snapAuditGen, &s.auditGen)
			})
		}
	}
	if readOnlyView {
		return logs, nil
	}
	return cloneAuditLogs(logs), nil
}

func (s *Store) PruneViewCaseAuditLogsBefore(ctx context.Context, cutoff time.Time, batchLimit int) (int64, error) {
	if batchLimit <= 0 {
		batchLimit = 500
	}
	if batchLimit > 5000 {
		batchLimit = 5000
	}
	cutoffStr := FormatTime(cutoff.UTC())
	var deleted int64
	err := s.withWriteConn(ctx, cacheDomainAudit, func(ctx context.Context, conn *sql.Conn) error {
		deleted = 0
		var res sql.Result
		var execErr error
		if s.stmts != nil && s.stmts.pruneViewCaseAuditLogsTx != nil {
			res, execErr = s.stmts.pruneViewCaseAuditLogsTx.ExecContext(ctx, cutoffStr, batchLimit)
		} else {
			res, execErr = conn.ExecContext(
				ctx,
				`DELETE FROM audit_logs
				 WHERE id IN (
				     SELECT id FROM audit_logs
				     WHERE action = 'view_case' AND created_at < ?
				     ORDER BY created_at ASC, id ASC
				     LIMIT ?
				 )`,
				cutoffStr,
				batchLimit,
			)
		}
		if execErr != nil {
			return execErr
		}
		affected, affErr := res.RowsAffected()
		if affErr != nil {
			return affErr
		}
		if affected == 0 {
			return errNoOpTx
		}
		deleted = affected
		return nil
	})
	if err != nil {
		return 0, err
	}
	return deleted, nil
}
