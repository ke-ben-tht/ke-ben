package api

import (
	"bytes"
	"encoding/binary"
	"slices"
)

const (
	webpVP8XFlagEXIF         byte = 0x08
	webpVP8XFlagXMP          byte = 0x04
	maxISOBMFFRecursionDepth      = 8
)

var (
	pngFileSignature     = []byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A}
	jpegICCProfilePrefix = []byte("ICC_PROFILE\x00")
	riffContainerFourCC  = []byte("RIFF")
	webpContainerFourCC  = []byte("WEBP")
	webpEXIFChunkFourCC  = []byte("EXIF")
	webpXMPChunkFourCC   = []byte("XMP ")
	webpVP8XChunkFourCC  = []byte("VP8X")
	gif87aSignature      = []byte("GIF87a")
	gif89aSignature      = []byte("GIF89a")
	gifXMPAppIdentifier  = []byte("XMP DataXMP")
	isoBMFFFtypFourCC    = []byte("ftyp")
	isoBMFFFtypBoxType   = [4]byte{'f', 't', 'y', 'p'}
	isoBMFFFreeBoxType   = [4]byte{'f', 'r', 'e', 'e'}
	isoBMFFMetaBoxType   = [4]byte{'m', 'e', 't', 'a'}
	isoBMFFMdatBoxType   = [4]byte{'m', 'd', 'a', 't'}
	isoBMFFUdtaBoxType   = [4]byte{'u', 'd', 't', 'a'}
	isoBMFFXMPBoxType    = [4]byte{'X', 'M', 'P', '_'}
	isoBMFFUUIDBoxType   = [4]byte{'u', 'u', 'i', 'd'}
	isoBMFFIinfBoxType   = [4]byte{'i', 'i', 'n', 'f'}
	isoBMFFInfeBoxType   = [4]byte{'i', 'n', 'f', 'e'}
	isoBMFFIlocBoxType   = [4]byte{'i', 'l', 'o', 'c'}
	isoBMFFIdatBoxType   = [4]byte{'i', 'd', 'a', 't'}
	isoBMFFPitmBoxType   = [4]byte{'p', 'i', 't', 'm'}
	isoBMFFXMPBoxUUID    = [16]byte{0xBE, 0x7A, 0xCF, 0xCB, 0x97, 0xA9, 0x42, 0xE8, 0x9C, 0x71, 0x99, 0x94, 0x91, 0xE3, 0xAF, 0xAC}
)

func stripImageMetadata(rawBytes []byte) ([]byte, bool) {
	if len(rawBytes) < 2 {
		return rawBytes, false
	}
	if rawBytes[0] == 0xFF && rawBytes[1] == 0xD8 {
		return stripJPEGMetadata(rawBytes)
	}
	if len(rawBytes) >= 8 && bytes.Equal(rawBytes[:8], pngFileSignature) {
		return stripPNGMetadata(rawBytes)
	}
	if len(rawBytes) >= 12 &&
		bytes.Equal(rawBytes[0:4], riffContainerFourCC) &&
		bytes.Equal(rawBytes[8:12], webpContainerFourCC) {
		return stripWebPMetadata(rawBytes)
	}
	if len(rawBytes) >= 13 &&
		(bytes.Equal(rawBytes[:6], gif87aSignature) || bytes.Equal(rawBytes[:6], gif89aSignature)) {
		return stripGIFMetadata(rawBytes)
	}
	if len(rawBytes) >= 16 && bytes.Equal(rawBytes[4:8], isoBMFFFtypFourCC) {
		return stripISOBMFFMetadataMode(rawBytes, false)
	}
	return rawBytes, false
}

func stripImageMetadataInPlace(rawBytes []byte) ([]byte, bool) {
	if len(rawBytes) < 2 {
		return rawBytes, false
	}
	if rawBytes[0] == 0xFF && rawBytes[1] == 0xD8 {
		return stripJPEGMetadataInPlace(rawBytes)
	}
	if len(rawBytes) >= 8 && bytes.Equal(rawBytes[:8], pngFileSignature) {
		return stripPNGMetadataInPlace(rawBytes)
	}
	if len(rawBytes) >= 12 &&
		bytes.Equal(rawBytes[0:4], riffContainerFourCC) &&
		bytes.Equal(rawBytes[8:12], webpContainerFourCC) {
		return stripWebPMetadataInPlace(rawBytes)
	}
	if len(rawBytes) >= 13 &&
		(bytes.Equal(rawBytes[:6], gif87aSignature) || bytes.Equal(rawBytes[:6], gif89aSignature)) {
		return stripGIFMetadataInPlace(rawBytes)
	}
	if len(rawBytes) >= 16 && bytes.Equal(rawBytes[4:8], isoBMFFFtypFourCC) {
		return stripISOBMFFMetadataMode(rawBytes, true)
	}
	return rawBytes, false
}

func isJPEGMetadataMarker(marker byte) bool {
	return marker == 0xE1 || (marker >= 0xE2 && marker <= 0xEF) || marker == 0xFE
}

func shouldStripJPEGSegment(marker byte, segmentPayload []byte) bool {
	if marker == 0xE1 || (marker >= 0xE3 && marker <= 0xEF) || marker == 0xFE {
		return true
	}
	if marker == 0xE2 {
		return !bytes.HasPrefix(segmentPayload, jpegICCProfilePrefix)
	}
	return false
}

func scanJPEGEntropyEnd(data []byte, scanStart int) int {
	pos := scanStart
	for pos < len(data) {
		relFF := bytes.IndexByte(data[pos:], 0xFF)
		if relFF < 0 {
			return len(data)
		}
		runStart := pos + relFF
		markerPos := runStart + 1
		for markerPos < len(data) && data[markerPos] == 0xFF {
			markerPos++
		}
		if markerPos >= len(data) {
			return len(data)
		}
		marker := data[markerPos]
		if marker == 0x00 || (marker >= 0xD0 && marker <= 0xD7) {
			pos = markerPos + 1
			continue
		}
		return runStart
	}
	return len(data)
}

