package archtest

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The agents' entry points (the CLI and the MCP server) hold only the agents' side of the
// use cases (#143, app/agent.go): no approval, no confirmation screen (Prepare*), no send
// and no operation only the user may make (ReadForSend, LinkPR, Close, …) can be reached
// from them. It is checked by type, not by the methods' names: an app type whose methods
// take a context.Context is a use case, and the entry points may name only those of
// agentFace, whose methods are pinned here.

// agentEntryPoints are the agents' entry points (module-relative).
var agentEntryPoints = []string{"internal/cli", "internal/mcpserver"}

const appPkgPath = modulePath + "/internal/app"

// agentFace are the app use cases the agents' entry points may hold, with all their
// exported methods. A method added to one of them (an approval put on AgentReview, say)
// fails TestAgentFaceIsPinned until it is written here, where the review sees it.
var agentFace = map[string][]string{
	"AgentReview": {"AddComment", "DiscardEdit", "DiscardReviewProposal", "DraftReply", "DraftReplyAt", "DraftReplyFor",
		"DraftRewrite", "Finish", "GroupApprovals", "MarkAddressed", "ProposeReview", "ProposeReviewers", "Reply", "RequestReview", "Say", "SetRefs",
		"StartReview", "Take", "UpdateDescription", "WithdrawDraft"},
	"AgentQuery": {"AskPoint", "AskText", "Changes", "Describe", "Detail", "DiffRange", "Drafts", "FindOpenspec",
		"OpenspecFile", "RequestTaken", "Requests", "Summary", "Thread", "ThreadMessages", "Threads", "Wait", "WaitRequests",
		"WaitThreadMessages"},
	"AgentSync": {"StartTheirs", "SyncPR"},
	// The readers of get_status / `yugao status` and get_approval / `yugao approval show`.
	"Status": {"Read", "ReadReviews", "ReadWith", "ReadWithReviews", "WithAutoRequest", "WithPlanned", "WithReviews", "WithWatchers"},
	// WithApproveProposal gives the reader the user's setting [review] approve_proposal to
	// read (#303): it changes what is shown, never the setting
	// (TestAgentEntryPointsNeverNameApproveProposal).
	"ApprovalShow": {"Show", "ShowAt", "WithApproveProposal", "WithRegisteredRepo"},
	// The reader of `yugao approval list` (and list_approvals): it only reads.
	"ApprovalList": {"List", "ListAt"},
	// The reader of `yugao events` (and list_events, #197): it only reads the stores.
	"Events": {"Follow", "Read", "Wait"},
	// A follow of `yugao events --follow`: it only reads.
	"EventFollow": {"Cursor", "Next", "Stop"},
	// The watch of GitHub's news of `yugao events --follow --reviews`: it only reads (and
	// writes the gap's file of status --reviews).
	"ReviewsWatch": {"Run"},
	// The GitHub news of list_events {reviews: true} (#215): it reads with the reader it is
	// given and keeps its lists in memory only.
	"ReviewsFeed": {"Read"},
}

func TestAgentEntryPointsHoldOnlyTheAgentFace(t *testing.T) {
	l := loadAgentEntryPoints(t)
	var bad []string
	for _, p := range l.pkgs {
		bad = append(bad, agentFaceProblems(l.fset, p.files, p.info, l.app)...)
	}
	report(t, bad, "the agents' entry points reach past the agents' side of the use cases (app/agent.go)")
}

// mcpFace are the fields of mcpserver.Face (openspec/changes/archive/2026-12-15-mcp-repos tasks.md a.9), what
// the MCP server holds of another repository: the agents' side and its readers only. A
// field added to it fails until it is written here.
var mcpFace = map[string]string{
	"Agent":        appPkgPath + ".Agent",
	"Status":       "*" + appPkgPath + ".Status",
	"Approval":     "*" + appPkgPath + ".ApprovalShow",
	"ApprovalList": "*" + appPkgPath + ".ApprovalList",
}

