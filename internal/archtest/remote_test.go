package archtest

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"path/filepath"
	"slices"
	"testing"
)

// The port that sends (app.RemoteSender) is apart from the one that reads
// (app.RemoteReader), and only the sender holds it (#338): what makes the confirmation
// screens has nothing to send with. It is checked by type, not by name: an interface with a
// method that takes an outbox.Verified sends (or looks for what was sent), whatever it is
// called, and so does the sender itself, which has one.

// sendHolders are the places of internal/app, besides the sender's own methods and the
// functions that are given a *sender, that may have what sends: "Type.field", "func",
// "Type.method" or a package variable, and why.
var sendHolders = map[string]string{
	"sender.remote":    "the sender's port",
	"Publish.out":      "the sender, made once by NewPublish",
	"NewPublish":       "puts the port in the sender",
	"Publish.sender":   "gives the sender what Publish was given since",
	"Publish.Send":     "runs the sender",
	"newOpHandlers":    "the table of what is sent, and how",
	"opHandler.send":   "a part of the table: it is given the sender",
	"opHandler.look":   "a part of the table: it is given the sender",
	"opHandler.target": "a part of the table: it is given the sender",
	"opHandler.write":  "a part of the table: it is given the sender",
	"opHandler.record": "a part of the table: it is given the sender",
	"opHandler.finish": "a part of the table: it is given the sender",
	"lookWith":         "makes a look of the table",
	"reviewLook":       "makes a look of the table",
	"writeWith":        "makes a write of the table",
	"reviewWrite":      "makes a write of the table",

	// One send of the layers of a stack (publish_stack.go), made by the sender's handler.
	"layersSend.p":          "the sender it is a send of",
	"layersSend.layer":      "a step of it: one layer",
	"layersSend.read":       "a step of it: the change's row",
	"layersSend.make":       "a step of it: the push and the pull request of a layer",
	"layersSend.base":       "a step of it: the branch under a layer is as approved",
	"layersSend.belowOpen":  "a step of it: the pull request under a layer is open (a look)",
	"layersSend.asApproved": "a step of it: a layer is as approved",
	"layersSend.write":      "a step of it: how far it went",
	"layersSend.allMade":    "a step of it: how far it went, once all are made",
	"layersSend.link":       "a step of it: a layer's link",
	"layersSend.request":    "a step of it: a layer's reviewers",
	"layersSend.stack":      "a step of it: the stack of the pull requests made",

	"Publish.FollowMerges": "runs the sender's looks at the merges GitHub was asked for (it asks nothing of its own)",
}

// readerMethods are all the methods of app.RemoteReader: one added is written here, where
// the review sees that it only reads.
var readerMethods = []string{"ArtifactTarget", "CommitExists", "HeadPulls", "LookupReviewers", "RemoteBranch", "RepositoryID", "StackPulls", "Viewer"}

func TestOnlyTheSenderHoldsWhatSends(t *testing.T) {
	l := loadSources(t, []string{"internal/app"})
	found := map[string]bool{}
	var bad []string
	for _, p := range l.pkgs {
		for _, h := range sendingPlaces(l.fset, p.files, p.info) {
			found[h.name] = true
			if sendHolders[h.name] == "" {
				bad = append(bad, h.at+": "+h.name)
			}
		}
	}
	report(t, bad, "internal/app has what sends to GitHub outside the sender (sendHolders)")
	for name := range sendHolders {
		if !found[name] {
			t.Errorf("sendHolders[%q]: nothing there sends (take it out)", name)
		}
	}
}

func TestRemoteReaderOnlyReads(t *testing.T) {
	l := loadSources(t, []string{"internal/app"})
	tn, ok := l.app.Scope().Lookup("RemoteReader").(*types.TypeName)
	if !ok {
		t.Fatal("app.RemoteReader: not a type")
	}
	n, ok := types.Unalias(tn.Type()).(*types.Named)
	if !ok || !types.IsInterface(n) {
		t.Fatal("app.RemoteReader: not an interface")
	}
	if sends(n) {
		t.Error("app.RemoteReader has a method that takes an outbox.Verified: it is RemoteSender's")
	}
	var got []string
	for _, m := range methodsOf(n) {
		got = append(got, m.Name())
	}
	slices.Sort(got)
	if !slices.Equal(got, readerMethods) {
		t.Errorf("app.RemoteReader's methods = %q, want %q (one added must only read)", got, readerMethods)
	}
}

