package api

import (
	"bytes"
	"encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"math"
	"strconv"
	"sync"
	"unicode/utf8"

	"keben/internal/store"
)

const hexDigitsLower = "0123456789abcdef"

var (
	jsonWriteOptsV1  = jsonv2.JoinOptions(json.DefaultOptionsV1(), jsontext.EscapeForHTML(true))
	jsonDecodeOptsV1 = jsonv2.JoinOptions(json.DefaultOptionsV1(), jsonv2.RejectUnknownMembers(true))

	jsonByteSlicePool = sync.Pool{
		New: func() any {
			buf := make([]byte, 0, defaultJSONBufferCap)
			return &buf
		},
	}
)

func borrowJSONByteSlice() *[]byte {
	bp := jsonByteSlicePool.Get().(*[]byte)
	*bp = (*bp)[:0]
	return bp
}

func releaseJSONByteSlice(bp *[]byte) {
	if bp != nil && cap(*bp) <= maxPooledJSONBufCap {
		*bp = (*bp)[:0]
		jsonByteSlicePool.Put(bp)
	}
}

func appendJSONString(dst []byte, s string) []byte {
	dst = append(dst, '"')
	start := 0
	for i := 0; i < len(s); {
		b := s[i]
		if b < utf8.RuneSelf {
			if b >= 0x20 && b != '"' && b != '\\' && b != '<' && b != '>' && b != '&' {
				i++
				continue
			}
			if start < i {
				dst = append(dst, s[start:i]...)
			}
			switch b {
			case '"', '\\':
				dst = append(dst, '\\', b)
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
				dst = append(dst, '\\', 'u', '0', '0', hexDigitsLower[b>>4], hexDigitsLower[b&0x0f])
			}
			i++
			start = i
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size == 1 {
			if start < i {
				dst = append(dst, s[start:i]...)
			}
			dst = append(dst, `\ufffd`...)
			i += size
			start = i
			continue
		}
		if r == '\u2028' || r == '\u2029' {
			if start < i {
				dst = append(dst, s[start:i]...)
			}
			dst = append(dst, `\u202`...)
			dst = append(dst, hexDigitsLower[r&0x0f])
			i += size
			start = i
			continue
		}
		i += size
	}
	if start < len(s) {
		dst = append(dst, s[start:]...)
	}
	return append(dst, '"')
}

func appendErrorJSON(dst []byte, msg string) []byte {
	dst = append(dst, `{"error":`...)
	dst = appendJSONString(dst, msg)
	return append(dst, '}', '\n')
}

func appendUserPreferencesJSON(dst []byte, p store.UserPreferences) []byte {
	dst = append(dst, '{')
	wrote := false
	if p.QuickReportLabel != "" {
		dst = append(dst, `"quick_report_label":`...)
		dst = appendJSONString(dst, p.QuickReportLabel)
		wrote = true
	}
	if p.AINickname != "" {
		if wrote {
			dst = append(dst, ',')
		}
		dst = append(dst, `"ai_nickname":`...)
		dst = appendJSONString(dst, p.AINickname)
		wrote = true
	}
	if p.SilentVibrate {
		if wrote {
			dst = append(dst, ',')
		}
		dst = append(dst, `"silent_vibrate":true`...)
		wrote = true
	}
	if p.NotificationSoundOff {
		if wrote {
			dst = append(dst, ',')
		}
		dst = append(dst, `"notification_sound_off":true`...)
		wrote = true
	}
	if p.DiscreetNotifications {
		if wrote {
			dst = append(dst, ',')
		}
		dst = append(dst, `"discreet_notifications":true`...)
	}
	return append(dst, '}')
}

func appendUserObjectJSON(dst []byte, u *store.User) []byte {
	dst = append(dst, `{"id":`...)
	dst = appendJSONString(dst, u.ID)
	if u.Username != "" {
		dst = append(dst, `,"username":`...)
		dst = appendJSONString(dst, u.Username)
	}
	if u.Name != "" {
		dst = append(dst, `,"name":`...)
		dst = appendJSONString(dst, u.Name)
	}
	dst = append(dst, `,"role":`...)
	dst = appendJSONString(dst, u.Role)
	if u.SchoolID != "" {
		dst = append(dst, `,"school_id":`...)
		dst = appendJSONString(dst, u.SchoolID)
	}
	if u.SchoolName != "" {
		dst = append(dst, `,"school_name":`...)
		dst = appendJSONString(dst, u.SchoolName)
	}
	if u.AnonCode != "" {
		dst = append(dst, `,"anon_code":`...)
		dst = appendJSONString(dst, u.AnonCode)
	}
	if u.FriendCode != "" {
		dst = append(dst, `,"friend_code":`...)
		dst = appendJSONString(dst, u.FriendCode)
	}
	dst = append(dst, `,"prefs":`...)
	dst = appendUserPreferencesJSON(dst, u.Prefs)
	dst = append(dst, `,"has_passcode":`...)
	dst = strconv.AppendBool(dst, u.HasPasscode)
	dst = append(dst, `,"status":`...)
	dst = appendJSONString(dst, u.Status)
	if u.CreatedAt != "" {
		dst = append(dst, `,"created_at":`...)
		dst = appendJSONString(dst, u.CreatedAt)
	}
	return append(dst, '}')
}

func appendUserJSONLine(dst []byte, u *store.User) []byte {
	return append(appendUserObjectJSON(dst, u), '\n')
}

func appendFriendLookupJSONLine(dst []byte, r *store.FriendLookupResult) []byte {
	dst = append(dst, `{"friend_code":`...)
	dst = appendJSONString(dst, r.FriendCode)
	dst = append(dst, `,"display_name":`...)
	dst = appendJSONString(dst, r.DisplayName)
	dst = append(dst, `,"relation":`...)
	dst = appendJSONString(dst, r.Relation)
	if r.FriendshipID != "" {
		dst = append(dst, `,"friendship_id":`...)
		dst = appendJSONString(dst, r.FriendshipID)
	}
	return append(dst, '}', '\n')
}

func appendCaseEventJSON(dst []byte, ev *CaseEvent) []byte {
	dst = append(dst, `{"type":`...)
	dst = appendJSONString(dst, ev.Type)
	dst = append(dst, `,"case_id":`...)
	dst = appendJSONString(dst, ev.CaseID)
	dst = append(dst, `,"case_code":`...)
	dst = appendJSONString(dst, ev.CaseCode)
	dst = append(dst, `,"school_id":`...)
	dst = appendJSONString(dst, ev.SchoolID)
	dst = append(dst, `,"lane":`...)
	dst = appendJSONString(dst, ev.Lane)
	if ev.SenderRole != "" {
		dst = append(dst, `,"sender_role":`...)
		dst = appendJSONString(dst, ev.SenderRole)
	}
	dst = append(dst, `,"created_at":`...)
	dst = appendJSONString(dst, ev.CreatedAt)
	return append(dst, '}')
}

func appendResyncPayloadJSON(dst []byte, typ, createdAt string) []byte {
	dst = append(dst, `{"type":`...)
	dst = appendJSONString(dst, typ)
	dst = append(dst, `,"created_at":`...)
	dst = appendJSONString(dst, createdAt)
	return append(dst, '}')
}

func appendFriendEntryJSON(dst []byte, e *store.FriendEntry) []byte {
	dst = append(dst, `{"friendship_id":`...)
	dst = appendJSONString(dst, e.FriendshipID)
	dst = append(dst, `,"friend_code":`...)
	dst = appendJSONString(dst, e.FriendCode)
	dst = append(dst, `,"display_name":`...)
	dst = appendJSONString(dst, e.DisplayName)
	dst = append(dst, `,"status":`...)
	dst = appendJSONString(dst, e.Status)
	if e.Direction != "" {
		dst = append(dst, `,"direction":`...)
		dst = appendJSONString(dst, e.Direction)
	}
	if e.LastMessageBody != "" {
		dst = append(dst, `,"last_message_body":`...)
		dst = appendJSONString(dst, e.LastMessageBody)
	}
	if e.LastMessageAt != "" {
		dst = append(dst, `,"last_message_at":`...)
		dst = appendJSONString(dst, e.LastMessageAt)
	}
	if e.LastMessageRecalled {
		dst = append(dst, `,"last_message_recalled":true`...)
	}
	dst = append(dst, `,"created_at":`...)
	dst = appendJSONString(dst, e.CreatedAt)
	dst = append(dst, `,"updated_at":`...)
	dst = appendJSONString(dst, e.UpdatedAt)
	return append(dst, '}')
}

func appendFriendReactionsJSON(dst []byte, reactions []store.FriendMessageReaction) []byte {
	if reactions == nil {
		return append(dst, "null"...)
	}
	dst = append(dst, '[')
	for i := range reactions {
		if i > 0 {
			dst = append(dst, ',')
		}
		r := &reactions[i]
		dst = append(dst, `{"emoji":`...)
		dst = appendJSONString(dst, r.Emoji)
		dst = append(dst, `,"count":`...)
		dst = strconv.AppendInt(dst, int64(r.Count), 10)
		dst = append(dst, `,"reacted_by_me":`...)
		dst = strconv.AppendBool(dst, r.ReactedByMe)
		dst = append(dst, '}')
	}
	return append(dst, ']')
}

func appendFriendMessageJSON(dst []byte, m *store.FriendMessage) []byte {
	dst = append(dst, `{"id":`...)
	dst = appendJSONString(dst, m.ID)
	dst = append(dst, `,"friendship_id":`...)
	dst = appendJSONString(dst, m.FriendshipID)
	dst = append(dst, `,"is_mine":`...)
	dst = strconv.AppendBool(dst, m.IsMine)
	dst = append(dst, `,"sender_name":`...)
	dst = appendJSONString(dst, m.SenderName)
	dst = append(dst, `,"body":`...)
	dst = appendJSONString(dst, m.Body)
	dst = append(dst, `,"created_at":`...)
	dst = appendJSONString(dst, m.CreatedAt)
	if m.Recalled {
		dst = append(dst, `,"recalled":true`...)
	}
	if m.RecalledAt != "" {
		dst = append(dst, `,"recalled_at":`...)
		dst = appendJSONString(dst, m.RecalledAt)
	}
	if len(m.Reactions) > 0 {
		dst = append(dst, `,"reactions":`...)
		dst = appendFriendReactionsJSON(dst, m.Reactions)
	}
	if reply := m.ReplyTo; reply != nil {
		dst = append(dst, `,"reply_to":{"message_id":`...)
		dst = appendJSONString(dst, reply.MessageID)
		dst = append(dst, `,"sender_name":`...)
		dst = appendJSONString(dst, reply.SenderName)
		dst = append(dst, `,"body":`...)
		dst = appendJSONString(dst, reply.Body)
		if reply.Recalled {
			dst = append(dst, `,"recalled":true`...)
		}
		dst = append(dst, '}')
	}
	return append(dst, '}')
}

func appendFriendMessageSSEJSON(dst []byte, p *friendMessageSSEPayload) []byte {
	dst = append(dst, `{"type":`...)
	dst = appendJSONString(dst, p.Type)
	dst = append(dst, `,"friendship_id":`...)
	dst = appendJSONString(dst, p.FriendshipID)
	dst = append(dst, `,"message":`...)
	dst = appendFriendMessageJSON(dst, &p.Message)
	dst = append(dst, `,"created_at":`...)
	dst = appendJSONString(dst, p.CreatedAt)
	return append(dst, '}')
}

func appendFriendReactionSSEJSON(dst []byte, p *friendReactionSSEPayload) []byte {
	dst = append(dst, `{"type":`...)
	dst = appendJSONString(dst, p.Type)
	dst = append(dst, `,"friendship_id":`...)
	dst = appendJSONString(dst, p.FriendshipID)
	dst = append(dst, `,"message_id":`...)
	dst = appendJSONString(dst, p.MessageID)
	dst = append(dst, `,"reactions":`...)
	dst = appendFriendReactionsJSON(dst, p.Reactions)
	dst = append(dst, `,"created_at":`...)
	dst = appendJSONString(dst, p.CreatedAt)
	return append(dst, '}')
}

func appendFriendMessageRecalledSSEJSON(dst []byte, p *friendMessageRecalledSSEPayload) []byte {
	dst = append(dst, `{"type":`...)
	dst = appendJSONString(dst, p.Type)
	dst = append(dst, `,"friendship_id":`...)
	dst = appendJSONString(dst, p.FriendshipID)
	dst = append(dst, `,"message_id":`...)
	dst = appendJSONString(dst, p.MessageID)
	dst = append(dst, `,"message":`...)
	dst = appendFriendMessageJSON(dst, &p.Message)
	if p.IsLatestMessage {
		dst = append(dst, `,"is_latest_message":true`...)
	}
	dst = append(dst, `,"recalled_at":`...)
	dst = appendJSONString(dst, p.RecalledAt)
	dst = append(dst, `,"created_at":`...)
	dst = appendJSONString(dst, p.CreatedAt)
	return append(dst, '}')
}

func appendFriendTypingSSEJSON(dst []byte, p *friendTypingSSEPayload) []byte {
	dst = append(dst, `{"type":`...)
	dst = appendJSONString(dst, p.Type)
	dst = append(dst, `,"friendship_id":`...)
	dst = appendJSONString(dst, p.FriendshipID)
	dst = append(dst, `,"is_typing":`...)
	dst = strconv.AppendBool(dst, p.IsTyping)
	if p.ExpiresInMS != 0 {
		dst = append(dst, `,"expires_in_ms":`...)
		dst = strconv.AppendInt(dst, int64(p.ExpiresInMS), 10)
	}
	dst = append(dst, `,"created_at":`...)
	dst = appendJSONString(dst, p.CreatedAt)
	return append(dst, '}')
}

func appendFriendshipUpdatedSSEJSON(dst []byte, p *friendshipUpdatedSSEPayload) []byte {
	dst = append(dst, `{"type":`...)
	dst = appendJSONString(dst, p.Type)
	dst = append(dst, `,"action":`...)
	dst = appendJSONString(dst, p.Action)
	dst = append(dst, `,"friendship_id":`...)
	dst = appendJSONString(dst, p.FriendshipID)
	if p.Friendship != nil {
		dst = append(dst, `,"friendship":`...)
		dst = appendFriendEntryJSON(dst, p.Friendship)
	}
	dst = append(dst, `,"created_at":`...)
	dst = appendJSONString(dst, p.CreatedAt)
	return append(dst, '}')
}

func appendSSEPayloadJSON(dst []byte, payload any) ([]byte, bool) {
	switch typed := payload.(type) {
	case friendMessageSSEPayload:
		return appendFriendMessageSSEJSON(dst, &typed), true
	case *friendMessageSSEPayload:
		if typed == nil {
			return append(dst, "null"...), true
		}
		return appendFriendMessageSSEJSON(dst, typed), true
	case friendReactionSSEPayload:
		return appendFriendReactionSSEJSON(dst, &typed), true
	case *friendReactionSSEPayload:
		if typed == nil {
			return append(dst, "null"...), true
		}
		return appendFriendReactionSSEJSON(dst, typed), true
	case friendMessageRecalledSSEPayload:
		return appendFriendMessageRecalledSSEJSON(dst, &typed), true
	case *friendMessageRecalledSSEPayload:
		if typed == nil {
			return append(dst, "null"...), true
		}
		return appendFriendMessageRecalledSSEJSON(dst, typed), true
	case friendTypingSSEPayload:
		return appendFriendTypingSSEJSON(dst, &typed), true
	case *friendTypingSSEPayload:
		if typed == nil {
			return append(dst, "null"...), true
		}
		return appendFriendTypingSSEJSON(dst, typed), true
	case friendshipUpdatedSSEPayload:
		return appendFriendshipUpdatedSSEJSON(dst, &typed), true
	case *friendshipUpdatedSSEPayload:
		if typed == nil {
			return append(dst, "null"...), true
		}
		return appendFriendshipUpdatedSSEJSON(dst, typed), true
	case friendResyncSSEPayload:
		return appendResyncPayloadJSON(dst, typed.Type, typed.CreatedAt), true
	case *friendResyncSSEPayload:
		if typed == nil {
			return append(dst, "null"...), true
		}
		return appendResyncPayloadJSON(dst, typed.Type, typed.CreatedAt), true
	default:
		return nil, false
	}
}

func encodeSSEPayloadPooled(payload any) ([]byte, *[]byte, *bytes.Buffer, error) {
	bp := borrowJSONByteSlice()
	if out, ok := appendSSEPayloadJSON(*bp, payload); ok {
		*bp = out
		return out, bp, nil, nil
	}
	releaseJSONByteSlice(bp)
	buf := jsonBufferPool.Get().(*bytes.Buffer)
	buf.Reset()
	if err := jsonv2.MarshalWrite(buf, payload, jsonWriteOptsV1); err != nil {
		releaseJSONBuf(buf)
		return nil, nil, nil, err
	}
	return buf.Bytes(), nil, buf, nil
}

func releaseSSEPayloadPooled(bp *[]byte, buf *bytes.Buffer) {
	if bp != nil {
		releaseJSONByteSlice(bp)
	}
	if buf != nil {
		releaseJSONBuf(buf)
	}
}

func encodeSSEPayloadBytes(payload any) ([]byte, error) {
	bp := borrowJSONByteSlice()
	if out, ok := appendSSEPayloadJSON(*bp, payload); ok {
		*bp = out
		raw := make([]byte, len(out))
		copy(raw, out)
		releaseJSONByteSlice(bp)
		return raw, nil
	}
	releaseJSONByteSlice(bp)
	buf := jsonBufferPool.Get().(*bytes.Buffer)
	buf.Reset()
	err := jsonv2.MarshalWrite(buf, payload, jsonWriteOptsV1)
	if err != nil {
		if buf.Cap() <= maxPooledJSONBufCap {
			buf.Reset()
			jsonBufferPool.Put(buf)
		}
		return nil, err
	}
	raw := make([]byte, buf.Len())
	copy(raw, buf.Bytes())
	if buf.Cap() <= maxPooledJSONBufCap {
		buf.Reset()
		jsonBufferPool.Put(buf)
	}
	return raw, nil
}

func appendFriendEntrySliceJSON(dst []byte, entries []store.FriendEntry) []byte {
	if entries == nil {
		return append(dst, "null"...)
	}
	dst = append(dst, '[')
	for i := range entries {
		if i > 0 {
			dst = append(dst, ',')
		}
		dst = appendFriendEntryJSON(dst, &entries[i])
	}
	return append(dst, ']')
}

func appendFriendMessagesSliceJSON(dst []byte, messages []store.FriendMessage) []byte {
	if messages == nil {
		return append(dst, "null"...)
	}
	dst = append(dst, '[')
	for i := range messages {
		if i > 0 {
			dst = append(dst, ',')
		}
		dst = appendFriendMessageJSON(dst, &messages[i])
	}
	return append(dst, ']')
}

func appendFriendMessagesResultJSON(dst []byte, r *store.FriendMessagesResult) []byte {
	dst = append(dst, `{"friendship":`...)
	dst = appendFriendEntryJSON(dst, &r.Friendship)
	dst = append(dst, `,"messages":`...)
	dst = appendFriendMessagesSliceJSON(dst, r.Messages)
	dst = append(dst, `,"has_more":`...)
	dst = strconv.AppendBool(dst, r.HasMore)
	return append(dst, '}')
}

func appendFriendReactionResultJSON(dst []byte, r *store.FriendMessageReactionResult) []byte {
	dst = append(dst, `{"friendship_id":`...)
	dst = appendJSONString(dst, r.FriendshipID)
	dst = append(dst, `,"message_id":`...)
	dst = appendJSONString(dst, r.MessageID)
	if r.MyReaction != "" {
		dst = append(dst, `,"my_reaction":`...)
		dst = appendJSONString(dst, r.MyReaction)
	}
	dst = append(dst, `,"reactions":`...)
	if r.Reactions == nil {
		dst = append(dst, "null"...)
	} else {
		dst = appendFriendReactionsJSON(dst, r.Reactions)
	}
	return append(dst, '}')
}

func appendCaseJSON(dst []byte, c *store.Case) []byte {
	dst = append(dst, `{"id":`...)
	dst = appendJSONString(dst, c.ID)
	dst = append(dst, `,"case_code":`...)
	dst = appendJSONString(dst, c.CaseCode)
	dst = append(dst, `,"school_id":`...)
	dst = appendJSONString(dst, c.SchoolID)
	dst = append(dst, `,"reporter_anon_code":`...)
	dst = appendJSONString(dst, c.ReporterAnonCode)
	dst = append(dst, `,"is_witness":`...)
	dst = strconv.AppendBool(dst, c.IsWitness)
	dst = append(dst, `,"category":`...)
	dst = appendJSONString(dst, c.Category)
	dst = append(dst, `,"imminent_danger":`...)
	dst = strconv.AppendBool(dst, c.ImminentDanger)
	dst = append(dst, `,"repeated":`...)
	dst = strconv.AppendBool(dst, c.Repeated)
	dst = append(dst, `,"sleep_or_school_fear":`...)
	dst = strconv.AppendBool(dst, c.SleepOrSchoolFear)
	dst = append(dst, `,"lane":`...)
	dst = appendJSONString(dst, c.Lane)
	dst = append(dst, `,"status":`...)
	dst = appendJSONString(dst, c.Status)
	if c.AssignedTo != "" {
		dst = append(dst, `,"assigned_to":`...)
		dst = appendJSONString(dst, c.AssignedTo)
	}
	if c.AssignedToName != "" {
		dst = append(dst, `,"assigned_to_name":`...)
		dst = appendJSONString(dst, c.AssignedToName)
	}
	dst = append(dst, `,"escalated_to_school":`...)
	dst = strconv.AppendBool(dst, c.EscalatedToSchool)
	if c.Description != "" {
		dst = append(dst, `,"description":`...)
		dst = appendJSONString(dst, c.Description)
	}
	if c.IncidentLocation != "" {
		dst = append(dst, `,"incident_location":`...)
		dst = appendJSONString(dst, c.IncidentLocation)
	}
	if c.OccurredAt != "" {
		dst = append(dst, `,"occurred_at":`...)
		dst = appendJSONString(dst, c.OccurredAt)
	}
	if c.SLADueAt != "" {
		dst = append(dst, `,"sla_due_at":`...)
		dst = appendJSONString(dst, c.SLADueAt)
	}
	if c.ResolutionNote != "" {
		dst = append(dst, `,"resolution_note":`...)
		dst = appendJSONString(dst, c.ResolutionNote)
	}
	dst = append(dst, `,"flagged_unreliable":`...)
	dst = strconv.AppendBool(dst, c.FlaggedUnreliable)
	dst = append(dst, `,"created_at":`...)
	dst = appendJSONString(dst, c.CreatedAt)
	dst = append(dst, `,"updated_at":`...)
	dst = appendJSONString(dst, c.UpdatedAt)
	if c.ClosedAt != "" {
		dst = append(dst, `,"closed_at":`...)
		dst = appendJSONString(dst, c.ClosedAt)
	}
	return append(dst, '}')
}

func appendCaseSliceJSON(dst []byte, cases []store.Case) []byte {
	if cases == nil {
		return append(dst, "null"...)
	}
	dst = append(dst, '[')
	for i := range cases {
		if i > 0 {
			dst = append(dst, ',')
		}
		dst = appendCaseJSON(dst, &cases[i])
	}
	return append(dst, ']')
}

func appendCaseMessageJSON(dst []byte, m *store.CaseMessage) []byte {
	dst = append(dst, `{"id":`...)
	dst = appendJSONString(dst, m.ID)
	dst = append(dst, `,"case_id":`...)
	dst = appendJSONString(dst, m.CaseID)
	dst = append(dst, `,"sender_role":`...)
	dst = appendJSONString(dst, m.SenderRole)
	dst = append(dst, `,"body":`...)
	dst = appendJSONString(dst, m.Body)
	dst = append(dst, `,"created_at":`...)
	dst = appendJSONString(dst, m.CreatedAt)
	return append(dst, '}')
}

func appendCaseAttachmentJSON(dst []byte, a *store.CaseAttachment) []byte {
	dst = append(dst, `{"id":`...)
	dst = appendJSONString(dst, a.ID)
	dst = append(dst, `,"case_id":`...)
	dst = appendJSONString(dst, a.CaseID)
	dst = append(dst, `,"sha256_hash":`...)
	dst = appendJSONString(dst, a.SHA256Hash)
	if a.FilePath != "" {
		dst = append(dst, `,"file_path":`...)
		dst = appendJSONString(dst, a.FilePath)
	}
	if a.MimeType != "" {
		dst = append(dst, `,"mime_type":`...)
		dst = appendJSONString(dst, a.MimeType)
	}
	if a.MetadataNote != "" {
		dst = append(dst, `,"metadata_note":`...)
		dst = appendJSONString(dst, a.MetadataNote)
	}
	dst = append(dst, `,"sensitive_under_18":`...)
	dst = strconv.AppendBool(dst, a.SensitiveUnder18)
	dst = append(dst, `,"created_at":`...)
	dst = appendJSONString(dst, a.CreatedAt)
	return append(dst, '}')
}

func appendCaseDetailJSON(dst []byte, d *store.CaseDetail) []byte {
	dst = append(dst, `{"case":`...)
	dst = appendCaseJSON(dst, &d.Case)
	dst = append(dst, `,"messages":`...)
	if d.Messages == nil {
		dst = append(dst, "null"...)
	} else {
		dst = append(dst, '[')
		for i := range d.Messages {
			if i > 0 {
				dst = append(dst, ',')
			}
			dst = appendCaseMessageJSON(dst, &d.Messages[i])
		}
		dst = append(dst, ']')
	}
	dst = append(dst, `,"attachments":`...)
	if d.Attachments == nil {
		dst = append(dst, "null"...)
	} else {
		dst = append(dst, '[')
		for i := range d.Attachments {
			if i > 0 {
				dst = append(dst, ',')
			}
			dst = appendCaseAttachmentJSON(dst, &d.Attachments[i])
		}
		dst = append(dst, ']')
	}
	return append(dst, '}')
}

func appendAuthResponseJSON(dst []byte, r *authResponse) []byte {
	dst = append(dst, `{"user":`...)
	dst = appendUserObjectJSON(dst, &r.User)
	dst = append(dst, `,"token":`...)
	dst = appendJSONString(dst, r.Token)
	return append(dst, '}')
}

func appendFriendsListResponseJSON(dst []byte, r *friendsListResponse) []byte {
	dst = append(dst, `{"friends":`...)
	dst = appendFriendEntrySliceJSON(dst, r.Friends)
	return append(dst, '}')
}

func appendMoodCheckinJSON(dst []byte, c *store.MoodCheckin) []byte {
	dst = append(dst, `{"id":`...)
	dst = appendJSONString(dst, c.ID)
	dst = append(dst, `,"user_id":`...)
	dst = appendJSONString(dst, c.UserID)
	if c.SchoolID != "" {
		dst = append(dst, `,"school_id":`...)
		dst = appendJSONString(dst, c.SchoolID)
	}
	dst = append(dst, `,"mood_level":`...)
	dst = strconv.AppendInt(dst, int64(c.MoodLevel), 10)
	if c.ContextTag != "" {
		dst = append(dst, `,"context_tag":`...)
		dst = appendJSONString(dst, c.ContextTag)
	}
	if c.Note != "" {
		dst = append(dst, `,"note":`...)
		dst = appendJSONString(dst, c.Note)
	}
	dst = append(dst, `,"created_at":`...)
	dst = appendJSONString(dst, c.CreatedAt)
	return append(dst, '}')
}

func appendCheckinsListResponseJSON(dst []byte, r *checkinsListResponse) []byte {
	dst = append(dst, `{"checkins":`...)
	if r.Checkins == nil {
		dst = append(dst, "null"...)
	} else {
		dst = append(dst, '[')
		for i := range r.Checkins {
			if i > 0 {
				dst = append(dst, ',')
			}
			dst = appendMoodCheckinJSON(dst, &r.Checkins[i])
		}
		dst = append(dst, ']')
	}
	return append(dst, '}')
}

func appendMoodCheckinResultJSON(dst []byte, r *store.MoodCheckinResult) []byte {
	dst = append(dst, `{"checkin":`...)
	dst = appendMoodCheckinJSON(dst, &r.Checkin)
	dst = append(dst, `,"suggest_support":`...)
	dst = strconv.AppendBool(dst, r.SuggestSupport)
	return append(dst, '}')
}

func appendWHO5AssessmentJSON(dst []byte, a *store.WHO5Assessment) []byte {
	dst = append(dst, `{"id":`...)
	dst = appendJSONString(dst, a.ID)
	dst = append(dst, `,"user_id":`...)
	dst = appendJSONString(dst, a.UserID)
	dst = append(dst, `,"q1":`...)
	dst = strconv.AppendInt(dst, int64(a.Q1), 10)
	dst = append(dst, `,"q2":`...)
	dst = strconv.AppendInt(dst, int64(a.Q2), 10)
	dst = append(dst, `,"q3":`...)
	dst = strconv.AppendInt(dst, int64(a.Q3), 10)
	dst = append(dst, `,"q4":`...)
	dst = strconv.AppendInt(dst, int64(a.Q4), 10)
	dst = append(dst, `,"q5":`...)
	dst = strconv.AppendInt(dst, int64(a.Q5), 10)
	dst = append(dst, `,"total_score":`...)
	dst = strconv.AppendInt(dst, int64(a.TotalScore), 10)
	dst = append(dst, `,"created_at":`...)
	dst = appendJSONString(dst, a.CreatedAt)
	return append(dst, '}')
}

func appendAssessmentsListResponseJSON(dst []byte, r *assessmentsListResponse) []byte {
	dst = append(dst, `{"assessments":`...)
	if r.Assessments == nil {
		dst = append(dst, "null"...)
	} else {
		dst = append(dst, '[')
		for i := range r.Assessments {
			if i > 0 {
				dst = append(dst, ',')
			}
			dst = appendWHO5AssessmentJSON(dst, &r.Assessments[i])
		}
		dst = append(dst, ']')
	}
	return append(dst, '}')
}

func appendWHO5ResultJSON(dst []byte, r *store.WHO5Result) []byte {
	dst = append(dst, `{"assessment":`...)
	dst = appendWHO5AssessmentJSON(dst, &r.Assessment)
	dst = append(dst, `,"suggest_counselor":`...)
	dst = strconv.AppendBool(dst, r.SuggestCounselor)
	dst = append(dst, `,"guidance_note":`...)
	dst = appendJSONString(dst, r.GuidanceNote)
	return append(dst, '}')
}

func appendHeatmapBucketsJSON(dst []byte, buckets []store.HeatmapBucket) []byte {
	if buckets == nil {
		return append(dst, "null"...)
	}
	dst = append(dst, '[')
	for i := range buckets {
		if i > 0 {
			dst = append(dst, ',')
		}
		dst = append(dst, `{"key":`...)
		dst = appendJSONString(dst, buckets[i].Key)
		dst = append(dst, `,"count":`...)
		dst = strconv.AppendInt(dst, int64(buckets[i].Count), 10)
		dst = append(dst, '}')
	}
	return append(dst, ']')
}

func appendSchoolHeatmapJSON(dst []byte, h *store.SchoolHeatmap) []byte {
	dst = append(dst, `{"school_id":`...)
	dst = appendJSONString(dst, h.SchoolID)
	dst = append(dst, `,"days":`...)
	dst = strconv.AppendInt(dst, int64(h.Days), 10)
	dst = append(dst, `,"min_reporters":`...)
	dst = strconv.AppendInt(dst, int64(h.MinReporters), 10)
	dst = append(dst, `,"sufficient_sample":`...)
	dst = strconv.AppendBool(dst, h.SufficientSample)
	dst = append(dst, `,"distinct_reporters":`...)
	dst = strconv.AppendInt(dst, int64(h.DistinctReporters), 10)
	dst = append(dst, `,"total_cases":`...)
	dst = strconv.AppendInt(dst, int64(h.TotalCases), 10)
	dst = append(dst, `,"by_location":`...)
	dst = appendHeatmapBucketsJSON(dst, h.ByLocation)
	dst = append(dst, `,"by_time_bucket":`...)
	dst = appendHeatmapBucketsJSON(dst, h.ByTimeBucket)
	dst = append(dst, `,"by_category":`...)
	dst = appendHeatmapBucketsJSON(dst, h.ByCategory)
	return append(dst, '}')
}

func appendSimpleJSONFloat64(dst []byte, f float64) ([]byte, bool) {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return nil, false
	}
	if f == 0 {
		if math.Signbit(f) {
			return nil, false
		}
		return append(dst, '0'), true
	}
	abs := math.Abs(f)
	if abs < 1e-6 || abs >= 1e21 {
		return nil, false
	}
	return strconv.AppendFloat(dst, f, 'f', -1, 64), true
}

