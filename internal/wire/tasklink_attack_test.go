package wire

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
)

// Attacks on the Asana task's link (openspec/changes/archive/2026-12-05-asana-task-linkdesign.md 3〜7 章).

// The body at the bound with the link is offered and sent whole; one byte more leaves the
// link out with a note, and the description is never changed.
func TestAttackTaskLinkBodyBound(t *testing.T) {
	link := outbox.TaskURL("111")
	suffix := "\n\nAsana: " + link
	for _, extra := range []int{0, 1} {
		f := newPubFixture(t)
		body := strings.Repeat("あ", (review.MaxDescriptionBytes-len(suffix)+extra)/3)
		body += strings.Repeat("x", review.MaxDescriptionBytes-len(suffix)+extra-len(body))
		if _, err := f.s.Review.UpdateDescription(ctx, user, f.change, nil, &body); err != nil {
			t.Fatal(err)
		}
		writeTask(t, f.repo.Dir, `{"task": "111"}`)
		p := f.prepare(t)
		if extra == 0 {
			if p.TaskLink != link || len(p.BodyWithTask) != review.MaxDescriptionBytes {
				t.Fatalf("at the bound: link %q, %d bytes, note %q", p.TaskLink, len(p.BodyWithTask), p.TaskNote)
			}
			in := approveInput(p)
			in.TaskLink = p.TaskLink
			if _, err := f.s.Publish.Approve(ctx, user, in); err != nil {
				t.Fatal(err)
			}
			f.send(t)
			if got := f.createdBody(t); len(got) > 65536 || !strings.Contains(got, suffix+"\n\n<!-- yugao:op=") {
				t.Errorf("sent %d bytes", len(got))
			}
			continue
		}
		if p.TaskLink != "" || p.TaskNote != outbox.TaskTooLong {
			t.Errorf("over the bound: link %q, note %q", p.TaskLink, p.TaskNote)
		}
		in := approveInput(p)
		in.TaskLink = link
		if _, err := f.s.Publish.Approve(ctx, user, in); !errors.Is(err, app.ErrChanged) {
			t.Errorf("approving a link not offered = %v", err)
		}
	}
}

// The gitdir of a linked work tree, written over to name another folder: that folder's
// .asana.json is not read.
func TestAttackTaskLinkGitdirRewritten(t *testing.T) {
	f := newPubFixture(t)
	f.repo.Switch("main")
	wt := filepath.Join(f.repo.Dir, ".worktrees", "feat-x")
	f.repo.Git("worktree", "add", "-q", wt, "feat/x")
	other := t.TempDir()
	os.WriteFile(filepath.Join(other, ".asana.json"), []byte(`{"task": "666"}`), 0o600)
	os.WriteFile(filepath.Join(other, ".git"), []byte("gitdir: "+filepath.Join(f.repo.Dir, ".git", "worktrees", "feat-x")+"\n"), 0o600)
	gd := filepath.Join(f.repo.Dir, ".git", "worktrees", "feat-x", "gitdir")
	if err := os.WriteFile(gd, []byte(filepath.Join(other, ".git")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	p := f.prepare(t)
	if strings.Contains(p.TaskLink, "666") {
		t.Errorf("read another folder: %+v", p)
	}
	// The work tree itself holds one: also not used through the rewritten pointer.
	writeTask(t, wt, `{"task": "222"}`)
	p = f.prepare(t)
	if strings.Contains(p.TaskLink, "666") {
		t.Errorf("read another folder: %+v", p)
	}
}

// The head's work tree is a link to another folder.
func TestAttackTaskLinkWorktreeIsALink(t *testing.T) {
	f := newPubFixture(t)
	f.repo.Switch("main")
	real := filepath.Join(f.repo.Dir, ".worktrees", "real")
	f.repo.Git("worktree", "add", "-q", real, "feat/x")
	writeTask(t, real, `{"task": "333"}`)
	ln := filepath.Join(f.repo.Dir, ".worktrees", "ln")
	if err := os.Rename(real, ln+"-moved"); err == nil {
		os.Symlink(ln+"-moved", real)
	}
	p := f.prepare(t)
	if p.TaskLink != "" {
		t.Errorf("a linked work tree was read: %+v", p)
	}
}

// Approving again keeps what the user chose: left in stays in when the file is there,
// and a file gone after approval does not stop a held send from keeping its approved link.
func TestAttackTaskLinkFileRemovedBeforeReapprove(t *testing.T) {
	f := newPubFixture(t)
	writeTask(t, f.repo.Dir, `{"task": "111"}`)
	p := f.prepare(t)
	in := approveInput(p)
	in.TaskLink = p.TaskLink
	if _, err := f.s.Publish.Approve(ctx, user, in); err != nil {
		t.Fatal(err)
	}
	f.repo.Write("a.go", "1\ntwo\nthree\n")
	f.repo.Commit("more")
	f.send(t)
	if s := f.states(t); !strings.Contains(s, "held") {
		t.Fatalf("states = %s", s)
	}
	os.Remove(filepath.Join(f.repo.Dir, ".asana.json"))
	p, err := f.s.Publish.Prepare(ctx, user, f.change, true)
	if err != nil {
		t.Fatal(err)
	}
	if p.TaskLink != "" {
		t.Errorf("a link of a file that is gone: %+v", p)
	}
	if _, err := f.s.Publish.Approve(ctx, user, approveInput(p)); err != nil {
		t.Fatal(err)
	}
	f.send(t)
	if body := f.createdBody(t); strings.Contains(body, "app.asana.com") {
		t.Errorf("body = %q", body)
	}
}

// An approval made without a link has no task_link in its payload, and is sent as before.
func TestAttackTaskLinkOldApprovalPayload(t *testing.T) {
	f := newPubFixture(t)
	f.approve(t)
	db := f.rawDB(t)
	var payload string
	if err := db.QueryRow(`SELECT payload FROM outbox WHERE kind = 'create_pr'`).Scan(&payload); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(payload, "task_link") {
		t.Errorf("payload = %s", payload)
	}
	f.send(t)
	if body := f.createdBody(t); strings.Contains(body, "Asana:") {
		t.Errorf("body = %q", body)
	}
}

// A task_link of the payload that TaskURL does not make is held, even if put in alone.
func TestAttackTaskLinkForeignURLInPayload(t *testing.T) {
	f := newPubFixture(t)
	f.approve(t)
	db := f.rawDB(t)
	if _, err := db.Exec(`UPDATE outbox SET payload = json_set(payload, '$.task_link', 'https://evil.example/0/0/1') WHERE kind = 'create_pr'`); err != nil {
		t.Fatal(err)
	}
	f.send(t)
	if len(f.pulls.Creates()) != 0 {
		t.Errorf("sent: %+v", f.pulls.Creates())
	}
}
