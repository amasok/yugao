package tui

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/tui/late"
)

// Attacks on the registration screen's GitHub tab, the confirmation before ghq get, the
// fetch and the enter on a status row (ghq-anywhere stage 7).

// noEscape fails when out has an escape that is not a colour/style (SGR) one, a bell or a
// direction character.
func noEscape(t *testing.T, name, out string) {
	t.Helper()
	rest := out
	for {
		i := strings.IndexByte(rest, 0x1b)
		if i < 0 {
			break
		}
		seq := rest[i:]
		// SGR: ESC [ digits ; m
		j := 2
		ok := len(seq) > 2 && seq[1] == '['
		for ok && j < len(seq) && (seq[j] >= '0' && seq[j] <= '9' || seq[j] == ';' || seq[j] == ':') {
			j++
		}
		if !ok || j >= len(seq) || seq[j] != 'm' {
			n := min(len(seq), 12)
			t.Errorf("%s: a non-SGR escape %q", name, seq[:n])
		}
		rest = seq[1:]
	}
	if strings.ContainsAny(out, "\x07‮⁦") {
		t.Errorf("%s: a bell or direction character", name)
	}
}

// What GitHub, ghq and gh say never puts a control character on the screen.
func TestAttackRegisterEvilTextsNeverReachScreen(t *testing.T) {
	t.Parallel()
	evil := "x\x1b]0;pwn\x07\x1b[2J‮y"
	f := &fakeRepoReg{
		repos: []readmodel.OwnerRepo{{GitHub: termsafe.VisibleText("acme/web" + evil)}, {GitHub: termsafe.VisibleText("acme/api")}},
		looks: map[string]app.RepoLook{
			"acme/api": {GitHub: "acme/api", Local: readmodel.LocalUnreadable, Reason: "bad " + evil},
		},
		planErr: map[string]error{},
	}
	var ran []string
	c := regModel(f, &ran, nil)
	typeKeys(c, "a")
	typeText(c, "acme"+evil)
	noEscape(t, "input", c.View().Content)
	if strings.ContainsAny(c.ghReg.input, "\x1b\x07‮") {
		t.Fatalf("the input holds a control character: %q", c.ghReg.input)
	}
	typeKeys(c, "backspace", "backspace", "backspace", "backspace", "backspace", "backspace", "backspace", "backspace", "backspace", "backspace")
	typeText(c, "")
	c.ghReg.input = "acme"
	typeKeys(c, "enter")
	noEscape(t, "list", c.View().Content)
	typeKeys(c, " ", "j", " ", "enter")
	noEscape(t, "after enter", c.View().Content)
	// A failing search whose message is hostile.
	f.searchErr = errors.New("boom" + evil)
	c2 := regModel(f, &ran, nil)
	typeKeys(c2, "a")
	typeText(c2, "acme")
	typeKeys(c2, "enter")
	noEscape(t, "search error", c2.View().Content)
	noEscape(t, "search error status", c2.status)
	// A plan error and a ghq failure that are hostile.
	f2 := &fakeRepoReg{repos: []readmodel.OwnerRepo{{GitHub: termsafe.VisibleText("acme/web")}},
		planErr: map[string]error{"acme/web": errors.New("already " + evil)}}
	c3 := regModel(f2, &ran, nil)
	typeKeys(c3, "a")
	typeText(c3, "acme")
	typeKeys(c3, "enter", " ", "enter")
	noEscape(t, "plan error", c3.View().Content)
	typeKeys(c3, "y")
	noEscape(t, "refused", c3.View().Content+c3.status)
}

// The owner's input takes at most maxOwnerInput characters, whatever is pasted.
func TestAttackRegisterInputIsBounded(t *testing.T) {
	t.Parallel()
	f := &fakeRepoReg{}
	var ran []string
	c := regModel(f, &ran, nil)
	typeKeys(c, "a")
	typeText(c, strings.Repeat("あ", 1000))
	if n := len([]rune(c.ghReg.input)); n > maxOwnerInput {
		t.Fatalf("input has %d characters", n)
	}
	c.width, c.height = 80, 24
	for _, l := range strings.Split(c.render(), "\n") {
		if w := ansi.StringWidth(l); w > 80 {
			t.Errorf("a line of %d columns", w)
		}
	}
	// A long input is refused as an owner, nothing is read.
	typeKeys(c, "enter")
	if len(f.searches) != 0 {
		t.Fatalf("a bad owner was searched: %v", f.searches)
	}
}

