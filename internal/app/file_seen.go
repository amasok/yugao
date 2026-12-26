package app

import (
	"context"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// The files of a change's diff the user marked seen while reading it (#432,
// openspec/changes/archive/2026-12-26-diff-reading design-seen.md). A bookmark: no approval, nothing sent and
// no turn reads it, and it is not what the user saw of what is to be sent (send_seen.go).
// The store is read for it here only (internal/archtest).

var (
	tSeenFilesFull   = i18n.New("「見た」を付けたファイルが多すぎます (1 つの変更に %d まで)", "too many files marked seen (at most %d in a change)")
	errSeenFilesFull = i18n.Errorf(tSeenFilesFull, review.MaxSeenFiles)
)

// FileSeenInput is a file of a change's diff to mark seen, or to take the mark off, as the
// screen had it: the base and the head of the diff of the whole change, and the file's key and
// digest in it (readmodel.DiffFile). Files are the keys of all the files of that diff: when
// a change has too many marks, those of other files go first.
type FileSeenInput struct {
	Change          string
	Base, Head      string
	PathKey, Digest [32]byte
	Seen            bool
	Files           [][32]byte
}

// MarkFileSeen marks a file seen, or takes the mark off. When the change's diff is another
// now, nothing is written (ErrChanged): the user did not see what the mark would be on. No
// git is run.
func (r *Review) MarkFileSeen(ctx context.Context, by actor.Actor, in FileSeenInput) error {
	if err := actor.Check(by, actor.OpMarkFileSeen); err != nil {
		return err
	}
	id, err := r.changeID(ctx, in.Change)
	if err != nil {
		return err
	}
	return r.store.Update(ctx, func(tx Tx) error {
		c, err := tx.Change(id)
		if err != nil {
			return err
		}
		if c.BaseOID != in.Base || c.HeadOID != in.Head {
			return ErrChanged
		}
		if !in.Seen {
			return tx.DeleteSeenFile(id, in.PathKey)
		}
		seen, err := tx.SeenFiles(id)
		if err != nil {
			return err
		}
		if _, has := seen[in.PathKey]; !has && len(seen) >= review.MaxSeenFiles {
			if err := dropSeenFiles(tx, id, seen, in.Files); err != nil {
				return err
			}
		}
		return tx.PutSeenFile(id, in.PathKey, in.Digest)
	})
}

// dropSeenFiles takes away the marks seen of change id of the files not in files:
// errSeenFilesFull when there are none.
func dropSeenFiles(tx Tx, id review.ChangeID, seen map[[32]byte][32]byte, files [][32]byte) error {
	keep := make(map[[32]byte]bool, len(files))
	for _, k := range files {
		keep[k] = true
	}
	dropped := false
	for k := range seen {
		if keep[k] {
			continue
		}
		if err := tx.DeleteSeenFile(id, k); err != nil {
			return err
		}
		dropped = true
	}
	if !dropped {
		return errSeenFilesFull
	}
	return nil
}

// FileSeen are the files of change changeRef marked seen: the digest of each when it was
// marked, by its path's key. Whether one is still seen is told by its digest in the diff now.
func (q *Query) FileSeen(ctx context.Context, _ actor.Actor, changeRef string) (map[[32]byte][32]byte, error) {
	id, err := q.changeID(ctx, changeRef)
	if err != nil {
		return nil, err
	}
	return q.seenFiles(ctx, id)
}

func (q *Query) seenFiles(ctx context.Context, id review.ChangeID) (seen map[[32]byte][32]byte, err error) {
	err = q.store.View(ctx, func(tx ReadTx) error {
		seen, err = tx.SeenFiles(id)
		return err
	})
	return seen, err
}

// fillSeen fills Seen of files, those of the diff of the whole change id.
func (q *Query) fillSeen(ctx context.Context, id review.ChangeID, files []readmodel.DiffFile) error {
	seen, err := q.seenFiles(ctx, id)
	if err != nil {
		return err
	}
	for i := range files {
		switch digest, ok := seen[files[i].PathKey]; {
		case !ok:
		case digest == files[i].Digest:
			files[i].Seen = readmodel.FileSeen
		default:
			files[i].Seen = readmodel.FileChanged
		}
	}
	return nil
}
