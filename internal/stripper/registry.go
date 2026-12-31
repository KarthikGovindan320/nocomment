package stripper

import (
	"bytes"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

type Options struct {
	KeepDocstrings bool
	KeepDirectives bool
	StripShebangs  bool
	PreserveLines  bool
	KeepPatterns   []*regexp.Regexp
}

type Result struct {
	Output            []byte
	CommentsRemoved   int
	DocstringsRemoved int
	BytesRemoved      int
	Changed           bool
	Language          string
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
		Name:       "HTML/XML",
		Aliases:    []string{"html", "htm", "xml", "svg", "xhtml"},
		Extensions: []string{".html", ".htm", ".xml", ".svg", ".xhtml"},
		Strip:      makeMarkupStripper("HTML/XML", true),
	})
	register(&Language{
		Name:       "Vue/Svelte",
		Aliases:    []string{"vue", "svelte"},
		Extensions: []string{".vue", ".svelte"},
		Strip:      makeMarkupStripper("Vue/Svelte", true),
	})
	register(&Language{
		Name:       "Lisp/Clojure",
		Aliases:    []string{"clj", "clojure", "lisp", "elisp", "scheme", "racket", "asm"},
		Extensions: []string{".clj", ".cljs", ".cljc", ".edn", ".lisp", ".lsp", ".el", ".scm", ".rkt", ".asm", ".s"},
		Strip:      makeSemiStripper("Lisp/Clojure"),
	})
	register(&Language{
		Name:       "Erlang/MATLAB",
		Aliases:    []string{"erl", "erlang", "matlab"},
		Extensions: []string{".erl", ".hrl", ".m"},
		Strip:      makePercentStripper("Erlang/MATLAB"),
	})
	register(&Language{
		Name:       "OCaml",
		Aliases:    []string{"ml", "ocaml"},
		Extensions: []string{".ml", ".mli"},
		Strip:      makeParenStarStripper("OCaml"),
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
	ext := strings.ToLower(filepath.Ext(base))
	if ext != "" {
		if lang, ok := byExt[ext]; ok {
			return lang
		}
	}
	return nil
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
