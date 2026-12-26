package archtest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// The approval gate (ADR 0100, design.md 9 章): the entry points reach GitHub and git only
// through the use cases; only the sender (internal/ghsync) calls GitHub's writing
// functions and gitrepo's push; only the TUI approves.

// The entry points import none of store, gitrepo, github and ghsync.
func TestEntryPointsDoNotReachGitHub(t *testing.T) {
	for _, p := range []string{"internal/store", "internal/gitrepo", "internal/github", "internal/ghsync", "internal/approvalkey"} {
		if l, _ := layerOf(p); l != layerAdapter || entryAdapters[p] {
			t.Errorf("%s: layer %q, entryAdapters %v: the entry points must not import it", p, l, entryAdapters[p])
		}
	}
}

// selectorRule forbids, in the production files that import pkg, the selectors named in
// names, outside the packages in allowed.
type selectorRule struct {
	pkg     string // module-relative import path ("" for any file)
	names   []string
	allowed []string
	why     string
}

var selectorRules = []selectorRule{
	{pkg: "internal/github", names: []string{"CreatePullRequest", "Query"}, allowed: []string{"internal/github", "internal/ghsync"},
		why: "only the sender (internal/ghsync) writes to GitHub"},
	{pkg: "internal/gitrepo", names: []string{"Push", "SetUpstream"}, allowed: []string{"internal/gitrepo", "internal/ghsync"},
		why: "only the sender (internal/ghsync) pushes"},
	{pkg: "", names: []string{"Approve"}, allowed: []string{"internal/tui", "internal/app", "internal/domain/outbox"},
		why: "only the TUI approves (the user)"},
	// openspec/changes/archive/2026-12-04-review-response design.md 5.4, 6 章.
	{pkg: "internal/github", names: []string{"AddThreadReply", "AddPRComment", "ResolveThread", "RequestReviews", "MergePullRequest", "DeleteBranch", "AskMerge", "MakeStack", "AddToStack"},
		allowed: []string{"internal/github", "internal/ghsync"}, why: "only the sender (internal/ghsync) writes to GitHub"},
	{pkg: "", names: []string{"ApproveRespond"}, allowed: []string{"internal/tui", "internal/app"},
		why: "only the TUI approves sending the replies (the user)"},
	// openspec/changes/archive/2026-12-07-web-approval design.md 7 章: the browser's server makes the same
	// confirmation screens (it approves them only through ApproveVerified).
	{pkg: "", names: []string{"PrepareRespond", "PrepareMerge", "PrepareReview", "ReadForSend"},
		allowed: []string{"internal/tui", "internal/webui", "internal/app"},
		why:     "only the user's entry points (the TUI, the browser's server) make the confirmation screens"},
	// openspec/changes/archive/2026-12-04-review-response design.md 5.5, 6.6.
	{pkg: "", names: []string{"ApproveMerge"}, allowed: []string{"internal/tui", "internal/app"},
		why: "only the TUI approves a merge (the user)"},
	// openspec/changes/archive/2026-12-15-pr-edit design.md 4〜6 章: only the sender rewrites a pull request's
	// title and body, only the user's entry points open its screen, and only the TUI
	// approves it here (the browser through ApproveVerified).
	{pkg: "internal/github", names: []string{"UpdatePullRequest", "PullRequestText"},
		allowed: []string{"internal/github", "internal/ghsync"}, why: "only the sender (internal/ghsync) writes to GitHub"},
	{pkg: "", names: []string{"UpdatePullRequest"}, allowed: []string{"internal/github", "internal/ghsync", "internal/app"},
		why: "only the sending parts rewrite a pull request's title and body"},
	{pkg: "", names: []string{"PrepareEdit"}, allowed: []string{"internal/tui", "internal/webui", "internal/app"},
		why: "only the user's entry points (the TUI, the browser's server) make the confirmation screens"},
	{pkg: "", names: []string{"ApproveEdit"}, allowed: []string{"internal/tui", "internal/app"},
		why: "only the TUI approves a rewrite (the user)"},
	// openspec/changes/archive/2026-12-25-pr-artifacts design-write.md 4〜6 章: only the sender puts an artifact,
	// and only the TUI opens its screen, approves it, sends it again and throws it away.
	{pkg: "internal/github", names: []string{"PutArtifact", "ArtifactPull"},
		allowed: []string{"internal/github", "internal/ghsync"}, why: "only the sender (internal/ghsync) writes to GitHub"},
	{pkg: "", names: []string{"PutArtifact"}, allowed: []string{"internal/github", "internal/ghsync", "internal/app"},
		why: "only the sending parts put an artifact"},
	{pkg: "", names: []string{"PrepareArtifact", "ApproveArtifact", "RetryArtifact", "DiscardArtifact"},
		allowed: []string{"internal/tui", "internal/app"}, why: "only the TUI puts an artifact (the user)"},
	// openspec/changes/archive/2026-12-06-review-others design.md 0 章の 2, design-review.md 2・3 章.
	{pkg: "internal/github", names: []string{"SubmitReview", "AddReviewThread", "AddPendingReview"},
		allowed: []string{"internal/github", "internal/ghsync"}, why: "only the sender (internal/ghsync) writes to GitHub"},
	{pkg: "", names: []string{"ApproveReview"}, allowed: []string{"internal/tui", "internal/app"},
		why: "only the TUI approves sending a review, and only the user picks its kind"},
	{pkg: "", names: []string{"WithResponding"}, allowed: []string{"internal/wire", "internal/app"},
		why: "the sender of replies is built for the TUI only"},
	// openspec/changes/archive/2026-12-04-review-response design.md 9 章.
	{pkg: "", names: []string{"LinkPR", "StartFromPR", "FindLink", "StartCandidates", "StartMine", "AutoLinkedPR", "UnlinkPR"}, allowed: []string{"internal/tui", "internal/app"},
		why: "only the TUI links a pull request (the user signs the link)"},
	{pkg: "", names: []string{"SyncPR"}, allowed: []string{"internal/tui", "internal/mcpserver", "internal/app"},
		why: "only the TUI and the MCP server's sync_reviews sync (the CLI runs in the sandbox, with no token)"},
	{pkg: "", names: []string{"PickSeen", "DeleteReply", "SetResolveOnSend", "SetHold"}, allowed: []string{"internal/tui", "internal/app", "internal/domain/review"},
		why: "only the user chooses what is sent, resolved or held back (design.md 4.4, 9 章)"},
	// openspec/changes/archive/2026-12-07-web-approval design.md 4.3・7 章: the browser approves only through
	// the passkey's check, and only the Web server makes that check's proof.
	{pkg: "", names: []string{"ApproveVerified", "NewWebProof"}, allowed: []string{"internal/webui", "internal/app"},
		why: "only the Web server approves with the passkey's check (user:web)"},
	// openspec/changes/archive/2026-12-19-approval-groups design-approve.md 2 章: a group is approved by the
	// TUI's user, or by the browser's with the passkey's check.
	{pkg: "", names: []string{"ApproveGroup"}, allowed: []string{"internal/tui", "internal/app"},
		why: "only the TUI approves a group of approvals (the user)"},
	// openspec/changes/send-all design-approve.md 2 章: everything at once is the TUI's only.
	{pkg: "", names: []string{"ApproveAll", "PrepareTogether"}, allowed: []string{"internal/tui", "internal/app"},
		why: "only the TUI approves everything at once (the user)"},
	{pkg: "", names: []string{"WithSeenVerifier"}, allowed: []string{"internal/wire", "internal/app"},
		why: "only the wiring gives the approvals what checks the records of what was seen"},
	{pkg: "", names: []string{"ApproveVerifiedGroup"}, allowed: []string{"internal/webui", "internal/app"},
		why: "only the Web server approves a group with the passkey's check (user:web)"},
	// openspec/changes/archive/2026-12-15-web-anywhere design.md 8 章: the cross-repo `yugao web` (its lock, the
	// registration's repositories opened) is built by cmd/yugao's web command only.
	{pkg: "internal/wire", names: []string{"OpenCrossWeb"}, allowed: []string{"cmd/yugao", "internal/wire"},
		why: "only `yugao web` builds the cross-repo web"},
	// design.md 3.1: the passkeys' file is built by the wiring only; the TUI's key screen
	// gets it as a port (and saves a key only on the user's y), the MCP server not at all.
	{pkg: "internal/approvalkey", names: []string{"NewWebCredentials"}, allowed: []string{"internal/wire", "internal/approvalkey"},
		why: "the passkeys' file is built by the wiring for the TUI and yugao web only"},
	// #326: every exported Approve* and Prepare* of internal/app is in this table
	// (TestEveryApprovalIsInTheTable). Prepare alone is a name database/sql has too, so it is
	// looked for in the files that import internal/app.
	{pkg: "internal/app", names: []string{"Prepare"}, allowed: []string{"internal/tui", "internal/webui", "internal/app"},
		why: "only the user's entry points (the TUI, the browser's server) make the confirmation screens"},
	{pkg: "", names: []string{"PrepareLink"}, allowed: []string{"internal/tui", "internal/webui", "internal/app"},
		why: "only the user's entry points (the TUI, the browser's server) make the confirmation screens"},
	{pkg: "", names: []string{"PrepareFastForward", "PrepareRetry"}, allowed: []string{"internal/tui", "internal/app"},
		why: "only the TUI moves the branch forward and cleans up again (the user)"},
	{pkg: "", names: []string{"ApproveLink"}, allowed: []string{"internal/tui", "internal/app"},
		why: "only the TUI approves linking a pull request (the browser through ApproveVerified)"},
	{pkg: "", names: []string{"PrepareAlignBase"}, allowed: []string{"internal/tui", "internal/app"},
		why: "only the user's entry points make the screen to align a base (the browser's through WebScreens)"},
	{pkg: "", names: []string{"ApproveAlignBase"}, allowed: []string{"internal/tui", "internal/app"},
		why: "only the TUI approves aligning a base: the link is signed again (the browser through ApproveVerified)"},
	// openspec/changes/send-all design-follow.md 1 章: the base aligned with no one asked, the
	// link signed again (the TUI's user alone).
	{pkg: "", names: []string{"AutoFollow"}, allowed: []string{"internal/tui", "internal/app"},
		why: "only the TUI aligns a base by itself: the link is signed again"},
	{pkg: "", names: []string{"FollowHeads"}, allowed: []string{"internal/tui", "internal/app"},
		why: "only the TUI moves a local branch by itself, for a change its user opened"},
	{pkg: "", names: []string{"FollowPRHead"}, allowed: []string{"internal/app", "internal/gitrepo"},
		why: "the branch is moved by itself only through FollowHeads, which checks what is under way"},
	{pkg: "", names: []string{"ApproveLinkProposal"}, allowed: []string{"internal/app", "internal/store"},
		why: "only the approval of a link records it in the store"},
	{pkg: "", names: []string{"WithSigner", "WithLinkSigner", "SignLink"}, allowed: []string{"internal/wire", "internal/app", "internal/approvalkey"},
		why: "the key that signs is built for the TUI only"},
	// openspec/changes/send-all design-approve.md 1 章: what was seen is recorded for the
	// TUI's user only, and the wiring alone gives the key that signs it.
	{pkg: "", names: []string{"WithSendSeen", "SignSeen"}, allowed: []string{"internal/wire", "internal/app", "internal/approvalkey"},
		why: "the key that signs what was seen is built for the TUI only"},
	{pkg: "", names: []string{"MarkSendSeen"}, allowed: []string{"internal/tui", "internal/app"},
		why: "only the TUI records what the user saw"},
	{pkg: "", names: []string{"PutSendSeen"}, allowed: []string{"internal/app", "internal/store"},
		why: "only the use cases write what was seen, signed"},
	// openspec/changes/diff-reading design-seen.md 5 章 (who reads them: TestFileSeenIsReadForTheDiffOnly).
	{pkg: "", names: []string{"MarkFileSeen"}, allowed: []string{"internal/tui", "internal/app"},
		why: "only the TUI marks a file seen (the user)"},
	// #338: the port that sends, and the operations it takes, are named by the sender's side
	// only (where in internal/app: TestOnlyTheSenderHoldsWhatSends).
	{pkg: "internal/app", names: []string{"RemoteSender", "RespondRemote", "ReviewRemote", "MergeRemote", "EditRemote", "ArtifactRemote"},
		allowed: []string{"internal/wire", "internal/app"}, why: "only the wiring gives the sender its port"},
	{pkg: "internal/domain/outbox", names: []string{"Verified"}, allowed: []string{"internal/app", "internal/ghsync", "internal/domain/outbox"},
		why: "only the sender's side takes a verified operation"},
}

