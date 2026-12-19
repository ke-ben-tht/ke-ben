package store

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"
)

func FuzzAuditDetailJSON(f *testing.F) {
	f.Add("", "")
	f.Add("KB-123456", "sch_abc")
	f.Add("quote\"backslash\\slash/", "ctrl\x00\x01\b\f\n\r\t\x1f")
	f.Add("line\u2028para\u2029", "invalid\xff\xfeutf8")
	f.Add("Hồ sơ <html> & 'test'", "Trường THPT Nguyễn Du")

	f.Fuzz(func(t *testing.T, caseCode, schoolID string) {
		gotStr := appendJSONString(nil, caseCode)
		if !json.Valid(gotStr) {
			t.Fatalf("appendJSONString(%q) produced invalid JSON: %q", caseCode, gotStr)
		}
		for _, b := range gotStr {
			if b < 0x20 {
				t.Fatalf("appendJSONString(%q) left raw control byte 0x%02x in %q", caseCode, b, gotStr)
			}
		}
		if bytes.Contains(gotStr, []byte("\u2028")) || bytes.Contains(gotStr, []byte("\u2029")) {
			t.Fatalf("appendJSONString(%q) left unescaped line/paragraph separator in %q", caseCode, gotStr)
		}

		var gotCode string
		if err := json.Unmarshal(gotStr, &gotCode); err != nil {
			t.Fatalf("unmarshal appendJSONString(%q): %v", caseCode, err)
		}
		stdCodeBytes, err := json.Marshal(caseCode)
		if err != nil {
			t.Fatalf("stdlib Marshal(%q): %v", caseCode, err)
		}
		var wantCode string
		if err := json.Unmarshal(stdCodeBytes, &wantCode); err != nil {
			t.Fatalf("unmarshal stdlib(%q): %v", caseCode, err)
		}
		if gotCode != wantCode {
			t.Fatalf("appendJSONString(%q) decoded %q, want %q", caseCode, gotCode, wantCode)
		}

		gotObj := appendAuditCaseSchoolJSON(nil, caseCode, schoolID)
		if !json.Valid(gotObj) {
			t.Fatalf("appendAuditCaseSchoolJSON produced invalid JSON: %q", gotObj)
		}
		var decoded struct {
			CaseCode string `json:"case_code"`
			SchoolID string `json:"school_id"`
		}
		if err := json.Unmarshal(gotObj, &decoded); err != nil {
			t.Fatalf("unmarshal appendAuditCaseSchoolJSON: %v", err)
		}
		stdSchoolBytes, err := json.Marshal(schoolID)
		if err != nil {
			t.Fatalf("stdlib Marshal schoolID(%q): %v", schoolID, err)
		}
		var wantSchool string
		if err := json.Unmarshal(stdSchoolBytes, &wantSchool); err != nil {
			t.Fatalf("unmarshal stdlib schoolID(%q): %v", schoolID, err)
		}
		if decoded.CaseCode != wantCode || decoded.SchoolID != wantSchool {
			t.Fatalf("roundtrip mismatch: got (%q, %q), want (%q, %q)", decoded.CaseCode, decoded.SchoolID, wantCode, wantSchool)
		}

		arrValues := []string{caseCode, schoolID}
		gotArr := appendJSONStringArray(nil, arrValues)
		if !json.Valid(gotArr) {
			t.Fatalf("appendJSONStringArray produced invalid JSON: %q", gotArr)
		}
		var decodedArr []string
		if err := json.Unmarshal(gotArr, &decodedArr); err != nil {
			t.Fatalf("unmarshal appendJSONStringArray: %v", err)
		}
		if len(decodedArr) != 2 || decodedArr[0] != wantCode || decodedArr[1] != wantSchool {
			t.Fatalf("appendJSONStringArray decoded %q, want [%q, %q]", decodedArr, wantCode, wantSchool)
		}
	})
}