func stripJPEGMetadata(data []byte) ([]byte, bool) {
	var sanitized []byte
	modified := false
	afterEntropyScan := false
	offset := 2

	ensureSanitized := func(prefixEnd int, dropBytes int) {
		if modified {
			return
		}
		initialCap := len(data) - dropBytes
		if initialCap < prefixEnd {
			initialCap = prefixEnd
		}
		sanitized = make([]byte, prefixEnd, initialCap)
		copy(sanitized, data[:prefixEnd])
		modified = true
	}

	for offset < len(data) {
		if data[offset] != 0xFF {
			if !modified {
				return data, false
			}
			if !afterEntropyScan {
				sanitized = append(sanitized, data[offset:]...)
			}
			return sanitized, true
		}

		markerPos := offset + 1
		for markerPos < len(data) && data[markerPos] == 0xFF {
			markerPos++
		}
		if markerPos >= len(data) {
			if !modified {
				return data, false
			}
			sanitized = append(sanitized, data[offset:]...)
			return sanitized, true
		}

		marker := data[markerPos]
		if marker == 0x00 {
			if !modified {
				return data, false
			}
			if !afterEntropyScan {
				sanitized = append(sanitized, data[offset:]...)
			}
			return sanitized, true
		}

		if marker == 0xD9 {
			eoiEnd := markerPos + 1
			if eoiEnd < len(data) {
				ensureSanitized(offset, len(data)-eoiEnd)
				sanitized = append(sanitized, data[offset:eoiEnd]...)
				return sanitized, true
			}
			if !modified {
				return data, false
			}
			sanitized = append(sanitized, data[offset:eoiEnd]...)
			return sanitized, true
		}

		if marker == 0xD8 || marker == 0x01 || (marker >= 0xD0 && marker <= 0xD7) {
			segmentEnd := markerPos + 1
			if modified {
				sanitized = append(sanitized, data[offset:segmentEnd]...)
			}
			if marker == 0xD8 || marker == 0x01 {
				afterEntropyScan = false
			}
			offset = segmentEnd
			continue
		}

		if markerPos+3 > len(data) {
			if isJPEGMetadataMarker(marker) {
				ensureSanitized(offset, len(data)-offset)
				return sanitized, true
			}
			if !modified {
				return data, false
			}
			if !afterEntropyScan {
				sanitized = append(sanitized, data[offset:]...)
			}
			return sanitized, true
		}

		segmentLength := int(binary.BigEndian.Uint16(data[markerPos+1 : markerPos+3]))
		segmentEnd := markerPos + 1 + segmentLength
		if segmentLength < 2 || segmentEnd > len(data) {
			if isJPEGMetadataMarker(marker) {
				ensureSanitized(offset, len(data)-offset)
				return sanitized, true
			}
			if !modified {
				return data, false
			}
			if !afterEntropyScan {
				sanitized = append(sanitized, data[offset:]...)
			}
			return sanitized, true
		}

		segmentPayload := data[markerPos+3 : segmentEnd]
		if shouldStripJPEGSegment(marker, segmentPayload) {
			ensureSanitized(offset, segmentEnd-offset)
			offset = segmentEnd
			continue
		}

		if marker == 0xDA {
			nextMarkerOffset := scanJPEGEntropyEnd(data, segmentEnd)
			if modified {
				sanitized = append(sanitized, data[offset:nextMarkerOffset]...)
			}
			afterEntropyScan = true
			offset = nextMarkerOffset
			continue
		}

		if modified {
			sanitized = append(sanitized, data[offset:segmentEnd]...)
		}
		afterEntropyScan = false
		offset = segmentEnd
	}

	if !modified {
		return data, false
	}
	return sanitized, true
}

func stripJPEGMetadataInPlace(data []byte) ([]byte, bool) {
	writePos := 0
	modified := false
	afterEntropyScan := false
	offset := 2

	markModified := func(prefixEnd int) {
		if modified {
			return
		}
		writePos = prefixEnd
		modified = true
	}
	appendRange := func(start, end int) {
		if writePos != start {
			copy(data[writePos:], data[start:end])
		}
		writePos += end - start
	}
	finish := func() ([]byte, bool) {
		if !modified {
			return data, false
		}
		clear(data[writePos:])
		return data[:writePos], true
	}

	for offset < len(data) {
		if data[offset] != 0xFF {
			if !modified {
				return data, false
			}
			if !afterEntropyScan {
				appendRange(offset, len(data))
			}
			return finish()
		}

		markerPos := offset + 1
		for markerPos < len(data) && data[markerPos] == 0xFF {
			markerPos++
		}
		if markerPos >= len(data) {
			if !modified {
				return data, false
			}
			appendRange(offset, len(data))
			return finish()
		}

		marker := data[markerPos]
		if marker == 0x00 {
			if !modified {
				return data, false
			}
			if !afterEntropyScan {
				appendRange(offset, len(data))
			}
			return finish()
		}

		if marker == 0xD9 {
			eoiEnd := markerPos + 1
			if eoiEnd < len(data) {
				markModified(offset)
				appendRange(offset, eoiEnd)
				return finish()
			}
			if !modified {
				return data, false
			}
			appendRange(offset, eoiEnd)
			return finish()
		}

		if marker == 0xD8 || marker == 0x01 || (marker >= 0xD0 && marker <= 0xD7) {
			segmentEnd := markerPos + 1
			if modified {
				appendRange(offset, segmentEnd)
			}
			if marker == 0xD8 || marker == 0x01 {
				afterEntropyScan = false
			}
			offset = segmentEnd
			continue
		}

		if markerPos+3 > len(data) {
			if isJPEGMetadataMarker(marker) {
				markModified(offset)
				return finish()
			}
			if !modified {
				return data, false
			}
			if !afterEntropyScan {
				appendRange(offset, len(data))
			}
			return finish()
		}

		segmentLength := int(binary.BigEndian.Uint16(data[markerPos+1 : markerPos+3]))
		segmentEnd := markerPos + 1 + segmentLength
		if segmentLength < 2 || segmentEnd > len(data) {
			if isJPEGMetadataMarker(marker) {
				markModified(offset)
				return finish()
			}
			if !modified {
				return data, false
			}
			if !afterEntropyScan {
				appendRange(offset, len(data))
			}
			return finish()
		}

		segmentPayload := data[markerPos+3 : segmentEnd]
		if shouldStripJPEGSegment(marker, segmentPayload) {
			markModified(offset)
			offset = segmentEnd
			continue
		}

		if marker == 0xDA {
			nextMarkerOffset := scanJPEGEntropyEnd(data, segmentEnd)
			if modified {
				appendRange(offset, nextMarkerOffset)
			}
			afterEntropyScan = true
			offset = nextMarkerOffset
			continue
		}

		if modified {
			appendRange(offset, segmentEnd)
		}
		afterEntropyScan = false
		offset = segmentEnd
	}

	return finish()
}

func isValidPNGChunkType(chunkType []byte) bool {
	if len(chunkType) != 4 {
		return false
	}
	for _, b := range chunkType {
		isUpper := b >= 'A' && b <= 'Z'
		isLower := b >= 'a' && b <= 'z'
		if !isUpper && !isLower {
			return false
		}
	}
	return true
}

func isPNGMetadataChunkType(chunkType []byte) bool {
	switch string(chunkType) {
	case "eXIf", "tEXt", "iTXt", "zTXt", "tIME":
		return true
	default:
		return false
	}
}

