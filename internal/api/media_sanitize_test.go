package api

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/gif"
	"testing"
)

func buildTestAnimatedGIF(t *testing.T) []byte {
	t.Helper()
	palette := color.Palette{
		color.RGBA{R: 0x10, G: 0x20, B: 0x30, A: 0xFF},
		color.RGBA{R: 0xE0, G: 0x40, B: 0x50, A: 0xFF},
	}
	frame1 := image.NewPaletted(image.Rect(0, 0, 4, 4), palette)
	frame2 := image.NewPaletted(image.Rect(0, 0, 4, 4), palette)
	for y := 0; y < 4; y++ {
		for x := 0; x < 4; x++ {
			frame1.SetColorIndex(x, y, uint8((x+y)%2))
			frame2.SetColorIndex(x, y, uint8((x+y+1)%2))
		}
	}
	var buf bytes.Buffer
	if err := gif.EncodeAll(&buf, &gif.GIF{
		Image:     []*image.Paletted{frame1, frame2},
		Delay:     []int{10, 10},
		LoopCount: 0,
	}); err != nil {
		t.Fatalf("gif.EncodeAll: %v", err)
	}
	return buf.Bytes()
}

func makeGIFSubBlockedExtension(label byte, header []byte, chunks ...[]byte) []byte {
	var buf bytes.Buffer
	buf.WriteByte(0x21)
	buf.WriteByte(label)
	buf.Write(header)
	for _, chunk := range chunks {
		buf.WriteByte(byte(len(chunk)))
		buf.Write(chunk)
	}
	buf.WriteByte(0x00)
	return buf.Bytes()
}

func makeGIFAdobeXMPExtension(xmpPacket []byte) []byte {
	var buf bytes.Buffer
	buf.Write([]byte{0x21, 0xFF, 0x0B})
	buf.WriteString("XMP DataXMP")
	buf.Write(xmpPacket)
	buf.WriteByte(0x01)
	for v := 255; v >= 1; v-- {
		buf.WriteByte(byte(v))
	}
	buf.Write([]byte{0x00, 0x00})
	return buf.Bytes()
}

func makeISOBMFFBox(boxType string, payload []byte) []byte {
	out := make([]byte, 8+len(payload))
	binary.BigEndian.PutUint32(out[0:4], uint32(len(out)))
	copy(out[4:8], boxType)
	copy(out[8:], payload)
	return out
}

func makeISOBMFFLargeBox(boxType string, payload []byte) []byte {
	out := make([]byte, 16+len(payload))
	binary.BigEndian.PutUint32(out[0:4], 1)
	copy(out[4:8], boxType)
	binary.BigEndian.PutUint64(out[8:16], uint64(len(out)))
	copy(out[16:], payload)
	return out
}

func makeISOBMFFFullBox(boxType string, version byte, flags [3]byte, payload []byte) []byte {
	fullPayload := make([]byte, 4+len(payload))
	fullPayload[0] = version
	copy(fullPayload[1:4], flags[:])
	copy(fullPayload[4:], payload)
	return makeISOBMFFBox(boxType, fullPayload)
}

func makeISOBMFFFtyp(majorBrand string, compatibleBrands ...string) []byte {
	payload := make([]byte, 8+4*len(compatibleBrands))
	copy(payload[0:4], majorBrand)
	for i, brand := range compatibleBrands {
		copy(payload[8+4*i:12+4*i], brand)
	}
	return makeISOBMFFBox("ftyp", payload)
}

