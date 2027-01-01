package app

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// A server's log has none of the words of GitHub, the network or git, however they were
// wrapped, and all of those of what is put right on this computer.
func TestForLog(t *testing.T) {
	t.Parallel()
	said := saysOfItself{} // "HTTP 502" for a log, else "secret words"
	offline := i18n.Message(i18n.Ja, outbox.ErrOffline)
	for name, tc := range map[string]struct {
		err  error
		want string
	}{
		"itself":              {said, "HTTP 502\nx"},
		"wrapped":             {fmt.Errorf("secret: %w", said), "HTTP 502\nx"},
		"a linked sync's":     {&LinkedSyncError{Err: said}, "HTTP 502\nx"},
		"joined":              {errors.Join(nil, errors.New("one"), said), "HTTP 502\nx"},
		"in a pair":           {i18n.Errorf(tOfLayer, "secret", said), "HTTP 502\nx"},
		"in a pair, not %w":   {i18n.Errorf(tLayerWhy, "secret", said), "HTTP 502\nx"},
		"in words of a pair":  {changedBy(pushRunsWhat, said), "HTTP 502\nx"},
		"offline":             {fmt.Errorf("x: %w", fmt.Errorf("%w: secret", outbox.ErrOffline)), offline},
		"another branch":      {fmt.Errorf("x: %w", &review.BranchChangedError{Why: "secret"}), "*review.BranchChangedError"},
		"a merge's reasons":   {mergeBlocked([]error{errors.New("secret")}), "*app.MergeBlockedError"},
		"a base of GitHub's":  {&keyedError{ErrAlignNoBase, errors.New("secret")}, i18n.Message(i18n.Ja, ErrAlignNoBase)},
		"a file":              {fmt.Errorf("store: %w", &fs.PathError{Op: "open", Path: "/x/yugao.db", Err: fs.ErrPermission}), "store: open /x/yugao.db: permission denied"},
		"the store, in time":  {fmt.Errorf("%w (last try: database is locked)", context.DeadlineExceeded), "context deadline exceeded (last try: database is locked)"},
		"the store's state":   {&StoreStateError{Status: readmodel.CrossOlder, Reason: termsafe.TextOf("古い store")}, "古い store"},
		"a hook not readable": {changedBy(pushRunsWhat, errors.New("hooks/pre-push: denied")), i18n.Message(i18n.Ja, changedBy(pushRunsWhat, errors.New("hooks/pre-push: denied")))},
		"a fetch":             {&LinkedSyncError{Err: &FetchStopError{Reason: outbox.FFFailed, Detail: "secret"}}, "git: failed"},
		"a fast-forward":      {fmt.Errorf("x: %w", &outbox.FFStop{Reason: outbox.FFFailed, Detail: "secret"}), "git: failed"},
		"a fetch's setting": {&FetchStopError{Reason: outbox.FFSettings, Detail: "core.fsmonitor"},
			i18n.Message(i18n.Ja, &FetchStopError{Reason: outbox.FFSettings, Detail: "core.fsmonitor"})},
	} {
		if got := ForLog(i18n.Ja, tc.err).String(); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
	if got := ForLog(i18n.Ja, nil); got != "" {
		t.Errorf("nil = %q", got)
	}
}

// Whose pull request is below, and the branches of a proposal, are on the screen and not in
// a server's log.
func TestForLogLeavesOutGitHubNames(t *testing.T) {
	t.Parallel()
	f := mergeable(t)
	f.hub.inStack = outbox.StackState{Number: 900, Whole: true, Pulls: []outbox.StackPull{
		{NodeID: "PR_0", Number: 40, State: review.PROpen, Author: "octocat", Branch: "feat/w"},
		{NodeID: "PR_1", Number: 1, State: review.PROpen, Mine: true, Branch: "feat/x"}}}
	_, _, below := f.publish.prepareStack(context.Background(), pubUser, review.Change{ID: review.ChangeID(f.change)}, review.PRSnapshot{NodeID: "PR_1", Number: 1})
	for _, tc := range []struct {
		err         error
		words, logs string
	}{
		{below, tStackLowerOthers.F(i18n.Ja, 40, "octocat"), "merge できません: 下にほかの人の PR があります"},
		{review.LinkBaseDiffers("develop", "release"), "変更と PR の base が違います: 変更の base は develop、PR の base は release です", "変更と PR の base が違います"},
	} {
		if got := i18n.Message(i18n.Ja, tc.err); got != tc.words {
			t.Errorf("shown %q, want %q", got, tc.words)
		}
		if got := ForLog(i18n.Ja, tc.err).String(); got != tc.logs {
			t.Errorf("logged %q, want %q", got, tc.logs)
		}
	}
}

// A refusal that names a branch it read has it on the screen, and the log has which refusal
// it was: also wrapped, and with no list of them to add to.
func TestForLogLeavesOutBranchesOfRefusals(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	const branch, oid = "main", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	merge := func(pr review.HeadPull) error {
		f := stackedMergeable(t)
		f.headPullsOf(branch, review.HeadPulls{BranchOID: oid, Pulls: []review.HeadPull{pr}})
		_, err := f.publish.PrepareMerge(ctx, pubUser, f.change)
		return err
	}
	pub := newPubFix(t)
	pub.git.setTracking("origin/"+branch, "")
	_, noBase := pub.publish.Prepare(ctx, pubUser, pub.change, false)
	left := []outbox.Op{{State: outbox.Held, Result: outbox.Result{Made: 1},
		PublishStack: &outbox.PublishStackPayload{Stack: true, Layers: []outbox.PublishLayer{{Head: branch}}}}}
	sentinel := errors.New("a refusal of a kind added later")
	for name, tc := range map[string]struct{ err, stands error }{
		"the layer under it open":   {merge(review.HeadPull{Number: 7}), ErrMergeLowerOpen},
		"the base merged":           {merge(review.HeadPull{Number: 7, Merged: true, HeadOID: oid}), ErrMergeBaseMerged},
		"no remote-tracking branch": {noBase, ErrNoTrackingBase},
		"a base not as on GitHub":   {followNoBase(branch), ErrFollowNoBase},
		"what is left of a stack":   {whyStackLeft(left, whyUnfinished), whyUnfinished},
		"one not listed":            {&keyedError{sentinel, i18n.Errorf(tFollowNoBase, branch)}, sentinel},
	} {
		if !errors.Is(tc.err, tc.stands) || !strings.Contains(i18n.Message(i18n.Ja, tc.err), branch) {
			t.Errorf("%s: shown %v", name, tc.err)
		}
		want := i18n.Message(i18n.Ja, tc.stands)
		for _, err := range []error{tc.err, fmt.Errorf("%s: %w", branch, tc.err), i18n.Errorf(tGroupItemAt, tc.err, 2)} {
			if got := ForLog(i18n.Ja, err).String(); got != want {
				t.Errorf("%s: logged %q, want %q", name, got, want)
			}
		}
	}
	// So do a branch or a merge-base that is not here, and a layer that stopped: what stopped
	// it is told as it is alone.
	setting := &FetchStopError{Reason: outbox.FFSettings, Detail: "core.fsmonitor"}
	for _, tc := range []struct {
		err  error
		want string
	}{
		{&review.NoBranchError{Name: "main"}, "the branch is not here"},
		{&review.NoMergeBaseError{Why: errors.New("main")}, (&review.NoMergeBaseError{}).LogCause()},
		{saysOfItself{}, "HTTP 502\nx"},
		{setting, i18n.Message(i18n.Ja, setting)},
		{followNoBase(branch), i18n.Message(i18n.Ja, ErrFollowNoBase)},
		{changedBy(pushRunsWhat, saysOfItself{}), "HTTP 502\nx"},
	} {
		for _, err := range []error{tc.err, &layerError{branch, tc.err}, fmt.Errorf("main: %w", &layerError{branch, tc.err})} {
			if got := ForLog(i18n.Ja, err).String(); got != tc.want {
				t.Errorf("%v: logged %q, want %q", err, got, tc.want)
			}
		}
	}
	// One in words with nothing read in them keeps them: they say what stopped.
	if got, want := ForLog(i18n.Ja, ErrSetBaseUnfinished).String(), tSetBaseUnfinished.In(i18n.Ja); got != want {
		t.Errorf("logged %q, want %q", got, want)
	}
}