func stripPNGMetadata(data []byte) ([]byte, bool) {
	var sanitized []byte
	modified := false
	offset := 8

	ensureSanitized := func(prefixEnd int, dropBytes int) {
		if modified {
			return
		}
		initialCap := len(data) - dropBytes
		if initialCap < prefixEnd {
			initialCap = prefixEnd
		}
		sanitized = make([]byte, prefixEnd, initialCap)
		copy(sanitized, data[:prefixEnd])
		modified = true
	}

	for offset < len(data) {
		if offset+12 > len(data) {
			if !modified {
				return data, false
			}
			sanitized = append(sanitized, data[offset:]...)
			return sanitized, true
		}

		chunkLength := uint64(binary.BigEndian.Uint32(data[offset : offset+4]))
		chunkType := data[offset+4 : offset+8]
		if !isValidPNGChunkType(chunkType) {
			if !modified {
				return data, false
			}
			sanitized = append(sanitized, data[offset:]...)
			return sanitized, true
		}

		isMetadata := isPNGMetadataChunkType(chunkType)
		remainingBytes := uint64(len(data) - offset)
		if chunkLength > remainingBytes-12 {
			if isMetadata {
				ensureSanitized(offset, len(data)-offset)
				return sanitized, true
			}
			if !modified {
				return data, false
			}
			sanitized = append(sanitized, data[offset:]...)
			return sanitized, true
		}

		chunkTotal := int(12 + chunkLength)
		chunkEnd := offset + chunkTotal

		if isMetadata {
			ensureSanitized(offset, chunkTotal)
			offset = chunkEnd
			continue
		}

		if chunkType[0] == 'I' && chunkType[1] == 'E' && chunkType[2] == 'N' && chunkType[3] == 'D' {
			if chunkEnd < len(data) {
				ensureSanitized(offset, len(data)-chunkEnd)
				sanitized = append(sanitized, data[offset:chunkEnd]...)
				return sanitized, true
			}
			if !modified {
				return data, false
			}
			sanitized = append(sanitized, data[offset:chunkEnd]...)
			return sanitized, true
		}

		if modified {
			sanitized = append(sanitized, data[offset:chunkEnd]...)
		}
		offset = chunkEnd
	}

	if !modified {
		return data, false
	}
	return sanitized, true
}

func stripPNGMetadataInPlace(data []byte) ([]byte, bool) {
	writePos := 0
	modified := false
	offset := 8

	markModified := func(prefixEnd int) {
		if modified {
			return
		}
		writePos = prefixEnd
		modified = true
	}
	appendRange := func(start, end int) {
		if writePos != start {
			copy(data[writePos:], data[start:end])
		}
		writePos += end - start
	}
	finish := func() ([]byte, bool) {
		if !modified {
			return data, false
		}
		clear(data[writePos:])
		return data[:writePos], true
	}

	for offset < len(data) {
		if offset+12 > len(data) {
			if !modified {
				return data, false
			}
			appendRange(offset, len(data))
			return finish()
		}

		chunkLength := uint64(binary.BigEndian.Uint32(data[offset : offset+4]))
		chunkType := data[offset+4 : offset+8]
		if !isValidPNGChunkType(chunkType) {
			if !modified {
				return data, false
			}
			appendRange(offset, len(data))
			return finish()
		}

		isMetadata := isPNGMetadataChunkType(chunkType)
		remainingBytes := uint64(len(data) - offset)
		if chunkLength > remainingBytes-12 {
			if isMetadata {
				markModified(offset)
				return finish()
			}
			if !modified {
				return data, false
			}
			appendRange(offset, len(data))
			return finish()
		}

		chunkTotal := int(12 + chunkLength)
		chunkEnd := offset + chunkTotal

		if isMetadata {
			markModified(offset)
			offset = chunkEnd
			continue
		}

		if chunkType[0] == 'I' && chunkType[1] == 'E' && chunkType[2] == 'N' && chunkType[3] == 'D' {
			if chunkEnd < len(data) {
				markModified(offset)
				appendRange(offset, chunkEnd)
				return finish()
			}
			if !modified {
				return data, false
			}
			appendRange(offset, chunkEnd)
			return finish()
		}

		if modified {
			appendRange(offset, chunkEnd)
		}
		offset = chunkEnd
	}

	return finish()
}

func clearWebPVP8XMetadataFlags(data []byte) bool {
	clearedAny := false
	offset := 12
	for offset+8 <= len(data) {
		chunkFourCC := data[offset : offset+4]
		chunkSize := uint64(binary.LittleEndian.Uint32(data[offset+4 : offset+8]))
		remainingBytes := uint64(len(data) - offset)
		if chunkSize > remainingBytes-8 {
			break
		}
		if bytes.Equal(chunkFourCC, webpVP8XChunkFourCC) && chunkSize >= 10 {
			flagOffset := offset + 8
			if data[flagOffset]&(webpVP8XFlagEXIF|webpVP8XFlagXMP) != 0 {
				data[flagOffset] &^= webpVP8XFlagEXIF | webpVP8XFlagXMP
				clearedAny = true
			}
		}
		paddedSize := chunkSize + (chunkSize & 1)
		nextOffset := offset + int(8+paddedSize)
		if nextOffset > len(data) {
			break
		}
		offset = nextOffset
	}
	return clearedAny
}

