package docs

import (
	"fmt"
	"path/filepath"
	"strings"
)

type Mode int

const (
	ModeKeep Mode = iota
	ModeRemove
	ModeMove
)

func (m Mode) String() string {
	switch m {
	case ModeKeep:
		return "keep"
	case ModeRemove:
		return "remove"
	case ModeMove:
		return "move"
	default:
		return "unknown"
	}
}

func ParseMode(s string) (Mode, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "keep":
		return ModeKeep, nil
	case "remove", "delete", "rm":
		return ModeRemove, nil
	case "move", "quarantine", "mv":
		return ModeMove, nil
	default:
		return ModeKeep, fmt.Errorf("invalid --docs mode %q (expected keep, remove, or move)", s)
	}
}

var groupExtensions = map[string][]string{
	"markdown": {".md", ".mdx", ".markdown", ".mdown", ".mkd", ".rst", ".adoc", ".asciidoc", ".org"},
	"reports":  {".pdf", ".doc", ".docx", ".rtf", ".odt", ".ppt", ".pptx", ".odp", ".epub"},
	"text":     {".txt"},
	"agent":    {".mdc"},
}

var agentFilenames = map[string]bool{
	"claude.md":               true,
	"agents.md":               true,
	"gemini.md":               true,
	"cursor.md":               true,
	"copilot.md":              true,
	"copilot-instructions.md": true,
	"skill.md":                true,
	"prompt.md":               true,
	"system.md":               true,
	".cursorrules":            true,
	".windsurfrules":          true,
	".clinerules":             true,
	".roorules":               true,
	".aider.conf.yml":         true,
}

var agentPathContains = []string{
	".cursor/rules/",
	".claude/",
	".windsurf/rules/",
	".github/copilot-instructions.md",
}

type Classifier struct {
	exts         map[string]bool
	matchAgent   bool
	customExtSet bool
}

func DefaultGroups() []string {
	return []string{"markdown", "reports", "agent"}
}

func NewClassifier(groups []string, customExts []string) (*Classifier, error) {
	c := &Classifier{
		exts: make(map[string]bool),
	}

	if len(customExts) > 0 {
		c.customExtSet = true
		for _, raw := range customExts {
			e := strings.ToLower(strings.TrimSpace(raw))
			if e == "" {
				continue
			}
			if !strings.HasPrefix(e, ".") {
				e = "." + e
			}
			c.exts[e] = true
		}
		return c, nil
	}

	if len(groups) == 0 {
		groups = DefaultGroups()
	}
	for _, g := range groups {
		key := strings.ToLower(strings.TrimSpace(g))
		if key == "" {
			continue
		}
		if key == "all" {
			for _, exts := range groupExtensions {
				for _, e := range exts {
					c.exts[e] = true
				}
			}
			c.matchAgent = true
			continue
		}
		exts, ok := groupExtensions[key]
		if !ok {
			return nil, fmt.Errorf("unknown doc group %q (expected markdown, reports, agent, text, or all)", g)
		}
		for _, e := range exts {
			c.exts[e] = true
		}
		if key == "agent" {
			c.matchAgent = true
		}
	}
	return c, nil
}

// Match returns (matched, category) for a file's relative POSIX path.
func (c *Classifier) Match(relSlashPath string) (bool, string) {
	lowerPath := strings.ToLower(relSlashPath)
	base := strings.ToLower(filepath.Base(relSlashPath))

	if c.matchAgent {
		if agentFilenames[base] {
			return true, "agent"
		}
		for _, frag := range agentPathContains {
			if strings.Contains(lowerPath, frag) {
				return true, "agent"
			}
		}
	}

	ext := strings.ToLower(filepath.Ext(base))
	if ext != "" && c.exts[ext] {
		// Never accidentally treat CMakeLists.txt as a prose doc file!
		if base == "cmakelists.txt" || base == "requirements.txt" || base == "constraints.txt" || base == "robots.txt" {
			return false, ""
		}
		if c.customExtSet {
			return true, "doc"
		}
		for _, e := range groupExtensions["reports"] {
			if ext == e {
				return true, "report"
			}
		}
		for _, e := range groupExtensions["markdown"] {
			if ext == e {
				return true, "markdown"
			}
		}
		return true, "text"
	}

	return false, ""
}
