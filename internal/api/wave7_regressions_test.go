package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"keben/internal/safety"
	"keben/internal/store"
)

func buildTestSampleImage() image.Image {
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for py := 0; py < 8; py++ {
		for px := 0; px < 8; px++ {
			img.SetRGBA(px, py, color.RGBA{R: uint8(px * 24), G: uint8(py * 24), B: 180, A: 255})
		}
	}
	return img
}

func makeJPEGSegment(marker byte, payload []byte) []byte {
	segLen := len(payload) + 2
	out := make([]byte, 4+len(payload))
	out[0] = 0xFF
	out[1] = marker
	binary.BigEndian.PutUint16(out[2:4], uint16(segLen))
	copy(out[4:], payload)
	return out
}

func makePNGChunk(chunkType string, payload []byte) []byte {
	out := make([]byte, 12+len(payload))
	binary.BigEndian.PutUint32(out[0:4], uint32(len(payload)))
	copy(out[4:8], chunkType)
	copy(out[8:8+len(payload)], payload)
	checksum := crc32.ChecksumIEEE(out[4 : 8+len(payload)])
	binary.BigEndian.PutUint32(out[8+len(payload):], checksum)
	return out
}

func makeRIFFChunk(fourCC string, payload []byte) []byte {
	paddedLen := len(payload) + (len(payload) & 1)
	out := make([]byte, 8+paddedLen)
	copy(out[0:4], fourCC)
	binary.LittleEndian.PutUint32(out[4:8], uint32(len(payload)))
	copy(out[8:8+len(payload)], payload)
	return out
}

func buildTestWebP(vp8xFlags byte, includeEXIF bool, includeXMP bool) []byte {
	var body bytes.Buffer
	body.WriteString("WEBP")
	vp8xPayload := make([]byte, 10)
	vp8xPayload[0] = vp8xFlags
	vp8xPayload[4] = 7
	vp8xPayload[7] = 7
	body.Write(makeRIFFChunk("VP8X", vp8xPayload))
	body.Write(makeRIFFChunk("ICCP", []byte("ICC_COLOR_PROFILE_OK")))
	body.Write(makeRIFFChunk("VP8 ", []byte{0x30, 0x01, 0x00, 0x9D, 0x01, 0x2A, 0x08, 0x00, 0x08, 0x00}))
	if includeEXIF {
		body.Write(makeRIFFChunk("EXIF", []byte("GPS_WEBP_EXIF_LAT_10_7769")))
	}
	if includeXMP {
		body.Write(makeRIFFChunk("XMP ", []byte("<x:xmpmeta>WEBP_XMP_SECRET</x:xmpmeta>")))
	}
	out := make([]byte, 8+body.Len())
	copy(out[0:4], "RIFF")
	binary.LittleEndian.PutUint32(out[4:8], uint32(body.Len()))
	copy(out[8:], body.Bytes())
	return out
}

