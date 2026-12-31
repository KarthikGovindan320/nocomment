package stripper

import "bytes"

type dashConfig struct {
	blockSlashStar  bool
	sqlDollarQuote  bool
	luaLongBrackets bool
	haskellNested   bool
}

func makeDashStripper(lang string, cfg dashConfig) func([]byte, Options) Result {
	return func(src []byte, opts Options) Result {
		spans := scanDash(src, cfg, opts)
		return ApplyRemovals(src, spans, lang, opts)
	}
}

func scanDash(src []byte, cfg dashConfig, opts Options) []RemovalSpan {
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

	for i < n {
		c := src[i]

		// Lua long bracket comment --[=[ ... ]=] or line comment --
		if c == '-' && i+1 < n && src[i+1] == '-' {
			// In Haskell, `--` followed immediately by another symbol like `-->` or `--|` is an operator unless
			// it's `---...` or `-- ` or `--\n` or `--|` (Haddock). Actually Haddock `-- |` or `-- ^` is a doc comment!
			// Any `--` followed by non-symbol or `-` is a Haskell comment.
			if cfg.luaLongBrackets && i+2 < n && src[i+2] == '[' {
				if end, ok := tryScanLuaBracket(src, i+2); ok {
					if !ShouldKeepComment(string(src[i:end]), opts) {
						spans = append(spans, RemovalSpan{Start: i, End: end, Kind: SpanComment})
					}
					i = end
					continue
				}
			}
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

		// SQL /* ... */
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
			continue
		}

		// Haskell nested {- ... -}
		if cfg.haskellNested && c == '{' && i+1 < n && src[i+1] == '-' {
			start := i
			i += 2
			depth := 1
			for i < n && depth > 0 {
				if src[i] == '{' && i+1 < n && src[i+1] == '-' {
					depth++
					i += 2
					continue
				}
				if src[i] == '-' && i+1 < n && src[i+1] == '}' {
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

		// Lua long bracket string [=[ ... ]=]
		if cfg.luaLongBrackets && c == '[' {
			if end, ok := tryScanLuaBracket(src, i); ok {
				i = end
				continue
			}
		}

		// PostgreSQL dollar-quoted string $$...$$ or $tag$...$tag$
		if cfg.sqlDollarQuote && c == '$' {
			if end, ok := tryScanSQLDollarString(src, i); ok {
				i = end
				continue
			}
		}

		// Strings
		if c == '\'' {
			if cfg.sqlDollarQuote {
				// SQL single-quoted string with '' escape
				i++
				for i < n {
					if src[i] == '\'' {
						if i+1 < n && src[i+1] == '\'' {
							i += 2
							continue
						}
						i++
						break
					}
					i++
				}
			} else {
				i = scanQuotedString(src, i, '\'')
			}
			continue
		}
		if c == '"' {
			i = scanQuotedString(src, i, '"')
			continue
		}

		i++
	}

	return spans
}

func tryScanLuaBracket(src []byte, i int) (int, bool) {
	n := len(src)
	if i >= n || src[i] != '[' {
		return i, false
	}
	j := i + 1
	eqs := 0
	for j < n && src[j] == '=' {
		eqs++
		j++
	}
	if j >= n || src[j] != '[' {
		return i, false
	}
	j++
	closing := make([]byte, 0, eqs+2)
	closing = append(closing, ']')
	for k := 0; k < eqs; k++ {
		closing = append(closing, '=')
	}
	closing = append(closing, ']')
	idx := bytes.Index(src[j:], closing)
	if idx == -1 {
		return n, true
	}
	return j + idx + len(closing), true
}

func tryScanSQLDollarString(src []byte, i int) (int, bool) {
	n := len(src)
	j := i + 1
	for j < n && src[j] != '$' && isIdentOrDigit(src[j]) {
		j++
	}
	if j >= n || src[j] != '$' {
		return i, false
	}
	tag := src[i : j+1]
	j++
	idx := bytes.Index(src[j:], tag)
	if idx == -1 {
		return n, true
	}
	return j + idx + len(tag), true
}