func FuzzCaseKeysetCursor(f *testing.F) {
	f.Add("", "", "sch_1", int64(10), 0, 1, 0, "2026-04-19T10:00:00.000000Z", "2026-04-19T09:00:00.000000Z", 50)
	f.Add(LaneRed, CaseStatusNew, "sch_1", int64(0), 1, 3, 1, "", "", -5)
	f.Add(LaneOrange, "", "sch_2", int64(-1), 0, 2, 0, "bad-ts", "bad-ts", 999999)
	f.Add("", CaseStatusClosed, "", int64(999999), 1, 0, 1, "2026-01-01T00:00:00Z", "2026-01-01T00:00:00Z", 0)
	f.Add("invalid_lane", "invalid_status", "sch_x", int64(42), 2, -1, 5, "\x00", "..", 1)

	f.Fuzz(func(t *testing.T, laneFilter, statusFilter, schoolID string, rowid int64, closedRank, laneRank, noSLARank int, slaDueAt, createdAt string, limit int) {
		anchor := caseKeysetAnchor{
			schoolID:   schoolID,
			rowid:      rowid,
			closedRank: closedRank,
			laneRank:   laneRank,
			noSLARank:  noSLARank,
			slaDueAt:   slaDueAt,
			createdAt:  createdAt,
		}
		mode, resolved := resolveCaseKeysetSeekMode(laneFilter, statusFilter, anchor)
		switch mode {
		case caseKeysetSeekAfter, caseKeysetSeekFromStart, caseKeysetSeekEmpty:
		default:
			t.Fatalf("invalid caseKeysetSeekMode: %d", mode)
		}
		if laneFilter == "" && statusFilter == "" {
			if mode != caseKeysetSeekAfter || resolved != anchor {
				t.Fatalf("unfiltered keyset seek altered anchor: mode=%d got=%+v want=%+v", mode, resolved, anchor)
			}
		}

		clamped := ClampCaseListLimit(limit)
		if clamped < 1 || clamped > maxCaseListLimit {
			t.Fatalf("ClampCaseListLimit(%d) = %d out of [1, %d]", limit, clamped, maxCaseListLimit)
		}

		args := appendCaseKeyQueryArgs(nil, schoolID, laneFilter, statusFilter, lanePriorityRank(laneFilter), mode == caseKeysetSeekAfter, resolved, clamped)
		expectedArgs := 2
		if statusFilter != "" {
			expectedArgs++
		}
		if laneFilter != "" {
			expectedArgs++
		}
		if mode == caseKeysetSeekAfter {
			switch {
			case laneFilter == "" && statusFilter == "":
				expectedArgs += 6
			case laneFilter == "" && statusFilter != "":
				expectedArgs += 5
			case laneFilter != "" && statusFilter == "":
				expectedArgs += 5
			default:
				expectedArgs += 4
			}
		}
		if len(args) != expectedArgs {
			t.Fatalf("appendCaseKeyQueryArgs len=%d want=%d (lane=%q status=%q mode=%d)", len(args), expectedArgs, laneFilter, statusFilter, mode)
		}
	})
}

