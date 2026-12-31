package roundtrip

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

type javaDecompilerKind int

const (
	decNone javaDecompilerKind = iota
	decCFR
	decVineflower
	decJadx
	decJavap
	decCustom
)

func resolveJavaDecompiler(spec string) (javaDecompilerKind, string, error) {
	s := strings.TrimSpace(spec)
	if s != "" {
		lower := strings.ToLower(s)
		switch lower {
		case "javap":
			p, err := exec.LookPath("javap")
			if err != nil {
				return decNone, "", fmt.Errorf("javap not found on PATH")
			}
			return decJavap, p, nil
		case "cfr":
			p, err := exec.LookPath("cfr")
			if err != nil {
				return decNone, "", fmt.Errorf("cfr not found on PATH")
			}
			return decCFR, p, nil
		case "vineflower", "fernflower":
			if p, err := exec.LookPath(lower); err == nil {
				return decVineflower, p, nil
			}
			return decNone, "", fmt.Errorf("%s not found on PATH", lower)
		case "jadx":
			p, err := exec.LookPath("jadx")
			if err != nil {
				return decNone, "", fmt.Errorf("jadx not found on PATH")
			}
			return decJadx, p, nil
		default:
			return decCustom, s, nil
		}
	}

	// Auto-detect source-level Java decompilers (never silently fall back to bytecode javap unless explicitly requested)
	if p, err := exec.LookPath("vineflower"); err == nil {
		return decVineflower, p, nil
	}
	if p, err := exec.LookPath("cfr"); err == nil {
		return decCFR, p, nil
	}
	if p, err := exec.LookPath("fernflower"); err == nil {
		return decVineflower, p, nil
	}
	if p, err := exec.LookPath("jadx"); err == nil {
		return decJadx, p, nil
	}
	return decNone, "", fmt.Errorf("no Java decompiler found on PATH (install cfr, vineflower, or jadx, or pass --java-decompiler <cmd|jar|javap>)")
}

func detectJavaDecompiler(spec string) (string, string, bool) {
	kind, path, err := resolveJavaDecompiler(spec)
	if err != nil {
		return "", err.Error(), false
	}
	switch kind {
	case decCFR:
		return path, "compiles with javac -g:none -proc:none and decompiles via CFR", true
	case decVineflower:
		return path, "compiles with javac -g:none -proc:none and decompiles via Vineflower/Fernflower", true
	case decJadx:
		return path, "compiles with javac -g:none -proc:none and decompiles via Jadx", true
	case decJavap:
		return path, "compiles with javac -g:none -proc:none and disassembles JVM bytecode via javap -c -p", true
	case decCustom:
		return path, "compiles with javac -g:none -proc:none and decompiles via custom command", true
	}
	return "", "not found", false
}

// roundTripJava compiles Java source with `javac -g:none -proc:none` (stripping all comments,
// local variable names, and debug tables, while blocking annotation processor execution!)
// and reconstructs code via the configured/detected decompiler.
func roundTripJava(filename string, src []byte, opts Options) (Result, error) {
	javacPath, err := exec.LookPath("javac")
	if err != nil {
		return Result{}, fmt.Errorf("javac not found on PATH")
	}
	decKind, decCmd, err := resolveJavaDecompiler(opts.JavaDecompiler)
	if err != nil {
		return Result{}, err
	}

	tmpDir, err := os.MkdirTemp("", "nocomment-java-*")
	if err != nil {
		return Result{}, err
	}
	defer os.RemoveAll(tmpDir)

	srcDir := filepath.Join(tmpDir, "src")
	classesDir := filepath.Join(tmpDir, "classes")
	outDir := filepath.Join(tmpDir, "decompiled")
	for _, d := range []string{srcDir, classesDir, outDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return Result{}, err
		}
	}

	base := filepath.Base(filename)
	if base == "" || !strings.HasSuffix(strings.ToLower(base), ".java") {
		base = "Source.java"
	}
	srcFile := filepath.Join(srcDir, base)
	if err := os.WriteFile(srcFile, src, 0o600); err != nil {
		return Result{}, err
	}

	// -g:none strips all debug tables & local variable names; -proc:none disables annotation processors for safety.
	javacArgs := []string{"-g:none", "-proc:none", "-d", classesDir}
	if opts.JavaClasspath != "" {
		javacArgs = append(javacArgs, "-cp", opts.JavaClasspath)
	}
	javacArgs = append(javacArgs, srcFile)

	cmd := exec.Command(javacPath, javacArgs...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return Result{}, fmt.Errorf("javac failed: %s", msg)
	}

	// Find generated top-level .class file(s)
	var classFiles []string
	err = filepath.WalkDir(classesDir, func(p string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if !d.IsDir() && strings.HasSuffix(p, ".class") {
			classFiles = append(classFiles, p)
		}
		return nil
	})
	if err != nil {
		return Result{}, err
	}
	sort.Strings(classFiles)
	if len(classFiles) == 0 {
		return Result{}, fmt.Errorf("javac produced no .class files")
	}

	// Prefer the primary (non-inner) .class file for decompilers that auto-include inner classes.
	primaryClass := classFiles[0]
	for _, cf := range classFiles {
		if !strings.Contains(filepath.Base(cf), "$") {
			primaryClass = cf
			break
		}
	}

	outBytes, backendTag, err := decompileClassFile(decKind, decCmd, primaryClass, classFiles, outDir)
	if err != nil {
		return Result{}, err
	}

	return Result{
		Output:  outBytes,
		Backend: "roundtrip:javac+" + backendTag,
	}, nil
}

