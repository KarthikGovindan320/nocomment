package stripper

import (
	"bytes"
	"unicode/utf8"
)

type cStyleConfig struct {
	lineSlash            bool
	blockSlashStar       bool
	nestedBlock          bool
	lineHash             bool
	phpAttributes        bool
	phpHeredoc           bool
	charSingleQuote      bool
	singleQuoteString    bool
	tripleDoubleQuote    bool
	tripleSingleQuote    bool
	backtickRaw          bool
	cppRawStrings        bool
	csharpVerbatim       bool
	rustRawStrings       bool
	rustLifetimes        bool
	swiftExtendedStrings bool
	pyRawPrefix          bool
	zigMultilineString   bool
	jsTemplateLiterals   bool
	jsRegexLiterals      bool
	jsxComments          bool
	cssURL               bool
}

var jsRegexAllowedKeywords = map[string]bool{
	"return": true, "case": true, "throw": true, "in": true, "of": true,
	"typeof": true, "void": true, "delete": true, "new": true, "yield": true,
	"await": true, "else": true, "do": true, "export": true, "default": true,
	"instanceof": true,
}

func makeCStyleStripper(lang string, cfg cStyleConfig) func([]byte, Options) Result {
	return func(src []byte, opts Options) Result {
		spans := scanCStyle(src, cfg, opts)
		return ApplyRemovals(src, spans, lang, opts)
	}
}

