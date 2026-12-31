package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"

	"github.com/KarthikGovindan320/nocomment/internal/docs"
	"github.com/KarthikGovindan320/nocomment/internal/roundtrip"
	"github.com/KarthikGovindan320/nocomment/internal/stripper"
	"github.com/KarthikGovindan320/nocomment/internal/walker"
)

var Version = "0.1.0"

type parsedArgs struct {
	targets          []string
	inPlace          bool
	outDir           string
	dryRun           bool
	check            bool
	stdoutMode       bool
	langOverride     string
	keepDocstrings   bool
	keepDirectives   bool
	stripShebangs      bool
	preserveLines      bool
	sanitizeUnicode    bool
	roundTrip          bool
	roundTripStrict    bool
	roundTripLangs     string
	roundTripStatus    bool
	javaDecompiler     string
	javaClasspath      string
	decompileArtifacts bool
	keepPatterns       []string
	docsMode         string
	docsDir          string
	docGroups        string
	docExts          string
	pruneEmptyDirs   bool
	noGitignore      bool
	noDefaultIgnores bool
	includes         []string
	excludes         []string
	showDiff         bool
	jsonOutput       bool
	verbose          bool
	quiet            bool
	listLanguages    bool
	showVersion      bool
	showHelp         bool
}

func Run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	pa, err := parseFlags(args)
	if err != nil {
		fmt.Fprintf(stderr, "nocomment: %v\nRun 'nocomment --help' for usage.\n", err)
		return 2
	}

	if pa.showHelp {
		fmt.Fprint(stdout, helpText)
		return 0
	}
	if pa.showVersion {
		fmt.Fprintf(stdout, "nocomment %s\n", Version)
		return 0
	}
	if pa.listLanguages {
		printLanguages(stdout)
		return 0
	}
	if pa.roundTripStatus {
		printRoundTripStatus(stdout, pa.javaDecompiler, pa.jsonOutput)
		return 0
	}

	rtLangs, err := roundtrip.ParseLangFilter(pa.roundTripLangs)
	if err != nil {
		fmt.Fprintf(stderr, "nocomment: %v\n", err)
		return 2
	}
	rtOpts := roundtrip.Options{
		Enabled:        pa.roundTrip,
		Strict:         pa.roundTripStrict,
		Langs:          rtLangs,
		JavaDecompiler: pa.javaDecompiler,
		JavaClasspath:  pa.javaClasspath,
		KeepDocstrings: pa.keepDocstrings,
		StripShebangs:  pa.stripShebangs,
	}

	stripOpts := stripper.Options{
		KeepDocstrings:  pa.keepDocstrings,
		KeepDirectives:  pa.keepDirectives,
		StripShebangs:   pa.stripShebangs,
		PreserveLines:   pa.preserveLines,
		SanitizeUnicode: pa.sanitizeUnicode,
	}
	for _, rawPat := range pa.keepPatterns {
		re, err := regexp.Compile(rawPat)
		if err != nil {
			fmt.Fprintf(stderr, "nocomment: invalid --keep-pattern %q: %v\n", rawPat, err)
			return 2
		}
		stripOpts.KeepPatterns = append(stripOpts.KeepPatterns, re)
	}

	if pa.stdoutMode {
		return runStdout(pa, stripOpts, rtOpts, stdin, stdout, stderr)
	}

	if len(pa.targets) == 0 {
		fmt.Fprintln(stderr, "nocomment: missing target path. Run 'nocomment --help' for usage.")
		return 2
	}

	// Validate mutually exclusive write modes
	if pa.inPlace && pa.outDir != "" {
		fmt.Fprintln(stderr, "nocomment: --in-place and --out cannot be used together")
		return 2
	}
	if pa.decompileArtifacts && pa.inPlace {
		fmt.Fprintln(stderr, "nocomment: --decompile-artifacts cannot be used with --in-place (use --out <dir> or --dry-run)")
		return 2
	}
	if pa.outDir != "" && len(pa.targets) > 1 {
		fmt.Fprintln(stderr, "nocomment: --out only accepts a single target path")
		return 2
	}

	mode := walker.WriteDryRun
	switch {
	case pa.check:
		mode = walker.WriteCheck
	case pa.dryRun:
		mode = walker.WriteDryRun
	case pa.inPlace:
		mode = walker.WriteInPlace
	case pa.outDir != "":
		mode = walker.WriteOutDir
	}

	docsMode, err := docs.ParseMode(pa.docsMode)
	if err != nil {
		fmt.Fprintf(stderr, "nocomment: %v\n", err)
		return 2
	}

	var groups, customExts []string
	if pa.docGroups != "" {
		groups = splitCSV(pa.docGroups)
	}
	if pa.docExts != "" {
		customExts = splitCSV(pa.docExts)
	}
	classifier, err := docs.NewClassifier(groups, customExts)
	if err != nil {
		fmt.Fprintf(stderr, "nocomment: %v\n", err)
		return 2
	}

	var reports []*walker.Report
	anyChanges := false

	for _, target := range pa.targets {
		rep, err := walker.Run(walker.Config{
			Target:             target,
			Mode:               mode,
			OutDir:             pa.outDir,
			DocsMode:           docsMode,
			DocsDir:            pa.docsDir,
			DocsClassifier:     classifier,
			PruneEmptyDirs:     pa.pruneEmptyDirs,
			UseGitignore:       !pa.noGitignore,
			DefaultIgnores:     !pa.noDefaultIgnores,
			Includes:           pa.includes,
			Excludes:           pa.excludes,
			StripOpts:          stripOpts,
			RoundTrip:          rtOpts,
			DecompileArtifacts: pa.decompileArtifacts,
			ShowDiff:           pa.showDiff,
		})
		if err != nil {
			fmt.Fprintf(stderr, "nocomment: %v\n", err)
			return 1
		}
		if rep.HasChanges() {
			anyChanges = true
		}
		reports = append(reports, rep)
	}

	if pa.jsonOutput {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if len(reports) == 1 {
			_ = enc.Encode(reports[0])
		} else {
			_ = enc.Encode(reports)
		}
	} else if !pa.quiet {
		for idx, rep := range reports {
			if idx > 0 {
				fmt.Fprintln(stdout)
			}
			renderTextReport(stdout, rep, pa.verbose, pa.showDiff, !pa.inPlace && pa.outDir == "" && !pa.check && !pa.dryRun)
		}
	}

	if mode == walker.WriteCheck && anyChanges {
		return 1
	}
	return 0
}

