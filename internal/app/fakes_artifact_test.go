package app

import (
	"context"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/textfit"
)

// The hub's artifacts (#387), read and put as ghsync's Sender does (its own tests show it
// against the fake GitHub, internal/ghsync/artifact_put_test.go).

// addArt puts artifact a on pull request #1.
func (h *fakeHub) addArt(a review.Artifact) {
	h.edit(1, func(p *hubPR) { p.artifacts = append(p.artifacts, a) })
}

// arts are the artifacts of pull request #1.
func (h *fakeHub) arts() []review.Artifact {
	h.hmu.Lock()
	defer h.hmu.Unlock()
	return append([]review.Artifact(nil), h.byNumber(1).artifacts...)
}

// artPuts are the puts that reached the hub, made or not.
func (h *fakeHub) artPuts() []hubWrite {
	h.hmu.Lock()
	defer h.hmu.Unlock()
	var out []hubWrite
	for _, w := range h.log {
		if w.op == "PutArtifact" {
			out = append(out, w)
		}
	}
	return out
}

func (h *fakeHub) viewerDBID() int64 {
	if h.viewerDB != 0 {
		return h.viewerDB
	}
	return artViewer
}

func (h *fakeHub) ArtifactTarget(_ context.Context, link review.PRLink) (review.ArtifactTarget, error) {
	v := h.viewerNow()
	h.hmu.Lock()
	defer h.hmu.Unlock()
	if h.artErr != nil {
		return review.ArtifactTarget{}, h.artErr
	}
	out := review.ArtifactTarget{ViewerID: v.ID, ViewerLogin: v.Login, ViewerDBID: h.viewerDBID(), ReadAt: h.Now()}
	p := h.byNumber(link.Number)
	if p == nil {
		return out, nil
	}
	out.Found, out.NodeID, out.State, out.HeadOID = true, p.id, p.state, h.headOf(p)
	out.CrossRepository, out.AuthorIsViewer = p.headRepo != "", !p.theirs && !p.notMine
	for _, a := range p.artifacts {
		if a.CreatorID == h.viewerDBID() {
			out.Mine = append(out.Mine, a)
		}
	}
	return out, nil
}

func (h *fakeHub) LookArtifact(_ context.Context, v outbox.Verified) outbox.ArtifactSeen {
	me := h.viewerNow()
	h.hmu.Lock()
	defer h.hmu.Unlock()
	if r, ok := h.readFails["LookArtifact"]; ok {
		return outbox.ArtifactSeen{Failed: &r}
	}
	ap := v.Op().Artifact
	p := h.byNumber(ap.Number)
	if p == nil {
		return outbox.ArtifactSeen{}
	}
	out := outbox.ArtifactSeen{Found: true, NodeID: p.id, State: p.state, HeadOID: h.headOf(p), AuthorIsViewer: !p.theirs && !p.notMine,
		ViewerID: me.ID, ViewerDBID: h.viewerDBID(), At: h.Now()}
	for i, a := range p.artifacts {
		if a.CreatorID != h.viewerDBID() || textfit.Fold(a.Name) != textfit.Fold(ap.ArtifactName) {
			continue
		}
		out.Alike++
		if a.Name != ap.ArtifactName {
			out.OtherSpelling = true
			continue
		}
		out.Has, out.Number, out.SHA, out.Commit, out.Item = true, a.Number, a.BodySHA, a.CommitOID, &p.artifacts[i]
		out.IsAfter = outbox.ArtifactBodyEqual(a.Body, ap.AfterBody)
	}
	return out
}

func (h *fakeHub) PutArtifact(_ context.Context, v outbox.Verified) outbox.Report {
	h.hmu.Lock()
	defer h.hmu.Unlock()
	ap := v.Op().Artifact
	fail, lost := h.write(hubWrite{op: "PutArtifact", target: ap.ArtifactName, body: ap.AfterBody, commit: ap.CommitOID})
	if fail != nil {
		return *fail
	}
	p := h.byID(ap.PRNodeID)
	i := -1
	for j, a := range p.artifacts {
		if a.CreatorID == h.viewerDBID() && a.Name == ap.ArtifactName {
			i = j
		}
	}
	if i < 0 {
		n := len(p.artifacts) + 1
		p.artifacts = append(p.artifacts, ghArt(int64(100+n), n, ap.ArtifactName, "", h.viewerDBID()))
		i = len(p.artifacts) - 1
	}
	a := &p.artifacts[i]
	a.Body, a.BodyBytes, a.BodySHA, a.CommitOID = ap.AfterBody, len(ap.AfterBody), review.ArtifactBodySHA(ap.AfterBody), ap.CommitOID
	a.BodyExact, a.Updater, a.UpdaterID, a.UpdatedAt = true, "me", h.viewerDBID(), h.Now()
	if lost {
		return hubLost
	}
	made := *a
	return outbox.Report{Outcome: outbox.Sent, Result: outbox.Result{Number: a.Number, At: h.Now()}, Artifact: &made}
}