func TestWave7SEC01StripImageMetadataLosslessAndUploadContract(t *testing.T) {
	t.Parallel()

	sampleImg := buildTestSampleImage()

	var cleanJPEGBuf bytes.Buffer
	if err := jpeg.Encode(&cleanJPEGBuf, sampleImg, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	cleanJPEG := cleanJPEGBuf.Bytes()
	if untouched, stripped := stripImageMetadata(cleanJPEG); stripped || !bytes.Equal(untouched, cleanJPEG) {
		t.Fatalf("clean JPEG without metadata should hit zero-mod fast path: stripped=%v", stripped)
	}

	var dirtyJPEGBuf bytes.Buffer
	dirtyJPEGBuf.Write(cleanJPEG[:2])
	dirtyJPEGBuf.Write(makeJPEGSegment(0xE0, []byte("JFIF\x00\x01\x01\x00\x00\x01\x00\x01\x00\x00")))
	dirtyJPEGBuf.Write(makeJPEGSegment(0xE1, []byte("Exif\x00\x00GPS_LAT_10_7769_LON_106_7009")))
	dirtyJPEGBuf.Write(makeJPEGSegment(0xE1, []byte("http://ns.adobe.com/xap/1.0/\x00<xmp>SECRET_DEVICE</xmp>")))
	dirtyJPEGBuf.Write(makeJPEGSegment(0xE2, []byte("ICC_PROFILE\x00\x01\x01KEEP_ICC_DATA")))
	dirtyJPEGBuf.Write(makeJPEGSegment(0xE2, []byte("MPF\x00STRIP_MPF_THUMBNAIL")))
	dirtyJPEGBuf.Write(makeJPEGSegment(0xED, []byte("Photoshop 3.0\x00IPTC_OWNER_NAME")))
	dirtyJPEGBuf.Write(makeJPEGSegment(0xFE, []byte("COMMENT_SECRET_SERIAL")))
	dirtyJPEGBuf.Write(cleanJPEG[2:])
	dirtyJPEGBuf.WriteString("POST_EOI_MOTION_PHOTO_GPS")
	dirtyJPEG := dirtyJPEGBuf.Bytes()

	strippedJPEG, changedJPEG := stripImageMetadata(dirtyJPEG)
	if !changedJPEG {
		t.Fatal("expected dirty JPEG to be stripped")
	}
	for _, secret := range []string{
		"GPS_LAT_10_7769",
		"SECRET_DEVICE",
		"STRIP_MPF_THUMBNAIL",
		"IPTC_OWNER_NAME",
		"COMMENT_SECRET_SERIAL",
		"POST_EOI_MOTION_PHOTO_GPS",
	} {
		if bytes.Contains(strippedJPEG, []byte(secret)) {
			t.Fatalf("stripped JPEG still contains metadata canary %q", secret)
		}
	}
	if !bytes.Contains(strippedJPEG, []byte("JFIF\x00")) || !bytes.Contains(strippedJPEG, []byte("KEEP_ICC_DATA")) {
		t.Fatal("stripped JPEG dropped APP0 JFIF or APP2 ICC_PROFILE")
	}
	decodedJPEG, err := jpeg.Decode(bytes.NewReader(strippedJPEG))
	if err != nil {
		t.Fatalf("jpeg.Decode(strippedJPEG) failed: %v", err)
	}
	if decodedJPEG.Bounds() != sampleImg.Bounds() {
		t.Fatalf("decoded JPEG bounds = %v, want %v", decodedJPEG.Bounds(), sampleImg.Bounds())
	}
	if secondPass, secondChanged := stripImageMetadata(strippedJPEG); secondChanged || !bytes.Equal(secondPass, strippedJPEG) {
		t.Fatal("stripImageMetadata must be idempotent on JPEG")
	}

	var cleanPNGBuf bytes.Buffer
	if err := png.Encode(&cleanPNGBuf, sampleImg); err != nil {
		t.Fatal(err)
	}
	cleanPNG := cleanPNGBuf.Bytes()
	if untouched, stripped := stripImageMetadata(cleanPNG); stripped || !bytes.Equal(untouched, cleanPNG) {
		t.Fatalf("clean PNG without metadata should hit zero-mod fast path: stripped=%v", stripped)
	}

	iendOffset := bytes.Index(cleanPNG, []byte("IEND")) - 4
	if iendOffset <= 8 {
		t.Fatal("failed to locate PNG IEND chunk")
	}
	var dirtyPNGBuf bytes.Buffer
	dirtyPNGBuf.Write(cleanPNG[:iendOffset])
	dirtyPNGBuf.Write(makePNGChunk("eXIf", []byte("PNG_EXIF_GPS_SECRET")))
	dirtyPNGBuf.Write(makePNGChunk("tEXt", []byte("Author\x00STUDENT_REAL_NAME")))
	dirtyPNGBuf.Write(makePNGChunk("iTXt", []byte("XML:com.adobe.xmp\x00\x00\x00\x00\x00PNG_XMP_SECRET")))
	dirtyPNGBuf.Write(makePNGChunk("zTXt", []byte("Comment\x00\x00PNG_ZTXT_SECRET")))
	dirtyPNGBuf.Write(makePNGChunk("tIME", []byte{0x07, 0xEA, 0x0C, 0x13, 0x0A, 0x1E, 0x00}))
	dirtyPNGBuf.Write(cleanPNG[iendOffset:])
	dirtyPNGBuf.WriteString("POST_IEND_TRAILER_SECRET")
	dirtyPNG := dirtyPNGBuf.Bytes()

	strippedPNG, changedPNG := stripImageMetadata(dirtyPNG)
	if !changedPNG {
		t.Fatal("expected dirty PNG to be stripped")
	}
	for _, secret := range []string{
		"PNG_EXIF_GPS_SECRET",
		"STUDENT_REAL_NAME",
		"PNG_XMP_SECRET",
		"PNG_ZTXT_SECRET",
		"POST_IEND_TRAILER_SECRET",
	} {
		if bytes.Contains(strippedPNG, []byte(secret)) {
			t.Fatalf("stripped PNG still contains metadata canary %q", secret)
		}
	}
	decodedPNG, err := png.Decode(bytes.NewReader(strippedPNG))
	if err != nil {
		t.Fatalf("png.Decode(strippedPNG) failed (CRC check): %v", err)
	}
	if decodedPNG.Bounds() != sampleImg.Bounds() {
		t.Fatalf("decoded PNG bounds = %v, want %v", decodedPNG.Bounds(), sampleImg.Bounds())
	}
	if secondPass, secondChanged := stripImageMetadata(strippedPNG); secondChanged || !bytes.Equal(secondPass, strippedPNG) {
		t.Fatal("stripImageMetadata must be idempotent on PNG")
	}

	cleanWebP := buildTestWebP(0x20|0x10, false, false)
	if untouched, stripped := stripImageMetadata(cleanWebP); stripped || !bytes.Equal(untouched, cleanWebP) {
		t.Fatalf("clean WebP without EXIF/XMP should hit zero-mod fast path: stripped=%v", stripped)
	}
	dirtyWebP := buildTestWebP(0x20|0x10|webpVP8XFlagEXIF|webpVP8XFlagXMP, true, true)
	strippedWebP, changedWebP := stripImageMetadata(dirtyWebP)
	if !changedWebP {
		t.Fatal("expected dirty WebP to be stripped")
	}
	if bytes.Contains(strippedWebP, []byte("GPS_WEBP_EXIF_LAT_10_7769")) || bytes.Contains(strippedWebP, []byte("WEBP_XMP_SECRET")) {
		t.Fatal("stripped WebP still contains EXIF/XMP metadata")
	}
	if !bytes.Contains(strippedWebP, []byte("ICC_COLOR_PROFILE_OK")) {
		t.Fatal("stripped WebP dropped ICCP chunk")
	}
	gotRIFFLen := binary.LittleEndian.Uint32(strippedWebP[4:8])
	if int(gotRIFFLen) != len(strippedWebP)-8 {
		t.Fatalf("stripped WebP RIFF size = %d, want %d", gotRIFFLen, len(strippedWebP)-8)
	}
	vp8xIdx := bytes.Index(strippedWebP, []byte("VP8X"))
	if vp8xIdx < 12 {
		t.Fatal("stripped WebP missing VP8X chunk")
	}
	gotVP8XFlags := strippedWebP[vp8xIdx+8]
	if gotVP8XFlags != (0x20 | 0x10) {
		t.Fatalf("stripped WebP VP8X flags = 0x%02x, want 0x30 (ICC+Alpha only)", gotVP8XFlags)
	}
	if secondPass, secondChanged := stripImageMetadata(strippedWebP); secondChanged || !bytes.Equal(secondPass, strippedWebP) {
		t.Fatal("stripImageMetadata must be idempotent on WebP")
	}

	env := setupCaseRouteTestEnv(t, "")
	t.Cleanup(env.caseHandler.hub.Close)
	t.Cleanup(env.handler.Close)
	seedRouteTestSchool(t, env.store, "sch_sec01", "THPT SEC01")
	_, stuToken := seedRouteTestUserAndToken(t, env.store, "stu_sec01", "stu_sec01", store.RoleStudent, "sch_sec01", "KB-SEC0100")

	caseRes := doCaseJSONRequest(t, env.mux, http.MethodPost, "/api/cases", stuToken, `{"category":"cyberbullying","description":"em gui anh bang chung"}`, http.StatusCreated)
	var createdCase store.Case
	if err := json.Unmarshal(caseRes.Body.Bytes(), &createdCase); err != nil {
		t.Fatal(err)
	}

	uploadDirtyJPEG := func(explicitHash string, wantStatus int) store.CaseAttachment {
		t.Helper()
		var body bytes.Buffer
		mw := multipart.NewWriter(&body)
		if explicitHash != "" {
			if err := mw.WriteField("sha256_hash", explicitHash); err != nil {
				t.Fatal(err)
			}
		}
		if err := mw.WriteField("metadata_note", "ảnh chụp màn hình"); err != nil {
			t.Fatal(err)
		}
		partHeader := make(textproto.MIMEHeader)
		partHeader.Set("Content-Disposition", `form-data; name="file"; filename="photo.jpg"`)
		partHeader.Set("Content-Type", "image/jpeg")
		fw, err := mw.CreatePart(partHeader)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fw.Write(dirtyJPEG); err != nil {
			t.Fatal(err)
		}
		if err := mw.Close(); err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "/api/cases/"+createdCase.ID+"/attachments", &body)
		req.Header.Set("Authorization", "Bearer "+stuToken)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		rec := httptest.NewRecorder()
		env.mux.ServeHTTP(rec, req)
		if rec.Code != wantStatus {
			t.Fatalf("upload status = %d, want %d body=%s", rec.Code, wantStatus, rec.Body.String())
		}
		var att store.CaseAttachment
		if wantStatus == http.StatusCreated {
			if err := json.Unmarshal(rec.Body.Bytes(), &att); err != nil {
				t.Fatal(err)
			}
		}
		return att
	}

	rawDirtySum := sha256.Sum256(dirtyJPEG)
	rawDirtyHash := hex.EncodeToString(rawDirtySum[:])
	strippedSum := sha256.Sum256(strippedJPEG)
	strippedHash := hex.EncodeToString(strippedSum[:])

	attNoHash := uploadDirtyJPEG("", http.StatusCreated)
	diskNoHash, err := os.ReadFile(filepath.Join(env.dataDir, "evidence", createdCase.ID, attNoHash.ID))
	if err != nil {
		t.Fatalf("read disk attachment: %v", err)
	}
	if bytes.Contains(diskNoHash, []byte("GPS_LAT_10_7769")) || attNoHash.SHA256Hash != strippedHash {
		t.Fatalf("stored attachment retained EXIF or hash mismatch: got=%s want=%s", attNoHash.SHA256Hash, strippedHash)
	}

	attWithValidRawHash := uploadDirtyJPEG(strings.ToUpper(rawDirtyHash), http.StatusCreated)
	diskWithHash, err := os.ReadFile(filepath.Join(env.dataDir, "evidence", createdCase.ID, attWithValidRawHash.ID))
	if err != nil {
		t.Fatalf("read disk attachment with hash: %v", err)
	}
	if bytes.Contains(diskWithHash, []byte("GPS_LAT_10_7769")) || attWithValidRawHash.SHA256Hash != strippedHash {
		t.Fatalf("client-hash attachment retained EXIF or hash mismatch: got=%s want=%s", attWithValidRawHash.SHA256Hash, strippedHash)
	}

	uploadDirtyJPEG(strings.Repeat("f", 64), http.StatusBadRequest)
}