// Owners with a dot, a dash, a g or an i in the list/filter are characters in the filter,
// and "." and "g" in the list read again (g) / toggle archived (.).
func TestAttackRegisterListKeysAndFilter(t *testing.T) {
	t.Parallel()
	f := &fakeRepoReg{repos: []readmodel.OwnerRepo{
		{GitHub: termsafe.VisibleText("acme/a.b")}, {GitHub: termsafe.VisibleText("acme/g-i")}, {GitHub: termsafe.VisibleText("acme/other")},
	}}
	var ran []string
	c := regModel(f, &ran, nil)
	typeKeys(c, "a")
	typeText(c, "acme")
	typeKeys(c, "enter")
	if len(f.searches) != 1 {
		t.Fatal("not read")
	}
	typeKeys(c, "/")
	typeText(c, "g-i.")
	if c.ghReg.filter != "g-i." || !c.ghReg.filtering {
		t.Fatalf("filter = %q filtering %v", c.ghReg.filter, c.ghReg.filtering)
	}
	if len(f.searches) != 1 {
		t.Fatalf("typing in the filter read GitHub: %v", f.searches)
	}
	typeKeys(c, "esc")
	typeKeys(c, "g")
	if len(f.searches) != 2 {
		t.Fatalf("g did not read again: %v", f.searches)
	}
	typeKeys(c, ".")
	if len(f.searches) != 3 || !c.ghReg.archived {
		t.Fatalf(". did not toggle archived: %v %v", f.searches, c.ghReg.archived)
	}
	// i in the filter is a character, not "back to the input".
	typeKeys(c, "/")
	typeText(c, "i")
	if !c.ghReg.list || c.ghReg.filter != "i" {
		t.Fatalf("i in the filter: list %v filter %q", c.ghReg.list, c.ghReg.filter)
	}
}

// An older search's answer is dropped; a search of another generation too.
func TestAttackRegisterStaleSearchDropped(t *testing.T) {
	t.Parallel()
	f := &fakeRepoReg{repos: []readmodel.OwnerRepo{{GitHub: termsafe.VisibleText("acme/web")}}}
	var ran []string
	c := regModel(f, &ran, nil)
	typeKeys(c, "a")
	typeText(c, "acme")
	// Start the reading, but do not give its answer.
	_, cmd := c.Update(keyMsg("enter"))
	if cmd == nil || c.ghReg.loading == "" {
		t.Fatal("no reading started")
	}
	seq := c.ghReg.seq
	old := ghFound{query: "old",
		got: readmodel.OwnerRepos{Owner: termsafe.VisibleText("old"), Repos: []readmodel.OwnerRepo{{GitHub: termsafe.VisibleText("old/x")}}}}
	c.Update(late.Of(searchTicket{view: c.ticket(), seq: seq - 1}, old))
	if c.ghReg.got != nil || c.ghReg.loading == "" {
		t.Fatalf("a stale answer was taken: %+v", c.ghReg)
	}
	c.Update(late.Of(searchTicket{view: c.ticket() + 1, seq: seq}, old))
	if c.ghReg.got != nil {
		t.Fatal("an answer of another generation was taken")
	}
	// The screen was left: the answer arrives late.
	c.closeRegister()
	c.Update(late.Of(searchTicket{view: c.ticket(), seq: seq}, ghFound{query: "acme"}))
	if c.ghReg != nil {
		t.Fatal("a late answer reopened the screen")
	}
}

// While busy (looking up / writing), keys do nothing: no second registration.
func TestAttackRegisterBusyIgnoresKeys(t *testing.T) {
	t.Parallel()
	var ran []string
	c, f := chooseMissing(t, &ran, nil, nil)
	typeKeys(c, "n")
	c.ghReg.busy = true
	_, cmd := c.Update(keyMsg("enter"))
	if cmd != nil {
		t.Fatal("enter while busy did something")
	}
	typeKeys(c, "i", "esc")
	if len(f.written) != 0 {
		t.Fatalf("written %v", f.written)
	}
}

// Enter with nothing chosen says so, writes nothing.
func TestAttackRegisterEnterWithNothingChosen(t *testing.T) {
	t.Parallel()
	f := &fakeRepoReg{repos: []readmodel.OwnerRepo{{GitHub: termsafe.VisibleText("acme/web")}}}
	var ran []string
	c := regModel(f, &ran, nil)
	typeKeys(c, "a")
	typeText(c, "acme")
	typeKeys(c, "enter", "enter")
	if c.getAsk != nil || len(f.written) != 0 || len(ran) != 0 || c.ghReg == nil {
		t.Fatalf("nothing chosen: getAsk %v written %v ran %v", c.getAsk, f.written, ran)
	}
}

