package stripper

import (
	"bytes"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

type Options struct {
	KeepDocstrings  bool
	KeepDirectives  bool
	StripShebangs   bool
	PreserveLines   bool
	SanitizeUnicode bool
	KeepPatterns    []*regexp.Regexp
}

type Result struct {
	Output                []byte
	CommentsRemoved       int
	DocstringsRemoved     int
	InvisibleCharsRemoved int
	BytesRemoved          int
	Changed               bool
	Language              string
}

type SpanKind int

const (
	SpanComment SpanKind = iota
	SpanDocstring
	SpanDocstringNeedPass
	SpanJSXComment
)

type RemovalSpan struct {
	Start int
	End   int
	Kind  SpanKind
}

type Language struct {
	Name       string
	Aliases    []string
	Extensions []string
	Filenames  []string
	Strip      func(src []byte, opts Options) Result
}

var (
	registry       []*Language
	byExt          map[string]*Language
	byFilename     map[string]*Language
	byName         map[string]*Language
	directiveRegex = regexp.MustCompile(
		`(?i)(^\s*(//|#|/\*)\s*(go:(build|embed|generate|noinline|nosplit|linkname|cgo_)|(\+build)\b|syntax\s*=|escape\s*=|-\*-\s*coding[:=]|coding[:=]\s*[a-z0-9._-]+|@ts-(expect-error|ignore|nocheck|check)|<reference\s))|(SPDX-License-Identifier:)`,
	)
)

func init() {
	byExt = make(map[string]*Language)
	byFilename = make(map[string]*Language)
	byName = make(map[string]*Language)

	registerAll()
}

func register(lang *Language) {
	registry = append(registry, lang)
	byName[strings.ToLower(lang.Name)] = lang
	for _, a := range lang.Aliases {
		byName[strings.ToLower(a)] = lang
	}
	for _, ext := range lang.Extensions {
		byExt[strings.ToLower(ext)] = lang
	}
	for _, fn := range lang.Filenames {
		byFilename[strings.ToLower(fn)] = lang
	}
}

func registerAll() {
	register(&Language{
		Name:       "C",
		Aliases:    []string{"c"},
		Extensions: []string{".c", ".h"},
		Strip:      makeCStyleStripper("C", cStyleConfig{lineSlash: true, blockSlashStar: true, charSingleQuote: true}),
	})
	register(&Language{
		Name:       "C++",
		Aliases:    []string{"cpp", "cxx", "cc", "c++"},
		Extensions: []string{".cc", ".cpp", ".cxx", ".hpp", ".hh", ".hxx", ".ipp", ".tpp"},
		Strip:      makeCStyleStripper("C++", cStyleConfig{lineSlash: true, blockSlashStar: true, charSingleQuote: true, cppRawStrings: true}),
	})
	register(&Language{
		Name:       "CUDA",
		Aliases:    []string{"cu", "cuda"},
		Extensions: []string{".cu", ".cuh"},
		Strip:      makeCStyleStripper("CUDA", cStyleConfig{lineSlash: true, blockSlashStar: true, charSingleQuote: true, cppRawStrings: true}),
	})
	register(&Language{
		Name:       "Objective-C++",
		Aliases:    []string{"objc", "objcpp", "mm"},
		Extensions: []string{".mm"},
		Strip:      makeCStyleStripper("Objective-C++", cStyleConfig{lineSlash: true, blockSlashStar: true, charSingleQuote: true, cppRawStrings: true}),
	})
	register(&Language{
		Name:       "Objective-C/MATLAB",
		Aliases:    []string{"matlab", "octave"},
		Extensions: []string{".m"},
		Strip:      stripDotM,
	})
	register(&Language{
		Name:       "Groovy/Gradle",
		Aliases:    []string{"groovy", "gradle"},
		Extensions: []string{".groovy", ".gradle"},
		Filenames:  []string{"Jenkinsfile"},
		Strip:      makeCStyleStripper("Groovy/Gradle", cStyleConfig{lineSlash: true, blockSlashStar: true, singleQuoteString: true, tripleDoubleQuote: true, tripleSingleQuote: true}),
	})
	register(&Language{
		Name:       "Verilog",
		Aliases:    []string{"verilog", "sv", "systemverilog"},
		Extensions: []string{".v", ".sv", ".svh", ".vh"},
		Strip:      makeCStyleStripper("Verilog", cStyleConfig{lineSlash: true, blockSlashStar: true}),
	})
	register(&Language{
		Name:       "Prisma",
		Aliases:    []string{"prisma"},
		Extensions: []string{".prisma"},
		Strip:      makeCStyleStripper("Prisma", cStyleConfig{lineSlash: true}),
	})
	register(&Language{
		Name:       "Gleam",
		Aliases:    []string{"gleam"},
		Extensions: []string{".gleam"},
		Strip:      makeCStyleStripper("Gleam", cStyleConfig{lineSlash: true}),
	})
	register(&Language{
		Name:       "Odin",
		Aliases:    []string{"odin"},
		Extensions: []string{".odin"},
		Strip:      makeCStyleStripper("Odin", cStyleConfig{lineSlash: true, blockSlashStar: true, nestedBlock: true, charSingleQuote: true, backtickRaw: true}),
	})
	register(&Language{
		Name:       "Typst",
		Aliases:    []string{"typ", "typst"},
		Extensions: []string{".typ"},
		Strip:      makeCStyleStripper("Typst", cStyleConfig{lineSlash: true, blockSlashStar: true, nestedBlock: true}),
	})
	register(&Language{
		Name:       "Move/Cairo",
		Aliases:    []string{"move", "cairo"},
		Extensions: []string{".move", ".cairo"},
		Strip:      makeCStyleStripper("Move/Cairo", cStyleConfig{lineSlash: true, blockSlashStar: true, charSingleQuote: true}),
	})
	register(&Language{
		Name:       "Java",
		Aliases:    []string{"java"},
		Extensions: []string{".java"},
		Strip:      makeCStyleStripper("Java", cStyleConfig{lineSlash: true, blockSlashStar: true, charSingleQuote: true, tripleDoubleQuote: true}),
	})
	register(&Language{
		Name:       "C#",
		Aliases:    []string{"cs", "csharp"},
		Extensions: []string{".cs"},
		Strip:      makeCStyleStripper("C#", cStyleConfig{lineSlash: true, blockSlashStar: true, charSingleQuote: true, csharpVerbatim: true, tripleDoubleQuote: true}),
	})
	register(&Language{
		Name:       "Go",
		Aliases:    []string{"go", "golang"},
		Extensions: []string{".go"},
		Strip:      makeCStyleStripper("Go", cStyleConfig{lineSlash: true, blockSlashStar: true, charSingleQuote: true, backtickRaw: true}),
	})
	register(&Language{
		Name:       "Rust",
		Aliases:    []string{"rs", "rust"},
		Extensions: []string{".rs"},
		Strip:      makeCStyleStripper("Rust", cStyleConfig{lineSlash: true, blockSlashStar: true, nestedBlock: true, rustRawStrings: true, rustLifetimes: true}),
	})
	register(&Language{
		Name:       "Swift",
		Aliases:    []string{"swift"},
		Extensions: []string{".swift"},
		Strip:      makeCStyleStripper("Swift", cStyleConfig{lineSlash: true, blockSlashStar: true, nestedBlock: true, tripleDoubleQuote: true, swiftExtendedStrings: true}),
	})
	register(&Language{
		Name:       "Kotlin",
		Aliases:    []string{"kt", "kotlin"},
		Extensions: []string{".kt", ".kts"},
		Strip:      makeCStyleStripper("Kotlin", cStyleConfig{lineSlash: true, blockSlashStar: true, nestedBlock: true, charSingleQuote: true, tripleDoubleQuote: true}),
	})
	register(&Language{
		Name:       "Scala",
		Aliases:    []string{"scala"},
		Extensions: []string{".scala", ".sc"},
		Strip:      makeCStyleStripper("Scala", cStyleConfig{lineSlash: true, blockSlashStar: true, nestedBlock: true, charSingleQuote: true, tripleDoubleQuote: true}),
	})
	register(&Language{
		Name:       "Dart",
		Aliases:    []string{"dart"},
		Extensions: []string{".dart"},
		Strip:      makeCStyleStripper("Dart", cStyleConfig{lineSlash: true, blockSlashStar: true, nestedBlock: true, singleQuoteString: true, tripleDoubleQuote: true, tripleSingleQuote: true, pyRawPrefix: true}),
	})
	register(&Language{
		Name:       "Zig",
		Aliases:    []string{"zig"},
		Extensions: []string{".zig"},
		Strip:      makeCStyleStripper("Zig", cStyleConfig{lineSlash: true, charSingleQuote: true, zigMultilineString: true}),
	})
	register(&Language{
		Name:       "JavaScript",
		Aliases:    []string{"js", "javascript", "mjs", "cjs"},
		Extensions: []string{".js", ".mjs", ".cjs"},
		Strip:      makeCStyleStripper("JavaScript", cStyleConfig{lineSlash: true, blockSlashStar: true, singleQuoteString: true, jsTemplateLiterals: true, jsRegexLiterals: true}),
	})
	register(&Language{
		Name:       "JSX",
		Aliases:    []string{"jsx"},
		Extensions: []string{".jsx"},
		Strip:      makeCStyleStripper("JSX", cStyleConfig{lineSlash: true, blockSlashStar: true, singleQuoteString: true, jsTemplateLiterals: true, jsRegexLiterals: true, jsxComments: true}),
	})
	register(&Language{
		Name:       "TypeScript",
		Aliases:    []string{"ts", "typescript", "mts", "cts"},
		Extensions: []string{".ts", ".mts", ".cts"},
		Strip:      makeCStyleStripper("TypeScript", cStyleConfig{lineSlash: true, blockSlashStar: true, singleQuoteString: true, jsTemplateLiterals: true, jsRegexLiterals: true}),
	})
	register(&Language{
		Name:       "TSX",
		Aliases:    []string{"tsx"},
		Extensions: []string{".tsx"},
		Strip:      makeCStyleStripper("TSX", cStyleConfig{lineSlash: true, blockSlashStar: true, singleQuoteString: true, jsTemplateLiterals: true, jsRegexLiterals: true, jsxComments: true}),
	})
	register(&Language{
		Name:       "PHP",
		Aliases:    []string{"php"},
		Extensions: []string{".php", ".phtml"},
		Strip:      makeCStyleStripper("PHP", cStyleConfig{lineSlash: true, blockSlashStar: true, lineHash: true, phpAttributes: true, singleQuoteString: true, phpHeredoc: true}),
	})
	register(&Language{
		Name:       "JSONC",
		Aliases:    []string{"jsonc", "json5"},
		Extensions: []string{".jsonc", ".json5"},
		Strip:      makeCStyleStripper("JSONC", cStyleConfig{lineSlash: true, blockSlashStar: true, singleQuoteString: true}),
	})
	register(&Language{
		Name:       "CSS",
		Aliases:    []string{"css"},
		Extensions: []string{".css"},
		Strip:      makeCStyleStripper("CSS", cStyleConfig{blockSlashStar: true, singleQuoteString: true, cssURL: true}),
	})
	register(&Language{
		Name:       "SCSS/Less",
		Aliases:    []string{"scss", "less"},
		Extensions: []string{".scss", ".less"},
		Strip:      makeCStyleStripper("SCSS/Less", cStyleConfig{lineSlash: true, blockSlashStar: true, singleQuoteString: true, cssURL: true}),
	})
	register(&Language{
		Name:       "Protobuf",
		Aliases:    []string{"proto", "protobuf"},
		Extensions: []string{".proto"},
		Strip:      makeCStyleStripper("Protobuf", cStyleConfig{lineSlash: true, blockSlashStar: true, singleQuoteString: true}),
	})
	register(&Language{
		Name:       "Solidity",
		Aliases:    []string{"sol", "solidity"},
		Extensions: []string{".sol"},
		Strip:      makeCStyleStripper("Solidity", cStyleConfig{lineSlash: true, blockSlashStar: true, singleQuoteString: true}),
	})
	register(&Language{
		Name:       "GLSL/WGSL",
		Aliases:    []string{"glsl", "wgsl", "hlsl"},
		Extensions: []string{".glsl", ".vert", ".frag", ".comp", ".geom", ".wgsl", ".hlsl"},
		Strip:      makeCStyleStripper("GLSL/WGSL", cStyleConfig{lineSlash: true, blockSlashStar: true}),
	})
	register(&Language{
		Name:       "HCL/Terraform",
		Aliases:    []string{"hcl", "tf", "terraform"},
		Extensions: []string{".tf", ".tfvars", ".hcl"},
		Strip:      makeCStyleStripper("HCL/Terraform", cStyleConfig{lineSlash: true, blockSlashStar: true, lineHash: true}),
	})
	register(&Language{
		Name:       "Python",
		Aliases:    []string{"py", "python", "py3"},
		Extensions: []string{".py", ".pyi", ".pyw"},
		Strip:      stripPython,
	})
	register(&Language{
		Name:       "Starlark/Bazel",
		Aliases:    []string{"bzl", "starlark", "bazel"},
		Extensions: []string{".bzl", ".star"},
		Filenames:  []string{"BUILD", "BUILD.bazel", "WORKSPACE", "WORKSPACE.bazel"},
		Strip:      stripPython,
	})
	register(&Language{
		Name:       "GraphQL",
		Aliases:    []string{"gql", "graphql"},
		Extensions: []string{".graphql", ".gql"},
		Strip:      makeHashStripper("GraphQL", hashConfig{tripleDoubleQuote: true}),
	})
	register(&Language{
		Name:       "Crystal",
		Aliases:    []string{"cr", "crystal"},
		Extensions: []string{".cr"},
		Strip:      makeHashStripper("Crystal", hashConfig{}),
	})
	register(&Language{
		Name:       "Nim",
		Aliases:    []string{"nim"},
		Extensions: []string{".nim", ".nims"},
		Strip:      makeHashStripper("Nim", hashConfig{nimBlock: true, tripleDoubleQuote: true}),
	})
	register(&Language{
		Name:       "Justfile",
		Aliases:    []string{"just", "justfile"},
		Extensions: []string{".just"},
		Filenames:  []string{"justfile", "Justfile", ".justfile"},
		Strip:      makeHashStripper("Justfile", hashConfig{lineStartOrSpaceHash: true}),
	})
	register(&Language{
		Name:       "Dotenv",
		Aliases:    []string{"dotenv"},
		Extensions: []string{".env"},
		Filenames:  []string{".env"},
		Strip:      makeHashStripper("Dotenv", hashConfig{lineStartOrSpaceHash: true}),
	})
	register(&Language{
		Name:       "Nginx/Apache",
		Aliases:    []string{"nginx", "htaccess"},
		Extensions: []string{".nginx"},
		Filenames:  []string{"nginx.conf", ".htaccess"},
		Strip:      makeHashStripper("Nginx/Apache", hashConfig{lineStartOrSpaceHash: true}),
	})
	register(&Language{
		Name:       "Shell",
		Aliases:    []string{"sh", "bash", "zsh", "shell"},
		Extensions: []string{".sh", ".bash", ".zsh"},
		Filenames:  []string{".bashrc", ".zshrc", ".profile", ".bash_profile"},
		Strip:      makeHashStripper("Shell", hashConfig{shellMode: true}),
	})
	register(&Language{
		Name:       "Ruby",
		Aliases:    []string{"rb", "ruby"},
		Extensions: []string{".rb", ".rake", ".gemspec"},
		Filenames:  []string{"Rakefile", "Gemfile", "Vagrantfile"},
		Strip:      makeHashStripper("Ruby", hashConfig{rubyBeginEnd: true}),
	})
	register(&Language{
		Name:       "Perl",
		Aliases:    []string{"pl", "perl"},
		Extensions: []string{".pl", ".pm", ".t"},
		Strip:      makeHashStripper("Perl", hashConfig{perlPOD: true}),
	})
	register(&Language{
		Name:       "R",
		Aliases:    []string{"r"},
		Extensions: []string{".r"},
		Strip:      makeHashStripper("R", hashConfig{}),
	})
	register(&Language{
		Name:       "YAML",
		Aliases:    []string{"yaml", "yml"},
		Extensions: []string{".yaml", ".yml"},
		Strip:      makeHashStripper("YAML", hashConfig{yamlMode: true}),
	})
	register(&Language{
		Name:       "TOML",
		Aliases:    []string{"toml"},
		Extensions: []string{".toml"},
		Strip:      makeHashStripper("TOML", hashConfig{tomlStrings: true}),
	})
	register(&Language{
		Name:       "Dockerfile",
		Aliases:    []string{"dockerfile", "docker"},
		Extensions: []string{".dockerfile"},
		Filenames:  []string{"Dockerfile", "Containerfile"},
		Strip:      makeHashStripper("Dockerfile", hashConfig{lineStartOnly: true}),
	})
	register(&Language{
		Name:       "Makefile",
		Aliases:    []string{"make", "makefile"},
		Extensions: []string{".mk", ".mak"},
		Filenames:  []string{"Makefile", "GNUmakefile", "makefile"},
		Strip:      makeHashStripper("Makefile", hashConfig{makefileMode: true}),
	})
	register(&Language{
		Name:       "CMake",
		Aliases:    []string{"cmake"},
		Extensions: []string{".cmake"},
		Filenames:  []string{"CMakeLists.txt"},
		Strip:      makeHashStripper("CMake", hashConfig{cmakeBrackets: true}),
	})
	register(&Language{
		Name:       "Nix",
		Aliases:    []string{"nix"},
		Extensions: []string{".nix"},
		Strip:      makeHashStripper("Nix", hashConfig{blockSlashStar: true, nixIndentedStrings: true}),
	})
	register(&Language{
		Name:       "Elixir",
		Aliases:    []string{"ex", "exs", "elixir"},
		Extensions: []string{".ex", ".exs"},
		Strip:      makeHashStripper("Elixir", hashConfig{elixirDocs: true, tripleDoubleQuote: true}),
	})
	register(&Language{
		Name:       "Julia",
		Aliases:    []string{"jl", "julia"},
		Extensions: []string{".jl"},
		Strip:      makeHashStripper("Julia", hashConfig{juliaBlock: true, tripleDoubleQuote: true}),
	})
	register(&Language{
		Name:       "PowerShell",
		Aliases:    []string{"ps1", "powershell", "pwsh"},
		Extensions: []string{".ps1", ".psm1", ".psd1"},
		Strip:      makeHashStripper("PowerShell", hashConfig{powershellBlock: true}),
	})
	register(&Language{
		Name:       "INI/Conf",
		Aliases:    []string{"ini", "cfg", "conf", "env"},
		Extensions: []string{".ini", ".cfg", ".conf", ".properties"},
		Strip:      makeHashStripper("INI/Conf", hashConfig{semiLineComment: true, lineStartOrSpaceHash: true}),
	})
	register(&Language{
		Name:       "SQL",
		Aliases:    []string{"sql"},
		Extensions: []string{".sql"},
		Strip:      makeDashStripper("SQL", dashConfig{blockSlashStar: true, sqlDollarQuote: true}),
	})
	register(&Language{
		Name:       "Lua",
		Aliases:    []string{"lua"},
		Extensions: []string{".lua"},
		Strip:      makeDashStripper("Lua", dashConfig{luaLongBrackets: true}),
	})
	register(&Language{
		Name:       "Haskell",
		Aliases:    []string{"hs", "haskell"},
		Extensions: []string{".hs", ".lhs"},
		Strip:      makeDashStripper("Haskell", dashConfig{haskellNested: true}),
	})
	register(&Language{
		Name:       "VHDL",
		Aliases:    []string{"vhdl", "vhd"},
		Extensions: []string{".vhd", ".vhdl"},
		Strip:      makeDashStripper("VHDL", dashConfig{}),
	})
	register(&Language{
		Name:       "HTML/XML",
		Aliases:    []string{"html", "htm", "xml", "svg", "xhtml"},
		Extensions: []string{".html", ".htm", ".xml", ".svg", ".xhtml"},
		Strip:      makeMarkupStripper("HTML/XML", true, false),
	})
	register(&Language{
		Name:       "Vue/Svelte",
		Aliases:    []string{"vue", "svelte"},
		Extensions: []string{".vue", ".svelte"},
		Strip:      makeMarkupStripper("Vue/Svelte", true, false),
	})
	register(&Language{
		Name:       "Astro",
		Aliases:    []string{"astro"},
		Extensions: []string{".astro"},
		Strip:      makeMarkupStripper("Astro", true, true),
	})
	register(&Language{
		Name:       "Lisp/Clojure",
		Aliases:    []string{"clj", "clojure", "lisp", "elisp", "scheme", "racket", "asm"},
		Extensions: []string{".clj", ".cljs", ".cljc", ".edn", ".lisp", ".lsp", ".el", ".scm", ".rkt", ".asm", ".s"},
		Strip:      makeSemiStripper("Lisp/Clojure"),
	})
	register(&Language{
		Name:       "Erlang",
		Aliases:    []string{"erl", "erlang"},
		Extensions: []string{".erl", ".hrl"},
		Strip:      makePercentStripper("Erlang"),
	})
	register(&Language{
		Name:       "LaTeX",
		Aliases:    []string{"tex", "latex", "bib"},
		Extensions: []string{".tex", ".sty", ".cls", ".bib"},
		Strip:      makePercentStripper("LaTeX"),
	})
	register(&Language{
		Name:       "OCaml",
		Aliases:    []string{"ml", "ocaml"},
		Extensions: []string{".ml", ".mli"},
		Strip:      makeParenStarStripper("OCaml", false),
	})
	register(&Language{
		Name:       "F#",
		Aliases:    []string{"fs", "fsharp"},
		Extensions: []string{".fs", ".fsi", ".fsx"},
		Strip:      makeParenStarStripper("F#", true),
	})
	register(&Language{
		Name:       "Fortran",
		Aliases:    []string{"f90", "fortran"},
		Extensions: []string{".f90", ".f95", ".f03", ".f08"},
		Strip:      makeBangStripper("Fortran"),
	})
	register(&Language{
		Name:       "Batch",
		Aliases:    []string{"bat", "cmd", "batch"},
		Extensions: []string{".bat", ".cmd"},
		Strip:      makeBatchStripper("Batch"),
	})
}

func Lookup(filename string) *Language {
	base := strings.ToLower(filepath.Base(filename))
	if lang, ok := byFilename[base]; ok {
		return lang
	}
	if strings.HasPrefix(base, "dockerfile.") {
		return byName["dockerfile"]
	}
	if strings.HasPrefix(base, ".env.") {
		return byName["dotenv"]
	}
	ext := strings.ToLower(filepath.Ext(base))
	if ext != "" {
		if lang, ok := byExt[ext]; ok {
			return lang
		}
	}
	return nil
}

// LookupByShebang inspects line 1 (`#!...`) to detect the language of extensionless scripts.
func LookupByShebang(src []byte) *Language {
	sbEnd := hasShebang(src)
	if sbEnd == 0 {
		return nil
	}
	line := strings.TrimSpace(string(src[2:sbEnd]))
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return nil
	}
	interp := filepath.Base(fields[0])
	if interp == "env" {
		idx := 1
		// Skip env flags like -S, -i, VAR=val
		for idx < len(fields) && (strings.HasPrefix(fields[idx], "-") || strings.Contains(fields[idx], "=")) {
			idx++
		}
		if idx >= len(fields) {
			return nil
		}
		interp = filepath.Base(fields[idx])
	}
	interp = strings.ToLower(interp)

	switch {
	case strings.HasPrefix(interp, "python"):
		return byName["python"]
	case interp == "sh" || interp == "bash" || interp == "zsh" || interp == "dash" || interp == "ash" || interp == "ksh" || interp == "fish":
		return byName["shell"]
	case interp == "node" || interp == "nodejs" || interp == "deno" || interp == "bun":
		return byName["javascript"]
	case interp == "tsx" || interp == "ts-node":
		return byName["typescript"]
	case strings.HasPrefix(interp, "ruby"):
		return byName["ruby"]
	case strings.HasPrefix(interp, "perl"):
		return byName["perl"]
	case strings.HasPrefix(interp, "php"):
		return byName["php"]
	case strings.HasPrefix(interp, "lua"):
		return byName["lua"]
	case interp == "pwsh" || interp == "powershell":
		return byName["powershell"]
	case interp == "rscript":
		return byName["r"]
	case interp == "elixir":
		return byName["elixir"]
	case interp == "julia":
		return byName["julia"]
	}
	return nil
}

