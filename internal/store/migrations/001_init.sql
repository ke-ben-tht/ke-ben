CREATE TABLE IF NOT EXISTS schools (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    level TEXT NOT NULL CHECK (level IN ('thcs', 'thpt')),
    sla_orange_mins INTEGER NOT NULL DEFAULT 240,
    sla_yellow_mins INTEGER NOT NULL DEFAULT 1440,
    created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS school_invite_codes (
    code TEXT PRIMARY KEY,
    school_id TEXT NOT NULL REFERENCES schools(id),
    max_uses INTEGER NOT NULL,
    used_count INTEGER NOT NULL DEFAULT 0,
    expires_at TEXT NOT NULL,
    created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS users (
    id TEXT PRIMARY KEY,
    username TEXT NOT NULL UNIQUE,
    name TEXT NOT NULL DEFAULT '',
    pass_hash TEXT NOT NULL,
    role TEXT NOT NULL CHECK (role IN ('student', 'counselor', 'school_staff', 'admin')),
    school_id TEXT REFERENCES schools(id),
    anon_code TEXT UNIQUE,
    prefs_json TEXT NOT NULL DEFAULT '{}',
    status TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'disabled')),
    created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS counselor_schools (
    user_id TEXT NOT NULL REFERENCES users(id),
    school_id TEXT NOT NULL REFERENCES schools(id),
    created_at TEXT NOT NULL,
    PRIMARY KEY (user_id, school_id)
);

CREATE TABLE IF NOT EXISTS sessions (
    token_hash TEXT PRIMARY KEY,
    user_id TEXT NOT NULL REFERENCES users(id),
    expires_at TEXT NOT NULL,
    revoked_at TEXT,
    created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_sessions_user_id ON sessions(user_id);

CREATE TABLE IF NOT EXISTS cases (
    id TEXT PRIMARY KEY,
    case_code TEXT NOT NULL UNIQUE,
    school_id TEXT NOT NULL REFERENCES schools(id),
    reporter_id TEXT NOT NULL REFERENCES users(id),
    reporter_anon_code TEXT NOT NULL,
    is_witness INTEGER NOT NULL DEFAULT 0 CHECK (is_witness IN (0, 1)),
    category TEXT NOT NULL,
    imminent_danger INTEGER NOT NULL DEFAULT 0 CHECK (imminent_danger IN (0, 1)),
    repeated INTEGER NOT NULL DEFAULT 0 CHECK (repeated IN (0, 1)),
    sleep_or_school_fear INTEGER NOT NULL DEFAULT 0 CHECK (sleep_or_school_fear IN (0, 1)),
    lane TEXT NOT NULL CHECK (lane IN ('red', 'orange', 'yellow', 'green')),
    status TEXT NOT NULL DEFAULT 'new' CHECK (status IN ('new', 'accepted', 'in_progress', 'pending_verification', 'closed')),
    assigned_to TEXT REFERENCES users(id),
    escalated_to_school INTEGER NOT NULL DEFAULT 0 CHECK (escalated_to_school IN (0, 1)),
    description TEXT NOT NULL DEFAULT '',
    incident_location TEXT NOT NULL DEFAULT '',
    occurred_at TEXT NOT NULL DEFAULT '',
    sla_due_at TEXT NOT NULL DEFAULT '',
    resolution_note TEXT NOT NULL DEFAULT '',
    flagged_unreliable INTEGER NOT NULL DEFAULT 0 CHECK (flagged_unreliable IN (0, 1)),
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    closed_at TEXT,
    CHECK (status != 'closed' OR length(trim(resolution_note)) > 0)
);

CREATE INDEX IF NOT EXISTS idx_cases_school_lane_status_sla ON cases(school_id, lane, status, sla_due_at);
CREATE INDEX IF NOT EXISTS idx_cases_reporter_created ON cases(reporter_id, created_at);

CREATE TABLE IF NOT EXISTS case_messages (
    id TEXT PRIMARY KEY,
    case_id TEXT NOT NULL REFERENCES cases(id),
    sender_id TEXT NOT NULL REFERENCES users(id),
    sender_role TEXT NOT NULL CHECK (sender_role IN ('student', 'counselor', 'school_staff')),
    body TEXT NOT NULL,
    created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_case_messages_case_created ON case_messages(case_id, created_at);

CREATE TABLE IF NOT EXISTS case_attachments (
    id TEXT PRIMARY KEY,
    case_id TEXT NOT NULL REFERENCES cases(id),
    sha256_hash TEXT NOT NULL,
    file_path TEXT,
    mime_type TEXT NOT NULL DEFAULT '',
    metadata_note TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_case_attachments_case ON case_attachments(case_id);

CREATE TABLE IF NOT EXISTS audit_logs (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    actor_id TEXT REFERENCES users(id),
    actor_role TEXT NOT NULL,
    action TEXT NOT NULL,
    target_type TEXT NOT NULL,
    target_id TEXT NOT NULL,
    detail_json TEXT NOT NULL DEFAULT '{}',
    created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_audit_logs_target ON audit_logs(target_type, target_id, id);

CREATE TABLE IF NOT EXISTS mood_checkins (
    id TEXT PRIMARY KEY,
    user_id TEXT NOT NULL REFERENCES users(id),
    school_id TEXT REFERENCES schools(id),
    mood_level INTEGER NOT NULL CHECK (mood_level BETWEEN 1 AND 5),
    context_tag TEXT NOT NULL DEFAULT '',
    note TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_mood_checkins_school_created ON mood_checkins(school_id, created_at);
CREATE INDEX IF NOT EXISTS idx_mood_checkins_user_created ON mood_checkins(user_id, created_at);

CREATE TABLE IF NOT EXISTS who5_assessments (
    id TEXT PRIMARY KEY,
    user_id TEXT NOT NULL REFERENCES users(id),
    q1 INTEGER NOT NULL CHECK (q1 BETWEEN 0 AND 5),
    q2 INTEGER NOT NULL CHECK (q2 BETWEEN 0 AND 5),
    q3 INTEGER NOT NULL CHECK (q3 BETWEEN 0 AND 5),
    q4 INTEGER NOT NULL CHECK (q4 BETWEEN 0 AND 5),
    q5 INTEGER NOT NULL CHECK (q5 BETWEEN 0 AND 5),
    total_score INTEGER NOT NULL CHECK (total_score BETWEEN 0 AND 25),
    created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_who5_user_created ON who5_assessments(user_id, created_at);
