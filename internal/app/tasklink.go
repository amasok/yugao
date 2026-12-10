package app

import (
	"context"
	"errors"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/termsafe"
)

// taskLink is the Asana task's link that may be put at the end of change c's body
// (openspec/changes/archive/2026-12-05-asana-task-linkdesign.md 2〜4 章): read from the .asana.json of the
// work tree its head is checked out in, made of the gid alone. "" with a note says why
// there is none; "" without one: nothing to show. where is the file, to show.
func (p approvalLocal) taskLink(ctx context.Context, c review.Change) (link, note, where string) {
	f, err := p.git.TaskFile(ctx, c.HeadBranch)
	var te *outbox.TaskFileError
	switch {
	case errors.Is(err, outbox.ErrNoTaskFile):
		return "", "", ""
	case errors.As(err, &te):
		return "", te.Why, ""
	case err != nil:
		return "", outbox.TaskNoWorktree.In(i18n.Default()), ""
	}
	where = termsafe.Visible(f.Where)
	gid, why := outbox.TaskGID(f.Data)
	if gid == "" {
		return "", why, where
	}
	link = outbox.TaskURL(gid)
	switch {
	case outbox.HasTask(c.Body, gid):
		return "", outbox.TaskInBody.In(i18n.Default()), where
	case len(outbox.WithTaskLink(i18n.Default(), c.Body, link)) > review.MaxDescriptionBytes:
		return "", outbox.TaskTooLong.In(i18n.Default()), where
	}
	return link, "", where
}
