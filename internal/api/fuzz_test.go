package api

import (
	"bytes"
	jsonv2 "encoding/json/v2"
	"math"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

func FuzzStripImageMetadata(f *testing.F) {
	f.Add([]byte{})
	f.Add([]byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0x00, 0x01, 0x01, 0x00, 0x00, 0x01, 0x00, 0x01, 0x00, 0x00, 0xFF, 0xD9})
	f.Add([]byte{0xFF, 0xD8, 0xFF, 0xE1, 0x00, 0x0C, 'E', 'x', 'i', 'f', 0, 0, 'G', 'P', 'S', '1', 0xFF, 0xDA, 0x00, 0x02, 0xAA, 0xFF, 0x00, 0xBB, 0xFF, 0xD9})
	f.Add([]byte{0xFF, 0xD8, 0xFF, 0xE1, 0xFF, 0xFF, 'E', 'x', 'i', 'f'})
	f.Add([]byte{0xFF, 0xD8, 0xFF, 0xE1, 0x00, 0x01, 0xAA})
	f.Add([]byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A, 0x00, 0x00, 0x00, 0x04, 'e', 'X', 'I', 'f', 't', 'e', 's', 't', 0, 0, 0, 0, 0, 0, 0, 0, 'I', 'E', 'N', 'D', 0, 0, 0, 0})
	f.Add([]byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A, 0xFF, 0xFF, 0xFF, 0xFF, 't', 'E', 'X', 't'})
	f.Add(buildTestWebP(0x20|webpVP8XFlagEXIF|webpVP8XFlagXMP, true, true))
	f.Add([]byte("RIFF\x10\x00\x00\x00WEBPEXIF\xFF\xFF\xFF\xFF"))
	f.Add([]byte("GIF89a\x01\x00\x01\x00\x00\x00\x00\x21\xFE\x04test\x00\x3B"))
	f.Add(append(makeISOBMFFFtyp("isom", "mp42"), makeISOBMFFBox("udta", []byte("GPS"))...))
	f.Add(append(makeISOBMFFFtyp("heic", "mif1"), makeISOBMFFFullBox("meta", 0, [3]byte{}, makeISOBMFFFullBox("iinf", 0, [3]byte{}, []byte{0, 0}))...))
	f.Add([]byte("%PDF-1.7\nhello world\n"))

	f.Fuzz(func(t *testing.T, raw []byte) {
		if len(raw) > 256*1024 {
			raw = raw[:256*1024]
		}
		out, stripped := stripImageMetadata(raw)
		if !stripped {
			if !bytes.Equal(out, raw) {
				t.Fatalf("stripImageMetadata returned stripped=false with modified bytes")
			}
			return
		}
		if len(out) > len(raw)+1 {
			t.Fatalf("stripImageMetadata expanded output from %d to %d bytes", len(raw), len(out))
		}
		out2, stripped2 := stripImageMetadata(out)
		if stripped2 || !bytes.Equal(out2, out) {
			t.Fatalf("stripImageMetadata not idempotent: len(raw)=%d len(out)=%d len(out2)=%d stripped2=%v", len(raw), len(out), len(out2), stripped2)
		}
	})
}

