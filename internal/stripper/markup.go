package stripper

import (
	"bytes"
	"strings"
)

func makeMarkupStripper(lang string, stripEmbedded, astroFrontmatter bool) func([]byte, Options) Result {
	return func(src []byte, opts Options) Result {
		spans := scanMarkup(src, stripEmbedded, astroFrontmatter, opts)
		return ApplyRemovals(src, spans, lang, opts)
	}
}

func scanMarkup(src []byte, stripEmbedded, astroFrontmatter bool, opts Options) []RemovalSpan {
	n := len(src)
	var spans []RemovalSpan
	i := 0

	jsCfg := cStyleConfig{
		lineSlash:          true,
		blockSlashStar:     true,
		singleQuoteString:  true,
		jsTemplateLiterals: true,
		jsRegexLiterals:    true,
	}
	cssCfg := cStyleConfig{
		blockSlashStar:    true,
		singleQuoteString: true,
		cssURL:            true,
	}

	// Astro frontmatter: leading --- ... --- block containing TypeScript/JavaScript
	if astroFrontmatter && bytes.HasPrefix(src, []byte("---")) {
		firstNL := bytes.IndexByte(src, '\n')
		if firstNL != -1 && isOnlyHorizontalWS(bytes.TrimRight(src[3:firstNL], "\r")) {
			fmStart := firstNL + 1
			j := fmStart
			for j < n {
				lineEnd := j
				for lineEnd < n && src[lineEnd] != '\n' {
					lineEnd++
				}
				trimmed := bytes.TrimRight(src[j:lineEnd], "\r")
				if bytes.HasPrefix(trimmed, []byte("---")) && isOnlyHorizontalWS(trimmed[3:]) {
					subSpans := scanCStyle(src[fmStart:j], jsCfg, opts)
					for _, sp := range subSpans {
						spans = append(spans, RemovalSpan{
							Start: fmStart + sp.Start,
							End:   fmStart + sp.End,
							Kind:  sp.Kind,
						})
					}
					if lineEnd < n {
						i = lineEnd + 1
					} else {
						i = n
					}
					break
				}
				if lineEnd >= n {
					break
				}
				j = lineEnd + 1
			}
		}
	}

	for i < n {
		if src[i] == '<' {
			// HTML/XML comment: <!-- ... -->
			if i+3 < n && src[i+1] == '!' && src[i+2] == '-' && src[i+3] == '-' {
				start := i
				endIdx := bytes.Index(src[i+4:], []byte("-->"))
				if endIdx == -1 {
					i = n
				} else {
					i = i + 4 + endIdx + 3
				}
				if !ShouldKeepComment(string(src[start:i]), opts) {
					spans = append(spans, RemovalSpan{Start: start, End: i, Kind: SpanComment})
				}
				continue
			}

			// CDATA section: <![CDATA[ ... ]]> (leave untouched!)
			if bytes.HasPrefix(src[i:], []byte("<![CDATA[")) {
				endIdx := bytes.Index(src[i+9:], []byte("]]>"))
				if endIdx == -1 {
					i = n
				} else {
					i = i + 9 + endIdx + 3
				}
				continue
			}

			// Embedded <script> / <style> blocks
			if stripEmbedded {
				if tagName, openEnd, ok := matchOpenTag(src, i); ok {
					if tagName == "script" || tagName == "style" {
						closeTag := "</" + tagName
						closePos := indexCaseInsensitive(src[openEnd:], closeTag)
						bodyEnd := n
						if closePos != -1 {
							bodyEnd = openEnd + closePos
						}
						subCfg := jsCfg
						if tagName == "style" {
							subCfg = cssCfg
						}
						subSpans := scanCStyle(src[openEnd:bodyEnd], subCfg, opts)
						for _, sp := range subSpans {
							spans = append(spans, RemovalSpan{
								Start: openEnd + sp.Start,
								End:   openEnd + sp.End,
								Kind:  sp.Kind,
							})
						}
						i = bodyEnd
						continue
					}
					// Skip tag attributes safely (so `<!--` inside attribute quotes isn't touched)
					i = openEnd
					continue
				}
			}
		}
		i++
	}

	return spans
}

func matchOpenTag(src []byte, i int) (string, int, bool) {
	n := len(src)
	j := i + 1
	if j >= n || !isASCIIAlpha(src[j]) {
		return "", i, false
	}
	nameStart := j
	for j < n && (isASCIIAlpha(src[j]) || (src[j] >= '0' && src[j] <= '9') || src[j] == '-' || src[j] == ':') {
		j++
	}
	name := strings.ToLower(string(src[nameStart:j]))
	// Scan to '>' respecting quoted attribute values
	for j < n {
		c := src[j]
		if c == '"' || c == '\'' {
			q := c
			j++
			for j < n && src[j] != q {
				j++
			}
			if j < n {
				j++
			}
			continue
		}
		if c == '>' {
			// Self-closing tag `<script src="..." />` has no body
			if j > i+1 && src[j-1] == '/' {
				return "", j + 1, true
			}
			return name, j + 1, true
		}
		j++
	}
	return "", n, false
}

func indexCaseInsensitive(haystack []byte, needle string) int {
	lower := bytes.ToLower(haystack)
	return bytes.Index(lower, []byte(strings.ToLower(needle)))
}
