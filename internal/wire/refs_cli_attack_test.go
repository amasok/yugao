package wire

import (
	"fmt"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/cli"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/mcpserver"
)

// review refs and set_change_refs, attacked through the entries (#216).

// 16 --set is the most in a call; 17 is refused and writes nothing. The value splits at
// the first "=" only, and "," never splits it.
func TestAttackRefsCLIBounds(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	var args []string
	for i := range 17 {
		args = append(args, "--set", fmt.Sprintf("k%02d=v", i))
	}
	if _, err := f.runReviewCLI(t, append([]string{"refs", f.change}, args...)...); err == nil {
		t.Error("17 keys accepted")
	}
	c, err := f.s.Review.SetRefs(ctx, agent, f.change, review.RefsInput{{Key: "zz", Op: review.RefUnset}})
	if err != nil || len(c.Refs) != 0 {
		t.Fatalf("17 keys wrote: %v %v", c.Refs, err)
	}
	// 16 edits of which 8 put: the edit limit is met, and the store's 8 keys hold.
	var ok []string
	for i := range 8 {
		ok = append(ok, "--set", fmt.Sprintf("k%02d=v", i))
	}
	for i := 8; i < 16; i++ {
		ok = append(ok, "--unset", fmt.Sprintf("k%02d", i))
	}
	if out, err := f.runReviewCLI(t, append([]string{"refs", f.change, "--json"}, ok...)...); err != nil {
		t.Fatalf("16 edits: %v %s", err, out)
	}
	// A ninth key is refused as a whole.
	if _, err := f.runReviewCLI(t, "refs", f.change, "--set", "extra=v"); err == nil {
		t.Error("ninth key accepted")
	}
	out, err := f.runReviewCLI(t, "refs", f.change, "--set", "k00=a=b=c,d,e?x=1&y=2#f", "--json")
	if err != nil {
		t.Fatal(err)
	}
	if refs, by := refsOf(t, out); refs["k00"] != "a=b=c,d,e?x=1&y=2#f" || by["k00"] != "agent" || len(refs) != 8 {
		t.Errorf("value = %s", out)
	}
}

// Hostile values from the CLI are refused without echo, with exit 1, and write nothing.
func TestAttackRefsCLIHostile(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	for name, v := range map[string]string{
		"esc": "a\x1b[31mb", "rlo": "a‮b", "nl": "a\nb", "tab": "a\tb", "space": "a b",
		"long": strings.Repeat("S", 201), "nul": "a\x00b", "zwsp": "a​b",
	} {
		out, err := f.runReviewCLI(t, "refs", f.change, "--set", "prj="+v)
		if err == nil {
			t.Errorf("%s accepted: %s", name, out)
			continue
		}
		msg := err.Error() + out
		if strings.Contains(msg, "\x1b") || strings.Contains(msg, "‮") || strings.Contains(msg, "SSSS") || cli.ExitCode(err) != 1 {
			t.Errorf("%s: code %d, %q", name, cli.ExitCode(err), msg)
		}
	}
	for _, k := range []string{"A", "1a", "a b", "a‮b", "é"} {
		_, err := f.runReviewCLI(t, "refs", f.change, "--set", k+"=v")
		if err == nil || strings.Contains(err.Error(), k) {
			t.Errorf("key %q: %v", k, err)
		}
		_, err = f.runReviewCLI(t, "refs", f.change, "--unset", k)
		if err == nil || strings.Contains(err.Error(), k) {
			t.Errorf("unset key %q: %v", k, err)
		}
	}
	c, err := f.s.Review.SetRefs(ctx, agent, f.change, review.RefsInput{{Key: "zz", Op: review.RefUnset}})
	if err != nil || len(c.Refs) != 0 {
		t.Fatalf("something was written: %v %v", c.Refs, err)
	}
}

// One refused key writes nothing, from either entry; the human output marks a cleared
// key without a value.
func TestAttackRefsAtomicAndCleared(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	m := f.openMCP(t)
	cs := connectMCP(t, &mcpserver.Server{Agent: m.Agent(), Version: "test"})
	if _, err := f.s.Review.SetRefs(ctx, user, f.change, review.RefsInput{
		{Key: "prj", Op: review.RefSet, Value: "prj-user"}, {Key: "asana", Op: review.RefUnset}}); err != nil {
		t.Fatal(err)
	}
	_, err := f.runReviewCLI(t, "refs", f.change, "--set", "jira=J-1", "--unset", "prj")
	if err == nil || strings.Contains(err.Error(), "prj-user") {
		t.Errorf("cli unset of user's key: %v", err)
	}
	_, err = f.runReviewCLI(t, "refs", f.change, "--set", "jira=J-1", "--set", "prj=other")
	if err == nil || strings.Contains(err.Error(), "other") || strings.Contains(err.Error(), "prj-user") {
		t.Errorf("cli set of user's key: %v", err)
	}
	if raw, ok := callRefsMCP(t, cs, map[string]any{"change": f.change, "refs": map[string]any{"jira": "J-1", "asana": "u"}}); ok {
		t.Errorf("mcp: %s", raw)
	}
	out, err := f.runReviewCLI(t, "refs", f.change, "--set", "prj=prj-user", "--unset", "asana", "--json")
	if err != nil {
		t.Fatal(err)
	}
	refs, by := refsOf(t, out)
	if len(refs) != 1 || refs["prj"] != "prj-user" || by["jira"] != nil || by["asana"] != "user" {
		t.Errorf("after refusals = %s", out)
	}
	txt, err := f.runReviewCLI(t, "refs", f.change, "--set", "jira=J-1")
	if err != nil || !strings.Contains(txt, "  asana (") || strings.Contains(txt, "asana=") || !strings.Contains(txt, "  prj=prj-user") {
		t.Errorf("text = %v %q", err, txt)
	}
}

// A closed change and a pull request whose objects are gone take references; the answer
// does not read git.
func TestAttackRefsClosedAndUnfetched(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	if err := f.s.Review.Close(ctx, user, f.change); err != nil {
		t.Fatal(err)
	}
	f.repo.Git("switch", "-q", "main")
	f.repo.Git("branch", "-D", "feat/x")
	out, err := f.runReviewCLI(t, "refs", f.change, "--set", "prj=p", "--json")
	if refs, _ := refsOf(t, out); err != nil || refs["prj"] != "p" || !strings.Contains(out, `"closed"`) {
		t.Fatalf("closed = %v %s", err, out)
	}

	w := newTheirs(t)
	w.start(t)
	w.repo.Git("update-ref", "-d", "refs/yugao/pr/2/head")
	w.repo.Git("update-ref", "-d", "refs/yugao/pr/2/base")
	m := w.openMCP(t)
	cs := connectMCP(t, &mcpserver.Server{Agent: m.Agent(), Version: "test"})
	from := len(w.fake.Queries())
	raw, ok := callRefsMCP(t, cs, map[string]any{"change": "pr:2", "refs": map[string]any{"prj": "p"}})
	if refs, by := refsOf(t, raw); !ok || refs["prj"] != "p" || by["prj"] != "agent" {
		t.Fatalf("unfetched = %s", raw)
	}
	if ops, mutations := queriesOf(w.pubFixture, from); len(ops) != 0 || mutations != 0 {
		t.Errorf("GitHub was asked: %v", ops)
	}
}
