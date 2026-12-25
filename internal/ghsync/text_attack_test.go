package ghsync

import (
	"errors"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/i18n"
)

// hostile is what GitHub may send in an error sentence, a repository name or a branch name.
func hostileStrings() []string {
	return []string{
		"\x1b[31mred\x1b[0m\x07\r\nnext line",
		"bidi ‮ evil ⁦ tag \U000e0041",
		strings.Repeat("x", 5000),
		strings.Repeat("日本語", 600),
		"100%d %s %!v(MISSING)",
	}
}

func controlFree(t *testing.T, what, s string) {
	t.Helper()
	for _, r := range s {
		if r < 0x20 || r == 0x7f || r == 0x202e || r == 0x2066 || (r >= 0xe0000 && r <= 0xe007f) {
			t.Errorf("%s: control rune %U in %q", what, r, s)
			return
		}
	}
}

// In English every kept message made from a GitHub string stays within outbox.MaxMessage and
// is free of control characters, with the verbs of the pair not touched by what GitHub said.
func TestAttackKeptMessagesInEnglishAreClippedAndSafe(t *testing.T) {
	i18n.SetDefaultForTests(t, i18n.En)
	for _, h := range hostileStrings() {
		err := errors.New(h)
		pairs := map[string]string{
			"writeReport":  writeReport(err).Message,
			"clientReport": clientReport(err).Message,
			"rejected":     sayf(tRejected, h),
			"upstream":     sayf(tUpstreamFailed, h),
			"runs":         sayf(tRunsUnreadable, h),
			"find":         sayf(tFindFailed, h),
			"pr":           sayf(tPRUnreadable, h),
			"thread":       sayf(tThreadUnreadable, h),
			"pending":      sayf(tPendingUnreadable, h),
			"remote":       sayf(tNotReachedRemot, h),
			"read":         sayf(tReadFailed, h),
			"unread":       sayf(tRepoUnread, h),
			"branchMoved":  sayf(tBranchMoved, h),
			"many":         sayf(tManyPRs, h, 7),
		}
		for name, msg := range pairs {
			if n := len([]rune(msg)); n > outbox.MaxMessage {
				t.Errorf("%s: %d runes > MaxMessage", name, n)
			}
			controlFree(t, name, msg)
			if name != "clientReport" && name != "writeReport" {
				continue
			}
		}
		if m := sayf(tPRExists, 3); strings.Contains(m, "%!") {
			t.Errorf("verb left: %q", m)
		}
	}
	// An English message of a Japanese-free error has no Japanese of ours: only GitHub's text
	// may have any.
	for _, m := range []string{writeReport(errors.New("boom")).Message, sayf(tRejected, "x"), sayf(tManyPRs, "#1, #2", 2)} {
		noJapanese(t, "message", m)
		if strings.Contains(m, "%!") {
			t.Errorf("verb left: %q", m)
		}
	}
}

// Every pair of ghsync with its arguments has no verb left in either language.
func TestAttackNoVerbLeftInPairs(t *testing.T) {
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		i18n.SetDefaultForTests(t, l)
		for name, s := range map[string]string{
			"rejected": sayf(tRejected, "a"), "upstream": sayf(tUpstreamFailed, "a"), "runs": sayf(tRunsUnreadable, "a"),
			"moved": sayf(tBranchMoved, "abc"), "exists": sayf(tPRExists, 12), "find": sayf(tFindFailed, "a"),
			"many": sayf(tManyPRs, "#1, #2", 1), "gh": sayf(tNotReachedGH, "a"), "refused": sayf(tRefusedGH, "a"),
			"remote": sayf(tNotReachedRemot, "a"), "pr": sayf(tPRUnreadable, "a"), "thread": sayf(tThreadUnreadable, "a"),
			"pending": sayf(tPendingUnreadable, "a"), "unread": sayf(tRepoUnread, "a"), "read": sayf(tReadFailed, "a"),
		} {
			if strings.Contains(s, "%!") || strings.Contains(s, "%s") || strings.Contains(s, "%d") {
				t.Errorf("%v %s: %q", l, name, s)
			}
		}
	}
}

