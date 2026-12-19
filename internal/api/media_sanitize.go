package api

import (
	"bytes"
	"encoding/binary"
)

const (
	webpVP8XFlagEXIF byte = 0x08
	webpVP8XFlagXMP  byte = 0x04
)

var (
	pngFileSignature     = []byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A}
	jpegICCProfilePrefix = []byte("ICC_PROFILE\x00")
	riffContainerFourCC  = []byte("RIFF")
	webpContainerFourCC  = []byte("WEBP")
	webpEXIFChunkFourCC  = []byte("EXIF")
	webpXMPChunkFourCC   = []byte("XMP ")
	webpVP8XChunkFourCC  = []byte("VP8X")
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