func runStdout(pa parsedArgs, opts stripper.Options, rtOpts roundtrip.Options, stdin io.Reader, stdout, stderr io.Writer) int {
	var data []byte
	var err error
	var filename string

	if len(pa.targets) > 1 {
		fmt.Fprintln(stderr, "nocomment: --stdout accepts at most one file (or stdin)")
		return 2
	}

	if len(pa.targets) == 1 && pa.targets[0] != "-" {
		filename = pa.targets[0]
		data, err = os.ReadFile(filename)
		if err != nil {
			fmt.Fprintf(stderr, "nocomment: %v\n", err)
			return 1
		}
	} else {
		data, err = io.ReadAll(stdin)
		if err != nil {
			fmt.Fprintf(stderr, "nocomment: read stdin: %v\n", err)
			return 1
		}
	}

	var lang *stripper.Language
	if pa.langOverride != "" {
		lang = stripper.LookupByName(pa.langOverride)
		if lang == nil {
			fmt.Fprintf(stderr, "nocomment: unknown language %q (run --languages to see supported languages)\n", pa.langOverride)
			return 2
		}
	} else if filename != "" {
		lang = stripper.Lookup(filename)
	}
	if lang == nil {
		lang = stripper.LookupByShebang(data)
	}

	if lang == nil {
		fmt.Fprintln(stderr, "nocomment: could not detect language; pass --lang <ext> (e.g. --lang py)")
		return 2
	}

	if rtOpts.Enabled {
		rtRes, attempted, rtErr := roundtrip.Try(filename, lang.Name, data, rtOpts)
		if attempted && rtErr == nil {
			out := rtRes.Output
			if opts.SanitizeUnicode {
				out, _ = stripper.SanitizeUnicode(out)
			}
			_, _ = stdout.Write(out)
			return 0
		}
		if attempted && rtErr != nil && rtOpts.Strict {
			fmt.Fprintf(stderr, "nocomment: round-trip failed: %v\n", rtErr)
			return 1
		}
	}

	res := lang.Strip(data, opts)
	_, _ = stdout.Write(res.Output)
	return 0
}

