package readmodel

import (
	"cmp"
	"slices"
)

// The stacks on the dashboard (openspec/changes/archive/2026-12-25-stacked-prs design-tui.md 2 章): a stack's
// rows go one after another, the upper layer above, and a layer that is in another
// section is shown faint among them (DashStackRef; design.md 2.4).

// stackEntriesWith are the layers entries of the repository of key with, when others is
// not nil, the pull requests of GitHub's lists that entries have not.
func stackEntriesWith(entries []StackEntry, key string, others *Others) []StackEntry {
	if others == nil {
		return entries
	}
	numbers := map[int]bool{}
	for _, e := range entries {
		if e.Node.Number > 0 {
			numbers[e.Node.Number] = true
		}
	}
	return append(append([]StackEntry(nil), entries...), StackEntriesOfLists(key, *others, numbers)...)
}

// dashStackSections are the sections whose rows are layers of stacks.
var dashStackSections = []DashSection{DashReview, DashMine, DashLocal}

// stackedKind reports whether a row of kind k can be a layer of a stack.
func stackedKind(k DashKind) bool {
	switch k {
	case DashOther, DashTheirs, DashChange, DashMinePR:
		return true
	}
	return false
}

// dashStacks puts on the rows of out (sections 1 to 3) the stacks they are layers of:
// those of the stores' changes joined with GitHub's lists, a pull request not taken in
// found by its number.
func dashStacks(out map[DashSection][]DashRow, byKey map[string]*CrossRepo, others *Others) {
	stacks := map[string]map[string]*Stack{}
	of := func(key string) map[string]*Stack {
		if s, ok := stacks[key]; ok {
			return s
		}
		var entries []StackEntry
		if cr := byKey[key]; cr != nil && cr.Status == CrossOK {
			entries = cr.StackEntries
		}
		entries = stackEntriesWith(entries, key, others)
		var s map[string]*Stack
		if len(entries) > 0 {
			s = StacksWithLists(entries)
		}
		stacks[key] = s
		return s
	}
	for _, sec := range dashStackSections {
		rows := out[sec]
		for i := range rows {
			r := &rows[i]
			if !stackedKind(r.Kind) {
				continue
			}
			switch s := of(r.Key); {
			case r.ChangeID != "":
				r.Stack = s[r.ChangeID]
			case r.Number > 0:
				r.Stack = s[StackNumberKey(r.Number)]
			}
		}
	}
}

// stackGroup names the stack row r is shown in among the dashboard's ("" when it is in
// none of 2 layers or more).
func stackGroup(r DashRow) string {
	if r.Stack == nil || r.Stack.Size < 2 || r.Stack.Chain() == "" {
		return ""
	}
	return r.Key + "\x00" + r.Stack.Chain()
}

// StackGroup names the stack r is shown in among the dashboard's rows: the same for the
// rows of one stack, "" for a row in none of 2 layers or more.
func (r DashRow) StackGroup() string { return stackGroup(r) }

// Layer is the layer of r's stack r is (nil when it is in none).
func (r DashRow) Layer() *StackLayer {
	if r.Stack == nil {
		return nil
	}
	for i := range r.Stack.Layers {
		if r.Stack.Layers[i].Here {
			return &r.Stack.Layers[i]
		}
	}
	return nil
}

// DashStackRefs are the faint rows of section sec: for each stack that has a row there,
// its layers that have none (a layer of another section, or the layer a branch left),
// each with the row of all it stands for when there is one. They are counted nowhere.
func DashStackRefs(all map[DashSection][]DashRow, sec DashSection) []DashRow {
	type group struct {
		row  DashRow // one of its rows
		have map[int]bool
	}
	var order []string
	groups := map[string]*group{}
	for _, r := range all[sec] {
		k := stackGroup(r)
		if k == "" || r.Kind == DashStackRef {
			continue
		}
		g := groups[k]
		if g == nil {
			g = &group{row: r, have: map[int]bool{}}
			groups[k] = g
			order = append(order, k)
		}
		g.have[r.Stack.Position] = true
	}
	if len(order) == 0 {
		return nil
	}
	// The rows the faint ones stand for, by their change or their pull request.
	real := map[string]*DashRow{}
	for _, s := range dashStackSections {
		rows := all[s]
		for i := range rows {
			r := &rows[i]
			if !stackedKind(r.Kind) {
				continue
			}
			id := r.Key + "\x00" + r.ChangeID
			if r.ChangeID == "" {
				id = r.Key + "\x00" + StackNumberKey(r.Number)
			}
			if _, dup := real[id]; !dup {
				real[id] = r
			}
		}
	}
	var out []DashRow
	for _, k := range order {
		g := groups[k]
		for _, l := range g.row.Stack.Layers {
			if g.have[l.Position] {
				continue
			}
			s := *g.row.Stack
			s.Position, s.Next = l.Position, StackNext{Kind: NextNone}
			s.Layers = slices.Clone(s.Layers)
			for i := range s.Layers {
				s.Layers[i].Here = s.Layers[i].Position == l.Position
			}
			ref := DashRow{Section: sec, Kind: DashStackRef, Key: g.row.Key, Repo: g.row.Repo, Number: l.Number,
				Title: l.Title, Head: l.Head, Stack: &s}
			id := g.row.Key + "\x00" + l.ChangeID
			if l.ChangeID == "" {
				id = g.row.Key + "\x00" + StackNumberKey(l.Number)
			}
			if o := real[id]; o != nil && (l.ChangeID != "" || l.Number > 0) {
				ref.Ref = o
			}
			out = append(out, ref)
		}
	}
	return out
}

// WithStackRefs are rows with those of refs (DashStackRefs's) whose stack has a row among
// them, each stack's rows one after another (GroupDashStacks).
func WithStackRefs(rows, refs []DashRow) []DashRow {
	shown := map[string]bool{}
	for _, r := range rows {
		if k := stackGroup(r); k != "" {
			shown[k] = true
		}
	}
	for _, r := range refs {
		if r.Kind == DashStackRef && shown[stackGroup(r)] {
			rows = append(rows, r)
		}
	}
	GroupDashStacks(rows)
	return rows
}

// GroupDashStacks puts each stack's rows one after another, the upper layer first, where
// the first of them (not a faint one) was: a stack takes the place of its row that comes
// first in the order (design-tui.md 2 章). The other rows keep their order.
func GroupDashStacks(rows []DashRow) {
	members := map[string][]DashRow{}
	for _, r := range rows {
		if k := stackGroup(r); k != "" {
			members[k] = append(members[k], r)
		}
	}
	if len(members) == 0 {
		return
	}
	out := make([]DashRow, 0, len(rows))
	done := map[string]bool{}
	for _, r := range rows {
		k := stackGroup(r)
		switch {
		case k == "":
			out = append(out, r)
		case !done[k] && r.Kind != DashStackRef:
			done[k] = true
			m := members[k]
			slices.SortStableFunc(m, func(a, b DashRow) int { return cmp.Compare(b.Stack.Position, a.Stack.Position) })
			out = append(out, m...)
		}
	}
	for _, r := range rows {
		// (faint rows alone: their stack has no row here)
		if k := stackGroup(r); k != "" && !done[k] {
			out = append(out, r)
		}
	}
	copy(rows, out)
}