func scanCStyle(src []byte, cfg cStyleConfig, opts Options) []RemovalSpan {
	n := len(src)
	var spans []RemovalSpan
	i := 0

	if sbEnd := hasShebang(src); sbEnd > 0 {
		if opts.StripShebangs {
			end := sbEnd
			if end > 0 && src[end-1] == '\n' {
				end--
				if end > 0 && src[end-1] == '\r' {
					end--
				}
			}
			spans = append(spans, RemovalSpan{Start: 0, End: end, Kind: SpanComment})
		}
		i = sbEnd
	}

	canRegex := true
	var prevNonWS byte
	prevWasArrow := false
	prevWasJSXComment := false
	var tplStack []int

	for i < n {
		c := src[i]

		// Handle template literal continuation when closing '}' matches '${'
		if cfg.jsTemplateLiterals && c == '}' && len(tplStack) > 0 {
			if tplStack[len(tplStack)-1] == 0 {
				tplStack = tplStack[:len(tplStack)-1]
				i = scanJSTemplateChunk(src, i+1, &tplStack)
				canRegex = false
				prevNonWS = '`'
				prevWasArrow = false
				prevWasJSXComment = false
				continue
			}
			tplStack[len(tplStack)-1]--
			i++
			canRegex = true
			prevNonWS = '}'
			prevWasArrow = false
			prevWasJSXComment = false
			continue
		}

		// JSX comment: {/* ... */}
		if cfg.jsxComments && c == '{' && (prevNonWS == '>' && !prevWasArrow || prevWasJSXComment) {
			if end, commentText, ok := tryMatchJSXComment(src, i); ok {
				if !ShouldKeepComment(commentText, opts) {
					spans = append(spans, RemovalSpan{Start: i, End: end, Kind: SpanJSXComment})
				}
				i = end
				prevWasJSXComment = true
				continue
			}
		}

		if cfg.jsTemplateLiterals && c == '{' && len(tplStack) > 0 {
			tplStack[len(tplStack)-1]++
		}

		// Whitespace
		if isWS(c) {
			i++
			continue
		}

		// Line comment: //
		if cfg.lineSlash && c == '/' && i+1 < n && src[i+1] == '/' {
			start := i
			i += 2
			for i < n && src[i] != '\n' {
				i++
			}
			end := i
			if end > start && src[end-1] == '\r' {
				end--
			}
			if !ShouldKeepComment(string(src[start:end]), opts) {
				spans = append(spans, RemovalSpan{Start: start, End: end, Kind: SpanComment})
			}
			continue
		}

		// Block comment: /* ... */
		if cfg.blockSlashStar && c == '/' && i+1 < n && src[i+1] == '*' {
			start := i
			i += 2
			depth := 1
			for i < n && depth > 0 {
				if cfg.nestedBlock && src[i] == '/' && i+1 < n && src[i+1] == '*' {
					depth++
					i += 2
					continue
				}
				if src[i] == '*' && i+1 < n && src[i+1] == '/' {
					depth--
					i += 2
					continue
				}
				i++
			}
			if !ShouldKeepComment(string(src[start:i]), opts) {
				spans = append(spans, RemovalSpan{Start: start, End: i, Kind: SpanComment})
			}
			continue
		}

		// Hash line comment (PHP, HCL)
		if cfg.lineHash && c == '#' {
			if cfg.phpAttributes && i+1 < n && src[i+1] == '[' {
				// PHP 8 attribute #[...]
				i += 2
				prevNonWS = '['
				prevWasArrow = false
				prevWasJSXComment = false
				continue
			}
			start := i
			i++
			for i < n && src[i] != '\n' {
				i++
			}
			end := i
			if end > start && src[end-1] == '\r' {
				end--
			}
			if !ShouldKeepComment(string(src[start:end]), opts) {
				spans = append(spans, RemovalSpan{Start: start, End: end, Kind: SpanComment})
			}
			continue
		}

		// Zig multiline string literal: \\...
		if cfg.zigMultilineString && c == '\\' && i+1 < n && src[i+1] == '\\' {
			i += 2
			for i < n && src[i] != '\n' {
				i++
			}
			canRegex = false
			prevNonWS = '"'
			prevWasArrow = false
			prevWasJSXComment = false
			continue
		}

		// CSS url(...) unquoted URL protection
		if cfg.cssURL && (c == 'u' || c == 'U') && (i == 0 || !isIdentOrDigit(src[i-1])) {
			if end, ok := tryScanCSSURL(src, i); ok {
				i = end
				prevNonWS = ')'
				prevWasArrow = false
				prevWasJSXComment = false
				continue
			}
		}

		// Rust raw string: r"...", r#"..."#, br#"..."#, cr#"..."#
		if cfg.rustRawStrings && (c == 'r' || c == 'b' || c == 'c') && (i == 0 || !isIdentOrDigit(src[i-1])) {
			if end, ok := tryScanRustRawString(src, i); ok {
				i = end
				canRegex = false
				prevNonWS = '"'
				prevWasArrow = false
				prevWasJSXComment = false
				continue
			}
		}

		// C++ raw string: R"delim(...)delim"
		if cfg.cppRawStrings && c == 'R' && i+1 < n && src[i+1] == '"' {
			if end, ok := tryScanCPPRawString(src, i); ok {
				i = end
				canRegex = false
				prevNonWS = '"'
				prevWasArrow = false
				prevWasJSXComment = false
				continue
			}
		}

		// Swift extended string: #"..."#, ##"""..."""##
		if cfg.swiftExtendedStrings && c == '#' {
			if end, ok := tryScanSwiftExtendedString(src, i); ok {
				i = end
				canRegex = false
				prevNonWS = '"'
				prevWasArrow = false
				prevWasJSXComment = false
				continue
			}
		}

		// C# verbatim string: @"..."
		if cfg.csharpVerbatim && c == '@' && i+1 < n && src[i+1] == '"' {
			i += 2
			for i < n {
				if src[i] == '"' {
					if i+1 < n && src[i+1] == '"' {
						i += 2
						continue
					}
					i++
					break
				}
				i++
			}
			canRegex = false
			prevNonWS = '"'
			prevWasArrow = false
			prevWasJSXComment = false
			continue
		}

		// Dart raw strings: r'...' / r"..." / r'''...''' / r"""..."""
		if cfg.pyRawPrefix && c == 'r' && i+1 < n && (src[i+1] == '"' || src[i+1] == '\'') && (i == 0 || !isIdentOrDigit(src[i-1])) {
			q := src[i+1]
			if i+3 < n && src[i+2] == q && src[i+3] == q {
				i += 4
				for i < n {
					if i+2 < n && src[i] == q && src[i+1] == q && src[i+2] == q {
						i += 3
						break
					}
					i++
				}
			} else {
				i += 2
				for i < n && src[i] != q && src[i] != '\n' {
					i++
				}
				if i < n && src[i] == q {
					i++
				}
			}
			canRegex = false
			prevNonWS = q
			prevWasArrow = false
			prevWasJSXComment = false
			continue
		}

		// PHP heredoc / nowdoc: <<<LABEL or <<<'LABEL' or <<<"LABEL"
		if cfg.phpHeredoc && c == '<' && i+2 < n && src[i+1] == '<' && src[i+2] == '<' {
			if end, ok := tryScanPHPHeredoc(src, i); ok {
				i = end
				prevNonWS = ';'
				prevWasArrow = false
				prevWasJSXComment = false
				continue
			}
		}

		// Triple double-quoted string (Java, C#, Kotlin, Scala, Swift, Dart)
		if cfg.tripleDoubleQuote && c == '"' && i+2 < n && src[i+1] == '"' && src[i+2] == '"' {
			// Count consecutive opening quotes (C# supports 3+ quotes raw string literals)
			qCount := 0
			for i+qCount < n && src[i+qCount] == '"' {
				qCount++
			}
			if qCount >= 3 {
				i += qCount
				for i < n {
					if src[i] == '\\' && qCount == 3 && !cfg.csharpVerbatim {
						i += 2
						continue
					}
					if src[i] == '"' {
						k := 0
						for i+k < n && src[i+k] == '"' {
							k++
						}
						if k >= qCount {
							i += qCount
							break
						}
						i += k
						continue
					}
					i++
				}
				canRegex = false
				prevNonWS = '"'
				prevWasArrow = false
				prevWasJSXComment = false
				continue
			}
		}

		// Triple single-quoted string (Dart)
		if cfg.tripleSingleQuote && c == '\'' && i+2 < n && src[i+1] == '\'' && src[i+2] == '\'' {
			i += 3
			for i < n {
				if src[i] == '\\' {
					i += 2
					continue
				}
				if i+2 < n && src[i] == '\'' && src[i+1] == '\'' && src[i+2] == '\'' {
					i += 3
					break
				}
				i++
			}
			canRegex = false
			prevNonWS = '\''
			prevWasArrow = false
			prevWasJSXComment = false
			continue
		}

		// Double-quoted string
		if c == '"' {
			i = scanQuotedString(src, i, '"')
			canRegex = false
			prevNonWS = '"'
			prevWasArrow = false
			prevWasJSXComment = false
			continue
		}

		// Single-quoted string or char literal or Rust lifetime
		if c == '\'' {
			if cfg.rustLifetimes {
				if end, ok := tryScanRustCharLiteral(src, i); ok {
					i = end
					canRegex = false
					prevNonWS = '\''
					prevWasArrow = false
					prevWasJSXComment = false
					continue
				}
				// Rust lifetime like 'a or 'static
				i++
				prevNonWS = '\''
				prevWasArrow = false
				prevWasJSXComment = false
				continue
			}
			if cfg.singleQuoteString || cfg.charSingleQuote {
				i = scanQuotedString(src, i, '\'')
				canRegex = false
				prevNonWS = '\''
				prevWasArrow = false
				prevWasJSXComment = false
				continue
			}
		}

		// Go backtick raw string
		if cfg.backtickRaw && c == '`' {
			i++
			for i < n && src[i] != '`' {
				i++
			}
			if i < n {
				i++
			}
			canRegex = false
			prevNonWS = '`'
			prevWasArrow = false
			prevWasJSXComment = false
			continue
		}

		// JS/TS template literal
		if cfg.jsTemplateLiterals && c == '`' {
			i = scanJSTemplateChunk(src, i+1, &tplStack)
			canRegex = false
			prevNonWS = '`'
			prevWasArrow = false
			prevWasJSXComment = false
			continue
		}

		// JS/TS regex literal
		if cfg.jsRegexLiterals && c == '/' && canRegex {
			if end, ok := tryScanJSRegex(src, i); ok {
				i = end
				canRegex = false
				prevNonWS = '/'
				prevWasArrow = false
				prevWasJSXComment = false
				continue
			}
		}

		// Track identifiers for JS regex context
		if isIdentStart(c) {
			start := i
			i++
			for i < n && isIdentOrDigit(src[i]) {
				i++
			}
			word := string(src[start:i])
			if cfg.jsRegexLiterals {
				canRegex = jsRegexAllowedKeywords[word]
			}
			prevNonWS = src[i-1]
			prevWasArrow = false
			prevWasJSXComment = false
			continue
		}

		// Numbers
		if c >= '0' && c <= '9' {
			i++
			for i < n && (isIdentOrDigit(src[i]) || src[i] == '.') {
				i++
			}
			canRegex = false
			prevNonWS = src[i-1]
			prevWasArrow = false
			prevWasJSXComment = false
			continue
		}

		// Track => arrow for JSX comment heuristic
		if c == '=' && i+1 < n && src[i+1] == '>' {
			i += 2
			canRegex = true
			prevNonWS = '>'
			prevWasArrow = true
			prevWasJSXComment = false
			continue
		}

		// ++ and -- preserve canRegex as false
		if (c == '+' && i+1 < n && src[i+1] == '+') || (c == '-' && i+1 < n && src[i+1] == '-') {
			i += 2
			canRegex = false
			prevNonWS = c
			prevWasArrow = false
			prevWasJSXComment = false
			continue
		}

		// Punctuation / operators
		switch c {
		case ')', ']':
			canRegex = false
		default:
			canRegex = true
		}
		prevNonWS = c
		prevWasArrow = false
		prevWasJSXComment = false
		i++
	}

	return spans
}

