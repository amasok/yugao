package app

import (
	"sync"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// diffMemo keeps the last diff DiffRange read from git (#157): the files of git diff base
// head kept for one path ("" for all), as readmodel gives them. get_diff reads a long diff
// a page at a time, and every page asked DiffRange again; while the base and the head are
// the same commits (full object ids: what they name does not change), the next page uses
// the diff kept instead of running git diff and termsafe on every line again.
//
// Only the reading of git is kept: DiffRange still reads the change (and what viewer may
// read) from the store every time, and so the base and the head it asks for. Callers get
// a copy, so that one changing what it got does not change what the next one gets.
type diffMemo struct {
	mu sync.Mutex
	ok bool
	// rng is the range's kind: the files of the whole change have no commits, those of
	// another range from the same base do.
	rng, base, head, path string
	files                 []readmodel.DiffFile
}

// get is the files kept for rng, base, head and path, when they are the last ones read.
func (m *diffMemo) get(rng, base, head, path string) ([]readmodel.DiffFile, bool) {
	if m == nil {
		return nil, false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.ok || m.rng != rng || m.base != base || m.head != head || m.path != path {
		return nil, false
	}
	return cloneFiles(m.files), true
}

// put keeps files as the diff of base to head for rng and path, in place of the last. Only
// full object ids are kept.
func (m *diffMemo) put(rng, base, head, path string, files []readmodel.DiffFile) {
	if m == nil || !review.ValidOID(base) || !review.ValidOID(head) {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ok, m.rng, m.base, m.head, m.path, m.files = true, rng, base, head, path, cloneFiles(files)
}

// cloneFiles is files with their own commits, hunks and lines.
func cloneFiles(files []readmodel.DiffFile) []readmodel.DiffFile {
	out := make([]readmodel.DiffFile, len(files))
	for i, f := range files {
		out[i] = f
		if f.Commit != nil {
			c := *f.Commit
			out[i].Commit = &c
		}
		if f.Hunks == nil {
			continue
		}
		out[i].Hunks = make([]readmodel.DiffHunk, len(f.Hunks))
		for j, h := range f.Hunks {
			out[i].Hunks[j] = h
			if h.Lines != nil {
				out[i].Hunks[j].Lines = append(make([]readmodel.DiffLine, 0, len(h.Lines)), h.Lines...)
			}
		}
	}
	return out
}
