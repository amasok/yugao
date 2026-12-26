package app

import (
	"bytes"
	"context"
	"strings"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// MaxFileText is the largest file FileText reads.
const MaxFileText = 512 << 10

// FileText is the whole of the file in.Path of the diff DiffRange gives for in, on the
// diff's base and on its head: what its lines' colours are told from
// (openspec/changes/archive/2026-12-26-diff-reading design-color.md 2 章). Only a file of that diff is read, by
// the path the diff has for it on each side, and never one whose path is shown other than it
// is. Each line went through termsafe as the diff's lines do, so that the two compare. A side
// that is not there, not read, too large or binary is not Read: no error, its lines are then
// told from the diff alone.
func (q *Query) FileText(ctx context.Context, viewer actor.Actor, in DiffInput) (readmodel.FileText, error) {
	path := in.Path
	in.Path = "" // the diff last read is kept whole (diffMemo): it is not read again for one file
	d, err := q.DiffRange(ctx, viewer, in)
	if err != nil {
		return readmodel.FileText{}, err
	}
	out := readmodel.FileText{BaseOID: d.BaseOID, HeadOID: d.HeadOID}
	found := false
	for _, f := range d.Files {
		if path == "" || f.PathAltered || f.Path.String() != path {
			continue
		}
		found = true
		// (Two files of one path are a file whose type changed: one of each side.)
		if f.Status != "added" && !out.Base.Read {
			old := path
			if f.OldPath != "" {
				old = f.OldPath.String()
			}
			out.Base = q.sideText(ctx, d.BaseOID, old)
		}
		if f.Status != "deleted" && !out.Head.Read {
			out.Head = q.sideText(ctx, d.HeadOID, path)
		}
	}
	if err := ctx.Err(); err != nil {
		return readmodel.FileText{}, err
	}
	if !found {
		return readmodel.FileText{}, inputErr("path", errPathNotInDiff)
	}
	return out, nil
}

// sideText is path at commit oid, when it is a text of MaxFileText bytes at most.
func (q *Query) sideText(ctx context.Context, oid, path string) readmodel.SideText {
	n, err := q.git.FileSize(ctx, oid, path)
	if err != nil || n > MaxFileText {
		return readmodel.SideText{}
	}
	data, err := q.git.File(ctx, oid, path, MaxFileText)
	if err != nil || len(data) > MaxFileText || bytes.IndexByte(data, 0) >= 0 {
		return readmodel.SideText{}
	}
	lines := strings.Split(string(data), "\n")
	out := readmodel.SideText{Read: true, Lines: make([]termsafe.Text, len(lines))}
	for i, l := range lines {
		out.Lines[i] = termsafe.VisibleText(l)
	}
	return out
}
