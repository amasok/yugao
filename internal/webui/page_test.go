package webui

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The page's JavaScript run, not read (#224 の 7): testdata/page/cases.mjs presses the page
// as a user does, in the small browser of dom.mjs (node's standard library only, no npm).
// The page is the one embedded, and the server's answers are made from the Go types here, so
// that their keys are the server's.

// pageNode is the node to run the page with. Without one the test is skipped with why; on CI
// (the environment's CI) it fails, so that the page is never left unchecked there.
func pageNode(t *testing.T) string {
	t.Helper()
	node, err := exec.LookPath("node")
	if err == nil {
		// A version manager's shim is found, but may not run with the tests' HOME.
		err = exec.Command(node, "--version").Run()
	}
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatalf("CI has no node to run the page's JavaScript with: %v", err)
		}
		t.Skipf("no node to run the page's JavaScript with: %v", err)
	}
	return node
}

// pageAnswers are the server's answers cases.mjs starts from: three screens of a review in
// one open section (lanes alpha, beta and none), a group of two items with one approvable,
// the begin of the three screens and the finish of the first.
func pageAnswers() map[string]any {
	const scope = "octo/app"
	yes := true
	at := time.Date(2026, 12, 24, 1, 2, 3, 0, time.UTC)
	screen := func(n, head, lane string) screenJSON {
		return screenJSON{
			ID: "screen-" + n, Scope: scope, Change: "chg_" + strings.Repeat(n, 26), Head: head, Lane: lane,
			ApprovalFP: "f" + n, WebApprovable: true,
			Screen: readmodel.WebScreen{
				ApprovalScreen: readmodel.ApprovalScreen{
					Kind: readmodel.ScreenReview, Opens: true, Repo: termsafe.TextOf(scope), PRNumber: 7,
					Sends: []readmodel.ApprovalSend{{
						Op: "submit_review", Label: termsafe.TextOf("review of " + head), Selected: &yes, CanSend: &yes,
						Event: readmodel.ReviewComment, SendMode: readmodel.SendSubmit,
					}},
				},
				Choices: &readmodel.WebChoices{Events: []string{readmodel.ReviewComment, readmodel.ReviewRequestChanges, readmodel.ReviewApprove}},
			},
		}
	}
	screens := []screenJSON{screen("1", "feat-a", "alpha"), screen("2", "feat-b", "beta"), screen("3", "feat-c", "")}
	inGroup := screen("4", "feat-d", "beta")
	// Not 0, nor the group's rev: the page has to send each screen's own.
	screens[0].Rev, screens[1].Rev, inGroup.Rev = 1, 2, 4
	inGroup.GroupID = "grp_" + strings.Repeat("a", 20)

	begin := beginResponse{
		Session: "session-1", RPID: "localhost", Repos: 1, Excluded: []excluded{},
		Challenge:        base64.RawURLEncoding.EncodeToString([]byte{0xfb, 0xef, 0xff, 1}),
		AllowCredentials: []string{base64.RawURLEncoding.EncodeToString([]byte{0xff, 0xfe})},
	}
	for _, sc := range append(screens[:3:3], inGroup) {
		begin.Items = append(begin.Items, beginItem{
			ID: sc.ID, Rev: sc.Rev, Scope: sc.Scope, Change: sc.Change, Head: sc.Head, Kind: sc.Screen.Kind, ApprovalFP: sc.ApprovalFP,
			Event: readmodel.ReviewComment, SendMode: readmodel.SendSubmit, Sends: 1, Reviewers: []string{},
		})
	}
	// A pull request published alone over #12, which is the top of a stack (put on the list by
	// the cases of it).
	no := false
	publish := func(ps *readmodel.WebPublishStack) readmodel.WebScreen {
		return readmodel.WebScreen{
			ApprovalScreen: readmodel.ApprovalScreen{Kind: readmodel.ScreenPublish, Opens: true, Repo: termsafe.TextOf(scope),
				Push: &readmodel.ApprovalPush{Head: termsafe.TextOf("feat-y"), Base: termsafe.TextOf("feat-x"), HeadOID: strings.Repeat("a", 40),
					Commits: []readmodel.ApprovalCommit{{}}},
				Sends: []readmodel.ApprovalSend{{Op: "push_branch", Label: termsafe.TextOf("push of feat-y")},
					{Op: "create_pr", Label: termsafe.TextOf("PR of feat-y"), Draft: &no}}},
			Choices: &readmodel.WebChoices{Draft: &no, Publish: ps},
		}
	}
	layer := publish(nil)
	one := screenJSON{ID: "screen-6", Scope: scope, Change: "chg_" + strings.Repeat("6", 26), Head: "feat-y", Rev: 6, ApprovalFP: "f6", WebApprovable: true,
		Screen: publish(&readmodel.WebPublishStack{
			Layers: []readmodel.WebPublishLayer{{Change: "chg_" + strings.Repeat("6", 26), Head: termsafe.TextOf("feat-y"), Screen: layer}},
			Under:  []readmodel.WebPublishUnder{{Number: 12, Head: termsafe.TextOf("feat-x"), Mine: true}}, Trunk: termsafe.TextOf("main"),
			Stack: true, CanStack: true, AddTo: 9, With: []int{12}, Size: 3})}
	one.Screen.Choices.Draft = nil

	return map[string]any{
		"one": one,
		"one_begin": beginItem{ID: one.ID, Rev: one.Rev, Scope: scope, Change: one.Change, Head: one.Head, Kind: one.Screen.Kind, ApprovalFP: one.ApprovalFP,
			Sends: 2, Reviewers: []string{}, Publish: one.Screen.Choices.Publish},
		"list": screensJSON{
			Lang: "ja", ReadAt: at, Cross: true, Screens: append(screens, inGroup), NotYourTurn: []string{},
			Sections: []sectionJSON{{Scope: scope, Status: "ok", Approvals: 4, Open: true}},
			Groups: []groupJSON{{
				Scope: scope, ID: inGroup.GroupID, Rev: 3, CreatedBy: termsafe.TextOf("agent:cli"), CreatedAt: at,
				Rationale: termsafe.TextOf("why"), Lane: "beta", WebApprovable: true, Approvable: []int{1},
				Items: []groupItemJSON{
					{N: 1, Change: inGroup.Change, Kind: inGroup.Screen.Kind, State: string(review.GroupWaiting), ScreenID: inGroup.ID, Head: inGroup.Head},
					{N: 2, Change: "chg_" + strings.Repeat("5", 26), Kind: inGroup.Screen.Kind, State: string(review.GroupExcluded), Head: "feat-e"},
				},
			}},
		},
		"begin": begin,
		"finish": resultsResponse{Done: true, Results: []result{{
			ID: screens[0].ID, Scope: scope, Head: screens[0].Head, Kind: screens[0].Screen.Kind, Approved: true, SentState: "sent", Message: "ok",
		}}},
	}
}