func appendSchoolMoodSummaryJSON(dst []byte, s *store.SchoolMoodSummary) ([]byte, bool) {
	dst = append(dst, `{"school_id":`...)
	dst = appendJSONString(dst, s.SchoolID)
	dst = append(dst, `,"days":`...)
	dst = strconv.AppendInt(dst, int64(s.Days), 10)
	dst = append(dst, `,"min_students":`...)
	dst = strconv.AppendInt(dst, int64(s.MinStudents), 10)
	dst = append(dst, `,"sufficient_sample":`...)
	dst = strconv.AppendBool(dst, s.SufficientSample)
	if s.UniqueStudents != 0 {
		dst = append(dst, `,"unique_students":`...)
		dst = strconv.AppendInt(dst, int64(s.UniqueStudents), 10)
	}
	dst = append(dst, `,"daily":`...)
	if s.Daily == nil {
		dst = append(dst, "null"...)
	} else {
		dst = append(dst, '[')
		for i := range s.Daily {
			if i > 0 {
				dst = append(dst, ',')
			}
			d := &s.Daily[i]
			dst = append(dst, `{"date":`...)
			dst = appendJSONString(dst, d.Date)
			dst = append(dst, `,"avg_mood":`...)
			var ok bool
			dst, ok = appendSimpleJSONFloat64(dst, d.AvgMood)
			if !ok {
				return nil, false
			}
			dst = append(dst, `,"checkin_count":`...)
			dst = strconv.AppendInt(dst, int64(d.CheckinCount), 10)
			dst = append(dst, '}')
		}
		dst = append(dst, ']')
	}
	return append(dst, '}'), true
}

