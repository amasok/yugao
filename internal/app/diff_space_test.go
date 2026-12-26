package app

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/anchor"
)

// spacedLine is changedLine with old and new for its line 2.
func spacedLine(path, old, new string) anchor.File {
	f := changedLine(path)
	f.Hunks[0].Lines[1].Text, f.Hunks[0].Lines[2].Text = old, new
	return f
}

// The spaces of a diff are told by its files' numbers, of the lines as git gave them, and of
// no other diff than the one asked for.
func TestDiffSpaces(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newRefStart(t)
	id := string(f.c.ID)
	d, err := f.query.DiffRange(ctx, pubUser, DiffInput{Change: id})
	if err != nil {
		t.Fatal(err)
	}
	f.git.setDiff(d.BaseOID, d.HeadOID,
		spacedLine("a.go", "x", "\tx"), changedLine("b.go"), spacedLine("c.py", "x", "\tx"),
		// The two are shown the same (termsafe), and are not.
		spacedLine("d.go", "x\x1b", "\tx\u241b"))
	f.query.diffs = &diffMemo{}
	in := DiffSpacesInput{DiffInput: DiffInput{Change: id}, Base: d.BaseOID, Head: d.HeadOID}
	sp, err := f.query.DiffSpaces(ctx, pubUser, in)
	if err != nil {
		t.Fatal(err)
	}
	if len(sp.Files) != 4 || sp.Hidden != 1 {
		t.Fatalf("spaces %+v", sp)
	}
	if a := sp.Files[0]; !a.Only || a.Hidden != 1 || !slices.Equal(a.Hunks[0].Pairs, [][2]int{{1, 2}}) || !a.Hunks[0].Only {
		t.Errorf("a.go %+v", a)
	}
	for i, kept := range map[int]int{1: 0, 2: 1, 3: 0} {
		if s := sp.Files[i]; s.Only || s.Hidden != 0 || s.Kept != kept || len(s.Hunks) != 1 {
			t.Errorf("file %d: %+v", i, s)
		}
	}
	one := in
	one.Path = "c.py"
	if sp, err := f.query.DiffSpaces(ctx, pubUser, one); err != nil || len(sp.Files) != 1 || sp.Files[0].Kept != 1 {
		t.Errorf("one file: %+v %v", sp, err)
	}
	for name, bad := range map[string]func(*DiffSpacesInput){
		"base": func(in *DiffSpacesInput) { in.Base = strings.Repeat("9", 40) },
		"head": func(in *DiffSpacesInput) { in.Head = strings.Repeat("9", 40) },
	} {
		other := in
		bad(&other)
		if _, err := f.query.DiffSpaces(ctx, pubUser, other); !errors.Is(err, ErrChanged) {
			t.Errorf("another %s: %v", name, err)
		}
	}
	in.Change = "chg_none"
	if _, err := f.query.DiffSpaces(ctx, pubUser, in); err == nil {
		t.Error("no such change, and no error")
	}
}