func TestStripImageMetadataGIF(t *testing.T) {
	t.Parallel()

	cleanGIF := buildTestAnimatedGIF(t)
	if untouched, stripped := stripImageMetadata(cleanGIF); stripped || !bytes.Equal(untouched, cleanGIF) {
		t.Fatalf("clean animated GIF should hit zero-mod fast path: stripped=%v", stripped)
	}

	trailerPos := len(cleanGIF) - 1
	if cleanGIF[trailerPos] != 0x3B {
		t.Fatalf("expected GIF trailer 0x3B at end, got 0x%02x", cleanGIF[trailerPos])
	}

	commentExt := makeGIFSubBlockedExtension(0xFE, nil, []byte("GIF_COMMENT_STUDENT_SECRET"))
	subBlockedXMP := makeGIFSubBlockedExtension(0xFF, append([]byte{0x0B}, []byte("XMP DataXMP")...), []byte("<x:xmpmeta>SUBBLOCK_XMP_SECRET</x:xmpmeta>"))
	magicTrailerXMP := makeGIFAdobeXMPExtension([]byte("<x:xmpmeta>MAGIC_TRAILER_XMP_GPS_10_7769</x:xmpmeta>"))

	var dirtyBuf bytes.Buffer
	dirtyBuf.Write(cleanGIF[:trailerPos])
	dirtyBuf.Write(commentExt)
	dirtyBuf.Write(subBlockedXMP)
	dirtyBuf.Write(magicTrailerXMP)
	dirtyBuf.WriteByte(0x3B)
	dirtyBuf.WriteString("POST_TRAILER_GIF_SECRET")
	dirtyGIF := dirtyBuf.Bytes()
	dirtySnapshot := append([]byte(nil), dirtyGIF...)

	sanitized, stripped := stripImageMetadata(dirtyGIF)
	if !stripped {
		t.Fatal("expected dirty GIF to be stripped")
	}
	if !bytes.Equal(dirtyGIF, dirtySnapshot) {
		t.Fatal("stripImageMetadata mutated caller input slice")
	}
	for _, canary := range []string{
		"GIF_COMMENT_STUDENT_SECRET",
		"SUBBLOCK_XMP_SECRET",
		"MAGIC_TRAILER_XMP_GPS_10_7769",
		"POST_TRAILER_GIF_SECRET",
	} {
		if bytes.Contains(sanitized, []byte(canary)) {
			t.Fatalf("sanitized GIF still contains metadata canary %q", canary)
		}
	}
	if !bytes.Contains(sanitized, []byte("NETSCAPE2.0")) {
		t.Fatal("sanitized GIF dropped NETSCAPE2.0 animation extension")
	}
	decoded, err := gif.DecodeAll(bytes.NewReader(sanitized))
	if err != nil {
		t.Fatalf("gif.DecodeAll(sanitized) failed: %v", err)
	}
	if len(decoded.Image) != 2 || decoded.LoopCount != 0 {
		t.Fatalf("decoded animated GIF frames=%d loopCount=%d, want 2 and 0", len(decoded.Image), decoded.LoopCount)
	}
	if second, secondStripped := stripImageMetadata(sanitized); secondStripped || !bytes.Equal(second, sanitized) {
		t.Fatal("stripImageMetadata must be idempotent on GIF")
	}
}