func appendSchoolJSON(dst []byte, s *store.School) []byte {
	dst = append(dst, `{"id":`...)
	dst = appendJSONString(dst, s.ID)
	dst = append(dst, `,"name":`...)
	dst = appendJSONString(dst, s.Name)
	dst = append(dst, `,"level":`...)
	dst = appendJSONString(dst, s.Level)
	dst = append(dst, `,"sla_orange_mins":`...)
	dst = strconv.AppendInt(dst, int64(s.SLAOrangeMins), 10)
	dst = append(dst, `,"sla_yellow_mins":`...)
	dst = strconv.AppendInt(dst, int64(s.SLAYellowMins), 10)
	dst = append(dst, `,"created_at":`...)
	dst = appendJSONString(dst, s.CreatedAt)
	return append(dst, '}')
}

func appendSchoolSliceJSON(dst []byte, schools []store.School) []byte {
	if schools == nil {
		return append(dst, "null"...)
	}
	dst = append(dst, '[')
	for i := range schools {
		if i > 0 {
			dst = append(dst, ',')
		}
		dst = appendSchoolJSON(dst, &schools[i])
	}
	return append(dst, ']')
}

func appendAdminManagedUserJSON(dst []byte, u *store.AdminManagedUser) []byte {
	dst = append(dst, `{"id":`...)
	dst = appendJSONString(dst, u.ID)
	dst = append(dst, `,"username":`...)
	dst = appendJSONString(dst, u.Username)
	if u.Name != "" {
		dst = append(dst, `,"name":`...)
		dst = appendJSONString(dst, u.Name)
	}
	dst = append(dst, `,"role":`...)
	dst = appendJSONString(dst, u.Role)
	if u.SchoolID != "" {
		dst = append(dst, `,"school_id":`...)
		dst = appendJSONString(dst, u.SchoolID)
	}
	if len(u.SchoolIDs) > 0 {
		dst = append(dst, `,"school_ids":[`...)
		for i, sid := range u.SchoolIDs {
			if i > 0 {
				dst = append(dst, ',')
			}
			dst = appendJSONString(dst, sid)
		}
		dst = append(dst, ']')
	}
	dst = append(dst, `,"status":`...)
	dst = appendJSONString(dst, u.Status)
	if u.CreatedAt != "" {
		dst = append(dst, `,"created_at":`...)
		dst = appendJSONString(dst, u.CreatedAt)
	}
	return append(dst, '}')
}

