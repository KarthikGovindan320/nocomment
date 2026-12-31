package stripper

import "bytes"

type hashConfig struct {
	shellMode            bool
	yamlMode             bool
	tomlStrings          bool
	lineStartOnly        bool
	lineStartOrSpaceHash bool
	makefileMode         bool
	rubyBeginEnd         bool
	perlPOD              bool
	cmakeBrackets        bool
	blockSlashStar       bool
	nixIndentedStrings   bool
	elixirDocs           bool
	tripleDoubleQuote    bool
	juliaBlock           bool
	nimBlock             bool
	powershellBlock      bool
	semiLineComment      bool
}

func makeHashStripper(lang string, cfg hashConfig) func([]byte, Options) Result {
	return func(src []byte, opts Options) Result {
		spans := scanHash(src, cfg, opts)
		return ApplyRemovals(src, spans, lang, opts)
	}
}

func scanHash(src []byte, cfg hashConfig, opts Options) []RemovalSpan {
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

	atLineStart := true
	onlyWSOnLine := true
	var pendingHeredocDelim []byte

	for i < n {
		c := src[i]

		if c == '\n' {
			i++
			atLineStart = true
			onlyWSOnLine = true
			if cfg.shellMode && len(pendingHeredocDelim) > 0 {
				i = consumeShellHeredoc(src, i, pendingHeredocDelim)
				pendingHeredocDelim = nil
			}
			continue
		}

		// Ruby =begin ... =end
		if cfg.rubyBeginEnd && atLineStart && bytes.HasPrefix(src[i:], []byte("=begin")) {
			after := i + 6
			if after == n || src[after] == ' ' || src[after] == '\t' || src[after] == '\r' || src[after] == '\n' {
				start := i
				i = scanUntilLinePrefix(src, i, []byte("=end"))
				if !ShouldKeepComment(string(src[start:i]), opts) {
					spans = append(spans, RemovalSpan{Start: start, End: i, Kind: SpanComment})
				}
				atLineStart = true
				onlyWSOnLine = true
				continue
			}
		}

		// Perl POD: =pod / =head1 / =over / =item / =begin ... =cut
		if cfg.perlPOD && atLineStart && c == '=' && i+1 < n && isASCIIAlpha(src[i+1]) {
			start := i
			i = scanUntilLinePrefix(src, i, []byte("=cut"))
			if !ShouldKeepComment(string(src[start:i]), opts) {
				spans = append(spans, RemovalSpan{Start: start, End: i, Kind: SpanComment})
			}
			atLineStart = true
			onlyWSOnLine = true
			continue
		}

		// Elixir @doc / @moduledoc / @typedoc (treated as docstrings!)
		if cfg.elixirDocs && onlyWSOnLine && c == '@' && !opts.KeepDocstrings {
			if end, ok := tryScanElixirDoc(src, i); ok {
				if !ShouldKeepComment(string(src[i:end]), opts) {
					spans = append(spans, RemovalSpan{Start: i, End: end, Kind: SpanDocstring})
				}
				i = end
				atLineStart = false
				onlyWSOnLine = false
				continue
			}
		}

		if c == ' ' || c == '\t' || c == '\r' {
			i++
			atLineStart = false
			continue
		}

		// PowerShell <# ... #>
		if cfg.powershellBlock && c == '<' && i+1 < n && src[i+1] == '#' {
			start := i
			i += 2
			for i+1 < n && !(src[i] == '#' && src[i+1] == '>') {
				i++
			}
			if i+1 < n {
				i += 2
			} else {
				i = n
			}
			if !ShouldKeepComment(string(src[start:i]), opts) {
				spans = append(spans, RemovalSpan{Start: start, End: i, Kind: SpanComment})
			}
			atLineStart = false
			onlyWSOnLine = false
			continue
		}

		// Julia nested block comment #= ... =#
		if cfg.juliaBlock && c == '#' && i+1 < n && src[i+1] == '=' {
			start := i
			i += 2
			depth := 1
			for i < n && depth > 0 {
				if src[i] == '#' && i+1 < n && src[i+1] == '=' {
					depth++
					i += 2
					continue
				}
				if src[i] == '=' && i+1 < n && src[i+1] == '#' {
					depth--
					i += 2
					continue
				}
				i++
			}
			if !ShouldKeepComment(string(src[start:i]), opts) {
				spans = append(spans, RemovalSpan{Start: start, End: i, Kind: SpanComment})
			}
			atLineStart = false
			onlyWSOnLine = false
			continue
		}

		// Nim nested block comment #[ ... ]#
		if cfg.nimBlock && c == '#' && i+1 < n && src[i+1] == '[' {
			start := i
			i += 2
			depth := 1
			for i < n && depth > 0 {
				if src[i] == '#' && i+1 < n && src[i+1] == '[' {
					depth++
					i += 2
					continue
				}
				if src[i] == ']' && i+1 < n && src[i+1] == '#' {
					depth--
					i += 2
					continue
				}
				i++
			}
			if !ShouldKeepComment(string(src[start:i]), opts) {
				spans = append(spans, RemovalSpan{Start: start, End: i, Kind: SpanComment})
			}
			atLineStart = false
			onlyWSOnLine = false
			continue
		}

		// CMake bracket comment #[[...]] or #[=[...]=]
		if cfg.cmakeBrackets && c == '#' && i+1 < n && src[i+1] == '[' {
			if end, ok := tryScanLuaBracket(src, i+1); ok {
				if !ShouldKeepComment(string(src[i:end]), opts) {
					spans = append(spans, RemovalSpan{Start: i, End: end, Kind: SpanComment})
				}
				i = end
				atLineStart = false
				onlyWSOnLine = false
				continue
			}
		}

		// Nix /* ... */ block comments
		if cfg.blockSlashStar && c == '/' && i+1 < n && src[i+1] == '*' {
			start := i
			i += 2
			for i+1 < n && !(src[i] == '*' && src[i+1] == '/') {
				i++
			}
			if i+1 < n {
				i += 2
			} else {
				i = n
			}
			if !ShouldKeepComment(string(src[start:i]), opts) {
				spans = append(spans, RemovalSpan{Start: start, End: i, Kind: SpanComment})
			}
			atLineStart = false
			onlyWSOnLine = false
			continue
		}

		// INI semicolon line comment
		if cfg.semiLineComment && c == ';' && (onlyWSOnLine || (i > 0 && (src[i-1] == ' ' || src[i-1] == '\t'))) {
			start := i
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

		// Hash comment: #
		if c == '#' {
			isComment := true
			if cfg.lineStartOnly && !onlyWSOnLine {
				isComment = false
			} else if cfg.yamlMode || cfg.lineStartOrSpaceHash {
				// In YAML/INI, `#` only starts a comment at line start or after whitespace.
				if !onlyWSOnLine && i > 0 && src[i-1] != ' ' && src[i-1] != '\t' {
					isComment = false
				}
			} else if cfg.shellMode {
				// In shell, `#` only starts a comment at start of word (beginning of line or after whitespace/;/|/&/(/`).
				if !onlyWSOnLine && i > 0 {
					prev := src[i-1]
					switch prev {
					case ' ', '\t', ';', '|', '&', '(', '\n':
						isComment = true
					default:
						isComment = false
					}
				}
			} else if cfg.makefileMode {
				// Escaped \# in Makefile is literal.
				if i > 0 && src[i-1] == '\\' {
					isComment = false
				}
			}

			if isComment {
				start := i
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
		}

		// Shell heredoc detection: <<EOF, <<-EOF, <<'EOF', <<"EOF"
		if cfg.shellMode && c == '<' && i+1 < n && src[i+1] == '<' && (i+2 >= n || src[i+2] != '<') {
			if delim, nextIdx, ok := parseShellHeredocHeader(src, i); ok {
				pendingHeredocDelim = delim
				i = nextIdx
				atLineStart = false
				onlyWSOnLine = false
				continue
			}
		}

		// Nix indented strings '' ... ''
		if cfg.nixIndentedStrings && c == '\'' && i+1 < n && src[i+1] == '\'' {
			i += 2
			for i < n {
				if src[i] == '\'' && i+1 < n && src[i+1] == '\'' {
					if i+2 < n && (src[i+2] == '\'' || src[i+2] == '$' || src[i+2] == '\\') {
						i += 3
						continue
					}
					i += 2
					break
				}
				i++
			}
			atLineStart = false
			onlyWSOnLine = false
			continue
		}

		// TOML / Elixir / Julia triple-quoted strings
		if (cfg.tomlStrings || cfg.tripleDoubleQuote) && c == '"' && i+2 < n && src[i+1] == '"' && src[i+2] == '"' {
			i += 3
			for i < n {
				if src[i] == '\\' {
					i += 2
					continue
				}
				if i+2 < n && src[i] == '"' && src[i+1] == '"' && src[i+2] == '"' {
					i += 3
					break
				}
				i++
			}
			atLineStart = false
			onlyWSOnLine = false
			continue
		}
		if cfg.tomlStrings && c == '\'' && i+2 < n && src[i+1] == '\'' && src[i+2] == '\'' {
			i += 3
			for i < n {
				if i+2 < n && src[i] == '\'' && src[i+1] == '\'' && src[i+2] == '\'' {
					i += 3
					break
				}
				i++
			}
			atLineStart = false
			onlyWSOnLine = false
			continue
		}

		// Double-quoted strings
		if c == '"' {
			i = scanQuotedString(src, i, '"')
			atLineStart = false
			onlyWSOnLine = false
			continue
		}

		// Single-quoted strings
		if c == '\'' {
			if cfg.tomlStrings || cfg.shellMode || cfg.yamlMode {
				// Single-quoted literal strings (no backslash escapes in TOML/Shell/YAML; YAML escapes '' by doubling)
				i++
				for i < n {
					if src[i] == '\'' {
						if cfg.yamlMode && i+1 < n && src[i+1] == '\'' {
							i += 2
							continue
						}
						i++
						break
					}
					if !cfg.shellMode && src[i] == '\n' {
						break
					}
					i++
				}
			} else {
				i = scanQuotedString(src, i, '\'')
			}
			atLineStart = false
			onlyWSOnLine = false
			continue
		}

		// Shell backslash escape (e.g. \#)
		if cfg.shellMode && c == '\\' && i+1 < n {
			i += 2
			atLineStart = false
			onlyWSOnLine = false
			continue
		}

		atLineStart = false
		onlyWSOnLine = false
		i++
	}

	return spans
}

func isASCIIAlpha(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

func scanUntilLinePrefix(src []byte, start int, endPrefix []byte) int {
	n := len(src)
	i := start
	for i < n {
		nl := bytes.IndexByte(src[i:], '\n')
		if nl == -1 {
			return n
		}
		i += nl + 1
		if bytes.HasPrefix(src[i:], endPrefix) {
			after := i + len(endPrefix)
			if after == n || src[after] == ' ' || src[after] == '\t' || src[after] == '\r' || src[after] == '\n' {
				endLine := bytes.IndexByte(src[i:], '\n')
				if endLine == -1 {
					return n
				}
				return i + endLine
			}
		}
	}
	return n
}

func parseShellHeredocHeader(src []byte, i int) ([]byte, int, bool) {
	n := len(src)
	j := i + 2
	if j < n && src[j] == '-' {
		j++
	}
	for j < n && (src[j] == ' ' || src[j] == '\t') {
		j++
	}
	if j >= n || src[j] == '\n' {
		return nil, i, false
	}
	var quote byte
	if src[j] == '\'' || src[j] == '"' {
		quote = src[j]
		j++
	}
	start := j
	for j < n {
		c := src[j]
		if quote != 0 {
			if c == quote {
				delim := src[start:j]
				if len(delim) == 0 {
					return nil, i, false
				}
				return delim, j + 1, true
			}
			if c == '\n' {
				return nil, i, false
			}
			j++
		} else {
			if isWS(c) || c == ';' || c == '|' || c == '&' || c == ')' {
				break
			}
			j++
		}
	}
	delim := src[start:j]
	if len(delim) == 0 {
		return nil, i, false
	}
	return delim, j, true
}

func consumeShellHeredoc(src []byte, i int, delim []byte) int {
	n := len(src)
	for i < n {
		lineStart := i
		lineEnd := i
		for lineEnd < n && src[lineEnd] != '\n' {
			lineEnd++
		}
		line := bytes.TrimRight(src[lineStart:lineEnd], "\r")
		line = bytes.TrimLeft(line, "\t")
		if bytes.Equal(line, delim) {
			if lineEnd < n {
				return lineEnd + 1
			}
			return lineEnd
		}
		if lineEnd >= n {
			return n
		}
		i = lineEnd + 1
	}
	return n
}

func tryScanElixirDoc(src []byte, i int) (int, bool) {
	prefixes := [][]byte{[]byte("@moduledoc"), []byte("@typedoc"), []byte("@doc")}
	var matched []byte
	for _, p := range prefixes {
		if bytes.HasPrefix(src[i:], p) {
			after := i + len(p)
			if after < len(src) && (src[after] == ' ' || src[after] == '\t') {
				matched = p
				break
			}
		}
	}
	if matched == nil {
		return i, false
	}
	n := len(src)
	j := i + len(matched)
	for j < n && (src[j] == ' ' || src[j] == '\t') {
		j++
	}
	// @doc false
	if bytes.HasPrefix(src[j:], []byte("false")) {
		end := j + 5
		if end == n || isWS(src[end]) {
			return end, true
		}
	}
	// @doc """ ... """ or @doc ~S""" ... """
	if j+1 < n && src[j] == '~' && (src[j+1] == 'S' || src[j+1] == 's') {
		j += 2
	}
	if j+2 < n && src[j] == '"' && src[j+1] == '"' && src[j+2] == '"' {
		j += 3
		for j < n {
			if src[j] == '\\' {
				j += 2
				continue
			}
			if j+2 < n && src[j] == '"' && src[j+1] == '"' && src[j+2] == '"' {
				return j + 3, true
			}
			j++
		}
		return n, true
	}
	if j < n && src[j] == '"' {
		return scanQuotedString(src, j, '"'), true
	}
	return i, false
}
