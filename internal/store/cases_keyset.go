package store

import (
	"context"
	"database/sql"
	"errors"
)

const maxCaseCursorIDLen = 128

const (
	caseKeysetSeekFullPredicate       = ` AND (closed_rank, lane_rank, no_sla_rank, sla_due_at, created_at, rowid) > (?, ?, ?, ?, ?, ?)`
	caseKeysetSeekStatusPredicate     = ` AND (lane_rank, no_sla_rank, sla_due_at, created_at, rowid) > (?, ?, ?, ?, ?)`
	caseKeysetSeekLanePredicate       = ` AND (closed_rank, no_sla_rank, sla_due_at, created_at, rowid) > (?, ?, ?, ?, ?)`
	caseKeysetSeekLaneStatusPredicate = ` AND (no_sla_rank, sla_due_at, created_at, rowid) > (?, ?, ?, ?)`

	counselorCaseKeysetSeekFullPredicate       = ` AND (c.closed_rank, c.lane_rank, c.no_sla_rank, c.sla_due_at, c.created_at, c.rowid) > (?, ?, ?, ?, ?, ?)`
	counselorCaseKeysetSeekStatusPredicate     = ` AND (c.lane_rank, c.no_sla_rank, c.sla_due_at, c.created_at, c.rowid) > (?, ?, ?, ?, ?)`
	counselorCaseKeysetSeekLanePredicate       = ` AND (c.closed_rank, c.no_sla_rank, c.sla_due_at, c.created_at, c.rowid) > (?, ?, ?, ?, ?)`
	counselorCaseKeysetSeekLaneStatusPredicate = ` AND (c.no_sla_rank, c.sla_due_at, c.created_at, c.rowid) > (?, ?, ?, ?)`

	caseKeysSelectColumns = `SELECT rowid, closed_rank, lane_rank, sla_due_at, created_at
		 FROM cases`

	caseKeysStatusSelectColumns = `SELECT rowid, 0, lane_rank, sla_due_at, created_at
		 FROM cases`

	caseKeysetAnchorQuery = `SELECT school_id, rowid, closed_rank, lane_rank, no_sla_rank, sla_due_at, created_at
		 FROM cases
		 WHERE id = ?`

	caseKeysetSingleQuery           = caseKeysSelectColumns + ` WHERE school_id = ?` + caseKeysetSeekFullPredicate + caseTriageOrder + ` LIMIT ?`
	caseKeysetSingleStatusQuery     = caseKeysStatusSelectColumns + ` WHERE school_id = ? AND status = ?` + caseKeysetSeekStatusPredicate + caseStatusFilteredTriageOrder + ` LIMIT ?`
	caseKeysetSingleLaneQuery       = caseKeysSelectColumns + ` WHERE school_id = ? AND lane_rank = ?` + caseKeysetSeekLanePredicate + caseLaneFilteredTriageOrder + ` LIMIT ?`
	caseKeysetSingleLaneStatusQuery = caseKeysStatusSelectColumns + ` WHERE school_id = ? AND status = ? AND lane_rank = ?` + caseKeysetSeekLaneStatusPredicate + caseLaneStatusFilteredTriageOrder + ` LIMIT ?`

	counselorCaseHydratedFrom = `
		 FROM cases c
		 LEFT JOIN users u ON u.id = c.assigned_to`

	counselorCasesSingleKeysetQuery           = counselorCaseSelectColumns + counselorCaseHydratedFrom + ` WHERE c.school_id = ?` + counselorCaseKeysetSeekFullPredicate + counselorCaseTriageOrder + ` LIMIT ?`
	counselorCasesSingleStatusKeysetQuery     = counselorCaseSelectColumns + counselorCaseHydratedFrom + ` WHERE c.school_id = ? AND c.status = ?` + counselorCaseKeysetSeekStatusPredicate + counselorCaseStatusFilteredTriageOrder + ` LIMIT ?`
	counselorCasesSingleLaneKeysetQuery       = counselorCaseSelectColumns + counselorCaseHydratedFrom + ` WHERE c.school_id = ? AND c.lane_rank = ?` + counselorCaseKeysetSeekLanePredicate + counselorCaseLaneFilteredTriageOrder + ` LIMIT ?`
	counselorCasesSingleLaneStatusKeysetQuery = counselorCaseSelectColumns + counselorCaseHydratedFrom + ` WHERE c.school_id = ? AND c.status = ? AND c.lane_rank = ?` + counselorCaseKeysetSeekLaneStatusPredicate + counselorCaseLaneStatusFilteredTriageOrder + ` LIMIT ?`
)

type caseKeysetSeekMode uint8

const (
	caseKeysetSeekAfter caseKeysetSeekMode = iota
	caseKeysetSeekFromStart
	caseKeysetSeekEmpty
)

type caseKeysetAnchor struct {
	schoolID   string
	rowid      int64
	closedRank int
	laneRank   int
	noSLARank  int
	slaDueAt   string
	createdAt  string
}

