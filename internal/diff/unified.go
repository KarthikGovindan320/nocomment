package diff

import (
	"fmt"
	"strings"
)

type opKind int

const (
	opEqual opKind = iota
	opDelete
	opInsert
)

type editOp struct {
	kind opKind
	text string
	oldN int // 1-based line number in old
	newN int // 1-based line number in new
}

// Unified returns a unified diff with 3 lines of context, or "" if identical.
func Unified(path string, oldBytes, newBytes []byte) string {
	oldLines := splitLines(string(oldBytes))
	newLines := splitLines(string(newBytes))

	// Trim common prefix and suffix to keep LCS table small and fast.
	prefix := 0
	for prefix < len(oldLines) && prefix < len(newLines) && oldLines[prefix] == newLines[prefix] {
		prefix++
	}
	oldEnd := len(oldLines)
	newEnd := len(newLines)
	for oldEnd > prefix && newEnd > prefix && oldLines[oldEnd-1] == newLines[newEnd-1] {
		oldEnd--
		newEnd--
	}

	if prefix == len(oldLines) && prefix == len(newLines) {
		return ""
	}

	var ops []editOp
	for i := 0; i < prefix; i++ {
		ops = append(ops, editOp{kind: opEqual, text: oldLines[i], oldN: i + 1, newN: i + 1})
	}

	midOld := oldLines[prefix:oldEnd]
	midNew := newLines[prefix:newEnd]

	// Guard against huge O(N*M) tables on giant generated files.
	if len(midOld)*len(midNew) > 4_000_000 {
		for i, l := range midOld {
			ops = append(ops, editOp{kind: opDelete, text: l, oldN: prefix + i + 1, newN: prefix + 1})
		}
		for j, l := range midNew {
			ops = append(ops, editOp{kind: opInsert, text: l, oldN: oldEnd + 1, newN: prefix + j + 1})
		}
	} else {
		midOps := lcsDiff(midOld, midNew, prefix+1, prefix+1)
		ops = append(ops, midOps...)
	}

	for i := 0; i < len(oldLines)-oldEnd; i++ {
		ops = append(ops, editOp{
			kind: opEqual,
			text: oldLines[oldEnd+i],
			oldN: oldEnd + i + 1,
			newN: newEnd + i + 1,
		})
	}

	return formatHunks(path, ops, 3)
}

func splitLines(s string) []string {
	if s == "" {
		return nil
	}
	raw := strings.Split(s, "\n")
	if len(raw) > 0 && raw[len(raw)-1] == "" {
		raw = raw[:len(raw)-1]
	}
	return raw
}

func lcsDiff(a, b []string, oldBase, newBase int) []editOp {
	m, n := len(a), len(b)
	dp := make([][]int, m+1)
	for i := range dp {
		dp[i] = make([]int, n+1)
	}
	for i := m - 1; i >= 0; i-- {
		for j := n - 1; j >= 0; j-- {
			if a[i] == b[j] {
				dp[i][j] = dp[i+1][j+1] + 1
			} else if dp[i+1][j] >= dp[i][j+1] {
				dp[i][j] = dp[i+1][j]
			} else {
				dp[i][j] = dp[i][j+1]
			}
		}
	}

	var ops []editOp
	i, j := 0, 0
	for i < m && j < n {
		if a[i] == b[j] {
			ops = append(ops, editOp{kind: opEqual, text: a[i], oldN: oldBase + i, newN: newBase + j})
			i++
			j++
		} else if dp[i+1][j] >= dp[i][j+1] {
			ops = append(ops, editOp{kind: opDelete, text: a[i], oldN: oldBase + i, newN: newBase + j})
			i++
		} else {
			ops = append(ops, editOp{kind: opInsert, text: b[j], oldN: oldBase + i, newN: newBase + j})
			j++
		}
	}
	for i < m {
		ops = append(ops, editOp{kind: opDelete, text: a[i], oldN: oldBase + i, newN: newBase + j})
		i++
	}
	for j < n {
		ops = append(ops, editOp{kind: opInsert, text: b[j], oldN: oldBase + i, newN: newBase + j})
		j++
	}
	return ops
}

func formatHunks(path string, ops []editOp, ctx int) string {
	type span struct{ start, end int }
	var hunks []span

	for i, op := range ops {
		if op.kind == opEqual {
			continue
		}
		s := i - ctx
		if s < 0 {
			s = 0
		}
		e := i + ctx + 1
		if e > len(ops) {
			e = len(ops)
		}
		if len(hunks) > 0 && s <= hunks[len(hunks)-1].end {
			if e > hunks[len(hunks)-1].end {
				hunks[len(hunks)-1].end = e
			}
		} else {
			hunks = append(hunks, span{start: s, end: e})
		}
	}

	if len(hunks) == 0 {
		return ""
	}

	var b strings.Builder
	fmt.Fprintf(&b, "--- a/%s\n+++ b/%s\n", path, path)
	for _, h := range hunks {
		slice := ops[h.start:h.end]
		oldStart := slice[0].oldN
		newStart := slice[0].newN
		oldCount, newCount := 0, 0
		for _, op := range slice {
			switch op.kind {
			case opEqual:
				oldCount++
				newCount++
			case opDelete:
				oldCount++
			case opInsert:
				newCount++
			}
		}
		fmt.Fprintf(&b, "@@ -%d,%d +%d,%d @@\n", oldStart, oldCount, newStart, newCount)
		for _, op := range slice {
			switch op.kind {
			case opEqual:
				b.WriteString(" ")
				b.WriteString(op.text)
				b.WriteByte('\n')
			case opDelete:
				b.WriteString("-")
				b.WriteString(op.text)
				b.WriteByte('\n')
			case opInsert:
				b.WriteString("+")
				b.WriteString(op.text)
				b.WriteByte('\n')
			}
		}
	}
	return b.String()
}
