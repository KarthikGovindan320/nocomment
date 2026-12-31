# nocomment

**Read the code, not the commentary.**

`nocomment` is a fast, zero-dependency CLI that performs a deterministic depth-first traversal over any folder or repository and systematically strips all comments, docstrings, and (optionally) documentation/report/agent-instruction files.

## Why

In the era of AI-assisted engineering and automated code audits, comments and prose files can bias reviewers—or outright prompt-inject coding agents into skipping files, trusting misleading justifications, or refusing to inspect suspicious behavior.

`nocomment` strips a codebase down to executable ground truth so humans and AI agents judge code strictly by what it **does**, not what its comments **claim**.

- **Zero third-party dependencies** — pure Go standard library, auditable in minutes.
- **Lexer-aware, not naive regex** — preserves strings, URLs (`"https://..."`), raw strings, JS/TS template literals & regexes, Rust lifetimes & nested comments, Python f-strings, SQL dollar-quoted strings, shell heredocs, and prevents token gluing (`return/*c*/1` → `return 1`).
- **Python syntax-safe** — strips module, class, function, and standalone docstrings, automatically inserting `pass` if removing a docstring leaves a block empty.
- **Shebang auto-detection** — automatically detects extensionless Unix scripts (`#!/usr/bin/env python3`, `#!/bin/bash`, `#!/usr/bin/env node`, etc.).
- **Anti-steganography (`--sanitize-unicode`)** — strips invisible Unicode Tag prompt injections (`U+E0000`–`U+E007F`), Trojan Source bidi overrides (`U+202A`–`U+202E`, `U+2066`–`U+2069`), Variation Selectors Supplement, and zero-width watermarking characters.
- **Safe by default** — defaults to `--dry-run`; never mutates files unless you pass `-i`/`--in-place` or `-o`/`--out <dir>`.
- **Toggleable doc & agent-file purging** — `keep`, `remove`, or `move` (quarantine) `.md`, `.pdf`, `.docx`, `CLAUDE.md`, `AGENTS.md`, `.cursorrules`, and custom extensions.

## Install

```bash
go install github.com/KarthikGovindan320/nocomment/cmd/nocomment@latest
```

Or build from source:

```bash
git clone https://github.com/KarthikGovindan320/nocomment.git
cd nocomment
make build
./nocomment --help
```

## Quickstart

```bash
# 1. Dry-run preview (safe default — touches nothing)
nocomment ./some-repo

# 2. Preview unified diffs before touching anything
nocomment --diff ./some-repo

# 3. Create a clean copy for AI auditing (purging comments, invisible Unicode stego, and moving docs)
nocomment ./some-repo -o ./some-repo-clean --sanitize-unicode --docs move --docs-dir ./some-repo-docs

# 4. Purge comments, docstrings, and all .md/.pdf/agent files in place
nocomment -i ./some-repo --docs remove

# 5. Purge only .md and .pdf files alongside comments/docstrings, pruning empty doc folders
nocomment -i ./some-repo --docs remove --doc-ext .md,.pdf --prune-empty-dirs

# 6. Preserve exact line numbers (great for correlating stack traces / audit line refs)
nocomment ./some-repo -o ./some-repo-clean --preserve-lines

# 7. CI check (exits 1 if any comments, docstrings, or matched doc files remain)
nocomment --check --docs remove ./src

# 8. Unix pipe / single-file stdout filter
cat app.ts | nocomment --stdout --lang ts
nocomment --stdout script.py
```

## Docs & Non-Code Handling (`--docs`)

Control non-code prose, reports, and agent-instruction files independently of source stripping:

| Flag | Behavior |
|---|---|
| `--docs keep` *(default)* | Leave documentation files untouched |
| `--docs remove` | Delete matched doc files (or omit them in `--out` mode) |
| `--docs move` | Move matched doc files to `--docs-dir` preserving relative paths (in `--out` mode, copies to `--docs-dir` without mutating source) |

### Doc Groups (`--doc-groups`)

Default groups: `markdown,reports,agent`.

- `markdown`: `.md`, `.mdx`, `.markdown`, `.mdown`, `.mkd`, `.rst`, `.adoc`, `.asciidoc`, `.org`
- `reports`: `.pdf`, `.doc`, `.docx`, `.rtf`, `.odt`, `.ppt`, `.pptx`, `.odp`, `.epub`
- `agent`: `CLAUDE.md`, `AGENTS.md`, `GEMINI.md`, `CURSOR.md`, `COPILOT.md`, `SKILL.md`, `PROMPT.md`, `SYSTEM.md`, `.cursorrules`, `.windsurfrules`, `.clinerules`, `.roorules`, `.cursor/rules/*`, `.claude/*`, `.github/copilot-instructions.md`
- `text`: `.txt` (safely skips `CMakeLists.txt`, `requirements.txt`, `constraints.txt`, `robots.txt`)
- `all`: all groups above

Or specify exact extensions with `--doc-ext .md,.pdf,.docx`.

## Supported Languages

Run `nocomment --languages` for the complete list (**65+ languages & formats**, plus shebang detection for extensionless scripts):