// stripDotM disambiguates Objective-C (.m) from MATLAB/Octave (.m) by inspecting syntax markers.
func stripDotM(src []byte, opts Options) Result {
	if bytes.Contains(src, []byte("@interface")) ||
		bytes.Contains(src, []byte("@implementation")) ||
		bytes.Contains(src, []byte("@protocol")) ||
		bytes.Contains(src, []byte("#import")) ||
		bytes.Contains(src, []byte("#include")) {
		return makeCStyleStripper("Objective-C", cStyleConfig{lineSlash: true, blockSlashStar: true, charSingleQuote: true})(src, opts)
	}
	return makePercentStripper("MATLAB")(src, opts)
}

func LookupByName(name string) *Language {
	key := strings.ToLower(strings.TrimSpace(name))
	if lang, ok := byName[key]; ok {
		return lang
	}
	if !strings.HasPrefix(key, ".") {
		if lang, ok := byExt["."+key]; ok {
			return lang
		}
	} else if lang, ok := byExt[key]; ok {
		return lang
	}
	return nil
}

func SupportedLanguages() []*Language {
	out := make([]*Language, len(registry))
	copy(out, registry)
	sort.Slice(out, func(i, j int) bool {
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out
}

func IsBinary(data []byte) bool {
	limit := len(data)
	if limit > 8192 {
		limit = 8192
	}
	return bytes.IndexByte(data[:limit], 0) != -1
}

func ShouldKeepComment(commentText string, opts Options) bool {
	if opts.KeepDirectives && directiveRegex.MatchString(commentText) {
		return true
	}
	for _, re := range opts.KeepPatterns {
		if re.MatchString(commentText) {
			return true
		}
	}
	return false
}

func hasShebang(src []byte) int {
	if len(src) >= 2 && src[0] == '#' && src[1] == '!' {
		nl := bytes.IndexByte(src, '\n')
		if nl == -1 {
			return len(src)
		}
		return nl + 1
	}
	return 0
}