// Already registered rows cannot be chosen; the ones found here are registered by r/y
// without ghq get.
func TestAttackRegisterRegisteredRowsAreNotChosen(t *testing.T) {
	t.Parallel()
	f := &fakeRepoReg{
		repos: []readmodel.OwnerRepo{{GitHub: termsafe.VisibleText("acme/api")}},
		looks: map[string]app.RepoLook{"acme/api": {GitHub: "acme/api", Registered: true, Local: readmodel.LocalOK,
			Places: []app.RepoPlace{{Path: "/r/api", Shown: "~/r/api"}}}},
	}
	var ran []string
	c := regModel(f, &ran, nil)
	typeKeys(c, "a")
	typeText(c, "acme")
	typeKeys(c, "enter", " ")
	if len(c.ghReg.chosen) != 0 {
		t.Fatalf("a registered row was chosen: %v", c.ghReg.chosen)
	}
}

// Two places for a chosen one: the choice is asked; esc writes nothing.
func TestAttackRegisterTwoPlacesAsksAndEscWritesNothing(t *testing.T) {
	t.Parallel()
	f := &fakeRepoReg{
		repos: []readmodel.OwnerRepo{{GitHub: termsafe.VisibleText("acme/api")}},
		looks: map[string]app.RepoLook{"acme/api": {GitHub: "acme/api", Local: readmodel.LocalOK,
			Places: []app.RepoPlace{{Path: "/r1/api", Shown: "~/r1/api"}, {Path: "/r2/api", Shown: "~/r2/api"}}}},
	}
	var ran []string
	c := regModel(f, &ran, nil)
	typeKeys(c, "a")
	typeText(c, "acme")
	typeKeys(c, "enter", " ", "enter")
	if c.places == nil {
		t.Fatalf("no choice of places:\n%s", c.View().Content)
	}
	typeKeys(c, "esc")
	if len(f.written) != 0 || c.places != nil {
		t.Fatalf("esc: written %v places %v", f.written, c.places)
	}
	// Choose the second.
	c, f = func() (*CrossModel, *fakeRepoReg) {
		c := regModel(f, &ran, nil)
		typeKeys(c, "a")
		typeText(c, "acme")
		typeKeys(c, "enter", " ", "enter", "j", "enter")
		return c, f
	}()
	if len(f.written) != 1 || len(f.written[0]) != 1 || f.written[0][0].Path != "/r2/api" {
		t.Fatalf("written %+v", f.written)
	}
}

// y on the second confirmation of a big one runs it; the first confirmation's y alone does
// not.
func TestAttackRegisterBigYesYesFetches(t *testing.T) {
	t.Parallel()
	var ran []string
	big := map[string]app.RepoGet{"acme/web": {GitHub: "acme/web", SizeKnown: true, DiskKiB: 1<<20 + 1, BigConfirmation: true, Command: "ghq get"}}
	c, f := chooseMissing(t, &ran, nil, big)
	typeKeys(c, "y")
	if len(ran) != 0 || len(f.written) != 0 {
		t.Fatalf("one y was enough for a big one: ran %v written %v", ran, f.written)
	}
	typeKeys(c, "y")
	if len(ran) != 1 || len(f.written) != 1 {
		t.Fatalf("second y: ran %v written %v", ran, f.written)
	}
}

// Exactly 1 GiB is not asked twice (strictly more is).
func TestAttackRegisterExactlyGiBNotBig(t *testing.T) {
	t.Parallel()
	var ran []string
	one := map[string]app.RepoGet{"acme/web": {GitHub: "acme/web", SizeKnown: true, DiskKiB: 1 << 20, Command: "ghq get"}}
	c, _ := chooseMissing(t, &ran, nil, one)
	typeKeys(c, "y")
	if c.confirm != nil || len(ran) != 1 {
		t.Fatalf("1 GiB asked twice: confirm %v ran %v", c.confirm, ran)
	}
}

