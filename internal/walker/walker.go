package walker

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/KarthikGovindan320/nocomment/internal/diff"
	"github.com/KarthikGovindan320/nocomment/internal/docs"
	"github.com/KarthikGovindan320/nocomment/internal/ignore"
	"github.com/KarthikGovindan320/nocomment/internal/roundtrip"
	"github.com/KarthikGovindan320/nocomment/internal/stripper"
)

type WriteMode int

const (
	WriteDryRun WriteMode = iota
	WriteInPlace
	WriteOutDir
	WriteCheck
)

type Config struct {
	Target             string
	Mode               WriteMode
	OutDir             string
	DocsMode           docs.Mode
	DocsDir            string
	DocsClassifier     *docs.Classifier
	PruneEmptyDirs     bool
	UseGitignore       bool
	DefaultIgnores     bool
	Includes           []string
	Excludes           []string
	StripOpts          stripper.Options
	RoundTrip          roundtrip.Options
	DecompileArtifacts bool
	ShowDiff           bool
}

type FileAction string

const (
	ActionModified   FileAction = "modified"
	ActionUnchanged  FileAction = "unchanged"
	ActionDocRemove  FileAction = "doc_removed"
	ActionDocMove    FileAction = "doc_moved"
	ActionDocKeep    FileAction = "doc_kept"
	ActionDecompiled FileAction = "decompiled"
	ActionCopied     FileAction = "copied"
	ActionSkipped    FileAction = "skipped"
)

type FileEntry struct {
	Path                  string     `json:"path"`
	Action                FileAction `json:"action"`
	Language              string     `json:"language,omitempty"`
	Method                string     `json:"method,omitempty"`
	FallbackReason        string     `json:"fallback_reason,omitempty"`
	DocCategory           string     `json:"doc_category,omitempty"`
	Destination           string     `json:"destination,omitempty"`
	CommentsRemoved       int        `json:"comments_removed,omitempty"`
	DocstringsRemoved     int        `json:"docstrings_removed,omitempty"`
	InvisibleCharsRemoved int        `json:"invisible_chars_removed,omitempty"`
	BytesRemoved          int        `json:"bytes_removed,omitempty"`
	SkipReason            string     `json:"skip_reason,omitempty"`
	Diff                  string     `json:"diff,omitempty"`
}

type Report struct {
	Target                string      `json:"target"`
	Mode                  string      `json:"mode"`
	OutDir                string      `json:"out_dir,omitempty"`
	DocsMode              string      `json:"docs_mode"`
	DocsDir               string      `json:"docs_dir,omitempty"`
	FilesScanned          int         `json:"files_scanned"`
	FilesModified         int         `json:"files_modified"`
	FilesRoundTripped     int         `json:"files_roundtripped,omitempty"`
	ArtifactsDecompiled   int         `json:"artifacts_decompiled,omitempty"`
	FilesUnchanged        int         `json:"files_unchanged"`
	FilesSkipped          int         `json:"files_skipped"`
	DocsMatched           int         `json:"docs_matched"`
	DocsRemoved           int         `json:"docs_removed"`
	DocsMoved             int         `json:"docs_moved"`
	CommentsRemoved       int         `json:"comments_removed"`
	DocstringsRemoved     int         `json:"docstrings_removed"`
	InvisibleCharsRemoved int         `json:"invisible_chars_removed,omitempty"`
	BytesRemoved          int         `json:"bytes_removed"`
	EmptyDirsPruned       int         `json:"empty_dirs_pruned"`
	Entries               []FileEntry `json:"entries"`
	VisitOrder            []string    `json:"-"`
}

func (r *Report) HasChanges() bool {
	return r.FilesModified > 0 || r.DocsRemoved > 0 || r.DocsMoved > 0 || r.ArtifactsDecompiled > 0
}

