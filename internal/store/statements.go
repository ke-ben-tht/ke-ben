package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
)

const friendReplyBodySQL = `CASE WHEN parent.recalled_at = '' THEN substr(parent.body, 1, 160) ELSE '' END`

const friendMessagePageSQL = `SELECT m.id, m.friendship_id, m.sender_id, m.body, m.created_at, m.recalled_at,
	 COALESCE(parent.id, ''), COALESCE(parent.sender_id, ''), ` + friendReplyBodySQL + `, COALESCE(parent.recalled_at, '')
	 FROM friend_messages m
	 LEFT JOIN friend_messages parent ON parent.id = m.reply_to_message_id
	   AND parent.friendship_id = m.friendship_id AND m.recalled_at = ''
	 WHERE m.friendship_id = ?`

const insertFriendMessageSQL = `INSERT INTO friend_messages (id, friendship_id, sender_id, body, created_at, reply_to_message_id)
	 VALUES (?, ?, ?, ?, ?, NULLIF(?, ''))`

const listFriendsSQL = `WITH my_friendships AS (
			SELECT f.id, f.requester_id, f.status, f.created_at, f.updated_at,
			       COALESCE(u.friend_code, '') AS peer_friend_code,
			       u.name AS peer_name,
			       u.username AS peer_username,
			       CASE WHEN f.status = ? THEN f.last_message_body ELSE '' END AS last_message_body,
			       CASE WHEN f.status = ? THEN f.last_message_at ELSE '' END AS last_message_at,
			       CASE WHEN f.status = ? THEN f.last_message_recalled ELSE 0 END AS last_message_recalled
			FROM friendships f
			CROSS JOIN users u ON u.id = f.user_high_id
			WHERE f.user_low_id = ? AND u.status = ? AND u.role = ?
			UNION ALL
			SELECT f.id, f.requester_id, f.status, f.created_at, f.updated_at,
			       COALESCE(u.friend_code, '') AS peer_friend_code,
			       u.name AS peer_name,
			       u.username AS peer_username,
			       CASE WHEN f.status = ? THEN f.last_message_body ELSE '' END AS last_message_body,
			       CASE WHEN f.status = ? THEN f.last_message_at ELSE '' END AS last_message_at,
			       CASE WHEN f.status = ? THEN f.last_message_recalled ELSE 0 END AS last_message_recalled
			FROM friendships f
			CROSS JOIN users u ON u.id = f.user_low_id
			WHERE f.user_high_id = ? AND u.status = ? AND u.role = ?
		)
		SELECT id, requester_id, status, created_at, updated_at,
		       peer_friend_code, peer_name, peer_username,
		       last_message_body, last_message_at, last_message_recalled
		FROM my_friendships
		ORDER BY CASE WHEN last_message_at != '' THEN last_message_at ELSE updated_at END DESC,
		         id ASC`

const listWebPushSubsMultiSQL = `SELECT sub.id, sub.user_id, sub.endpoint, sub.p256dh, sub.auth, sub.updated_at, COALESCE(u.prefs_json, '{}')
		 FROM json_each(?) j
		 CROSS JOIN users u ON u.id = j.value
		 CROSS JOIN web_push_subscriptions sub ON sub.user_id = u.id
		 WHERE u.status = ?
		   AND (sub.session_token_hash = '' OR EXISTS (
		       SELECT 1 FROM sessions s
		       WHERE s.token_hash = sub.session_token_hash
		         AND s.user_id = sub.user_id
		         AND s.revoked_at IS NULL
		         AND s.expires_at > ?
		   ))
		 ORDER BY sub.updated_at DESC, sub.id DESC`

const sqlCountActiveAcceptedPair = `SELECT
		(
			(SELECT COUNT(*)
			 FROM friendships f
			 CROSS JOIN users u ON u.id = f.user_high_id
			 WHERE f.user_low_id = ? AND f.status = 'accepted' AND u.status = 'active' AND u.role = 'student') +
			(SELECT COUNT(*)
			 FROM friendships f
			 CROSS JOIN users u ON u.id = f.user_low_id
			 WHERE f.user_high_id = ? AND f.status = 'accepted' AND u.status = 'active' AND u.role = 'student')
		),
		(
			(SELECT COUNT(*)
			 FROM friendships f
			 CROSS JOIN users u ON u.id = f.user_high_id
			 WHERE f.user_low_id = ? AND f.status = 'accepted' AND u.status = 'active' AND u.role = 'student') +
			(SELECT COUNT(*)
			 FROM friendships f
			 CROSS JOIN users u ON u.id = f.user_low_id
			 WHERE f.user_high_id = ? AND f.status = 'accepted' AND u.status = 'active' AND u.role = 'student')
		)`

const sqlCountFriendPairLimits = `SELECT
		(
			(SELECT COUNT(*)
			 FROM friendships f
			 CROSS JOIN users u ON u.id = f.user_high_id
			 WHERE f.user_low_id = ? AND f.status = 'accepted' AND u.status = 'active' AND u.role = 'student') +
			(SELECT COUNT(*)
			 FROM friendships f
			 CROSS JOIN users u ON u.id = f.user_high_id
			 WHERE f.user_low_id = ? AND f.status = 'pending' AND f.requester_id = ? AND u.status = 'active' AND u.role = 'student') +
			(SELECT COUNT(*)
			 FROM friendships f
			 CROSS JOIN users u ON u.id = f.user_low_id
			 WHERE f.user_high_id = ? AND f.status = 'accepted' AND u.status = 'active' AND u.role = 'student') +
			(SELECT COUNT(*)
			 FROM friendships f
			 CROSS JOIN users u ON u.id = f.user_low_id
			 WHERE f.user_high_id = ? AND f.status = 'pending' AND f.requester_id = ? AND u.status = 'active' AND u.role = 'student')
		),
		(
			(SELECT COUNT(*)
			 FROM friendships f
			 CROSS JOIN users u ON u.id = f.user_high_id
			 WHERE f.user_low_id = ? AND f.status = 'pending' AND f.requester_id != ? AND u.status = 'active' AND u.role = 'student') +
			(SELECT COUNT(*)
			 FROM friendships f
			 CROSS JOIN users u ON u.id = f.user_low_id
			 WHERE f.user_high_id = ? AND f.status = 'pending' AND f.requester_id != ? AND u.status = 'active' AND u.role = 'student')
		)`

const rawLookupActiveStudentAndPairSQL = `SELECT u.id, u.username, u.name,
		        f.id, f.requester_id, f.status, f.created_at, f.updated_at,
		        CASE WHEN f.id IS NULL AND u.id != ?1 THEN (
		            (SELECT COUNT(*)
		             FROM friendships fl
		             CROSS JOIN users ul ON ul.id = fl.user_high_id
		             WHERE fl.user_low_id = ?1 AND fl.status = 'accepted' AND ul.status = 'active' AND ul.role = 'student') +
		            (SELECT COUNT(*)
		             FROM friendships fl
		             CROSS JOIN users ul ON ul.id = fl.user_high_id
		             WHERE fl.user_low_id = ?1 AND fl.status = 'pending' AND fl.requester_id = ?1 AND ul.status = 'active' AND ul.role = 'student') +
		            (SELECT COUNT(*)
		             FROM friendships fh
		             CROSS JOIN users uh ON uh.id = fh.user_low_id
		             WHERE fh.user_high_id = ?1 AND fh.status = 'accepted' AND uh.status = 'active' AND uh.role = 'student') +
		            (SELECT COUNT(*)
		             FROM friendships fh
		             CROSS JOIN users uh ON uh.id = fh.user_low_id
		             WHERE fh.user_high_id = ?1 AND fh.status = 'pending' AND fh.requester_id = ?1 AND uh.status = 'active' AND uh.role = 'student')
		        ) ELSE 0 END AS a,
		        CASE WHEN f.id IS NULL AND u.id != ?1 THEN (
		            (SELECT COUNT(*)
		             FROM friendships tl
		             CROSS JOIN users ul ON ul.id = tl.user_high_id
		             WHERE tl.user_low_id = u.id AND tl.status = 'pending' AND tl.requester_id != u.id AND ul.status = 'active' AND ul.role = 'student') +
		            (SELECT COUNT(*)
		             FROM friendships th
		             CROSS JOIN users uh ON uh.id = th.user_low_id
		             WHERE th.user_high_id = u.id AND th.status = 'pending' AND th.requester_id != u.id AND uh.status = 'active' AND uh.role = 'student')
		        ) ELSE 0 END AS b
		 FROM users u
		 LEFT JOIN friendships f
		   ON f.user_low_id = CASE WHEN ?1 < u.id THEN ?1 ELSE u.id END
		  AND f.user_high_id = CASE WHEN ?1 < u.id THEN u.id ELSE ?1 END
		 WHERE u.friend_code IS NOT NULL AND u.friend_code = ?2 AND u.status = 'active' AND u.role = 'student'`

const rawCountActiveAcceptedPairSQL = `SELECT
		(
			(SELECT COUNT(*)
			 FROM friendships f
			 CROSS JOIN users u ON u.id = f.user_high_id
			 WHERE f.user_low_id = ?1 AND f.status = 'accepted' AND u.status = 'active' AND u.role = 'student') +
			(SELECT COUNT(*)
			 FROM friendships f
			 CROSS JOIN users u ON u.id = f.user_low_id
			 WHERE f.user_high_id = ?1 AND f.status = 'accepted' AND u.status = 'active' AND u.role = 'student')
		),
		(
			(SELECT COUNT(*)
			 FROM friendships f
			 CROSS JOIN users u ON u.id = f.user_high_id
			 WHERE f.user_low_id = ?2 AND f.status = 'accepted' AND u.status = 'active' AND u.role = 'student') +
			(SELECT COUNT(*)
			 FROM friendships f
			 CROSS JOIN users u ON u.id = f.user_low_id
			 WHERE f.user_high_id = ?2 AND f.status = 'accepted' AND u.status = 'active' AND u.role = 'student')
		)`

const reconcileFilesSQL = `SELECT ca.case_id, ca.id
				 FROM json_each(?) j
				 CROSS JOIN case_attachments ca ON ca.id = j.value
				 WHERE ca.file_path IS NOT NULL AND ca.file_path != ''`

const reconcileDirsSQL = `SELECT j.value
				 FROM json_each(?) j
				 WHERE EXISTS (
				     SELECT 1 FROM case_attachments ca
				     WHERE ca.case_id = j.value
				       AND ca.file_path IS NOT NULL AND ca.file_path != ''
				 )`

const (
	caseByIDSQL          = caseSelectColumns + ` FROM cases WHERE id = ?`
	counselorCaseByIDSQL = counselorCaseSelectColumns + ` FROM cases c LEFT JOIN users u ON u.id = c.assigned_to WHERE c.id = ?`
	caseMessagesSQL      = `SELECT id, case_id, sender_id, sender_role, body, created_at
		 FROM case_messages
		 WHERE case_id = ?
		 ORDER BY created_at DESC, id DESC
		 LIMIT ?`
	caseAttachmentsSQL = `SELECT id, case_id, sha256_hash, file_path, mime_type, metadata_note, sensitive_under_18, created_at
		 FROM case_attachments
		 WHERE case_id = ?
		 ORDER BY created_at ASC, id ASC
		 LIMIT ?`
	isCounselorAssignedSQL = `SELECT 1 FROM counselor_schools WHERE user_id = ? AND school_id = ?`

	loadFriendshipForActorSQL = `SELECT f.id, f.user_low_id, f.user_high_id, f.requester_id, f.status, f.created_at, f.updated_at, f.last_message_body, f.last_message_at, f.last_message_recalled,
		        COALESCE(u.friend_code, ''), u.name, u.username, u.status, u.role
		 FROM friendships f
		 JOIN users u ON u.id = CASE WHEN f.user_low_id = ? THEN f.user_high_id ELSE f.user_low_id END
		 WHERE f.id = ? AND (f.user_low_id = ? OR f.user_high_id = ?)`
	listFriendMessagesSQL = friendMessagePageSQL + `
		 ORDER BY m.created_at DESC, m.id DESC
		 LIMIT ?`
	lookupFriendMessageAnchorSQL = `SELECT created_at, id
		 FROM friend_messages
		 WHERE friendship_id = ? AND id = ?`
	listFriendMessagesAfterSQL = friendMessagePageSQL + `
		 AND (m.created_at, m.id) > (?, ?)
		 ORDER BY m.created_at ASC, m.id ASC
		 LIMIT ?`
	listFriendMessagesBeforeSQL = friendMessagePageSQL + `
		 AND (m.created_at, m.id) < (?, ?)
		 ORDER BY m.created_at DESC, m.id DESC
		 LIMIT ?`
	listFriendMessageReactionsBatchSQL = `SELECT r.message_id, r.user_id, r.emoji
		 FROM json_each(?) j
		 CROSS JOIN friend_message_reactions r
		   ON r.friendship_id = ? AND r.message_id = j.value`

	counselorCaseKeysSingleSQL = `SELECT rowid, closed_rank, lane_rank, sla_due_at, created_at
		 FROM cases
		 WHERE school_id = ?` + caseTriageOrder + ` LIMIT ?`
	counselorCaseKeysSingleStatusSQL = `SELECT rowid, 0, lane_rank, sla_due_at, created_at
		 FROM cases
		 WHERE school_id = ? AND status = ?` + caseStatusFilteredTriageOrder + ` LIMIT ?`
	counselorCaseKeysSingleLaneSQL = `SELECT rowid, closed_rank, lane_rank, sla_due_at, created_at
		 FROM cases
		 WHERE school_id = ? AND lane_rank = ?` + caseLaneFilteredTriageOrder + ` LIMIT ?`
	counselorCaseKeysSingleLaneStatusSQL = `SELECT rowid, 0, lane_rank, sla_due_at, created_at
		 FROM cases
		 WHERE school_id = ? AND status = ? AND lane_rank = ?` + caseLaneStatusFilteredTriageOrder + ` LIMIT ?`
)