// The MCP server is built without the key that signs approvals and links, and without the
// sender (design.md 2.1, 9 章): cmd/yugao's mcp command uses wire.OpenMCP.
func TestMCPGetsNoSigningKey(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "..", "cmd", "yugao", "mcp.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(src), "wire.OpenMCP(") || strings.Contains(string(src), "wire.Open(") ||
		strings.Contains(string(src), "Publish") {
		t.Error("cmd/yugao/mcp.go must build the server with wire.OpenMCP and give it no Publish")
	}
}

// `yugao web` is built by wire.OpenWeb (openspec/changes/archive/2026-12-07-web-approval design.md 1 章):
// web.lock, the approval key's checks and the passkeys' file, before anything listens.
func TestWebIsBuiltByOpenWeb(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "..", "cmd", "yugao", "web.go"))
	if err != nil {
		t.Fatal(err)
	}
	s := string(src)
	if !strings.Contains(s, "wire.OpenWeb(") || strings.Contains(s, "wire.Open(") || strings.Contains(s, "wire.OpenMCP(") {
		t.Error("cmd/yugao/web.go must build the server with wire.OpenWeb")
	}
	if i, j := strings.Index(s, "wire.OpenWeb("), strings.Index(s, "webui.Start("); i < 0 || j < 0 || j < i {
		t.Error("cmd/yugao/web.go must start the server after wire.OpenWeb")
	}
}

