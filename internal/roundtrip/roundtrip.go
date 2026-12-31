package roundtrip

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
)

type Options struct {
	Enabled        bool
	Strict         bool
	Langs          map[string]bool // empty = all supported round-trip languages
	JavaDecompiler string          // optional: "cfr", "vineflower", "jadx", "javap", or custom cmd/jar
	JavaClasspath  string          // optional: -cp passed to javac
	KeepDocstrings bool
	StripShebangs  bool
}

type Result struct {
	Output  []byte
	Backend string // e.g. "roundtrip:go-ast", "roundtrip:python-ast", "roundtrip:javac+cfr"
}

type BackendStatus struct {
	Language string `json:"language"`
	Backend  string `json:"backend"`
	Ready    bool   `json:"ready"`
	Detail   string `json:"detail"`
}

func (o Options) allowsLang(canonical string) bool {
	if len(o.Langs) == 0 {
		return true
	}
	return o.Langs[strings.ToLower(canonical)]
}

func ParseLangFilter(csv string) (map[string]bool, error) {
	if strings.TrimSpace(csv) == "" {
		return nil, nil
	}
	out := make(map[string]bool)
	for _, raw := range strings.Split(csv, ",") {
		k := strings.ToLower(strings.TrimSpace(raw))
		if k == "" {
			continue
		}
		switch k {
		case "go", "golang":
			out["go"] = true
		case "py", "python", "python3":
			out["python"] = true
		case "java":
			out["java"] = true
		case "js", "javascript", "ts", "typescript", "jsx", "tsx":
			out["jsts"] = true
		default:
			return nil, fmt.Errorf("unsupported --roundtrip-langs entry %q (supported: go, python, java, js, ts)", raw)
		}
	}
	return out, nil
}

// Try attempts compiler/AST/bytecode round-trip reconstruction for a source file.
// Returns (result, attempted, err).
// If attempted == false, this language has no round-trip backend (or was excluded by --roundtrip-langs).
func Try(filename string, langName string, src []byte, opts Options) (Result, bool, error) {
	if !opts.Enabled {
		return Result{}, false, nil
	}

	switch strings.ToLower(langName) {
	case "go":
		if !opts.allowsLang("go") {
			return Result{}, false, nil
		}
		res, err := roundTripGo(filename, src)
		return res, true, err

	case "python":
		if !opts.allowsLang("python") {
			return Result{}, false, nil
		}
		res, err := roundTripPython(src, opts)
		return res, true, err

	case "java":
		if !opts.allowsLang("java") {
			return Result{}, false, nil
		}
		res, err := roundTripJava(filename, src, opts)
		return res, true, err

	case "javascript", "typescript", "jsx", "tsx":
		if !opts.allowsLang("jsts") {
			return Result{}, false, nil
		}
		res, err := roundTripJSTS(filename, langName, src)
		return res, true, err
	}

	return Result{}, false, nil
}

// DetectBackends reports availability of all compiler/AST/decompiler backends on this machine.
func DetectBackends(javaDecompiler string) []BackendStatus {
	var statuses []BackendStatus

	// Go: built-in stdlib go/parser + go/format
	statuses = append(statuses, BackendStatus{
		Language: "Go",
		Backend:  "go/parser + go/format (built-in)",
		Ready:    true,
		Detail:   "zero external tools required; strips all comments and canonicalizes formatting",
	})

	// Python: python3 -I ast.parse/ast.unparse
	if pyPath, err := exec.LookPath("python3"); err == nil {
		statuses = append(statuses, BackendStatus{
			Language: "Python",
			Backend:  pyPath + " (ast.parse/ast.unparse)",
			Ready:    true,
			Detail:   "isolated AST mode (-I); zero code execution, strips comments & docstrings",
		})
	} else {
		statuses = append(statuses, BackendStatus{
			Language: "Python",
			Backend:  "python3",
			Ready:    false,
			Detail:   "python3 not found on PATH",
		})
	}

	// Java: javac -g:none -proc:none + decompiler
	javacPath, javacErr := exec.LookPath("javac")
	decName, decDetail, decReady := detectJavaDecompiler(javaDecompiler)
	if javacErr == nil && decReady {
		statuses = append(statuses, BackendStatus{
			Language: "Java",
			Backend:  fmt.Sprintf("%s (-g:none -proc:none) + %s", javacPath, decName),
			Ready:    true,
			Detail:   decDetail,
		})
	} else if javacErr == nil {
		detail := "javac ready, but no Java decompiler (cfr, vineflower, fernflower, jadx) on PATH; pass --java-decompiler <cmd|jar|javap>"
		if _, err := exec.LookPath("javap"); err == nil {
			detail = "javac ready; no source decompiler (cfr/vineflower/jadx) on PATH (pass --java-decompiler javap for bytecode disassembly)"
		}
		statuses = append(statuses, BackendStatus{
			Language: "Java",
			Backend:  javacPath,
			Ready:    false,
			Detail:   detail,
		})
	} else {
		statuses = append(statuses, BackendStatus{
			Language: "Java",
			Backend:  "javac + decompiler",
			Ready:    false,
			Detail:   "javac not found on PATH",
		})
	}

	// JS/TS: esbuild or node+typescript
	if esPath, err := exec.LookPath("esbuild"); err == nil {
		statuses = append(statuses, BackendStatus{
			Language: "JS/TS",
			Backend:  esPath + " (--legal-comments=none)",
			Ready:    true,
			Detail:   "fast AST print; zero execution",
		})
	} else if nodePath, err := exec.LookPath("node"); err == nil && nodeHasTypeScript(nodePath) {
		statuses = append(statuses, BackendStatus{
			Language: "JS/TS",
			Backend:  nodePath + " + typescript (ts.createPrinter)",
			Ready:    true,
			Detail:   "TypeScript compiler API AST printer; zero execution",
		})
	} else {
		statuses = append(statuses, BackendStatus{
			Language: "JS/TS",
			Backend:  "esbuild / typescript",
			Ready:    false,
			Detail:   "install esbuild (recommended) or global typescript for AST round-trip",
		})
	}

	return statuses
}

// IsCompiledArtifact returns true if the file is a supported compiled bytecode artifact
// (.class or .pyc) for --decompile-artifacts.
func IsCompiledArtifact(filename string) (string, bool) {
	switch strings.ToLower(filepath.Ext(filename)) {
	case ".class":
		return "class", true
	case ".pyc":
		return "pyc", true
	default:
		return "", false
	}
}
