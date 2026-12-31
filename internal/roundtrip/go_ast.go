package roundtrip

import (
	"bytes"
	"fmt"
	"go/format"
	"go/parser"
	"go/token"
)

// roundTripGo parses Go source via the Go compiler's AST (mode 0 = drop all comments)
// and formats it back to canonical gofmt output.
func roundTripGo(filename string, src []byte) (Result, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, filename, src, 0)
	if err != nil {
		return Result{}, fmt.Errorf("go/parser failed: %w", err)
	}
	// Explicitly clear any residual comment groups.
	file.Comments = nil

	var buf bytes.Buffer
	if err := format.Node(&buf, fset, file); err != nil {
		return Result{}, fmt.Errorf("go/format failed: %w", err)
	}
	return Result{
		Output:  buf.Bytes(),
		Backend: "roundtrip:go-ast",
	}, nil
}