func TestOnlyTheSenderWritesAndOnlyTheTUIApproves(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	bad, err := selectorViolations(root, selectorRules)
	if err != nil {
		t.Fatal(err)
	}
	report(t, bad, "calls past the approval gate")
}

// TestEveryApprovalIsInTheTable checks that selectorRules names every exported method of
// internal/app (of a type or of an interface) that starts with Approve or Prepare, and lets
// no entry point but the user's call it: a new approval is not left out of the table (#326).
func TestEveryApprovalIsInTheTable(t *testing.T) {
	names, err := approvalNames(filepath.Join("..", "app"))
	if err != nil {
		t.Fatal(err)
	}
	if len(names) < 15 {
		t.Errorf("found only %v: the check looks at too little", names)
	}
	report(t, approvalsNotInTable(names, selectorRules), "approvals and confirmation screens the table selectorRules does not keep")
}

// approvalNames are the exported methods starting with Approve or Prepare in the production
// files of dir, whatever system they are built for.
func approvalNames(dir string) ([]string, error) {
	paths, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		return nil, err
	}
	found := map[string]bool{}
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
		if err != nil {
			return nil, err
		}
		for _, name := range approvalMethods(f) {
			found[name] = true
		}
	}
	return slices.Sorted(maps.Keys(found)), nil
}

