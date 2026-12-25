package wire

import (
	"errors"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// Attacks on stage 6 of #46: with English as the language of the process, the words app writes
// into what it hands out (a send's report, a merge's reasons, warnings and notes) have no
// Japanese, and the same flows in Japanese keep Japanese.

func noJapanese[S ~string](t *testing.T, what string, ss ...S) {
	t.Helper()
	for _, s := range ss {
		if i18n.HasJapanese(string(s)) {
			t.Errorf("%s has Japanese: %q", what, s)
		}
	}
}

// strs is ss (strings, or the texts of a screen) as plain strings.
func strs[S ~string](ss []S) []string {
	out := make([]string, len(ss))
	for i, s := range ss {
		out[i] = string(s)
	}
	return out
}

func opWords(f *pubFixture, t *testing.T) []string {
	t.Helper()
	var out []string
	for _, o := range f.ops(t) {
		out = append(out, string(o.Message), string(o.Warning))
	}
	return out
}

// The merge screen's reasons, in English, for every state GitHub can say.
func TestEnglishMergeBlockedReasons(t *testing.T) {
	if !inOwnProcess(t) {
		return
	}
	inEnglish(t)
	for name, edit := range map[string]func(*fakegithub.ReviewData){
		"blocked":           func(r *fakegithub.ReviewData) { r.MergeState = "BLOCKED" },
		"behind":            func(r *fakegithub.ReviewData) { r.MergeState = "BEHIND" },
		"dirty":             func(r *fakegithub.ReviewData) { r.MergeState, r.Mergeable = "DIRTY", "CONFLICTING" },
		"draft":             func(r *fakegithub.ReviewData) { r.MergeState = "DRAFT" },
		"unknown":           func(r *fakegithub.ReviewData) { r.MergeState, r.Mergeable = "UNKNOWN", "UNKNOWN" },
		"changes requested": func(r *fakegithub.ReviewData) { r.ReviewDecision = "CHANGES_REQUESTED" },
	} {
		t.Run(name, func(t *testing.T) {
			f := mergeable(t)
			f.pulls.EditReview(1, edit)
			_, err := f.s.Publish.PrepareMerge(ctx, user, f.change)
			var be *app.MergeBlockedError
			if !errors.As(err, &be) {
				t.Fatalf("prepare merge = %v", err)
			}
			noJapanese(t, "Reasons", be.Reasons...)
			noJapanese(t, "Error()", be.Error())
			noJapanese(t, "Localize(En)", i18n.Message(i18n.En, err))
			if !i18n.HasJapanese(i18n.Message(i18n.Ja, err)) {
				t.Errorf("Localize(Ja) has no Japanese: %q", i18n.Message(i18n.Ja, err))
			}
		})
	}
}

// A merge through to the end, and held and failed, in English: the preview's warnings and
// notes and every operation's message and warning.
func TestEnglishMergeFlows(t *testing.T) {
	if !inOwnProcess(t) {
		return
	}
	inEnglish(t)
	t.Run("preview", func(t *testing.T) {
		f := mergeable(t)
		f.pulls.EditReview(1, func(r *fakegithub.ReviewData) {
			r.MergeState, r.ChecksState = "UNSTABLE", "FAILURE"
			r.Checks = []fakegithub.Check{{Name: "lint", Conclusion: "FAILURE"}, {Name: "e2e", Status: "IN_PROGRESS"}}
		})
		pv := f.prepareMerge(t)
		noJapanese(t, "warnings", pv.Warnings...)
		noJapanese(t, "notes", pv.Notes...)
		if len(pv.Warnings) == 0 { // (the notes are of the local threads, of which there are none)
			t.Errorf("warnings %q", pv.Warnings)
		}
	})
	t.Run("only running", func(t *testing.T) {
		f := mergeable(t)
		f.pulls.EditReview(1, func(r *fakegithub.ReviewData) {
			r.MergeState, r.ChecksState = "UNSTABLE", "PENDING"
			r.Checks = []fakegithub.Check{{Name: "e2e", Status: "IN_PROGRESS"}}
		})
		pv := f.prepareMerge(t)
		noJapanese(t, "warnings", pv.Warnings...)
	})
	t.Run("done", func(t *testing.T) {
		f := mergeable(t)
		f.approveMerge(t, "")
		res := f.send(t)
		noJapanese(t, "send", res.Stopped)
		noJapanese(t, "ops", opWords(f, t)...)
	})
	t.Run("github head moved", func(t *testing.T) {
		f := mergeable(t)
		f.approveMerge(t, "")
		f.pulls.EditReview(1, func(r *fakegithub.ReviewData) { r.HeadOID = strings.Repeat("d", 40) })
		res := f.send(t)
		if _, m := f.held(t); m == "" {
			t.Fatal("not held")
		}
		noJapanese(t, "send", res.Stopped)
		noJapanese(t, "ops", opWords(f, t)...)
	})
	t.Run("local head moved", func(t *testing.T) {
		f := mergeable(t)
		f.approveMerge(t, "")
		f.repo.Write("a.go", "1\n2\n3\n")
		f.repo.Commit("more")
		res := f.send(t)
		noJapanese(t, "send", res.Stopped)
		noJapanese(t, "ops", opWords(f, t)...)
	})
	t.Run("base moved", func(t *testing.T) {
		f := mergeable(t)
		f.approveMerge(t, "")
		f.pulls.EditReview(1, func(r *fakegithub.ReviewData) { r.BaseRef = "release" })
		res := f.send(t)
		noJapanese(t, "send", res.Stopped)
		noJapanese(t, "ops", opWords(f, t)...)
	})
	t.Run("merged at another head", func(t *testing.T) {
		f := mergeable(t)
		f.approveMerge(t, "")
		f.pulls.EditReview(1, func(r *fakegithub.ReviewData) { r.HeadOID = strings.Repeat("c", 40) })
		f.pulls.SetState(1, "MERGED")
		f.send(t)
		ops := opWords(f, t)
		noJapanese(t, "ops", ops...)
		if !strings.Contains(strings.Join(ops, "|"), "ccccccc") {
			t.Errorf("no warning of the other head: %q", ops)
		}
	})
	t.Run("refused", func(t *testing.T) {
		f := mergeable(t)
		f.approveMerge(t, "")
		f.pulls.EditReview(1, func(r *fakegithub.ReviewData) { r.MergeRefusal = "Required status check \"ci\" is expected." })
		res := f.send(t)
		noJapanese(t, "send", res.Stopped)
		noJapanese(t, "ops", opWords(f, t)...)
	})
	t.Run("closed", func(t *testing.T) {
		f := mergeable(t)
		f.approveMerge(t, "")
		f.pulls.SetState(1, "CLOSED")
		res := f.send(t)
		noJapanese(t, "send", res.Stopped)
		noJapanese(t, "ops", opWords(f, t)...)
	})
	t.Run("answer lost", func(t *testing.T) {
		f := mergeable(t)
		f.approveMerge(t, "")
		f.fake.CutAfter("MergePullRequest", 1)
		res := f.send(t)
		noJapanese(t, "send", res.Stopped)
		noJapanese(t, "ops", opWords(f, t)...)
	})
}

// Publishing and the reports of a send, in English: the preview and every operation.
func TestEnglishPublishFlows(t *testing.T) {
	if !inOwnProcess(t) {
		return
	}
	inEnglish(t)
	t.Run("preview and send", func(t *testing.T) {
		f := newPubFixture(t)
		p := f.prepare(t)
		noJapanese(t, "preview warnings", joinTexts(p.Warnings, "\n"))
		if _, err := f.s.Publish.Approve(ctx, user, approveInput(p)); err != nil {
			t.Fatal(err)
		}
		res := f.send(t)
		noJapanese(t, "send", res.Stopped)
		noJapanese(t, "ops", opWords(f, t)...)
	})
	t.Run("approve twice", func(t *testing.T) {
		f := newPubFixture(t)
		in := approveInput(f.prepare(t))
		if _, err := f.s.Publish.Approve(ctx, user, in); err != nil {
			t.Fatal(err)
		}
		_, err := f.s.Publish.Approve(ctx, user, in)
		if err == nil {
			t.Fatal("approved twice")
		}
		noJapanese(t, "second approve", i18n.Message(i18n.En, err))
		if _, err = f.s.Publish.Prepare(ctx, user, f.change, false); err != nil {
			noJapanese(t, "prepare after approval", i18n.Message(i18n.En, err))
			if !errors.Is(err, app.ErrUnfinished) {
				t.Errorf("prepare = %v", err)
			}
		}
	})
	t.Run("approved by an agent", func(t *testing.T) {
		f := newPubFixture(t)
		_, err := f.s.Publish.Approve(ctx, agent, approveInput(f.prepare(t)))
		if err == nil {
			t.Fatal("an agent approved")
		}
		noJapanese(t, "agent's approve", i18n.Message(i18n.En, err))
	})
	t.Run("the branch moved after the approval", func(t *testing.T) {
		f := approved(t)
		f.repo.Write("a.go", "1\n2\n3\n4\n")
		f.repo.Commit("more")
		res := f.send(t)
		noJapanese(t, "send", res.Stopped)
		noJapanese(t, "ops", opWords(f, t)...)
	})
	t.Run("the push is refused", func(t *testing.T) {
		f := approved(t)
		f.fake.Fail("CreatePullRequest", 502, "bad gateway")
		res := f.send(t)
		noJapanese(t, "send", res.Stopped)
		noJapanese(t, "ops", opWords(f, t)...)
	})
}

// A SendResult read in English has no Japanese in its other fields either.
func TestEnglishSendResultFields(t *testing.T) {
	if !inOwnProcess(t) {
		return
	}
	inEnglish(t)
	f := published(t)
	var r readmodel.SendResult = f.send(t)
	noJapanese(t, "second send", r.Stopped)
}
