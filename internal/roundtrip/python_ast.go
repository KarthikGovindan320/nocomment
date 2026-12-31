package roundtrip

import (
	"bytes"
	"fmt"
	"os/exec"
	"strings"
)

// pythonASTScript runs under `python3 -I` (isolated mode).
// It ONLY parses the AST (never executes target code), strips docstrings/standalone string
// statements (inserting `pass` if a body becomes empty), and prints canonical source via ast.unparse.
const pythonASTScript = `
import ast, sys

keep_docs = (sys.argv[1] == "1")
src = sys.stdin.read()
tree = ast.parse(src)

def is_str_expr(node):
    return (
        isinstance(node, ast.Expr)
        and isinstance(node.value, ast.Constant)
        and isinstance(node.value.value, str)
    )

def clean_body(body, allow_empty=False):
    new_body = [n for n in body if not is_str_expr(n)]
    if not new_body and not allow_empty:
        new_body = [ast.Pass()]
    for n in new_body:
        strip_node(n)
    return new_body

def strip_node(node):
    if isinstance(node, ast.Module):
        node.body = clean_body(node.body, allow_empty=True)
        return
    for attr in ("body", "orelse", "finalbody"):
        if hasattr(node, attr):
            val = getattr(node, attr)
            if isinstance(val, list) and len(val) > 0:
                setattr(node, attr, clean_body(val, allow_empty=False))
    if isinstance(node, ast.Try) or (hasattr(ast, "TryStar") and isinstance(node, ast.TryStar)):
        for h in node.handlers:
            h.body = clean_body(h.body, allow_empty=False)
    if hasattr(ast, "Match") and isinstance(node, ast.Match):
        for c in node.cases:
            c.body = clean_body(c.body, allow_empty=False)

if not keep_docs:
    strip_node(tree)

ast.fix_missing_locations(tree)
out = ast.unparse(tree)
if out and not out.endswith("\n"):
    out += "\n"
sys.stdout.write(out)
`

func roundTripPython(src []byte, opts Options) (Result, error) {
	pyPath, err := exec.LookPath("python3")
	if err != nil {
		return Result{}, fmt.Errorf("python3 not found on PATH")
	}

	var shebang []byte
	if !opts.StripShebangs && len(src) >= 2 && src[0] == '#' && src[1] == '!' {
		if nl := bytes.IndexByte(src, '\n'); nl != -1 {
			shebang = src[:nl+1]
		} else {
			shebang = append(append([]byte{}, src...), '\n')
		}
	}

	keepArg := "0"
	if opts.KeepDocstrings {
		keepArg = "1"
	}

	cmd := exec.Command(pyPath, "-I", "-c", pythonASTScript, keepArg)
	cmd.Stdin = bytes.NewReader(src)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return Result{}, fmt.Errorf("python3 ast.unparse failed: %s", msg)
	}

	out := stdout.Bytes()
	if len(shebang) > 0 {
		combined := make([]byte, 0, len(shebang)+len(out))
		combined = append(combined, shebang...)
		combined = append(combined, out...)
		out = combined
	}

	return Result{
		Output:  out,
		Backend: "roundtrip:python-ast",
	}, nil
}