// approvalMethods are the methods starting with Approve or Prepare that f declares.
func approvalMethods(f *ast.File) []string {
	var out []string
	add := func(id *ast.Ident) {
		if strings.HasPrefix(id.Name, "Approve") || strings.HasPrefix(id.Name, "Prepare") {
			out = append(out, id.Name)
		}
	}
	ast.Inspect(f, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.FuncDecl:
			if x.Recv != nil {
				add(x.Name)
			}
		case *ast.InterfaceType:
			for _, m := range x.Methods.List {
				if _, ok := m.Type.(*ast.FuncType); ok {
					for _, id := range m.Names {
						add(id)
					}
				}
			}
		}
		return true
	})
	return out
}

// approvalsNotInTable are the names no rule of rules has, or one lets an entry point other
// than the user's (the TUI, the browser's server) call.
func approvalsNotInTable(names []string, rules []selectorRule) []string {
	user := []string{"internal/tui", "internal/webui", "internal/app", "internal/store", "internal/domain/outbox"}
	var bad []string
	for _, name := range names {
		kept := false
		for _, r := range rules {
			if !slices.Contains(r.names, name) || r.pkg != "" && r.pkg != "internal/app" {
				continue
			}
			kept = true
			for _, a := range r.allowed {
				if !slices.Contains(user, a) {
					bad = append(bad, name+": the table lets "+a+" call it")
				}
			}
		}
		if !kept {
			bad = append(bad, name+": not in the table (add who may call it)")
		}
	}
	return bad
}