func isIdentStart(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_' || c == '$' || c >= 0x80
}

func scanQuotedString(src []byte, i int, quote byte) int {
	n := len(src)
	i++ // skip opening quote
	for i < n {
		if src[i] == '\\' {
			i += 2
			continue
		}
		if src[i] == quote {
			return i + 1
		}
		if src[i] == '\n' {
			// Unterminated single-line string; stop safely.
			return i
		}
		i++
	}
	return i
}

func scanJSTemplateChunk(src []byte, i int, tplStack *[]int) int {
	n := len(src)
	for i < n {
		if src[i] == '\\' {
			i += 2
			continue
		}
		if src[i] == '`' {
			return i + 1
		}
		if src[i] == '$' && i+1 < n && src[i+1] == '{' {
			*tplStack = append(*tplStack, 0)
			return i + 2
		}
		i++
	}
	return i
}

func tryScanJSRegex(src []byte, i int) (int, bool) {
	n := len(src)
	if i+1 >= n || src[i+1] == '/' || src[i+1] == '*' || src[i+1] == '\n' || src[i+1] == '\r' {
		return i, false
	}
	j := i + 1
	inClass := false
	for j < n {
		c := src[j]
		if c == '\n' || c == '\r' {
			return i, false
		}
		if c == '\\' {
			j += 2
			continue
		}
		if c == '[' {
			inClass = true
			j++
			continue
		}
		if c == ']' {
			inClass = false
			j++
			continue
		}
		if c == '/' && !inClass {
			j++
			// Consume regex flags (g, i, m, s, u, v, y, d)
			for j < n && ((src[j] >= 'a' && src[j] <= 'z') || (src[j] >= 'A' && src[j] <= 'Z')) {
				j++
			}
			return j, true
		}
		j++
	}
	return i, false
}

