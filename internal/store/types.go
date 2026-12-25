package store

import (
	"encoding/json"
	"errors"
)

const (
	RoleStudent     = "student"
	RoleCounselor   = "counselor"
	RoleSchoolStaff = "school_staff"
	RoleAdmin       = "admin"

	UserStatusActive   = "active"
	UserStatusDisabled = "disabled"

	SchoolLevelTHCS = "thcs"
	SchoolLevelTHPT = "thpt"

	LaneRed    = "red"
	LaneOrange = "orange"
	LaneYellow = "yellow"
	LaneGreen  = "green"

	CaseStatusNew                 = "new"
	CaseStatusAccepted            = "accepted"
	CaseStatusInProgress          = "in_progress"
	CaseStatusPendingVerification = "pending_verification"
	CaseStatusClosed              = "closed"
)

var (
	ErrInvalidCredentials = errors.New("invalid username or password")
	ErrAccountDisabled    = errors.New("account disabled")
	ErrForbidden          = errors.New("forbidden")
	ErrNotFound           = errors.New("not found")
	ErrValidation         = errors.New("validation error")
	ErrConflict           = errors.New("conflict")
	ErrRateLimited        = errors.New("rate limit exceeded")
	ErrInvalidInviteCode  = errors.New("invalid or expired invite code")
	ErrInvalidTransition  = errors.New("invalid case status transition")
	ErrResolutionRequired = errors.New("resolution note is required to close a case")
	ErrMessageProfanity   = errors.New("message contains profanity")
	ErrServerBusy         = errors.New("server busy")
)

type PasscodeLockedError struct {
	RetryAfterSeconds int
}

func (e PasscodeLockedError) Error() string {
	return ErrRateLimited.Error() + ": passcode temporarily locked"
}

func (e PasscodeLockedError) Unwrap() error {
	return ErrRateLimited
}

type UserPreferences struct {
	AvatarID              string `json:"avatar_id,omitempty"`
	QuickReportLabel      string `json:"quick_report_label,omitempty"`
	AINickname            string `json:"ai_nickname,omitempty"`
	SilentVibrate         bool   `json:"silent_vibrate,omitempty"`
	NotificationSoundOff  bool   `json:"notification_sound_off,omitempty"`
	DiscreetNotifications bool   `json:"discreet_notifications,omitempty"`
}

type User struct {
	ID          string          `json:"id"`
	Username    string          `json:"username,omitempty"`
	Name        string          `json:"name,omitempty"`
	Role        string          `json:"role"`
	SchoolID    string          `json:"school_id,omitempty"`
	SchoolName  string          `json:"school_name,omitempty"`
	AnonCode    string          `json:"anon_code,omitempty"`
	FriendCode  string          `json:"friend_code,omitempty"`
	Prefs       UserPreferences `json:"prefs"`
	HasPasscode bool            `json:"has_passcode"`
	Status      string          `json:"status"`
	CreatedAt   string          `json:"created_at,omitempty"`
}

type AdminManagedUser struct {
	ID        string   `json:"id"`
	Username  string   `json:"username"`
	Name      string   `json:"name,omitempty"`
	Role      string   `json:"role"`
	SchoolID  string   `json:"school_id,omitempty"`
	SchoolIDs []string `json:"school_ids,omitempty"`
	Status    string   `json:"status"`
	CreatedAt string   `json:"created_at,omitempty"`
}

type School struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Level         string `json:"level"`
	SLAOrangeMins int    `json:"sla_orange_mins"`
	SLAYellowMins int    `json:"sla_yellow_mins"`
	CreatedAt     string `json:"created_at"`
}

type InviteCode struct {
	Code      string `json:"code"`
	SchoolID  string `json:"school_id"`
	MaxUses   int    `json:"max_uses"`
	UsedCount int    `json:"used_count"`
	ExpiresAt string `json:"expires_at"`
	CreatedAt string `json:"created_at"`
}

type Case struct {
	ID                string `json:"id"`
	CaseCode          string `json:"case_code"`
	SchoolID          string `json:"school_id"`
	ReporterID        string `json:"-"`
	ReporterAnonCode  string `json:"reporter_anon_code"`
	Category          string `json:"category"`
	Lane              string `json:"lane"`
	Status            string `json:"status"`
	AssignedTo        string `json:"assigned_to,omitempty"`
	AssignedToName    string `json:"assigned_to_name,omitempty"`
	Description       string `json:"description,omitempty"`
	IncidentLocation  string `json:"incident_location,omitempty"`
	OccurredAt        string `json:"occurred_at,omitempty"`
	SLADueAt          string `json:"sla_due_at,omitempty"`
	ResolutionNote    string `json:"resolution_note,omitempty"`
	CreatedAt         string `json:"created_at"`
	UpdatedAt         string `json:"updated_at"`
	ClosedAt          string `json:"closed_at,omitempty"`
	IsWitness         bool   `json:"is_witness"`
	ImminentDanger    bool   `json:"imminent_danger"`
	Repeated          bool   `json:"repeated"`
	SleepOrSchoolFear bool   `json:"sleep_or_school_fear"`
	EscalatedToSchool bool   `json:"escalated_to_school"`
	FlaggedUnreliable bool   `json:"flagged_unreliable"`
	HasSensitiveMedia bool   `json:"-"`
}