func stripWebPMetadata(data []byte) ([]byte, bool) {
	var sanitized []byte
	modified := false
	hasVP8XMetadataFlags := false
	offset := 12

	ensureSanitized := func(prefixEnd int, dropBytes int) {
		if modified {
			return
		}
		initialCap := len(data) - dropBytes
		if initialCap < prefixEnd {
			initialCap = prefixEnd
		}
		sanitized = make([]byte, prefixEnd, initialCap)
		copy(sanitized, data[:prefixEnd])
		modified = true
	}

	for offset < len(data) {
		if offset+8 > len(data) {
			if modified {
				sanitized = append(sanitized, data[offset:]...)
			}
			break
		}

		chunkFourCC := data[offset : offset+4]
		chunkSize := uint64(binary.LittleEndian.Uint32(data[offset+4 : offset+8]))
		isMetadata := bytes.Equal(chunkFourCC, webpEXIFChunkFourCC) || bytes.Equal(chunkFourCC, webpXMPChunkFourCC)

		remainingBytes := uint64(len(data) - offset)
		if chunkSize > remainingBytes-8 {
			if isMetadata {
				ensureSanitized(offset, len(data)-offset)
				break
			}
			if !modified {
				if hasVP8XMetadataFlags {
					sanitized = make([]byte, len(data))
					copy(sanitized, data)
					clearWebPVP8XMetadataFlags(sanitized)
					binary.LittleEndian.PutUint32(sanitized[4:8], uint32(len(sanitized)-8))
					return sanitized, true
				}
				return data, false
			}
			sanitized = append(sanitized, data[offset:]...)
			break
		}

		paddedSize := chunkSize + (chunkSize & 1)
		rawEnd := offset + int(8+chunkSize)
		paddedEnd := offset + int(8+paddedSize)
		hasPadByte := paddedEnd <= len(data)
		actualEnd := paddedEnd
		if !hasPadByte {
			actualEnd = rawEnd
		}

		if isMetadata {
			ensureSanitized(offset, actualEnd-offset)
			offset = actualEnd
			continue
		}

		if bytes.Equal(chunkFourCC, webpVP8XChunkFourCC) && chunkSize >= 10 {
			if data[offset+8]&(webpVP8XFlagEXIF|webpVP8XFlagXMP) != 0 {
				hasVP8XMetadataFlags = true
			}
		}

		if modified {
			sanitized = append(sanitized, data[offset:actualEnd]...)
			if chunkSize&1 == 1 && !hasPadByte {
				sanitized = append(sanitized, 0)
			}
		}
		offset = actualEnd
	}

	if !modified {
		if hasVP8XMetadataFlags {
			sanitized = make([]byte, len(data))
			copy(sanitized, data)
			clearWebPVP8XMetadataFlags(sanitized)
			binary.LittleEndian.PutUint32(sanitized[4:8], uint32(len(sanitized)-8))
			return sanitized, true
		}
		return data, false
	}

	if hasVP8XMetadataFlags {
		clearWebPVP8XMetadataFlags(sanitized)
	}
	if len(sanitized) >= 12 {
		binary.LittleEndian.PutUint32(sanitized[4:8], uint32(len(sanitized)-8))
	}
	return sanitized, true
}

func stripWebPMetadataInPlace(data []byte) ([]byte, bool) {
	writePos := 0
	modified := false
	hasVP8XMetadataFlags := false
	offset := 12

	markModified := func(prefixEnd int) {
		if modified {
			return
		}
		writePos = prefixEnd
		modified = true
	}
	appendRange := func(start, end int) {
		if writePos != start {
			copy(data[writePos:], data[start:end])
		}
		writePos += end - start
	}

	for offset < len(data) {
		if offset+8 > len(data) {
			if modified {
				appendRange(offset, len(data))
			}
			break
		}

		chunkFourCC := data[offset : offset+4]
		chunkSize := uint64(binary.LittleEndian.Uint32(data[offset+4 : offset+8]))
		isMetadata := bytes.Equal(chunkFourCC, webpEXIFChunkFourCC) || bytes.Equal(chunkFourCC, webpXMPChunkFourCC)

		remainingBytes := uint64(len(data) - offset)
		if chunkSize > remainingBytes-8 {
			if isMetadata {
				markModified(offset)
				break
			}
			if !modified {
				if hasVP8XMetadataFlags {
					clearWebPVP8XMetadataFlags(data)
					binary.LittleEndian.PutUint32(data[4:8], uint32(len(data)-8))
					return data, true
				}
				return data, false
			}
			appendRange(offset, len(data))
			break
		}

		paddedSize := chunkSize + (chunkSize & 1)
		rawEnd := offset + int(8+chunkSize)
		paddedEnd := offset + int(8+paddedSize)
		hasPadByte := paddedEnd <= len(data)
		actualEnd := paddedEnd
		if !hasPadByte {
			actualEnd = rawEnd
		}

		if isMetadata {
			markModified(offset)
			offset = actualEnd
			continue
		}

		if bytes.Equal(chunkFourCC, webpVP8XChunkFourCC) && chunkSize >= 10 {
			if data[offset+8]&(webpVP8XFlagEXIF|webpVP8XFlagXMP) != 0 {
				hasVP8XMetadataFlags = true
			}
		}

		if modified {
			appendRange(offset, actualEnd)
			if chunkSize&1 == 1 && !hasPadByte {
				if writePos < len(data) {
					data[writePos] = 0
				} else {
					data = append(data, 0)
				}
				writePos++
			}
		}
		offset = actualEnd
	}

	if !modified {
		if hasVP8XMetadataFlags {
			clearWebPVP8XMetadataFlags(data)
			binary.LittleEndian.PutUint32(data[4:8], uint32(len(data)-8))
			return data, true
		}
		return data, false
	}

	clear(data[writePos:])
	out := data[:writePos]
	if hasVP8XMetadataFlags {
		clearWebPVP8XMetadataFlags(out)
	}
	if len(out) >= 12 {
		binary.LittleEndian.PutUint32(out[4:8], uint32(len(out)-8))
	}
	return out, true
}

func skipGIFSubBlocks(data []byte, pos int) (int, bool) {
	for {
		if pos >= len(data) {
			return len(data), false
		}
		subLen := int(data[pos])
		pos++
		if subLen == 0 {
			return pos, true
		}
		if subLen > len(data)-pos {
			return len(data), false
		}
		pos += subLen
	}
}