func TestMCPServerFaceIsPinned(t *testing.T) {
	l := loadAgentEntryPoints(t)
	var face *types.Struct
	for _, p := range l.pkgs {
		for id, obj := range p.info.Defs {
			tn, ok := obj.(*types.TypeName)
			if !ok || id.Name != "Face" || tn.Pkg() == nil || tn.Pkg().Path() != modulePath+"/internal/mcpserver" {
				continue
			}
			face, _ = tn.Type().Underlying().(*types.Struct)
		}
	}
	if face == nil {
		t.Fatal("mcpserver.Face: not a struct")
	}
	got := map[string]string{}
	for f := range face.Fields() {
		got[f.Name()] = f.Type().String()
	}
	if len(got) != len(mcpFace) {
		t.Errorf("mcpserver.Face's fields = %v, want %v", got, mcpFace)
	}
	for name, want := range mcpFace {
		if got[name] != want {
			t.Errorf("mcpserver.Face.%s = %q, want %q", name, got[name], want)
		}
	}
}

func TestAgentFaceIsPinned(t *testing.T) {
	l := loadAgentEntryPoints(t)
	for name, want := range agentFace {
		tn, ok := l.app.Scope().Lookup(name).(*types.TypeName)
		if !ok {
			t.Errorf("app.%s: not a type", name)
			continue
		}
		n, ok := types.Unalias(tn.Type()).(*types.Named)
		if !ok {
			t.Errorf("app.%s: not a named type", name)
			continue
		}
		var got []string
		for _, f := range methodsOf(n) {
			if f.Exported() {
				got = append(got, f.Name())
			}
		}
		slices.Sort(got)
		if w := slices.Sorted(slices.Values(want)); !slices.Equal(got, w) {
			t.Errorf("app.%s's methods = %v, want %v (an agent may call every one of them: check it is not an approval, a send or the user's)",
				name, got, w)
		}
	}
}

// TestAgentFaceProblemsFinds checks the check: code that reaches an approval, a send or
// the user's operations from an entry point is found, whatever the methods are named;
// the agents' side is not.
func TestAgentFaceProblemsFinds(t *testing.T) {
	l := loadAgentEntryPoints(t)
	const head = `package cli

import (
	"context"
	"reflect"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
)

var (
	_ context.Context
	_ reflect.Value
	_ actor.Actor
	_ app.Agent
)
`
	for _, c := range []struct {
		name, src string
		found     bool
	}{
		{"the agent face", `func f(ctx context.Context, a app.Agent, s *app.Status, ap *app.ApprovalShow) {
	var by actor.Actor
	a.Review.StartReview(ctx, by, app.StartInput{})
	a.Review.MarkAddressed(ctx, by, "t", nil, "")
	a.Query.Summary(ctx, by, "c")
	a.Sync.SyncPR(ctx, by, "c", app.SyncOptions{})
	s.Read(ctx)
	ap.Show(ctx, "c")
}`, false},
		{"input and error types", `func f(err error) { var ie *app.InputError; _ = ie; _ = app.CommentInput{} }`, false},
		{"a field of the whole review", `type S struct{ R *app.Review }`, true},
		{"the publishing use case", `func f(p *app.Publish) {}`, true},
		{"the whole sync", `func f(s *app.Sync) {}`, true},
		{"a user-only method of the whole review (no approval in its name)", `func f(ctx context.Context, r *app.Review) {
	var by actor.Actor
	r.Close(ctx, by, "c")
}`, true},
		{"a type assertion back to the whole review", `func f(r app.AgentReview) { _, _ = r.(*app.Review) }`, true},
		{"a type switch on the agent's sync", `func f(s app.AgentSync) {
	switch s.(type) {
	case nil:
	}
}`, true},
		{"a wider interface asserted through any", `func f(ctx context.Context, s app.AgentSync) {
	var by actor.Actor
	var x any = s
	if w, ok := x.(interface {
		ReadForSend(context.Context, actor.Actor, string) error
	}); ok {
		w.ReadForSend(ctx, by, "c")
	}
}`, true},
		{"an approval through a local interface", `type approver interface {
	ApproveMerge(ctx context.Context, by actor.Actor, id string) error
}

func f(ctx context.Context, a approver) { var by actor.Actor; a.ApproveMerge(ctx, by, "c") }`, true},
		{"a link through a local interface", `type linker interface{ LinkPR(context.Context) error }

func f(ctx context.Context, x linker) { x.LinkPR(ctx) }`, true},
		{"a user-only method through an interface embedded in a struct", `type wide interface {
	Close(context.Context, actor.Actor, string) error
}

type holder struct{ wide }

func f(ctx context.Context, r app.AgentReview) {
	var by actor.Actor
	var x any = r
	w, _ := x.(wide)
	holder{w}.Close(ctx, by, "c")
}`, true},
		{"the reading for a send through an embedded interface", `type reader interface {
	ReadForSend(context.Context, actor.Actor, string) error
}

type holder struct{ reader }

func f(ctx context.Context, h holder) { var by actor.Actor; h.ReadForSend(ctx, by, "c") }`, true},
		{"a method found by reflection", `func f(r app.AgentReview) { reflect.ValueOf(r).MethodByName("Close") }`, true},
		{"a constructor of a use case", `func f() { _ = app.NewPublish }`, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			f, err := parser.ParseFile(l.fset, "x.go", head+c.src, parser.SkipObjectResolution)
			if err != nil {
				t.Fatal(err)
			}
			info := newInfo()
			if _, err := (&types.Config{Importer: l.imp}).Check("example.com/cli", l.fset, []*ast.File{f}, info); err != nil {
				t.Fatal(err)
			}
			got := agentFaceProblems(l.fset, []*ast.File{f}, info, l.app)
			t.Logf("found %v", got)
			if (len(got) > 0) != c.found {
				t.Errorf("found %v, want found = %v", got, c.found)
			}
		})
	}
}