func appendAdminManagedUserSliceJSON(dst []byte, users []store.AdminManagedUser) []byte {
	if users == nil {
		return append(dst, "null"...)
	}
	dst = append(dst, '[')
	for i := range users {
		if i > 0 {
			dst = append(dst, ',')
		}
		dst = appendAdminManagedUserJSON(dst, &users[i])
	}
	return append(dst, ']')
}

func appendInviteCodeJSON(dst []byte, ic *store.InviteCode) []byte {
	dst = append(dst, `{"code":`...)
	dst = appendJSONString(dst, ic.Code)
	dst = append(dst, `,"school_id":`...)
	dst = appendJSONString(dst, ic.SchoolID)
	dst = append(dst, `,"max_uses":`...)
	dst = strconv.AppendInt(dst, int64(ic.MaxUses), 10)
	dst = append(dst, `,"used_count":`...)
	dst = strconv.AppendInt(dst, int64(ic.UsedCount), 10)
	dst = append(dst, `,"expires_at":`...)
	dst = appendJSONString(dst, ic.ExpiresAt)
	dst = append(dst, `,"created_at":`...)
	dst = appendJSONString(dst, ic.CreatedAt)
	return append(dst, '}')
}

func appendInviteCodeSliceJSON(dst []byte, codes []store.InviteCode) []byte {
	if codes == nil {
		return append(dst, "null"...)
	}
	dst = append(dst, '[')
	for i := range codes {
		if i > 0 {
			dst = append(dst, ',')
		}
		dst = appendInviteCodeJSON(dst, &codes[i])
	}
	return append(dst, ']')
}