// sendingPlace is a place that has what sends.
type sendingPlace struct{ name, at string }

// sendingPlaces are the places in files (type checked into info) that have what sends: the
// fields and the methods' signatures of the types, the package variables, the parameters
// and results of the functions, and the functions with an expression of such a type. The
// sender's methods and the functions given a *sender may use it, but not take or give
// another one that sends.
func sendingPlaces(fset *token.FileSet, files []*ast.File, info *types.Info) []sendingPlace {
	var out []sendingPlace
	seen := map[string]bool{}
	add := func(p token.Pos, name string) {
		if !seen[name] {
			seen[name] = true
			pos := fset.Position(p)
			out = append(out, sendingPlace{name, fmt.Sprintf("%s:%d", filepath.Base(pos.Filename), pos.Line)})
		}
	}
	for _, f := range files {
		for _, d := range f.Decls {
			switch d := d.(type) {
			case *ast.GenDecl:
				for _, s := range d.Specs {
					switch s := s.(type) {
					case *ast.TypeSpec:
						typePlaces(s, info, add)
					case *ast.ValueSpec:
						for _, id := range s.Names {
							if usesSending(s, info) {
								add(id.Pos(), id.Name)
							}
						}
					}
				}
			case *ast.FuncDecl:
				name := d.Name.Name
				recv := receiverOf(d)
				if recv != "" {
					name = recv + "." + name
				}
				own, other := recv == "sender", false
				for _, fields := range []*ast.FieldList{d.Type.Params, d.Type.Results} {
					if fields == nil {
						continue
					}
					for _, p := range fields.List {
						switch typ := info.TypeOf(p.Type); {
						case isSender(typ) && fields == d.Type.Params && recv == "":
							own = true
						case sends(typ):
							other = true
						}
					}
				}
				if other || !own && usesSending(d, info) {
					add(d.Pos(), name)
				}
			}
		}
	}
	return out
}

// typePlaces adds the places of the type s that have what sends.
func typePlaces(s *ast.TypeSpec, info *types.Info, add func(token.Pos, string)) {
	var fields *ast.FieldList
	switch x := s.Type.(type) {
	case *ast.StructType:
		fields = x.Fields
	case *ast.InterfaceType:
		fields = x.Methods
	default:
		if sends(info.TypeOf(s.Type)) {
			add(s.Pos(), s.Name.Name)
		}
		return
	}
	_, iface := s.Type.(*ast.InterfaceType)
	for _, f := range fields.List {
		if iface && len(f.Names) == 0 {
			continue // an interface made of others holds nothing
		}
		typ := info.TypeOf(f.Type)
		if sig, ok := typ.(*types.Signature); ok && iface {
			// A method that takes a Verified is the port's own: only what it is given and gives counts.
			if !sends(sig.Params()) && !sends(sig.Results()) {
				continue
			}
		} else if !sends(typ) {
			continue
		}
		if len(f.Names) == 0 {
			add(f.Pos(), s.Name.Name+"."+types.ExprString(f.Type))
		}
		for _, id := range f.Names {
			add(id.Pos(), s.Name.Name+"."+id.Name)
		}
	}
}

// usesSending reports whether an expression or a name in n is of a type that sends.
func usesSending(n ast.Node, info *types.Info) bool {
	found := false
	ast.Inspect(n, func(n ast.Node) bool {
		e, ok := n.(ast.Expr)
		if ok && !found {
			found = sends(info.TypeOf(e))
		}
		return !found
	})
	return found
}

func receiverOf(d *ast.FuncDecl) string {
	if d.Recv == nil {
		return ""
	}
	t := d.Recv.List[0].Type
	if s, ok := t.(*ast.StarExpr); ok {
		t = s.X
	}
	return types.ExprString(t)
}

// isSender reports whether t is app's sender, or a pointer to it.
func isSender(t types.Type) bool {
	if p, ok := types.Unalias(t).(*types.Pointer); ok {
		t = p.Elem()
	}
	n, ok := types.Unalias(t).(*types.Named)
	return ok && inApp(n) && n.Obj().Name() == "sender"
}

// sends reports whether t is made of app's sender, or of an interface with a method, or a
// function (a method taken as a value), that takes an outbox.Verified.
func sends(t types.Type) bool {
	found := false
	seen := map[types.Type]bool{}
	var visit func(n *types.Named)
	visit = func(n *types.Named) {
		found = found || isSender(n) || takesVerified(n.Underlying())
	}
	eachNamed(t, seen, visit)
	for s := range seen { // the interfaces and functions without a name
		found = found || takesVerified(types.Unalias(s))
	}
	return found
}

