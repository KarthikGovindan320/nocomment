package stripper

import (
	"bytes"
	"sort"
)

func ApplyRemovals(src []byte, spans []RemovalSpan, lang string, opts Options) Result {
	if len(spans) == 0 {
		out := src
		invis := 0
		if opts.SanitizeUnicode {
			out, invis = SanitizeUnicode(src)
		}
		bytesRemoved := len(src) - len(out)
		if bytesRemoved < 0 {
			bytesRemoved = 0
		}
		return Result{
			Output:                out,
			InvisibleCharsRemoved: invis,
			BytesRemoved:          bytesRemoved,
			Changed:               invis > 0,
			Language:              lang,
		}
	}

	sort.Slice(spans, func(i, j int) bool {
		if spans[i].Start != spans[j].Start {
			return spans[i].Start < spans[j].Start
		}
		return spans[i].End < spans[j].End
	})

	merged := make([]RemovalSpan, 0, len(spans))
	for _, sp := range spans {
		if sp.Start < 0 {
			sp.Start = 0
		}
		if sp.End > len(src) {
			sp.End = len(src)
		}
		if sp.Start >= sp.End {
			continue
		}
		if len(merged) > 0 && sp.Start < merged[len(merged)-1].End {
			if sp.End > merged[len(merged)-1].End {
				merged[len(merged)-1].End = sp.End
			}
			continue
		}
		merged = append(merged, sp)
	}

	if len(merged) == 0 {
		out := src
		invis := 0
		if opts.SanitizeUnicode {
			out, invis = SanitizeUnicode(src)
		}
		bytesRemoved := len(src) - len(out)
		if bytesRemoved < 0 {
			bytesRemoved = 0
		}
		return Result{
			Output:                out,
			InvisibleCharsRemoved: invis,
			BytesRemoved:          bytesRemoved,
			Changed:               invis > 0,
			Language:              lang,
		}
	}

	commentsRemoved := 0
	docstringsRemoved := 0
	for _, sp := range merged {
		switch sp.Kind {
		case SpanDocstring, SpanDocstringNeedPass:
			docstringsRemoved++
		default:
			commentsRemoved++
		}
	}

	var out []byte
	if opts.PreserveLines {
		out = applyPreserveLines(src, merged)
	} else {
		out = applyClean(src, merged)
	}

	invis := 0
	if opts.SanitizeUnicode {
		out, invis = SanitizeUnicode(out)
	}

	bytesRemoved := len(src) - len(out)
	if bytesRemoved < 0 {
		bytesRemoved = 0
	}

	return Result{
		Output:                out,
		CommentsRemoved:       commentsRemoved,
		DocstringsRemoved:     docstringsRemoved,
		InvisibleCharsRemoved: invis,
		BytesRemoved:          bytesRemoved,
		Changed:               !bytes.Equal(src, out),
		Language:              lang,
	}
}

func applyPreserveLines(src []byte, spans []RemovalSpan) []byte {
	var buf bytes.Buffer
	buf.Grow(len(src))
	pos := 0
	for _, sp := range spans {
		buf.Write(src[pos:sp.Start])
		if sp.Kind == SpanDocstringNeedPass {
			if sp.Start > 0 && src[sp.Start-1] == ':' {
				buf.WriteByte(' ')
			}
			buf.WriteString("pass")
			for i := sp.Start; i < sp.End; i++ {
				if src[i] == '\n' {
					buf.WriteByte('\n')
				}
			}
		} else {
			lineStart := sp.Start
			for i := sp.Start; i < sp.End; i++ {
				if src[i] == '\n' {
					if sp.Start > 0 && lineStart == sp.Start && src[sp.Start-1] != '\n' {
						// Trim trailing spaces if this span started on a code line; newline still preserved.
					}
					buf.WriteByte('\n')
					lineStart = i + 1
				}
			}
			// If single-line inline block comment between tokens, prevent token gluing.
			if lineStart == sp.Start && needsSpaceBetween(src, sp.Start, sp.End) {
				buf.WriteByte(' ')
			}
		}
		pos = sp.End
	}
	buf.Write(src[pos:])
	return buf.Bytes()
}