func stripGIFMetadata(data []byte) ([]byte, bool) {
	if len(data) < 13 {
		return data, false
	}
	offset := 13
	packedLSD := data[10]
	if packedLSD&0x80 != 0 {
		gctSize := 3 * (1 << ((packedLSD & 0x07) + 1))
		if gctSize > len(data)-offset {
			return data, false
		}
		offset += gctSize
	}

	var sanitized []byte
	modified := false
	ensureSanitized := func(prefixEnd int, dropBytes int) {
		if modified {
			return
		}
		initialCap := len(data) - dropBytes
		if initialCap < prefixEnd {
			initialCap = prefixEnd
		}
		sanitized = make([]byte, prefixEnd, initialCap)
		copy(sanitized, data[:prefixEnd])
		modified = true
	}
	abort := func() ([]byte, bool) {
		if !modified {
			return data, false
		}
		sanitized = append(sanitized, data[offset:]...)
		return sanitized, true
	}

	for offset < len(data) {
		switch data[offset] {
		case 0x3B:
			trailerEnd := offset + 1
			if trailerEnd < len(data) {
				ensureSanitized(offset, len(data)-trailerEnd)
				sanitized = append(sanitized, 0x3B)
				return sanitized, true
			}
			if !modified {
				return data, false
			}
			sanitized = append(sanitized, 0x3B)
			return sanitized, true

		case 0x2C:
			if len(data)-offset < 10 {
				return abort()
			}
			packedImg := data[offset+9]
			pos := offset + 10
			if packedImg&0x80 != 0 {
				lctSize := 3 * (1 << ((packedImg & 0x07) + 1))
				if lctSize > len(data)-pos {
					return abort()
				}
				pos += lctSize
			}
			if pos >= len(data) {
				return abort()
			}
			pos++
			end, ok := skipGIFSubBlocks(data, pos)
			if !ok {
				return abort()
			}
			if modified {
				sanitized = append(sanitized, data[offset:end]...)
			}
			offset = end

		case 0x21:
			if len(data)-offset < 2 {
				return abort()
			}
			switch data[offset+1] {
			case 0xFE:
				end, ok := skipGIFSubBlocks(data, offset+2)
				if !ok {
					ensureSanitized(offset, len(data)-offset)
					return sanitized, true
				}
				ensureSanitized(offset, end-offset)
				offset = end

			case 0xFF:
				if len(data)-offset < 3 {
					return abort()
				}
				blockSize := int(data[offset+2])
				if blockSize > len(data)-(offset+3) {
					return abort()
				}
				headerEnd := offset + 3 + blockSize
				isXMP := blockSize == len(gifXMPAppIdentifier) &&
					bytes.Equal(data[offset+3:headerEnd], gifXMPAppIdentifier)
				end, ok := skipGIFSubBlocks(data, headerEnd)
				if isXMP {
					if !ok {
						ensureSanitized(offset, len(data)-offset)
						return sanitized, true
					}
					ensureSanitized(offset, end-offset)
					offset = end
					continue
				}
				if !ok {
					return abort()
				}
				if modified {
					sanitized = append(sanitized, data[offset:end]...)
				}
				offset = end

			default:
				end, ok := skipGIFSubBlocks(data, offset+2)
				if !ok {
					return abort()
				}
				if modified {
					sanitized = append(sanitized, data[offset:end]...)
				}
				offset = end
			}

		default:
			return abort()
		}
	}

	if !modified {
		return data, false
	}
	return sanitized, true
}

func stripGIFMetadataInPlace(data []byte) ([]byte, bool) {
	if len(data) < 13 {
		return data, false
	}
	offset := 13
	packedLSD := data[10]
	if packedLSD&0x80 != 0 {
		gctSize := 3 * (1 << ((packedLSD & 0x07) + 1))
		if gctSize > len(data)-offset {
			return data, false
		}
		offset += gctSize
	}

	writePos := 0
	modified := false
	markModified := func(prefixEnd int) {
		if modified {
			return
		}
		writePos = prefixEnd
		modified = true
	}
	appendRange := func(start, end int) {
		if writePos != start {
			copy(data[writePos:], data[start:end])
		}
		writePos += end - start
	}
	finish := func() ([]byte, bool) {
		if !modified {
			return data, false
		}
		clear(data[writePos:])
		return data[:writePos], true
	}
	abort := func() ([]byte, bool) {
		if !modified {
			return data, false
		}
		appendRange(offset, len(data))
		return finish()
	}

	for offset < len(data) {
		switch data[offset] {
		case 0x3B:
			trailerEnd := offset + 1
			if trailerEnd < len(data) {
				markModified(offset)
				data[writePos] = 0x3B
				writePos++
				return finish()
			}
			if !modified {
				return data, false
			}
			data[writePos] = 0x3B
			writePos++
			return finish()

		case 0x2C:
			if len(data)-offset < 10 {
				return abort()
			}
			packedImg := data[offset+9]
			pos := offset + 10
			if packedImg&0x80 != 0 {
				lctSize := 3 * (1 << ((packedImg & 0x07) + 1))
				if lctSize > len(data)-pos {
					return abort()
				}
				pos += lctSize
			}
			if pos >= len(data) {
				return abort()
			}
			pos++
			end, ok := skipGIFSubBlocks(data, pos)
			if !ok {
				return abort()
			}
			if modified {
				appendRange(offset, end)
			}
			offset = end

		case 0x21:
			if len(data)-offset < 2 {
				return abort()
			}
			switch data[offset+1] {
			case 0xFE:
				end, ok := skipGIFSubBlocks(data, offset+2)
				if !ok {
					markModified(offset)
					return finish()
				}
				markModified(offset)
				offset = end

			case 0xFF:
				if len(data)-offset < 3 {
					return abort()
				}
				blockSize := int(data[offset+2])
				if blockSize > len(data)-(offset+3) {
					return abort()
				}
				headerEnd := offset + 3 + blockSize
				isXMP := blockSize == len(gifXMPAppIdentifier) &&
					bytes.Equal(data[offset+3:headerEnd], gifXMPAppIdentifier)
				end, ok := skipGIFSubBlocks(data, headerEnd)
				if isXMP {
					if !ok {
						markModified(offset)
						return finish()
					}
					markModified(offset)
					offset = end
					continue
				}
				if !ok {
					return abort()
				}
				if modified {
					appendRange(offset, end)
				}
				offset = end

			default:
				end, ok := skipGIFSubBlocks(data, offset+2)
				if !ok {
					return abort()
				}
				if modified {
					appendRange(offset, end)
				}
				offset = end
			}

		default:
			return abort()
		}
	}

	return finish()
}

type isoBMFFBox struct {
	start      int
	headerSize int
	end        int
	boxType    [4]byte
}

type isoBMFFKind uint8

const (
	isoBMFFKindUnknown isoBMFFKind = iota
	isoBMFFKindVideo
	isoBMFFKindHEIF
)

func parseISOBMFFBox(data []byte, offset, limit int) (isoBMFFBox, bool) {
	if offset < 0 || limit > len(data) || limit-offset < 8 {
		return isoBMFFBox{}, false
	}
	size32 := binary.BigEndian.Uint32(data[offset : offset+4])
	var boxType [4]byte
	copy(boxType[:], data[offset+4:offset+8])
	remaining := uint64(limit - offset)

	switch size32 {
	case 0:
		return isoBMFFBox{
			start:      offset,
			headerSize: 8,
			end:        limit,
			boxType:    boxType,
		}, true
	case 1:
		if remaining < 16 {
			return isoBMFFBox{}, false
		}
		size64 := binary.BigEndian.Uint64(data[offset+8 : offset+16])
		if size64 < 16 || size64 > remaining {
			return isoBMFFBox{}, false
		}
		return isoBMFFBox{
			start:      offset,
			headerSize: 16,
			end:        offset + int(size64),
			boxType:    boxType,
		}, true
	default:
		if size32 < 8 || uint64(size32) > remaining {
			return isoBMFFBox{}, false
		}
		return isoBMFFBox{
			start:      offset,
			headerSize: 8,
			end:        offset + int(size32),
			boxType:    boxType,
		}, true
	}
}

func isHEIFBrand(brand []byte) bool {
	if len(brand) != 4 {
		return false
	}
	switch string(brand) {
	case "heic", "heix", "hevc", "hevx", "mif1", "msf1", "heif":
		return true
	default:
		return false
	}
}

