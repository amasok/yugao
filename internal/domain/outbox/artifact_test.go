package outbox

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
)

var (
	artHead = strings.Repeat("b", 40)
	artOld  = strings.Repeat("a", 40)
)

// artifactPayload replaces #2 of the viewer's (database id 42) with another body on the head.
func artifactPayload() ArtifactPayload {
	return ArtifactPayload{Owner: "Octo", Name: "Hello", Number: 7, PRNodeID: "PR_7", ViewerDBID: 42,
		ArtifactName: "test-report", Type: review.ArtifactMarkdown, HasBefore: true, BeforeNumber: 2,
		BeforeSHA: review.ArtifactBodySHA("old"), BeforeCommit: artOld, AfterBody: "# Test report\n\n- ok",
		CommitOID: artHead, ProposedBy: "agent:mcp:claude-code"}
}

// Every field of the payload and the viewer's node id is in the fingerprint, each changed
// alone (design-write.md 5 章の表).
func TestArtifactDigestHasEveryField(t *testing.T) {
	t.Parallel()
	base := artifactPayload()
	d := ArtifactDigest(base, "U_me")
	for name, change := range map[string]func(p *ArtifactPayload){
		"owner":         func(p *ArtifactPayload) { p.Owner = "other" },
		"name":          func(p *ArtifactPayload) { p.Name = "other" },
		"number":        func(p *ArtifactPayload) { p.Number = 8 },
		"pr_node_id":    func(p *ArtifactPayload) { p.PRNodeID = "PR_8" },
		"viewer_db_id":  func(p *ArtifactPayload) { p.ViewerDBID = 43 },
		"artifact_name": func(p *ArtifactPayload) { p.ArtifactName = "Test-Report" }, // the case alone
		"type":          func(p *ArtifactPayload) { p.Type = review.ArtifactHTML },
		"has_before":    func(p *ArtifactPayload) { p.HasBefore = false },
		"before_number": func(p *ArtifactPayload) { p.BeforeNumber = 3 },
		"before_sha":    func(p *ArtifactPayload) { p.BeforeSHA = review.ArtifactBodySHA("older") },
		"before_commit": func(p *ArtifactPayload) { p.BeforeCommit = "" },
		"after_body":    func(p *ArtifactPayload) { p.AfterBody += "\n" },
		"commit_oid":    func(p *ArtifactPayload) { p.CommitOID = artOld },
		"proposed_by":   func(p *ArtifactPayload) { p.ProposedBy = "user:tui" },
	} {
		p := base
		change(&p)
		if ArtifactDigest(p, "U_me") == d {
			t.Errorf("%s is not in the fingerprint", name)
		}
		if len(ArtifactChangesIn(i18n.Ja, base, p)) != 1 || len(ArtifactChangesIn(i18n.En, base, p)) != 1 {
			t.Errorf("%s: the words are %q", name, ArtifactChangesIn(i18n.Ja, base, p))
		}
	}
	if ArtifactDigest(base, "U_other") == d {
		t.Error("the viewer is not in the fingerprint")
	}
	// The repository is compared in lower case; the kind is in it (not a rewrite's).
	p := base
	p.Owner, p.Name = "octo", "hello"
	if ArtifactDigest(p, "U_me") != d || len(ArtifactChangesIn(i18n.Ja, base, p)) != 0 {
		t.Error("the owner's case changes the fingerprint")
	}
	if len(d) != 64 || d == EditDigest(EditPayload{Owner: "octo", Name: "hello", Number: 7, PRNodeID: "PR_7"}, "U_me") {
		t.Error("digest")
	}
	// Two fields that are next to each other do not run together.
	a, b := base, base
	a.BeforeSHA, a.BeforeCommit = "x", "yz"
	b.BeforeSHA, b.BeforeCommit = "xy", "z"
	if ArtifactDigest(a, "U_me") == ArtifactDigest(b, "U_me") {
		t.Error("the fields run together")
	}
}