func TestWave7SEC02ZeroDiskMultipartAndFileNameSensitiveDetection(t *testing.T) {
	t.Parallel()
	env := setupCaseRouteTestEnv(t, "")
	t.Cleanup(env.caseHandler.hub.Close)
	t.Cleanup(env.handler.Close)

	seedRouteTestSchool(t, env.store, "sch_sec02_api", "THPT SEC02 API")
	_, stuToken := seedRouteTestUserAndToken(t, env.store, "stu_sec02_api", "stu_sec02_api", store.RoleStudent, "sch_sec02_api", "KB-SEC0200")

	largePNG := append([]byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A}, bytes.Repeat([]byte{0x42}, multipartInlineLimit+16*1024)...)

	var nonSensBuf bytes.Buffer
	nonSensMW := multipart.NewWriter(&nonSensBuf)
	_ = nonSensMW.WriteField("sensitive_under_18", "false")
	_ = nonSensMW.WriteField("metadata_note", "bằng chứng bình thường")
	fw, err := nonSensMW.CreateFormFile("file", "normal_large.png")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = fw.Write(largePNG)
	_ = nonSensMW.Close()

	nonexistentDir := filepath.Join(env.dataDir, "sec02-never-touch-disk")
	req := httptest.NewRequest(http.MethodPost, "/api/cases/cas_x/attachments", &nonSensBuf)
	req.Header.Set("Content-Type", nonSensMW.FormDataContentType())
	rec := httptest.NewRecorder()
	parsed, ok := parseMultipartAttachmentResolved(rec, req, nonexistentDir, false, false, 0)
	if !ok {
		t.Fatalf("parseMultipartAttachmentResolved failed: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if parsed.Streamed == nil || parsed.Streamed.TempPath != "" || len(parsed.Streamed.Inline) != len(largePNG) {
		t.Fatalf("expected >64 KiB upload buffered in RAM without disk spill, got %+v", parsed.Streamed)
	}
	if _, statErr := os.Stat(nonexistentDir); !os.IsNotExist(statErr) {
		t.Fatalf("SEC-02 violation: parser touched nonexistent stage dir: %v", statErr)
	}

	for idx, sensitiveFileName := range []string{"anh_nong_cua_em.png", "anhNongCuaEm.png"} {
		caseRes := doCaseJSONRequest(t, env.mux, http.MethodPost, "/api/cases", stuToken, fmt.Sprintf(`{"category":"other","description":"em gui bang chung %d"}`, idx), http.StatusCreated)
		var createdCase store.Case
		if err := json.Unmarshal(caseRes.Body.Bytes(), &createdCase); err != nil {
			t.Fatal(err)
		}

		var body bytes.Buffer
		mw := multipart.NewWriter(&body)
		_ = mw.WriteField("sensitive_under_18", "false")
		part, err := mw.CreateFormFile("file", sensitiveFileName)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = part.Write(largePNG)
		_ = mw.Close()

		uploadReq := httptest.NewRequest(http.MethodPost, "/api/cases/"+createdCase.ID+"/attachments", &body)
		uploadReq.Header.Set("Authorization", "Bearer "+stuToken)
		uploadReq.Header.Set("Content-Type", mw.FormDataContentType())
		uploadRec := httptest.NewRecorder()
		env.mux.ServeHTTP(uploadRec, uploadReq)
		if uploadRec.Code != http.StatusCreated {
			t.Fatalf("filename=%q status=%d want 201 body=%s", sensitiveFileName, uploadRec.Code, uploadRec.Body.String())
		}
		var att store.CaseAttachment
		if err := json.Unmarshal(uploadRec.Body.Bytes(), &att); err != nil {
			t.Fatal(err)
		}
		if !att.SensitiveUnder18 || att.FilePath != "" {
			t.Fatalf("filename=%q bypassed sensitive block: %+v", sensitiveFileName, att)
		}
		if _, statErr := os.Stat(filepath.Join(env.dataDir, "evidence", createdCase.ID)); !os.IsNotExist(statErr) {
			t.Fatalf("SEC-02 violation: filename=%q created evidence dir on disk", sensitiveFileName)
		}
	}
}