func renderTextReport(w io.Writer, r *walker.Report, verbose, showDiff, implicitDryRun bool) {
	if showDiff {
		for _, e := range r.Entries {
			if e.Diff != "" {
				fmt.Fprint(w, e.Diff)
			}
		}
	}

	for _, e := range r.Entries {
		switch e.Action {
		case walker.ActionModified:
			if verbose || r.Mode == "dry-run" || r.Mode == "check" {
				tag := "strip"
				if r.Mode == "dry-run" || r.Mode == "check" {
					tag = "would strip"
				}
				if strings.HasPrefix(e.Method, "roundtrip:") {
					fmt.Fprintf(w, "  %-12s %s (%s via %s", tag, e.Path, e.Language, e.Method)
					if e.InvisibleCharsRemoved > 0 {
						fmt.Fprintf(w, ", %d invisible chars", e.InvisibleCharsRemoved)
					}
					fmt.Fprintf(w, ", -%s)\n", formatBytes(e.BytesRemoved))
				} else {
					fmt.Fprintf(w, "  %-12s %s (%s: %d comments", tag, e.Path, e.Language, e.CommentsRemoved)
					if e.DocstringsRemoved > 0 {
						fmt.Fprintf(w, ", %d docstrings", e.DocstringsRemoved)
					}
					if e.InvisibleCharsRemoved > 0 {
						fmt.Fprintf(w, ", %d invisible chars", e.InvisibleCharsRemoved)
					}
					fmt.Fprintf(w, ", -%s)", formatBytes(e.BytesRemoved))
					if verbose && e.FallbackReason != "" {
						fmt.Fprintf(w, " [fallback: %s]", e.FallbackReason)
					}
					fmt.Fprintln(w)
				}
			}
		case walker.ActionDecompiled:
			tag := "decompile"
			if r.Mode == "dry-run" || r.Mode == "check" {
				tag = "would decomp"
			}
			fmt.Fprintf(w, "  %-12s %s (%s) -> %s\n", tag, e.Path, e.Method, e.Destination)
		case walker.ActionDocRemove:
			tag := "remove doc"
			if r.Mode == "dry-run" || r.Mode == "check" {
				tag = "would remove"
			}
			fmt.Fprintf(w, "  %-12s %s [%s]\n", tag, e.Path, e.DocCategory)
		case walker.ActionDocMove:
			tag := "move doc"
			if r.Mode == "dry-run" || r.Mode == "check" {
				tag = "would move"
			}
			fmt.Fprintf(w, "  %-12s %s [%s] -> %s\n", tag, e.Path, e.DocCategory, e.Destination)
		case walker.ActionUnchanged:
			if verbose {
				fmt.Fprintf(w, "  %-12s %s (%s)\n", "clean", e.Path, e.Language)
			}
		case walker.ActionSkipped:
			if verbose {
				fmt.Fprintf(w, "  %-12s %s (%s)\n", "skip", e.Path, e.SkipReason)
			}
		}
	}

	prefix := "Done"
	switch r.Mode {
	case "dry-run":
		prefix = "Dry run"
	case "check":
		if r.HasChanges() {
			prefix = "Check failed"
		} else {
			prefix = "Check passed"
		}
	}

	if r.FilesRoundTripped > 0 && r.CommentsRemoved == 0 && r.DocstringsRemoved == 0 {
		fmt.Fprintf(w, "%s (%s): scanned %d files, %d modified (-%s",
			prefix, r.Target, r.FilesScanned, r.FilesModified, formatBytes(r.BytesRemoved))
		if r.InvisibleCharsRemoved > 0 {
			fmt.Fprintf(w, ", %d invisible chars", r.InvisibleCharsRemoved)
		}
		fmt.Fprintf(w, "), %d round-tripped", r.FilesRoundTripped)
	} else {
		fmt.Fprintf(w, "%s (%s): scanned %d files, %d modified (%d comments, %d docstrings",
			prefix, r.Target, r.FilesScanned, r.FilesModified, r.CommentsRemoved, r.DocstringsRemoved)
		if r.InvisibleCharsRemoved > 0 {
			fmt.Fprintf(w, ", %d invisible chars", r.InvisibleCharsRemoved)
		}
		fmt.Fprintf(w, ", -%s)", formatBytes(r.BytesRemoved))
		if r.FilesRoundTripped > 0 {
			fmt.Fprintf(w, ", %d round-tripped", r.FilesRoundTripped)
		}
	}
	if r.ArtifactsDecompiled > 0 {
		fmt.Fprintf(w, ", %d artifacts decompiled", r.ArtifactsDecompiled)
	}
	if r.DocsRemoved > 0 {
		fmt.Fprintf(w, ", %d docs removed", r.DocsRemoved)
	}
	if r.DocsMoved > 0 {
		fmt.Fprintf(w, ", %d docs moved -> %s", r.DocsMoved, r.DocsDir)
	}
	if r.OutDir != "" {
		fmt.Fprintf(w, ", written -> %s", r.OutDir)
	}
	fmt.Fprintln(w)

	if implicitDryRun && r.HasChanges() {
		fmt.Fprintln(w, "No files were modified. Re-run with -i/--in-place to edit in place, or -o/--out <dir> to write a clean copy.")
	}
}