var counselorCasesByRowIDJSONSQL = `SELECT j.key, ` + counselorCaseSelectColumns[len("SELECT"):] + `
		 FROM json_each(?) j
		 CROSS JOIN cases c ON c.rowid = j.value
		 LEFT JOIN users u ON u.id = c.assigned_to`

type rawWriteStatement struct {
	stmt  driver.Stmt
	exec  driver.StmtExecContext
	query driver.StmtQueryContext
	args  [24]driver.NamedValue
	dest  [10]driver.Value
}

var (
	dvRoleStudent             driver.Value = RoleStudent
	dvRoleCounselor           driver.Value = RoleCounselor
	dvRoleSchoolStaff         driver.Value = RoleSchoolStaff
	dvRoleAdmin               driver.Value = RoleAdmin
	dvLaneRed                 driver.Value = LaneRed
	dvLaneOrange              driver.Value = LaneOrange
	dvLaneYellow              driver.Value = LaneYellow
	dvLaneGreen               driver.Value = LaneGreen
	dvUserStatusActive        driver.Value = UserStatusActive
	dvFriendshipStatusPending driver.Value = FriendshipStatusPending
	dvFriendshipStatusAccept  driver.Value = FriendshipStatusAccepted
	dvTargetCase              driver.Value = "case"
	dvTargetFriendship        driver.Value = "friendship"
	dvTargetUser              driver.Value = "user"
	dvTargetSchool            driver.Value = "school"
	dvActionViewCase          driver.Value = "view_case"
	dvActionCaseMsgSent       driver.Value = "case_message_sent"
	dvActionCaseCreated       driver.Value = "case_created"
	dvActionFriendReqSent     driver.Value = "friend_request_sent"
	dvActionFriendReqAccepted driver.Value = "friend_request_accepted"
	dvActionFriendRemoved     driver.Value = "friend_removed"
	dvEmptyJSON               driver.Value = "{}"
	dvAuditAutoAccepted       driver.Value = staticAuditAutoAccepted
	dvEmptyString             driver.Value = ""
	dvSmallInts                            = [8]driver.Value{
		int64(0),
		int64(1),
		int64(2),
		int64(3),
		int64(4),
		int64(5),
		int64(6),
		int64(7),
	}
)

func driverValueForRole(role string) driver.Value {
	switch role {
	case RoleStudent:
		return dvRoleStudent
	case RoleCounselor:
		return dvRoleCounselor
	case RoleSchoolStaff:
		return dvRoleSchoolStaff
	case RoleAdmin:
		return dvRoleAdmin
	default:
		return role
	}
}

func driverValueForLane(lane string) driver.Value {
	switch lane {
	case LaneRed:
		return dvLaneRed
	case LaneOrange:
		return dvLaneOrange
	case LaneYellow:
		return dvLaneYellow
	case LaneGreen:
		return dvLaneGreen
	default:
		return lane
	}
}

func driverValueForAuditAction(action string) driver.Value {
	switch action {
	case "view_case":
		return dvActionViewCase
	case "case_message_sent":
		return dvActionCaseMsgSent
	case "case_created":
		return dvActionCaseCreated
	case "friend_request_sent":
		return dvActionFriendReqSent
	case "friend_request_accepted":
		return dvActionFriendReqAccepted
	case "friend_removed":
		return dvActionFriendRemoved
	default:
		return action
	}
}

func driverValueForAuditTarget(targetType string) driver.Value {
	switch targetType {
	case "case":
		return dvTargetCase
	case "friendship":
		return dvTargetFriendship
	case "user":
		return dvTargetUser
	case "school":
		return dvTargetSchool
	default:
		return targetType
	}
}

func driverValueForDetailJSON(detailJSON string) driver.Value {
	switch detailJSON {
	case "{}":
		return dvEmptyJSON
	case staticAuditAutoAccepted:
		return dvAuditAutoAccepted
	default:
		return detailJSON
	}
}

func driverValueForBoolInt(v bool) driver.Value {
	if v {
		return dvSmallInts[1]
	}
	return dvSmallInts[0]
}

func driverValueForSmallInt(v int) driver.Value {
	if v >= 0 && v < len(dvSmallInts) {
		return dvSmallInts[v]
	}
	return int64(v)
}

func driverValueForString(v string) driver.Value {
	if v == "" {
		return dvEmptyString
	}
	return v
}

func prepareRawWriteStatement(ctx context.Context, prep driver.ConnPrepareContext, sqlText string) (*rawWriteStatement, error) {
	stmt, err := prep.PrepareContext(ctx, sqlText)
	if err != nil {
		return nil, err
	}
	execCtx, okExec := stmt.(driver.StmtExecContext)
	queryCtx, okQuery := stmt.(driver.StmtQueryContext)
	if !okExec && !okQuery {
		_ = stmt.Close()
		return nil, errors.New("sqlite driver stmt missing ExecContext/QueryContext")
	}
	rw := &rawWriteStatement{
		stmt:  stmt,
		exec:  execCtx,
		query: queryCtx,
	}
	for i := range rw.args {
		rw.args[i].Ordinal = i + 1
	}
	return rw, nil
}

func (r *rawWriteStatement) execNoArgs(ctx context.Context) error {
	_, err := r.exec.ExecContext(ctx, nil)
	return err
}

func (r *rawWriteStatement) execArgs(ctx context.Context, count int) error {
	_, err := r.exec.ExecContext(ctx, r.args[:count])
	for i := 0; i < count; i++ {
		r.args[i].Value = nil
	}
	return err
}

func (r *rawWriteStatement) queryContext(ctx context.Context, count int) (driver.Rows, error) {
	rows, err := r.query.QueryContext(ctx, r.args[:count])
	for i := 0; i < count; i++ {
		r.args[i].Value = nil
	}
	return rows, err
}

func (r *rawWriteStatement) queryOne(ctx context.Context, count int, dest []driver.Value) error {
	rows, err := r.queryContext(ctx, count)
	if err != nil {
		return err
	}
	nextErr := rows.Next(dest)
	closeErr := rows.Close()
	if nextErr != nil {
		if nextErr == io.EOF {
			return sql.ErrNoRows
		}
		return nextErr
	}
	return closeErr
}

func (r *rawWriteStatement) clearDest(cols int) {
	for i := 0; i < cols; i++ {
		r.dest[i] = nil
	}
}

func (r *rawWriteStatement) close() error {
	if r == nil || r.stmt == nil {
		return nil
	}
	return r.stmt.Close()
}