func FuzzClientIPWithTrusted(f *testing.F) {
	f.Add("203.0.113.10:44321", "198.51.100.7, 127.0.0.1", "198.51.100.8", "https", "127.0.0.0/8,::1/128")
	f.Add("127.0.0.1:54321", "198.51.100.1, 10.0.0.2, 127.0.0.1", "", "https", "127.0.0.0/8,10.0.0.0/8")
	f.Add("[::1]:12345", "2001:db8:abcd:1234::99", "2001:db8::1", "https, http", "::1/128")
	f.Add("[::ffff:203.0.113.5]:9000", "1.2.3.4", "5.6.7.8", "https", "none")
	f.Add("malformed-peer", "not-an-ip, , 127.0.0.1", "bad", "http", "127.0.0.1")

	f.Fuzz(func(t *testing.T, remoteAddr, xff, xRealIP, xProto, trustedRaw string) {
		trusted, _ := parseTrustedProxies(strings.Split(trustedRaw, ","))

		req := httptest.NewRequest(http.MethodGet, "/api/me", nil)
		req.RemoteAddr = remoteAddr
		if xff != "" {
			req.Header.Set("X-Forwarded-For", xff)
		}
		if xRealIP != "" {
			req.Header.Set("X-Real-IP", xRealIP)
		}
		if xProto != "" {
			req.Header.Set("X-Forwarded-Proto", xProto)
		}

		gotIP := clientIPWithTrusted(req, trusted)
		gotHTTPS := isHTTPSRequest(req, trusted)
		normalized := normalizeRateLimitIP(gotIP)

		if parsed, err := netip.ParseAddr(normalized); err == nil && parsed.Is6() {
			masked := netip.PrefixFrom(parsed, 64).Masked().Addr()
			if parsed != masked {
				t.Fatalf("normalizeRateLimitIP(%q) = %q did not mask IPv6 host bits", gotIP, normalized)
			}
		}

		if len(trusted) == 0 && gotHTTPS {
			t.Fatalf("isHTTPSRequest returned true with empty trusted proxies for proto=%q", xProto)
		}

		if ap, err := netip.ParseAddrPort(remoteAddr); err == nil {
			peer := ap.Addr().Unmap().WithZone("")
			if !isTrustedProxy(peer, trusted) {
				if gotIP != peer.String() {
					t.Fatalf("untrusted peer %q trusted spoofed headers: got %q", peer.String(), gotIP)
				}
				if gotHTTPS {
					t.Fatalf("untrusted peer %q trusted X-Forwarded-Proto=%q", peer.String(), xProto)
				}
			}
		}
	})
}

func FuzzSanitizeSensitiveMIME(f *testing.F) {
	f.Add("image/png", false, []byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A})
	f.Add("text/html", false, []byte("<html><script>alert(1)</script></html>"))
	f.Add("image/avif", true, []byte{0x00, 0x00, 0x00, 0x1c, 'f', 't', 'y', 'p', 'a', 'v', 'i', 'f'})
	f.Add("image/png; x=\"\u0085\"", true, []byte{})
	f.Add("application/x-msdownload", true, []byte("MZ\x90\x00"))
	f.Add("image/jpeg\r\nX-Injected: evil", true, []byte{0xFF, 0xD8, 0xFF, 0xE0})
	f.Add(strings.Repeat("a", 200), true, []byte("plain"))
	f.Add("   ", true, []byte{})

	f.Fuzz(func(t *testing.T, rawMIME string, isSensitive bool, sniffBytes []byte) {
		if len(sniffBytes) > attachmentSniffBytes {
			sniffBytes = sniffBytes[:attachmentSniffBytes]
		}
		_ = isAllowedEarlyAttachmentMIME(sniffBytes)

		nonSensitiveOut := sanitizeSensitiveMIME(rawMIME, false)
		if nonSensitiveOut != rawMIME {
			t.Fatalf("sanitizeSensitiveMIME(raw, false) coerced %q -> %q", rawMIME, nonSensitiveOut)
		}

		sensitiveOut := sanitizeSensitiveMIME(rawMIME, true)
		trimmed := strings.TrimSpace(sensitiveOut)
		if trimmed != "" {
			if !isAllowedEarlyDeclaredMIME(trimmed) {
				t.Fatalf("sanitizeSensitiveMIME(%q, true) = %q failed isAllowedEarlyDeclaredMIME", rawMIME, sensitiveOut)
			}
			if utf8.RuneCountInString(trimmed) > 128 {
				t.Fatalf("sanitizeSensitiveMIME(%q, true) exceeded 128 runes", rawMIME)
			}
			for _, r := range trimmed {
				if unicode.IsControl(r) {
					t.Fatalf("sanitizeSensitiveMIME(%q, true) leaked control rune U+%04X", rawMIME, r)
				}
			}
		}

		if isSensitive {
			_ = sanitizeSensitiveMIME(rawMIME, isSensitive)
		}
	})
}

