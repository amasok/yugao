package outbox

import "slices"

// clone is o with nothing shared with it: its payloads, and the slices and pointers in them,
// are copied too. nil stays nil and empty stays empty (SignedMessage and the fingerprints
// are of the same bytes). TestCloneSharesNothing fails for one forgotten here.
func (o Op) clone() Op {
	o.Push = clonePtr(o.Push)
	o.Create = clonePtr(o.Create)
	if o.Respond = clonePtr(o.Respond); o.Respond != nil {
		p := o.Respond
		p.Reviewers, p.Teams, p.FixCommits = slices.Clone(p.Reviewers), slices.Clone(p.Teams), slices.Clone(p.FixCommits)
	}
	if o.Merge = clonePtr(o.Merge); o.Merge != nil {
		o.Merge.Cleanup, o.Merge.Layers = o.Merge.Cleanup.clone(), slices.Clone(o.Merge.Layers)
		for i := range o.Merge.Layers {
			o.Merge.Layers[i].Cleanup = o.Merge.Layers[i].Cleanup.clone()
		}
	}
	if o.PublishStack = clonePtr(o.PublishStack); o.PublishStack != nil {
		p := o.PublishStack
		p.Layers, p.With = slices.Clone(p.Layers), slices.Clone(p.With)
		for i := range p.Layers {
			l := &p.Layers[i]
			l.Users, l.Teams = slices.Clone(l.Users), slices.Clone(l.Teams)
		}
	}
	o.LayerChanges = slices.Clone(o.LayerChanges)
	if o.Request = clonePtr(o.Request); o.Request != nil {
		p := o.Request
		p.Users, p.Teams = slices.Clone(p.Users), slices.Clone(p.Teams)
	}
	if o.Review = clonePtr(o.Review); o.Review != nil {
		p := o.Review
		p.Line, p.Lines = clonePtr(p.Line), slices.Clone(p.Lines)
	}
	o.Edit = clonePtr(o.Edit)
	o.Artifact = clonePtr(o.Artifact)
	return o
}

func (c *MergeCleanup) clone() *MergeCleanup {
	if c = clonePtr(c); c != nil {
		c.Base, c.Fix, c.Worktree = clonePtr(c.Base), c.Fix.clone(), c.Worktree.clone()
	}
	return c
}

func (t *CleanupTree) clone() *CleanupTree {
	if t = clonePtr(t); t != nil {
		t.Ignored = clonePtr(t.Ignored)
	}
	return t
}

// clonePtr points at a copy of *p (nil for nil). What the copy points at is still shared.
func clonePtr[T any](p *T) *T {
	if p == nil {
		return nil
	}
	c := *p
	return &c
}