type preparedStatements struct {
	authToken                               *sql.Stmt
	loginUser                               *sql.Stmt
	userByID                                *sql.Stmt
	usernameExists                          *sql.Stmt
	lookupValidInviteCode                   *sql.Stmt
	passcodeCheckRead                       *sql.Stmt
	listSchoolsAll                          *sql.Stmt
	listSchoolsSingle                       *sql.Stmt
	caseByID                                *sql.Stmt
	counselorCaseByID                       *sql.Stmt
	caseMessages                            *sql.Stmt
	caseAttachments                         *sql.Stmt
	caseAttachmentCount                     *sql.Stmt
	reconcileFilesRead                      *sql.Stmt
	reconcileDirsRead                       *sql.Stmt
	studentCases                            *sql.Stmt
	counselorSchools                        *sql.Stmt
	counselorSchoolRows                     *sql.Stmt
	isCounselorAssigned                     *sql.Stmt
	schoolExists                            *sql.Stmt
	schoolHeatmap                           *sql.Stmt
	schoolMoodRows                          *sql.Stmt
	listMoodCheckins                        *sql.Stmt
	listWHO5                                *sql.Stmt
	who5WithPreviousForUser                 *sql.Stmt
	counselorCasesSingle                    *sql.Stmt
	counselorCasesSingleStatus              *sql.Stmt
	counselorCasesSingleLane                *sql.Stmt
	counselorCasesSingleLaneStatus          *sql.Stmt
	counselorCasesSingleOffset              *sql.Stmt
	counselorCasesSingleStatusOffset        *sql.Stmt
	counselorCasesSingleLaneOffset          *sql.Stmt
	counselorCasesSingleLaneStatusOffset    *sql.Stmt
	counselorCasesSingleKeyset              *sql.Stmt
	counselorCasesSingleStatusKeyset        *sql.Stmt
	counselorCasesSingleLaneKeyset          *sql.Stmt
	counselorCasesSingleLaneStatusKeyset    *sql.Stmt
	counselorCaseKeysSingle                 *sql.Stmt
	counselorCaseKeysSingleStatus           *sql.Stmt
	counselorCaseKeysSingleLane             *sql.Stmt
	counselorCaseKeysSingleLaneStatus       *sql.Stmt
	counselorCaseKeysSingleKeyset           *sql.Stmt
	counselorCaseKeysSingleStatusKeyset     *sql.Stmt
	counselorCaseKeysSingleLaneKeyset       *sql.Stmt
	counselorCaseKeysSingleLaneStatusKeyset *sql.Stmt
	counselorCaseKeysetAnchor               *sql.Stmt
	counselorCasesByRowIDJSON               *sql.Stmt
	schoolEscalatedCases                    *sql.Stmt
	schoolEscalatedCasesAll                 *sql.Stmt
	recentStudentCaseMessagesRead           *sql.Stmt
	studentCaseMsgSnapshotAndRecentRead     *sql.Stmt
	lookupFriendByCodeWithPair              *sql.Stmt
	lookupFriendshipByPair                  *sql.Stmt
	lookupFriendshipPairMeta                *sql.Stmt
	loadFriendshipForActor                  *sql.Stmt
	listFriends                             *sql.Stmt
	listFriendMessages                      *sql.Stmt
	lookupFriendMessageAnchor               *sql.Stmt
	listFriendMessagesAfter                 *sql.Stmt
	listFriendMessagesBefore                *sql.Stmt
	listFriendMessageReactionsBatch         *sql.Stmt
	listAuditLogsAll                        *sql.Stmt
	listAuditLogsByType                     *sql.Stmt
	listAuditLogsByTargetID                 *sql.Stmt
	listAuditLogsByTypeAndID                *sql.Stmt
	listManagedUsersAll                     *sql.Stmt
	listManagedUsersByRole                  *sql.Stmt
	listManagedUsersBySchoolAndRole         *sql.Stmt
	listManagedUsersSchoolCounselors        *sql.Stmt
	listManagedUsersBySchool                *sql.Stmt
	loadCounselorSchoolMapAll               *sql.Stmt
	loadCounselorSchoolMapScoped            *sql.Stmt
	listSchoolInviteCodesAll                *sql.Stmt
	listSchoolInviteCodesBySchool           *sql.Stmt
	getVAPIDKeys                            *sql.Stmt
	countPushSubsByUser                     *sql.Stmt
	listWebPushSubsSingle                   *sql.Stmt
	listWebPushSubsMulti                    *sql.Stmt
	listCaseStaffWebPushSubs                *sql.Stmt
	listPasskeys                            *sql.Stmt
	passcodeRevision                        *sql.Stmt

	beginImmediate                          *sql.Stmt
	commitTx                                *sql.Stmt
	rollbackTx                              *sql.Stmt
	loginUserVerifyTx                       *sql.Stmt
	insertAuditLogConn                      *sql.Stmt
	insertSession                           *sql.Stmt
	revokeSession                           *sql.Stmt
	pruneExpiredSessionsTx                  *sql.Stmt
	pruneRevokedSessionsTx                  *sql.Stmt
	lookupValidInviteCodeTx                 *sql.Stmt
	incrementInviteCodeUsedTx               *sql.Stmt
	usernameExistsTx                        *sql.Stmt
	anonCodeExistsTx                        *sql.Stmt
	friendCodeExistsTx                      *sql.Stmt
	insertStudentUserTx                     *sql.Stmt
	userByIDTx                              *sql.Stmt
	updateUserPrefsTx                       *sql.Stmt
	passcodeFailureSelectTx                 *sql.Stmt
	passcodeUpdateFailureTx                 *sql.Stmt
	setPasscodeSelectTx                     *sql.Stmt
	setPasscodeUpdateTx                     *sql.Stmt
	verifyPasscodeTx                        *sql.Stmt
	clearPasscodeFailuresTx                 *sql.Stmt
	insertMoodCheckin                       *sql.Stmt
	latestMoodCheckinCreatedAtTx            *sql.Stmt
	recentMoodLevels                        *sql.Stmt
	previousWHO5                            *sql.Stmt
	insertWHO5                              *sql.Stmt
	caseRateCount                           *sql.Stmt
	latestStudentCaseCreatedAtTx            *sql.Stmt
	schoolSLA                               *sql.Stmt
	caseCodeExists                          *sql.Stmt
	insertCase                              *sql.Stmt
	caseByIDTx                              *sql.Stmt
	counselorCaseByIDTx                     *sql.Stmt
	isCounselorAssignedTx                   *sql.Stmt
	resolveSchoolCounselorTx                *sql.Stmt
	caseAttachmentCountTx                   *sql.Stmt
	latestCaseAttachmentCreatedAtTx         *sql.Stmt
	insertCaseMessage                       *sql.Stmt
	latestCaseMessageCreatedAtTx            *sql.Stmt
	recentStudentCaseMessages               *sql.Stmt
	studentCaseMsgSnapshotTx                *sql.Stmt
	touchCaseUpdatedAt                      *sql.Stmt
	touchCaseSensitiveMediaTx               *sql.Stmt
	closeStudentCaseTx                      *sql.Stmt
	reopenStudentCaseTx                     *sql.Stmt
	escalateCaseLaneTx                      *sql.Stmt
	insertCaseAttachmentTx                  *sql.Stmt
	updateCounselorCase                     *sql.Stmt
	lookupActiveStudentAndPairTx            *sql.Stmt
	loadFriendshipForActorTx                *sql.Stmt
	loadFriendshipForMessageWriteTx         *sql.Stmt
	recentFriendMessagesForWriteTx          *sql.Stmt
	loadFriendshipAndMessageForReactionTx   *sql.Stmt
	loadFriendshipAndMessageForRecallTx     *sql.Stmt
	countActiveAcceptedPairTx               *sql.Stmt
	countFriendPairLimitsTx                 *sql.Stmt
	insertFriendshipTx                      *sql.Stmt
	acceptFriendshipTx                      *sql.Stmt
	deleteFriendshipReturningTx             *sql.Stmt
	insertFriendMessage                     *sql.Stmt
	loadFriendMessageReplyTargetTx          *sql.Stmt
	touchFriendshipUpdatedAt                *sql.Stmt
	recallFriendMessageTx                   *sql.Stmt
	deleteFriendMessageReactionsByMessageTx *sql.Stmt
	latestFriendMessageIDTx                 *sql.Stmt
	markFriendshipLastMessageRecalledTx     *sql.Stmt
	upsertFriendMessageReactionTx           *sql.Stmt
	deleteFriendMessageReactionTx           *sql.Stmt
	listFriendMessageReactionsByMessageTx   *sql.Stmt
	insertVAPIDKeysIgnoreTx                 *sql.Stmt
	getVAPIDKeysTx                          *sql.Stmt
	userStatusByIDTx                        *sql.Stmt
	activeSessionByHashAndUserTx            *sql.Stmt
	lookupWebPushEndpointUserTx             *sql.Stmt
	upsertWebPushSubTx                      *sql.Stmt
	pruneWebPushSubsTx                      *sql.Stmt
	pruneOrphanedUserWebPushSubsTx          *sql.Stmt
	countUserWebPushSubsTx                  *sql.Stmt
	deleteWebPushSubTx                      *sql.Stmt
	deleteWebPushSubsBySessionTx            *sql.Stmt
	pruneOrphanedSessionWebPushSubsTx       *sql.Stmt
	deleteWebPushEndpointReturningTx        *sql.Stmt
	listCaseStoredAttachmentIDsTx           *sql.Stmt
	storedAttachmentExistsTx                *sql.Stmt
	caseHasStoredAttachmentsTx              *sql.Stmt
	reconcileFilesTx                        *sql.Stmt
	reconcileDirsTx                         *sql.Stmt
	userAnonCodeByIDTx                      *sql.Stmt
	updateUserAnonCodeTx                    *sql.Stmt
	pruneViewCaseAuditLogsTx                *sql.Stmt
	deleteCaseMessagesByCaseTx              *sql.Stmt
	deleteCaseAttachmentsByCaseTx           *sql.Stmt
	deleteCaseByIDTx                        *sql.Stmt
	insertPasskeyTx                         *sql.Stmt
	updatePasskeyTx                         *sql.Stmt
	deletePasskeysByUserTx                  *sql.Stmt
	dataVersion                             *sql.Stmt

	rawBeginImmediate                *rawWriteStatement
	rawCommitTx                      *rawWriteStatement
	rawRollbackTx                    *rawWriteStatement
	rawSavepoint                     *rawWriteStatement
	rawReleaseSavepoint              *rawWriteStatement
	rawRollbackSavepoint             *rawWriteStatement
	rawInsertAuditLogConn            *rawWriteStatement
	rawInsertMoodCheckin             *rawWriteStatement
	rawInsertCase                    *rawWriteStatement
	rawInsertCaseMessage             *rawWriteStatement
	rawTouchCaseUpdatedAt            *rawWriteStatement
	rawEscalateCaseLaneTx            *rawWriteStatement
	rawInsertFriendshipTx            *rawWriteStatement
	rawAcceptFriendshipTx            *rawWriteStatement
	rawInsertFriendMessage           *rawWriteStatement
	rawTouchFriendshipUpdatedAt      *rawWriteStatement
	rawLookupActiveStudentAndPairTx  *rawWriteStatement
	rawCountActiveAcceptedPairTx     *rawWriteStatement
	rawLoadFriendshipForMessageWrite *rawWriteStatement
	rawRecentFriendMessagesForWrite  *rawWriteStatement
	rawLatestMoodCheckinCreatedAtTx  *rawWriteStatement
}