func printRoundTripStatus(w io.Writer, javaDecompiler string, asJSON bool) {
	statuses := roundtrip.DetectBackends(javaDecompiler)
	if asJSON {
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		_ = enc.Encode(statuses)
		return
	}
	fmt.Fprintln(w, "Round-trip compiler/AST backends:")
	for _, st := range statuses {
		badge := "missing"
		if st.Ready {
			badge = "ready"
		}
		fmt.Fprintf(w, "  %-8s [%-7s] %s\n", st.Language, badge, st.Backend)
		fmt.Fprintf(w, "           %s\n", st.Detail)
	}
}

func printLanguages(w io.Writer) {
	langs := stripper.SupportedLanguages()
	fmt.Fprintf(w, "%-16s %-34s %s\n", "LANGUAGE", "EXTENSIONS", "FILENAMES")
	for _, l := range langs {
		exts := strings.Join(l.Extensions, ", ")
		fns := strings.Join(l.Filenames, ", ")
		fmt.Fprintf(w, "%-16s %-34s %s\n", l.Name, exts, fns)
	}
}

func formatBytes(b int) string {
	if b < 1024 {
		return fmt.Sprintf("%d B", b)
	}
	if b < 1024*1024 {
		return fmt.Sprintf("%.1f KB", float64(b)/1024.0)
	}
	return fmt.Sprintf("%.1f MB", float64(b)/(1024.0*1024.0))
}

