package roundtrip

import (
	"bytes"
	"fmt"
	"go/format"
	"go/parser"
	"go/token"
)

func roundTripGo(filename string, src []byte) (Result, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, filename, src, 0)
	if err != nil {
		return Result{}, fmt.Errorf("go/parser failed: %w", err)
	}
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