func prepareStoreStatements(ctx context.Context, readDB *sql.DB, writeConn *sql.Conn) (*preparedStatements, error) {
	stmts := &preparedStatements{}
	var err error

	prepare := func(db *sql.DB, target **sql.Stmt, query string) {
		if err != nil {
			return
		}
		var stmt *sql.Stmt
		stmt, err = db.PrepareContext(ctx, query)
		if err == nil {
			*target = stmt
		}
	}

	prepareConn := func(target **sql.Stmt, query string) {
		if err != nil {
			return
		}
		var stmt *sql.Stmt
		stmt, err = writeConn.PrepareContext(ctx, query)
		if err == nil {
			*target = stmt
		}
	}

	prepare(readDB, &stmts.authToken, `SELECT u.id, u.username, u.name, u.role, u.school_id, sch.name, u.anon_code, u.friend_code, u.prefs_json, u.passcode_hash != '', u.status, u.created_at,
		        s.expires_at, s.revoked_at
		 FROM sessions s
		 JOIN users u ON u.id = s.user_id
		 LEFT JOIN schools sch ON sch.id = u.school_id
		 WHERE s.token_hash = ?`)

	prepare(readDB, &stmts.loginUser, `SELECT u.id, u.username, u.name, u.pass_hash, u.role, u.school_id, sch.name, u.anon_code, u.friend_code, u.prefs_json, u.passcode_hash != '', u.status, u.created_at
		 FROM users u
		 LEFT JOIN schools sch ON sch.id = u.school_id
		 WHERE u.username = ?`)

	prepare(readDB, &stmts.userByID, `SELECT u.id, u.username, u.name, u.role, u.school_id, sch.name, u.anon_code, u.friend_code, u.prefs_json, u.passcode_hash != '', u.status, u.created_at
		 FROM users u
		 LEFT JOIN schools sch ON sch.id = u.school_id
		 WHERE u.id = ?`)

	prepare(readDB, &stmts.usernameExists, `SELECT 1 FROM users WHERE username = ?`)

	prepare(readDB, &stmts.lookupValidInviteCode, `SELECT ic.code, ic.school_id, sch.name, ic.max_uses, ic.used_count, ic.expires_at
		 FROM school_invite_codes ic
		 LEFT JOIN schools sch ON sch.id = ic.school_id
		 WHERE UPPER(ic.code) = UPPER(?)
		 LIMIT 1`)

	prepare(readDB, &stmts.passcodeCheckRead, `SELECT passcode_hash, passcode_failed_attempts, passcode_locked_until, status
		 FROM users
		 WHERE id = ?`)

	prepare(readDB, &stmts.listSchoolsAll, `SELECT id, name, level, sla_orange_mins, sla_yellow_mins, created_at
		 FROM schools
		 ORDER BY name ASC, id ASC
		 LIMIT ?`)

	prepare(readDB, &stmts.listSchoolsSingle, `SELECT id, name, level, sla_orange_mins, sla_yellow_mins, created_at
		 FROM schools
		 WHERE id = ?
		 ORDER BY name ASC, id ASC
		 LIMIT ?`)

	prepare(readDB, &stmts.caseByID, caseByIDSQL)

	prepare(readDB, &stmts.counselorCaseByID, counselorCaseByIDSQL)

	prepare(readDB, &stmts.caseMessages, caseMessagesSQL)

	prepare(readDB, &stmts.caseAttachments, caseAttachmentsSQL)

	prepare(readDB, &stmts.caseAttachmentCount, `SELECT COUNT(*) FROM case_attachments WHERE case_id = ?`)

	prepare(readDB, &stmts.reconcileFilesRead, reconcileFilesSQL)

	prepare(readDB, &stmts.reconcileDirsRead, reconcileDirsSQL)

	prepare(readDB, &stmts.studentCases, caseSelectColumns+` FROM cases WHERE reporter_id = ? ORDER BY created_at DESC, id DESC LIMIT ?`)

	prepare(readDB, &stmts.counselorSchools, `SELECT school_id FROM counselor_schools WHERE user_id = ? ORDER BY school_id ASC`)

	prepare(readDB, &stmts.counselorSchoolRows, `SELECT s.id, s.name, s.level, s.sla_orange_mins, s.sla_yellow_mins, s.created_at
		 FROM schools s
		 JOIN counselor_schools cs ON cs.school_id = s.id
		 WHERE cs.user_id = ?
		 ORDER BY s.name ASC, s.id ASC`)

	prepare(readDB, &stmts.isCounselorAssigned, isCounselorAssignedSQL)

	prepare(readDB, &stmts.schoolExists, `SELECT 1 FROM schools WHERE id = ?`)

	prepare(readDB, &stmts.schoolHeatmap, `SELECT created_at, reporter_id, incident_location, occurred_at, category
		 FROM cases
		 WHERE school_id = ? AND created_at >= ? AND flagged_unreliable = 0`)

	prepare(readDB, &stmts.schoolMoodRows, `SELECT created_at, user_id, mood_level
		 FROM mood_checkins
		 WHERE school_id = ? AND created_at >= ?
		 ORDER BY created_at ASC`)

	prepare(readDB, &stmts.listMoodCheckins, `SELECT id, user_id, school_id, mood_level, context_tag, note, created_at
		 FROM mood_checkins
		 WHERE user_id = ?
		 ORDER BY created_at DESC, rowid DESC
		 LIMIT ?`)

	prepare(readDB, &stmts.listWHO5, `SELECT id, user_id, q1, q2, q3, q4, q5, total_score, created_at
		 FROM who5_assessments
		 WHERE user_id = ?
		 ORDER BY created_at DESC, rowid DESC
		 LIMIT ?`)

	prepare(readDB, &stmts.who5WithPreviousForUser, `WITH current_row AS (
			SELECT id, user_id, q1, q2, q3, q4, q5, total_score, created_at
			FROM who5_assessments
			WHERE id = ? AND user_id = ?
			LIMIT 1
		)
		SELECT 0, id, user_id, q1, q2, q3, q4, q5, total_score, created_at
		FROM current_row
		UNION ALL
		SELECT 1, w.id, w.user_id, w.q1, w.q2, w.q3, w.q4, w.q5, w.total_score, w.created_at
		FROM current_row c
		JOIN who5_assessments w ON w.rowid = (
			SELECT p.rowid
			FROM who5_assessments p
			WHERE p.user_id = c.user_id AND p.created_at < c.created_at AND p.id != c.id
			ORDER BY p.created_at DESC, p.rowid DESC
			LIMIT 1
		)`)

	prepare(readDB, &stmts.counselorCasesSingle, counselorCaseSelectColumns+`
		 FROM cases c
		 LEFT JOIN users u ON u.id = c.assigned_to
		 WHERE c.school_id = ?`+counselorCaseTriageOrder+` LIMIT ?`)

	prepare(readDB, &stmts.counselorCasesSingleStatus, counselorCaseSelectColumns+`
		 FROM cases c
		 LEFT JOIN users u ON u.id = c.assigned_to
		 WHERE c.school_id = ? AND c.status = ?`+counselorCaseStatusFilteredTriageOrder+` LIMIT ?`)

	prepare(readDB, &stmts.counselorCasesSingleLane, counselorCaseSelectColumns+`
		 FROM cases c
		 LEFT JOIN users u ON u.id = c.assigned_to
		 WHERE c.school_id = ? AND c.lane_rank = ?`+counselorCaseLaneFilteredTriageOrder+` LIMIT ?`)

	prepare(readDB, &stmts.counselorCasesSingleLaneStatus, counselorCaseSelectColumns+`
		 FROM cases c
		 LEFT JOIN users u ON u.id = c.assigned_to
		 WHERE c.school_id = ? AND c.status = ? AND c.lane_rank = ?`+counselorCaseLaneStatusFilteredTriageOrder+` LIMIT ?`)

	prepare(readDB, &stmts.counselorCasesSingleOffset, counselorCasesSingleOffsetQuery)
	prepare(readDB, &stmts.counselorCasesSingleStatusOffset, counselorCasesSingleStatusOffsetQuery)
	prepare(readDB, &stmts.counselorCasesSingleLaneOffset, counselorCasesSingleLaneOffsetQuery)
	prepare(readDB, &stmts.counselorCasesSingleLaneStatusOffset, counselorCasesSingleLaneStatusOffsetQuery)

	prepare(readDB, &stmts.counselorCasesSingleKeyset, counselorCasesSingleKeysetQuery)
	prepare(readDB, &stmts.counselorCasesSingleStatusKeyset, counselorCasesSingleStatusKeysetQuery)
	prepare(readDB, &stmts.counselorCasesSingleLaneKeyset, counselorCasesSingleLaneKeysetQuery)
	prepare(readDB, &stmts.counselorCasesSingleLaneStatusKeyset, counselorCasesSingleLaneStatusKeysetQuery)

	prepare(readDB, &stmts.counselorCaseKeysSingle, counselorCaseKeysSingleSQL)

	prepare(readDB, &stmts.counselorCaseKeysSingleStatus, counselorCaseKeysSingleStatusSQL)

	prepare(readDB, &stmts.counselorCaseKeysSingleLane, counselorCaseKeysSingleLaneSQL)

	prepare(readDB, &stmts.counselorCaseKeysSingleKeyset, caseKeysetSingleQuery)
	prepare(readDB, &stmts.counselorCaseKeysSingleStatusKeyset, caseKeysetSingleStatusQuery)
	prepare(readDB, &stmts.counselorCaseKeysSingleLaneKeyset, caseKeysetSingleLaneQuery)
	prepare(readDB, &stmts.counselorCaseKeysSingleLaneStatusKeyset, caseKeysetSingleLaneStatusQuery)
	prepare(readDB, &stmts.counselorCaseKeysetAnchor, caseKeysetAnchorQuery)

	prepare(readDB, &stmts.counselorCaseKeysSingleLaneStatus, counselorCaseKeysSingleLaneStatusSQL)

	prepare(readDB, &stmts.counselorCasesByRowIDJSON, counselorCasesByRowIDJSONSQL)

	prepare(readDB, &stmts.schoolEscalatedCases, caseSelectColumns+`
		 FROM cases
		 WHERE school_id = ? AND escalated_to_school = 1`+caseTriageOrder+` LIMIT ?`)

	prepare(readDB, &stmts.schoolEscalatedCasesAll, caseSelectColumns+`
		 FROM cases
		 WHERE escalated_to_school = 1`+caseTriageOrder+` LIMIT ?`)

	prepare(readDB, &stmts.recentStudentCaseMessagesRead, `SELECT body
		 FROM case_messages
		 WHERE case_id = ? AND sender_role = 'student'
		 ORDER BY created_at DESC, id DESC
		 LIMIT ?`)

	prepare(readDB, &stmts.studentCaseMsgSnapshotAndRecentRead, `SELECT 0, COUNT(*), COALESCE(MAX(rowid), 0), ''
		 FROM case_messages
		 WHERE case_id = ? AND sender_role = 'student'
		 UNION ALL
		 SELECT 1, 0, 0, body
		 FROM (
			SELECT body
			FROM case_messages
			WHERE case_id = ? AND sender_role = 'student'
			ORDER BY created_at DESC, id DESC
			LIMIT ?
		 )`)

	prepare(readDB, &stmts.lookupFriendByCodeWithPair, `SELECT u.id, u.username, u.name, u.friend_code,
		        f.id, f.requester_id, f.status
		 FROM users u
		 LEFT JOIN friendships f
		   ON f.user_low_id = CASE WHEN ? < u.id THEN ? ELSE u.id END
		  AND f.user_high_id = CASE WHEN ? < u.id THEN u.id ELSE ? END
		 WHERE u.friend_code IS NOT NULL AND u.friend_code = ? AND u.status = ? AND u.role = ?`)

	prepare(readDB, &stmts.lookupFriendshipByPair, `SELECT id, requester_id, status
		 FROM friendships
		 WHERE user_low_id = ? AND user_high_id = ?`)

	prepare(readDB, &stmts.lookupFriendshipPairMeta, `SELECT f.user_low_id, f.user_high_id, f.status,
		        ul.status, ul.role, uh.status, uh.role
		 FROM friendships f
		 JOIN users ul ON ul.id = f.user_low_id
		 JOIN users uh ON uh.id = f.user_high_id
		 WHERE f.id = ?`)

	prepare(readDB, &stmts.loadFriendshipForActor, loadFriendshipForActorSQL)

	prepare(readDB, &stmts.listFriends, listFriendsSQL)

	prepare(readDB, &stmts.listFriendMessages, listFriendMessagesSQL)

	prepare(readDB, &stmts.lookupFriendMessageAnchor, lookupFriendMessageAnchorSQL)

	prepare(readDB, &stmts.listFriendMessagesAfter, listFriendMessagesAfterSQL)

	prepare(readDB, &stmts.listFriendMessagesBefore, listFriendMessagesBeforeSQL)

	prepare(readDB, &stmts.listFriendMessageReactionsBatch, listFriendMessageReactionsBatchSQL)

	prepare(readDB, &stmts.listAuditLogsAll, `SELECT id, actor_id, actor_role, action, target_type, target_id, detail_json, created_at
		 FROM audit_logs
		 ORDER BY id DESC
		 LIMIT ?`)

	prepare(readDB, &stmts.listAuditLogsByType, `SELECT id, actor_id, actor_role, action, target_id, detail_json, created_at
		 FROM audit_logs
		 WHERE target_type = ?
		 ORDER BY id DESC
		 LIMIT ?`)

	prepare(readDB, &stmts.listAuditLogsByTargetID, `SELECT id, actor_id, actor_role, action, target_type, detail_json, created_at
		 FROM audit_logs
		 WHERE target_id = ?
		 ORDER BY id DESC
		 LIMIT ?`)

	prepare(readDB, &stmts.listAuditLogsByTypeAndID, `SELECT id, actor_id, actor_role, action, detail_json, created_at
		 FROM audit_logs
		 WHERE +target_type = ? AND target_id = ?
		 ORDER BY id DESC
		 LIMIT ?`)

	prepare(readDB, &stmts.listManagedUsersAll, `SELECT id, username, name, role, school_id, status, created_at FROM (
		SELECT * FROM (
			SELECT id, username, name, role, school_id, status, created_at
			FROM users
			WHERE role = ?
			ORDER BY created_at DESC, id DESC
			LIMIT ?
		)
		UNION ALL
		SELECT * FROM (
			SELECT id, username, name, role, school_id, status, created_at
			FROM users
			WHERE role = ?
			ORDER BY created_at DESC, id DESC
			LIMIT ?
		)
		UNION ALL
		SELECT * FROM (
			SELECT id, username, name, role, school_id, status, created_at
			FROM users
			WHERE role = ?
			ORDER BY created_at DESC, id DESC
			LIMIT ?
		)
		UNION ALL
		SELECT * FROM (
			SELECT id, username, name, role, school_id, status, created_at
			FROM users
			WHERE role = ?
			ORDER BY created_at DESC, id DESC
			LIMIT ?
		)
	)
	ORDER BY CASE WHEN role = ? THEN 1 ELSE 0 END ASC, created_at DESC, id DESC
	LIMIT ?`)

	prepare(readDB, &stmts.listManagedUsersByRole, `SELECT id, username, name, role, school_id, status, created_at
		 FROM users
		 WHERE role = ?
		 ORDER BY created_at DESC, id DESC
		 LIMIT ?`)

	prepare(readDB, &stmts.listManagedUsersBySchoolAndRole, `SELECT id, username, name, role, school_id, status, created_at
		 FROM users
		 WHERE school_id = ? AND role = ?
		 ORDER BY created_at DESC, id DESC
		 LIMIT ?`)

	prepare(readDB, &stmts.listManagedUsersSchoolCounselors, `SELECT id, username, name, role, school_id, status, created_at FROM (
		SELECT * FROM (
			SELECT id, username, name, role, school_id, status, created_at
			FROM users
			WHERE school_id = ? AND role = ?
			ORDER BY created_at DESC, id DESC
			LIMIT ?
		)
		UNION ALL
		SELECT * FROM (
			SELECT u.id, u.username, u.name, u.role, u.school_id, u.status, u.created_at
			FROM counselor_schools cs
			CROSS JOIN users u ON u.id = cs.user_id
			WHERE cs.school_id = ? AND u.role = ? AND (u.school_id IS NULL OR u.school_id != ?)
			ORDER BY u.created_at DESC, u.id DESC
			LIMIT ?
		)
	)
	ORDER BY created_at DESC, id DESC
	LIMIT ?`)

	prepare(readDB, &stmts.listManagedUsersBySchool, `SELECT id, username, name, role, school_id, status, created_at FROM (
		SELECT * FROM (
			SELECT id, username, name, role, school_id, status, created_at
			FROM users
			WHERE school_id = ? AND role = ?
			ORDER BY created_at DESC, id DESC
			LIMIT ?
		)
		UNION ALL
		SELECT * FROM (
			SELECT id, username, name, role, school_id, status, created_at
			FROM users
			WHERE school_id = ? AND role = ?
			ORDER BY created_at DESC, id DESC
			LIMIT ?
		)
		UNION ALL
		SELECT * FROM (
			SELECT id, username, name, role, school_id, status, created_at
			FROM users
			WHERE school_id = ? AND role = ?
			ORDER BY created_at DESC, id DESC
			LIMIT ?
		)
		UNION ALL
		SELECT * FROM (
			SELECT u.id, u.username, u.name, u.role, u.school_id, u.status, u.created_at
			FROM counselor_schools cs
			CROSS JOIN users u ON u.id = cs.user_id
			WHERE cs.school_id = ? AND u.role = ? AND (u.school_id IS NULL OR u.school_id != ?)
			ORDER BY u.created_at DESC, u.id DESC
			LIMIT ?
		)
		UNION ALL
		SELECT * FROM (
			SELECT id, username, name, role, school_id, status, created_at
			FROM users
			WHERE school_id = ? AND role = ?
			ORDER BY created_at DESC, id DESC
			LIMIT ?
		)
	)
	ORDER BY CASE WHEN role = ? THEN 1 ELSE 0 END ASC, created_at DESC, id DESC
	LIMIT ?`)

	prepare(readDB, &stmts.loadCounselorSchoolMapAll, `SELECT cs.user_id, cs.school_id
		 FROM counselor_schools cs
		 WHERE cs.user_id IN (SELECT value FROM json_each(?))
		 ORDER BY cs.user_id ASC, cs.school_id ASC`)

	prepare(readDB, &stmts.loadCounselorSchoolMapScoped, `SELECT cs.user_id, cs.school_id
		 FROM counselor_schools cs
		 WHERE cs.user_id IN (SELECT value FROM json_each(?)) AND cs.school_id = ?
		 ORDER BY cs.user_id ASC, cs.school_id ASC`)

	prepare(readDB, &stmts.listSchoolInviteCodesAll, `SELECT code, school_id, max_uses, used_count, expires_at, created_at
		 FROM school_invite_codes
		 ORDER BY created_at DESC, code ASC
		 LIMIT ?`)

	prepare(readDB, &stmts.listSchoolInviteCodesBySchool, `SELECT code, school_id, max_uses, used_count, expires_at, created_at
		 FROM school_invite_codes
		 WHERE school_id = ?
		 ORDER BY created_at DESC, code ASC
		 LIMIT ?`)

	prepare(readDB, &stmts.getVAPIDKeys, `SELECT public_key, private_key FROM web_push_vapid_keys WHERE id = 1`)

	prepare(readDB, &stmts.countPushSubsByUser, `SELECT user_id, COUNT(*) FROM web_push_subscriptions GROUP BY user_id`)

	prepare(readDB, &stmts.listWebPushSubsSingle, `SELECT sub.id, sub.user_id, sub.endpoint, sub.p256dh, sub.auth, sub.updated_at, COALESCE(u.prefs_json, '{}')
		 FROM web_push_subscriptions sub
		 JOIN users u ON u.id = sub.user_id
		 WHERE u.status = ?
		   AND sub.user_id = ?
		   AND (sub.session_token_hash = '' OR EXISTS (
		       SELECT 1 FROM sessions s
		       WHERE s.token_hash = sub.session_token_hash
		         AND s.user_id = sub.user_id
		         AND s.revoked_at IS NULL
		         AND s.expires_at > ?
		   ))
		 ORDER BY sub.updated_at DESC, sub.id DESC`)

	prepare(readDB, &stmts.listWebPushSubsMulti, listWebPushSubsMultiSQL)

	prepare(readDB, &stmts.listCaseStaffWebPushSubs, `WITH assigned_ok AS MATERIALIZED (
			SELECT u.id, COALESCE(u.prefs_json, '{}') AS prefs_json
			FROM users u
			JOIN counselor_schools cs ON cs.user_id = u.id
			WHERE ? != '' AND u.id = ? AND u.role = 'counselor' AND u.status = 'active' AND cs.school_id = ?
		),
		recipients AS (
			SELECT id, prefs_json FROM assigned_ok
			UNION ALL
			SELECT u.id, COALESCE(u.prefs_json, '{}') AS prefs_json
			FROM counselor_schools cs
			CROSS JOIN users u ON u.id = cs.user_id
			WHERE cs.school_id = ? AND u.role = 'counselor' AND u.status = 'active'
			  AND NOT EXISTS (SELECT 1 FROM assigned_ok)
			UNION ALL
			SELECT u.id, COALESCE(u.prefs_json, '{}') AS prefs_json
			FROM users u
			WHERE ? = 1 AND u.school_id = ? AND u.role = 'school_staff' AND u.status = 'active'
		)
		SELECT sub.id, sub.user_id, sub.endpoint, sub.p256dh, sub.auth, sub.updated_at, r.prefs_json
		FROM recipients r
		JOIN web_push_subscriptions sub ON sub.user_id = r.id
		WHERE (sub.session_token_hash = '' OR EXISTS (
			SELECT 1 FROM sessions s
			WHERE s.token_hash = sub.session_token_hash
			  AND s.user_id = sub.user_id
			  AND s.revoked_at IS NULL
			  AND s.expires_at > ?
		))
		ORDER BY sub.updated_at DESC, sub.id DESC`)

	prepare(readDB, &stmts.listPasskeys, `SELECT credential_id, credential_json FROM passkeys WHERE user_id = ? AND rp_id = ?`)

	prepare(readDB, &stmts.passcodeRevision, `SELECT passcode_hash FROM users WHERE id = ? AND role = 'student' AND status = 'active'`)

	prepareConn(&stmts.beginImmediate, `BEGIN IMMEDIATE`)

	prepareConn(&stmts.commitTx, `COMMIT`)

	prepareConn(&stmts.rollbackTx, `ROLLBACK`)

	prepareConn(&stmts.loginUserVerifyTx, `SELECT pass_hash, status FROM users WHERE id = ?`)

	prepareConn(&stmts.insertAuditLogConn, `INSERT INTO audit_logs (actor_id, actor_role, action, target_type, target_id, detail_json, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`)

	prepareConn(&stmts.insertSession, `INSERT INTO sessions (token_hash, user_id, expires_at, revoked_at, created_at)
		 VALUES (?, ?, ?, NULL, ?)`)

	prepareConn(&stmts.revokeSession, `UPDATE sessions
		 SET revoked_at = ?
		 WHERE token_hash = ? AND revoked_at IS NULL
		 RETURNING user_id`)

	prepareConn(&stmts.pruneExpiredSessionsTx, `DELETE FROM sessions
		 WHERE rowid IN (SELECT rowid FROM sessions WHERE expires_at <= ? LIMIT 500)`)

	prepareConn(&stmts.pruneRevokedSessionsTx, `DELETE FROM sessions
		 WHERE rowid IN (SELECT rowid FROM sessions WHERE revoked_at IS NOT NULL AND revoked_at <= ? LIMIT 500)`)

	prepareConn(&stmts.lookupValidInviteCodeTx, `SELECT ic.code, ic.school_id, sch.name, ic.max_uses, ic.used_count, ic.expires_at
		 FROM school_invite_codes ic
		 LEFT JOIN schools sch ON sch.id = ic.school_id
		 WHERE UPPER(ic.code) = UPPER(?)
		 LIMIT 1`)

	prepareConn(&stmts.incrementInviteCodeUsedTx, `UPDATE school_invite_codes
		 SET used_count = used_count + 1
		 WHERE code = ? AND used_count < max_uses`)

	prepareConn(&stmts.usernameExistsTx, `SELECT 1 FROM users WHERE username = ?`)

	prepareConn(&stmts.anonCodeExistsTx, `SELECT 1 FROM users WHERE anon_code = ?
		 UNION ALL
		 SELECT 1 FROM users WHERE friend_code IS NOT NULL AND friend_code = ?
		 LIMIT 1`)

	prepareConn(&stmts.friendCodeExistsTx, `SELECT 1 FROM users WHERE friend_code IS NOT NULL AND friend_code = ?
		 UNION ALL
		 SELECT 1 FROM users WHERE anon_code = ?
		 LIMIT 1`)

	prepareConn(&stmts.insertStudentUserTx, `INSERT INTO users (id, username, name, pass_hash, role, school_id, anon_code, friend_code, prefs_json, status, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, '{}', ?, ?)`)

	prepareConn(&stmts.userByIDTx, `SELECT u.id, u.username, u.name, u.role, u.school_id, sch.name, u.anon_code, u.friend_code, u.prefs_json, u.passcode_hash != '', u.status, u.created_at
		 FROM users u
		 LEFT JOIN schools sch ON sch.id = u.school_id
		 WHERE u.id = ?`)

	prepareConn(&stmts.updateUserPrefsTx, `UPDATE users SET prefs_json = ? WHERE id = ?`)

	prepareConn(&stmts.passcodeFailureSelectTx, `SELECT passcode_hash, role, status, passcode_failed_attempts, passcode_locked_until
		 FROM users
		 WHERE id = ?`)

	prepareConn(&stmts.passcodeUpdateFailureTx, `UPDATE users
		 SET passcode_failed_attempts = ?, passcode_locked_until = ?
		 WHERE id = ?`)

	prepareConn(&stmts.setPasscodeSelectTx, `SELECT u.id, u.username, u.name, u.role, u.school_id, sch.name, u.anon_code, u.friend_code, u.prefs_json, u.passcode_hash, u.passcode_locked_until, u.status, u.created_at
		 FROM users u
		 LEFT JOIN schools sch ON sch.id = u.school_id
		 WHERE u.id = ?`)

	prepareConn(&stmts.setPasscodeUpdateTx, `UPDATE users
		 SET passcode_hash = ?, passcode_failed_attempts = 0, passcode_locked_until = ''
		 WHERE id = ? AND passcode_hash = ?`)

	prepareConn(&stmts.verifyPasscodeTx, `SELECT passcode_hash, passcode_locked_until, status
		 FROM users
		 WHERE id = ?`)

	prepareConn(&stmts.clearPasscodeFailuresTx, `UPDATE users
		 SET passcode_failed_attempts = 0, passcode_locked_until = ''
		 WHERE id = ?`)

	prepareConn(&stmts.insertMoodCheckin, `INSERT INTO mood_checkins (id, user_id, school_id, mood_level, context_tag, note, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`)

	const sqlLatestMoodCheckinCreatedAt = `SELECT created_at
		 FROM mood_checkins
		 WHERE user_id = ?
		 ORDER BY created_at DESC, rowid DESC
		 LIMIT 1`
	prepareConn(&stmts.latestMoodCheckinCreatedAtTx, sqlLatestMoodCheckinCreatedAt)

	prepareConn(&stmts.recentMoodLevels, `SELECT mood_level, context_tag, created_at
		 FROM mood_checkins
		 WHERE user_id = ?
		 ORDER BY created_at DESC, rowid DESC
		 LIMIT ?`)

	prepareConn(&stmts.previousWHO5, `SELECT q1, q2, q3, q4, q5, total_score, created_at
		 FROM who5_assessments
		 WHERE user_id = ?
		 ORDER BY created_at DESC, rowid DESC
		 LIMIT 1`)

	prepareConn(&stmts.insertWHO5, `INSERT INTO who5_assessments (id, user_id, q1, q2, q3, q4, q5, total_score, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`)

	prepareConn(&stmts.caseRateCount, `SELECT COUNT(*) FROM (
		SELECT 1 FROM audit_logs WHERE actor_id = ? AND action = 'case_created' AND created_at >= ? LIMIT ?
	)`)

	prepareConn(&stmts.latestStudentCaseCreatedAtTx, `SELECT COALESCE(MAX(created_at), '') FROM cases WHERE reporter_id = ?`)

	prepareConn(&stmts.schoolSLA, `SELECT sla_orange_mins, sla_yellow_mins FROM schools WHERE id = ?`)

	prepareConn(&stmts.caseCodeExists, `SELECT 1 FROM cases WHERE case_code = ?`)

	prepareConn(&stmts.insertCase, `INSERT INTO cases (
		id, case_code, school_id, reporter_id, reporter_anon_code, is_witness,
		category, imminent_danger, repeated, sleep_or_school_fear, lane, status,
		assigned_to, escalated_to_school, description, incident_location, occurred_at,
		sla_due_at, resolution_note, flagged_unreliable, has_sensitive_media, created_at, updated_at, closed_at
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULL, 0, ?, ?, ?, ?, '', 0, ?, ?, ?, NULL)`)

	prepareConn(&stmts.caseByIDTx, caseSelectColumns+` FROM cases WHERE id = ?`)

	prepareConn(&stmts.counselorCaseByIDTx, counselorCaseSelectColumns+` FROM cases c LEFT JOIN users u ON u.id = c.assigned_to WHERE c.id = ?`)

	prepareConn(&stmts.isCounselorAssignedTx, `SELECT 1 FROM counselor_schools WHERE user_id = ? AND school_id = ?`)

	prepareConn(&stmts.resolveSchoolCounselorTx, `SELECT COALESCE(NULLIF(trim(u.name), ''), u.username, '')
		 FROM users u
		 JOIN counselor_schools cs ON cs.user_id = u.id
		 WHERE u.id = ? AND u.role = ? AND u.status = ? AND cs.school_id = ?`)

	prepareConn(&stmts.caseAttachmentCountTx, `SELECT COUNT(*) FROM case_attachments WHERE case_id = ?`)

	prepareConn(&stmts.latestCaseAttachmentCreatedAtTx, `SELECT COALESCE(MAX(created_at), '') FROM case_attachments WHERE case_id = ?`)

	prepareConn(&stmts.insertCaseMessage, `INSERT INTO case_messages (id, case_id, sender_id, sender_role, body, created_at)
		 VALUES (?, ?, ?, ?, ?, ?)`)

	prepareConn(&stmts.latestCaseMessageCreatedAtTx, `SELECT COALESCE(MAX(created_at), '') FROM case_messages WHERE case_id = ?`)

	prepareConn(&stmts.recentStudentCaseMessages, `SELECT body
		 FROM case_messages
		 WHERE case_id = ? AND sender_role = 'student'
		 ORDER BY created_at DESC, id DESC
		 LIMIT ?`)

	prepareConn(&stmts.studentCaseMsgSnapshotTx, `SELECT COUNT(*), COALESCE(MAX(rowid), 0)
		 FROM case_messages
		 WHERE case_id = ? AND sender_role = 'student'`)

	prepareConn(&stmts.touchCaseUpdatedAt, `UPDATE cases SET updated_at = ? WHERE id = ?`)

	prepareConn(&stmts.touchCaseSensitiveMediaTx, `UPDATE cases SET updated_at = ?, has_sensitive_media = 1 WHERE id = ?`)

	prepareConn(&stmts.closeStudentCaseTx, `UPDATE cases
		 SET status = ?, sla_due_at = '', resolution_note = ?, updated_at = ?, closed_at = ?
		 WHERE id = ?`)

	prepareConn(&stmts.reopenStudentCaseTx, `UPDATE cases
		 SET status = ?, lane = ?, imminent_danger = ?, repeated = 1, sla_due_at = ?,
		     assigned_to = ?, resolution_note = '', updated_at = ?, closed_at = NULL,
		     has_sensitive_media = CASE WHEN ? = 1 THEN 1 ELSE has_sensitive_media END
		 WHERE id = ?`)

	prepareConn(&stmts.escalateCaseLaneTx, `UPDATE cases
		 SET lane = ?, sla_due_at = ?, updated_at = ?,
		     has_sensitive_media = CASE WHEN ? = 1 THEN 1 ELSE has_sensitive_media END
		 WHERE id = ?`)

	prepareConn(&stmts.insertCaseAttachmentTx, `INSERT INTO case_attachments (id, case_id, sha256_hash, file_path, mime_type, metadata_note, sensitive_under_18, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`)

	prepareConn(&stmts.updateCounselorCase, `UPDATE cases
		 SET status = ?, lane = ?, sla_due_at = ?, assigned_to = ?,
		     resolution_note = ?, flagged_unreliable = ?, escalated_to_school = ?,
		     updated_at = ?, closed_at = ?
		 WHERE id = ?`)

	prepareConn(&stmts.lookupActiveStudentAndPairTx, `SELECT u.id, u.username, u.name, u.friend_code,
		        f.id, f.requester_id, f.status, f.created_at, f.updated_at
		 FROM users u
		 LEFT JOIN friendships f
		   ON f.user_low_id = CASE WHEN ? < u.id THEN ? ELSE u.id END
		  AND f.user_high_id = CASE WHEN ? < u.id THEN u.id ELSE ? END
		 WHERE u.friend_code IS NOT NULL AND u.friend_code = ? AND u.status = ? AND u.role = ?`)

	prepareConn(&stmts.loadFriendshipForActorTx, `SELECT f.id, f.user_low_id, f.user_high_id, f.requester_id, f.status, f.created_at, f.updated_at, f.last_message_body, f.last_message_at, f.last_message_recalled,
		        COALESCE(u.friend_code, ''), u.name, u.username, u.status, u.role
		 FROM friendships f
		 JOIN users u ON u.id = CASE WHEN f.user_low_id = ? THEN f.user_high_id ELSE f.user_low_id END
		 WHERE f.id = ? AND (f.user_low_id = ? OR f.user_high_id = ?)`)

	const sqlLoadFriendshipForMessageWrite = `SELECT f.id, f.user_low_id, f.user_high_id, f.status, f.updated_at, f.last_message_at,
		        u.status, u.role
		 FROM friendships f
		 JOIN users u ON u.id = CASE WHEN f.user_low_id = ? THEN f.user_high_id ELSE f.user_low_id END
		 WHERE f.id = ? AND (f.user_low_id = ? OR f.user_high_id = ?)`
	prepareConn(&stmts.loadFriendshipForMessageWriteTx, sqlLoadFriendshipForMessageWrite)

	prepareConn(&stmts.loadFriendshipAndMessageForReactionTx, `SELECT f.id, f.user_low_id, f.user_high_id, f.status,
		        u.status, u.role,
		        CASE WHEN fm.id IS NOT NULL THEN 1 ELSE 0 END,
		        COALESCE(fm.recalled_at, '')
		 FROM friendships f
		 JOIN users u ON u.id = CASE WHEN f.user_low_id = ? THEN f.user_high_id ELSE f.user_low_id END
		 LEFT JOIN friend_messages fm ON fm.id = ? AND fm.friendship_id = f.id
		 WHERE f.id = ? AND (f.user_low_id = ? OR f.user_high_id = ?)`)

	prepareConn(&stmts.loadFriendshipAndMessageForRecallTx, `SELECT f.id, f.user_low_id, f.user_high_id, f.status, f.updated_at,
		        u.status, u.role,
		        COALESCE(fm.id, ''), COALESCE(fm.sender_id, ''), COALESCE(fm.created_at, ''), COALESCE(fm.recalled_at, '')
		 FROM friendships f
		 JOIN users u ON u.id = CASE WHEN f.user_low_id = ? THEN f.user_high_id ELSE f.user_low_id END
		 LEFT JOIN friend_messages fm ON fm.id = ? AND fm.friendship_id = f.id
		 WHERE f.id = ? AND (f.user_low_id = ? OR f.user_high_id = ?)`)

	prepareConn(&stmts.countActiveAcceptedPairTx, sqlCountActiveAcceptedPair)

	prepareConn(&stmts.countFriendPairLimitsTx, sqlCountFriendPairLimits)

	prepareConn(&stmts.insertFriendshipTx, `INSERT INTO friendships (id, user_low_id, user_high_id, requester_id, status, created_at, updated_at, accepted_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, NULL)`)

	prepareConn(&stmts.acceptFriendshipTx, `UPDATE friendships
		 SET status = ?, updated_at = ?, accepted_at = ?
		 WHERE id = ?`)

	prepareConn(&stmts.deleteFriendshipReturningTx, `DELETE FROM friendships
		 WHERE id = ? AND (user_low_id = ? OR user_high_id = ?)
		 RETURNING user_low_id, user_high_id`)

	prepareConn(&stmts.insertFriendMessage, insertFriendMessageSQL)
	prepareConn(&stmts.loadFriendMessageReplyTargetTx, `SELECT u.name, u.username, `+friendReplyBodySQL+`
		 FROM friend_messages parent JOIN users u ON u.id = parent.sender_id
		 WHERE parent.friendship_id = ? AND parent.id = ? AND parent.recalled_at = ''`)

	const sqlRecentFriendMessagesForWrite = `SELECT body
		 FROM friend_messages
		 WHERE friendship_id = ? AND sender_id = ? AND recalled_at = '' AND created_at >= ?
		 ORDER BY created_at DESC, id DESC
		 LIMIT ?`
	prepareConn(&stmts.recentFriendMessagesForWriteTx, sqlRecentFriendMessagesForWrite)

	prepareConn(&stmts.touchFriendshipUpdatedAt, `UPDATE friendships
		 SET updated_at = ?, last_message_body = ?, last_message_at = ?, last_message_recalled = 0
		 WHERE id = ?`)

	prepareConn(&stmts.recallFriendMessageTx, `UPDATE friend_messages
		 SET body = '', recalled_at = ?
		 WHERE id = ? AND friendship_id = ? AND sender_id = ? AND recalled_at = ''`)

	prepareConn(&stmts.deleteFriendMessageReactionsByMessageTx, `DELETE FROM friend_message_reactions
		 WHERE message_id = ?`)

	prepareConn(&stmts.latestFriendMessageIDTx, `SELECT id
		 FROM friend_messages
		 WHERE friendship_id = ?
		 ORDER BY created_at DESC, id DESC
		 LIMIT 1`)

	prepareConn(&stmts.markFriendshipLastMessageRecalledTx, `UPDATE friendships
		 SET updated_at = ?, last_message_body = '', last_message_recalled = 1
		 WHERE id = ?`)

	prepareConn(&stmts.upsertFriendMessageReactionTx, `INSERT INTO friend_message_reactions (message_id, friendship_id, user_id, emoji, created_at)
		 VALUES (?, ?, ?, ?, ?)
		 ON CONFLICT(message_id, user_id) DO UPDATE SET emoji = excluded.emoji, created_at = excluded.created_at`)

	prepareConn(&stmts.deleteFriendMessageReactionTx, `DELETE FROM friend_message_reactions
		 WHERE message_id = ? AND user_id = ?`)

	prepareConn(&stmts.listFriendMessageReactionsByMessageTx, `SELECT user_id, emoji
		 FROM friend_message_reactions
		 WHERE message_id = ?`)

	prepareConn(&stmts.insertVAPIDKeysIgnoreTx, `INSERT OR IGNORE INTO web_push_vapid_keys (id, public_key, private_key, created_at)
		 VALUES (1, ?, ?, ?)`)

	prepareConn(&stmts.getVAPIDKeysTx, `SELECT public_key, private_key FROM web_push_vapid_keys WHERE id = 1`)

	prepareConn(&stmts.userStatusByIDTx, `SELECT status FROM users WHERE id = ?`)

	prepareConn(&stmts.activeSessionByHashAndUserTx, `SELECT 1 FROM sessions WHERE token_hash = ? AND user_id = ? AND revoked_at IS NULL AND expires_at > ? LIMIT 1`)

	prepareConn(&stmts.lookupWebPushEndpointUserTx, `SELECT user_id FROM web_push_subscriptions WHERE endpoint = ?`)

	prepareConn(&stmts.upsertWebPushSubTx, `INSERT INTO web_push_subscriptions (id, user_id, endpoint, p256dh, auth, user_agent, session_token_hash, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(endpoint) DO UPDATE SET
		     user_id = excluded.user_id,
		     p256dh = excluded.p256dh,
		     auth = excluded.auth,
		     user_agent = excluded.user_agent,
		     session_token_hash = excluded.session_token_hash,
		     updated_at = excluded.updated_at
		 RETURNING id, user_id, endpoint, p256dh, auth, user_agent, created_at, updated_at`)

	prepareConn(&stmts.pruneWebPushSubsTx, `DELETE FROM web_push_subscriptions
		 WHERE user_id = ?
		   AND endpoint != ?
		   AND id NOT IN (
		       SELECT id FROM web_push_subscriptions
		       WHERE user_id = ?
		         AND endpoint != ?
		       ORDER BY updated_at DESC, id DESC
		       LIMIT ?
		   )`)

	prepareConn(&stmts.pruneOrphanedUserWebPushSubsTx, `DELETE FROM web_push_subscriptions
		 WHERE user_id = ?
		   AND session_token_hash != ''
		   AND NOT EXISTS (
		       SELECT 1 FROM sessions s
		       WHERE s.token_hash = web_push_subscriptions.session_token_hash
		         AND s.user_id = web_push_subscriptions.user_id
		         AND s.revoked_at IS NULL
		         AND s.expires_at > ?
		   )`)

	prepareConn(&stmts.countUserWebPushSubsTx, `SELECT COUNT(*) FROM web_push_subscriptions WHERE user_id = ?`)

	prepareConn(&stmts.deleteWebPushSubTx, `DELETE FROM web_push_subscriptions WHERE user_id = ? AND endpoint = ?`)

	prepareConn(&stmts.deleteWebPushSubsBySessionTx, `DELETE FROM web_push_subscriptions
		 WHERE user_id = ? AND session_token_hash = ? AND session_token_hash != ''`)

	prepareConn(&stmts.pruneOrphanedSessionWebPushSubsTx, `DELETE FROM web_push_subscriptions
		 WHERE rowid IN (
		       SELECT sub.rowid
		       FROM web_push_subscriptions sub
		       WHERE sub.session_token_hash != ''
		         AND NOT EXISTS (
		             SELECT 1 FROM sessions s
		             WHERE s.token_hash = sub.session_token_hash
		               AND s.user_id = sub.user_id
		               AND s.revoked_at IS NULL
		               AND s.expires_at > ?
		         )
		       LIMIT 500
		   )
		 RETURNING user_id`)

	prepareConn(&stmts.deleteWebPushEndpointReturningTx, `DELETE FROM web_push_subscriptions WHERE endpoint = ? RETURNING user_id`)

	prepareConn(&stmts.listCaseStoredAttachmentIDsTx, `SELECT id FROM case_attachments WHERE case_id = ? AND file_path IS NOT NULL AND file_path != ''`)

	prepareConn(&stmts.storedAttachmentExistsTx, `SELECT 1 FROM case_attachments WHERE case_id = ? AND id = ? AND file_path IS NOT NULL AND file_path != '' LIMIT 1`)

	prepareConn(&stmts.caseHasStoredAttachmentsTx, `SELECT 1 FROM case_attachments WHERE case_id = ? AND file_path IS NOT NULL AND file_path != '' LIMIT 1`)

	prepareConn(&stmts.reconcileFilesTx, reconcileFilesSQL)

	prepareConn(&stmts.reconcileDirsTx, reconcileDirsSQL)

	prepareConn(&stmts.userAnonCodeByIDTx, `SELECT anon_code FROM users WHERE id = ?`)

	prepareConn(&stmts.updateUserAnonCodeTx, `UPDATE users SET anon_code = ? WHERE id = ?`)

	prepareConn(&stmts.pruneViewCaseAuditLogsTx, `DELETE FROM audit_logs
		 WHERE id IN (
		     SELECT id FROM audit_logs
		     WHERE action = 'view_case' AND created_at < ?
		     ORDER BY created_at ASC, id ASC
		     LIMIT ?
		 )`)

	prepareConn(&stmts.deleteCaseMessagesByCaseTx, `DELETE FROM case_messages WHERE case_id = ?`)

	prepareConn(&stmts.deleteCaseAttachmentsByCaseTx, `DELETE FROM case_attachments WHERE case_id = ?`)

	prepareConn(&stmts.deleteCaseByIDTx, `DELETE FROM cases WHERE id = ?`)

	prepareConn(&stmts.insertPasskeyTx, `INSERT INTO passkeys (user_id, rp_id, credential_id, credential_json)
		 SELECT id, ?, ?, ? FROM users
		 WHERE id = ? AND role = 'student' AND status = 'active' AND passcode_hash = ? AND passcode_hash != ''
		   AND (SELECT count(*) FROM passkeys WHERE user_id = ? AND rp_id = ?) < ?
		 ON CONFLICT(rp_id, credential_id) DO NOTHING`)

	prepareConn(&stmts.updatePasskeyTx, `UPDATE passkeys SET credential_json = ?
		 WHERE user_id = ? AND rp_id = ? AND credential_id = ? AND credential_json = ?
		   AND EXISTS (SELECT 1 FROM users WHERE id = ? AND status = 'active')`)

	prepareConn(&stmts.deletePasskeysByUserTx, `DELETE FROM passkeys WHERE user_id = ?`)

	prepareConn(&stmts.dataVersion, `PRAGMA data_version`)

	if err == nil && writeConn != nil {
		err = writeConn.Raw(func(driverConn any) error {
			prep, ok := driverConn.(driver.ConnPrepareContext)
			if !ok {
				return nil
			}
			prepRaw := func(target **rawWriteStatement, query string) error {
				rw, rwErr := prepareRawWriteStatement(ctx, prep, query)
				if rwErr != nil {
					return rwErr
				}
				*target = rw
				return nil
			}
			for _, spec := range []struct {
				target **rawWriteStatement
				query  string
			}{
				{&stmts.rawBeginImmediate, `BEGIN IMMEDIATE`},
				{&stmts.rawCommitTx, `COMMIT`},
				{&stmts.rawRollbackTx, `ROLLBACK`},
				{&stmts.rawSavepoint, `SAVEPOINT keben_batch`},
				{&stmts.rawReleaseSavepoint, `RELEASE SAVEPOINT keben_batch`},
				{&stmts.rawRollbackSavepoint, `ROLLBACK TO SAVEPOINT keben_batch`},
				{&stmts.rawInsertAuditLogConn, `INSERT INTO audit_logs (actor_id, actor_role, action, target_type, target_id, detail_json, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`},
				{&stmts.rawInsertMoodCheckin, `INSERT INTO mood_checkins (id, user_id, school_id, mood_level, context_tag, note, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`},
				{&stmts.rawInsertCase, `INSERT INTO cases (
		id, case_code, school_id, reporter_id, reporter_anon_code, is_witness,
		category, imminent_danger, repeated, sleep_or_school_fear, lane, status,
		assigned_to, escalated_to_school, description, incident_location, occurred_at,
		sla_due_at, resolution_note, flagged_unreliable, has_sensitive_media, created_at, updated_at, closed_at
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULL, 0, ?, ?, ?, ?, '', 0, ?, ?, ?, NULL)`},
				{&stmts.rawInsertCaseMessage, `INSERT INTO case_messages (id, case_id, sender_id, sender_role, body, created_at) VALUES (?, ?, ?, ?, ?, ?)`},
				{&stmts.rawTouchCaseUpdatedAt, `UPDATE cases SET updated_at = ? WHERE id = ?`},
				{&stmts.rawEscalateCaseLaneTx, `UPDATE cases SET lane = ?, sla_due_at = ?, updated_at = ?, has_sensitive_media = CASE WHEN ? = 1 THEN 1 ELSE has_sensitive_media END WHERE id = ?`},
				{&stmts.rawInsertFriendshipTx, `INSERT INTO friendships (id, user_low_id, user_high_id, requester_id, status, created_at, updated_at, accepted_at) VALUES (?1, ?2, ?3, ?4, 'pending', ?5, ?5, NULL)`},
				{&stmts.rawAcceptFriendshipTx, `UPDATE friendships SET status = ?, updated_at = ?, accepted_at = ? WHERE id = ?`},
				{&stmts.rawInsertFriendMessage, insertFriendMessageSQL},
				{&stmts.rawTouchFriendshipUpdatedAt, `UPDATE friendships SET updated_at = ?, last_message_body = ?, last_message_at = ?, last_message_recalled = 0 WHERE id = ?`},
				{&stmts.rawLookupActiveStudentAndPairTx, rawLookupActiveStudentAndPairSQL},
				{&stmts.rawCountActiveAcceptedPairTx, rawCountActiveAcceptedPairSQL},
				{&stmts.rawLoadFriendshipForMessageWrite, `SELECT f.id, f.user_low_id, f.user_high_id, f.status, f.updated_at, f.last_message_at,
		        u.status, u.role
		 FROM friendships f
		 JOIN users u ON u.id = CASE WHEN f.user_low_id = ?1 THEN f.user_high_id ELSE f.user_low_id END
		 WHERE f.id = ?2 AND (f.user_low_id = ?1 OR f.user_high_id = ?1)`},
				{&stmts.rawRecentFriendMessagesForWrite, sqlRecentFriendMessagesForWrite},
				{&stmts.rawLatestMoodCheckinCreatedAtTx, sqlLatestMoodCheckinCreatedAt},
			} {
				if rawErr := prepRaw(spec.target, spec.query); rawErr != nil {
					return rawErr
				}
			}
			return nil
		})
	}

	if err != nil {
		_ = stmts.Close()
		return nil, err
	}
	return stmts, nil
}