func TestWave7W6API01StrictMIMEValidationWithSingleLatentFlag(t *testing.T) {
	t.Parallel()
	env := setupCaseRouteTestEnv(t, "")
	t.Cleanup(env.caseHandler.hub.Close)
	t.Cleanup(env.handler.Close)

	seedRouteTestSchool(t, env.store, "sch_w6api01", "THPT W6API01")
	_, stuToken := seedRouteTestUserAndToken(t, env.store, "stu_w6api01", "stu_w6api01", store.RoleStudent, "sch_w6api01", "KB-W6A0100")

	caseRes := doCaseJSONRequest(t, env.mux, http.MethodPost, "/api/cases", stuToken, `{"category":"other","description":"em cần hỏi thêm thông tin"}`, http.StatusCreated)
	var createdCase store.Case
	if err := json.Unmarshal(caseRes.Body.Bytes(), &createdCase); err != nil {
		t.Fatal(err)
	}

	latentNote := "em đang ở nhà vệ sinh"
	if assess := assessAttachmentMetadata(latentNote, ""); assess.LatentFlags == 0 || assess.Risk == safety.CaseRiskRed {
		t.Fatalf("expected single non-red latent flag for test fixture, got %+v", assess)
	}

	validSHA := strings.Repeat("c", 64)
	for _, badMIME := range []string{"text/html", "image/svg+xml", "application/x-msdownload", "image/png; x=\"\u0085\""} {
		jsonPayload, _ := json.Marshal(map[string]any{
			"sha256_hash":   validSHA,
			"mime_type":     badMIME,
			"metadata_note": latentNote,
		})
		doCaseJSONRequest(t, env.mux, http.MethodPost, "/api/cases/"+createdCase.ID+"/attachments", stuToken, string(jsonPayload), http.StatusBadRequest)

		var mpBuf bytes.Buffer
		mw := multipart.NewWriter(&mpBuf)
		_ = mw.WriteField("metadata_note", latentNote)
		_ = mw.WriteField("mime_type", badMIME)
		fw, err := mw.CreateFormFile("file", "note.txt")
		if err != nil {
			t.Fatal(err)
		}
		_, _ = fw.Write([]byte("plain evidence text"))
		_ = mw.Close()

		req := httptest.NewRequest(http.MethodPost, "/api/cases/"+createdCase.ID+"/attachments", &mpBuf)
		req.Header.Set("Authorization", "Bearer "+stuToken)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		rec := httptest.NewRecorder()
		env.mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("multipart non-sensitive latent upload with mime=%q status=%d, want 400 body=%s", badMIME, rec.Code, rec.Body.String())
		}
	}
}