func isISOBMFFVideoBrand(brand []byte) bool {
	if len(brand) != 4 {
		return false
	}
	if brand[0] == '3' && brand[1] == 'g' && (brand[2] == 'p' || brand[2] == '2') {
		return true
	}
	switch string(brand) {
	case "isom", "iso2", "iso3", "iso4", "iso5", "iso6",
		"mp41", "mp42", "mp71", "qt  ",
		"M4V ", "M4VH", "M4VP", "M4A ", "M4B ",
		"avc1", "dash", "f4v ", "MSNV", "kddi":
		return true
	default:
		return false
	}
}

func classifyISOBMFFFtyp(data []byte, ftypBox isoBMFFBox) isoBMFFKind {
	payload := data[ftypBox.start+ftypBox.headerSize : ftypBox.end]
	if len(payload) < 8 {
		return isoBMFFKindUnknown
	}
	majorBrand := payload[0:4]
	if isHEIFBrand(majorBrand) {
		return isoBMFFKindHEIF
	}
	isVideo := isISOBMFFVideoBrand(majorBrand)
	for off := 8; off+4 <= len(payload); off += 4 {
		brand := payload[off : off+4]
		if isHEIFBrand(brand) {
			return isoBMFFKindHEIF
		}
		if isISOBMFFVideoBrand(brand) {
			isVideo = true
		}
	}
	if isVideo {
		return isoBMFFKindVideo
	}
	return isoBMFFKindUnknown
}

func stripISOBMFFMetadata(data []byte) ([]byte, bool) {
	return stripISOBMFFMetadataMode(data, false)
}

func stripISOBMFFMetadataMode(data []byte, inPlace bool) ([]byte, bool) {
	ftypBox, ok := parseISOBMFFBox(data, 0, len(data))
	if !ok || ftypBox.boxType != isoBMFFFtypBoxType {
		return data, false
	}
	switch classifyISOBMFFFtyp(data, ftypBox) {
	case isoBMFFKindVideo:
		return stripISOBMFFVideoMetadata(data, ftypBox.end, inPlace)
	case isoBMFFKindHEIF:
		return stripHEIFMetadata(data, ftypBox.end, inPlace)
	default:
		return data, false
	}
}

func isISOBMFFXMPUUIDBox(data []byte, box isoBMFFBox) bool {
	if box.boxType != isoBMFFUUIDBoxType {
		return false
	}
	payloadStart := box.start + box.headerSize
	if box.end-payloadStart < len(isoBMFFXMPBoxUUID) {
		return false
	}
	return bytes.Equal(data[payloadStart:payloadStart+len(isoBMFFXMPBoxUUID)], isoBMFFXMPBoxUUID[:])
}

func isISOBMFFVideoMetadataBox(data []byte, box isoBMFFBox) bool {
	if box.boxType == isoBMFFUdtaBoxType ||
		box.boxType == isoBMFFMetaBoxType ||
		box.boxType == isoBMFFXMPBoxType ||
		box.boxType[0] == 0xA9 {
		return true
	}
	return isISOBMFFXMPUUIDBox(data, box)
}

func isISOBMFFVideoContainerBox(boxType [4]byte) bool {
	switch string(boxType[:]) {
	case "moov", "trak", "edts", "mdia", "minf", "stbl", "dinf":
		return true
	default:
		return false
	}
}

func scrubISOBMFFBoxInPlace(out []byte, box isoBMFFBox) {
	copy(out[box.start+4:box.start+8], isoBMFFFreeBoxType[:])
	clear(out[box.start+box.headerSize : box.end])
}

func stripISOBMFFVideoMetadata(data []byte, startOffset int, inPlace bool) ([]byte, bool) {
	var out []byte
	modified := false
	ensureCopied := func() {
		if modified {
			return
		}
		if inPlace {
			out = data
		} else {
			out = make([]byte, len(data))
			copy(out, data)
		}
		modified = true
	}

	var walk func(start, end, depth int)
	walk = func(start, end, depth int) {
		offset := start
		for offset < end {
			box, ok := parseISOBMFFBox(data, offset, end)
			if !ok || box.end <= offset {
				return
			}
			if isISOBMFFVideoMetadataBox(data, box) {
				ensureCopied()
				scrubISOBMFFBoxInPlace(out, box)
			} else if depth < maxISOBMFFRecursionDepth && isISOBMFFVideoContainerBox(box.boxType) {
				walk(box.start+box.headerSize, box.end, depth+1)
			}
			offset = box.end
		}
	}

	walk(startOffset, len(data), 0)
	if !modified {
		return data, false
	}
	return out, true
}

type mediaByteRange struct {
	start int
	end   int
}

type heifTargetRange struct {
	mediaByteRange
	constructionMethod uint8
}

func readBigEndianUintN(data []byte, offset, size int) (uint64, bool) {
	switch size {
	case 0:
		return 0, true
	case 4:
		if offset < 0 || len(data)-offset < 4 {
			return 0, false
		}
		return uint64(binary.BigEndian.Uint32(data[offset : offset+4])), true
	case 8:
		if offset < 0 || len(data)-offset < 8 {
			return 0, false
		}
		return binary.BigEndian.Uint64(data[offset : offset+8]), true
	default:
		return 0, false
	}
}

func isValidILOCFieldSize(size int) bool {
	return size == 0 || size == 4 || size == 8
}

func parseHEIFPrimaryItemID(data []byte, pitmBox isoBMFFBox) (uint32, bool) {
	payload := data[pitmBox.start+pitmBox.headerSize : pitmBox.end]
	if len(payload) < 6 {
		return 0, false
	}
	if payload[0] == 0 {
		return uint32(binary.BigEndian.Uint16(payload[4:6])), true
	}
	if len(payload) < 8 {
		return 0, false
	}
	return binary.BigEndian.Uint32(payload[4:8]), true
}

func parseHEIFNullTerminatedMIMEContentType(rest []byte) (string, bool) {
	nameEnd := bytes.IndexByte(rest, 0)
	if nameEnd < 0 || nameEnd+1 >= len(rest) {
		return "", false
	}
	afterName := rest[nameEnd+1:]
	ctEnd := bytes.IndexByte(afterName, 0)
	if ctEnd < 0 {
		ctEnd = len(afterName)
	}
	if ctEnd == 0 {
		return "", false
	}
	return string(afterName[:ctEnd]), true
}