func FuzzAppendJSONEscaped(f *testing.F) {
	f.Add("")
	f.Add("hello world")
	f.Add("Tiếng Việt có dấu: ăâđêôơư")
	f.Add(`<script>alert("x&y")</script>`)
	f.Add("line1\nline2\r\t\b\f\\")
	f.Add("\u2028\u2029\x00\x1f\x7f")
	f.Add(string([]byte{0xff, 0xfe, 'a', 0xc0, 0xaf, 'b'}))

	f.Fuzz(func(t *testing.T, raw string) {
		got := appendJSONString(nil, raw)
		if !utf8.Valid(got) {
			t.Fatalf("appendJSONString produced invalid UTF-8 for %q: %x", raw, got)
		}
		if len(got) < 2 || got[0] != '"' || got[len(got)-1] != '"' {
			t.Fatalf("appendJSONString missing quotes: %q", string(got))
		}
		for _, b := range got[1 : len(got)-1] {
			if b < 0x20 || b == '<' || b == '>' || b == '&' {
				t.Fatalf("appendJSONString leaked unescaped byte 0x%02x in %q", b, string(got))
			}
		}
		if bytes.Contains(got, []byte("\u2028")) || bytes.Contains(got, []byte("\u2029")) {
			t.Fatalf("appendJSONString leaked raw U+2028/U+2029 in %q", string(got))
		}

		want, err := jsonv2.Marshal(raw, jsonWriteOptsV1)
		if err != nil {
			t.Fatalf("jsonv2.Marshal failed: %v", err)
		}
		if utf8.ValidString(raw) && !bytes.Equal(got, want) {
			t.Fatalf("appendJSONString mismatch for valid UTF-8 %q: got=%q want=%q", raw, string(got), string(want))
		}

		var gotDecoded string
		if err := jsonv2.Unmarshal(got, &gotDecoded, jsonDecodeOptsV1); err != nil {
			t.Fatalf("jsonv2.Unmarshal(appendJSONString(%q)) failed: %v (raw=%q)", raw, err, string(got))
		}
		var wantDecoded string
		if err := jsonv2.Unmarshal(want, &wantDecoded, jsonDecodeOptsV1); err != nil {
			t.Fatalf("jsonv2.Unmarshal(want) failed: %v", err)
		}
		if gotDecoded != wantDecoded {
			t.Fatalf("decoded mismatch for %q: got=%q want=%q", raw, gotDecoded, wantDecoded)
		}

		gotErr := appendErrorJSON(nil, raw)
		var decoded struct {
			Error string `json:"error"`
		}
		if err := jsonv2.Unmarshal(gotErr, &decoded, jsonDecodeOptsV1); err != nil {
			t.Fatalf("appendErrorJSON produced invalid JSON %q: %v", string(gotErr), err)
		}
	})
}

func FuzzParseAcceptEncoding(f *testing.F) {
	f.Add("gzip", "", "q=0.5", "a=1&b=hello+world")
	f.Add("gzip, deflate, br", "", "q=0", "last_event_id=abc-123&limit=20")
	f.Add("br, gzip; q=0.000", "gzip", "q=1.0", "key=%2Ffoo%20bar")
	f.Add("deflate, br", "GZIP;Q=0.8", "foo=bar; q=NaN", "bad=%ZZ&ok=yes")
	f.Add("gzip;q=-1", "", "q=Inf", "x=1;y=2&z=3")

	f.Fuzz(func(t *testing.T, header1, header2, params, rawQuery string) {
		req := httptest.NewRequest(http.MethodGet, "/api/cases", nil)
		if header1 != "" {
			req.Header.Add("Accept-Encoding", header1)
		}
		if header2 != "" {
			req.Header.Add("Accept-Encoding", header2)
		}
		_ = acceptsGzip(req)

		quality, ok := parseQualityParam(params)
		if ok {
			if math.IsNaN(quality) || math.IsInf(quality, 0) || quality < 0 || quality > 1 {
				t.Fatalf("parseQualityParam(%q) returned invalid quality %v with ok=true", params, quality)
			}
		}

		if !strings.ContainsRune(rawQuery, ';') {
			if parsed, err := url.ParseQuery(rawQuery); err == nil {
				for queryKey, queryVals := range parsed {
					if queryKey == "" || len(queryVals) == 0 {
						continue
					}
					gotVal := queryParam(rawQuery, queryKey)
					if gotVal != queryVals[0] {
						t.Fatalf("queryParam(%q, %q) = %q, want %q", rawQuery, queryKey, gotVal, queryVals[0])
					}
				}
			}
		}
	})
}