// The check finds what it should, on a made-up file.
func TestApprovalsNotInTableFinds(t *testing.T) {
	f, err := parser.ParseFile(token.NewFileSet(), "x.go", `package app
type P struct{}
type port interface {
	PreparePort()
	other
}
func (p *P) ApproveNew()  {}
func (p P) ApproveKept()  {}
func (p P) ApproveLoose() {}
func (p P) approveOwn()   {}
func (p P) Close()        {}
func ApproveInputOf()     {}
`, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	names := approvalMethods(f)
	if want := []string{"PreparePort", "ApproveNew", "ApproveKept", "ApproveLoose"}; !slices.Equal(names, want) {
		t.Errorf("methods %q, want %q", names, want)
	}
	got := approvalsNotInTable(names, []selectorRule{
		{names: []string{"ApproveKept"}, allowed: []string{"internal/tui", "internal/app"}},
		{names: []string{"ApproveLoose"}, allowed: []string{"internal/tui", "internal/cli"}},
		{pkg: "internal/github", names: []string{"ApproveNew"}, allowed: []string{"internal/ghsync"}},
	})
	want := []string{"PreparePort: not in the table (add who may call it)", "ApproveNew: not in the table (add who may call it)",
		"ApproveLoose: the table lets internal/cli call it"}
	if !slices.Equal(got, want) {
		t.Errorf("found %q, want %q", got, want)
	}
}

func selectorViolations(root string, rules []selectorRule) ([]string, error) {
	var bad []string
	fset := token.NewFileSet()
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			name := d.Name()
			if path != root && (strings.HasPrefix(name, ".") || name == "node_modules" || name == "testdata") ||
				rel == "internal/testsupport" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		f, err := parser.ParseFile(fset, path, src, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		bad = append(bad, fileViolations(fset, f, filepath.ToSlash(filepath.Dir(rel)), rel, rules)...)
		return nil
	})
	sort.Strings(bad)
	return bad, err
}

func fileViolations(fset *token.FileSet, f *ast.File, dir, rel string, rules []selectorRule) []string {
	imports := map[string]bool{}
	names := map[string]string{} // the name a file uses for each import → its path
	for _, imp := range f.Imports {
		p, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			continue
		}
		r, ok := moduleRel(p)
		if !ok {
			r = p
		}
		imports[r] = true
		name := p[strings.LastIndex(p, "/")+1:]
		if imp.Name != nil {
			name = imp.Name.Name
		}
		names[name] = r
	}
	var bad []string
	for _, r := range rules {
		if (r.pkg != "" && !imports[r.pkg]) || inAny(dir, r.allowed) {
			continue
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if s, ok := n.(*ast.SelectorExpr); ok {
				// A name of another imported package (app.Query) is not the method.
				if x, ok := s.X.(*ast.Ident); ok {
					if p, isImport := names[x.Name]; isImport && p != r.pkg {
						return true
					}
				}
				for _, name := range r.names {
					if s.Sel.Name == name {
						bad = append(bad, rel+":"+strconv.Itoa(fset.Position(s.Pos()).Line)+": "+name+": "+r.why)
					}
				}
			}
			return true
		})
	}
	return bad
}

