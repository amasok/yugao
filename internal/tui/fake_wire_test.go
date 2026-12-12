package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
)

// The fakes the drawing tests run on read like wire (#147 段 6b): the board, the overview
// (with a thread of the agent's, whatever its body), the commits, the diff and the file
// of newFixture's and mdFixture's changes are the same, but for the ids, the oids and the
// times. A fake that drifted from the real reads would let a drawing test pass on what
// the TUI never gets.
func TestFakeMatchesWire(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	bodies := append([]string{"\xe2\x80\xae● あなた\U000E0041", "a\x1b]52;c;ZXZpbA==\x07b", evil, mdBody}, markBodies...)

	t.Run("newFixture", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		q, c := fakeFixture()
		for i, body := range bodies {
			if _, err := f.other.Review.AddComment(ctx, agent, app.CommentInput{Change: f.change, Body: body}); err != nil {
				t.Fatal(err)
			}
			c.ov.Threads = append(c.ov.Threads, fakeWholeThread(fmt.Sprint("th_", i), fakeComment(fmt.Sprint("cm_", i), agent, body)))
		}
		// A thread on lines, and the user's draft on one.
		if _, err := f.other.Review.AddComment(ctx, agent, app.CommentInput{Change: f.change, Path: "a.go", Side: "RIGHT", StartLine: 1, Line: 3, Body: "上に\nできる"}); err != nil {
			t.Fatal(err)
		}
		c.ov.Threads = append(c.ov.Threads, fakeLineThread("th_l", "a.go", "RIGHT", 1, 3, fakeComment("cm_l", agent, "上に\nできる")))
		if _, err := f.tui.Review.AddComment(ctx, me, app.CommentInput{Change: f.change, Path: "a.go", Side: "LEFT", StartLine: 4, Line: 4, Body: "消すの?"}); err != nil {
			t.Fatal(err)
		}
		c.ov.Threads = append(c.ov.Threads, fakeLineThread("th_d", "a.go", "LEFT", 4, 4, fakeComment("cm_d", me, "消すの?")))
		sameReads(t, f, q, c, "a.go")
	})
	for name, head := range previewFiles {
		t.Run("mdFixture/"+name, func(t *testing.T) {
			t.Parallel()
			f := mdFixture(t, "base\n", head)
			q, c := fakeMD("base\n", head)
			sameReads(t, f, q, c, "docs/d.md")
		})
	}
}

// sameReads fails when what q answers for c is not what f's Query answers for its change.
func sameReads(t *testing.T, f *fixture, q *fakeQuery, c *fakeChange, path string) {
	t.Helper()
	ctx := context.Background()
	real, fake := f.tui.Query, Reads(q)
	same := func(what string, r, k any) {
		t.Helper()
		rj, _ := json.MarshalIndent(r, "", " ")
		kj, _ := json.MarshalIndent(k, "", " ")
		if string(rj) != string(kj) {
			t.Errorf("%s: wire\n%s\nfake\n%s", what, rj, kj)
		}
	}
	rb, err := real.Board(ctx, me)
	if err != nil {
		t.Fatal(err)
	}
	kb, _ := fake.Board(ctx, me)
	for i := range rb {
		rb[i] = normItem(rb[i])
	}
	for i := range kb {
		kb[i] = normItem(kb[i])
	}
	same("board", rb, kb)
	ro, err := real.Overview(ctx, me, f.change)
	if err != nil {
		t.Fatal(err)
	}
	ko, _ := fake.Overview(ctx, me, c.ov.ID)
	for _, ov := range []readmodel.Overview{ro, ko} {
		for _, th := range ov.Threads {
			if th.Anchor != nil && th.Anchor.CommitOID != ov.HeadOID {
				t.Errorf("a thread made on %s, the head is %s", th.Anchor.CommitOID, ov.HeadOID)
			}
		}
	}
	same("overview", normOverview(ro), normOverview(ko))
	rc, err := real.Commits(ctx, f.change)
	if err != nil {
		t.Fatal(err)
	}
	kc, _ := fake.Commits(ctx, c.ov.ID)
	for i := range rc {
		rc[i].OID = ""
	}
	for i := range kc {
		kc[i].OID = ""
	}
	same("commits", rc, kc)
	for _, p := range []string{"", path} {
		rd, err := real.Diff(ctx, f.change, p)
		if err != nil {
			t.Fatal(err)
		}
		kd, _ := fake.Diff(ctx, c.ov.ID, p)
		rd.BaseOID, rd.HeadOID, kd.BaseOID, kd.HeadOID = "", "", "", ""
		same("diff of "+p, rd, kd)
	}
	rf, rerr := real.File(ctx, f.change, path, 1<<20)
	kf, kerr := fake.File(ctx, c.ov.ID, path, 1<<20)
	if rerr != nil || kerr != nil || string(rf.Data) != string(kf.Data) || rf.HeadOID != ro.HeadOID || kf.HeadOID != ko.HeadOID {
		t.Errorf("file %s: wire %q %v, fake %q %v", path, rf.Data, rerr, kf.Data, kerr)
	}
	if _, err := fake.File(ctx, c.ov.ID, path, len(kf.Data)-1); len(kf.Data) > 0 && err == nil {
		t.Errorf("the fake read %s over its limit", path)
	}
}

func normItem(it readmodel.BoardItem) readmodel.BoardItem {
	it.ID, it.Repo, it.BaseOID, it.HeadOID, it.ReviewedOID = "", "", "", "", ""
	it.UpdatedAt, it.HandedOffAt = time.Time{}, time.Time{}
	return it
}

func normOverview(ov readmodel.Overview) readmodel.Overview {
	ov.BoardItem = normItem(ov.BoardItem)
	ths := make([]readmodel.Thread, len(ov.Threads))
	for i, th := range ov.Threads {
		th.ID = ""
		if a := th.Anchor; a != nil {
			cp := *a
			cp.CommitOID = ""
			th.Anchor = &cp
		}
		cs := make([]readmodel.Comment, len(th.Comments))
		for j, c := range th.Comments {
			c.ID, c.CreatedAt = "", ""
			cs[j] = c
		}
		th.Comments = cs
		ths[i] = th
	}
	ov.Threads = ths
	return ov
}