func appendFastPayloadJSON(dst []byte, payload any) ([]byte, bool) {
	switch v := payload.(type) {
	case *store.FriendMessagesResult:
		if v == nil {
			return append(dst, "null"...), true
		}
		return appendFriendMessagesResultJSON(dst, v), true
	case store.FriendMessagesResult:
		return appendFriendMessagesResultJSON(dst, &v), true
	case *[]store.FriendEntry:
		if v == nil {
			return append(dst, "null"...), true
		}
		return appendFriendEntrySliceJSON(dst, *v), true
	case []store.FriendEntry:
		return appendFriendEntrySliceJSON(dst, v), true
	case *store.FriendEntry:
		if v == nil {
			return append(dst, "null"...), true
		}
		return appendFriendEntryJSON(dst, v), true
	case store.FriendEntry:
		return appendFriendEntryJSON(dst, &v), true
	case *store.FriendMessage:
		if v == nil {
			return append(dst, "null"...), true
		}
		return appendFriendMessageJSON(dst, v), true
	case store.FriendMessage:
		return appendFriendMessageJSON(dst, &v), true
	case *store.FriendMessageReactionResult:
		if v == nil {
			return append(dst, "null"...), true
		}
		return appendFriendReactionResultJSON(dst, v), true
	case store.FriendMessageReactionResult:
		return appendFriendReactionResultJSON(dst, &v), true
	case *[]store.Case:
		if v == nil {
			return append(dst, "null"...), true
		}
		return appendCaseSliceJSON(dst, *v), true
	case []store.Case:
		return appendCaseSliceJSON(dst, v), true
	case *store.Case:
		if v == nil {
			return append(dst, "null"...), true
		}
		return appendCaseJSON(dst, v), true
	case store.Case:
		return appendCaseJSON(dst, &v), true
	case *store.CaseDetail:
		if v == nil {
			return append(dst, "null"...), true
		}
		return appendCaseDetailJSON(dst, v), true
	case store.CaseDetail:
		return appendCaseDetailJSON(dst, &v), true
	case *store.CaseMessage:
		if v == nil {
			return append(dst, "null"...), true
		}
		return appendCaseMessageJSON(dst, v), true
	case store.CaseMessage:
		return appendCaseMessageJSON(dst, &v), true
	case *store.CaseAttachment:
		if v == nil {
			return append(dst, "null"...), true
		}
		return appendCaseAttachmentJSON(dst, v), true
	case store.CaseAttachment:
		return appendCaseAttachmentJSON(dst, &v), true
	case *authResponse:
		if v == nil {
			return append(dst, "null"...), true
		}
		return appendAuthResponseJSON(dst, v), true
	case authResponse:
		return appendAuthResponseJSON(dst, &v), true
	case *friendsListResponse:
		if v == nil {
			return append(dst, "null"...), true
		}
		return appendFriendsListResponseJSON(dst, v), true
	case friendsListResponse:
		return appendFriendsListResponseJSON(dst, &v), true
	case *store.User:
		if v == nil {
			return append(dst, "null"...), true
		}
		return appendUserObjectJSON(dst, v), true
	case store.User:
		return appendUserObjectJSON(dst, &v), true
	case *checkinsListResponse:
		if v == nil {
			return append(dst, "null"...), true
		}
		return appendCheckinsListResponseJSON(dst, v), true
	case checkinsListResponse:
		return appendCheckinsListResponseJSON(dst, &v), true
	case *assessmentsListResponse:
		if v == nil {
			return append(dst, "null"...), true
		}
		return appendAssessmentsListResponseJSON(dst, v), true
	case assessmentsListResponse:
		return appendAssessmentsListResponseJSON(dst, &v), true
	case *store.MoodCheckinResult:
		if v == nil {
			return append(dst, "null"...), true
		}
		return appendMoodCheckinResultJSON(dst, v), true
	case store.MoodCheckinResult:
		return appendMoodCheckinResultJSON(dst, &v), true
	case *store.WHO5Result:
		if v == nil {
			return append(dst, "null"...), true
		}
		return appendWHO5ResultJSON(dst, v), true
	case store.WHO5Result:
		return appendWHO5ResultJSON(dst, &v), true
	case *store.SchoolHeatmap:
		if v == nil {
			return append(dst, "null"...), true
		}
		return appendSchoolHeatmapJSON(dst, v), true
	case store.SchoolHeatmap:
		return appendSchoolHeatmapJSON(dst, &v), true
	case *store.SchoolMoodSummary:
		if v == nil {
			return append(dst, "null"...), true
		}
		return appendSchoolMoodSummaryJSON(dst, v)
	case store.SchoolMoodSummary:
		return appendSchoolMoodSummaryJSON(dst, &v)
	case *[]store.School:
		if v == nil {
			return append(dst, "null"...), true
		}
		return appendSchoolSliceJSON(dst, *v), true
	case []store.School:
		return appendSchoolSliceJSON(dst, v), true
	case *store.School:
		if v == nil {
			return append(dst, "null"...), true
		}
		return appendSchoolJSON(dst, v), true
	case store.School:
		return appendSchoolJSON(dst, &v), true
	case *[]store.AdminManagedUser:
		if v == nil {
			return append(dst, "null"...), true
		}
		return appendAdminManagedUserSliceJSON(dst, *v), true
	case []store.AdminManagedUser:
		return appendAdminManagedUserSliceJSON(dst, v), true
	case *store.AdminManagedUser:
		if v == nil {
			return append(dst, "null"...), true
		}
		return appendAdminManagedUserJSON(dst, v), true
	case store.AdminManagedUser:
		return appendAdminManagedUserJSON(dst, &v), true
	case *[]store.InviteCode:
		if v == nil {
			return append(dst, "null"...), true
		}
		return appendInviteCodeSliceJSON(dst, *v), true
	case []store.InviteCode:
		return appendInviteCodeSliceJSON(dst, v), true
	case *store.InviteCode:
		if v == nil {
			return append(dst, "null"...), true
		}
		return appendInviteCodeJSON(dst, v), true
	case store.InviteCode:
		return appendInviteCodeJSON(dst, &v), true
	case statusResponse:
		dst = append(dst, `{"status":`...)
		dst = appendJSONString(dst, v.Status)
		return append(dst, '}'), true
	case *statusResponse:
		if v == nil {
			return append(dst, "null"...), true
		}
		dst = append(dst, `{"status":`...)
		dst = appendJSONString(dst, v.Status)
		return append(dst, '}'), true
	case passcodeValidResponse:
		dst = append(dst, `{"valid":`...)
		dst = strconv.AppendBool(dst, v.Valid)
		return append(dst, '}'), true
	case deletedCaseResponse:
		dst = append(dst, `{"status":`...)
		dst = appendJSONString(dst, v.Status)
		dst = append(dst, `,"case_id":`...)
		dst = appendJSONString(dst, v.CaseID)
		dst = append(dst, `,"case_code":`...)
		dst = appendJSONString(dst, v.CaseCode)
		return append(dst, '}'), true
	default:
		return nil, false
	}
}