func (ps *preparedStatements) Close() error {
	if ps == nil {
		return nil
	}
	all := []*sql.Stmt{
		ps.authToken,
		ps.loginUser,
		ps.userByID,
		ps.usernameExists,
		ps.lookupValidInviteCode,
		ps.passcodeCheckRead,
		ps.listSchoolsAll,
		ps.listSchoolsSingle,
		ps.caseByID,
		ps.counselorCaseByID,
		ps.caseMessages,
		ps.caseAttachments,
		ps.caseAttachmentCount,
		ps.reconcileFilesRead,
		ps.reconcileDirsRead,
		ps.studentCases,
		ps.counselorSchools,
		ps.counselorSchoolRows,
		ps.isCounselorAssigned,
		ps.schoolExists,
		ps.schoolHeatmap,
		ps.schoolMoodRows,
		ps.listMoodCheckins,
		ps.listWHO5,
		ps.who5WithPreviousForUser,
		ps.counselorCasesSingle,
		ps.counselorCasesSingleStatus,
		ps.counselorCasesSingleLane,
		ps.counselorCasesSingleLaneStatus,
		ps.counselorCasesSingleOffset,
		ps.counselorCasesSingleStatusOffset,
		ps.counselorCasesSingleLaneOffset,
		ps.counselorCasesSingleLaneStatusOffset,
		ps.counselorCasesSingleKeyset,
		ps.counselorCasesSingleStatusKeyset,
		ps.counselorCasesSingleLaneKeyset,
		ps.counselorCasesSingleLaneStatusKeyset,
		ps.counselorCaseKeysSingle,
		ps.counselorCaseKeysSingleStatus,
		ps.counselorCaseKeysSingleLane,
		ps.counselorCaseKeysSingleLaneStatus,
		ps.counselorCaseKeysSingleKeyset,
		ps.counselorCaseKeysSingleStatusKeyset,
		ps.counselorCaseKeysSingleLaneKeyset,
		ps.counselorCaseKeysSingleLaneStatusKeyset,
		ps.counselorCaseKeysetAnchor,
		ps.counselorCasesByRowIDJSON,
		ps.schoolEscalatedCases,
		ps.schoolEscalatedCasesAll,
		ps.recentStudentCaseMessagesRead,
		ps.studentCaseMsgSnapshotAndRecentRead,
		ps.lookupFriendByCodeWithPair,
		ps.lookupFriendshipByPair,
		ps.lookupFriendshipPairMeta,
		ps.loadFriendshipForActor,
		ps.listFriends,
		ps.listFriendMessages,
		ps.lookupFriendMessageAnchor,
		ps.listFriendMessagesAfter,
		ps.listFriendMessagesBefore,
		ps.listFriendMessageReactionsBatch,
		ps.listAuditLogsAll,
		ps.listAuditLogsByType,
		ps.listAuditLogsByTargetID,
		ps.listAuditLogsByTypeAndID,
		ps.listManagedUsersAll,
		ps.listManagedUsersByRole,
		ps.listManagedUsersBySchoolAndRole,
		ps.listManagedUsersSchoolCounselors,
		ps.listManagedUsersBySchool,
		ps.loadCounselorSchoolMapAll,
		ps.loadCounselorSchoolMapScoped,
		ps.listSchoolInviteCodesAll,
		ps.listSchoolInviteCodesBySchool,
		ps.getVAPIDKeys,
		ps.countPushSubsByUser,
		ps.listWebPushSubsSingle,
		ps.listWebPushSubsMulti,
		ps.listCaseStaffWebPushSubs,
		ps.listPasskeys,
		ps.passcodeRevision,
		ps.beginImmediate,
		ps.commitTx,
		ps.rollbackTx,
		ps.loginUserVerifyTx,
		ps.insertAuditLogConn,
		ps.insertSession,
		ps.revokeSession,
		ps.pruneExpiredSessionsTx,
		ps.pruneRevokedSessionsTx,
		ps.lookupValidInviteCodeTx,
		ps.incrementInviteCodeUsedTx,
		ps.usernameExistsTx,
		ps.anonCodeExistsTx,
		ps.friendCodeExistsTx,
		ps.insertStudentUserTx,
		ps.userByIDTx,
		ps.updateUserPrefsTx,
		ps.passcodeFailureSelectTx,
		ps.passcodeUpdateFailureTx,
		ps.setPasscodeSelectTx,
		ps.setPasscodeUpdateTx,
		ps.verifyPasscodeTx,
		ps.clearPasscodeFailuresTx,
		ps.insertMoodCheckin,
		ps.latestMoodCheckinCreatedAtTx,
		ps.recentMoodLevels,
		ps.previousWHO5,
		ps.insertWHO5,
		ps.caseRateCount,
		ps.latestStudentCaseCreatedAtTx,
		ps.schoolSLA,
		ps.caseCodeExists,
		ps.insertCase,
		ps.caseByIDTx,
		ps.counselorCaseByIDTx,
		ps.isCounselorAssignedTx,
		ps.resolveSchoolCounselorTx,
		ps.caseAttachmentCountTx,
		ps.latestCaseAttachmentCreatedAtTx,
		ps.insertCaseMessage,
		ps.latestCaseMessageCreatedAtTx,
		ps.recentStudentCaseMessages,
		ps.studentCaseMsgSnapshotTx,
		ps.touchCaseUpdatedAt,
		ps.touchCaseSensitiveMediaTx,
		ps.closeStudentCaseTx,
		ps.reopenStudentCaseTx,
		ps.escalateCaseLaneTx,
		ps.insertCaseAttachmentTx,
		ps.updateCounselorCase,
		ps.lookupActiveStudentAndPairTx,
		ps.loadFriendshipForActorTx,
		ps.loadFriendshipForMessageWriteTx,
		ps.recentFriendMessagesForWriteTx,
		ps.loadFriendshipAndMessageForReactionTx,
		ps.loadFriendshipAndMessageForRecallTx,
		ps.countActiveAcceptedPairTx,
		ps.countFriendPairLimitsTx,
		ps.insertFriendshipTx,
		ps.acceptFriendshipTx,
		ps.deleteFriendshipReturningTx,
		ps.insertFriendMessage,
		ps.loadFriendMessageReplyTargetTx,
		ps.touchFriendshipUpdatedAt,
		ps.recallFriendMessageTx,
		ps.deleteFriendMessageReactionsByMessageTx,
		ps.latestFriendMessageIDTx,
		ps.markFriendshipLastMessageRecalledTx,
		ps.upsertFriendMessageReactionTx,
		ps.deleteFriendMessageReactionTx,
		ps.listFriendMessageReactionsByMessageTx,
		ps.insertVAPIDKeysIgnoreTx,
		ps.getVAPIDKeysTx,
		ps.userStatusByIDTx,
		ps.activeSessionByHashAndUserTx,
		ps.lookupWebPushEndpointUserTx,
		ps.upsertWebPushSubTx,
		ps.pruneWebPushSubsTx,
		ps.pruneOrphanedUserWebPushSubsTx,
		ps.countUserWebPushSubsTx,
		ps.deleteWebPushSubTx,
		ps.deleteWebPushSubsBySessionTx,
		ps.pruneOrphanedSessionWebPushSubsTx,
		ps.deleteWebPushEndpointReturningTx,
		ps.listCaseStoredAttachmentIDsTx,
		ps.storedAttachmentExistsTx,
		ps.caseHasStoredAttachmentsTx,
		ps.reconcileFilesTx,
		ps.reconcileDirsTx,
		ps.userAnonCodeByIDTx,
		ps.updateUserAnonCodeTx,
		ps.pruneViewCaseAuditLogsTx,
		ps.deleteCaseMessagesByCaseTx,
		ps.deleteCaseAttachmentsByCaseTx,
		ps.deleteCaseByIDTx,
		ps.insertPasskeyTx,
		ps.updatePasskeyTx,
		ps.deletePasskeysByUserTx,
		ps.dataVersion,
	}
	var errs []error
	for _, stmt := range all {
		if stmt != nil {
			if closeErr := stmt.Close(); closeErr != nil {
				errs = append(errs, closeErr)
			}
		}
	}
	rawAll := []*rawWriteStatement{
		ps.rawBeginImmediate,
		ps.rawCommitTx,
		ps.rawRollbackTx,
		ps.rawSavepoint,
		ps.rawReleaseSavepoint,
		ps.rawRollbackSavepoint,
		ps.rawInsertAuditLogConn,
		ps.rawInsertMoodCheckin,
		ps.rawInsertCase,
		ps.rawInsertCaseMessage,
		ps.rawTouchCaseUpdatedAt,
		ps.rawEscalateCaseLaneTx,
		ps.rawInsertFriendshipTx,
		ps.rawAcceptFriendshipTx,
		ps.rawInsertFriendMessage,
		ps.rawTouchFriendshipUpdatedAt,
		ps.rawLookupActiveStudentAndPairTx,
		ps.rawCountActiveAcceptedPairTx,
		ps.rawLoadFriendshipForMessageWrite,
		ps.rawRecentFriendMessagesForWrite,
		ps.rawLatestMoodCheckinCreatedAtTx,
	}
	for _, rw := range rawAll {
		if rw != nil {
			if closeErr := rw.close(); closeErr != nil {
				errs = append(errs, closeErr)
			}
		}
	}
	return errors.Join(errs...)
}

