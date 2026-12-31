package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KarthikGovindan320/nocomment/internal/walker"
)

func TestCLIStdoutPipeAndCheckMode(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := Run([]string{"--stdout", "--lang", "ts"}, strings.NewReader("// hidden\nconst a = 1;\n"), &stdout, &stderr)
	if code != 0 {
		t.Fatalf("expected exit 0, got %d (stderr=%s)", code, stderr.String())
	}
	if strings.TrimSpace(stdout.String()) != "const a = 1;" {
		t.Fatalf("unexpected stdout: %q", stdout.String())
	}

	// Create a temp repo and test --check, --json, --diff, and -i
	dir := t.TempDir()
	pyPath := filepath.Join(dir, "app.py")
	if err := os.WriteFile(pyPath, []byte("# comment\nx = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// --check should exit 1 before purge
	stdout.Reset()
	stderr.Reset()
	code = Run([]string{"--check", "--diff", dir}, nil, &stdout, &stderr)
	if code != 1 {
		t.Fatalf("expected --check exit 1 on dirty dir, got %d", code)
	}
	if !strings.Contains(stdout.String(), "-# comment") {
		t.Fatalf("expected unified diff output:\n%s", stdout.String())
	}

	// -i --json should purge in place and emit valid JSON report
	stdout.Reset()
	stderr.Reset()
	code = Run([]string{dir, "-i", "--json"}, nil, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("expected exit 0 for -i --json, got %d (stderr=%s)", code, stderr.String())
	}
	var rep walker.Report
	if err := json.Unmarshal(stdout.Bytes(), &rep); err != nil {
		t.Fatalf("invalid JSON report: %v\n%s", err, stdout.String())
	}
	if rep.FilesModified != 1 || rep.CommentsRemoved != 1 {
		t.Fatalf("unexpected JSON report stats: %+v", rep)
	}

	// --check should now exit 0!
	stdout.Reset()
	stderr.Reset()
	code = Run([]string{"--check", dir}, nil, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("expected --check exit 0 on clean dir, got %d (stdout=%s)", code, stdout.String())
	}
}

func TestCLIHelpVersionLanguages(t *testing.T) {
	for _, flag := range []string{"--help", "--version", "--languages", "--roundtrip-status"} {
		var out, errBuf bytes.Buffer
		if code := Run([]string{flag}, nil, &out, &errBuf); code != 0 {
			t.Fatalf("%s exited %d: %s", flag, code, errBuf.String())
		}
		if out.Len() == 0 {
			t.Fatalf("%s produced empty output", flag)
		}
	}
}

func TestCLIRoundTripToggleAndOverride(t *testing.T) {
	dir := t.TempDir()
	goPath := filepath.Join(dir, "main.go")
	src := "// sneaky\npackage main\nfunc   main( )  { }\n"
	if err := os.WriteFile(goPath, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}

	// Enabled with --roundtrip -> uses roundtrip:go-ast and canonicalizes whitespace
	outRT := filepath.Join(t.TempDir(), "out-rt")
	var stdout, stderr bytes.Buffer
	code := Run([]string{"--roundtrip", "--json", "-o", outRT, dir}, nil, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("--roundtrip failed (code=%d): %s", code, stderr.String())
	}
	var rep walker.Report
	if err := json.Unmarshal(stdout.Bytes(), &rep); err != nil {
		t.Fatalf("bad JSON: %v", err)
	}
	if rep.FilesRoundTripped != 1 {
		t.Fatalf("expected 1 round-tripped file, got %d", rep.FilesRoundTripped)
	}
	rtCode, _ := os.ReadFile(filepath.Join(outRT, "main.go"))
	if !strings.Contains(string(rtCode), "func main() {}") {
		t.Fatalf("expected canonical gofmt output in --roundtrip mode:\n%s", rtCode)
	}

	// Disabled with --roundtrip --no-roundtrip -> falls back to static lexer
	outStatic := filepath.Join(t.TempDir(), "out-static")
	stdout.Reset()
	stderr.Reset()
	code = Run([]string{"--roundtrip", "--no-roundtrip", "--json", "-o", outStatic, dir}, nil, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("--no-roundtrip failed (code=%d): %s", code, stderr.String())
	}
	var rep2 walker.Report
	if err := json.Unmarshal(stdout.Bytes(), &rep2); err != nil {
		t.Fatalf("bad JSON: %v", err)
	}
	if rep2.FilesRoundTripped != 0 {
		t.Fatalf("expected 0 round-tripped files with --no-roundtrip, got %d", rep2.FilesRoundTripped)
	}
	staticCode, _ := os.ReadFile(filepath.Join(outStatic, "main.go"))
	if !strings.Contains(string(staticCode), "func   main( )  { }") {
		t.Fatalf("expected static lexer to preserve original formatting:\n%s", staticCode)
	}
}
