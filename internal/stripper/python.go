package stripper

import "strings"

type pyTokKind int

const (
	pyTokComment pyTokKind = iota
	pyTokString
	pyTokNewline
	pyTokColon
	pyTokSemi
	pyTokOther
)

type pyTok struct {
	kind       pyTokKind
	start      int
	end        int
	indent     int // indentation of the line where this token starts
	isDocCand  bool
	parenDepth int
}

func stripPython(src []byte, opts Options) Result {
	tokens := lexPython(src)
	var spans []RemovalSpan

	// Line 1 shebang check
	sbEnd := hasShebang(src)

	// Collect comment spans first
	for _, tok := range tokens {
		if tok.kind == pyTokComment {
			if sbEnd > 0 && tok.start == 0 {
				if opts.StripShebangs {
					spans = append(spans, RemovalSpan{Start: tok.start, End: tok.end, Kind: SpanComment})
				}
				continue
			}
			if !ShouldKeepComment(string(src[tok.start:tok.end]), opts) {
				spans = append(spans, RemovalSpan{Start: tok.start, End: tok.end, Kind: SpanComment})
			}
		}
	}

	if !opts.KeepDocstrings {
		docSpans := findPythonDocstrings(src, tokens, opts)
		spans = append(spans, docSpans...)
	}

	return ApplyRemovals(src, spans, "Python", opts)
}

func lexPython(src []byte) []pyTok {
	n := len(src)
	var tokens []pyTok
	i := 0
	parenDepth := 0
	lineStart := 0
	lineIndent := computeIndent(src, 0)

	for i < n {
		c := src[i]

		// Horizontal whitespace
		if c == ' ' || c == '\t' || c == '\r' {
			i++
			continue
		}

		// Backslash line continuation
		if c == '\\' {
			j := i + 1
			if j < n && src[j] == '\r' {
				j++
			}
			if j < n && src[j] == '\n' {
				i = j + 1
				continue
			}
			tokens = append(tokens, pyTok{kind: pyTokOther, start: i, end: i + 1, indent: lineIndent, parenDepth: parenDepth})
			i++
			continue
		}

		// Newline
		if c == '\n' {
			if parenDepth == 0 {
				tokens = append(tokens, pyTok{kind: pyTokNewline, start: i, end: i + 1, indent: lineIndent, parenDepth: 0})
			}
			i++
			lineStart = i
			lineIndent = computeIndent(src, lineStart)
			continue
		}

		// Comment
		if c == '#' {
			start := i
			for i < n && src[i] != '\n' {
				i++
			}
			end := i
			if end > start && src[end-1] == '\r' {
				end--
			}
			tokens = append(tokens, pyTok{kind: pyTokComment, start: start, end: end, indent: lineIndent, parenDepth: parenDepth})
			continue
		}

		// Parentheses / brackets / braces
		if c == '(' || c == '[' || c == '{' {
			tokens = append(tokens, pyTok{kind: pyTokOther, start: i, end: i + 1, indent: lineIndent, parenDepth: parenDepth})
			parenDepth++
			i++
			continue
		}
		if c == ')' || c == ']' || c == '}' {
			if parenDepth > 0 {
				parenDepth--
			}
			tokens = append(tokens, pyTok{kind: pyTokOther, start: i, end: i + 1, indent: lineIndent, parenDepth: parenDepth})
			i++
			continue
		}

		if c == ':' {
			tokens = append(tokens, pyTok{kind: pyTokColon, start: i, end: i + 1, indent: lineIndent, parenDepth: parenDepth})
			i++
			continue
		}
		if c == ';' {
			tokens = append(tokens, pyTok{kind: pyTokSemi, start: i, end: i + 1, indent: lineIndent, parenDepth: parenDepth})
			i++
			continue
		}

		// String literal (with optional prefix r, u, b, f, rb, br, rf, fr)
		if end, isDocCand, ok := tryScanPythonString(src, i); ok {
			tokens = append(tokens, pyTok{
				kind:       pyTokString,
				start:      i,
				end:        end,
				indent:     lineIndent,
				isDocCand:  isDocCand,
				parenDepth: parenDepth,
			})
			// Update lineStart/lineIndent if multiline string crossed newlines
			for k := i; k < end; k++ {
				if src[k] == '\n' {
					lineStart = k + 1
					lineIndent = computeIndent(src, lineStart)
				}
			}
			i = end
			continue
		}

		// Identifier / keyword
		if isIdentStart(c) {
			start := i
			i++
			for i < n && isIdentOrDigit(src[i]) {
				i++
			}
			tokens = append(tokens, pyTok{kind: pyTokOther, start: start, end: i, indent: lineIndent, parenDepth: parenDepth})
			continue
		}

		// Other single char / number / operator
		start := i
		i++
		tokens = append(tokens, pyTok{kind: pyTokOther, start: start, end: i, indent: lineIndent, parenDepth: parenDepth})
	}

	return tokens
}