type pinnedReadConn struct {
	conn                    *sql.Conn
	beginDeferred           *sql.Stmt
	rollback                *sql.Stmt
	caseDetailReady         bool
	caseByID                *sql.Stmt
	counselorCaseByID       *sql.Stmt
	isCounselorAssigned     *sql.Stmt
	caseMessages            *sql.Stmt
	caseAttachments         *sql.Stmt
	friendMsgReady          bool
	loadFriendshipForActor  *sql.Stmt
	listFriendMessages      *sql.Stmt
	lookupFriendMsgAnchor   *sql.Stmt
	listFriendMessagesAfter *sql.Stmt
	listFriendMessagesBef   *sql.Stmt
	listFriendMsgReactions  *sql.Stmt
	multiSchoolReady        bool
	caseKeysetAnchor        *sql.Stmt
	caseKeysSingle          [4]*sql.Stmt
	caseKeysKeyset          [4]*sql.Stmt
	casesByRowIDJSON        *sql.Stmt
}

func newPinnedReadConn(ctx context.Context, db *sql.DB) (*pinnedReadConn, error) {
	conn, err := db.Conn(ctx)
	if err != nil {
		return nil, err
	}
	rc := &pinnedReadConn{conn: conn}
	if rc.beginDeferred, err = conn.PrepareContext(ctx, `BEGIN DEFERRED`); err != nil {
		_ = rc.close()
		return nil, err
	}
	if rc.rollback, err = conn.PrepareContext(ctx, `ROLLBACK`); err != nil {
		_ = rc.close()
		return nil, err
	}
	return rc, nil
}