// ghq get failing with a code: the registration is kept (written), the status says the
// code, the screen is left, and the rest of the queue is not run.
func TestAttackRegisterFailureStopsTheQueue(t *testing.T) {
	t.Parallel()
	f := &fakeRepoReg{
		repos:     []readmodel.OwnerRepo{{GitHub: termsafe.VisibleText("acme/a")}, {GitHub: termsafe.VisibleText("acme/b")}},
		fetchPath: "/r/x",
	}
	var ran []string
	c := regModel(f, &ran, errors.New("exit status 7"))
	typeKeys(c, "a")
	typeText(c, "acme")
	typeKeys(c, "enter", " ", "j", " ", "enter")
	secondPassed(c)
	typeKeys(c, "y")
	if len(ran) != 1 {
		t.Fatalf("ran %v: a failure did not stop the rest", ran)
	}
	if len(f.written) != 1 || !c.isErr || c.ghReg != nil || c.way.line != "" {
		t.Fatalf("written %v isErr %v ghReg %v opening %q status %q", f.written, c.isErr, c.ghReg, c.way.line, c.status)
	}
}

// Two to fetch, both succeed: run in turn, both said.
func TestAttackRegisterTwoFetchedInTurn(t *testing.T) {
	t.Parallel()
	f := &fakeRepoReg{
		repos:     []readmodel.OwnerRepo{{GitHub: termsafe.VisibleText("acme/a")}, {GitHub: termsafe.VisibleText("acme/b")}},
		fetchPath: "/r/x",
	}
	var ran []string
	c := regModel(f, &ran, nil)
	typeKeys(c, "a")
	typeText(c, "acme")
	typeKeys(c, "enter", " ", "j", " ", "enter")
	secondPassed(c)
	typeKeys(c, "y")
	if strings.Join(ran, ",") != "acme/a,acme/b" {
		t.Fatalf("ran %v", ran)
	}
	if !strings.Contains(c.status, "acme/a") || !strings.Contains(c.status, "acme/b") {
		t.Errorf("status %q", c.status)
	}
}

// Fetched failing (ghq exited 0, place not found): said, screen left, registration kept.
func TestAttackRegisterFetchedNotFound(t *testing.T) {
	t.Parallel()
	f := &fakeRepoReg{repos: []readmodel.OwnerRepo{{GitHub: termsafe.VisibleText("acme/web")}}, fetchErr: errors.New("取ってきた場所が見つかりません")}
	var ran []string
	c := regModel(f, &ran, nil)
	typeKeys(c, "a")
	typeText(c, "acme")
	typeKeys(c, "enter", " ", "enter")
	secondPassed(c)
	typeKeys(c, "y")
	if !c.isErr || !strings.Contains(c.status, "見つかりません") || len(f.written) != 1 {
		t.Fatalf("isErr %v status %q written %v", c.isErr, c.status, f.written)
	}
}

// Without RunGet (no terminal to hand over), y writes the registration but runs nothing.
func TestAttackRegisterYWithoutRunnerRunsNothing(t *testing.T) {
	t.Parallel()
	f := &fakeRepoReg{repos: []readmodel.OwnerRepo{{GitHub: termsafe.VisibleText("acme/web")}}}
	var ran []string
	c := regModel(f, &ran, nil)
	c.opt.RunGet = nil
	typeKeys(c, "a")
	typeText(c, "acme")
	typeKeys(c, "enter", " ", "enter")
	secondPassed(c)
	typeKeys(c, "y")
	if len(ran) != 0 || !c.isErr {
		t.Fatalf("ran %v isErr %v status %q", ran, c.isErr, c.status)
	}
}

// esc leaves the screen and drops what was chosen: the next open starts empty.
func TestAttackRegisterEscDropsChosen(t *testing.T) {
	t.Parallel()
	f := &fakeRepoReg{repos: []readmodel.OwnerRepo{{GitHub: termsafe.VisibleText("acme/web")}}}
	var ran []string
	c := regModel(f, &ran, nil)
	typeKeys(c, "a")
	typeText(c, "acme")
	typeKeys(c, "enter", " ", "esc")
	if c.ghReg != nil {
		t.Fatal("esc did not leave")
	}
	typeKeys(c, "a")
	if c.ghReg == nil || len(c.ghReg.chosen) != 0 || c.ghReg.got != nil {
		t.Fatalf("the screen kept state: %+v", c.ghReg)
	}
}

// A row of a registered repository not found locally: enter looks it up.
func missingRowModel(t *testing.T, f *fakeRepoReg, ran *[]string) *CrossModel {
	t.Helper()
	c := regModel(f, ran, nil)
	giveView(c, regRead{reg: app.Registration{Repos: []app.RegisteredRepo{
		{Key: "acme/web", Name: "web", GitHub: "acme/web", Form: app.FormMissing}}}})
	c.clamp()
	return c
}

