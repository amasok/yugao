package wire

import (
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/mcpserver"
	"github.com/amasok/yugao/internal/readmodel"
)

// Attacks on the files marked seen (#432) through the real git and store.

// A mark taken off is gone from the next get_diff, though git's diff is the one kept; the
// marks moved between two pages do not break the cursor; `diff --json` of the CLI gives
// seen for the whole change only.
func TestAttackFileSeenKeptDiffAndCLI(t *testing.T) {
	t.Parallel()
	r, s := setup(t)
	r.Write("big.txt", bigLines("old", 6000))
	r.Commit("big")
	c := start(t, s)
	d := wholeDiff(t, s, c.ID)
	cs := connectMCP(t, &mcpserver.Server{Agent: s.Agent(), Version: "test"})

	first, msg := getDiffPage(t, cs, map[string]any{"change": c.ID})
	if msg != "" || !first.Truncated {
		t.Fatalf("first page: truncated=%v %q", first.Truncated, msg)
	}
	wantSeen(t, "before", first, map[string]string{"a.go": "", "big.txt": ""})
	markFiles(t, s, c.ID, d, "a.go", "big.txt")
	next, msg := getDiffPage(t, cs, map[string]any{"change": c.ID, "cursor": first.Cursor})
	if msg != "" {
		t.Fatalf("the cursor after a mark: %q", msg)
	}
	wantSeen(t, "second page", next, map[string]string{"big.txt": "seen"})

	for _, f := range d.Files {
		if err := s.Review.MarkFileSeen(ctx, user, app.FileSeenInput{Change: string(c.ID), Base: d.BaseOID, Head: d.HeadOID,
			PathKey: f.PathKey, Digest: f.Digest}); err != nil {
			t.Fatal(err)
		}
	}
	again, msg := getDiffPage(t, cs, map[string]any{"change": c.ID})
	if msg != "" {
		t.Fatal(msg)
	}
	wantSeen(t, "taken off, from the kept diff", again, map[string]string{"a.go": "", "big.txt": ""})

	markFiles(t, s, c.ID, d, "a.go")
	for _, tc := range []struct {
		args []string
		want bool
	}{
		{[]string{"diff", string(c.ID), "--json"}, true},
		{[]string{"diff", string(c.ID), "--json", "--range", "since_review"}, false},
	} {
		out, err := cliRunAll(t, s, tc.args...)
		if err != nil {
			t.Fatalf("%v: %v", tc.args, err)
		}
		var got readmodel.Diff
		if err := json.Unmarshal([]byte(out), &got); err != nil {
			t.Fatalf("%v: %v", tc.args, err)
		}
		if has := strings.Contains(out, `"seen":`); has != tc.want {
			t.Errorf("%v: seen given %v, want %v", tc.args, has, tc.want)
		}
		if strings.Contains(out, "PathKey") || strings.Contains(out, "Digest") {
			t.Errorf("%v: the key or the digest is given", tc.args)
		}
	}
}

// Two processes marking the files of one change at once lose none, and nothing of what is
// sent is written.
func TestAttackFileSeenAtOnce(t *testing.T) {
	t.Parallel()
	r, s := setup(t)
	paths := []string{"a.go"}
	for _, p := range []string{"b", "c", "d", "e", "f", "g", "h", "i", "j", "k", "l"} {
		r.Write(p, p+"\n")
		paths = append(paths, p)
	}
	r.Commit("many")
	c := start(t, s)
	d := wholeDiff(t, s, c.ID)
	other := open(t, r.Dir)
	var wg sync.WaitGroup
	errs := make(chan error, len(d.Files))
	for i, f := range d.Files {
		svc := s
		if i%2 == 1 {
			svc = other
		}
		wg.Go(func() {
			errs <- svc.Review.MarkFileSeen(ctx, user, app.FileSeenInput{Change: string(c.ID), Base: d.BaseOID, Head: d.HeadOID,
				PathKey: f.PathKey, Digest: f.Digest, Seen: true})
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Error(err)
		}
	}
	got, err := s.Query.FileSeen(ctx, user, string(c.ID))
	if err != nil || len(got) != len(paths) {
		t.Errorf("%d marks of %d, %v", len(got), len(paths), err)
	}
	for _, f := range wholeDiff(t, s, c.ID).Files {
		if f.Seen != readmodel.FileSeen {
			t.Errorf("%s: %q", f.Path, f.Seen)
		}
	}
}