func TestCheckArtifact(t *testing.T) {
	t.Parallel()
	fresh := func(p *ArtifactPayload) { p.HasBefore, p.BeforeNumber, p.BeforeSHA, p.BeforeCommit = false, 0, "", "" }
	for name, tc := range map[string]struct {
		change func(p *ArtifactPayload)
		want   error
	}{
		"replacing":                    {func(*ArtifactPayload) {}, nil},
		"new":                          {fresh, nil},
		"a before bound to no commit":  {func(p *ArtifactPayload) { p.BeforeCommit = "" }, nil},
		"the same body, another head":  {func(p *ArtifactPayload) { p.BeforeSHA = review.ArtifactBodySHA(p.AfterBody) }, nil},
		"a name of other letters":      {func(p *ArtifactPayload) { p.ArtifactName = "テスト 結果.v2" }, nil},
		"the body at the bound":        {func(p *ArtifactPayload) { p.AfterBody = strings.Repeat("a", MaxSentBody) }, nil},
		"no owner":                     {func(p *ArtifactPayload) { p.Owner = "" }, ErrBadArtifact},
		"no repository":                {func(p *ArtifactPayload) { p.Name = "" }, ErrBadArtifact},
		"no number":                    {func(p *ArtifactPayload) { p.Number = 0 }, ErrBadArtifact},
		"no node id":                   {func(p *ArtifactPayload) { p.PRNodeID = "" }, ErrBadArtifact},
		"no viewer":                    {func(p *ArtifactPayload) { p.ViewerDBID = 0 }, ErrBadArtifact},
		"a viewer below zero":          {func(p *ArtifactPayload) { p.ViewerDBID = -1 }, ErrBadArtifact},
		"no artifact name":             {func(p *ArtifactPayload) { p.ArtifactName = "" }, ErrBadArtifact},
		"a name with a slash":          {func(p *ArtifactPayload) { p.ArtifactName = "a/b" }, ErrBadArtifact},
		"a name with an escape":        {func(p *ArtifactPayload) { p.ArtifactName = "a\x1b[31m" }, ErrBadArtifact},
		"a name too long":              {func(p *ArtifactPayload) { p.ArtifactName = strings.Repeat("a", review.MaxArtifactDraftName+1) }, ErrBadArtifact},
		"HTML":                         {func(p *ArtifactPayload) { p.Type = review.ArtifactHTML }, ErrBadArtifact},
		"no type":                      {func(p *ArtifactPayload) { p.Type = "" }, ErrBadArtifact},
		"no before, with a number":     {func(p *ArtifactPayload) { fresh(p); p.BeforeNumber = 2 }, ErrBadArtifact},
		"no before, with a SHA":        {func(p *ArtifactPayload) { fresh(p); p.BeforeSHA = review.ArtifactBodySHA("x") }, ErrBadArtifact},
		"no before, with a commit":     {func(p *ArtifactPayload) { fresh(p); p.BeforeCommit = artOld }, ErrBadArtifact},
		"a before without a number":    {func(p *ArtifactPayload) { p.BeforeNumber = 0 }, ErrBadArtifact},
		"a before without a SHA":       {func(p *ArtifactPayload) { p.BeforeSHA = "" }, ErrBadArtifact},
		"a before's SHA in upper case": {func(p *ArtifactPayload) { p.BeforeSHA = strings.ToUpper(p.BeforeSHA) }, ErrBadArtifact},
		"a before's commit not an oid": {func(p *ArtifactPayload) { p.BeforeCommit = "main" }, ErrBadArtifact},
		"no body":                      {func(p *ArtifactPayload) { p.AfterBody = "" }, ErrBadArtifact},
		"a body of spaces":             {func(p *ArtifactPayload) { p.AfterBody = " \n\t" }, ErrBadArtifact},
		"a body too long":              {func(p *ArtifactPayload) { p.AfterBody = strings.Repeat("a", MaxSentBody+1) }, ErrBadArtifact},
		"a body not of UTF-8":          {func(p *ArtifactPayload) { p.AfterBody = "a\xff" }, ErrBadArtifact},
		"a body with a CR":             {func(p *ArtifactPayload) { p.AfterBody = "a\r\nb" }, ErrBadArtifact},
		"no commit":                    {func(p *ArtifactPayload) { p.CommitOID = "" }, ErrBadArtifact},
		"a commit not an oid":          {func(p *ArtifactPayload) { p.CommitOID = "HEAD" }, ErrBadArtifact},
		"no writer":                    {func(p *ArtifactPayload) { p.ProposedBy = "" }, ErrBadArtifact},
		"a writer too long":            {func(p *ArtifactPayload) { p.ProposedBy = strings.Repeat("a", 201) }, ErrBadArtifact},
		"what is there already": {func(p *ArtifactPayload) {
			p.BeforeSHA, p.BeforeCommit = review.ArtifactBodySHA(p.AfterBody), p.CommitOID
		}, ErrArtifactUnchanged},
	} {
		p := artifactPayload()
		tc.change(&p)
		if err := CheckArtifact(p); !errors.Is(err, tc.want) || (tc.want == nil && err != nil) {
			t.Errorf("%s: %v, want %v", name, err, tc.want)
		}
	}
}

