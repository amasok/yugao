package app

import (
	"context"
	"encoding/binary"
	"errors"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// Only the TUI's user marks a file seen; every other writer is refused and nothing is written.
func TestMarkFileSeenIsTheUsers(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	ov, err := f.query.Overview(ctx, pubUser, f.change)
	if err != nil {
		t.Fatal(err)
	}
	in := FileSeenInput{Change: f.change, Base: ov.BaseOID, Head: ov.HeadOID, PathKey: [32]byte{1}, Digest: [32]byte{2}, Seen: true}
	for _, by := range []actor.Actor{pubAgent, actor.AgentCLI, actor.UserWeb, actor.UserChrome, actor.UserAuto, "github:x", "x"} {
		if err := f.review.MarkFileSeen(ctx, by, in); err == nil {
			t.Errorf("%s marked a file seen", by)
		}
	}
	if got, err := f.query.FileSeen(ctx, pubUser, f.change); err != nil || len(got) != 0 {
		t.Fatalf("refused, and marked: %v %v", got, err)
	}
	if err := f.review.MarkFileSeen(ctx, pubUser, in); err != nil {
		t.Fatal(err)
	}
	if got, err := f.query.FileSeen(ctx, pubUser, f.change); err != nil || len(got) != 1 || got[in.PathKey] != in.Digest {
		t.Fatalf("marked = %v %v", got, err)
	}
	// The diff is another now: neither marked nor taken off.
	for name, bad := range map[string]func(*FileSeenInput){
		"base": func(in *FileSeenInput) { in.Base = in.Head }, "head": func(in *FileSeenInput) { in.Head = in.Base },
		"none": func(in *FileSeenInput) { in.Base, in.Head = "", "" },
	} {
		for _, seen := range []bool{true, false} {
			old := in
			bad(&old)
			old.Seen, old.Digest = seen, [32]byte{9}
			if err := f.review.MarkFileSeen(ctx, pubUser, old); !errors.Is(err, ErrChanged) {
				t.Errorf("another %s: %v, want ErrChanged", name, err)
			}
		}
	}
	if got, _ := f.query.FileSeen(ctx, pubUser, f.change); got[in.PathKey] != in.Digest {
		t.Errorf("the mark moved: %v", got)
	}
	in.Seen = false
	if err := f.review.MarkFileSeen(ctx, pubUser, in); err != nil {
		t.Fatal(err)
	}
	if got, _ := f.query.FileSeen(ctx, pubUser, f.change); len(got) != 0 {
		t.Errorf("taken off = %v", got)
	}
	// It is no record of what is sent (send_seen).
	if n := f.countRows(t, `SELECT count(*) FROM send_seen`); n != 0 {
		t.Errorf("%d rows of send_seen", n)
	}
}

// Past the limit, the marks of the files not in the diff now go first; when all are in it,
// the mark is refused and the others stay.
func TestMarkFileSeenLimit(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	ov, err := f.query.Overview(ctx, pubUser, f.change)
	if err != nil {
		t.Fatal(err)
	}
	key := func(i int) (k [32]byte) {
		binary.BigEndian.PutUint32(k[:], uint32(i))
		return k
	}
	var all [][32]byte
	tx, err := f.db(t).Begin()
	if err != nil {
		t.Fatal(err)
	}
	for i := range review.MaxSeenFiles {
		k := key(i)
		all = append(all, k)
		if _, err := tx.Exec(`INSERT INTO file_seen VALUES (?, ?, zeroblob(32))`, f.change, k[:]); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	in := FileSeenInput{Change: f.change, Base: ov.BaseOID, Head: ov.HeadOID, PathKey: key(review.MaxSeenFiles), Seen: true}
	in.Files = append(all, in.PathKey)
	if err := f.review.MarkFileSeen(ctx, pubUser, in); !errors.Is(err, errSeenFilesFull) {
		t.Fatalf("all in the diff: %v", err)
	}
	again := in
	again.PathKey = key(3)
	if err := f.review.MarkFileSeen(ctx, pubUser, again); err != nil {
		t.Errorf("a file marked already: %v", err)
	}
	if got, _ := f.query.FileSeen(ctx, pubUser, f.change); len(got) != review.MaxSeenFiles {
		t.Errorf("%d marks after a refusal", len(got))
	}
	in.Files = append(all[:5:5], in.PathKey)
	if err := f.review.MarkFileSeen(ctx, pubUser, in); err != nil {
		t.Fatal(err)
	}
	got, _ := f.query.FileSeen(ctx, pubUser, f.change)
	if _, ok := got[in.PathKey]; !ok || len(got) != 6 {
		t.Errorf("%d marks, want the 5 in the diff and the new one", len(got))
	}
}