// pageRequests are what the server reads each POST of the page into (decode refuses a field
// they do not have).
var pageRequests = map[string]func() any{
	"/api/approve/begin":   func() any { return new(beginRequest) },
	"/api/approve/finish":  func() any { return new(finishRequest) },
	"/api/approve/cancel":  func() any { return new(cancelRequest) },
	"/api/repos/open":      func() any { return new(openRequest) },
	"/api/screens/open":    func() any { return new(openScreenRequest) },
	"/api/screens/pick":    func() any { return new(pickRequest) },
	"/api/groups/exclude":  func() any { return new(groupExcludeRequest) },
	"/api/groups/discard":  func() any { return new(groupDiscardRequest) },
	"/api/screens/refresh": func() any { return new(struct{}) },
}

func TestPageBehavior(t *testing.T) {
	t.Parallel()
	// Read here too: go test's cache knows of the files a test opens, not of node's.
	for _, f := range []string{"dom.mjs", "cases.mjs"} {
		if _, err := os.ReadFile(filepath.Join("testdata", "page", f)); err != nil {
			t.Fatal(err)
		}
	}
	node := pageNode(t)

	const csrf, pageID = "csrf-of-the-test", "page-of-the-test"
	in := pageAnswers()
	for k, name := range map[string]string{"html": "index.html", "js": "app.js"} {
		b, err := assets.ReadFile("assets/" + name)
		if err != nil {
			t.Fatal(err)
		}
		in[k] = strings.NewReplacer(csrfPlaceholder, csrf, pagePlaceholder, pageID).Replace(string(b))
	}
	in["csrf"], in["page"] = csrf, pageID
	stdin, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, filepath.Join("testdata", "page", "cases.mjs"))
	cmd.Env = append(os.Environ(), "NODE_OPTIONS=")
	cmd.Stdin = bytes.NewReader(stdin)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, stderr.Bytes())
	}

	type outcome struct {
		Name, Error string
		Posts       []struct {
			Path string
			Body json.RawMessage
		}
	}
	dec := json.NewDecoder(bytes.NewReader(out))
	var head struct{ Cases []string }
	if err := dec.Decode(&head); err != nil || len(head.Cases) == 0 {
		t.Fatalf("node named no case: %v\n%s", err, stderr.Bytes())
	}
	got := map[string]outcome{}
	for {
		var o outcome
		if err := dec.Decode(&o); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			t.Fatal(err)
		}
		got[o.Name] = o
	}
	for _, name := range head.Cases {
		t.Run(name, func(t *testing.T) {
			o, ok := got[name]
			if !ok {
				// node ends without an error when a case waits for what never comes.
				t.Fatalf("the case did not end\n%s", stderr.Bytes())
			}
			if o.Error != "" {
				t.Error(o.Error)
			}
			for _, p := range o.Posts {
				to, ok := pageRequests[p.Path]
				if !ok {
					t.Errorf("a POST to %s, which the server does not have", p.Path)
					continue
				}
				d := json.NewDecoder(bytes.NewReader(p.Body))
				d.DisallowUnknownFields()
				if err := d.Decode(to()); err != nil {
					t.Errorf("POST %s %s: the server does not read it: %v", p.Path, p.Body, err)
				}
			}
		})
	}
}