// Only the TUI's user approves: neither the browser nor an agent, whatever the payload.
func TestNewArtifactApproval(t *testing.T) {
	t.Parallel()
	at := time.Date(2031, 5, 5, 12, 0, 0, 0, time.UTC)
	viewer := Viewer{ID: "U_me", Login: "me"}
	a := ArtifactApproval{ChangeID: "chg_1", ApprovalID: "apv_1", ID: "op_1", By: actor.UserTUI, At: at, Viewer: viewer, Artifact: artifactPayload()}
	ops, err := NewArtifactApproval(a)
	if err != nil || len(ops) != 1 {
		t.Fatalf("%v %v", ops, err)
	}
	o := ops[0]
	if o.ApprovalKind != ApprovalArtifact || o.Kind != KindPutArtifact || o.Seq != 1 || o.State != Pending || o.Target != "" ||
		o.Marker != "" || o.Artifact == nil || *o.Artifact != a.Artifact || o.Digest != ArtifactDigest(a.Artifact, "U_me") ||
		o.ApprovedBy != actor.UserTUI || !o.ApprovedAt.Equal(at) || o.Viewer != viewer {
		t.Errorf("%+v", o)
	}
	if ArtifactOf(o) != "test-report" || ArtifactOf(Op{ApprovalKind: ApprovalEdit, Edit: &EditPayload{Name: "test-report"}}) != "" ||
		ArtifactOf(Op{ApprovalKind: ApprovalArtifact}) != "" {
		t.Error("ArtifactOf")
	}
	// What is held is a copy: the caller's payload written afterwards changes nothing.
	a.Artifact.AfterBody = "other"
	if o.Artifact.AfterBody == "other" {
		t.Error("the payload is shared with the caller")
	}
	for _, by := range []actor.Actor{actor.UserWeb, actor.AgentCLI, "agent:mcp:claude-code", "user:chrome", "auto", ""} {
		a := a
		a.By, a.Artifact = by, artifactPayload()
		if ops, err := NewArtifactApproval(a); err == nil || ops != nil {
			t.Errorf("%q approved: %v", by, ops)
		}
	}
	a.By, a.Artifact = actor.UserTUI, artifactPayload()
	a.Artifact.Type = review.ArtifactHTML
	if _, err := NewArtifactApproval(a); !errors.Is(err, ErrBadArtifact) {
		t.Errorf("HTML: %v", err)
	}
}

func TestArtifactBodyEqual(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		a, b string
		want bool
	}{
		{"a\nb", "a\nb", true},
		{"a\r\nb", "a\nb", true},
		{"a\nb\n", "a\nb", true},
		{"a\nb \n\n", "a\nb\r\n", true},
		{"a\nb", "a\n b", false},
		{" a", "a", false},
		{"a\n\nb", "a\nb", false},
		{"a", "A", false},
	} {
		if got := ArtifactBodyEqual(tc.a, tc.b); got != tc.want {
			t.Errorf("%q and %q: %v", tc.a, tc.b, got)
		}
	}
}