func tryMatchJSXComment(src []byte, i int) (int, string, bool) {
	n := len(src)
	j := i + 1
	for j < n && isWS(src[j]) {
		j++
	}
	if j+1 >= n || src[j] != '/' || src[j+1] != '*' {
		return i, "", false
	}
	cStart := j
	j += 2
	for j+1 < n && !(src[j] == '*' && src[j+1] == '/') {
		j++
	}
	if j+1 >= n {
		return i, "", false
	}
	j += 2
	cEnd := j
	for j < n && isWS(src[j]) {
		j++
	}
	if j < n && src[j] == '}' {
		return j + 1, string(src[cStart:cEnd]), true
	}
	return i, "", false
}

func tryScanRustRawString(src []byte, i int) (int, bool) {
	n := len(src)
	j := i
	if src[j] == 'b' || src[j] == 'c' {
		j++
		if j >= n || src[j] != 'r' {
			return i, false
		}
	}
	if j >= n || src[j] != 'r' {
		return i, false
	}
	j++
	hashes := 0
	for j < n && src[j] == '#' {
		hashes++
		j++
	}
	if j >= n || src[j] != '"' {
		return i, false
	}
	j++
	for j < n {
		if src[j] == '"' {
			k := 0
			for k < hashes && j+1+k < n && src[j+1+k] == '#' {
				k++
			}
			if k == hashes {
				return j + 1 + hashes, true
			}
		}
		j++
	}
	return n, true
}

func tryScanRustCharLiteral(src []byte, i int) (int, bool) {
	n := len(src)
	if i+2 >= n {
		return i, false
	}
	if src[i+1] == '\\' {
		j := i + 2
		if j < n {
			j++
		}
		for j < n && src[j] != '\'' && src[j] != '\n' {
			j++
		}
		if j < n && src[j] == '\'' {
			return j + 1, true
		}
		return i, false
	}
	if src[i+1] == '\'' || src[i+1] == '\n' {
		return i, false
	}
	_, size := utf8.DecodeRune(src[i+1:])
	if i+1+size < n && src[i+1+size] == '\'' {
		return i + 1 + size + 1, true
	}
	return i, false
}