func applyClean(src []byte, spans []RemovalSpan) []byte {
	n := len(src)
	var out bytes.Buffer
	out.Grow(n)

	spanIdx := 0
	lineStart := 0
	consecutiveBlankLines := 0
	prevLineWasDropped := false

	for lineStart < n {
		lineEnd := lineStart
		for lineEnd < n && src[lineEnd] != '\n' {
			lineEnd++
		}
		hasNL := lineEnd < n && src[lineEnd] == '\n'
		contentEnd := lineEnd
		hasCR := contentEnd > lineStart && src[contentEnd-1] == '\r'
		if hasCR {
			contentEnd--
		}
		nextLineStart := lineEnd
		if hasNL {
			nextLineStart = lineEnd + 1
		}

		// Advance spanIdx to first span that overlaps [lineStart, nextLineStart).
		for spanIdx < len(spans) && spans[spanIdx].End <= lineStart {
			spanIdx++
		}

		// Fast path: no spans touch this line.
		if spanIdx >= len(spans) || spans[spanIdx].Start >= nextLineStart {
			isBlank := isOnlyHorizontalWS(src[lineStart:contentEnd])
			if isBlank {
				if prevLineWasDropped && consecutiveBlankLines >= 1 {
					// Avoid double blank lines created by deleting a comment block.
					lineStart = nextLineStart
					continue
				}
				consecutiveBlankLines++
			} else {
				consecutiveBlankLines = 0
				prevLineWasDropped = false
			}
			out.Write(src[lineStart:nextLineStart])
			lineStart = nextLineStart
			continue
		}

		// At least one span overlaps this line. Build the stripped line.
		var lineBuf bytes.Buffer
		pos := lineStart
		hadRemoval := false
		hadPass := false

		for j := spanIdx; j < len(spans) && spans[j].Start < nextLineStart; j++ {
			sp := spans[j]
			segStart := sp.Start
			if segStart < lineStart {
				segStart = lineStart
			}
			segEnd := sp.End
			if segEnd > contentEnd {
				segEnd = contentEnd
			}
			if pos < segStart {
				lineBuf.Write(src[pos:segStart])
			}
			hadRemoval = true

			if sp.Kind == SpanDocstringNeedPass && sp.Start >= lineStart && sp.Start <= contentEnd {
				if lineBuf.Len() > 0 && lineBuf.Bytes()[lineBuf.Len()-1] == ':' {
					lineBuf.WriteByte(' ')
				}
				lineBuf.WriteString("pass")
				hadPass = true
			} else if sp.Start >= lineStart && sp.End <= contentEnd {
				// Inline span wholly within this line: avoid gluing adjacent tokens.
				if needsSpaceBetween(src, sp.Start, sp.End) {
					lineBuf.WriteByte(' ')
				}
			}

			pos = segEnd
			if sp.End > contentEnd {
				break
			}
		}
		if pos < contentEnd {
			lineBuf.Write(src[pos:contentEnd])
		}

		lineBytes := lineBuf.Bytes()
		if hadRemoval && !hadPass && isOnlyHorizontalWS(lineBytes) {
			// Entire line consisted only of comments/docstrings + whitespace -> drop line.
			prevLineWasDropped = true
			lineStart = nextLineStart
			continue
		}

		// Trim trailing horizontal whitespace left behind by a trailing comment.
		if hadRemoval {
			lineBytes = trimRightHorizontalWS(lineBytes)
		}

		if len(lineBytes) == 0 {
			consecutiveBlankLines++
		} else {
			consecutiveBlankLines = 0
			prevLineWasDropped = false
		}

		out.Write(lineBytes)
		if hasCR {
			out.WriteByte('\r')
		}
		if hasNL {
			out.WriteByte('\n')
		}
		lineStart = nextLineStart
	}

	res := out.Bytes()
	// Strip leading blank lines introduced at top of file if the file started with a comment/docstring.
	if spans[0].Start == 0 || isOnlyHorizontalWS(src[:spans[0].Start]) {
		res = trimLeadingBlankLines(res)
	}
	return res
}

func isOnlyHorizontalWS(b []byte) bool {
	for _, c := range b {
		if c != ' ' && c != '\t' {
			return false
		}
	}
	return true
}

func trimRightHorizontalWS(b []byte) []byte {
	end := len(b)
	for end > 0 && (b[end-1] == ' ' || b[end-1] == '\t') {
		end--
	}
	return b[:end]
}

func trimLeadingBlankLines(b []byte) []byte {
	i := 0
	for i < len(b) {
		j := i
		for j < len(b) && (b[j] == ' ' || b[j] == '\t') {
			j++
		}
		if j < len(b) && b[j] == '\r' {
			j++
		}
		if j < len(b) && b[j] == '\n' {
			i = j + 1
			continue
		}
		break
	}
	return b[i:]
}

func needsSpaceBetween(src []byte, start, end int) bool {
	if start <= 0 || end >= len(src) {
		return false
	}
	prev := src[start-1]
	next := src[end]
	if isWS(prev) || isWS(next) {
		return false
	}
	if isIdentOrDigit(prev) && isIdentOrDigit(next) {
		return true
	}
	// Prevent accidentally merging two operators (e.g. a+/*c*/+b -> a++b, / /*c*/ * -> /*).
	if isOperatorChar(prev) && isOperatorChar(next) {
		return true
	}
	return false
}

func isWS(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r'
}

func isIdentOrDigit(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '$' || c >= 0x80
}

func isOperatorChar(c byte) bool {
	switch c {
	case '+', '-', '*', '/', '%', '=', '!', '<', '>', '&', '|', '^', '~', ':', '.', '?':
		return true
	}
	return false
}