func computeIndent(src []byte, lineStart int) int {
	indent := 0
	for i := lineStart; i < len(src); i++ {
		if src[i] == ' ' {
			indent++
		} else if src[i] == '\t' {
			indent += 8 - (indent % 8)
		} else {
			break
		}
	}
	return indent
}

func tryScanPythonString(src []byte, i int) (int, bool, bool) {
	n := len(src)
	j := i
	prefixEnd := j
	// Up to 2 ASCII prefix letters (r, u, b, f)
	for prefixEnd < n && prefixEnd-j < 2 {
		ch := src[prefixEnd]
		if ch == 'r' || ch == 'R' || ch == 'u' || ch == 'U' || ch == 'b' || ch == 'B' || ch == 'f' || ch == 'F' {
			prefixEnd++
		} else {
			break
		}
	}
	if prefixEnd >= n || (src[prefixEnd] != '"' && src[prefixEnd] != '\'') {
		return i, false, false
	}
	// Make sure prefix wasn't part of a longer identifier (caller already checks identifiers after strings,
	// and we only call tryScanPythonString at token boundaries, so prefix is valid if combination is valid).
	prefix := strings.ToLower(string(src[j:prefixEnd]))
	if !isValidPythonStringPrefix(prefix) {
		return i, false, false
	}

	isFString := strings.ContainsRune(prefix, 'f')
	isBytes := strings.ContainsRune(prefix, 'b')
	isDocCand := !isFString && !isBytes

	quote := src[prefixEnd]
	triple := prefixEnd+2 < n && src[prefixEnd+1] == quote && src[prefixEnd+2] == quote

	k := prefixEnd
	if triple {
		k += 3
	} else {
		k++
	}

	if isFString {
		end := scanPythonFStringBody(src, k, quote, triple)
		return end, false, true
	}

	for k < n {
		if src[k] == '\\' {
			k += 2
			continue
		}
		if triple {
			if k+2 < n && src[k] == quote && src[k+1] == quote && src[k+2] == quote {
				return k + 3, isDocCand, true
			}
		} else {
			if src[k] == quote {
				return k + 1, isDocCand, true
			}
			if src[k] == '\n' {
				return k, false, true
			}
		}
		k++
	}
	return n, isDocCand, true
}

func isValidPythonStringPrefix(p string) bool {
	switch p {
	case "", "r", "u", "b", "f", "rb", "br", "rf", "fr":
		return true
	}
	return false
}

// scanPythonFStringBody scans an f-string respecting nested {...} expressions (including nested strings/braces).
func scanPythonFStringBody(src []byte, k int, quote byte, triple bool) int {
	n := len(src)
	for k < n {
		if src[k] == '\\' {
			k += 2
			continue
		}
		if src[k] == '{' {
			if k+1 < n && src[k+1] == '{' {
				k += 2
				continue
			}
			// Scan expression until matching '}'
			k++
			depth := 1
			for k < n && depth > 0 {
				ch := src[k]
				if ch == '\\' {
					k += 2
					continue
				}
				if ch == '{' {
					depth++
					k++
					continue
				}
				if ch == '}' {
					depth--
					k++
					continue
				}
				if ch == '"' || ch == '\'' {
					if end, _, ok := tryScanPythonString(src, k); ok {
						k = end
						continue
					}
				}
				if !triple && ch == '\n' {
					return k
				}
				k++
			}
			continue
		}
		if triple {
			if k+2 < n && src[k] == quote && src[k+1] == quote && src[k+2] == quote {
				return k + 3
			}
		} else {
			if src[k] == quote {
				return k + 1
			}
			if src[k] == '\n' {
				return k
			}
		}
		k++
	}
	return n
}