func TestStripImageMetadataISOBMFFVideo(t *testing.T) {
	t.Parallel()

	mdatPayload := []byte("VIDEO_FRAME_PAYLOAD_KEEP_EXACT_BYTES_0123456789ABCDEF")
	cleanMP4 := bytes.Join([][]byte{
		makeISOBMFFFtyp("isom", "iso2", "avc1", "mp41"),
		makeISOBMFFBox("moov", makeISOBMFFBox("mvhd", make([]byte, 32))),
		makeISOBMFFBox("mdat", mdatPayload),
	}, nil)
	if untouched, stripped := stripImageMetadata(cleanMP4); stripped || !bytes.Equal(untouched, cleanMP4) {
		t.Fatalf("clean MP4 should hit zero-mod fast path: stripped=%v", stripped)
	}

	stcoBox := makeISOBMFFBox("stco", []byte{0, 0, 0, 0, 0, 0, 0, 1, 0, 0, 0x01, 0x00})
	trakUDTA := makeISOBMFFBox("udta", []byte("TRAK_UDTA_CAMERA_MODEL_SECRET"))
	trakBox := makeISOBMFFBox("trak", bytes.Join([][]byte{
		makeISOBMFFBox("mdia", makeISOBMFFBox("minf", makeISOBMFFBox("stbl", stcoBox))),
		trakUDTA,
	}, nil))
	qtGPSBox := makeISOBMFFBox("\xA9xyz", []byte("+10.7769+106.7009/"))
	moovUDTA := makeISOBMFFBox("udta", bytes.Join([][]byte{
		makeISOBMFFBox("\xA9nam", []byte("STUDENT_HOME_ADDRESS_VIDEO")),
		makeISOBMFFBox("meta", []byte("NESTED_META_OWNER_SECRET")),
	}, nil))
	moovMeta := makeISOBMFFFullBox("meta", 0, [3]byte{}, []byte("MOOV_META_IPHONE_SERIAL_12345"))
	moovBox := makeISOBMFFBox("moov", bytes.Join([][]byte{
		makeISOBMFFBox("mvhd", []byte("KEEP_MVHD_HEADER")),
		trakBox,
		qtGPSBox,
		moovUDTA,
		moovMeta,
	}, nil))
	xmpBox := makeISOBMFFBox("XMP_", []byte("<x:xmpmeta>TOP_XMP_SECRET</x:xmpmeta>"))
	xmpUUIDPayload := append(append([]byte(nil), isoBMFFXMPBoxUUID[:]...), []byte("<x:xmpmeta>UUID_XMP_GPS_SECRET</x:xmpmeta>")...)
	xmpUUIDBox := makeISOBMFFBox("uuid", xmpUUIDPayload)
	largeUDTA := makeISOBMFFLargeBox("udta", []byte("LARGESIZE_UDTA_SECRET"))
	mdatBox := makeISOBMFFBox("mdat", mdatPayload)

	for _, tc := range []struct {
		name       string
		ftyp       []byte
		extraCheck string
	}{
		{name: "mp4", ftyp: makeISOBMFFFtyp("mp42", "isom", "mp42")},
		{name: "quicktime_mov", ftyp: makeISOBMFFFtyp("qt  ", "qt  ")},
		{name: "m4v", ftyp: makeISOBMFFFtyp("M4V ", "M4V ", "mp42", "isom")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dirty := bytes.Join([][]byte{tc.ftyp, moovBox, xmpBox, xmpUUIDBox, largeUDTA, mdatBox}, nil)
			dirtySnapshot := append([]byte(nil), dirty...)
			origMdatOffset := bytes.Index(dirty, mdatPayload)

			sanitized, stripped := stripImageMetadata(dirty)
			if !stripped {
				t.Fatalf("%s: expected metadata to be stripped", tc.name)
			}
			if !bytes.Equal(dirty, dirtySnapshot) {
				t.Fatalf("%s: input slice was mutated", tc.name)
			}
			if len(sanitized) != len(dirty) {
				t.Fatalf("%s: length changed from %d to %d (must preserve offsets)", tc.name, len(dirty), len(sanitized))
			}
			if gotMdatOffset := bytes.Index(sanitized, mdatPayload); gotMdatOffset != origMdatOffset {
				t.Fatalf("%s: mdat payload offset shifted from %d to %d", tc.name, origMdatOffset, gotMdatOffset)
			}
			if !bytes.Contains(sanitized, []byte("KEEP_MVHD_HEADER")) || !bytes.Contains(sanitized, stcoBox) {
				t.Fatalf("%s: mvhd or stco corrupted", tc.name)
			}
			for _, canary := range []string{
				"TRAK_UDTA_CAMERA_MODEL_SECRET",
				"+10.7769+106.7009/",
				"STUDENT_HOME_ADDRESS_VIDEO",
				"NESTED_META_OWNER_SECRET",
				"MOOV_META_IPHONE_SERIAL_12345",
				"TOP_XMP_SECRET",
				"UUID_XMP_GPS_SECRET",
				"LARGESIZE_UDTA_SECRET",
			} {
				if bytes.Contains(sanitized, []byte(canary)) {
					t.Fatalf("%s: sanitized output still contains %q", tc.name, canary)
				}
			}
			for _, wipedBoxType := range [][]byte{
				[]byte("udta"),
				[]byte("meta"),
				[]byte("XMP_"),
				[]byte("\xA9xyz"),
				[]byte("uuid"),
			} {
				if bytes.Contains(sanitized, wipedBoxType) {
					t.Fatalf("%s: sanitized output still contains box type %q", tc.name, wipedBoxType)
				}
			}
			if bytes.Count(sanitized, []byte("free")) < 7 {
				t.Fatalf("%s: expected scrubbed boxes replaced with free", tc.name)
			}
			if second, secondStripped := stripImageMetadata(sanitized); secondStripped || !bytes.Equal(second, sanitized) {
				t.Fatalf("%s: stripImageMetadata must be idempotent", tc.name)
			}
		})
	}
}

func makeHEIFInfeV2(itemID uint16, itemType string, extra []byte) []byte {
	payload := make([]byte, 8+len(extra))
	binary.BigEndian.PutUint16(payload[0:2], itemID)
	copy(payload[4:8], itemType)
	copy(payload[8:], extra)
	return makeISOBMFFFullBox("infe", 2, [3]byte{}, payload)
}

