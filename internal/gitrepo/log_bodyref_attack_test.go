package gitrepo

import (
	"fmt"
	"os/exec"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

const (
	atkA = "th_01ARYZ6S41AAAAAAAAAAAAAAAA"
	atkB = "th_01ARYZ6S41BBBBBBBBBBBBBBBB"
)

func atkLog(t *testing.T, r *gitfixture.Repo, base string) []review.LogCommit {
	t.Helper()
	repo, err := Open(ctx, osEnv, r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	cs, err := repo.Log(ctx, base, r.Head())
	if err != nil {
		t.Fatalf("Log: %v", err)
	}
	return cs
}

// Text that is not a trailer line alone is never read, however it is dressed.
func TestAttackLogBodyLinesNotTrailers(t *testing.T) {
	t.Parallel()
	r := gitfixture.New(t)
	base := r.Head()
	r.Branch("feat/x")
	msgs := map[string]string{
		"mid-sentence":   "s\n\nsee Yugao-Thread: " + atkA + "\n\nCo-Authored-By: x <x@y>",
		"quote":          "s\n\n> Yugao-Thread: " + atkA + "\n\nCo-Authored-By: x <x@y>",
		"indent-space":   "s\n\n  Yugao-Thread: " + atkA + "\n\nCo-Authored-By: x <x@y>",
		"indent-tab":     "s\n\n\tYugao-Thread: " + atkA + "\n\nCo-Authored-By: x <x@y>",
		"trailing-text":  "s\n\nYugao-Thread: " + atkA + " please\n\nCo-Authored-By: x <x@y>",
		"trailing-glued": "s\n\nYugao-Thread: " + atkA + "X\n\nCo-Authored-By: x <x@y>",
		"two-ids":        "s\n\nYugao-Thread: " + atkA + ", " + atkB + "\n\nCo-Authored-By: x <x@y>",
		"two-ids-space":  "s\n\nYugao-Thread: " + atkA + " " + atkB + "\n\nCo-Authored-By: x <x@y>",
		"lower-ulid":     "s\n\nYugao-Thread: th_01aryz6s41aaaaaaaaaaaaaaaa\n\nCo-Authored-By: x <x@y>",
		"short-id":       "s\n\nYugao-Thread: th_01ARYZ\n\nCo-Authored-By: x <x@y>",
		"long-id":        "s\n\nYugao-Thread: " + atkA + "A\n\nCo-Authored-By: x <x@y>",
		"wrong-prefix":   "s\n\nYugao-Thread: cm_01ARYZ6S41AAAAAAAAAAAAAAAA\n\nCo-Authored-By: x <x@y>",
		"dash-bullet":    "s\n\n- Yugao-Thread: " + atkA + "\n\nCo-Authored-By: x <x@y>",
		"key-prefix":     "s\n\nNot-Yugao-Thread: " + atkA + "\n\nCo-Authored-By: x <x@y>",
		"space-before":   "s\n\nYugao-Thread : " + atkA + "\n\nCo-Authored-By: x <x@y>",
		"subject":        "Yugao-Thread: " + atkA + "x\n\nbody\n\nCo-Authored-By: x <x@y>",
	}
	var oids []string
	var names []string
	for name, m := range msgs {
		r.Write("f", name)
		oids = append(oids, r.Commit(m))
		names = append(names, name)
	}
	cs := atkLog(t, r, base)
	if len(cs) != len(oids) {
		t.Fatalf("commits = %d", len(cs))
	}
	for i, c := range cs {
		if len(c.Trailers) != 0 {
			t.Errorf("%s: trailers = %q", names[i], c.Trailers)
		}
	}
}

// Lines that are a trailer alone are read: any paragraph, CRLF, a space or tab after the
// colon, the key in any case, and the subject line itself.
func TestAttackLogBodyLinesRead(t *testing.T) {
	t.Parallel()
	r := gitfixture.New(t)
	base := r.Head()
	r.Branch("feat/x")
	cases := []struct {
		name, msg string
		want      []string
	}{
		{"crlf", "s\r\n\r\nYugao-Thread: " + atkA + "\r\n\r\nCo-Authored-By: x <x@y>\r\n", []string{atkA}},
		{"lowercase key", "s\n\nyugao-thread: " + atkA + "\n\nCo: x", []string{atkA}},
		{"tab", "s\n\nYugao-Thread:\t" + atkA + "\t\n\nCo: x", []string{atkA}},
		{"no space", "s\n\nYugao-Thread:" + atkA + "\n\nCo: x", []string{atkA}},
		{"no blank line before", "s\nYugao-Thread: " + atkA + "\nCo: x\n\nmore", []string{atkA}},
		{"same id twice", "s\n\nYugao-Thread: " + atkA + "\n\nCo: x\n\nYugao-Thread: " + atkA + "\n\nz: y", []string{atkA}},
		{"two ids, two paragraphs", "s\n\nYugao-Thread: " + atkA + "\n\nCo: x\n\nYugao-Thread: " + atkB + "\n\nz: y", []string{atkA, atkB}},
		{"in a fenced block", "s\n\n```\nYugao-Thread: " + atkA + "\n```\n\nCo: x", []string{atkA}},
	}
	for _, c := range cases {
		r.Write("f", c.name)
		r.Commit(c.msg)
	}
	cs := atkLog(t, r, base)
	for i, c := range cases {
		if got := strings.Join(cs[i].Trailers, ","); got != strings.Join(c.want, ",") {
			t.Errorf("%s: trailers = %q, want %q", c.name, got, c.want)
		}
	}
}

// A thread in both the last paragraph (git's own reading) and an earlier one is one ref.
func TestAttackLogSameIDLastAndEarlier(t *testing.T) {
	t.Parallel()
	r := gitfixture.New(t)
	base := r.Head()
	r.Branch("feat/x")
	r.Write("a", "a")
	r.Commit("s\n\nYugao-Thread: " + atkA + "\n\nCo: x\n\nYugao-Thread: " + atkB + "\nYugao-Thread: " + atkA)
	cs := atkLog(t, r, base)
	if got := strings.Join(cs[0].Trailers, ","); got != atkB+","+atkA && got != atkA+","+atkB {
		t.Fatalf("trailers = %q", got)
	}
	if len(cs[0].Trailers) != 2 {
		t.Fatalf("trailers = %q", cs[0].Trailers)
	}
}

// The user's git settings do not change which commits are found or break the output.
func TestAttackLogUserGitConfig(t *testing.T) {
	t.Parallel()
	for name, cfg := range map[string][][]string{
		"perl grep":     {{"grep.patternType", "perl"}},
		"fixed grep":    {{"grep.patternType", "fixed"}},
		"basic grep":    {{"grep.patternType", "basic"}},
		"extended":      {{"grep.extendedRegexp", "true"}},
		"showSignature": {{"log.showSignature", "true"}},
		"output enc":    {{"i18n.logOutputEncoding", "iso-8859-1"}},
		"commit enc":    {{"i18n.commitEncoding", "iso-8859-1"}},
		"mailmap/decor": {{"log.decorate", "full"}, {"log.abbrevCommit", "true"}, {"log.date", "iso"}, {"log.mailmap", "true"}},
		"color":         {{"color.ui", "always"}, {"color.diff", "always"}},
		"pretty":        {{"format.pretty", "oneline"}},
		"notes":         {{"notes.displayRef", "refs/notes/*"}},
	} {
		t.Run(name, func(t *testing.T) {
			r := gitfixture.New(t)
			base := r.Head()
			r.Branch("feat/x")
			for _, kv := range cfg {
				r.Git("config", kv[0], kv[1])
			}
			r.Write("a", "a")
			one := r.Commit("日本語 s\n\nYugao-Thread: " + atkA + "\n\nCo-Authored-By: x <x@y>")
			r.Write("b", "b")
			r.Commit("plain\n\nYugao-Thread-Not: " + atkB + "\n\nCo: x")
			r.Write("c", "c")
			r.Commit("last\n\nYugao-Thread: " + atkB)
			cs := atkLog(t, r, base)
			if len(cs) != 3 || cs[0].OID != one {
				t.Fatalf("commits = %+v", cs)
			}
			if strings.Join(cs[0].Trailers, ",") != atkA || len(cs[1].Trailers) != 0 || strings.Join(cs[2].Trailers, ",") != atkB {
				t.Errorf("trailers = %q %q %q", cs[0].Trailers, cs[1].Trailers, cs[2].Trailers)
			}
		})
	}
}

// A message in another encoding (committed as Shift_JIS) still gives the ids.
func TestAttackLogShiftJISMessage(t *testing.T) {
	t.Parallel()
	r := gitfixture.New(t)
	base := r.Head()
	r.Branch("feat/x")
	r.Git("config", "i18n.commitEncoding", "Shift_JIS")
	r.Write("a", "a")
	// Invalid UTF-8 bytes (a raw Shift_JIS string) in the message.
	r.Commit("s \x82\xa0\x82\xa2\n\nYugao-Thread: " + atkA + "\n\nCo-Authored-By: \x82\xa0 <x@y>\n")
	cs := atkLog(t, r, base)
	if len(cs) != 1 || strings.Join(cs[0].Trailers, ",") != atkA {
		t.Fatalf("commits = %+v", cs)
	}
}

// Many commits, each with a body line: all read, in order.
func TestAttackLogManyCommits(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("slow")
	}
	r := gitfixture.New(t)
	base := r.Head()
	r.Branch("feat/x")
	const n = 300
	// The commits Write and Commit would make, made by one git (Issue #149).
	changes := make([]gitfixture.Change, n)
	for i := range changes {
		changes[i] = gitfixture.Change{Msg: fmt.Sprintf("c%d\n\nYugao-Thread: %s\n\nCo: x", i, atkA),
			Files: []gitfixture.File{{Path: "f", Content: fmt.Sprint(i)}}}
	}
	r.Commits(changes...)
	cs := atkLog(t, r, base)
	if len(cs) != n {
		t.Fatalf("commits = %d", len(cs))
	}
	for i, c := range cs {
		if len(c.Trailers) != 1 || c.Trailers[0] != atkA {
			t.Fatalf("commit %d trailers = %q", i, c.Trailers)
		}
	}
}

// Messages near the 4 MiB output limit: just under is read; over it fails, not silently
// partly read.
func TestAttackLogOutputLimit(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("slow")
	}
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	r := gitfixture.New(t)
	base := r.Head()
	r.Branch("feat/x")
	fill := strings.Repeat("x", 1000) + "\n"
	r.Write("a", "a")
	// One commit whose message is about 3.9 MiB, with the line at its start.
	r.Commit("s\n\nYugao-Thread: " + atkA + "\n\nCo: x\n\n" + strings.Repeat(fill, 3900))
	cs := atkLog(t, r, base)
	if len(cs) != 1 || strings.Join(cs[0].Trailers, ",") != atkA {
		t.Fatalf("under the limit: %+v", cs)
	}
	// Over the limit: the line is past 4 MiB of other text.
	r.Write("b", "b")
	r.Commit("s2\n\nYugao-Thread: " + atkB + "\n\n" + strings.Repeat(fill, 4200))
	repo, err := Open(ctx, osEnv, r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	cs, err = repo.Log(ctx, base, r.Head())
	if err == nil {
		// If Log succeeds the answer must be complete and right.
		if len(cs) != 2 || strings.Join(cs[1].Trailers, ",") != atkB {
			t.Fatalf("over the limit read partly: %+v", cs)
		}
	}
}

// A single line that is huge but not a trailer is not a problem for the reader.
func TestAttackLogHugeLines(t *testing.T) {
	t.Parallel()
	r := gitfixture.New(t)
	base := r.Head()
	r.Branch("feat/x")
	r.Write("a", "a")
	r.Commit("s\n\nYugao-Thread: " + atkA + strings.Repeat(" ", 200000) + "x\n\n" + strings.Repeat("Yugao-Thread: ", 50000) + "\n\nCo: x")
	cs := atkLog(t, r, base)
	if len(cs) != 1 || len(cs[0].Trailers) != 0 {
		t.Fatalf("commits = %+v", cs)
	}
}

// More than maxTrailerRefs lines of the body (not git's last paragraph) are warned of and
// the reading is incomplete.
func TestAttackLogManyBodyLinesWarn(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("slow")
	}
	r := gitfixture.New(t)
	base := r.Head()
	r.Branch("feat/x")
	r.Write("a", "a")
	var b strings.Builder
	b.WriteString("s\n\n")
	for i := 0; i < 5100; i++ {
		fmt.Fprintf(&b, "Yugao-Thread: th_%026d\n", i)
	}
	b.WriteString("\nCo-Authored-By: x <x@y>\n")
	r.Commit(b.String())
	cs := atkLog(t, r, base)
	var w review.Warnings
	refs, complete := review.TrailerRefs(cs, &w)
	if complete {
		t.Errorf("complete with %d refs", len(refs))
	}
	if len(refs) != 5000 {
		t.Errorf("refs = %d, want 5000", len(refs))
	}
	if len(w.List()) == 0 {
		t.Errorf("no warning")
	}
}