func Run(cfg Config) (*Report, error) {
	targetAbs, err := filepath.Abs(cfg.Target)
	if err != nil {
		return nil, fmt.Errorf("resolve target %q: %w", cfg.Target, err)
	}
	info, err := os.Lstat(targetAbs)
	if err != nil {
		return nil, fmt.Errorf("stat target %q: %w", cfg.Target, err)
	}

	var outAbs, docsAbs string
	if cfg.Mode == WriteOutDir {
		if cfg.OutDir == "" {
			return nil, fmt.Errorf("--out directory cannot be empty")
		}
		outAbs, err = filepath.Abs(cfg.OutDir)
		if err != nil {
			return nil, fmt.Errorf("resolve --out %q: %w", cfg.OutDir, err)
		}
		if outAbs == targetAbs {
			return nil, fmt.Errorf("--out directory cannot be the same as target (use --in-place instead)")
		}
		if info.IsDir() && isSubPath(targetAbs, outAbs) {
			return nil, fmt.Errorf("--out directory %q cannot be inside target %q", cfg.OutDir, cfg.Target)
		}
	}

	if cfg.DocsMode == docs.ModeMove {
		docsDir := cfg.DocsDir
		if docsDir == "" {
			if cfg.Mode == WriteOutDir {
				docsDir = outAbs + ".docs"
			} else {
				docsDir = targetAbs + ".docs"
			}
		}
		docsAbs, err = filepath.Abs(docsDir)
		if err != nil {
			return nil, fmt.Errorf("resolve --docs-dir %q: %w", docsDir, err)
		}
		if info.IsDir() && isSubPath(targetAbs, docsAbs) {
			return nil, fmt.Errorf("--docs-dir %q cannot be inside target %q", docsDir, cfg.Target)
		}
	}

	if cfg.DocsClassifier == nil {
		cfg.DocsClassifier, err = docs.NewClassifier(nil, nil)
		if err != nil {
			return nil, err
		}
	}

	report := &Report{
		Target:   cfg.Target,
		Mode:     modeName(cfg.Mode),
		OutDir:   cfg.OutDir,
		DocsMode: cfg.DocsMode.String(),
		DocsDir:  docsAbs,
	}

	rootMatcher := ignore.NewMatcher(cfg.DefaultIgnores, cfg.Includes, cfg.Excludes)

	// Single-file target support
	if !info.IsDir() {
		rel := filepath.Base(targetAbs)
		err := processFile(cfg, targetAbs, rel, info.Mode(), rootMatcher, outAbs, docsAbs, report)
		return report, err
	}

	if err := walkDFS(cfg, targetAbs, targetAbs, "", rootMatcher, outAbs, docsAbs, report); err != nil {
		return report, err
	}

	return report, nil
}

// walkDFS performs an explicit deterministic depth-first search through the directory tree.
func walkDFS(
	cfg Config,
	rootAbs string,
	dirAbs string,
	relDir string,
	matcher *ignore.Matcher,
	outAbs string,
	docsAbs string,
	report *Report,
) error {
	dirMatcher := matcher.Clone()
	if cfg.UseGitignore {
		dirMatcher.LoadGitignore(dirAbs, filepath.ToSlash(relDir))
	}

	entries, err := os.ReadDir(dirAbs)
	if err != nil {
		return fmt.Errorf("read dir %q: %w", dirAbs, err)
	}

	sort.Slice(entries, func(i, j int) bool {
		return entries[i].Name() < entries[j].Name()
	})

	for _, entry := range entries {
		name := entry.Name()
		childAbs := filepath.Join(dirAbs, name)
		childRel := name
		if relDir != "" {
			childRel = filepath.Join(relDir, name)
		}
		childRelSlash := filepath.ToSlash(childRel)

		// Do not follow symlinks to prevent loops or escaping the target repo.
		if entry.Type()&os.ModeSymlink != 0 {
			report.FilesSkipped++
			report.Entries = append(report.Entries, FileEntry{
				Path:       childRelSlash,
				Action:     ActionSkipped,
				SkipReason: "symlink",
			})
			continue
		}

		isDir := entry.IsDir()
		if dirMatcher.IsIgnored(childRelSlash, isDir) {
			continue
		}

		if isDir {
			// Depth-first recursion into child directory before visiting next sibling.
			if err := walkDFS(cfg, rootAbs, childAbs, childRel, dirMatcher, outAbs, docsAbs, report); err != nil {
				return err
			}
			if cfg.PruneEmptyDirs && (cfg.Mode == WriteInPlace || cfg.Mode == WriteOutDir) {
				targetCheckDir := childAbs
				if cfg.Mode == WriteOutDir {
					targetCheckDir = filepath.Join(outAbs, childRel)
				}
				if removed, _ := removeDirIfEmpty(targetCheckDir); removed {
					report.EmptyDirsPruned++
				}
			}
			continue
		}

		info, err := entry.Info()
		if err != nil {
			return fmt.Errorf("stat %q: %w", childAbs, err)
		}
		if !info.Mode().IsRegular() {
			report.FilesSkipped++
			report.Entries = append(report.Entries, FileEntry{
				Path:       childRelSlash,
				Action:     ActionSkipped,
				SkipReason: "non-regular file",
			})
			continue
		}

		if err := processFile(cfg, childAbs, childRel, info.Mode(), dirMatcher, outAbs, docsAbs, report); err != nil {
			return err
		}
	}

	return nil
}