func parseHEIFMetadataItemIDs(data []byte, iinfBox isoBMFFBox) (map[uint32]struct{}, bool) {
	payloadStart := iinfBox.start + iinfBox.headerSize
	payload := data[payloadStart:iinfBox.end]
	if len(payload) < 6 {
		return nil, false
	}
	version := payload[0]
	var entryCount uint32
	var pos int
	if version == 0 {
		entryCount = uint32(binary.BigEndian.Uint16(payload[4:6]))
		pos = payloadStart + 6
	} else {
		if len(payload) < 8 {
			return nil, false
		}
		entryCount = binary.BigEndian.Uint32(payload[4:8])
		pos = payloadStart + 8
	}

	var metadataIDs map[uint32]struct{}
	markMetadata := func(itemID uint32) {
		if metadataIDs == nil {
			metadataIDs = make(map[uint32]struct{}, 4)
		}
		metadataIDs[itemID] = struct{}{}
	}

	for i := uint32(0); i < entryCount && pos < iinfBox.end; i++ {
		entryBox, ok := parseISOBMFFBox(data, pos, iinfBox.end)
		if !ok || entryBox.end <= pos {
			return nil, false
		}
		pos = entryBox.end
		if entryBox.boxType != isoBMFFInfeBoxType {
			continue
		}
		entryPayload := data[entryBox.start+entryBox.headerSize : entryBox.end]
		if len(entryPayload) < 4 {
			return nil, false
		}
		entryVersion := entryPayload[0]
		switch entryVersion {
		case 2:
			if len(entryPayload) < 12 {
				return nil, false
			}
			itemID := uint32(binary.BigEndian.Uint16(entryPayload[4:6]))
			itemType := entryPayload[8:12]
			if string(itemType) == "Exif" {
				markMetadata(itemID)
			} else if string(itemType) == "mime" {
				if ct, ok := parseHEIFNullTerminatedMIMEContentType(entryPayload[12:]); ok &&
					(containsASCIIFold(ct, "rdf+xml") || containsASCIIFold(ct, "xmp")) {
					markMetadata(itemID)
				}
			}
		case 3:
			if len(entryPayload) < 14 {
				return nil, false
			}
			itemID := binary.BigEndian.Uint32(entryPayload[4:8])
			itemType := entryPayload[10:14]
			if string(itemType) == "Exif" {
				markMetadata(itemID)
			} else if string(itemType) == "mime" {
				if ct, ok := parseHEIFNullTerminatedMIMEContentType(entryPayload[14:]); ok &&
					(containsASCIIFold(ct, "rdf+xml") || containsASCIIFold(ct, "xmp")) {
					markMetadata(itemID)
				}
			}
		case 0, 1:
			if len(entryPayload) < 8 {
				return nil, false
			}
			itemID := uint32(binary.BigEndian.Uint16(entryPayload[4:6]))
			if ct, ok := parseHEIFNullTerminatedMIMEContentType(entryPayload[8:]); ok &&
				(containsASCIIFold(ct, "rdf+xml") || containsASCIIFold(ct, "xmp") || containsASCIIFold(ct, "exif")) {
				markMetadata(itemID)
			}
		}
	}
	return metadataIDs, true
}

func parseHEIFItemLocations(
	data []byte,
	ilocBox isoBMFFBox,
	metadataIDs map[uint32]struct{},
	hasIDAT bool,
	idatRange mediaByteRange,
) ([]heifTargetRange, []mediaByteRange, bool) {
	payload := data[ilocBox.start+ilocBox.headerSize : ilocBox.end]
	if len(payload) < 8 {
		return nil, nil, false
	}
	version := payload[0]
	if version > 2 {
		return nil, nil, false
	}
	offsetSize := int((payload[4] >> 4) & 0x0F)
	lengthSize := int(payload[4] & 0x0F)
	baseOffsetSize := int((payload[5] >> 4) & 0x0F)
	indexSize := 0
	if version == 1 || version == 2 {
		indexSize = int(payload[5] & 0x0F)
	}
	if !isValidILOCFieldSize(offsetSize) ||
		!isValidILOCFieldSize(lengthSize) ||
		!isValidILOCFieldSize(baseOffsetSize) ||
		!isValidILOCFieldSize(indexSize) {
		return nil, nil, false
	}

	pos := 6
	var itemCount uint32
	if version < 2 {
		itemCount = uint32(binary.BigEndian.Uint16(payload[pos : pos+2]))
		pos += 2
	} else {
		if len(payload)-pos < 4 {
			return nil, nil, false
		}
		itemCount = binary.BigEndian.Uint32(payload[pos : pos+4])
		pos += 4
	}

	minItemHeaderBytes := 2 + 2 + baseOffsetSize + 2
	if version == 1 {
		minItemHeaderBytes += 2
	} else if version == 2 {
		minItemHeaderBytes = 4 + 2 + 2 + baseOffsetSize + 2
	}
	if uint64(itemCount) > uint64(len(payload)-pos)/uint64(minItemHeaderBytes) {
		return nil, nil, false
	}

	extentEntrySize := indexSize + offsetSize + lengthSize
	dataLen := uint64(len(data))
	idatLen := uint64(idatRange.end - idatRange.start)

	var targets []heifTargetRange
	var protected []mediaByteRange

	for i := uint32(0); i < itemCount; i++ {
		var itemID uint32
		if version < 2 {
			if len(payload)-pos < 2 {
				return nil, nil, false
			}
			itemID = uint32(binary.BigEndian.Uint16(payload[pos : pos+2]))
			pos += 2
		} else {
			if len(payload)-pos < 4 {
				return nil, nil, false
			}
			itemID = binary.BigEndian.Uint32(payload[pos : pos+4])
			pos += 4
		}

		constructionMethod := uint8(0)
		if version == 1 || version == 2 {
			if len(payload)-pos < 2 {
				return nil, nil, false
			}
			constructionMethod = payload[pos+1] & 0x0F
			pos += 2
		}

		if len(payload)-pos < 2 {
			return nil, nil, false
		}
		dataRefIdx := binary.BigEndian.Uint16(payload[pos : pos+2])
		pos += 2

		baseOffset, ok := readBigEndianUintN(payload, pos, baseOffsetSize)
		if !ok {
			return nil, nil, false
		}
		pos += baseOffsetSize

		if len(payload)-pos < 2 {
			return nil, nil, false
		}
		extentCount := int(binary.BigEndian.Uint16(payload[pos : pos+2]))
		pos += 2

		if extentCount > 0 {
			if extentEntrySize == 0 || uint64(extentCount) > uint64(len(payload)-pos)/uint64(extentEntrySize) {
				return nil, nil, false
			}
		}

		_, isMetadataItem := metadataIDs[itemID]
		for e := 0; e < extentCount; e++ {
			if (version == 1 || version == 2) && indexSize > 0 {
				pos += indexSize
			}
			extentOffset, ok := readBigEndianUintN(payload, pos, offsetSize)
			if !ok {
				return nil, nil, false
			}
			pos += offsetSize

			extentLength, ok := readBigEndianUintN(payload, pos, lengthSize)
			if !ok {
				return nil, nil, false
			}
			pos += lengthSize

			if dataRefIdx != 0 || extentLength == 0 {
				continue
			}

			switch constructionMethod {
			case 0:
				if baseOffset > dataLen || extentOffset > dataLen-baseOffset {
					return nil, nil, false
				}
				absStart := baseOffset + extentOffset
				if extentLength > dataLen-absStart {
					return nil, nil, false
				}
				rng := mediaByteRange{start: int(absStart), end: int(absStart + extentLength)}
				if isMetadataItem {
					targets = append(targets, heifTargetRange{mediaByteRange: rng, constructionMethod: 0})
				} else {
					protected = append(protected, rng)
				}
			case 1:
				if !hasIDAT {
					return nil, nil, false
				}
				if baseOffset > idatLen || extentOffset > idatLen-baseOffset {
					return nil, nil, false
				}
				relStart := baseOffset + extentOffset
				if extentLength > idatLen-relStart {
					return nil, nil, false
				}
				absStart := uint64(idatRange.start) + relStart
				rng := mediaByteRange{start: int(absStart), end: int(absStart + extentLength)}
				if isMetadataItem {
					targets = append(targets, heifTargetRange{mediaByteRange: rng, constructionMethod: 1})
				} else {
					protected = append(protected, rng)
				}
			}
		}
	}

	return targets, protected, true
}