func TestWave7W6API02W6UX01MeSelfGzipAndVaryConsistency(t *testing.T) {
	t.Parallel()
	if !isSelfGzipAPIPath("/api/me") || !isSelfGzipAPIPath("/healthz") {
		t.Fatal("expected /api/me and /healthz in isSelfGzipAPIPath")
	}

	st, err := store.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	seedRouteSchool(t, st, "sch_w7_me")
	seedRouteUserWithToken(t, st, "stu_w7_me", "stu_w7_me", store.RoleStudent, "sch_w7_me", "", "tok_w7_me")

	h := New(st, nil)
	t.Cleanup(h.Close)
	routes := h.Routes()

	req200 := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	req200.Header.Set("Authorization", "Bearer tok_w7_me")
	req200.Header.Set("Accept-Encoding", "gzip")
	rec200 := httptest.NewRecorder()
	routes.ServeHTTP(rec200, req200)
	if rec200.Code != http.StatusOK {
		t.Fatalf("small /api/me 200 status = %d", rec200.Code)
	}
	if rec200.Header().Get("Vary") != "" || rec200.Header().Get("Content-Encoding") != "" {
		t.Fatalf("small /api/me 200 unexpected headers: Vary=%q Content-Encoding=%q", rec200.Header().Get("Vary"), rec200.Header().Get("Content-Encoding"))
	}

	req304 := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	req304.Header.Set("Authorization", "Bearer tok_w7_me")
	req304.Header.Set("Accept-Encoding", "gzip")
	req304.Header.Set("If-None-Match", rec200.Header().Get("ETag"))
	rec304 := httptest.NewRecorder()
	routes.ServeHTTP(rec304, req304)
	if rec304.Code != http.StatusNotModified {
		t.Fatalf("small /api/me 304 status = %d", rec304.Code)
	}
	if rec304.Header().Get("Vary") != "" {
		t.Fatalf("small /api/me 304 Vary = %q, want empty to match 200 OK", rec304.Header().Get("Vary"))
	}

	largeUser := store.User{
		ID:         "stu_w7_me_large",
		Username:   "stu_w7_me_large",
		Name:       strings.Repeat("Nguyễn Văn Học Sinh ", 45),
		Role:       store.RoleStudent,
		SchoolID:   "sch_w7_me",
		SchoolName: strings.Repeat("Trường Trung Học Phổ Thông ", 20),
		Status:     store.UserStatusActive,
	}
	largeReq := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	largeReq.Header.Set("Accept-Encoding", "gzip")
	largeReq = largeReq.WithContext(context.WithValue(largeReq.Context(), userContextKey, &largeUser))
	largeRec := httptest.NewRecorder()
	h.me(largeRec, largeReq)
	if largeRec.Code != http.StatusOK || largeRec.Header().Get("Content-Encoding") != "gzip" || !strings.Contains(largeRec.Header().Get("Vary"), "Accept-Encoding") {
		t.Fatalf("large /api/me gzip failed: status=%d ce=%q vary=%q", largeRec.Code, largeRec.Header().Get("Content-Encoding"), largeRec.Header().Get("Vary"))
	}
	gunzipped := gunzipBytes(t, largeRec.Body.Bytes())
	if len(gunzipped) < gzipMinBytes || !bytes.Contains(gunzipped, []byte("stu_w7_me_large")) {
		t.Fatalf("unexpected gunzipped large /api/me body len=%d", len(gunzipped))
	}

	large304Req := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	large304Req.Header.Set("Accept-Encoding", "gzip")
	large304Req.Header.Set("If-None-Match", largeRec.Header().Get("ETag"))
	large304Req = large304Req.WithContext(context.WithValue(large304Req.Context(), userContextKey, &largeUser))
	large304Rec := httptest.NewRecorder()
	h.me(large304Rec, large304Req)
	if large304Rec.Code != http.StatusNotModified || !strings.Contains(large304Rec.Header().Get("Vary"), "Accept-Encoding") {
		t.Fatalf("large /api/me 304 failed: status=%d vary=%q", large304Rec.Code, large304Rec.Header().Get("Vary"))
	}

	smallBody := []byte(`{"ok":true}` + "\n")
	smallETag := computeWeakETag(smallBody)
	uncached304Req := httptest.NewRequest(http.MethodGet, "/api/cases", nil)
	uncached304Req.Header.Set("Accept-Encoding", "gzip")
	uncached304Req.Header.Set("If-None-Match", smallETag)
	uncached304Rec := httptest.NewRecorder()
	writeUncachedJSONBytesWithETag(uncached304Rec, uncached304Req, smallBody, smallETag)
	if uncached304Rec.Code != http.StatusNotModified || uncached304Rec.Header().Get("Vary") != "" {
		t.Fatalf("small uncached 304 unexpected: status=%d vary=%q", uncached304Rec.Code, uncached304Rec.Header().Get("Vary"))
	}

	cachedEntry := &cachedHTTPResponse{
		rawJSON:      smallBody,
		rawLenHeader: contentLengthHeader(len(smallBody)),
		etag:         smallETag,
		etagHeader:   []string{smallETag},
	}
	cached304Rec := httptest.NewRecorder()
	h.writeCachedHTTPResponse(cached304Rec, uncached304Req, 0, responseCacheKey{}, cachedEntry, true, false, nil)
	if cached304Rec.Code != http.StatusNotModified || cached304Rec.Header().Get("Vary") != "" {
		t.Fatalf("small cached 304 unexpected: status=%d vary=%q", cached304Rec.Code, cached304Rec.Header().Get("Vary"))
	}
}

