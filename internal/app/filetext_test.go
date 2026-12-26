package app

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/gitrepo"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/testenv"
)

// between points x's change at the commits base and head of its real repository.
func (x *realTouch) between(base, head string) {
	x.t.Helper()
	if _, err := x.f.db(x.t).Exec(`UPDATE changes SET base_oid = ?, head_oid = ?`, base, head); err != nil {
		x.t.Fatal(err)
	}
	g, err := gitrepo.Open(context.Background(), testenv.New(x.t), x.r.Dir)
	if err != nil {
		x.t.Fatal(err)
	}
	x.f.reopen(x.t)
	_, x.q = New(testStore{x.f.st}, g, x.f.clock, fakeLinks{})
}

// Every line of the diff of real files is the same line of the side FileText reads, whatever
// is in it: that is what the diff's colours are put on by.
func TestFileTextIsTheDiffsLines(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	x := newRealTouch(t)
	odd := "a\r\nb \u202e c\n\x1b[31mred\x1b[0m\n\tt\u200b\nbad \xff\n全角\n"
	x.r.Write("odd.go", odd+strings.Repeat("same\n", 20)+"end")
	x.r.Write("old.go", numbered(40, nil)+"moved\n")
	x.r.Write("gone.go", "gone\n")
	x.r.Write("big.go", strings.Repeat("0123456789abcde\n", MaxFileText/16)+"x\n")
	x.r.Write("just.go", strings.Repeat("0123456789abcde\n", MaxFileText/16-1)+"0123456789abcd\n")
	base := x.r.Commit("base 2")
	x.r.Write("odd.go", odd+"new\r\n"+strings.Repeat("same\n", 20)+"end 2\n")
	x.r.Git("rm", "-q", "old.go", "gone.go")
	x.r.Write("new.go", numbered(40, map[int]string{3: "three"})+"moved\n")
	x.r.Write("made.go", "made")
	x.r.Write("big.go", strings.Repeat("0123456789abcde\n", MaxFileText/16)+"y\n")
	x.r.Write("just.go", strings.Repeat("0123456789abcde\n", MaxFileText/16-1)+"0123456789abcX\n")
	head := x.r.Commit("head 2")
	x.between(base, head)

	d, err := x.q.DiffRange(ctx, pubUser, DiffInput{Change: x.f.change})
	if err != nil {
		t.Fatal(err)
	}
	// Which sides are read.
	want := map[string][2]bool{"odd.go": {true, true}, "new.go": {true, true}, "gone.go": {true, false}, "made.go": {false, true},
		"big.go": {false, false}, "just.go": {true, true}}
	if len(d.Files) != len(want) {
		t.Fatalf("%d files in the diff", len(d.Files))
	}
	for _, f := range d.Files {
		got, err := x.q.FileText(ctx, pubUser, DiffInput{Change: x.f.change, Path: f.Path.String()})
		if err != nil {
			t.Errorf("%s: %v", f.Path, err)
			continue
		}
		if got.BaseOID != base || got.HeadOID != head {
			t.Errorf("%s: of %s and %s", f.Path, got.BaseOID, got.HeadOID)
		}
		if sides := [2]bool{got.Base.Read, got.Head.Read}; sides != want[f.Path.String()] {
			t.Errorf("%s: read %v, want %v", f.Path, sides, want[f.Path.String()])
		}
		n := 0
		for _, h := range f.Hunks {
			for _, l := range h.Lines {
				for _, s := range []struct {
					side readmodel.SideText
					at   int
				}{{got.Base, l.Old}, {got.Head, l.New}} {
					if !s.side.Read || s.at == 0 {
						continue
					}
					if n++; s.at > len(s.side.Lines) || s.side.Lines[s.at-1] != l.Text {
						t.Errorf("%s: line %d is not the diff's %q", f.Path, s.at, l.Text)
					}
				}
			}
		}
		if n == 0 && f.Path != "big.go" {
			t.Errorf("%s: no line looked at", f.Path)
		}
	}
	// A file out of the diff, or no file, is not read.
	for _, path := range []string{"a.go", "", "../a.go", "old.go", "/etc/hosts"} {
		if got, err := x.q.FileText(ctx, pubUser, DiffInput{Change: x.f.change, Path: path}); !errors.Is(err, errPathNotInDiff) || got.Base.Read || got.Head.Read {
			t.Errorf("%q: %v", path, err)
		}
	}
	stopped, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := x.q.FileText(stopped, pubUser, DiffInput{Change: x.f.change, Path: "odd.go"}); err == nil {
		t.Error("read after it was stopped")
	}
}

// A path shown other than it is names no file.
func TestFileTextOfAnAlteredPath(t *testing.T) {
	t.Parallel()
	x := newRealTouch(t)
	base := x.r.Head()
	x.r.Write("a\u202eb.go", "x\n")
	x.between(base, x.r.Commit("odd path"))
	d, err := x.q.Diff(context.Background(), x.f.change, "")
	if err != nil || len(d.Files) != 1 || !d.Files[0].PathAltered {
		t.Fatalf("%+v %v", d.Files, err)
	}
	if _, err := x.q.FileText(context.Background(), pubUser, DiffInput{Change: x.f.change, Path: d.Files[0].Path.String()}); !errors.Is(err, errPathNotInDiff) {
		t.Errorf("read: %v", err)
	}
}