type pySimpleStmt struct {
	tokens        []pyTok
	indent        int
	isInlineSuite bool // preceded immediately by ':' on the same logical line (e.g. `def f(): "doc"`)
	afterColon    bool // immediately follows a compound header ending with ':' on a previous line
	headerIndent  int  // indent of the compound header if afterColon
	isDocStmt     bool
	spanStart     int
	spanEnd       int
}

func findPythonDocstrings(src []byte, tokens []pyTok, opts Options) []RemovalSpan {
	// Filter out comments to analyze statement structure cleanly.
	code := make([]pyTok, 0, len(tokens))
	for _, t := range tokens {
		if t.kind != pyTokComment {
			code = append(code, t)
		}
	}

	// Split into logical lines (at pyTokNewline).
	var lines [][]pyTok
	var cur []pyTok
	for _, t := range code {
		if t.kind == pyTokNewline {
			if len(cur) > 0 {
				lines = append(lines, cur)
				cur = nil
			}
			continue
		}
		cur = append(cur, t)
	}
	if len(cur) > 0 {
		lines = append(lines, cur)
	}

	// Parse each logical line into one or more simple statements (handling `header: inline_stmt; stmt2`).
	var stmts []pySimpleStmt
	prevEndedWithColon := false
	prevHeaderIndent := -1

	for _, line := range lines {
		lineIndent := line[0].indent

		// Check if line starts with a compound header ending in ':' at parenDepth == 0.
		colonIdx := findSuiteColon(src, line)
		if colonIdx != -1 {
			if colonIdx == len(line)-1 {
				// Standard multi-line compound header: `def foo():`
				stmts = append(stmts, pySimpleStmt{
					tokens: line,
					indent: lineIndent,
				})
				prevEndedWithColon = true
				prevHeaderIndent = lineIndent
				continue
			}
			// Inline suite: `def foo(): """doc"""` or `def foo(): """doc"""; return 1`
			header := line[:colonIdx+1]
			stmts = append(stmts, pySimpleStmt{
				tokens: header,
				indent: lineIndent,
			})
			rest := line[colonIdx+1:]
			inlineParts := splitBySemi(rest)
			for idx, part := range inlineParts {
				if len(part) == 0 {
					continue
				}
				st := buildSimpleStmt(src, part, lineIndent, true, idx == 0, lineIndent, opts)
				stmts = append(stmts, st)
			}
			prevEndedWithColon = false
			prevHeaderIndent = -1
			continue
		}

		// Normal line (may have semicolon-separated simple statements).
		parts := splitBySemi(line)
		for idx, part := range parts {
			if len(part) == 0 {
				continue
			}
			st := buildSimpleStmt(src, part, lineIndent, false, prevEndedWithColon && idx == 0, prevHeaderIndent, opts)
			stmts = append(stmts, st)
		}
		prevEndedWithColon = false
		prevHeaderIndent = -1
	}

	// Determine which doc statements need `pass` to keep the suite syntactically valid.
	var spans []RemovalSpan
	for i := 0; i < len(stmts); i++ {
		if !stmts[i].isDocStmt {
			continue
		}

		// Check inline suite case: `def f(): """doc"""`
		if stmts[i].isInlineSuite {
			// Check if any OTHER non-doc statement exists in this inline suite (same header).
			// Inline suite statements follow the header consecutively with isInlineSuite == true.
			suiteStart := i
			for suiteStart > 0 && stmts[suiteStart-1].isInlineSuite {
				suiteStart--
			}
			suiteEnd := i
			for suiteEnd+1 < len(stmts) && stmts[suiteEnd+1].isInlineSuite {
				suiteEnd++
			}
			hasRealStmt := false
			lastDocIdx := -1
			for j := suiteStart; j <= suiteEnd; j++ {
				if !stmts[j].isDocStmt {
					hasRealStmt = true
				} else {
					lastDocIdx = j
				}
			}
			kind := SpanDocstring
			if !hasRealStmt && i == lastDocIdx {
				kind = SpanDocstringNeedPass
			}
			spans = append(spans, RemovalSpan{Start: stmts[i].spanStart, End: stmts[i].spanEnd, Kind: kind})
			continue
		}

		// Check indented suite right after a compound header (`afterColon == true`)
		if stmts[i].afterColon && stmts[i].indent > stmts[i].headerIndent {
			suiteIndent := stmts[i].indent
			hasRealStmt := false
			lastDocIdx := i
			for j := i; j < len(stmts); j++ {
				if stmts[j].indent < suiteIndent {
					break
				}
				if !stmts[j].isDocStmt {
					hasRealStmt = true
					break
				}
				lastDocIdx = j
			}
			if !hasRealStmt {
				// Entire suite consisted only of docstrings! Emit SpanDocstring for earlier ones and SpanDocstringNeedPass for the last one.
				for j := i; j <= lastDocIdx; j++ {
					kind := SpanDocstring
					if j == lastDocIdx {
						kind = SpanDocstringNeedPass
					}
					spans = append(spans, RemovalSpan{Start: stmts[j].spanStart, End: stmts[j].spanEnd, Kind: kind})
				}
				i = lastDocIdx
				continue
			}
		}

		spans = append(spans, RemovalSpan{Start: stmts[i].spanStart, End: stmts[i].spanEnd, Kind: SpanDocstring})
	}

	return spans
}