func makeHEIFInfeV3(itemID uint32, itemType string, extra []byte) []byte {
	payload := make([]byte, 10+len(extra))
	binary.BigEndian.PutUint32(payload[0:4], itemID)
	copy(payload[6:10], itemType)
	copy(payload[10:], extra)
	return makeISOBMFFFullBox("infe", 3, [3]byte{}, payload)
}

func makeHEIFIinfV0(entries ...[]byte) []byte {
	var body bytes.Buffer
	var count [2]byte
	binary.BigEndian.PutUint16(count[:], uint16(len(entries)))
	body.Write(count[:])
	for _, entry := range entries {
		body.Write(entry)
	}
	return makeISOBMFFFullBox("iinf", 0, [3]byte{}, body.Bytes())
}

type testHEIFILOCItem struct {
	itemID             uint32
	constructionMethod uint8
	baseOffset         uint64
	extentOffset       uint64
	extentLength       uint64
}

func makeHEIFIloc(version byte, offsetSize, lengthSize, baseOffsetSize int, items []testHEIFILOCItem) []byte {
	var body bytes.Buffer
	body.WriteByte(byte((offsetSize << 4) | lengthSize))
	body.WriteByte(byte(baseOffsetSize << 4))
	if version < 2 {
		var count [2]byte
		binary.BigEndian.PutUint16(count[:], uint16(len(items)))
		body.Write(count[:])
	} else {
		var count [4]byte
		binary.BigEndian.PutUint32(count[:], uint32(len(items)))
		body.Write(count[:])
	}
	writeN := func(v uint64, sz int) {
		switch sz {
		case 4:
			var b [4]byte
			binary.BigEndian.PutUint32(b[:], uint32(v))
			body.Write(b[:])
		case 8:
			var b [8]byte
			binary.BigEndian.PutUint64(b[:], v)
			body.Write(b[:])
		}
	}
	for _, it := range items {
		if version < 2 {
			var id [2]byte
			binary.BigEndian.PutUint16(id[:], uint16(it.itemID))
			body.Write(id[:])
		} else {
			var id [4]byte
			binary.BigEndian.PutUint32(id[:], it.itemID)
			body.Write(id[:])
		}
		if version == 1 || version == 2 {
			body.Write([]byte{0, it.constructionMethod & 0x0F})
		}
		body.Write([]byte{0, 0})
		writeN(it.baseOffset, baseOffsetSize)
		body.Write([]byte{0, 1})
		writeN(it.extentOffset, offsetSize)
		writeN(it.extentLength, lengthSize)
	}
	return makeISOBMFFFullBox("iloc", version, [3]byte{}, body.Bytes())
}