func loadCaseKeysetAnchor(ctx context.Context, stmt *sql.Stmt, afterID string) (caseKeysetAnchor, error) {
	var a caseKeysetAnchor
	err := stmt.QueryRowContext(ctx, afterID).Scan(&a.schoolID, &a.rowid, &a.closedRank, &a.laneRank, &a.noSLARank, &a.slaDueAt, &a.createdAt)
	if errors.Is(err, sql.ErrNoRows) {
		return caseKeysetAnchor{}, ErrValidation
	}
	if err != nil {
		return caseKeysetAnchor{}, err
	}
	return a, nil
}

func resolveCaseKeysetSeekMode(laneFilter, statusFilter string, anchor caseKeysetAnchor) (caseKeysetSeekMode, caseKeysetAnchor) {
	switch {
	case laneFilter == "" && statusFilter == "":
		return caseKeysetSeekAfter, anchor
	case laneFilter == "" && statusFilter != "":
		filterClosed := 0
		if statusFilter == CaseStatusClosed {
			filterClosed = 1
		}
		if filterClosed < anchor.closedRank {
			return caseKeysetSeekEmpty, caseKeysetAnchor{}
		}
		if filterClosed > anchor.closedRank {
			return caseKeysetSeekFromStart, caseKeysetAnchor{}
		}
		return caseKeysetSeekAfter, anchor
	case laneFilter != "" && statusFilter == "":
		filterLane := lanePriorityRank(laneFilter)
		if filterLane == anchor.laneRank {
			return caseKeysetSeekAfter, anchor
		}
		if filterLane > anchor.laneRank {
			if anchor.closedRank == 0 {
				return caseKeysetSeekFromStart, caseKeysetAnchor{}
			}
			return caseKeysetSeekAfter, caseKeysetAnchor{
				schoolID:   anchor.schoolID,
				closedRank: anchor.closedRank,
				laneRank:   filterLane,
				noSLARank:  -1,
				rowid:      -1,
			}
		}
		if anchor.closedRank == 1 {
			return caseKeysetSeekEmpty, caseKeysetAnchor{}
		}
		return caseKeysetSeekAfter, caseKeysetAnchor{
			schoolID:   anchor.schoolID,
			closedRank: anchor.closedRank,
			laneRank:   filterLane,
			noSLARank:  2,
		}
	default:
		filterClosed := 0
		if statusFilter == CaseStatusClosed {
			filterClosed = 1
		}
		filterLane := lanePriorityRank(laneFilter)
		if filterClosed < anchor.closedRank || (filterClosed == anchor.closedRank && filterLane < anchor.laneRank) {
			return caseKeysetSeekEmpty, caseKeysetAnchor{}
		}
		if filterClosed > anchor.closedRank || (filterClosed == anchor.closedRank && filterLane > anchor.laneRank) {
			return caseKeysetSeekFromStart, caseKeysetAnchor{}
		}
		return caseKeysetSeekAfter, anchor
	}
}

func (s *Store) counselorCaseKeysetStmt(laneFilter, statusFilter string) *sql.Stmt {
	switch {
	case laneFilter == "" && statusFilter == "":
		return s.stmts.counselorCaseKeysSingleKeyset
	case laneFilter == "" && statusFilter != "":
		return s.stmts.counselorCaseKeysSingleStatusKeyset
	case laneFilter != "" && statusFilter == "":
		return s.stmts.counselorCaseKeysSingleLaneKeyset
	default:
		return s.stmts.counselorCaseKeysSingleLaneStatusKeyset
	}
}

func (s *Store) counselorCaseHydratedKeysetStmt(laneFilter, statusFilter string) *sql.Stmt {
	switch {
	case laneFilter == "" && statusFilter == "":
		return s.stmts.counselorCasesSingleKeyset
	case laneFilter == "" && statusFilter != "":
		return s.stmts.counselorCasesSingleStatusKeyset
	case laneFilter != "" && statusFilter == "":
		return s.stmts.counselorCasesSingleLaneKeyset
	default:
		return s.stmts.counselorCasesSingleLaneStatusKeyset
	}
}

func appendCaseKeyQueryArgs(args []any, schoolID, laneFilter, statusFilter string, laneRank int, keyset bool, anchor caseKeysetAnchor, limit int) []any {
	args = append(args, schoolID)
	if statusFilter != "" {
		args = append(args, statusFilter)
	}
	if laneFilter != "" {
		args = append(args, laneRank)
	}
	if keyset {
		switch {
		case laneFilter == "" && statusFilter == "":
			args = append(args, anchor.closedRank, anchor.laneRank, anchor.noSLARank, anchor.slaDueAt, anchor.createdAt, anchor.rowid)
		case laneFilter == "" && statusFilter != "":
			args = append(args, anchor.laneRank, anchor.noSLARank, anchor.slaDueAt, anchor.createdAt, anchor.rowid)
		case laneFilter != "" && statusFilter == "":
			args = append(args, anchor.closedRank, anchor.noSLARank, anchor.slaDueAt, anchor.createdAt, anchor.rowid)
		default:
			args = append(args, anchor.noSLARank, anchor.slaDueAt, anchor.createdAt, anchor.rowid)
		}
	}
	return append(args, limit)
}

func containsString(values []string, target string) bool {
	for _, v := range values {
		if v == target {
			return true
		}
	}
	return false
}
