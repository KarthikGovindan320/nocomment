package roundtrip

import (
	"bytes"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
)

const tsPrinterScript = `
const fs = require('fs');
const ts = require('typescript');
const filename = process.argv[1] || 'input.ts';
const src = fs.readFileSync(0, 'utf8');
const sf = ts.createSourceFile(filename, src, ts.ScriptTarget.Latest, false);
const printer = ts.createPrinter({ removeComments: true });
process.stdout.write(printer.printFile(sf));
`

func nodeHasTypeScript(nodePath string) bool {
	cmd := exec.Command(nodePath, "-e", "require('typescript')")
	return cmd.Run() == nil
}

func roundTripJSTS(filename, langName string, src []byte) (Result, error) {
	if esPath, err := exec.LookPath("esbuild"); err == nil {
		loader := inferEsbuildLoader(filename, langName)
		cmd := exec.Command(esPath, "--loader="+loader, "--legal-comments=none")
		cmd.Stdin = bytes.NewReader(src)
		var stdout, stderr bytes.Buffer
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			msg := strings.TrimSpace(stderr.String())
			if msg == "" {
				msg = err.Error()
			}
			return Result{}, fmt.Errorf("esbuild failed: %s", msg)
		}
		return Result{
			Output:  stdout.Bytes(),
			Backend: "roundtrip:esbuild",
		}, nil
	}

	if nodePath, err := exec.LookPath("node"); err == nil && nodeHasTypeScript(nodePath) {
		name := filepath.Base(filename)
		if name == "" {
			name = "input." + inferEsbuildLoader(filename, langName)
		}
		cmd := exec.Command(nodePath, "-e", tsPrinterScript, name)
		cmd.Stdin = bytes.NewReader(src)
		var stdout, stderr bytes.Buffer
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			msg := strings.TrimSpace(stderr.String())
			if msg == "" {
				msg = err.Error()
			}
			return Result{}, fmt.Errorf("typescript printer failed: %s", msg)
		}
		return Result{
			Output:  stdout.Bytes(),
			Backend: "roundtrip:tsc-ast",
		}, nil
	}

	return Result{}, fmt.Errorf("neither esbuild nor node+typescript found on PATH")
}

func inferEsbuildLoader(filename, langName string) string {
	switch strings.ToLower(filepath.Ext(filename)) {
	case ".tsx":
		return "tsx"
	case ".jsx":
		return "jsx"
	case ".ts", ".mts", ".cts":
		return "ts"
	case ".js", ".mjs", ".cjs":
		return "js"
	}
	switch strings.ToLower(langName) {
	case "tsx":
		return "tsx"
	case "jsx":
		return "jsx"
	case "typescript":
		return "ts"
	default:
		return "js"
	}
}
