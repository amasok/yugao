package app

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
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