// The table of design-write.md 6 章, from its second row on: the first to match decides.
func TestArtifactCheck(t *testing.T) {
	t.Parallel()
	viewer := Viewer{ID: "U_me", Login: "me"}
	at := time.Date(2031, 5, 5, 12, 0, 0, 0, time.UTC)
	p := artifactPayload()
	// GitHub as the screen read it: the before is there, the head is the commit to bind.
	seen := func() ArtifactSeen {
		return ArtifactSeen{Found: true, NodeID: "PR_7", State: "OPEN", AuthorIsViewer: true, ViewerID: "U_me", ViewerDBID: 42,
			HeadOID: artHead, Alike: 1, Has: true, Number: 2, SHA: p.BeforeSHA, Commit: artOld, At: at}
	}
	// The after is there on the commit: an earlier send reached.
	reached := func(s *ArtifactSeen) { s.SHA, s.Commit, s.IsAfter = review.ArtifactBodySHA(p.AfterBody), artHead, true }
	failed := Report{Outcome: NotSent, Message: "offline"}
	const send = Outcome(-1)
	for name, tc := range map[string]struct {
		change func(s *ArtifactSeen)
		want   Outcome
		why    i18n.Text
	}{
		"as approved":                     {func(*ArtifactSeen) {}, send, i18n.Text{}},
		"the read failed":                 {func(s *ArtifactSeen) { *s = ArtifactSeen{Failed: &failed} }, NotSent, i18n.Text{}},
		"no pull request":                 {func(s *ArtifactSeen) { s.Found = false }, Moved, tEditGone},
		"another node id":                 {func(s *ArtifactSeen) { s.NodeID = "PR_8" }, Moved, tEditGone},
		"closed":                          {func(s *ArtifactSeen) { s.State = "CLOSED" }, Moved, tEditClosed},
		"merged":                          {func(s *ArtifactSeen) { s.State = "MERGED" }, Moved, tEditClosed},
		"another author":                  {func(s *ArtifactSeen) { s.AuthorIsViewer = false }, Moved, tArtNotAuthor},
		"another viewer's node id":        {func(s *ArtifactSeen) { s.ViewerID = "U_other" }, Moved, tArtViewerMoved},
		"no viewer's node id":             {func(s *ArtifactSeen) { s.ViewerID = "" }, Moved, tArtViewerMoved},
		"another viewer's database id":    {func(s *ArtifactSeen) { s.ViewerDBID = 43 }, Moved, tArtViewerMoved},
		"no viewer's database id":         {func(s *ArtifactSeen) { s.ViewerDBID = 0 }, Moved, tArtViewerMoved},
		"two names alike":                 {func(s *ArtifactSeen) { s.Alike = 2 }, Moved, tArtAlike},
		"a name alike, written otherwise": {func(s *ArtifactSeen) { s.OtherSpelling = true }, Moved, tArtAlike},
		"a name alike and not this one": {func(s *ArtifactSeen) {
			s.Has, s.Number, s.SHA, s.Commit = false, 0, "", ""
		}, Moved, tArtAlike},
		"reached before":                      {reached, Sent, i18n.Text{}},
		"reached before, then the head moved": {func(s *ArtifactSeen) { reached(s); s.HeadOID = artOld }, Sent, i18n.Text{}},
		"reached before, two alike now":       {func(s *ArtifactSeen) { reached(s); s.Alike = 2 }, Moved, tArtAlike},
		"reached before, the pull request closed": {func(s *ArtifactSeen) {
			reached(s)
			s.State = "CLOSED"
		}, Moved, tEditClosed},
		"the after on another commit": {func(s *ArtifactSeen) { reached(s); s.Commit = artOld }, Moved, tArtMoved},
		"the head moved":              {func(s *ArtifactSeen) { s.HeadOID = strings.Repeat("c", 40) }, Moved, tArtHeadMoved},
		"no head read":                {func(s *ArtifactSeen) { s.HeadOID = "" }, Moved, tArtHeadMoved},
		"the before is gone":          {func(s *ArtifactSeen) { s.Alike, s.Has, s.Number, s.SHA, s.Commit = 0, false, 0, "", "" }, Moved, tArtMoved},
		"the before's number changed": {func(s *ArtifactSeen) { s.Number = 3 }, Moved, tArtMoved},
		"the before's body changed":   {func(s *ArtifactSeen) { s.SHA = review.ArtifactBodySHA("other") }, Moved, tArtMoved},
		"the before's commit changed": {func(s *ArtifactSeen) { s.Commit = artHead }, Moved, tArtMoved},
	} {
		s := seen()
		tc.change(&s)
		r, decided := ArtifactCheck(p, viewer, s)
		switch {
		case tc.want == send:
			if decided {
				t.Errorf("%s: decided %+v, want it sent", name, r)
			}
		case !decided || r.Outcome != tc.want:
			t.Errorf("%s: %+v (decided %v), want outcome %d", name, r, decided, tc.want)
		case tc.want == Moved && r.Message != tc.why.In(i18n.Ja):
			t.Errorf("%s: %q, want %q", name, r.Message, tc.why.In(i18n.Ja))
		case tc.want == Sent && (r.Result.Number != 2 || !r.Result.At.Equal(at)):
			t.Errorf("%s: the result is %+v", name, r.Result)
		case tc.want == NotSent && r != failed:
			t.Errorf("%s: %+v", name, r)
		}
	}

	// A new artifact: nothing of the name is there, and none is to be.
	fresh := p
	fresh.HasBefore, fresh.BeforeNumber, fresh.BeforeSHA, fresh.BeforeCommit = false, 0, "", ""
	none := seen()
	none.Alike, none.Has, none.Number, none.SHA, none.Commit = 0, false, 0, "", ""
	if r, decided := ArtifactCheck(fresh, viewer, none); decided {
		t.Errorf("a new one: decided %+v", r)
	}
	// One was made of that name since: neither the before (none) nor the after.
	if r, decided := ArtifactCheck(fresh, viewer, seen()); !decided || r.Outcome != Moved || r.Message != tArtMoved.In(i18n.Ja) {
		t.Errorf("a new one, one made since: %+v %v", r, decided)
	}
	made := seen()
	reached(&made)
	if r, decided := ArtifactCheck(fresh, viewer, made); !decided || r.Outcome != Sent {
		t.Errorf("a new one that reached: %+v %v", r, decided)
	}
	// The operation's viewer is the one compared, not the one read.
	if r, decided := ArtifactCheck(p, Viewer{ID: "U_other"}, seen()); !decided || r.Outcome != Moved {
		t.Errorf("another account's operation: %+v %v", r, decided)
	}
}