// takesVerified reports whether t is a function, or an interface with a method, that takes
// an outbox.Verified (or a pointer to one, or several).
func takesVerified(t types.Type) bool {
	found := false
	switch t := t.(type) {
	case *types.Signature:
		eachNamed(t.Params(), map[types.Type]bool{}, func(n *types.Named) {
			found = found || n.Obj().Name() == "Verified" && n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == outboxPath
		})
	case *types.Interface:
		for m := range t.Methods() {
			found = found || takesVerified(m.Type())
		}
	}
	return found
}

// TestSendingPlacesFinds checks the check, on a package in the place of internal/app.
func TestSendingPlacesFinds(t *testing.T) {
	l := loadSources(t, []string{"internal/app"})
	const head = `package app

import (
	"context"

	"github.com/amasok/yugao/internal/domain/outbox"
)

type Out interface{ Push(ctx context.Context, v outbox.Verified) outbox.Report }
type Wide interface { Out; Now() int }
type Reader interface{ Viewer(ctx context.Context) (outbox.Viewer, error) }
type sender struct { reads Reader }
type Publish struct { remote Reader }
`
	for _, c := range []struct {
		name, src string
		want      []string
	}{
		{"the reader", `type Screen struct { r Reader }
func (p *Publish) Prepare(ctx context.Context) { p.remote.Viewer(ctx) }`, nil},
		{"the sender's own", `func (s *sender) send(p *Publish) { var o Out; _ = o }
func write(s *sender) { s.send(nil) }`, nil},
		{"a field", `type Screen struct { out Wide }`, []string{"Screen.out"}},
		{"a field embedded", `type Screen struct { Out }`, []string{"Screen.Out"}},
		{"a field in a map of functions", `type Screen struct { by map[string]func() Out }`, []string{"Screen.by"}},
		{"a field without a named type", `type Screen struct { out interface{ Send(vs ...*outbox.Verified) } }`, []string{"Screen.out"}},
		{"a function in a field", `type Screen struct { push func(context.Context, outbox.Verified) outbox.Report }`, []string{"Screen.push"}},
		{"a method as a value", `func (p *Publish) Prepare(o any) { _ = o.(Out).Push }`, []string{"Publish.Prepare"}},
		{"the sender in a field", `type Screen struct { s *sender }`, []string{"Screen.s"}},
		{"a method that gives it", `type Has interface { Get() Out }`, []string{"Has.Get"}},
		{"another name", `type Other Out
type Same = Out
type List []Out`, []string{"Other", "Same", "List"}},
		{"a parameter", `func prepare(o Out) {}`, []string{"prepare"}},
		{"a result", `func (p *Publish) get() (o Wide) { return nil }`, []string{"Publish.get"}},
		{"a parameter beside the sender", `func write(s *sender, o Out) {}
func (s *sender) pass(o Out) {}`, []string{"write", "sender.pass"}},
		{"the sender given out", `func give(s *sender) *sender { return s }`, []string{"give"}},
		{"a screen's sender", `func (p *Publish) Prepare(s *sender) {}`, []string{"Publish.Prepare"}},
		{"the reader asserted back", `func (p *Publish) Prepare(ctx context.Context) { p.remote.(Out).Push(ctx, outbox.Verified{}) }`, []string{"Publish.Prepare"}},
		{"a local interface", `func (p *Publish) Prepare(ctx context.Context) {
	if o, ok := any(p.remote).(interface{ Merge(outbox.Verified) }); ok { o.Merge(outbox.Verified{}) }
}`, []string{"Publish.Prepare"}},
		{"a variable", `var out Out
var get = func() Wide { return nil }`, []string{"out", "get"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			f, err := parser.ParseFile(l.fset, "x.go", head+c.src, parser.SkipObjectResolution)
			if err != nil {
				t.Fatal(err)
			}
			info := newInfo()
			if _, err := (&types.Config{Importer: l.imp}).Check(appPkgPath, l.fset, []*ast.File{f}, info); err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, p := range sendingPlaces(l.fset, []*ast.File{f}, info) {
				got = append(got, p.name)
			}
			if !slices.Equal(got, c.want) {
				t.Errorf("found %q, want %q", got, c.want)
			}
		})
	}
}
