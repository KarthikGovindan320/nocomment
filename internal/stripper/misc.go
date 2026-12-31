package stripper

func makeSemiStripper(lang string) func([]byte, Options) Result {
	return func(src []byte, opts Options) Result {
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
			if c == '"' {
				i = scanQuotedString(src, i, '"')
				continue
			}
			// Escaped char literal like \; or #\;
			if c == '\\' && i+1 < n {
				i += 2
				continue
			}
			if c == ';' {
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
			i++
		}
		return ApplyRemovals(src, spans, lang, opts)
	}
}

func makePercentStripper(lang string) func([]byte, Options) Result {
	return func(src []byte, opts Options) Result {
		n := len(src)
		var spans []RemovalSpan
		i := 0
		for i < n {
			c := src[i]
			if c == '"' {
				i = scanQuotedString(src, i, '"')
				continue
			}
			if c == '\'' {
				i = scanQuotedString(src, i, '\'')
				continue
			}
			if c == '\\' && i+1 < n {
				i += 2
				continue
			}
			if c == '%' {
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
			i++
		}
		return ApplyRemovals(src, spans, lang, opts)
	}
}

func makeParenStarStripper(lang string) func([]byte, Options) Result {
	return func(src []byte, opts Options) Result {
		n := len(src)
		var spans []RemovalSpan
		i := 0
		for i < n {
			c := src[i]
			if c == '"' {
				i = scanQuotedString(src, i, '"')
				continue
			}
			if c == '(' && i+1 < n && src[i+1] == '*' {
				start := i
				i += 2
				depth := 1
				for i < n && depth > 0 {
					if src[i] == '"' {
						i = scanQuotedString(src, i, '"')
						continue
					}
					if src[i] == '(' && i+1 < n && src[i+1] == '*' {
						depth++
						i += 2
						continue
					}
					if src[i] == '*' && i+1 < n && src[i+1] == ')' {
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
			i++
		}
		return ApplyRemovals(src, spans, lang, opts)
	}
}