func mergeSortedMediaRanges(ranges []mediaByteRange) []mediaByteRange {
	if len(ranges) <= 1 {
		return ranges
	}
	slices.SortFunc(ranges, func(a, b mediaByteRange) int {
		if a.start != b.start {
			if a.start < b.start {
				return -1
			}
			return 1
		}
		if a.end < b.end {
			return -1
		}
		if a.end > b.end {
			return 1
		}
		return 0
	})
	merged := ranges[:1]
	for _, r := range ranges[1:] {
		last := &merged[len(merged)-1]
		if r.start <= last.end {
			if r.end > last.end {
				last.end = r.end
			}
		} else {
			merged = append(merged, r)
		}
	}
	return merged
}

func isRangeContainedInAny(target mediaByteRange, containers []mediaByteRange) bool {
	for _, c := range containers {
		if target.start >= c.start && target.end <= c.end {
			return true
		}
	}
	return false
}

func overlapsAnySortedRange(target mediaByteRange, sorted []mediaByteRange) bool {
	idx, _ := slices.BinarySearchFunc(sorted, target.start, func(r mediaByteRange, start int) int {
		if r.end <= start {
			return -1
		}
		if r.start >= start {
			return 1
		}
		return 0
	})
	if idx < len(sorted) && sorted[idx].start < target.end && sorted[idx].end > target.start {
		return true
	}
	return false
}

func hasNonZeroByte(slice []byte) bool {
	for _, b := range slice {
		if b != 0 {
			return true
		}
	}
	return false
}

func stripHEIFMetadata(data []byte, startOffset int, inPlace bool) ([]byte, bool) {
	var metaBox isoBMFFBox
	hasMeta := false
	var mdatRanges []mediaByteRange
	var xmpUUIDBoxes []isoBMFFBox

	offset := startOffset
	for offset < len(data) {
		box, ok := parseISOBMFFBox(data, offset, len(data))
		if !ok || box.end <= offset {
			break
		}
		switch box.boxType {
		case isoBMFFMetaBoxType:
			if !hasMeta {
				metaBox = box
				hasMeta = true
			}
		case isoBMFFMdatBoxType:
			payloadStart := box.start + box.headerSize
			if payloadStart < box.end {
				mdatRanges = append(mdatRanges, mediaByteRange{start: payloadStart, end: box.end})
			}
		case isoBMFFUUIDBoxType:
			if isISOBMFFXMPUUIDBox(data, box) {
				xmpUUIDBoxes = append(xmpUUIDBoxes, box)
			}
		}
		offset = box.end
	}

	if !hasMeta && len(xmpUUIDBoxes) == 0 {
		return data, false
	}

	var out []byte
	modified := false
	ensureCopied := func() {
		if modified {
			return
		}
		if inPlace {
			out = data
		} else {
			out = make([]byte, len(data))
			copy(out, data)
		}
		modified = true
	}

	if hasMeta {
		metaPayloadStart := metaBox.start + metaBox.headerSize
		if metaBox.end-metaPayloadStart >= 4 {
			var iinfBox, ilocBox, pitmBox isoBMFFBox
			var hasIINF, hasILOC, hasPITM, hasIDAT bool
			var idatRange mediaByteRange

			childPos := metaPayloadStart + 4
			for childPos < metaBox.end {
				child, ok := parseISOBMFFBox(data, childPos, metaBox.end)
				if !ok || child.end <= childPos {
					break
				}
				switch child.boxType {
				case isoBMFFIinfBoxType:
					if !hasIINF {
						iinfBox = child
						hasIINF = true
					}
				case isoBMFFIlocBoxType:
					if !hasILOC {
						ilocBox = child
						hasILOC = true
					}
				case isoBMFFPitmBoxType:
					if !hasPITM {
						pitmBox = child
						hasPITM = true
					}
				case isoBMFFIdatBoxType:
					if !hasIDAT {
						idatRange = mediaByteRange{start: child.start + child.headerSize, end: child.end}
						hasIDAT = true
					}
				}
				childPos = child.end
			}

			if hasIINF && hasILOC {
				if metadataIDs, ok := parseHEIFMetadataItemIDs(data, iinfBox); ok && len(metadataIDs) > 0 {
					if hasPITM {
						if primaryID, ok := parseHEIFPrimaryItemID(data, pitmBox); ok {
							delete(metadataIDs, primaryID)
						}
					}
					if len(metadataIDs) > 0 {
						if targets, protected, ok := parseHEIFItemLocations(data, ilocBox, metadataIDs, hasIDAT, idatRange); ok && len(targets) > 0 {
							sortedProtected := mergeSortedMediaRanges(protected)
							for _, target := range targets {
								if target.constructionMethod == 0 && !isRangeContainedInAny(target.mediaByteRange, mdatRanges) {
									continue
								}
								if overlapsAnySortedRange(target.mediaByteRange, sortedProtected) {
									continue
								}
								if hasNonZeroByte(data[target.start:target.end]) {
									ensureCopied()
									clear(out[target.start:target.end])
								}
							}
						}
					}
				}
			}
		}
	}

	for _, uuidBox := range xmpUUIDBoxes {
		ensureCopied()
		scrubISOBMFFBoxInPlace(out, uuidBox)
	}

	if !modified {
		return data, false
	}
	return out, true
}