func buildSimpleStmt(src []byte, toks []pyTok, indent int, isInline, afterColon bool, headerIndent int, opts Options) pySimpleStmt {
	st := pySimpleStmt{
		tokens:        toks,
		indent:        indent,
		isInlineSuite: isInline,
		afterColon:    afterColon,
		headerIndent:  headerIndent,
	}
	allDocStrings := len(toks) > 0
	for _, t := range toks {
		if t.kind != pyTokString || !t.isDocCand || t.parenDepth != 0 {
			allDocStrings = false
			break
		}
	}
	if allDocStrings {
		spanStart := toks[0].start
		spanEnd := toks[len(toks)-1].end
		// If followed by a semicolon on the same line (e.g. `def f(): "doc"; return 1`),
		// consume the trailing semicolon and spaces so we don't leave invalid `: ; return 1`.
		k := spanEnd
		for k < len(src) && (src[k] == ' ' || src[k] == '\t') {
			k++
		}
		if k < len(src) && src[k] == ';' {
			k++
			for k < len(src) && (src[k] == ' ' || src[k] == '\t') {
				k++
			}
			spanEnd = k
		}
		if !ShouldKeepComment(string(src[spanStart:toks[len(toks)-1].end]), opts) {
			st.isDocStmt = true
			st.spanStart = spanStart
			st.spanEnd = spanEnd
		}
	}
	return st
}

var pyCompoundKeywords = map[string]bool{
	"def": true, "class": true, "if": true, "elif": true, "else": true,
	"for": true, "while": true, "with": true, "try": true, "except": true,
	"finally": true, "match": true, "case": true, "async": true,
}

// findSuiteColon returns the index of the suite-introducing ':' on a compound statement header line, or -1.
func findSuiteColon(src []byte, line []pyTok) int {
	if len(line) == 0 || line[0].kind != pyTokOther {
		return -1
	}
	kw := string(src[line[0].start:line[0].end])
	if !pyCompoundKeywords[kw] {
		return -1
	}
	for j := 0; j < len(line); j++ {
		if line[j].kind == pyTokColon && line[j].parenDepth == 0 {
			return j
		}
	}
	return -1
}

func splitBySemi(toks []pyTok) [][]pyTok {
	var parts [][]pyTok
	var cur []pyTok
	for _, t := range toks {
		if t.kind == pyTokSemi && t.parenDepth == 0 {
			if len(cur) > 0 {
				parts = append(parts, cur)
				cur = nil
			}
			continue
		}
		cur = append(cur, t)
	}
	if len(cur) > 0 {
		parts = append(parts, cur)
	}
	return parts
}
