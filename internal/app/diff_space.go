package app

import (
	"context"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/readmodel"
)

// DiffSpacesInput is a diff on a screen: what DiffRange was asked for, and the base and the
// head it gave.
type DiffSpacesInput struct {
	DiffInput
	Base, Head string
}

// DiffSpaces is what changed in spaces only in the diff on the screen (openspec/changes/
// diff-reading design-space.md 1 章), by the numbers of its files and lines. When that diff is
// another now, it is ErrChanged: the numbers would be of other lines. The lines are read from
// git again, for they are held against each other as git gave them, not as they are shown.
func (q *Query) DiffSpaces(ctx context.Context, viewer actor.Actor, in DiffSpacesInput) (readmodel.DiffSpaces, error) {
	d, err := q.DiffRange(ctx, viewer, in.DiffInput)
	if err != nil {
		return readmodel.DiffSpaces{}, err
	}
	if d.BaseOID != in.Base || d.HeadOID != in.Head {
		return readmodel.DiffSpaces{}, ErrChanged
	}
	if len(d.Files) == 0 {
		return readmodel.DiffSpaces{}, nil
	}
	all, err := q.git.Diff(ctx, d.BaseOID, d.HeadOID)
	if err != nil {
		return readmodel.DiffSpaces{}, err
	}
	// The files of the range, which leaves some out (a thread's), in the same order.
	files := make([]anchor.File, 0, len(d.Files))
	for _, f := range all {
		if n := len(files); n < len(d.Files) && anchor.PathKey(f.Path) == d.Files[n].PathKey && string(f.Status) == d.Files[n].Status {
			files = append(files, f)
		}
	}
	if len(files) != len(d.Files) {
		return readmodel.DiffSpaces{}, ErrChanged
	}
	return readmodel.FromSpaces(anchor.Spaces(files)), nil
}