func (rc *pinnedReadConn) prepareInto(ctx context.Context, target **sql.Stmt, query string) error {
	if *target != nil {
		return nil
	}
	stmt, err := rc.conn.PrepareContext(ctx, query)
	if err != nil {
		return err
	}
	*target = stmt
	return nil
}

func (rc *pinnedReadConn) ensureCaseDetailStmts(ctx context.Context) error {
	if rc.caseDetailReady {
		return nil
	}
	for _, spec := range []struct {
		target **sql.Stmt
		query  string
	}{
		{&rc.caseByID, caseByIDSQL},
		{&rc.counselorCaseByID, counselorCaseByIDSQL},
		{&rc.isCounselorAssigned, isCounselorAssignedSQL},
		{&rc.caseMessages, caseMessagesSQL},
		{&rc.caseAttachments, caseAttachmentsSQL},
	} {
		if err := rc.prepareInto(ctx, spec.target, spec.query); err != nil {
			return err
		}
	}
	rc.caseDetailReady = true
	return nil
}

func (rc *pinnedReadConn) ensureFriendMsgStmts(ctx context.Context) error {
	if rc.friendMsgReady {
		return nil
	}
	for _, spec := range []struct {
		target **sql.Stmt
		query  string
	}{
		{&rc.loadFriendshipForActor, loadFriendshipForActorSQL},
		{&rc.listFriendMessages, listFriendMessagesSQL},
		{&rc.lookupFriendMsgAnchor, lookupFriendMessageAnchorSQL},
		{&rc.listFriendMessagesAfter, listFriendMessagesAfterSQL},
		{&rc.listFriendMessagesBef, listFriendMessagesBeforeSQL},
		{&rc.listFriendMsgReactions, listFriendMessageReactionsBatchSQL},
	} {
		if err := rc.prepareInto(ctx, spec.target, spec.query); err != nil {
			return err
		}
	}
	rc.friendMsgReady = true
	return nil
}

