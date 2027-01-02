package tui

import (
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The diff side by side (openspec/changes/archive/2027-01-02-side-diff): the file of the design's comps, and
// what its tests share.

const sideClientPath = "internal/upload/client.go"

// patchFile is the file at path with the hunks of a unified diff, tabs as they are.
func patchFile(t *testing.T, path, patch string) readmodel.DiffFile {
	t.Helper()
	f := readmodel.DiffFile{Path: termsafe.Text(path), Status: "modified", PathKey: [32]byte{1, byte(len(path))}}
	start := func(s string) (from, n int) {
		a, b, ok := strings.Cut(s[1:], ",")
		from, _ = strconv.Atoi(a)
		if n = 1; ok {
			n, _ = strconv.Atoi(b)
		}
		return from, n
	}
	old, now := 0, 0
	for _, l := range strings.Split(strings.TrimSuffix(patch, "\n"), "\n") {
		if strings.HasPrefix(l, "@@ ") {
			p := strings.Fields(l)
			var h readmodel.DiffHunk
			h.OldStart, h.OldLines = start(p[1])
			h.NewStart, h.NewLines = start(p[2])
			old, now = h.OldStart, h.NewStart
			f.Hunks = append(f.Hunks, h)
			continue
		}
		d := readmodel.DiffLine{Kind: "context", Text: termsafe.VisibleText(l[1:])}
		switch l[0] {
		case '+':
			d.Kind = "add"
		case '-':
			d.Kind = "del"
		}
		if d.Kind != "add" {
			d.Old = old
			old++
		}
		if d.Kind != "del" {
			d.New = now
			now++
		}
		h := &f.Hunks[len(f.Hunks)-1]
		h.Lines = append(h.Lines, d)
	}
	return f
}

// sideClient is the file of the design's comps.
func sideClient(t *testing.T) readmodel.DiffFile {
	t.Helper()
	b, err := os.ReadFile("testdata/side_client.diff")
	if err != nil {
		t.Fatal(err)
	}
	return patchFile(t, sideClientPath, string(b))
}

// sideModel is the diff's tab of a change with the comps' file and two more, side by side
// chosen, on a screen of w and h cells.
func sideModel(t *testing.T, w, h int, threads ...readmodel.Thread) *Model {
	t.Helper()
	added := patchFile(t, "internal/retry/retry_test.go", "@@ -0,0 +1,2 @@\n+package retry\n+// end")
	added.Status = "added"
	m := diffModel([]readmodel.DiffFile{sideClient(t), added, sampleFile()}, threads...)
	m.stack = nil
	m.pushView(m.newTabs(tabDiff))
	m.width, m.height = w, h
	m.sideBy = true
	m.fseen.marks = map[[32]byte][32]byte{}
	m.dview.build(m)
	return m
}

// onDiffLine puts the cursor on the line of kind numbered n (of the base for a removed one).
func onDiffLine(t *testing.T, m *Model, kind string, n int) {
	t.Helper()
	onRow(t, m, func(r row) bool {
		no := r.line.New
		if kind == "del" {
			no = r.line.Old
		}
		return r.kind == rowLine && r.line.Kind == kind && no == n
	})
	m.dview.settle()
}