// A merge commit's body line is not linked: it is warned of, as for a trailer.
func TestAttackLogMergeBodyLine(t *testing.T) {
	t.Parallel()
	r := gitfixture.New(t)
	base := r.Head()
	r.Branch("feat/x")
	r.Write("a", "a")
	r.Commit("on feat")
	r.Switch("main")
	r.Write("m", "m")
	r.Commit("on main")
	r.Switch("feat/x")
	r.Git("merge", "--no-ff", "-m", "merge\n\nYugao-Thread: "+atkA+"\n\nCo-Authored-By: x <x@y>", "main")
	cs := atkLog(t, r, base)
	var merge *review.LogCommit
	for i := range cs {
		if cs[i].IsMerge() {
			merge = &cs[i]
		}
	}
	if merge == nil {
		t.Fatalf("no merge in %+v", cs)
	}
	var w review.Warnings
	refs, _ := review.TrailerRefs(cs, &w)
	if len(refs) != 0 {
		t.Errorf("refs = %v", refs)
	}
	if len(w.List()) != 1 || !strings.Contains(w.List()[0], "merge") {
		t.Errorf("warnings = %q", w.List())
	}
}

// A commit whose subject mimics the record separators cannot shift the records.
func TestAttackLogMessageMimicsRecords(t *testing.T) {
	t.Parallel()
	r := gitfixture.New(t)
	base := r.Head()
	r.Branch("feat/x")
	r.Write("a", "a")
	one := r.Commit("s\n\n" + strings.Repeat("a", 40) + "\n\nYugao-Thread: " + atkA + "\n\nCo: x")
	r.Write("b", "b")
	r.Commit("t\n\n" + one + "\n\nYugao-Thread: " + atkB + "\n\nCo: x")
	cs := atkLog(t, r, base)
	if len(cs) != 2 || strings.Join(cs[0].Trailers, ",") != atkA || strings.Join(cs[1].Trailers, ",") != atkB {
		t.Fatalf("commits = %+v", cs)
	}
}