func TestStripImageMetadataHEIF(t *testing.T) {
	t.Parallel()

	primaryImageData := []byte("HEVC_PRIMARY_IMAGE_NALU_DATA_MUST_REMAIN_INTACT_123456")
	exifData := []byte("\x00\x00\x00\x06Exif\x00\x00MM\x00*HEIC_GPS_LAT_10_7769_LON_106_7009")
	xmpData := []byte("<x:xmpmeta>HEIC_XMP_DEVICE_OWNER_SECRET</x:xmpmeta>")
	idatXMPData := []byte("<x:xmpmeta>HEIC_IDAT_XMP_SECRET</x:xmpmeta>")

	buildHEIC := func(version byte, useV3Infe bool) []byte {
		ftyp := makeISOBMFFFtyp("heic", "mif1", "heic")
		pitm := makeISOBMFFFullBox("pitm", 0, [3]byte{}, []byte{0, 1})
		var iinf []byte
		if useV3Infe {
			iinf = makeHEIFIinfV0(
				makeHEIFInfeV3(1, "hvc1", []byte("\x00")),
				makeHEIFInfeV3(2, "Exif", []byte("\x00")),
				makeHEIFInfeV3(3, "mime", []byte("\x00application/rdf+xml\x00")),
				makeHEIFInfeV3(4, "mime", []byte("xmp\x00application/xmp+xml\x00")),
			)
		} else {
			iinf = makeHEIFIinfV0(
				makeHEIFInfeV2(1, "hvc1", []byte("\x00")),
				makeHEIFInfeV2(2, "Exif", []byte("\x00")),
				makeHEIFInfeV2(3, "mime", []byte("\x00application/rdf+xml\x00")),
				makeHEIFInfeV2(4, "mime", []byte("xmp\x00application/xmp+xml\x00")),
			)
		}
		idat := makeISOBMFFBox("idat", idatXMPData)

		offsetSize := 4
		lengthSize := 4
		if version == 2 {
			offsetSize = 8
			lengthSize = 8
		}
		placeholderIloc := makeHEIFIloc(version, offsetSize, lengthSize, 0, []testHEIFILOCItem{
			{itemID: 1, constructionMethod: 0},
			{itemID: 2, constructionMethod: 0},
			{itemID: 3, constructionMethod: 0},
			{itemID: 4, constructionMethod: 1},
		})
		placeholderMeta := makeISOBMFFFullBox("meta", 0, [3]byte{}, bytes.Join([][]byte{pitm, iinf, placeholderIloc, idat}, nil))
		mdatPayloadStart := uint64(len(ftyp) + len(placeholderMeta) + 8)
		exifOffset := mdatPayloadStart + uint64(len(primaryImageData))
		xmpOffset := exifOffset + uint64(len(exifData))

		realIloc := makeHEIFIloc(version, offsetSize, lengthSize, 0, []testHEIFILOCItem{
			{itemID: 1, constructionMethod: 0, extentOffset: mdatPayloadStart, extentLength: uint64(len(primaryImageData))},
			{itemID: 2, constructionMethod: 0, extentOffset: exifOffset, extentLength: uint64(len(exifData))},
			{itemID: 3, constructionMethod: 0, extentOffset: xmpOffset, extentLength: uint64(len(xmpData))},
			{itemID: 4, constructionMethod: 1, extentOffset: 0, extentLength: uint64(len(idatXMPData))},
		})
		meta := makeISOBMFFFullBox("meta", 0, [3]byte{}, bytes.Join([][]byte{pitm, iinf, realIloc, idat}, nil))
		mdat := makeISOBMFFBox("mdat", bytes.Join([][]byte{primaryImageData, exifData, xmpData}, nil))
		return bytes.Join([][]byte{ftyp, meta, mdat}, nil)
	}

	for _, tc := range []struct {
		name      string
		version   byte
		useV3Infe bool
	}{
		{name: "iloc_v1_infe_v2", version: 1, useV3Infe: false},
		{name: "iloc_v2_infe_v3_64bit", version: 2, useV3Infe: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dirtyHEIC := buildHEIC(tc.version, tc.useV3Infe)
			dirtySnapshot := append([]byte(nil), dirtyHEIC...)

			sanitized, stripped := stripImageMetadata(dirtyHEIC)
			if !stripped {
				t.Fatalf("%s: expected HEIC metadata to be stripped", tc.name)
			}
			if !bytes.Equal(dirtyHEIC, dirtySnapshot) {
				t.Fatalf("%s: input slice mutated", tc.name)
			}
			if len(sanitized) != len(dirtyHEIC) {
				t.Fatalf("%s: length changed from %d to %d", tc.name, len(dirtyHEIC), len(sanitized))
			}
			if !bytes.Contains(sanitized, []byte("meta")) || !bytes.Contains(sanitized, []byte("iinf")) || !bytes.Contains(sanitized, []byte("iloc")) {
				t.Fatalf("%s: HEIC meta container must not be wiped", tc.name)
			}
			if !bytes.Contains(sanitized, primaryImageData) {
				t.Fatalf("%s: primary HEVC image payload corrupted", tc.name)
			}
			for _, canary := range []string{
				"HEIC_GPS_LAT_10_7769_LON_106_7009",
				"HEIC_XMP_DEVICE_OWNER_SECRET",
				"HEIC_IDAT_XMP_SECRET",
			} {
				if bytes.Contains(sanitized, []byte(canary)) {
					t.Fatalf("%s: sanitized HEIC still contains %q", tc.name, canary)
				}
			}
			if second, secondStripped := stripImageMetadata(sanitized); secondStripped || !bytes.Equal(second, sanitized) {
				t.Fatalf("%s: stripImageMetadata must be idempotent on HEIC", tc.name)
			}
		})
	}

	t.Run("overlapping_malicious_exif_does_not_corrupt_primary_image", func(t *testing.T) {
		ftyp := makeISOBMFFFtyp("mif1", "heic")
		pitm := makeISOBMFFFullBox("pitm", 0, [3]byte{}, []byte{0, 1})
		iinf := makeHEIFIinfV0(
			makeHEIFInfeV2(1, "hvc1", []byte("\x00")),
			makeHEIFInfeV2(2, "Exif", []byte("\x00")),
		)
		placeholderIloc := makeHEIFIloc(0, 4, 4, 0, []testHEIFILOCItem{
			{itemID: 1},
			{itemID: 2},
		})
		placeholderMeta := makeISOBMFFFullBox("meta", 0, [3]byte{}, bytes.Join([][]byte{pitm, iinf, placeholderIloc}, nil))
		mdatPayloadStart := uint64(len(ftyp) + len(placeholderMeta) + 8)
		realIloc := makeHEIFIloc(0, 4, 4, 0, []testHEIFILOCItem{
			{itemID: 1, extentOffset: mdatPayloadStart, extentLength: uint64(len(primaryImageData))},
			{itemID: 2, extentOffset: mdatPayloadStart, extentLength: 16},
		})
		meta := makeISOBMFFFullBox("meta", 0, [3]byte{}, bytes.Join([][]byte{pitm, iinf, realIloc}, nil))
		mdat := makeISOBMFFBox("mdat", primaryImageData)
		maliciousHEIC := bytes.Join([][]byte{ftyp, meta, mdat}, nil)

		out, stripped := stripImageMetadata(maliciousHEIC)
		if stripped || !bytes.Equal(out, maliciousHEIC) {
			t.Fatalf("expected overlapping Exif extent to be safely skipped: stripped=%v", stripped)
		}
	})
}