- **C-family & Systems:** C, C++, CUDA, Objective-C / Objective-C++ (with automatic `.m` disambiguation vs MATLAB), Go, Rust (nested `/* */`, raw strings, lifetimes), Zig, Odin, C#, Java, Kotlin, Scala, Swift, Dart, Groovy/Gradle, Verilog/SystemVerilog, VHDL, Fortran, GLSL/WGSL
- **Web & Scripting:** JavaScript, TypeScript, JSX/TSX (`{/* */}`), Astro (frontmatter + template + embedded `<script>`/`<style>`), Python (comments + docstrings + automatic `pass`), Starlark/Bazel, PHP, Ruby (`=begin`/`=end`), Perl (POD), Shell/Bash/Zsh (heredocs, `$#`), Batch, Elixir (`@doc`/`@moduledoc`), Julia (`#= =#`), Nim (`#[ ]#`), Crystal, Gleam, PowerShell (`<# #>`), Lua (`--[=[ ]=]`), R
- **Markup, Styles & Data:** HTML, XML, SVG, Vue, Svelte (including embedded `<script>` and `<style>`), CSS, SCSS, Less, GraphQL, Prisma, YAML, TOML, JSONC/JSON5, INI/Conf, Dotenv, LaTeX, Typst
- **Infra, Query & Functional:** SQL (`$$...$$`), Dockerfile, Makefile, Justfile, CMake, Nix, Nginx/Apache, HCL/Terraform, Protobuf, Solidity, Move/Cairo, Haskell (`{- -}`), OCaml (`(* *)`), F# (`//` + `(* *)`), Lisp/Clojure/Scheme/Asm, Erlang, MATLAB

## Compile / AST Round-Trip Mode (`--roundtrip`)

By default, `nocomment` uses its fast, built-in static lexers (zero subprocesses, zero toolchains required).

For even stronger canonicalization — stripping comments **plus** normalizing formatting/whitespace fingerprints (and in Java, stripping local variable names via bytecode) — enable **compile / AST round-trip mode** with `--roundtrip` (or disable/override it with `--no-roundtrip`):

```bash
# Check which compiler/AST/decompiler backends are installed locally
nocomment --roundtrip-status

# Reconstruct Go/Python/Java/JS/TS via compiler/AST round-trip into a clean copy
nocomment ./some-repo -o ./some-repo-clean --roundtrip

# Restrict round-trip to specific languages (static lexer used for everything else)
nocomment ./some-repo -o ./some-repo-clean --roundtrip --roundtrip-langs go,python

# Java bytecode round-trip (javac -g:none -proc:none -> decompiler)
nocomment ./java-repo -o ./java-clean --roundtrip --java-decompiler cfr
nocomment ./java-repo -o ./java-clean --roundtrip --java-decompiler "java -jar /path/to/cfr.jar"
nocomment ./java-repo -o ./java-clean --roundtrip --java-decompiler javap

# Also decompile/disassemble pre-compiled .class and .pyc artifacts in the target folder
nocomment ./build-artifacts -o ./audit-out --decompile-artifacts

# Fail loudly if a round-trip backend is missing or fails (no static fallback)
nocomment ./some-repo -o ./some-repo-clean --roundtrip --roundtrip-strict
```

| Language | Round-Trip Backend | Safety Guarantees |
|---|---|---|
| **Go** | Built-in `go/parser` + `go/format` | Zero external tools, zero execution; strips all comments + `gofmt`-canonicalizes whitespace |
| **Python** | `python3 -I` (`ast.parse` → docstring removal → `ast.unparse`) | Isolated mode (`-I`), pure AST transform, **never executes target code** |
| **Java** | `javac -g:none -proc:none` + `vineflower` / `cfr` / `jadx` / `javap` / custom cmd | `-proc:none` blocks compile-time annotation processor execution; `-g:none` strips debug tables & local variable names |
| **JS / TS** | `esbuild --legal-comments=none` or `node` + `typescript` (`ts.createPrinter`) | Pure syntax parse & print, zero execution |
| **`.class` / `.pyc`** | `--decompile-artifacts` via Java decompiler/`javap` or Python `dis` (with docstring `co_consts` stripped) | Requires `-o/--out` or `--dry-run` (never writes generated files in place) |

## Directives & Escape Hatches

- Line-1 shebangs (`#!/usr/bin/env python3`) are preserved by default; pass `--strip-shebangs` to remove them too.
- `--keep-directives` preserves compiler/tool directives (`//go:build`, `//go:embed`, `//go:generate`, `# coding:`, `# syntax=`, `/// <reference`, `// @ts-...`, `SPDX-License-Identifier:`).
- `--keep-pattern <regex>` (repeatable) preserves any comment matching a custom regex.
- `--keep-docstrings` strips `#` comments while keeping Python/Elixir docstrings.
- `.git/`, `.hg/`, and `.svn/` are always protected. `.gitignore` and common vendor/build folders (`node_modules`, `target`, `dist`, `__pycache__`, `.venv`, etc.) are skipped by default (override with `--no-gitignore` / `--no-default-ignores`).

## License

MIT