func TestWave7W6SEC01KnownValidTokenTTLReadAndRefreshSweep(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	h := New(nil, nil)
	h.now = func() time.Time { return now }
	t.Cleanup(h.Close)

	var expiredDigest [32]byte
	expiredDigest[0] = 7
	expiredDigest[1] = 11
	expiredDigest[2] = 1

	var refreshedDigest [32]byte
	refreshedDigest[0] = 7
	refreshedDigest[1] = 11
	refreshedDigest[2] = 2

	h.rememberValidTokenDigestInternal(expiredDigest, "usr_exp", false, 0, 0)
	now = now.Add(time.Hour)
	h.rememberValidTokenDigestInternal(refreshedDigest, "usr_ref", false, 0, 0)

	if !h.isKnownValidTokenDigest(expiredDigest) || !h.isKnownValidTokenDigest(refreshedDigest) {
		t.Fatal("expected both tokens valid before TTL")
	}

	now = now.Add(knownValidTokenTTL)
	if h.isKnownValidTokenDigest(expiredDigest) {
		t.Fatal("W6-SEC-01 violation: expired token remained valid on lock-free read")
	}
	if h.isKnownValidTokenDigest(refreshedDigest) {
		t.Fatal("expected refreshedDigest expired before refresh")
	}

	h.rememberValidTokenDigestInternal(refreshedDigest, "usr_ref", false, 0, 0)
	if !h.isKnownValidTokenDigest(refreshedDigest) {
		t.Fatal("refreshed token did not update bucket expiresAtNano")
	}

	shard := &h.knownValidTokens.Load().shards[knownValidTokenShardIndex(expiredDigest)]
	shard.mu.Lock()
	_, expiredStillInMap := shard.entries[expiredDigest]
	shard.mu.Unlock()
	if expiredStillInMap {
		t.Fatal("W6-SEC-01 violation: refresh branch did not sweep expired head node")
	}
}

