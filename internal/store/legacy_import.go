package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

type legacyState struct {
	Users map[string]legacyUser `json:"users"`
}

type legacyUser struct {
	ID       string `json:"id"`
	Username string `json:"username"`
	Name     string `json:"name"`
	Token    string `json:"token"`
	PassHash string `json:"pass_hash"`
	Role     string `json:"role"`
	Status   string `json:"status"`
	AnonCode string `json:"anon_code"`
}

func (s *Store) importLegacyState(ctx context.Context) error {
	legacyPath := filepath.Join(s.dataDir, "state.json")
	raw, err := os.ReadFile(legacyPath)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}

	var state legacyState
	if err := json.Unmarshal(raw, &state); err != nil {
		return fmt.Errorf("decode legacy state.json: %w", err)
	}

	userKeys := make([]string, 0, len(state.Users))
	for key := range state.Users {
		userKeys = append(userKeys, key)
	}
	slices.Sort(userKeys)

	now := time.Now().UTC()
	createdAt := FormatTime(now)
	expiresAt := FormatTime(now.Add(sessionTTL))

	if err := s.WithWriteTx(ctx, func(tx *sql.Tx) error {
		importedUsers := 0
		importedSessions := 0

		for _, key := range userKeys {
			entry := state.Users[key]
			userID := strings.TrimSpace(entry.ID)
			if userID == "" {
				userID = strings.TrimSpace(key)
			}
			username := NormalizeUsername(entry.Username)
			if userID == "" || username == "" {
				continue
			}

			role := normalizeLegacyRole(entry.Role)
			status := normalizeLegacyStatus(entry.Status)
			anonCode := strings.TrimSpace(entry.AnonCode)
			if anonCode != "" {
				var existingCode int
				checkErr := tx.QueryRowContext(
					ctx,
					`SELECT 1 FROM users WHERE anon_code = ?
					 UNION ALL
					 SELECT 1 FROM users WHERE friend_code IS NOT NULL AND friend_code = ?
					 LIMIT 1`,
					anonCode,
					anonCode,
				).Scan(&existingCode)
				if checkErr == nil {
					anonCode = ""
				} else if !errors.Is(checkErr, sql.ErrNoRows) {
					return checkErr
				}
			}
			if anonCode == "" {
				var genErr error
				anonCode, genErr = allocateUniqueAnonCodeTx(ctx, tx)
				if genErr != nil {
					return genErr
				}
			}
			friendCode, genErr := allocateUniqueFriendCodeTx(ctx, tx, anonCode)
			if genErr != nil {
				return genErr
			}

			userResult, err := tx.ExecContext(
				ctx,
				`INSERT OR IGNORE INTO users (id, username, name, pass_hash, role, school_id, anon_code, friend_code, prefs_json, status, created_at)
				 VALUES (?, ?, ?, ?, ?, NULL, ?, ?, '{}', ?, ?)`,
				userID, username, entry.Name, entry.PassHash, role, anonCode, friendCode, status, createdAt,
			)
			if err != nil {
				return fmt.Errorf("insert legacy user %s: %w", userID, err)
			}
			rowsAffected, _ := userResult.RowsAffected()
			if rowsAffected > 0 {
				importedUsers++
			}

			if rowsAffected > 0 && status == UserStatusActive {
				if rawToken := strings.TrimSpace(entry.Token); rawToken != "" {
					sessionResult, err := tx.ExecContext(
						ctx,
						`INSERT OR IGNORE INTO sessions (token_hash, user_id, expires_at, revoked_at, created_at)
						 VALUES (?, ?, ?, NULL, ?)`,
						HashToken(rawToken), userID, expiresAt, createdAt,
					)
					if err != nil {
						return fmt.Errorf("insert legacy session for %s: %w", userID, err)
					}
					sessionRows, _ := sessionResult.RowsAffected()
					if sessionRows > 0 {
						importedSessions++
					}
				}
			}
		}

		if importedUsers > 0 || importedSessions > 0 {
			return InsertAuditLogTx(
				ctx,
				tx,
				"",
				"system",
				"legacy_state_imported",
				"system",
				"state.json",
				map[string]int{
					"users":    importedUsers,
					"sessions": importedSessions,
				},
			)
		}
		return nil
	}); err != nil {
		return err
	}

	scrubbedBytes, scrubErr := scrubLegacyStateJSON(raw)
	if scrubErr != nil {
		return scrubErr
	}
	backupPath := legacyPath + ".bak"
	if err := writeScrubbedLegacyBackup(s.dataDir, backupPath, scrubbedBytes); err != nil {
		return err
	}
	if err := os.Remove(legacyPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func scrubLegacyStateJSON(raw []byte) ([]byte, error) {
	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("scrub legacy state.json: %w", err)
	}
	if usersRaw, ok := parsed["users"].(map[string]any); ok {
		for _, entryRaw := range usersRaw {
			if userMap, ok := entryRaw.(map[string]any); ok {
				delete(userMap, "token")
				delete(userMap, "pass_hash")
			}
		}
	}
	encoded, err := json.Marshal(parsed)
	if err != nil {
		return nil, fmt.Errorf("marshal scrubbed legacy state: %w", err)
	}
	return encoded, nil
}

func writeScrubbedLegacyBackup(dataDir, backupPath string, content []byte) error {
	stagedFile, err := os.CreateTemp(dataDir, ".state-bak-*")
	if err != nil {
		return err
	}
	stagedPath := stagedFile.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(stagedPath)
		}
	}()
	if err := stagedFile.Chmod(0o600); err != nil {
		_ = stagedFile.Close()
		return err
	}
	if _, err := stagedFile.Write(content); err != nil {
		_ = stagedFile.Close()
		return err
	}
	if err := stagedFile.Sync(); err != nil {
		_ = stagedFile.Close()
		return err
	}
	if err := stagedFile.Close(); err != nil {
		return err
	}
	if err := os.Rename(stagedPath, backupPath); err != nil {
		return err
	}
	cleanup = false
	return os.Chmod(backupPath, 0o600)
}

func normalizeLegacyRole(raw string) string {
	switch strings.TrimSpace(raw) {
	case RoleStudent, RoleCounselor, RoleSchoolStaff, RoleAdmin:
		return strings.TrimSpace(raw)
	default:
		return RoleStudent
	}
}

func normalizeLegacyStatus(raw string) string {
	if strings.TrimSpace(raw) == UserStatusDisabled {
		return UserStatusDisabled
	}
	return UserStatusActive
}