func (rc *pinnedReadConn) ensureMultiSchoolStmts(ctx context.Context) error {
	if rc.multiSchoolReady {
		return nil
	}
	for _, spec := range []struct {
		target **sql.Stmt
		query  string
	}{
		{&rc.caseKeysetAnchor, caseKeysetAnchorQuery},
		{&rc.caseKeysSingle[0], counselorCaseKeysSingleSQL},
		{&rc.caseKeysSingle[1], counselorCaseKeysSingleStatusSQL},
		{&rc.caseKeysSingle[2], counselorCaseKeysSingleLaneSQL},
		{&rc.caseKeysSingle[3], counselorCaseKeysSingleLaneStatusSQL},
		{&rc.caseKeysKeyset[0], caseKeysetSingleQuery},
		{&rc.caseKeysKeyset[1], caseKeysetSingleStatusQuery},
		{&rc.caseKeysKeyset[2], caseKeysetSingleLaneQuery},
		{&rc.caseKeysKeyset[3], caseKeysetSingleLaneStatusQuery},
		{&rc.casesByRowIDJSON, counselorCasesByRowIDJSONSQL},
	} {
		if err := rc.prepareInto(ctx, spec.target, spec.query); err != nil {
			return err
		}
	}
	rc.multiSchoolReady = true
	return nil
}

func caseFilterStmtIndex(laneFilter, statusFilter string) int {
	switch {
	case laneFilter == "" && statusFilter == "":
		return 0
	case laneFilter == "" && statusFilter != "":
		return 1
	case laneFilter != "" && statusFilter == "":
		return 2
	default:
		return 3
	}
}

func (rc *pinnedReadConn) close() error {
	if rc == nil {
		return nil
	}
	all := []*sql.Stmt{
		rc.beginDeferred,
		rc.rollback,
		rc.caseByID,
		rc.counselorCaseByID,
		rc.isCounselorAssigned,
		rc.caseMessages,
		rc.caseAttachments,
		rc.loadFriendshipForActor,
		rc.listFriendMessages,
		rc.lookupFriendMsgAnchor,
		rc.listFriendMessagesAfter,
		rc.listFriendMessagesBef,
		rc.listFriendMsgReactions,
		rc.caseKeysetAnchor,
		rc.caseKeysSingle[0],
		rc.caseKeysSingle[1],
		rc.caseKeysSingle[2],
		rc.caseKeysSingle[3],
		rc.caseKeysKeyset[0],
		rc.caseKeysKeyset[1],
		rc.caseKeysKeyset[2],
		rc.caseKeysKeyset[3],
		rc.casesByRowIDJSON,
	}
	var errs []error
	for _, stmt := range all {
		if stmt != nil {
			if err := stmt.Close(); err != nil {
				errs = append(errs, err)
			}
		}
	}
	if rc.conn != nil {
		if err := rc.conn.Close(); err != nil {
			errs = append(errs, err)
		}
		rc.conn = nil
	}
	return errors.Join(errs...)
}