// The singular and the plural of the dropped review requests.
func TestAttackDroppedPluralInEnglish(t *testing.T) {
	i18n.SetDefaultForTests(t, i18n.En)
	users := []outbox.Reviewer{{ID: "U_1", Login: "alice"}, {ID: "U_2", Login: "bob"}}
	teams := []outbox.TeamReviewer{{ID: "T_1", Slug: "core"}, {ID: "T_2", Slug: "infra"}}
	_, msg, note := dropped([]string{"U_1"}, "U_x", users[:1], nil)
	if !strings.Contains(msg, "@alice, who is not a collaborator") {
		t.Errorf("singular: %q", msg)
	}
	_, msg, note = dropped([]string{"U_1", "U_2"}, "U_x", users, teams)
	if !strings.Contains(msg, "@alice, @bob, who are not collaborators") {
		t.Errorf("plural: %q", msg)
	}
	if note != "" {
		t.Errorf("note without lost teams: %q", note)
	}
	_, _, note = dropped([]string{"T_1", "T_2"}, "U_x", users, teams)
	if !strings.HasPrefix(note, "teams @core, @infra are not") {
		t.Errorf("plural teams: %q", note)
	}
	_, _, note = dropped([]string{"T_1"}, "U_x", users, teams)
	if !strings.HasPrefix(note, "team @core is not") {
		t.Errorf("singular team: %q", note)
	}
	noJapanese(t, "msg", msg, note)
	// Nothing dropped: no message.
	if failed, m, n := dropped(nil, "U_x", users, teams); failed || m != "" || n != "" {
		t.Errorf("dropped nothing = %v %q %q", failed, m, n)
	}
}

// The reasons of a BranchChangedError made from GitHub strings are safe in English, for
// every one of the three strings (repository of head, of base, head branch). A hostile base
// branch (case 3) is no reason any more (#367): it is refused whole, its name not shown.
func TestAttackBranchChangedHostileInEnglish(t *testing.T) {
	for _, h := range hostileStrings() {
		for i := range 4 {
			got := branchCases()[min(i+1, 3)]
			switch i {
			case 0:
				got.PR.HeadRepository = h
			case 1:
				got.PR.BaseRepository = h
			case 2:
				got.PR.HeadRefName = h
			case 3:
				got = github.PRReview{PR: github.PRDetail{ID: "PR_1", Number: 1, HeadRefName: "feat", BaseRefName: h,
					HeadRepository: "octo/hello", BaseRepository: "octo/hello", State: review.PROpen}}
			}
			read, err := checkRead(got, branchLink)
			var bc *review.BranchChangedError
			if i == 3 {
				if err == nil || errors.As(err, &bc) {
					t.Fatalf("a hostile base: read %+v, %v", read.Snapshot.BaseBranch, err)
				}
			} else if !errors.As(err, &bc) {
				t.Fatalf("case %d: %v", i, err)
			}
			for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
				s := i18n.Message(l, err)
				controlFree(t, l.String(), s)
				if strings.Contains(s, "%!") && !strings.Contains(h, "%!") {
					t.Errorf("verb left: %q", s)
				}
				if l == i18n.En && !strings.Contains(h, "日本語") {
					noJapanese(t, "English", s)
				}
				if n := len([]rune(s)); n > 400 {
					t.Errorf("not clipped (%d runes)", n)
				}
			}
		}
	}
}

// The link's own repository is not read as an error of the pull request when it is the
// same in another case (names of GitHub are case-insensitive).
func TestAttackCheckReadRepositoryCaseInsensitive(t *testing.T) {
	i18n.SetDefaultForTests(t, i18n.En)
	got := branchCases()[1]
	got.PR.HeadRepository = "OCTO/Hello"
	got.PR.BaseRepository = "Octo/HELLO"
	if _, err := checkRead(got, branchLink); err != nil {
		var bc *review.BranchChangedError
		if errors.As(err, &bc) {
			t.Errorf("a different case was taken for another repository: %v", err)
		}
	}
	_ = github.PRReview{}
}