func FuzzMultipartSensitiveAttachmentBoundary(f *testing.F) {
	f.Add(true, "true", "bình thường", "photo.png", []byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A, 0x01, 0x02})
	f.Add(false, "false", "ảnh nóng bị quay lén", "normal.png", []byte("ordinary text evidence"))
	f.Add(true, "false", "", "anh_nong_cua_em.jpg", []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10})
	f.Add(true, "false", "", "anhNongCuaEm.png", bytes.Repeat([]byte("A"), multipartInlineLimit+512))
	f.Add(false, "false", "em đang ở nhà vệ sinh", "note.txt", []byte("plain note"))

	f.Fuzz(func(t *testing.T, fileFirst bool, sensitiveFlag, metadataNote, fileName string, payload []byte) {
		if len(payload) > multipartInlineLimit+4096 {
			payload = payload[:multipartInlineLimit+4096]
		}
		if len(metadataNote) > 2048 {
			metadataNote = metadataNote[:2048]
		}
		if len(fileName) > 256 {
			fileName = fileName[:256]
		}
		cleanFileName := strings.NewReplacer("\r", "", "\n", "", "\"", "", "\\", "").Replace(fileName)
		if cleanFileName == "" {
			cleanFileName = "evidence.bin"
		}

		var body bytes.Buffer
		mw := multipart.NewWriter(&body)
		writeFilePart := func() error {
			fw, err := mw.CreateFormFile("file", cleanFileName)
			if err != nil {
				return err
			}
			_, err = fw.Write(payload)
			return err
		}
		writeMetaParts := func() error {
			if sensitiveFlag != "" {
				if err := mw.WriteField("sensitive_under_18", sensitiveFlag); err != nil {
					return err
				}
			}
			if metadataNote != "" {
				if err := mw.WriteField("metadata_note", metadataNote); err != nil {
					return err
				}
			}
			return nil
		}

		if fileFirst {
			if err := writeFilePart(); err != nil {
				return
			}
			if err := writeMetaParts(); err != nil {
				return
			}
		} else {
			if err := writeMetaParts(); err != nil {
				return
			}
			if err := writeFilePart(); err != nil {
				return
			}
		}
		if err := mw.Close(); err != nil {
			return
		}

		stageDir := filepath.Join(t.TempDir(), "must-remain-empty")
		req := httptest.NewRequest(http.MethodPost, "/api/cases/cas_fuzz/attachments", bytes.NewReader(body.Bytes()))
		req.Header.Set("Content-Type", mw.FormDataContentType())
		rec := httptest.NewRecorder()
		parsed, ok := parseMultipartAttachmentResolved(rec, req, stageDir, false, false, 0)

		if _, statErr := os.Stat(stageDir); !os.IsNotExist(statErr) {
			t.Fatalf("SEC-02 fuzz violation: parseMultipartAttachmentResolved touched stageDir on disk")
		}
		if !ok {
			return
		}
		if parsed.Streamed != nil && parsed.Streamed.TempPath != "" {
			t.Fatalf("SEC-02 fuzz violation: TempPath=%q must always be empty", parsed.Streamed.TempPath)
		}
		assess := assessAttachmentMetadata(parsed.MetadataNote, parsed.FileName)
		expectSensitive := parsed.SensitiveUnder18 || isSensitiveMetadataAssessment(assess, 0)
		if expectSensitive && parsed.Streamed != nil && len(parsed.Streamed.Inline) != 0 {
			t.Fatalf("SEC-02 fuzz violation: sensitive upload retained %d inline bytes", len(parsed.Streamed.Inline))
		}
	})
}
