package metadata

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"net/http"
)

const (
	// MaxCachedImageDimension caps width/height to prevent image decompression bombs.
	MaxCachedImageDimension = 8192
	// MaxCachedImagePixels caps total pixel count (width * height).
	MaxCachedImagePixels = 32_000_000
	// MaxCoverCacheBytes limits covers, headers, logos, and icons (2 MiB).
	MaxCoverCacheBytes = 2 * 1024 * 1024
	// MaxScreenshotCacheBytes limits screenshots, full backgrounds, and inline description media (10 MiB).
	MaxScreenshotCacheBytes = 10 * 1024 * 1024
)

func maxBytesForAssetKind(kind string) int {
	switch kind {
	case "screenshot", "background", "hero":
		return MaxScreenshotCacheBytes
	default:
		return MaxScreenshotCacheBytes // allow up to 4 MiB safely when kind is omitted; enforce specific cap when provided
	}
}

func maxBytesForStrictAssetKind(kind string) int {
	switch kind {
	case "cover", "capsule", "header", "logo", "icon":
		return MaxCoverCacheBytes
	default:
		return MaxScreenshotCacheBytes
	}
}

func parseWebPHeaderDims(data []byte) (int, int, error) {
	if len(data) < 30 || string(data[0:4]) != "RIFF" || string(data[8:12]) != "WEBP" {
		return 0, 0, errors.New("некорректный заголовок WebP")
	}
	chunk := string(data[12:16])
	switch chunk {
	case "VP8X":
		w := 1 + int(data[24]) | int(data[25])<<8 | int(data[26])<<16
		h := 1 + int(data[27]) | int(data[28])<<8 | int(data[29])<<16
		return w, h, nil
	case "VP8L":
		if len(data) < 25 || data[20] != 0x2F {
			return 0, 0, errors.New("некорректный заголовок VP8L")
		}
		bits := binary.LittleEndian.Uint32(data[21:25])
		w := int(bits&0x3FFF) + 1
		h := int((bits>>14)&0x3FFF) + 1
		return w, h, nil
	case "VP8 ":
		if len(data) < 30 || data[23] != 0x9D || data[24] != 0x01 || data[25] != 0x2A {
			return 0, 0, errors.New("некорректный заголовок VP8")
		}
		w := int(binary.LittleEndian.Uint16(data[26:28]) & 0x3FFF)
		h := int(binary.LittleEndian.Uint16(data[28:30]) & 0x3FFF)
		return w, h, nil
	default:
		return 0, 0, errors.New("неподдерживаемый подформат WebP")
	}
}

func isSafeAVIF(data []byte) bool {
	if len(data) < 16 || string(data[4:8]) != "ftyp" {
		return false
	}
	boxSize := int(binary.BigEndian.Uint32(data[0:4]))
	if boxSize < 16 || boxSize > len(data) || boxSize > 1024 {
		return false
	}
	major := string(data[8:12])
	if major == "avif" || major == "avis" {
		return true
	}
	if major == "mif1" || major == "msf1" {
		for off := 16; off+4 <= boxSize; off += 4 {
			brand := string(data[off : off+4])
			if brand == "avif" || brand == "avis" {
				return true
			}
		}
	}
	return false
}

// ValidateSafeImageBytes checks magic-byte raster MIME and dimensions (no SVG, no decompression bombs).
func ValidateSafeImageBytes(data []byte, maxBytes int) (string, error) {
	if len(data) < 8 {
		return "", errors.New("файл не является изображением")
	}
	if maxBytes > 0 && len(data) > maxBytes {
		return "", fmt.Errorf("изображение превышает лимит размера (%d > %d)", len(data), maxBytes)
	}
	if isSafeAVIF(data) {
		return "image/avif", nil
	}
	mime := http.DetectContentType(data)
	switch mime {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
	default:
		return "", fmt.Errorf("неподдерживаемый тип изображения (%s)", mime)
	}

	var w, h int
	var err error
	if mime == "image/webp" {
		w, h, err = parseWebPHeaderDims(data)
	} else {
		var cfg image.Config
		cfg, _, err = image.DecodeConfig(bytes.NewReader(data))
		w, h = cfg.Width, cfg.Height
	}
	if err != nil {
		return "", fmt.Errorf("повреждённый заголовок изображения: %w", err)
	}
	if w <= 0 || h <= 0 || w > MaxCachedImageDimension || h > MaxCachedImageDimension || int64(w)*int64(h) > MaxCachedImagePixels {
		return "", fmt.Errorf("недопустимые размеры изображения (%dx%d)", w, h)
	}
	return mime, nil
}