// agentFaceProblems are where files (type checked into info) reach past the agents' side
// of app's use cases:
//   - a type that is or holds an app use case not in agentFace (a field, a parameter, a
//     constructor, a conversion or an assertion to it);
//   - a type assertion or a type switch on a value of an app type (the way back from the
//     agent's side to the whole use case);
//   - a call, through any interface, of a method that takes a context and has the name of
//     a method of a use case not in agentFace (a wider interface asserted through any);
//   - a method of reflect that finds methods (Method, MethodByName, NumMethod).
func agentFaceProblems(fset *token.FileSet, files []*ast.File, info *types.Info, app *types.Package) []string {
	forbidden := forbiddenMethods(app)
	var bad []string
	at := func(p token.Pos, what string) {
		pos := fset.Position(p)
		bad = append(bad, fmt.Sprintf("%s:%d: %s", filepath.Base(pos.Filename), pos.Line, what))
	}
	seen := map[string]bool{}
	flagType := func(p token.Pos, t types.Type) {
		eachNamed(t, map[types.Type]bool{}, func(n *types.Named) {
			if inApp(n) && isUseCase(n) && agentFace[n.Obj().Name()] == nil {
				what := "uses app." + n.Obj().Name()
				pos := fset.Position(p)
				k := fmt.Sprintf("%s:%d:%s", pos.Filename, pos.Line, what)
				if !seen[k] {
					seen[k] = true
					at(p, what)
				}
			}
		})
	}
	for e, tv := range info.Types {
		flagType(e.Pos(), tv.Type)
	}
	for id, obj := range info.Defs {
		if obj != nil {
			flagType(id.Pos(), obj.Type())
		}
	}
	for id, obj := range info.Uses {
		flagType(id.Pos(), obj.Type())
		if obj.Pkg() != nil && obj.Pkg().Path() == "reflect" && strings.Contains(obj.Name(), "Method") {
			at(id.Pos(), "reflect."+obj.Name())
		}
	}
	for sel, s := range info.Selections {
		f, ok := s.Obj().(*types.Func)
		if !ok || s.Kind() == types.FieldVal {
			continue
		}
		// The method's own receiver, not the selected value's: an interface's method stays
		// the interface's when it is promoted through a struct that embeds it.
		if forbidden[f.Name()] && takesContext(f) && interfaceMethod(f) {
			at(sel.Sel.Pos(), "calls "+f.Name()+" through an interface")
		}
	}
	for _, file := range files {
		ast.Inspect(file, func(n ast.Node) bool {
			var x ast.Expr
			switch v := n.(type) {
			case *ast.TypeAssertExpr:
				x = v.X
			default:
				return true
			}
			if tv, ok := info.Types[x]; ok {
				appType := false
				eachNamed(tv.Type, map[types.Type]bool{}, func(n *types.Named) { appType = appType || inApp(n) })
				if appType {
					at(n.Pos(), "asserts the type of an app value")
				}
			}
			return true
		})
	}
	slices.Sort(bad)
	return bad
}

