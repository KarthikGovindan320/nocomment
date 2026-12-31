package stripper

import (
	"bytes"
	"unicode/utf8"
)

// SanitizeUnicode strips invisible steganographic, prompt-injection, and Trojan Source
// Unicode characters from src:
//   - Unicode Tag characters (U+E0000..U+E007F): invisible ASCII smuggling used in AI prompt injection
//   - Variation Selectors Supplement (U+E0100..U+E01EF): invisible byte watermarking
//   - Bidirectional control characters (U+202A..U+202E, U+2066..U+2069, U+200E, U+200F, U+061C): Trojan Source
//   - Zero-width and invisible formatters (U+200B, U+200C, U+200D, U+2060..U+2064, U+00AD, U+180E, mid-file U+FEFF)
//
// A UTF-8 BOM (U+FEFF) at byte offset 0 is preserved only if it's at the very start? No — stripping BOM
// or keeping it: keeping BOM at offset 0 avoids breaking tools that expect UTF-8 BOM, while removing any
// mid-file U+FEFF (zero-width no-break space).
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
	// Unicode Tags block (invisible ASCII mirror — primary LLM prompt-injection stego channel)
	case r >= 0xE0000 && r <= 0xE007F:
		return true
	// Variation Selectors Supplement (byte-smuggling / watermarking)
	case r >= 0xE0100 && r <= 0xE01EF:
		return true
	// Trojan Source bidirectional overrides, isolates, and marks
	case (r >= 0x202A && r <= 0x202E) ||
		(r >= 0x2066 && r <= 0x2069) ||
		r == 0x200E || r == 0x200F || r == 0x061C:
		return true
	// Zero-width spaces, joiners, word joiner, invisible math operators, soft hyphen, Mongolian vowel sep
	case r == 0x200B || r == 0x200C || r == 0x200D ||
		(r >= 0x2060 && r <= 0x2064) ||
		r == 0x00AD || r == 0x180E:
		return true
	// Mid-file U+FEFF (Zero-Width No-Break Space)
	case r == 0xFEFF && byteOffset > 0:
		return true
	}
	return false
}