func inAny(dir string, pkgs []string) bool {
	for _, p := range pkgs {
		if dir == p || strings.HasPrefix(dir, p+"/") {
			return true
		}
	}
	return false
}

// The check finds what it should, on made-up files.
func TestSelectorRulesCatchViolations(t *testing.T) {
	for _, tc := range []struct {
		name, dir, src string
		want           int
	}{
		{"cli approves", "internal/cli", `package cli
func f(p interface{ Approve() }) { p.Approve() }`, 1},
		{"tui approves", "internal/tui", `package tui
func f(p interface{ Approve() }) { p.Approve() }`, 0},
		{"wire pushes", "internal/wire", `package wire
import "github.com/amasok/yugao/internal/gitrepo"
func f(r *gitrepo.Repo) { r.Push(nil, "", "", ""); gitrepo.Push(nil, nil, "", "", "", "") }`, 2},
		{"wire creates", "internal/wire", `package wire
import gh "github.com/amasok/yugao/internal/github"
func f(c *gh.Client) { c.CreatePullRequest(nil, gh.NewPullRequest{}) }`, 1},
		{"ghsync pushes and creates", "internal/ghsync", `package ghsync
import ("github.com/amasok/yugao/internal/gitrepo"; "github.com/amasok/yugao/internal/github")
func f(r *gitrepo.Repo, c *github.Client) { r.Push(nil, "", "", ""); c.CreatePullRequest(nil, github.NewPullRequest{}) }`, 0},
		{"push without gitrepo", "internal/tui", `package tui
func f(s interface{ Push() }) { s.Push() }`, 0},
		// openspec/changes/archive/2026-12-07-web-approval design.md 7 章.
		{"tui approves verified", "internal/tui", `package tui
func f(p interface{ ApproveVerified(); NewWebProof() }) { p.NewWebProof(); p.ApproveVerified() }`, 2},
		{"wire approves verified", "internal/wire", `package wire
func f(p interface{ ApproveVerified(); NewWebProof() }) { p.NewWebProof(); p.ApproveVerified() }`, 2},
		{"webui approves verified", "internal/webui", `package webui
func f(p interface{ ApproveVerified(); NewWebProof() }) { p.NewWebProof(); p.ApproveVerified() }`, 0},
		{"webui prepares", "internal/webui", `package webui
func f(p interface{ Prepare(); PrepareRespond(); PrepareMerge(); PrepareReview(); ReadForSend() }) {
	p.Prepare(); p.PrepareRespond(); p.PrepareMerge(); p.PrepareReview(); p.ReadForSend() }`, 0},
		{"cli prepares", "internal/cli", `package cli
func f(p interface{ Prepare(); PrepareRespond(); PrepareMerge(); PrepareReview(); ReadForSend() }) {
	p.Prepare(); p.PrepareRespond(); p.PrepareMerge(); p.PrepareReview(); p.ReadForSend() }`, 4},
		{"webui signs", "internal/webui", `package webui
func f(p interface{ WithSigner(); WithResponding() }) { p.WithSigner(); p.WithResponding() }`, 2},
		{"webui approves as the tui", "internal/webui", `package webui
func f(p interface{ Approve(); ApproveRespond(); ApproveMerge(); ApproveReview() }) {
	p.Approve(); p.ApproveRespond(); p.ApproveMerge(); p.ApproveReview() }`, 4},
	} {
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, "x.go", tc.src, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		if got := len(fileViolations(fset, f, tc.dir, tc.dir+"/x.go", selectorRules)); got != tc.want {
			t.Errorf("%s: %d violations, want %d", tc.name, got, tc.want)
		}
	}
}