func tryScanCPPRawString(src []byte, i int) (int, bool) {
	n := len(src)
	j := i + 2 // after R"
	delimStart := j
	for j < n && src[j] != '(' && src[j] != '\n' && !isWS(src[j]) && src[j] != ')' && src[j] != '\\' {
		j++
	}
	if j >= n || src[j] != '(' || j-delimStart > 16 {
		return i, false
	}
	delim := src[delimStart:j]
	j++ // after '('
	closing := append([]byte{')'}, delim...)
	closing = append(closing, '"')
	idx := bytes.Index(src[j:], closing)
	if idx == -1 {
		return n, true
	}
	return j + idx + len(closing), true
}

func tryScanSwiftExtendedString(src []byte, i int) (int, bool) {
	n := len(src)
	j := i
	hashes := 0
	for j < n && src[j] == '#' {
		hashes++
		j++
	}
	if hashes == 0 || j >= n || src[j] != '"' {
		return i, false
	}
	triple := j+2 < n && src[j+1] == '"' && src[j+2] == '"'
	if triple {
		j += 3
	} else {
		j++
	}
	for j < n {
		if src[j] == '"' {
			if triple {
				if j+2 < n && src[j+1] == '"' && src[j+2] == '"' {
					k := 0
					for k < hashes && j+3+k < n && src[j+3+k] == '#' {
						k++
					}
					if k == hashes {
						return j + 3 + hashes, true
					}
				}
			} else {
				k := 0
				for k < hashes && j+1+k < n && src[j+1+k] == '#' {
					k++
				}
				if k == hashes {
					return j + 1 + hashes, true
				}
			}
		}
		j++
	}
	return n, true
}

func tryScanCSSURL(src []byte, i int) (int, bool) {
	n := len(src)
	if i+4 > n {
		return i, false
	}
	if (src[i] == 'u' || src[i] == 'U') &&
		(src[i+1] == 'r' || src[i+1] == 'R') &&
		(src[i+2] == 'l' || src[i+2] == 'L') &&
		src[i+3] == '(' {
		j := i + 4
		for j < n && isWS(src[j]) {
			j++
		}
		if j < n && (src[j] == '"' || src[j] == '\'') {
			j = scanQuotedString(src, j, src[j])
			for j < n && src[j] != ')' && src[j] != '\n' {
				j++
			}
			if j < n && src[j] == ')' {
				return j + 1, true
			}
			return j, true
		}
		for j < n && src[j] != ')' && src[j] != '\n' {
			if src[j] == '\\' {
				j += 2
				continue
			}
			j++
		}
		if j < n && src[j] == ')' {
			return j + 1, true
		}
		return j, true
	}
	return i, false
}

func tryScanPHPHeredoc(src []byte, i int) (int, bool) {
	n := len(src)
	j := i + 3
	for j < n && (src[j] == ' ' || src[j] == '\t') {
		j++
	}
	var quote byte
	if j < n && (src[j] == '\'' || src[j] == '"') {
		quote = src[j]
		j++
	}
	labelStart := j
	for j < n && isIdentOrDigit(src[j]) {
		j++
	}
	if j == labelStart {
		return i, false
	}
	label := src[labelStart:j]
	if quote != 0 {
		if j >= n || src[j] != quote {
			return i, false
		}
		j++
	}
	for j < n && (src[j] == ' ' || src[j] == '\t' || src[j] == '\r') {
		j++
	}
	if j >= n || src[j] != '\n' {
		return i, false
	}
	j++ // start of heredoc body
	for j < n {
		lineStart := j
		lineEnd := j
		for lineEnd < n && src[lineEnd] != '\n' {
			lineEnd++
		}
		trimmed := bytes.TrimLeft(src[lineStart:lineEnd], " \t")
		if bytes.HasPrefix(trimmed, label) {
			rest := trimmed[len(label):]
			if len(rest) == 0 || !isIdentOrDigit(rest[0]) {
				if lineEnd < n {
					return lineEnd + 1, true
				}
				return lineEnd, true
			}
		}
		if lineEnd >= n {
			break
		}
		j = lineEnd + 1
	}
	return n, true
}