func (c Case) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		ID                string `json:"id"`
		CaseCode          string `json:"case_code"`
		SchoolID          string `json:"school_id"`
		ReporterAnonCode  string `json:"reporter_anon_code"`
		IsWitness         bool   `json:"is_witness"`
		Category          string `json:"category"`
		ImminentDanger    bool   `json:"imminent_danger"`
		Repeated          bool   `json:"repeated"`
		SleepOrSchoolFear bool   `json:"sleep_or_school_fear"`
		Lane              string `json:"lane"`
		Status            string `json:"status"`
		AssignedTo        string `json:"assigned_to,omitempty"`
		AssignedToName    string `json:"assigned_to_name,omitempty"`
		EscalatedToSchool bool   `json:"escalated_to_school"`
		Description       string `json:"description,omitempty"`
		IncidentLocation  string `json:"incident_location,omitempty"`
		OccurredAt        string `json:"occurred_at,omitempty"`
		SLADueAt          string `json:"sla_due_at,omitempty"`
		ResolutionNote    string `json:"resolution_note,omitempty"`
		FlaggedUnreliable bool   `json:"flagged_unreliable"`
		CreatedAt         string `json:"created_at"`
		UpdatedAt         string `json:"updated_at"`
		ClosedAt          string `json:"closed_at,omitempty"`
	}{
		ID:                c.ID,
		CaseCode:          c.CaseCode,
		SchoolID:          c.SchoolID,
		ReporterAnonCode:  c.ReporterAnonCode,
		IsWitness:         c.IsWitness,
		Category:          c.Category,
		ImminentDanger:    c.ImminentDanger,
		Repeated:          c.Repeated,
		SleepOrSchoolFear: c.SleepOrSchoolFear,
		Lane:              c.Lane,
		Status:            c.Status,
		AssignedTo:        c.AssignedTo,
		AssignedToName:    c.AssignedToName,
		EscalatedToSchool: c.EscalatedToSchool,
		Description:       c.Description,
		IncidentLocation:  c.IncidentLocation,
		OccurredAt:        c.OccurredAt,
		SLADueAt:          c.SLADueAt,
		ResolutionNote:    c.ResolutionNote,
		FlaggedUnreliable: c.FlaggedUnreliable,
		CreatedAt:         c.CreatedAt,
		UpdatedAt:         c.UpdatedAt,
		ClosedAt:          c.ClosedAt,
	})
}

type CaseMessage struct {
	ID         string `json:"id"`
	CaseID     string `json:"case_id"`
	SenderID   string `json:"-"`
	SenderRole string `json:"sender_role"`
	Body       string `json:"body"`
	CreatedAt  string `json:"created_at"`
}

type CaseAttachment struct {
	ID               string `json:"id"`
	CaseID           string `json:"case_id"`
	SHA256Hash       string `json:"sha256_hash"`
	FilePath         string `json:"file_path,omitempty"`
	MIMEType         string `json:"mime_type,omitempty"`
	MetadataNote     string `json:"metadata_note,omitempty"`
	SensitiveUnder18 bool   `json:"sensitive_under_18"`
	CreatedAt        string `json:"created_at"`
}

type AuditLog struct {
	ID         int64           `json:"id"`
	ActorID    string          `json:"actor_id,omitempty"`
	ActorRole  string          `json:"actor_role"`
	Action     string          `json:"action"`
	TargetType string          `json:"target_type"`
	TargetID   string          `json:"target_id"`
	Detail     json.RawMessage `json:"detail"`
	CreatedAt  string          `json:"created_at"`
}

type MoodCheckin struct {
	ID         string `json:"id"`
	UserID     string `json:"user_id"`
	SchoolID   string `json:"school_id,omitempty"`
	MoodLevel  int    `json:"mood_level"`
	ContextTag string `json:"context_tag,omitempty"`
	Note       string `json:"note,omitempty"`
	CreatedAt  string `json:"created_at"`
}

type WHO5Assessment struct {
	ID         string `json:"id"`
	UserID     string `json:"user_id"`
	Q1         int    `json:"q1"`
	Q2         int    `json:"q2"`
	Q3         int    `json:"q3"`
	Q4         int    `json:"q4"`
	Q5         int    `json:"q5"`
	TotalScore int    `json:"total_score"`
	CreatedAt  string `json:"created_at"`
}