func processFile(
	cfg Config,
	srcAbs string,
	relPath string,
	perm os.FileMode,
	matcher *ignore.Matcher,
	outAbs string,
	docsAbs string,
	report *Report,
) error {
	relSlash := filepath.ToSlash(relPath)
	report.FilesScanned++
	report.VisitOrder = append(report.VisitOrder, relSlash)

	// 1. Check docs / prose / report / agent-instruction classification first.
	if matched, category := cfg.DocsClassifier.Match(relSlash); matched {
		report.DocsMatched++
		switch cfg.DocsMode {
		case docs.ModeRemove:
			report.DocsRemoved++
			if cfg.Mode == WriteInPlace {
				if err := os.Remove(srcAbs); err != nil {
					return fmt.Errorf("remove doc %q: %w", srcAbs, err)
				}
			}
			// In WriteOutDir mode, simply omit the file from outAbs.
			report.Entries = append(report.Entries, FileEntry{
				Path:        relSlash,
				Action:      ActionDocRemove,
				DocCategory: category,
			})
			return nil

		case docs.ModeMove:
			report.DocsMoved++
			destAbs := filepath.Join(docsAbs, relPath)
			if cfg.Mode == WriteInPlace {
				if err := moveFile(srcAbs, destAbs, perm); err != nil {
					return fmt.Errorf("move doc %q -> %q: %w", srcAbs, destAbs, err)
				}
			} else if cfg.Mode == WriteOutDir {
				// In --out mode, never mutate source; copy doc into quarantine dir and omit from outDir.
				if err := copyFile(srcAbs, destAbs, perm); err != nil {
					return fmt.Errorf("copy doc %q -> %q: %w", srcAbs, destAbs, err)
				}
			}
			report.Entries = append(report.Entries, FileEntry{
				Path:        relSlash,
				Action:      ActionDocMove,
				DocCategory: category,
				Destination: destAbs,
			})
			return nil

		case docs.ModeKeep:
			if cfg.Mode == WriteOutDir {
				if err := copyFile(srcAbs, filepath.Join(outAbs, relPath), perm); err != nil {
					return err
				}
			}
			report.Entries = append(report.Entries, FileEntry{
				Path:        relSlash,
				Action:      ActionDocKeep,
				DocCategory: category,
			})
			return nil
		}
	}

	// 1b. Compiled bytecode artifact decompilation (.class, .pyc) when --decompile-artifacts is enabled.
	if cfg.DecompileArtifacts {
		if artKind, ok := roundtrip.IsCompiledArtifact(relPath); ok {
			outBytes, suffix, backend, err := roundtrip.DecompileArtifact(srcAbs, artKind, cfg.RoundTrip)
			if err != nil {
				if cfg.RoundTrip.Strict {
					return fmt.Errorf("decompile %q: %w", relSlash, err)
				}
				report.FilesSkipped++
				report.Entries = append(report.Entries, FileEntry{
					Path:       relSlash,
					Action:     ActionSkipped,
					SkipReason: err.Error(),
				})
				return nil
			}
			invis := 0
			if cfg.StripOpts.SanitizeUnicode {
				outBytes, invis = stripper.SanitizeUnicode(outBytes)
			}
			baseNoExt := strings.TrimSuffix(relPath, filepath.Ext(relPath))
			outRel := baseNoExt + suffix
			var dest string
			if cfg.Mode == WriteOutDir {
				dest = filepath.Join(outAbs, outRel)
				if err := writeFilePreservePerm(dest, outBytes, 0o644); err != nil {
					return fmt.Errorf("write decompiled %q: %w", dest, err)
				}
			}
			report.ArtifactsDecompiled++
			report.InvisibleCharsRemoved += invis
			report.Entries = append(report.Entries, FileEntry{
				Path:                  relSlash,
				Action:                ActionDecompiled,
				Method:                backend,
				Destination:           filepath.ToSlash(outRel),
				InvisibleCharsRemoved: invis,
			})
			return nil
		}
	}

	// 2. Include filter check (applies to code files).
	if !matcher.MatchesInclude(relSlash) {
		if cfg.Mode == WriteOutDir {
			if err := copyFile(srcAbs, filepath.Join(outAbs, relPath), perm); err != nil {
				return err
			}
		}
		report.FilesSkipped++
		report.Entries = append(report.Entries, FileEntry{
			Path:       relSlash,
			Action:     ActionSkipped,
			SkipReason: "not matched by --include",
		})
		return nil
	}

	// 3. Language lookup (with shebang fallback for extensionless scripts).
	lang := stripper.Lookup(relPath)
	var data []byte
	var err error
	if lang == nil && filepath.Ext(relPath) == "" {
		data, err = os.ReadFile(srcAbs)
		if err != nil {
			return fmt.Errorf("read %q: %w", srcAbs, err)
		}
		if !stripper.IsBinary(data) {
			lang = stripper.LookupByShebang(data)
		}
	}
	if lang == nil {
		if cfg.Mode == WriteOutDir {
			if data != nil {
				if err := writeFilePreservePerm(filepath.Join(outAbs, relPath), data, perm); err != nil {
					return err
				}
			} else if err := copyFile(srcAbs, filepath.Join(outAbs, relPath), perm); err != nil {
				return err
			}
			report.Entries = append(report.Entries, FileEntry{
				Path:   relSlash,
				Action: ActionCopied,
			})
			return nil
		}
		report.FilesSkipped++
		report.Entries = append(report.Entries, FileEntry{
			Path:       relSlash,
			Action:     ActionSkipped,
			SkipReason: "unsupported language",
		})
		return nil
	}

	// 4. Read file & check for binary data.
	if data == nil {
		data, err = os.ReadFile(srcAbs)
		if err != nil {
			return fmt.Errorf("read %q: %w", srcAbs, err)
		}
	}
	if stripper.IsBinary(data) {
		if cfg.Mode == WriteOutDir {
			if err := writeFilePreservePerm(filepath.Join(outAbs, relPath), data, perm); err != nil {
				return err
			}
		}
		report.FilesSkipped++
		report.Entries = append(report.Entries, FileEntry{
			Path:       relSlash,
			Action:     ActionSkipped,
			SkipReason: "binary",
		})
		return nil
	}

	// 5. Strip comments & docstrings (via compile/AST round-trip if enabled, otherwise static lexer).
	var res stripper.Result
	method := "static"
	var fallbackReason string
	usedRoundTrip := false

	if cfg.RoundTrip.Enabled {
		rtOpts := cfg.RoundTrip
		rtOpts.KeepDocstrings = cfg.StripOpts.KeepDocstrings
		rtOpts.StripShebangs = cfg.StripOpts.StripShebangs
		rtRes, attempted, rtErr := roundtrip.Try(relPath, lang.Name, data, rtOpts)
		if attempted && rtErr == nil {
			out := rtRes.Output
			invis := 0
			if cfg.StripOpts.SanitizeUnicode {
				out, invis = stripper.SanitizeUnicode(out)
			}
			bytesRemoved := len(data) - len(out)
			if bytesRemoved < 0 {
				bytesRemoved = 0
			}
			res = stripper.Result{
				Output:                out,
				InvisibleCharsRemoved: invis,
				BytesRemoved:          bytesRemoved,
				Changed:               !bytes.Equal(data, out),
				Language:              lang.Name,
			}
			method = rtRes.Backend
			usedRoundTrip = true
		} else if attempted && rtErr != nil {
			if cfg.RoundTrip.Strict {
				return fmt.Errorf("round-trip %q (%s): %w", relSlash, lang.Name, rtErr)
			}
			fallbackReason = rtErr.Error()
		}
	}

	if !usedRoundTrip {
		res = lang.Strip(data, cfg.StripOpts)
	} else {
		report.FilesRoundTripped++
	}

	if !res.Changed {
		report.FilesUnchanged++
		if cfg.Mode == WriteOutDir {
			if err := writeFilePreservePerm(filepath.Join(outAbs, relPath), data, perm); err != nil {
				return err
			}
		}
		report.Entries = append(report.Entries, FileEntry{
			Path:           relSlash,
			Action:         ActionUnchanged,
			Language:       res.Language,
			Method:         method,
			FallbackReason: fallbackReason,
		})
		return nil
	}

	report.FilesModified++
	report.CommentsRemoved += res.CommentsRemoved
	report.DocstringsRemoved += res.DocstringsRemoved
	report.InvisibleCharsRemoved += res.InvisibleCharsRemoved
	report.BytesRemoved += res.BytesRemoved

	var diffText string
	if cfg.ShowDiff {
		diffText = diff.Unified(relSlash, data, res.Output)
	}

	switch cfg.Mode {
	case WriteInPlace:
		if err := writeFilePreservePerm(srcAbs, res.Output, perm); err != nil {
			return fmt.Errorf("write %q: %w", srcAbs, err)
		}
	case WriteOutDir:
		dest := filepath.Join(outAbs, relPath)
		if err := writeFilePreservePerm(dest, res.Output, perm); err != nil {
			return fmt.Errorf("write %q: %w", dest, err)
		}
	}

	report.Entries = append(report.Entries, FileEntry{
		Path:                  relSlash,
		Action:                ActionModified,
		Language:              res.Language,
		Method:                method,
		FallbackReason:        fallbackReason,
		CommentsRemoved:       res.CommentsRemoved,
		DocstringsRemoved:     res.DocstringsRemoved,
		InvisibleCharsRemoved: res.InvisibleCharsRemoved,
		BytesRemoved:          res.BytesRemoved,
		Diff:                  diffText,
	})
	return nil
}

func writeFilePreservePerm(dest string, data []byte, perm os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	return os.WriteFile(dest, data, perm.Perm())
}

func copyFile(src, dest string, perm os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm.Perm())
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func moveFile(src, dest string, perm os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	if err := os.Rename(src, dest); err == nil {
		return nil
	}
	// Cross-device fallback: copy then remove.
	if err := copyFile(src, dest, perm); err != nil {
		return err
	}
	return os.Remove(src)
}

func removeDirIfEmpty(dir string) (bool, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false, err
	}
	if len(entries) == 0 {
		if err := os.Remove(dir); err == nil {
			return true, nil
		}
	}
	return false, nil
}

func isSubPath(parent, child string) bool {
	rel, err := filepath.Rel(parent, child)
	if err != nil {
		return false
	}
	return rel == "." || (!strings.HasPrefix(rel, ".."+string(filepath.Separator)) && rel != "..")
}

func modeName(m WriteMode) string {
	switch m {
	case WriteDryRun:
		return "dry-run"
	case WriteInPlace:
		return "in-place"
	case WriteOutDir:
		return "out"
	case WriteCheck:
		return "check"
	default:
		return "unknown"
	}
}
