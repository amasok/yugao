package app

import (
	"context"
	"strings"
	"sync"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// The marks of a layer's diff (openspec/changes/archive/2026-12-25-stacked-prs design-local.md 1 章): on the
// layer's own diff, the lines the layer over it changes again; on the diff from the trunk,
// the layer that put each line. They are read for one file, the one open, and only told
// when the layers sit on each other as the store has them: a layer whose lower layer moved
// has none (no mark rather than a wrong one).

// StackMarksInput is what StackMarks takes: the change, the range its diff is shown in
// (RangeAll, the layer's own, when ""; or RangeTrunk) and the file, by its path at the
// change's head.
type StackMarksInput struct {
	Change string
	Range  string
	Path   string
}

// stackLayer is a layer of the stack a change is in, as the marks need it.
type stackLayer struct {
	pos    int
	change review.Change
	stale  string
}

// shifted reports whether l does not sit on the lower layer's head as the store has it.
// A trunk gone ahead (StaleTrunkMoved) moves no layer against another.
func (l stackLayer) shifted() bool { return l.stale != "" && l.stale != review.StaleTrunkMoved }

// stackAround is the change changeRef names and, when it is a layer of a stack, the
// layers under it that are changes here and open, one on another down from it (lower,
// the bottom first), and the one over it (upper; nil for none).
type stackAround struct {
	here  stackLayer
	lower []stackLayer
	upper *stackLayer
}

func (q *Query) stackAround(ctx context.Context, changeRef string) (stackAround, error) {
	id, err := q.changeID(ctx, changeRef)
	if err != nil {
		return stackAround{}, err
	}
	var out stackAround
	err = q.store.View(ctx, func(tx ReadTx) error {
		c, err := tx.Change(id)
		if err != nil {
			return err
		}
		out.here = stackLayer{pos: 1, change: c}
		if c.State == review.StateClosed {
			return nil
		}
		entries, err := stackEntries(tx, q.now(), nil)
		if err != nil {
			return err
		}
		s := readmodel.StacksOf(entries)[string(id)]
		if s == nil {
			return nil
		}
		at := map[int]readmodel.StackLayer{}
		for _, l := range s.Layers {
			at[l.Position] = l
		}
		out.here.pos, out.here.stale = s.Position, at[s.Position].Stale
		layer := func(pos int) (*stackLayer, error) {
			l, ok := at[pos]
			if !ok || l.ChangeID == "" || l.State == readmodel.StackMerged || l.State == readmodel.StackClosed {
				return nil, nil
			}
			id, err := review.ParseChangeID(l.ChangeID)
			if err != nil {
				return nil, nil // (not a change of this store)
			}
			lc, err := tx.Change(id)
			if err != nil || lc.State == review.StateClosed {
				return nil, err
			}
			return &stackLayer{pos: pos, change: lc, stale: l.Stale}, nil
		}
		if out.upper, err = layer(s.Position + 1); err != nil {
			return err
		}
		for pos := s.Position - 1; pos >= 1; pos-- {
			l, err := layer(pos)
			if err != nil {
				return err
			}
			if l == nil {
				break
			}
			out.lower = append([]stackLayer{*l}, out.lower...)
		}
		return nil
	})
	return out, err
}

// trunkRange is where the diff from the trunk of a layer starts.
type trunkRange struct {
	base   string       // the commit it starts at
	layers []stackLayer // the layers in it, the lowest first, the layer itself last
	// shifted: one of the layers does not sit on the one under it as the store has it, so
	// which layer a commit is of is not told.
	shifted bool
}

// trunkOf is the diff from the trunk of the layer a is seen from: from the merge-base of
// the lowest layer under it that is a change here, when that is in the layer's history,
// else from the next one's up, at last the layer's own (the same as its own diff).
func (q *Query) trunkOf(ctx context.Context, a stackAround) (trunkRange, error) {
	all := append(append([]stackLayer{}, a.lower...), a.here)
	head := a.here.change.HeadOID
	var bases []string
	for _, l := range all {
		bases = append(bases, l.change.BaseOID)
	}
	key := "trunk/" + head + "/" + strings.Join(bases, ",")
	from, ok := q.marks.from(key)
	if !ok {
		from = len(all) - 1
		for i, l := range all[:len(all)-1] {
			if !review.ValidOID(l.change.BaseOID) {
				continue
			}
			in, err := q.git.IsAncestor(ctx, l.change.BaseOID, head)
			if err != nil {
				return trunkRange{}, err
			}
			if in {
				from = i
				break
			}
		}
		q.marks.setFrom(key, from)
	}
	out := trunkRange{base: all[from].change.BaseOID, layers: all[from:]}
	for _, l := range out.layers[1:] {
		out.shifted = out.shifted || l.shifted()
	}
	return out, nil
}

// layersOf tells, for each commit of t's range, the position of the lowest layer that has
// it: each layer's commits from the range's start are read once (git log), the lowest
// layer first.
func (q *Query) layersOf(ctx context.Context, t trunkRange) (map[string]int, error) {
	key := "layers/" + t.base
	for _, l := range t.layers {
		key += "/" + l.change.HeadOID
	}
	if at, ok := q.marks.layers(key); ok {
		return at, nil
	}
	at := map[string]int{}
	for _, l := range t.layers {
		cs, err := q.git.Commits(ctx, t.base, l.change.HeadOID)
		if err != nil {
			return nil, err
		}
		for _, c := range cs {
			if _, ok := at[c.OID]; !ok {
				at[c.OID] = l.pos
			}
		}
	}
	q.marks.setLayers(key, at)
	return at, nil
}

// trunkDiff fills out as the diff from the trunk of the layer c (RangeTrunk): where it
// starts, the lowest layer in it, and of each file the layer whose commit changed it last
// (when the layers are not shifted and that commit was read).
func (q *Query) trunkDiff(ctx context.Context, in DiffInput, keep func(anchor.File) bool, out *readmodel.Diff) error {
	a, err := q.stackAround(ctx, in.Change)
	if err != nil {
		return err
	}
	t, err := q.trunkOf(ctx, a)
	if err != nil {
		return err
	}
	out.BaseOID, out.FromLayer = t.base, t.layers[0].pos
	files, err := q.rangeFiles(ctx, RangeTrunk, t.base, a.here.change.HeadOID, in.Path, keep)
	if err != nil {
		return err
	}
	out.Files = files
	if t.shifted || len(t.layers) < 2 {
		return nil
	}
	at, err := q.layersOf(ctx, t)
	if err != nil {
		return nil // the files are shown without their layers
	}
	for i := range files {
		if c := files[i].Commit; c != nil {
			files[i].Layer = at[c.OID]
		}
	}
	return nil
}

// StackMarks are the marks of one file of a layer's diff, for the diff screen (one viewer
// may read): with the layer's own diff, the lines of the head that the layer over it
// removes or rewrites (their value that layer's position); with the diff from the trunk,
// for each line of the head the position of the layer that put it. Shifted says they are
// not told because the layers moved against each other. A change in no stack has none.
func (q *Query) StackMarks(ctx context.Context, _ actor.Actor, in StackMarksInput) (readmodel.StackMarks, error) {
	rng := in.Range
	if rng == "" {
		rng = RangeAll
	}
	out := readmodel.StackMarks{Range: rng, Lines: map[int]int{}}
	if rng != RangeAll && rng != RangeTrunk {
		return out, inputErr("range", errBadRange)
	}
	if in.Path == "" {
		return out, inputErr("path", errPathNotInDiff)
	}
	a, err := q.stackAround(ctx, in.Change)
	if err != nil {
		return out, err
	}
	head := a.here.change.HeadOID
	out.HeadOID = head
	if rng == RangeAll {
		up := a.upper
		if up == nil {
			return out, nil
		}
		// The layer over this one starts at this one's head: its diff's old lines are
		// this head's lines. No mark either while this layer is to be stacked again on
		// the one under it: its diff may have the lower layer's changes then (tasks 5.5).
		if a.here.shifted() || up.shifted() || !(up.change.UnderOID == head || up.change.UnderOID == "" && up.change.BaseOID == head) {
			out.Shifted = true
			return out, nil
		}
		files, err := q.upperDiff(ctx, head, up.change.HeadOID)
		if err != nil {
			return out, err
		}
		for _, f := range files {
			old := f.OldPath
			if old == "" {
				old = f.Path
			}
			if old != in.Path || f.Status == anchor.Added || f.Status == anchor.Copied {
				continue
			}
			for _, h := range f.Hunks {
				for _, l := range h.Lines {
					if l.Kind == anchor.Del && l.Old > 0 {
						out.Lines[l.Old] = up.pos
					}
				}
			}
		}
		return out, nil
	}
	t, err := q.trunkOf(ctx, a)
	if err != nil {
		return out, err
	}
	if t.shifted {
		out.Shifted = true
		return out, nil
	}
	if len(t.layers) < 2 {
		return out, nil
	}
	oids, err := q.blame(ctx, t.base, head, in.Path)
	if err != nil {
		return out, err
	}
	at, err := q.layersOf(ctx, t)
	if err != nil {
		return out, err
	}
	for i, oid := range oids {
		if pos, ok := at[oid]; ok {
			out.Lines[i+1] = pos
		}
	}
	return out, nil
}

// upperDiff is git's diff of base to head, the last one read kept (the marks of a layer's
// files are all read from the one diff of the layer over it).
func (q *Query) upperDiff(ctx context.Context, base, head string) ([]anchor.File, error) {
	key := "upper/" + base + ".." + head
	if files, ok := q.marks.diff(key); ok {
		return files, nil
	}
	files, err := q.git.Diff(ctx, base, head)
	if err != nil {
		return nil, err
	}
	q.marks.setDiff(key, files)
	return files, nil
}

// blame is git's blame of path from base to head, the last one read kept.
func (q *Query) blame(ctx context.Context, base, head, path string) ([]string, error) {
	key := "blame/" + base + ".." + head + "/" + path
	if oids, ok := q.marks.blame(key); ok {
		return oids, nil
	}
	oids, err := q.git.Blame(ctx, base, head, path)
	if err != nil {
		return nil, err
	}
	q.marks.setBlame(key, oids)
	return oids, nil
}

// marksMemo keeps what the marks last read from git, one of each kind: the object ids in
// the keys name what was read, so a kept one is never of other commits. What it hands out
// is only read.
type marksMemo struct {
	mu                                    sync.Mutex
	fromKey, layersKey, diffKey, blameKey string
	fromAt                                int
	layersAt                              map[string]int
	files                                 []anchor.File
	oids                                  []string
}

func (m *marksMemo) from(key string) (int, bool) {
	if m == nil {
		return 0, false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.fromAt, m.fromKey == key
}

func (m *marksMemo) setFrom(key string, at int) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.fromKey, m.fromAt = key, at
}

func (m *marksMemo) layers(key string) (map[string]int, bool) {
	if m == nil {
		return nil, false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.layersAt, m.layersKey == key
}

func (m *marksMemo) setLayers(key string, at map[string]int) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.layersKey, m.layersAt = key, at
}

func (m *marksMemo) diff(key string) ([]anchor.File, bool) {
	if m == nil {
		return nil, false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.files, m.diffKey == key
}

func (m *marksMemo) setDiff(key string, files []anchor.File) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.diffKey, m.files = key, files
}

func (m *marksMemo) blame(key string) ([]string, bool) {
	if m == nil {
		return nil, false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.oids, m.blameKey == key
}

func (m *marksMemo) setBlame(key string, oids []string) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.blameKey, m.oids = key, oids
}
