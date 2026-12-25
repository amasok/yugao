//go:build unix

package wire

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/chromehost"
	"github.com/amasok/yugao/internal/chromeinstall"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/readmodel"
)

// browserVar runs TestChromeBrowser: it needs node, npm ci and a Chrome for Testing
// (.github/workflows/chrome.yml).
const browserVar = "YUGAO_CHROME_TEST"

// The whole way in a browser (openspec/changes/chrome-ask tasks 3): what `yugao chrome
// install` puts in place, in Chrome for Testing, with the real host, store and git. A talk
// begun in the TUI is read in the side panel and gone on with, the agent hears it, and its
// answer changes the panel and the icon. Then it is under its line in GitHub's page (a made up
// one), and once it is resolved another is begun there with the flower. Chrome finds the host
// in the test's own profile.
func TestChromeBrowser(t *testing.T) {
	t.Parallel()
	if os.Getenv(browserVar) == "" {
		t.Skip(browserVar + " is not set")
	}
	f := newChromeFix(t)
	asked := len(f.fake.Queries())
	begun, _, err := f.s.Review.StartThread(ctx, user, app.CommentInput{Change: string(f.change.ID), Path: "b.go", Side: "RIGHT", Line: 1, Body: "なぜ parser だけ?"})
	if err != nil {
		t.Fatal(err)
	}

	bin := filepath.Join(t.TempDir(), "yugao")
	if out, err := exec.Command("go", "build", "-o", bin, "../../cmd/yugao").CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	version, err := exec.Command(bin, "version").Output()
	if err != nil {
		t.Fatal(err)
	}
	plan, err := chromeinstall.NewPlan(chromeinstall.Options{Env: tenv(t), GOOS: runtime.GOOS, Executable: bin, Origin: chromehost.Origin,
		Version: strings.TrimPrefix(strings.TrimSpace(string(version)), "yugao version "),
		Inside:  func(string) bool { return false }, Temporary: func(string) bool { return false }})
	if err != nil {
		t.Fatal(err)
	}
	if home := env.Get(tenv(t), "HOME"); !strings.HasPrefix(plan.JSON, home+"/") {
		t.Fatalf("the JSON goes to %s", plan.JSON)
	}
	if err := plan.Install(); err != nil {
		t.Fatal(err)
	}

	mcp, err := OpenMCP(ctx, f.repo.Dir, WithEnv(tenv(t)))
	if err != nil {
		t.Fatal(err)
	}
	defer mcp.Close()
	me := actor.AgentMCP("claude-code")
	type heard struct {
		ms  readmodel.Messages
		err error
	}
	got := make(chan heard, 1)

	cmd := exec.Command("node", "../chromeinstall/testdata/browser/real.mjs", plan.Extension, plan.Host, string(begun.ID))
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	stop := time.AfterFunc(3*time.Minute, func() { cmd.Process.Kill() })
	defer stop.Stop()
	// The browser's side asks for what the agent does, one line each, and is told when it is
	// done.
	lines := bufio.NewScanner(out)
	done := map[string]bool{}
	for lines.Scan() {
		switch do := lines.Text(); do {
		case "watch":
			ms, err := mcp.Agent().Query.ThreadMessages(ctx, me, string(f.change.ID), "", "")
			if err != nil {
				t.Error(err)
				break
			}
			last := ms.Messages[len(ms.Messages)-1].ID
			go func() {
				ms, err := mcp.Agent().Query.WaitThreadMessages(ctx, me, string(f.change.ID), "", last, time.Minute)
				got <- heard{ms, err}
			}()
		case "heard":
			h := <-got
			if h.err != nil || len(h.ms.Messages) != 1 {
				t.Errorf("the agent heard %+v %v", h.ms, h.err)
				break
			}
			if m := h.ms.Messages[0]; m.Body != "続けて聞きます" || m.Author != "user:chrome" || m.Thread != string(begun.ID) {
				t.Errorf("the agent heard %+v", m)
			}
		case "answer":
			if _, err := mcp.Agent().Review.Say(ctx, me, app.SayInput{Change: string(f.change.ID), Thread: string(begun.ID), Body: "1 行だから\n<b>です</b>"}); err != nil {
				t.Error(err)
			}
		case "resolve":
			if _, err := f.s.Review.Resolve(ctx, user, string(begun.ID)); err != nil {
				t.Error(err)
			}
		case "resolve the last":
			ms, err := f.s.Query.Messages(ctx, user, string(f.change.ID), "")
			if err != nil || len(ms.Messages) == 0 {
				t.Errorf("the talks = %+v %v", ms.Messages, err)
				break
			}
			if _, err := f.s.Review.Resolve(ctx, user, ms.Messages[len(ms.Messages)-1].Thread); err != nil {
				t.Error(err)
			}
		default:
			t.Log(do)
			continue
		}
		done[lines.Text()] = true
		if _, err := io.WriteString(in, "done\n"); err != nil {
			break
		}
	}
	if err := cmd.Wait(); err != nil {
		t.Fatalf("real.mjs: %v", err)
	}
	if len(done) != 5 {
		t.Errorf("done: %v", done)
	}
	ms, err := f.s.Query.Messages(ctx, user, string(f.change.ID), "")
	if err != nil || len(ms.Messages) != 6 {
		b, _ := json.Marshal(ms.Messages)
		t.Fatalf("the talks = %s %v", b, err)
	}
	// The one asked with the flower is a thread of its own, on the line.
	last := ms.Messages[3]
	if last.Body != "花からの質問" || last.Author != "user:chrome" || last.Thread == "" || last.Thread == string(begun.ID) {
		t.Errorf("the question = %+v", last)
	}
	// The line chosen in the panel had that talk: gone on with. Once it was resolved, the same
	// line chosen again began a third thread, with no line of the page read.
	on, fresh := ms.Messages[4], ms.Messages[5]
	if on.Body != "パネルで続ける" || on.Author != "user:chrome" || on.Thread != last.Thread {
		t.Errorf("the word in the panel = %+v", on)
	}
	if fresh.Body != "パネルからの質問" || fresh.Author != "user:chrome" || fresh.Thread == "" || fresh.Thread == last.Thread || fresh.Thread == string(begun.ID) {
		t.Errorf("the question in the panel = %+v", fresh)
	}
	if n := len(f.fake.Queries()); n != asked {
		t.Errorf("GitHub was asked %d times", n-asked)
	}
}