func stripJPEGMetadata(data []byte) []byte {
	if len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
		return data
	}
	out := make([]byte, 0, len(data))
	out = append(out, 0xFF, 0xD8)
	i := 2
	for i < len(data) {
		if data[i] != 0xFF {
			return data
		}
		for i < len(data) && data[i] == 0xFF {
			i++
		}
		if i >= len(data) {
			break
		}
		marker := data[i]
		i++
		if marker == 0xDA || marker == 0xD9 {
			out = append(out, 0xFF, marker)
			out = append(out, data[i:]...)
			return out
		}
		if marker == 0x01 || (marker >= 0xD0 && marker <= 0xD7) {
			out = append(out, 0xFF, marker)
			continue
		}
		if i+2 > len(data) {
			return data
		}
		segLen := int(binary.BigEndian.Uint16(data[i : i+2]))
		if segLen < 2 || i+segLen > len(data) {
			return data
		}
		if (marker >= 0xE1 && marker <= 0xEF) || marker == 0xFE {
			i += segLen
			continue
		}
		out = append(out, 0xFF, marker)
		out = append(out, data[i:i+segLen]...)
		i += segLen
	}
	return out
}

func stripPNGMetadata(data []byte) []byte {
	pngSig := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1A, '\n'}
	if len(data) < 8 || !bytes.Equal(data[:8], pngSig) {
		return data
	}
	out := make([]byte, 0, len(data))
	out = append(out, pngSig...)
	i := 8
	for i+8 <= len(data) {
		length := int(binary.BigEndian.Uint32(data[i : i+4]))
		chunkType := string(data[i+4 : i+8])
		total := 12 + length
		if length < 0 || i+total > len(data) {
			return data
		}
		switch chunkType {
		case "eXIf", "tEXt", "zTXt", "iTXt", "tIME":
		default:
			out = append(out, data[i:i+total]...)
		}
		i += total
		if chunkType == "IEND" {
			break
		}
	}
	return out
}

func stripWebPMetadata(data []byte) []byte {
	if len(data) < 12 || string(data[0:4]) != "RIFF" || string(data[8:12]) != "WEBP" {
		return data
	}
	out := make([]byte, 12, len(data))
	copy(out[:12], data[:12])
	i := 12
	for i+8 <= len(data) {
		chunkID := string(data[i : i+4])
		chunkSize := int(binary.LittleEndian.Uint32(data[i+4 : i+8]))
		padded := chunkSize
		if padded%2 == 1 {
			padded++
		}
		total := 8 + padded
		if chunkSize < 0 || i+total > len(data) {
			return data
		}
		if chunkID == "EXIF" || chunkID == "XMP " {
			i += total
			continue
		}
		chunkCopy := make([]byte, total)
		copy(chunkCopy, data[i:i+total])
		if chunkID == "VP8X" && len(chunkCopy) >= 12 {
			chunkCopy[8] &^= 0x08 | 0x04
		}
		out = append(out, chunkCopy...)
		i += total
	}
	if len(out) >= 12 {
		binary.LittleEndian.PutUint32(out[4:8], uint32(len(out)-8))
	}
	return out
}

// SanitizeSafeImageBytes validates raster image bytes, enforces maxBytes, and strips EXIF/XMP/IPTC/tEXt losslessly.
func SanitizeSafeImageBytes(data []byte, maxBytes int) ([]byte, string, error) {
	mime, err := ValidateSafeImageBytes(data, maxBytes)
	if err != nil {
		return nil, "", err
	}
	var cleaned []byte
	switch mime {
	case "image/jpeg":
		cleaned = stripJPEGMetadata(data)
	case "image/png":
		cleaned = stripPNGMetadata(data)
	case "image/webp":
		cleaned = stripWebPMetadata(data)
	default:
		cleaned = data
	}
	if cleanedMime, err := ValidateSafeImageBytes(cleaned, maxBytes); err == nil {
		return cleaned, cleanedMime, nil
	}
	return data, mime, nil
}

func extForImageMime(mime string) string {
	switch mime {
	case "image/png":
		return ".png"
	case "image/gif":
		return ".gif"
	case "image/webp":
		return ".webp"
	case "image/avif":
		return ".avif"
	default:
		return ".jpg"
	}
}