func TestWave7W6UX01PerScopeEvictedWatermarksAvoidSpuriousResyncStorms(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	friendHub := NewFriendHub()
	friendHub.now = func() time.Time { return now }
	defer friendHub.Close()

	const targetShard uint32 = 2
	sameShardUsers := collectSameFriendShardUsers(targetShard, "usr_w7_ux", maxFriendReplayUsersPerShard+4)
	quietUser := sameShardUsers[0]
	evictedUser := sameShardUsers[1]

	subQuiet0, _, resync0, _, resyncSeq, err := friendHub.SubscribeStream(quietUser, "tok_q0", "invalid-boot-1")
	if err != nil {
		t.Fatal(err)
	}
	subQuiet0.Unsubscribe()
	if !resync0 || resyncSeq == 0 {
		t.Fatalf("expected initial resync cursor for quietUser, got resync=%v seq=%d", resync0, resyncSeq)
	}

	now = now.Add(time.Second)
	friendHub.Publish(evictedUser, "friend_message", map[string]string{"body": "evict me"})
	evictedUserFirstSeq := friendHub.nextEventSeq.Load()
	now = now.Add(time.Second)
	friendHub.Publish(evictedUser, "friend_message", map[string]string{"body": "evict me 2"})

	for idx := 2; idx < len(sameShardUsers); idx++ {
		now = now.Add(time.Millisecond)
		friendHub.Publish(sameShardUsers[idx], "friend_message", map[string]int{"i": idx})
	}

	subQuiet1, _, quietNeedsResync, _, _, err := friendHub.SubscribeStream(quietUser, "tok_q1", friendHub.formatEventID(resyncSeq))
	if err != nil {
		t.Fatal(err)
	}
	subQuiet1.Unsubscribe()
	if quietNeedsResync {
		t.Fatal("W6-UX-01 violation: quiet user received spurious resync after unrelated neighbor eviction in same shard")
	}

	subEvicted, _, evictedNeedsResync, _, _, err := friendHub.SubscribeStream(evictedUser, "tok_e1", friendHub.formatEventID(evictedUserFirstSeq))
	if err != nil {
		t.Fatal(err)
	}
	subEvicted.Unsubscribe()
	if !evictedNeedsResync {
		t.Fatal("evicted user with missed sequence must still receive resync")
	}

	caseHub := newCaseHubWithOptions(64, 4, true)
	caseNow := time.Date(2026, 12, 19, 13, 0, 0, 0, time.UTC)
	caseHub.now = func() time.Time { return caseNow }
	defer caseHub.Close()

	sameShardSchools := collectSameCaseShardScopes(1, "sch_w7_ux", 8)
	quietSchool := sameShardSchools[0]
	evictedSchool := sameShardSchools[1]

	subCaseQ0, _, caseResync0, _, caseResyncID, err := caseHub.SubscribeStream("cns_q", "tok_cq0", []string{quietSchool}, "badboot-1")
	if err != nil {
		t.Fatal(err)
	}
	subCaseQ0.Unsubscribe()
	if !caseResync0 || caseResyncID == 0 {
		t.Fatalf("expected initial resync ID for quietSchool, got %v %d", caseResync0, caseResyncID)
	}

	caseNow = caseNow.Add(time.Second)
	caseHub.PublishRaw(evictedSchool, "case_updated", []byte(`{"step":1}`))
	evictedSchoolID := caseHub.nextEventID.Load()
	for idx := 2; idx < len(sameShardSchools); idx++ {
		caseNow = caseNow.Add(time.Second)
		caseHub.PublishRaw(sameShardSchools[idx], "case_updated", []byte(`{"step":2}`))
	}

	subCaseQ1, _, quietCaseResync, _, _, err := caseHub.SubscribeStream("cns_q", "tok_cq1", []string{quietSchool}, caseHub.formatEventID(caseResyncID))
	if err != nil {
		t.Fatal(err)
	}
	subCaseQ1.Unsubscribe()
	if quietCaseResync {
		t.Fatal("W6-UX-01 violation: quiet school received spurious resync after unrelated neighbor eviction in same shard")
	}

	subCaseEv, _, evictedCaseResync, _, _, err := caseHub.SubscribeStream("cns_e", "tok_ce1", []string{evictedSchool}, caseHub.formatEventID(evictedSchoolID))
	if err != nil {
		t.Fatal(err)
	}
	subCaseEv.Unsubscribe()
	if !evictedCaseResync {
		t.Fatal("capacity-evicted school must still receive resync")
	}
}