func TestStripImageMetadataMalformedNewFormats(t *testing.T) {
	t.Parallel()

	deepMoov := makeISOBMFFBox("udta", []byte("TOO_DEEP_SECRET"))
	for i := 0; i < 16; i++ {
		deepMoov = makeISOBMFFBox("moov", deepMoov)
	}
	deepMP4 := append(makeISOBMFFFtyp("isom", "mp42"), deepMoov...)

	eofSizeZeroUDTA := make([]byte, 8+len("EOF_UDTA_SECRET"))
	binary.BigEndian.PutUint32(eofSizeZeroUDTA[0:4], 0)
	copy(eofSizeZeroUDTA[4:8], "udta")
	copy(eofSizeZeroUDTA[8:], "EOF_UDTA_SECRET")
	mp4SizeZero := append(makeISOBMFFFtyp("isom", "mp41"), eofSizeZeroUDTA...)

	malformedInputs := [][]byte{
		[]byte("GIF89a"),
		[]byte("GIF89a\x01\x00\x01\x00\x87\x00\x00\xFF\xFF"),
		[]byte("GIF89a\x01\x00\x01\x00\x00\x00\x00\x21\xFE\xFFshort"),
		[]byte("GIF89a\x01\x00\x01\x00\x00\x00\x00\x21\xFF\x0BXMP DataXMP\xFFshort"),
		[]byte("GIF89a\x01\x00\x01\x00\x00\x00\x00\x2C\x00\x00"),
		append(makeISOBMFFFtyp("isom"), []byte{0, 0, 0, 4, 'm', 'o', 'o', 'v'}...),
		append(makeISOBMFFFtyp("isom"), []byte{0, 0, 0, 1, 'u', 'd', 't', 'a', 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF}...),
		append(makeISOBMFFFtyp("heic"), []byte{0, 0, 0, 12, 'm', 'e', 't', 'a', 0, 0, 0, 0}...),
		append(makeISOBMFFFtyp("heic"), makeISOBMFFFullBox("meta", 0, [3]byte{}, bytes.Join([][]byte{
			makeISOBMFFFullBox("iinf", 1, [3]byte{}, []byte{0xFF, 0xFF, 0xFF, 0xFF}),
			makeISOBMFFFullBox("iloc", 1, [3]byte{}, []byte{0x33, 0x00, 0x00, 0x01}),
		}, nil))...),
		deepMP4,
		mp4SizeZero,
	}

	for idx, raw := range malformedInputs {
		snapshot := append([]byte(nil), raw...)
		out, stripped := stripImageMetadata(raw)
		if !bytes.Equal(raw, snapshot) {
			t.Fatalf("case %d mutated input bytes", idx)
		}
		if stripped {
			if len(out) > len(raw) {
				t.Fatalf("case %d expanded bytes from %d to %d", idx, len(raw), len(out))
			}
			out2, stripped2 := stripImageMetadata(out)
			if stripped2 || !bytes.Equal(out2, out) {
				t.Fatalf("case %d not idempotent", idx)
			}
		} else if !bytes.Equal(out, raw) {
			t.Fatalf("case %d returned stripped=false with altered bytes", idx)
		}
	}

	outSizeZero, strippedSizeZero := stripImageMetadata(mp4SizeZero)
	if !strippedSizeZero || bytes.Contains(outSizeZero, []byte("EOF_UDTA_SECRET")) || len(outSizeZero) != len(mp4SizeZero) {
		t.Fatalf("size==0 udta box was not scrubbed cleanly: stripped=%v len=%d/%d", strippedSizeZero, len(outSizeZero), len(mp4SizeZero))
	}
}