func estimateFriendMessageBytes(m *store.FriendMessage) int {
	size := 320 + len(m.Body) + len(m.Reactions)*64
	if m.ReplyTo != nil {
		size += 96 + len(m.ReplyTo.Body)
	}
	return size
}

func estimateCaseBytes(c *store.Case) int {
	return 576 + len(c.Description) + len(c.ResolutionNote) + len(c.IncidentLocation)
}

func estimateFastPayloadBytes(payload any) int {
	switch typed := payload.(type) {
	case *store.FriendMessagesResult:
		if typed == nil {
			return 8
		}
		return 448 + len(typed.Friendship.LastMessageBody) + len(typed.Messages)*512
	case store.FriendMessagesResult:
		return 448 + len(typed.Friendship.LastMessageBody) + len(typed.Messages)*512
	case *[]store.FriendEntry:
		if typed == nil {
			return 8
		}
		return 32 + len(*typed)*448
	case []store.FriendEntry:
		return 32 + len(typed)*448
	case *store.FriendEntry:
		if typed == nil {
			return 8
		}
		return 384 + len(typed.DisplayName) + len(typed.LastMessageBody)
	case store.FriendEntry:
		return 384 + len(typed.DisplayName) + len(typed.LastMessageBody)
	case *store.FriendMessage:
		if typed == nil {
			return 8
		}
		return estimateFriendMessageBytes(typed)
	case store.FriendMessage:
		return estimateFriendMessageBytes(&typed)
	case *store.FriendMessageReactionResult:
		if typed == nil {
			return 8
		}
		return 128 + len(typed.Reactions)*64
	case store.FriendMessageReactionResult:
		return 128 + len(typed.Reactions)*64
	case *[]store.Case:
		if typed == nil {
			return 8
		}
		return 32 + len(*typed)*896
	case []store.Case:
		return 32 + len(typed)*896
	case *store.Case:
		if typed == nil {
			return 8
		}
		return estimateCaseBytes(typed)
	case store.Case:
		return estimateCaseBytes(&typed)
	case *store.CaseDetail:
		if typed == nil {
			return 8
		}
		return 64 + estimateCaseBytes(&typed.Case) + len(typed.Messages)*384 + len(typed.Attachments)*384
	case store.CaseDetail:
		return 64 + estimateCaseBytes(&typed.Case) + len(typed.Messages)*384 + len(typed.Attachments)*384
	case *store.CaseMessage:
		if typed == nil {
			return 8
		}
		return 256 + len(typed.Body)
	case store.CaseMessage:
		return 256 + len(typed.Body)
	case *store.CaseAttachment:
		if typed == nil {
			return 8
		}
		return 320 + len(typed.FilePath) + len(typed.MetadataNote)
	case store.CaseAttachment:
		return 320 + len(typed.FilePath) + len(typed.MetadataNote)
	case *authResponse:
		if typed == nil {
			return 8
		}
		return 512 + len(typed.Token)
	case authResponse:
		return 512 + len(typed.Token)
	case *friendsListResponse:
		if typed == nil {
			return 8
		}
		return 32 + len(typed.Friends)*448
	case friendsListResponse:
		return 32 + len(typed.Friends)*448
	case *store.User:
		if typed == nil {
			return 8
		}
		return 384
	case store.User:
		return 384
	case *checkinsListResponse:
		if typed == nil {
			return 8
		}
		return 32 + len(typed.Checkins)*288
	case checkinsListResponse:
		return 32 + len(typed.Checkins)*288
	case *assessmentsListResponse:
		if typed == nil {
			return 8
		}
		return 32 + len(typed.Assessments)*224
	case assessmentsListResponse:
		return 32 + len(typed.Assessments)*224
	case *store.MoodCheckinResult:
		if typed == nil {
			return 8
		}
		return 288 + len(typed.Checkin.Note)
	case store.MoodCheckinResult:
		return 288 + len(typed.Checkin.Note)
	case *store.WHO5Result:
		if typed == nil {
			return 8
		}
		return 256 + len(typed.GuidanceNote)
	case store.WHO5Result:
		return 256 + len(typed.GuidanceNote)
	case *store.SchoolHeatmap:
		if typed == nil {
			return 8
		}
		return 256 + (len(typed.ByLocation)+len(typed.ByTimeBucket)+len(typed.ByCategory))*48
	case store.SchoolHeatmap:
		return 256 + (len(typed.ByLocation)+len(typed.ByTimeBucket)+len(typed.ByCategory))*48
	case *store.SchoolMoodSummary:
		if typed == nil {
			return 8
		}
		return 192 + len(typed.Daily)*64
	case store.SchoolMoodSummary:
		return 192 + len(typed.Daily)*64
	case *[]store.School:
		if typed == nil {
			return 8
		}
		return 32 + len(*typed)*256
	case []store.School:
		return 32 + len(typed)*256
	case *store.School:
		if typed == nil {
			return 8
		}
		return 256 + len(typed.Name)
	case store.School:
		return 256 + len(typed.Name)
	case *[]store.AdminManagedUser:
		if typed == nil {
			return 8
		}
		return 32 + len(*typed)*320
	case []store.AdminManagedUser:
		return 32 + len(typed)*320
	case *store.AdminManagedUser:
		if typed == nil {
			return 8
		}
		return 256 + len(typed.SchoolIDs)*32
	case store.AdminManagedUser:
		return 256 + len(typed.SchoolIDs)*32
	case *[]store.InviteCode:
		if typed == nil {
			return 8
		}
		return 32 + len(*typed)*224
	case []store.InviteCode:
		return 32 + len(typed)*224
	case *store.InviteCode:
		if typed == nil {
			return 8
		}
		return 256
	case store.InviteCode:
		return 256
	case statusResponse:
		return 32 + len(typed.Status)
	case *statusResponse:
		if typed == nil {
			return 8
		}
		return 32 + len(typed.Status)
	case passcodeValidResponse:
		return 32
	case deletedCaseResponse:
		return 128 + len(typed.Status) + len(typed.CaseID) + len(typed.CaseCode)
	default:
		return 0
	}
}

func appendFastPayloadJSONLine(buf *bytes.Buffer, payload any) bool {
	if est := estimateFastPayloadBytes(payload); est > 0 {
		buf.Grow(est)
	}
	out, ok := appendFastPayloadJSON(buf.AvailableBuffer(), payload)
	if !ok {
		return false
	}
	out = append(out, '\n')
	buf.Write(out)
	return true
}