func splitCSV(s string) []string {
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

// parseFlags parses GNU/POSIX flags freely interleaved with positional paths.
func parseFlags(args []string) (parsedArgs, error) {
	var pa parsedArgs
	stopFlags := false

	for i := 0; i < len(args); i++ {
		arg := args[i]
		if stopFlags || arg == "-" || !strings.HasPrefix(arg, "-") {
			pa.targets = append(pa.targets, arg)
			continue
		}
		if arg == "--" {
			stopFlags = true
			continue
		}

		// Long flag (--flag or --flag=value)
		if strings.HasPrefix(arg, "--") {
			name := arg[2:]
			val := ""
			hasVal := false
			if eq := strings.IndexByte(name, '='); eq != -1 {
				val = name[eq+1:]
				name = name[:eq]
				hasVal = true
			}
			nextVal := func() (string, error) {
				if hasVal {
					return val, nil
				}
				if i+1 >= len(args) {
					return "", fmt.Errorf("flag --%s requires a value", name)
				}
				i++
				return args[i], nil
			}
			noVal := func() error {
				if hasVal {
					return fmt.Errorf("flag --%s does not take a value", name)
				}
				return nil
			}

			switch name {
			case "in-place":
				if err := noVal(); err != nil {
					return pa, err
				}
				pa.inPlace = true
			case "out":
				v, err := nextVal()
				if err != nil {
					return pa, err
				}
				pa.outDir = v
			case "dry-run":
				if err := noVal(); err != nil {
					return pa, err
				}
				pa.dryRun = true
			case "check":
				if err := noVal(); err != nil {
					return pa, err
				}
				pa.check = true
			case "stdout":
				if err := noVal(); err != nil {
					return pa, err
				}
				pa.stdoutMode = true
			case "lang":
				v, err := nextVal()
				if err != nil {
					return pa, err
				}
				pa.langOverride = v
			case "keep-docstrings":
				if err := noVal(); err != nil {
					return pa, err
				}
				pa.keepDocstrings = true
			case "keep-directives":
				if err := noVal(); err != nil {
					return pa, err
				}
				pa.keepDirectives = true
			case "strip-shebangs":
				if err := noVal(); err != nil {
					return pa, err
				}
				pa.stripShebangs = true
			case "preserve-lines":
				if err := noVal(); err != nil {
					return pa, err
				}
				pa.preserveLines = true
			case "sanitize-unicode":
				if err := noVal(); err != nil {
					return pa, err
				}
				pa.sanitizeUnicode = true
			case "roundtrip", "compile-roundtrip":
				if err := noVal(); err != nil {
					return pa, err
				}
				pa.roundTrip = true
			case "no-roundtrip":
				if err := noVal(); err != nil {
					return pa, err
				}
				pa.roundTrip = false
			case "roundtrip-strict":
				if err := noVal(); err != nil {
					return pa, err
				}
				pa.roundTrip = true
				pa.roundTripStrict = true
			case "roundtrip-langs":
				v, err := nextVal()
				if err != nil {
					return pa, err
				}
				pa.roundTripLangs = v
			case "roundtrip-status":
				if err := noVal(); err != nil {
					return pa, err
				}
				pa.roundTripStatus = true
			case "java-decompiler":
				v, err := nextVal()
				if err != nil {
					return pa, err
				}
				pa.javaDecompiler = v
			case "java-classpath":
				v, err := nextVal()
				if err != nil {
					return pa, err
				}
				pa.javaClasspath = v
			case "decompile-artifacts":
				if err := noVal(); err != nil {
					return pa, err
				}
				pa.decompileArtifacts = true
			case "keep-pattern":
				v, err := nextVal()
				if err != nil {
					return pa, err
				}
				pa.keepPatterns = append(pa.keepPatterns, v)
			case "docs":
				v, err := nextVal()
				if err != nil {
					return pa, err
				}
				pa.docsMode = v
			case "docs-dir":
				v, err := nextVal()
				if err != nil {
					return pa, err
				}
				pa.docsDir = v
			case "doc-groups":
				v, err := nextVal()
				if err != nil {
					return pa, err
				}
				pa.docGroups = v
			case "doc-ext":
				v, err := nextVal()
				if err != nil {
					return pa, err
				}
				pa.docExts = v
			case "prune-empty-dirs":
				if err := noVal(); err != nil {
					return pa, err
				}
				pa.pruneEmptyDirs = true
			case "no-gitignore":
				if err := noVal(); err != nil {
					return pa, err
				}
				pa.noGitignore = true
			case "no-default-ignores":
				if err := noVal(); err != nil {
					return pa, err
				}
				pa.noDefaultIgnores = true
			case "include":
				v, err := nextVal()
				if err != nil {
					return pa, err
				}
				pa.includes = append(pa.includes, v)
			case "exclude":
				v, err := nextVal()
				if err != nil {
					return pa, err
				}
				pa.excludes = append(pa.excludes, v)
			case "diff":
				if err := noVal(); err != nil {
					return pa, err
				}
				pa.showDiff = true
			case "json":
				if err := noVal(); err != nil {
					return pa, err
				}
				pa.jsonOutput = true
			case "verbose":
				if err := noVal(); err != nil {
					return pa, err
				}
				pa.verbose = true
			case "quiet":
				if err := noVal(); err != nil {
					return pa, err
				}
				pa.quiet = true
			case "languages":
				if err := noVal(); err != nil {
					return pa, err
				}
				pa.listLanguages = true
			case "version":
				if err := noVal(); err != nil {
					return pa, err
				}
				pa.showVersion = true
			case "help":
				if err := noVal(); err != nil {
					return pa, err
				}
				pa.showHelp = true
			default:
				return pa, fmt.Errorf("unknown flag: --%s", name)
			}
			continue
		}

		// Short flags (-i, -n, -v, -q, -o <dir>, -h, -V, or combined like -iv)
		shorts := arg[1:]
		for j := 0; j < len(shorts); j++ {
			ch := shorts[j]
			switch ch {
			case 'i':
				pa.inPlace = true
			case 'n':
				pa.dryRun = true
			case 'v':
				pa.verbose = true
			case 'q':
				pa.quiet = true
			case 'h':
				pa.showHelp = true
			case 'V':
				pa.showVersion = true
			case 'o':
				if j+1 < len(shorts) {
					pa.outDir = shorts[j+1:]
					j = len(shorts)
				} else {
					if i+1 >= len(args) {
						return pa, fmt.Errorf("flag -o requires a value")
					}
					i++
					pa.outDir = args[i]
				}
			default:
				return pa, fmt.Errorf("unknown flag: -%c", ch)
			}
		}
	}

	return pa, nil
}

const helpText = `nocomment — strip comments, docstrings, and optional doc files from any repo.

Usage:
  nocomment [flags] <path>...
  nocomment --stdout [--lang <ext>] [file]

Modes (defaults to dry-run unless -i or -o is specified):
  -i, --in-place             Modify files in place
  -o, --out <dir>            Write purged copy to <dir> (leaves source untouched)
  -n, --dry-run              Preview changes without modifying disk (default)
      --check                Exit 1 if comments, docstrings, or matched docs exist
      --stdout               Strip a single file (or stdin) and print to stdout

Comment & Docstring Options:
      --keep-docstrings      Keep docstrings (Python, Elixir) while stripping comments
      --keep-directives      Keep compiler/tool directives (go:build, coding:, # syntax=, SPDX)
      --keep-pattern <re>    Keep comments matching regex (repeatable)
      --strip-shebangs       Also strip line-1 shebangs (#!...)
      --preserve-lines       Keep original line numbers (replace comments with blank lines)
      --sanitize-unicode     Strip invisible Unicode tag/bidi/zero-width stego chars
      --lang <name>          Language override for --stdout / stdin (e.g. py, ts, rs, go)

Compile / AST Round-Trip Mode (disabled by default):
      --roundtrip            Reconstruct code via compiler/AST/bytecode round-trip
                             (Go AST, Python AST, Java javac+decompiler, JS/TS esbuild/tsc)
      --no-roundtrip         Explicitly disable round-trip mode (overrides --roundtrip)
      --roundtrip-langs <l>  Restrict round-trip to languages: go,python,java,js,ts
      --roundtrip-strict     Fail instead of falling back to static lexer if backend fails
      --java-decompiler <c>  Java decompiler for .java/.class (cfr, vineflower, jadx, javap,
                             or custom command / 'java -jar cfr.jar')
      --java-classpath <cp>  Classpath (-cp) passed to javac during Java round-trip
      --decompile-artifacts  Also decompile/disassemble .class and .pyc files (requires -o)
      --roundtrip-status     Check which compiler/decompiler backends are installed locally

Docs & Non-Code Files (.md, .pdf, agent rules, etc.):
      --docs <mode>          Action for doc files: keep (default), remove, move
      --docs-dir <dir>       Destination directory for --docs move (default: <target>.docs)
      --doc-groups <list>    Comma-separated groups: markdown,reports,agent,text,all
                             (default: markdown,reports,agent)
      --doc-ext <list>       Custom extensions for --docs (e.g. .md,.pdf,.txt)
      --prune-empty-dirs     Remove directories left empty after removing/moving docs

Traversal & Filtering:
      --no-gitignore         Ignore .gitignore rules
      --no-default-ignores   Do not skip node_modules, vendor, target, dist, etc.
      --include <glob>       Only strip code files matching glob (repeatable)
      --exclude <glob>       Skip files/dirs matching glob (repeatable)

Output:
      --diff                 Show unified diff of changes
      --json                 Emit machine-readable JSON report
  -v, --verbose              Show every scanned file
  -q, --quiet                Suppress summary output
      --languages            List all supported languages and extensions
  -V, --version              Print version
  -h, --help                 Show this help
`