func FuzzEvidencePathAndMIME(f *testing.F) {
	f.Add([]byte("\x89PNG\r\n\x1a\n00000000"), "image/png", "cas_123", "att_456", ".att-stage-abc", "photo.png")
	f.Add([]byte("<html><script>alert(1)</script></html>"), "text/html", "../etc", "att/1", "..\\stage", "anhNong.jpg")
	f.Add([]byte("<svg xmlns=\"http://www.w3.org/2000/svg\"></svg>"), "image/svg+xml", ".stage", ".", "", "a\x00b.png")
	f.Add([]byte("%PDF-1.7\nhello"), "application/pdf; charset=utf-8", "cas_ok", "att\x00bad", ".stage", "normal_file.pdf")
	f.Add([]byte("plain text note"), "image/jpg", "cas..1", "att_1", ".att-stage-1", "IMG_2026_Selfie.JPG")

	f.Fuzz(func(t *testing.T, content []byte, rawMIME, caseID, attachmentID, stageName, fileName string) {
		detected, detectErr := validateAttachmentContentMIME(content)
		if detectErr == nil && len(content) > 0 {
			if _, ok := allowedSniffedAttachmentMIMETypes[detected]; !ok {
				t.Fatalf("validateAttachmentContentMIME allowed non-whitelisted MIME %q", detected)
			}
		}

		normalized, normErr := normalizeAndValidateAttachmentMIME(rawMIME)
		if normErr == nil && normalized != "" {
			if _, ok := allowedAttachmentMIMETypes[normalized]; !ok {
				t.Fatalf("normalizeAndValidateAttachmentMIME allowed non-whitelisted MIME %q", normalized)
			}
			for _, r := range normalized {
				if unicode.IsControl(r) {
					t.Fatalf("normalized MIME %q contains control rune", normalized)
				}
			}
		}

		if normalized != "" && normalized != "application/octet-stream" && detected != "" && normalized == detected {
			if !isCompatibleAttachmentMIME(normalized, detected) {
				t.Fatalf("identical MIME %q reported incompatible", normalized)
			}
		}

		for _, seg := range []string{caseID, attachmentID, stageName} {
			valid := validateEvidencePathSegment(seg, false)
			if valid {
				if seg == "" || seg == "." || seg == ".." || seg == ".stage" ||
					strings.Contains(seg, "..") || strings.ContainsAny(seg, `/\`) || strings.IndexByte(seg, 0) >= 0 {
					t.Fatalf("validateEvidencePathSegment accepted unsafe segment %q", seg)
				}
			}
		}

		if !validateEvidencePathSegment(caseID, false) ||
			!validateEvidencePathSegment(attachmentID, false) ||
			!validateEvidencePathSegment(stageName, false) {
			var nilStore Store
			if _, _, err := nilStore.promoteStagedEvidenceFile("/tmp/nonexistent", caseID, attachmentID, stageName); err == nil {
				t.Fatalf("promoteStagedEvidenceFile accepted unsafe segments (%q, %q, %q)", caseID, attachmentID, stageName)
			}
		}

		scannedName := normalizeAttachmentFileNameForScan(fileName)
		if utf8.ValidString(fileName) && !utf8.ValidString(scannedName) {
			t.Fatalf("normalizeAttachmentFileNameForScan broke UTF-8 validity for %q -> %q", fileName, scannedName)
		}
	})
}

func FuzzWellnessTimeParse(f *testing.F) {
	f.Add("2026-04-19T12:34:56.789012Z", int64(1776602096789012))
	f.Add("2026-04-19T12:34:56Z", int64(1776602096000000))
	f.Add("2026-04-19T12:34:56.12z", int64(1776602096120000))
	f.Add("2024-02-29T23:59:59.999999Z", int64(1709251199999999))
	f.Add("2025-02-29T10:00:00.000000Z", int64(1740823200000000))
	f.Add("2027-01-01T0:00:00Z", int64(1776602096120001))
	f.Add("2026-04-19T20:15:00+07:00", int64(1776600000000000))
	f.Add("2026-04-19 14:30", int64(1776600000000000))
	f.Add("khoảng 14h30 buổi chiều ở cổng trường", int64(1776600000000000))
	f.Add("khu vực nhà vệ sinh tối qua", int64(1776600000000000))
	f.Add("", int64(0))

	f.Fuzz(func(t *testing.T, raw string, nowMicro int64) {
		if parsedMicro, ok := parseMicroUTCISO(raw); ok {
			stdParsed, stdErr := time.Parse(timeLayout, raw)
			if stdErr != nil {
				t.Fatalf("parseMicroUTCISO(%q) succeeded, time.Parse failed: %v", raw, stdErr)
			}
			if !parsedMicro.Equal(stdParsed) {
				t.Fatalf("parseMicroUTCISO(%q) = %v, want %v", raw, parsedMicro, stdParsed)
			}
		}

		parsed, parseErr := ParseTime(raw)
		if nowMicro < -62135596800000000 {
			nowMicro = -62135596800000000
		}
		if nowMicro > 253402214400000000 {
			nowMicro = 253402214400000000
		}
		now := time.UnixMicro(nowMicro).UTC()
		clamped := clampMonotonicTime(now, raw)
		if parseErr == nil {
			latestTrunc := parsed.UTC().Truncate(time.Microsecond)
			if latestTrunc.Year() >= 1 && latestTrunc.Year() <= 9998 && now.Year() >= 1 && now.Year() <= 9998 {
				if !clamped.After(latestTrunc) {
					t.Fatalf("clampMonotonicTime(%v, %q) = %v not after %v", now, raw, clamped, latestTrunc)
				}
				if (strings.HasSuffix(raw, "Z") || strings.HasSuffix(raw, "z")) && clamped.Year() <= 9999 {
					if FormatTime(clamped) <= raw {
						t.Fatalf("FormatTime(clampMonotonicTime(%v, %q)) = %q <= %q", now, raw, FormatTime(clamped), raw)
					}
				}
			}
		}

		dateKey, fallbackStr, ok := parseVNDateKey(raw)
		if ok && dateKey != 0 {
			formatted := formatVNDateKey(dateKey)
			if len(formatted) != 10 {
				t.Fatalf("formatVNDateKey(%d) = %q, want len 10", dateKey, formatted)
			}
			if parseErr == nil && parsed.Year() >= 1 && parsed.Year() <= 9998 {
				vn := parsed.In(vnLocation)
				wantKey := uint32(vn.Year()*10000 + int(vn.Month())*100 + vn.Day())
				if dateKey != wantKey {
					t.Fatalf("parseVNDateKey(%q) = %d, want %d (fallback=%q)", raw, dateKey, wantKey, fallbackStr)
				}
			}
		}

		bucket := classifyTimeBucket(raw)
		switch bucket {
		case "06-12", "12-18", "18-22", "22-06", "unknown":
		default:
			t.Fatalf("classifyTimeBucket(%q) returned invalid bucket %q", raw, bucket)
		}

		if hour, isoOK := tryExtractISOHourVN(raw); isoOK {
			if hour < 0 || hour > 23 {
				t.Fatalf("tryExtractISOHourVN(%q) returned out-of-range hour %d", raw, hour)
			}
		}

		_ = startsWithLocationPreposition(raw)
	})
}