func enterOnStatus(t *testing.T, c *CrossModel) {
	t.Helper()
	items, _ := c.layout(80)
	for i, it := range items {
		if it.kind == itemRepo {
			c.cursor = i
			_, cmd := c.Update(keyMsg("enter"))
			drive(c, cmd)
			secondPassed(c)
			return
		}
	}
	t.Fatalf("no status row:\n%s", c.View().Content)
}

// Found in one place: asked; n writes nothing, y writes the place.
func TestAttackRowFoundOnePlace(t *testing.T) {
	t.Parallel()
	for _, yes := range []bool{false, true} {
		f := &fakeRepoReg{looks: map[string]app.RepoLook{"acme/web": {GitHub: "acme/web", Local: readmodel.LocalOK,
			Places: []app.RepoPlace{{Path: "/r/web", Shown: "~/r/web"}}}}}
		var ran []string
		c := missingRowModel(t, f, &ran)
		enterOnStatus(t, c)
		if c.confirm == nil {
			t.Fatalf("no confirmation (status %q)", c.status)
		}
		k := "n"
		if yes {
			k = "y"
		}
		_, cmd := c.Update(keyMsg(k))
		if cmd != nil {
			func() {
				defer func() { _ = recover() }()
				cmd()
			}()
		}
		if (len(f.found) == 1) != yes || len(ran) != 0 {
			t.Fatalf("%s: found %v ran %v", k, f.found, ran)
		}
		if yes && f.found[0] != "acme/web=/r/web" {
			t.Fatalf("found %v", f.found)
		}
	}
}

// Not found anywhere: the confirmation of ghq get without r; r does nothing, n nothing,
// y runs ghq get for the row (registered already).
func TestAttackRowNotFoundAsksGet(t *testing.T) {
	t.Parallel()
	f := &fakeRepoReg{fetchPath: "/r/github.com/acme/web"}
	var ran []string
	c := missingRowModel(t, f, &ran)
	enterOnStatus(t, c)
	if c.getAsk == nil || !c.getAsk.row {
		t.Fatalf("no confirmation:\n%s", c.View().Content)
	}
	typeKeys(c, "r")
	if c.getAsk == nil || len(f.written) != 0 || len(ran) != 0 {
		t.Fatalf("r on a row: getAsk %v written %v ran %v", c.getAsk, f.written, ran)
	}
	typeKeys(c, "n")
	if c.getAsk != nil || len(ran) != 0 {
		t.Fatal("n ran something")
	}
	enterOnStatus(t, c)
	typeKeys(c, "y")
	if len(ran) != 1 || ran[0] != "acme/web" {
		t.Fatalf("y: ran %v", ran)
	}
	if len(f.written) != 0 {
		t.Fatalf("a row's get wrote a registration: %v", f.written)
	}
}

// A row whose destination is already there: refused, y does nothing.
func TestAttackRowAlreadyThereRefused(t *testing.T) {
	t.Parallel()
	f := &fakeRepoReg{planErr: map[string]error{"acme/web": errors.New("既に ~/ghq/github.com/acme/web があります")}}
	var ran []string
	c := missingRowModel(t, f, &ran)
	enterOnStatus(t, c)
	typeKeys(c, "y")
	if len(ran) != 0 || !c.isErr {
		t.Fatalf("ran %v isErr %v", ran, c.isErr)
	}
}

// Found in two places: the choice; unreadable: an error, nothing asked.
func TestAttackRowTwoPlacesAndUnreadable(t *testing.T) {
	t.Parallel()
	f := &fakeRepoReg{looks: map[string]app.RepoLook{"acme/web": {GitHub: "acme/web", Local: readmodel.LocalOK,
		Places: []app.RepoPlace{{Path: "/r1/web", Shown: "~/r1/web"}, {Path: "/r2/web", Shown: "~/r2/web"}}}}}
	var ran []string
	c := missingRowModel(t, f, &ran)
	enterOnStatus(t, c)
	if c.places == nil {
		t.Fatalf("no choice:\n%s", c.View().Content)
	}
	typeKeys(c, "esc")
	if len(f.found) != 0 {
		t.Fatalf("found %v", f.found)
	}
	f2 := &fakeRepoReg{looks: map[string]app.RepoLook{"acme/web": {GitHub: "acme/web", Local: readmodel.LocalUnreadable, Reason: "bad\x1b]0;x\x07"}}}
	c2 := missingRowModel(t, f2, &ran)
	enterOnStatus(t, c2)
	if c2.confirm != nil || c2.getAsk != nil || !c2.isErr {
		t.Fatalf("unreadable: confirm %v getAsk %v isErr %v", c2.confirm, c2.getAsk, c2.isErr)
	}
	noEscape(t, "status", c2.status+c2.View().Content)
}

