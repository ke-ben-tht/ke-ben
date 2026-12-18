CREATE INDEX IF NOT EXISTS idx_cases_school_created ON cases(school_id, created_at);

CREATE INDEX IF NOT EXISTS idx_cases_school_escalated ON cases(school_id)
WHERE escalated_to_school = 1;
