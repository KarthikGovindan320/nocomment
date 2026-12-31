package ignore

import (
	"bufio"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

var AlwaysIgnoredDirs = map[string]bool{
	".git": true,
	".hg":  true,
	".svn": true,
}

var DefaultIgnoredDirs = map[string]bool{
	"node_modules":   true,
	"vendor":         true,
	"target":         true,
	"dist":           true,
	"build":          true,
	"__pycache__":    true,
	".venv":          true,
	"venv":           true,
	".tox":           true,
	".mypy_cache":    true,
	".pytest_cache":  true,
	".ruff_cache":    true,
	".next":          true,
	".nuxt":          true,
	".svelte-kit":    true,
	".cache":         true,
	".gradle":        true,
	".idea":          true,
	".vscode":        true,
	"coverage":       true,
	".terraform":     true,
}

type rule struct {
	baseDir  string // relative slash path from root where .gitignore lives ("" for root)
	negated  bool
	dirOnly  bool
	anchored bool
	re       *regexp.Regexp
}

type Matcher struct {
	rules           []rule
	defaultIgnores  bool
	excludePatterns []*regexp.Regexp
	includePatterns []*regexp.Regexp
}

func NewMatcher(useDefaultIgnores bool, includes, excludes []string) *Matcher {
	m := &Matcher{
		defaultIgnores: useDefaultIgnores,
	}
	for _, pat := range excludes {
		if re := compileGlob(pat, false); re != nil {
			m.excludePatterns = append(m.excludePatterns, re)
		}
	}
	for _, pat := range includes {
		if re := compileGlob(pat, false); re != nil {
			m.includePatterns = append(m.includePatterns, re)
		}
	}
	return m
}

// Clone returns a shallow-copied Matcher with its own rule slice so DFS recursion
// can push scoped .gitignore rules cleanly without leaking to sibling branches.
func (m *Matcher) Clone() *Matcher {
	rulesCopy := make([]rule, len(m.rules))
	copy(rulesCopy, m.rules)
	return &Matcher{
		rules:           rulesCopy,
		defaultIgnores:  m.defaultIgnores,
		excludePatterns: m.excludePatterns,
		includePatterns: m.includePatterns,
	}
}

func (m *Matcher) LoadGitignore(dirAbsPath, relSlashDir string) {
	giPath := filepath.Join(dirAbsPath, ".gitignore")
	f, err := os.Open(giPath)
	if err != nil {
		return
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimRight(scanner.Text(), "\r")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		// Trim unescaped trailing spaces
		line = trimTrailingUnescapedSpaces(line)
		if line == "" {
			continue
		}

		negated := false
		if strings.HasPrefix(line, "!") {
			negated = true
			line = line[1:]
		} else if strings.HasPrefix(line, `\#`) || strings.HasPrefix(line, `\!`) {
			line = line[1:]
		}
		if line == "" {
			continue
		}

		dirOnly := false
		if strings.HasSuffix(line, "/") {
			dirOnly = true
			line = strings.TrimSuffix(line, "/")
		}
		if line == "" {
			continue
		}

		anchored := strings.HasPrefix(line, "/") || strings.Contains(line, "/")
		line = strings.TrimPrefix(line, "/")

		re := compileGlob(line, anchored)
		if re == nil {
			continue
		}
		m.rules = append(m.rules, rule{
			baseDir:  relSlashDir,
			negated:  negated,
			dirOnly:  dirOnly,
			anchored: anchored,
			re:       re,
		})
	}
}

func (m *Matcher) IsIgnored(relSlashPath string, isDir bool) bool {
	base := path.Base(relSlashPath)
	if isDir && AlwaysIgnoredDirs[base] {
		return true
	}
	if isDir && m.defaultIgnores && DefaultIgnoredDirs[base] {
		return true
	}

	for _, re := range m.excludePatterns {
		if re.MatchString(relSlashPath) || re.MatchString(base) {
			return true
		}
	}

	ignored := false
	for _, r := range m.rules {
		if r.dirOnly && !isDir {
			continue
		}
		target := relSlashPath
		if r.baseDir != "" {
			prefix := r.baseDir + "/"
			if !strings.HasPrefix(relSlashPath, prefix) {
				continue
			}
			target = strings.TrimPrefix(relSlashPath, prefix)
		}
		matched := false
		if r.anchored {
			matched = r.re.MatchString(target)
		} else {
			matched = r.re.MatchString(path.Base(target)) || r.re.MatchString(target)
		}
		if matched {
			ignored = !r.negated
		}
	}
	return ignored
}

func (m *Matcher) MatchesInclude(relSlashPath string) bool {
	if len(m.includePatterns) == 0 {
		return true
	}
	base := path.Base(relSlashPath)
	for _, re := range m.includePatterns {
		if re.MatchString(relSlashPath) || re.MatchString(base) {
			return true
		}
	}
	return false
}

func trimTrailingUnescapedSpaces(s string) string {
	for len(s) > 0 && s[len(s)-1] == ' ' {
		if len(s) >= 2 && s[len(s)-2] == '\\' {
			return s[:len(s)-2] + " "
		}
		s = s[:len(s)-1]
	}
	return s
}

func compileGlob(glob string, anchored bool) *regexp.Regexp {
	var b strings.Builder
	b.WriteString("^")
	if !anchored && strings.Contains(glob, "/") {
		b.WriteString("(?:.*/)?")
	}
	n := len(glob)
	for i := 0; i < n; i++ {
		c := glob[i]
		switch c {
		case '*':
			if i+1 < n && glob[i+1] == '*' {
				if i+2 < n && glob[i+2] == '/' {
					b.WriteString("(?:.*/)?")
					i += 2
				} else {
					b.WriteString(".*")
					i++
				}
			} else {
				b.WriteString("[^/]*")
			}
		case '?':
			b.WriteString("[^/]")
		case '[':
			j := i + 1
			if j < n && (glob[j] == '!' || glob[j] == '^') {
				j++
			}
			for j < n && glob[j] != ']' {
				j++
			}
			if j < n {
				cls := glob[i+1 : j]
				if strings.HasPrefix(cls, "!") {
					cls = "^" + cls[1:]
				}
				b.WriteByte('[')
				b.WriteString(cls)
				b.WriteByte(']')
				i = j
			} else {
				b.WriteString(`\[`)
			}
		case '.', '+', '(', ')', '|', '^', '$', '{', '}', '\\':
			b.WriteByte('\\')
			b.WriteByte(c)
		default:
			b.WriteByte(c)
		}
	}
	b.WriteString("$")
	re, err := regexp.Compile(b.String())
	if err != nil {
		return nil
	}
	return re
}