func TestStripImageMetadataInPlaceParity(t *testing.T) {
	t.Parallel()

	makeJPEGSeg := func(marker byte, payload []byte) []byte {
		out := make([]byte, 4+len(payload))
		out[0] = 0xFF
		out[1] = marker
		binary.BigEndian.PutUint16(out[2:4], uint16(len(payload)+2))
		copy(out[4:], payload)
		return out
	}
	jpegInput := bytes.Join([][]byte{
		{0xFF, 0xD8},
		makeJPEGSeg(0xE1, []byte("Exif\x00\x00GPS_SECRET_INPLACE")),
		makeJPEGSeg(0xE2, append([]byte("ICC_PROFILE\x00"), []byte{1, 2, 3, 4}...)),
		makeJPEGSeg(0xFE, []byte("COMMENT_SECRET")),
		makeJPEGSeg(0xDA, []byte{0x01, 0x01, 0x00, 0x00, 0x3F, 0x00}),
		{0x11, 0x22, 0xFF, 0x00, 0x33},
		{0xFF, 0xD9},
		[]byte("TRAILING_SECRET"),
	}, nil)

	makePNGChunk := func(chunkType string, payload []byte) []byte {
		out := make([]byte, 12+len(payload))
		binary.BigEndian.PutUint32(out[0:4], uint32(len(payload)))
		copy(out[4:8], chunkType)
		copy(out[8:8+len(payload)], payload)
		return out
	}
	pngInput := bytes.Join([][]byte{
		pngFileSignature,
		makePNGChunk("IHDR", make([]byte, 13)),
		makePNGChunk("tEXt", []byte("Author\x00SECRET_NAME")),
		makePNGChunk("IDAT", []byte{1, 2, 3, 4}),
		makePNGChunk("eXIf", []byte("EXIF_SECRET")),
		makePNGChunk("IEND", nil),
		[]byte("PNG_TRAILING"),
	}, nil)

	makeWebPChunk := func(fourCC string, payload []byte) []byte {
		padded := len(payload) + (len(payload) & 1)
		out := make([]byte, 8+padded)
		copy(out[0:4], fourCC)
		binary.LittleEndian.PutUint32(out[4:8], uint32(len(payload)))
		copy(out[8:], payload)
		return out
	}
	vp8xPayload := make([]byte, 10)
	vp8xPayload[0] = webpVP8XFlagEXIF | webpVP8XFlagXMP
	webpBody := bytes.Join([][]byte{
		makeWebPChunk("VP8X", vp8xPayload),
		makeWebPChunk("EXIF", []byte("WEBP_EXIF_SECRET")),
		makeWebPChunk("VP8 ", []byte{0x01, 0x02, 0x03}),
		makeWebPChunk("XMP ", []byte("<xmp>SECRET</xmp>")),
	}, nil)
	webpInput := make([]byte, 12+len(webpBody))
	copy(webpInput[0:4], "RIFF")
	binary.LittleEndian.PutUint32(webpInput[4:8], uint32(4+len(webpBody)))
	copy(webpInput[8:12], "WEBP")
	copy(webpInput[12:], webpBody)

	webpVP8XOnlyBody := bytes.Join([][]byte{
		makeWebPChunk("VP8X", vp8xPayload),
		makeWebPChunk("VP8 ", []byte{0x01, 0x02, 0x03, 0x04}),
	}, nil)
	webpVP8XOnly := make([]byte, 12+len(webpVP8XOnlyBody))
	copy(webpVP8XOnly[0:4], "RIFF")
	binary.LittleEndian.PutUint32(webpVP8XOnly[4:8], uint32(4+len(webpVP8XOnlyBody)))
	copy(webpVP8XOnly[8:12], "WEBP")
	copy(webpVP8XOnly[12:], webpVP8XOnlyBody)

	baseGIF := buildTestAnimatedGIF(t)
	gifInput := append(
		append(append([]byte(nil), baseGIF[:len(baseGIF)-1]...), []byte{0x21, 0xFE, 0x06, 'S', 'E', 'C', 'R', 'E', 'T', 0x00}...),
		0x3B, 'E', 'X', 'T', 'R', 'A',
	)

	mp4Input := bytes.Join([][]byte{
		makeISOBMFFFtyp("isom", "mp42"),
		makeISOBMFFBox("moov", makeISOBMFFBox("udta", []byte("MP4_UDTA_SECRET"))),
		makeISOBMFFBox("mdat", []byte{0xDE, 0xAD, 0xBE, 0xEF}),
	}, nil)

	primaryImageData := []byte("HEVC_PRIMARY_PAYLOAD_1234567890")
	exifPayload := []byte("HEIC_EXIF_SECRET_DATA")
	ftyp := makeISOBMFFFtyp("mif1", "heic")
	pitm := makeISOBMFFFullBox("pitm", 0, [3]byte{}, []byte{0, 1})
	iinf := makeHEIFIinfV0(
		makeHEIFInfeV2(1, "hvc1", []byte("\x00")),
		makeHEIFInfeV2(2, "Exif", []byte("\x00")),
	)
	placeholderIloc := makeHEIFIloc(0, 4, 4, 0, []testHEIFILOCItem{{itemID: 1}, {itemID: 2}})
	placeholderMeta := makeISOBMFFFullBox("meta", 0, [3]byte{}, bytes.Join([][]byte{pitm, iinf, placeholderIloc}, nil))
	mdatStart := uint64(len(ftyp) + len(placeholderMeta) + 8)
	realIloc := makeHEIFIloc(0, 4, 4, 0, []testHEIFILOCItem{
		{itemID: 1, extentOffset: mdatStart, extentLength: uint64(len(primaryImageData))},
		{itemID: 2, extentOffset: mdatStart + uint64(len(primaryImageData)), extentLength: uint64(len(exifPayload))},
	})
	meta := makeISOBMFFFullBox("meta", 0, [3]byte{}, bytes.Join([][]byte{pitm, iinf, realIloc}, nil))
	mdat := makeISOBMFFBox("mdat", append(append([]byte(nil), primaryImageData...), exifPayload...))
	heicInput := bytes.Join([][]byte{ftyp, meta, mdat}, nil)

	cases := []struct {
		name  string
		input []byte
	}{
		{name: "jpeg", input: jpegInput},
		{name: "png", input: pngInput},
		{name: "webp", input: webpInput},
		{name: "webp_vp8x_only", input: webpVP8XOnly},
		{name: "gif", input: gifInput},
		{name: "mp4", input: mp4Input},
		{name: "heic", input: heicInput},
		{name: "clean_gif", input: baseGIF},
		{name: "malformed_gif", input: []byte("GIF89a\x01\x00\x01\x00\x00\x00\x00\x21\xFE\xFFshort")},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			copySrc := append([]byte(nil), tc.input...)
			inPlaceBuf := append([]byte(nil), tc.input...)
			wantOut, wantStripped := stripImageMetadata(copySrc)
			gotOut, gotStripped := stripImageMetadataInPlace(inPlaceBuf)

			if gotStripped != wantStripped {
				t.Fatalf("%s: stripped=%v, want %v", tc.name, gotStripped, wantStripped)
			}
			if !bytes.Equal(gotOut, wantOut) {
				t.Fatalf("%s: byte mismatch len got=%d want=%d", tc.name, len(gotOut), len(wantOut))
			}
			if len(gotOut) > 0 && &gotOut[0] != &inPlaceBuf[0] {
				t.Fatalf("%s: expected in-place result to reuse input backing array", tc.name)
			}
			for i := len(gotOut); i < len(inPlaceBuf); i++ {
				if inPlaceBuf[i] != 0 {
					t.Fatalf("%s: trailing byte at %d was not cleared (0x%02x)", tc.name, i, inPlaceBuf[i])
				}
			}
		})
	}
}