// A late answer of the row's lookup after the repository's screen was entered is dropped.
func TestAttackRowLookLateAnswerDropped(t *testing.T) {
	t.Parallel()
	f := &fakeRepoReg{}
	var ran []string
	c := missingRowModel(t, f, &ran)
	c.Update(rowLookMsg{key: "acme/web", Reply: late.Of(c.ticket()+1, rowLook{gh: "acme/web", plan: &getPlan{row: true}})})
	if c.getAsk != nil {
		t.Fatal("an answer of another generation was taken")
	}
}

// Without a searcher (no gh/ghq wire) the row says it cannot, and the register key opens
// the folder tab only.
func TestAttackNoReposOpensFolderTab(t *testing.T) {
	t.Parallel()
	c := newCrossAll(t.Context(), CrossOptions{Poll: -1, Auto: -1, PlannedPoll: -1})
	c.reg.ok = true
	giveView(c, regRead{reg: app.Registration{Repos: []app.RegisteredRepo{
		{Key: "acme/web", Name: "web", GitHub: "acme/web", Form: app.FormMissing}}}})
	enterOnStatus(t, c)
	if c.getAsk != nil || c.confirm != nil || c.status == "" {
		t.Fatalf("getAsk %v confirm %v status %q", c.getAsk, c.confirm, c.status)
	}
}

// 80x24 with many long names: the list, the filter, the confirmation of many, the choice of
// places never overflow.
func TestAttackRegisterScreensFit80x24Long(t *testing.T) {
	t.Parallel()
	var repos []readmodel.OwnerRepo
	for i := range 60 {
		repos = append(repos, readmodel.OwnerRepo{GitHub: termsafe.VisibleText(fmt.Sprintf("acme/%s-%d", strings.Repeat("long-name", 8), i))})
	}
	f := &fakeRepoReg{repos: repos}
	var ran []string
	c := regModel(f, &ran, nil)
	c.width, c.height = 80, 24
	check := func(name string) {
		t.Helper()
		lines := strings.Split(c.render(), "\n")
		if len(lines) > 24 {
			t.Errorf("%s: %d lines", name, len(lines))
		}
		for _, l := range lines {
			if w := ansi.StringWidth(l); w > 80 {
				t.Errorf("%s: a line of %d columns: %q", name, w, ansi.Strip(l))
			}
		}
	}
	typeKeys(c, "a")
	check("input")
	typeText(c, "acme")
	typeKeys(c, "enter")
	check("list")
	for range 30 {
		typeKeys(c, " ", "j")
	}
	check("list scrolled")
	typeKeys(c, "/")
	typeText(c, "long")
	check("filter")
	typeKeys(c, "enter")
	typeKeys(c, "enter")
	if c.getAsk == nil {
		t.Fatalf("no confirmation:\n%s", c.View().Content)
	}
	check("confirmation of 30")
	typeKeys(c, "n")
	check("after n")
	c.width, c.height = 20, 8
	check2 := func() {
		for _, l := range strings.Split(c.render(), "\n") {
			if w := ansi.StringWidth(l); w > 20 {
				t.Errorf("narrow: a line of %d columns", w)
			}
		}
	}
	check2()
}

// A narrow, short terminal does not panic on any screen of the tab.
func TestAttackRegisterTinyTerminalNoPanic(t *testing.T) {
	t.Parallel()
	var ran []string
	c, _ := chooseMissing(t, &ran, nil, nil)
	for _, wh := range [][2]int{{0, 0}, {1, 1}, {10, 3}, {200, 2}} {
		c.width, c.height = wh[0], wh[1]
		_ = c.render()
	}
	typeKeys(c, "n")
	for _, wh := range [][2]int{{0, 0}, {1, 1}, {10, 3}} {
		c.width, c.height = wh[0], wh[1]
		_ = c.render()
	}
	typeKeys(c, "i")
	_ = c.render()
	_ = tea.Quit
}