// forbiddenMethods are the names of the context-taking methods of app's use cases that
// are not in agentFace, less the names of agentFace's methods.
func forbiddenMethods(app *types.Package) map[string]bool {
	allowed := map[string]bool{}
	for _, ms := range agentFace {
		for _, m := range ms {
			allowed[m] = true
		}
	}
	out := map[string]bool{}
	scope := app.Scope()
	for _, name := range scope.Names() {
		tn, ok := scope.Lookup(name).(*types.TypeName)
		if !ok || agentFace[name] != nil {
			continue
		}
		n, ok := types.Unalias(tn.Type()).(*types.Named)
		if !ok {
			continue
		}
		for _, f := range methodsOf(n) {
			if f.Exported() && takesContext(f) && !allowed[f.Name()] {
				out[f.Name()] = true
			}
		}
	}
	return out
}

// interfaceMethod is a method declared by an interface.
func interfaceMethod(f *types.Func) bool {
	sig, ok := f.Type().(*types.Signature)
	return ok && sig.Recv() != nil && types.IsInterface(sig.Recv().Type())
}

func inApp(n *types.Named) bool {
	return n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == appPkgPath
}

// isUseCase is a named type with a method that takes a context.Context.
func isUseCase(n *types.Named) bool {
	return slices.ContainsFunc(methodsOf(n), takesContext)
}

// methodsOf are the methods of n (of *n for a concrete type).
func methodsOf(n *types.Named) []*types.Func {
	var t types.Type = n
	if !types.IsInterface(n) {
		t = types.NewPointer(n)
	}
	ms := types.NewMethodSet(t)
	var out []*types.Func
	for i := range ms.Len() {
		if f, ok := ms.At(i).Obj().(*types.Func); ok {
			out = append(out, f)
		}
	}
	return out
}

func takesContext(f *types.Func) bool {
	sig, ok := f.Type().(*types.Signature)
	if !ok || sig.Params().Len() == 0 {
		return false
	}
	n, ok := types.Unalias(sig.Params().At(0).Type()).(*types.Named)
	return ok && n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == "context" && n.Obj().Name() == "Context"
}

// eachNamed calls visit with every named type t is made of (not looking into a named
// type's own underlying type: its fields are checked where they are written).
func eachNamed(t types.Type, seen map[types.Type]bool, visit func(*types.Named)) {
	if t == nil || seen[t] {
		return
	}
	seen[t] = true
	switch x := types.Unalias(t).(type) {
	case *types.Named:
		visit(x)
		for a := range x.TypeArgs().Types() {
			eachNamed(a, seen, visit)
		}
	case *types.Pointer:
		eachNamed(x.Elem(), seen, visit)
	case *types.Slice:
		eachNamed(x.Elem(), seen, visit)
	case *types.Array:
		eachNamed(x.Elem(), seen, visit)
	case *types.Map:
		eachNamed(x.Key(), seen, visit)
		eachNamed(x.Elem(), seen, visit)
	case *types.Chan:
		eachNamed(x.Elem(), seen, visit)
	case *types.Tuple:
		for v := range x.Variables() {
			eachNamed(v.Type(), seen, visit)
		}
	case *types.Signature:
		eachNamed(x.Params(), seen, visit)
		eachNamed(x.Results(), seen, visit)
	case *types.Struct:
		for f := range x.Fields() {
			eachNamed(f.Type(), seen, visit)
		}
	case *types.Interface:
		for m := range x.Methods() {
			eachNamed(m.Type(), seen, visit)
		}
		for e := range x.EmbeddedTypes() {
			eachNamed(e, seen, visit)
		}
	}
}

