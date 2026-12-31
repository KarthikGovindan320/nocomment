package stripper

import (
	"bytes"
	"unicode/utf8"
)

func SanitizeUnicode(src []byte) ([]byte, int) {
	if !hasNonASCII(src) {
		return src, 0
	}

	var out bytes.Buffer
	removed := 0
	i := 0
	n := len(src)

	for i < n {
		if src[i] < 0x80 {
			if removed > 0 {
				out.WriteByte(src[i])
			}
			i++
			continue
		}
		r, size := utf8.DecodeRune(src[i:])
		if isInvisibleStegoRune(r, i) {
			if removed == 0 {
				out.Grow(n)
				out.Write(src[:i])
			}
			removed++
			i += size
			continue
		}
		if removed > 0 {
			out.Write(src[i : i+size])
		}
		i += size
	}

	if removed == 0 {
		return src, 0
	}
	return out.Bytes(), removed
}

func hasNonASCII(b []byte) bool {
	for _, c := range b {
		if c >= 0x80 {
			return true
		}
	}
	return false
}

func isInvisibleStegoRune(r rune, byteOffset int) bool {
	switch {
	case r >= 0xE0000 && r <= 0xE007F:
		return true
	case r >= 0xE0100 && r <= 0xE01EF:
		return true
	case (r >= 0x202A && r <= 0x202E) ||
		(r >= 0x2066 && r <= 0x2069) ||
		r == 0x200E || r == 0x200F || r == 0x061C:
		return true
	case r == 0x200B || r == 0x200C || r == 0x200D ||
		(r >= 0x2060 && r <= 0x2064) ||
		r == 0x00AD || r == 0x180E:
		return true
	case r == 0xFEFF && byteOffset > 0:
		return true
	}
	return false
}
