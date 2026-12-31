package roundtrip

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const pycDisassembleScript = `
import dis, io, marshal, sys, types

path = sys.argv[1]
with open(path, "rb") as f:
    data = f.read()

# Python 3.7+ .pyc header is 16 bytes (magic + bitfield + timestamp/hash + size)
code = marshal.loads(data[16:])

def strip_doc_const(co):
    consts = list(co.co_consts)
    new_consts = []
    for idx, c in enumerate(consts):
        if isinstance(c, types.CodeType):
            new_consts.append(strip_doc_const(c))
        elif idx == 0 and isinstance(c, str) and co.co_name != "<lambda>":
            # Strip module/class/function docstring constant stored at co_consts[0]
            new_consts.append(None)
        else:
            new_consts.append(c)
    return co.replace(co_consts=tuple(new_consts))

cleaned = strip_doc_const(code)
buf = io.StringIO()
dis.dis(cleaned, file=buf)
sys.stdout.write(buf.getvalue())
`

// DecompileArtifact decompiles or disassembles a compiled bytecode artifact (.class or .pyc)
// into comment-free text for auditing.
// Returns (outputBytes, outputExtSuffix, backendTag, err).
func DecompileArtifact(absPath string, kind string, opts Options) ([]byte, string, string, error) {
	switch kind {
	case "class":
		decKind, decCmd, err := resolveJavaDecompiler(opts.JavaDecompiler)
		if err != nil {
			// For .class artifacts, allow automatic javap -c -p fallback so it works out of the box with JDK!
			if javapPath, jErr := exec.LookPath("javap"); jErr == nil {
				decKind = decJavap
				decCmd = javapPath
			} else {
				return nil, "", "", err
			}
		}
		tmpOut, err := os.MkdirTemp("", "nocomment-class-*")
		if err != nil {
			return nil, "", "", err
		}
		defer os.RemoveAll(tmpOut)

		out, tag, err := decompileClassFile(decKind, decCmd, absPath, []string{absPath}, tmpOut)
		if err != nil {
			return nil, "", "", err
		}
		ext := ".decompiled.java"
		if decKind == decJavap {
			ext = ".javap.txt"
		}
		return out, ext, "decompile:" + tag, nil

	case "pyc":
		pyPath, err := exec.LookPath("python3")
		if err != nil {
			return nil, "", "", fmt.Errorf("python3 not found on PATH")
		}
		cmd := exec.Command(pyPath, "-I", "-c", pycDisassembleScript, absPath)
		var stdout, stderr bytes.Buffer
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			msg := strings.TrimSpace(stderr.String())
			if msg == "" {
				msg = err.Error()
			}
			return nil, "", "", fmt.Errorf("pyc disassemble failed (%s): %s", filepath.Base(absPath), msg)
		}
		return stdout.Bytes(), ".pyc.dis", "decompile:python-dis", nil
	}

	return nil, "", "", fmt.Errorf("unsupported compiled artifact kind %q", kind)
}