func decompileClassFile(kind javaDecompilerKind, decCmd, primaryClass string, allClasses []string, outDir string) ([]byte, string, error) {
	switch kind {
	case decCFR:
		cmd := exec.Command(decCmd, primaryClass, "--comments", "false")
		out, err := runCapture(cmd)
		return stripDecompilerBanner(out), "cfr", err

	case decVineflower:
		cmd := exec.Command(decCmd, primaryClass, outDir)
		if _, err := runCapture(cmd); err != nil {
			return nil, "vineflower", err
		}
		out, err := readFirstJavaOutput(outDir)
		return stripDecompilerBanner(out), "vineflower", err

	case decJadx:
		cmd := exec.Command(decCmd, "-d", outDir, "--no-imports", primaryClass)
		if _, err := runCapture(cmd); err != nil {
			return nil, "jadx", err
		}
		out, err := readFirstJavaOutput(outDir)
		return stripDecompilerBanner(out), "jadx", err

	case decJavap:
		args := append([]string{"-c", "-p"}, allClasses...)
		cmd := exec.Command(decCmd, args...)
		out, err := runCapture(cmd)
		return out, "javap", err

	case decCustom:
		// Support either a command with `{class}` placeholder or `<cmd> <class>`
		var cmd *exec.Cmd
		if strings.Contains(decCmd, "{class}") {
			parts := strings.Fields(strings.ReplaceAll(decCmd, "{class}", primaryClass))
			if len(parts) == 0 {
				return nil, "custom", fmt.Errorf("empty --java-decompiler command")
			}
			cmd = exec.Command(parts[0], parts[1:]...)
		} else {
			parts := strings.Fields(decCmd)
			if len(parts) == 0 {
				return nil, "custom", fmt.Errorf("empty --java-decompiler command")
			}
			parts = append(parts, primaryClass)
			cmd = exec.Command(parts[0], parts[1:]...)
		}
		out, err := runCapture(cmd)
		return stripDecompilerBanner(out), "custom", err
	}
	return nil, "", fmt.Errorf("unsupported decompiler")
}

func runCapture(cmd *exec.Cmd) ([]byte, error) {
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return nil, fmt.Errorf("%s failed: %s", filepath.Base(cmd.Path), msg)
	}
	return stdout.Bytes(), nil
}

func readFirstJavaOutput(outDir string) ([]byte, error) {
	var found string
	_ = filepath.WalkDir(outDir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(p, ".java") && found == "" {
			found = p
		}
		return nil
	})
	if found == "" {
		return nil, fmt.Errorf("decompiler produced no .java output")
	}
	return os.ReadFile(found)
}

// stripDecompilerBanner removes leading /* Decompiled with ... */ header comments added by decompilers.
func stripDecompilerBanner(src []byte) []byte {
	trimmed := bytes.TrimLeft(src, " \t\r\n")
	for bytes.HasPrefix(trimmed, []byte("/*")) {
		end := bytes.Index(trimmed[2:], []byte("*/"))
		if end == -1 {
			break
		}
		trimmed = bytes.TrimLeft(trimmed[2+end+2:], " \t\r\n")
	}
	return trimmed
}