func TestWave7W6PERF01StreamSubscriptionBurstOverflowAndDrainOrder(t *testing.T) {
	t.Parallel()

	friendHub := NewFriendHub()
	defer friendHub.Close()

	sub, _, _, _, _, err := friendHub.SubscribeStream("usr_burst", "tok_burst", "")
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Unsubscribe()

	for seq := 1; seq <= friendSSEChannelBuffer+1; seq++ {
		friendHub.PublishFriendMessage("usr_burst", &friendMessageSSEPayload{
			Type:         "friend_message",
			FriendshipID: "frd_burst",
			Message:      store.FriendMessage{ID: fmt.Sprintf("fmsg_%d", seq), Body: "msg"},
			CreatedAt:    "2026-12-19T00:00:00Z",
		})
	}

	var drainedCount int
	var prevSeq uint64
	var batch [maxSSECoalesceFrames]*FriendEvent
	for {
		<-sub.Ready()
		events, stillOpen := sub.Drain(batch[:0], maxSSECoalesceFrames)
		for _, ev := range events {
			if ev.Seq <= prevSeq {
				t.Fatalf("non-monotonic FriendSubscription drain seq %d after %d", ev.Seq, prevSeq)
			}
			prevSeq = ev.Seq
			drainedCount++
		}
		if !stillOpen {
			break
		}
	}
	if drainedCount != friendSSEChannelBuffer {
		t.Fatalf("FriendSubscription slow-consumer drained %d events before close, want %d", drainedCount, friendSSEChannelBuffer)
	}

	caseHub := NewCaseHub()
	defer caseHub.Close()
	caseSub, _, _, _, _, err := caseHub.SubscribeStream("cns_burst", "tok_cburst", []string{"sch_burst"}, "")
	if err != nil {
		t.Fatal(err)
	}
	defer caseSub.Unsubscribe()

	for seq := 1; seq <= sseChannelBuffer+1; seq++ {
		caseHub.Publish("sch_burst", CaseEvent{
			Type:      "case_updated",
			CaseID:    fmt.Sprintf("cas_%d", seq),
			SchoolID:  "sch_burst",
			Lane:      store.LaneYellow,
			CreatedAt: "2026-12-19T00:00:00Z",
		})
	}

	var caseDrained int
	var prevCaseID uint64
	var caseBatch [maxSSECoalesceFrames]*CaseEvent
	for {
		<-caseSub.Ready()
		events, stillOpen := caseSub.Drain(caseBatch[:0], maxSSECoalesceFrames)
		for _, ev := range events {
			if ev.ID <= prevCaseID {
				t.Fatalf("non-monotonic CaseSubscription drain id %d after %d", ev.ID, prevCaseID)
			}
			prevCaseID = ev.ID
			caseDrained++
		}
		if !stillOpen {
			break
		}
	}
	if caseDrained != sseChannelBuffer {
		t.Fatalf("CaseSubscription slow-consumer drained %d events before close, want %d", caseDrained, sseChannelBuffer)
	}
}

func TestWave7W6PERF03LoginAndRegisterPopulateKnownValidToken(t *testing.T) {
	t.Parallel()
	st, err := store.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	ctx := context.Background()
	_, invite, err := st.CreateSchool(ctx, "THPT W7Auth", store.SchoolLevelTHPT, 240, 1440, "W7AUTH01", 20, time.Now().UTC().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}

	h := New(st, nil)
	t.Cleanup(h.Close)
	routes := h.Routes()

	regBody := fmt.Sprintf(`{"invite_code":%q,"username":"w7_auth_stu","password":"password123","name":"W7 Student"}`, invite.Code)
	regReq := httptest.NewRequest(http.MethodPost, "/api/auth/register-student", strings.NewReader(regBody))
	regReq.Header.Set("Content-Type", "application/json")
	regRec := httptest.NewRecorder()
	routes.ServeHTTP(regRec, regReq)
	if regRec.Code != http.StatusCreated {
		t.Fatalf("register-student status = %d body = %s", regRec.Code, regRec.Body.String())
	}
	var regResp authResponse
	if err := json.Unmarshal(regRec.Body.Bytes(), &regResp); err != nil {
		t.Fatal(err)
	}
	if !h.isKnownValidToken(regResp.Token) {
		t.Fatal("register-student did not remember new valid token")
	}

	loginReq := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(`{"username":"w7_auth_stu","password":"password123"}`))
	loginReq.Header.Set("Content-Type", "application/json")
	loginRec := httptest.NewRecorder()
	routes.ServeHTTP(loginRec, loginReq)
	if loginRec.Code != http.StatusOK {
		t.Fatalf("login status = %d body = %s", loginRec.Code, loginRec.Body.String())
	}
	var loginResp authResponse
	if err := json.Unmarshal(loginRec.Body.Bytes(), &loginResp); err != nil {
		t.Fatal(err)
	}
	if !h.isKnownValidToken(loginResp.Token) {
		t.Fatal("login did not remember new valid token")
	}
}
