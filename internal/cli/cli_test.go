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
	for _, flag := range []string{"--help", "--version", "--languages"} {
		var out, errBuf bytes.Buffer
		if code := Run([]string{flag}, nil, &out, &errBuf); code != 0 {
			t.Fatalf("%s exited %d: %s", flag, code, errBuf.String())
		}
		if out.Len() == 0 {
			t.Fatalf("%s produced empty output", flag)
		}
	}
}