func newInfo() *types.Info {
	return &types.Info{
		Types:      map[ast.Expr]types.TypeAndValue{},
		Defs:       map[*ast.Ident]types.Object{},
		Uses:       map[*ast.Ident]types.Object{},
		Selections: map[*ast.SelectorExpr]*types.Selection{},
	}
}

type checkedPkg struct {
	files []*ast.File
	info  *types.Info
}

type agentEntryLoad struct {
	fset *token.FileSet
	imp  types.Importer
	app  *types.Package
	pkgs []checkedPkg
}

// loadAgentEntryPoints type checks the production files of agentEntryPoints from their
// source, with their imports read from the go command's export data.
func loadAgentEntryPoints(t *testing.T) agentEntryLoad {
	t.Helper()
	gocmd, err := exec.LookPath("go")
	if err != nil {
		t.Skip("no go command")
	}
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	args := []string{"list", "-deps", "-export", "-json=ImportPath,Dir,GoFiles,IgnoredGoFiles,Export"}
	for _, d := range agentEntryPoints {
		args = append(args, "./"+d)
	}
	cmd := exec.Command(gocmd, args...)
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "GOWORK=off", "CGO_ENABLED=0")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list: %v: %s", err, stderr.String())
	}
	type listed struct {
		ImportPath, Dir, Export string
		GoFiles, IgnoredGoFiles []string
	}
	exports := map[string]string{}
	var own []listed
	dec := json.NewDecoder(bytes.NewReader(out))
	for {
		var p listed
		if err := dec.Decode(&p); err == io.EOF {
			break
		} else if err != nil {
			t.Fatal(err)
		}
		exports[p.ImportPath] = p.Export
		if rel, ok := moduleRel(p.ImportPath); ok && slices.Contains(agentEntryPoints, rel) {
			// Only the files built for this GOOS and these tags are checked: a file left out
			// (a build tag) would not be.
			if len(p.IgnoredGoFiles) > 0 {
				t.Errorf("%s: files left out of the build are not checked: %v", rel, p.IgnoredGoFiles)
			}
			own = append(own, p)
		}
	}
	if len(own) != len(agentEntryPoints) {
		t.Fatalf("go list found %d of the entry points %v", len(own), agentEntryPoints)
	}
	l := agentEntryLoad{fset: token.NewFileSet()}
	l.imp = importer.ForCompiler(l.fset, "gc", func(path string) (io.ReadCloser, error) {
		e := exports[path]
		if e == "" {
			return nil, fmt.Errorf("no export data for %s", path)
		}
		return os.Open(e)
	})
	if l.app, err = l.imp.Import(appPkgPath); err != nil {
		t.Fatal(err)
	}
	for _, p := range own {
		var files []*ast.File
		for _, name := range p.GoFiles {
			f, err := parser.ParseFile(l.fset, filepath.Join(p.Dir, name), nil, parser.SkipObjectResolution)
			if err != nil {
				t.Fatal(err)
			}
			files = append(files, f)
		}
		info := newInfo()
		if _, err := (&types.Config{Importer: l.imp}).Check(p.ImportPath, l.fset, files, info); err != nil {
			t.Fatalf("%s: %v", p.ImportPath, err)
		}
		l.pkgs = append(l.pkgs, checkedPkg{files: files, info: info})
	}
	return l
}

// TestAgentFaceHasNoLinkApproval checks that the screen link_pr, its approval and the
// discard of a proposal (#169, openspec/changes/archive/2026-12-15-link-own-pr design.md 6 章) are on no
// agent's face, and are among the methods an entry point of an agent may not call.
func TestAgentFaceHasNoLinkApproval(t *testing.T) {
	l := loadAgentEntryPoints(t)
	forbidden := forbiddenMethods(l.app)
	for _, m := range []string{"PrepareLink", "ApproveLink", "DiscardLinkProposal"} {
		for face, ms := range agentFace {
			if slices.Contains(ms, m) {
				t.Errorf("app.%s has %s: an agent would approve the link of the user's pull request", face, m)
			}
		}
		if !forbidden[m] {
			t.Errorf("%s is not forbidden to the agents' entry points", m)
		}
	}
}
