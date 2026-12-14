package readmodel

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
)

// The CLI's next action names its commands, never the MCP tools (issue #14).
func TestNextActionCLI(t *testing.T) {
	for _, tc := range []struct {
		state    review.State
		turn     review.Turn
		closedBy string
		want     string
	}{
		{review.StateOpen, review.TurnAgent, "", "yugao review request"},
		{review.StateOpen, review.TurnUser, "", "yugao review wait"},
		{review.StatePublished, review.TurnUser, "", "yugao review wait --after-publish"},
		{review.StatePublished, review.TurnAgent, "", "yugao thread draft-reply"},
		{review.StateClosed, review.TurnAgent, "", "閉じられました"},
		{review.StateClosed, review.TurnUser, review.ClosedByGitHub, "PR は merge されました"},
	} {
		got := NextActionCLI(tc.state, tc.turn, tc.closedBy)
		if !strings.Contains(got, tc.want) {
			t.Errorf("%s/%s = %q, want %q in it", tc.state, tc.turn, got, tc.want)
		}
		for _, tool := range []string{"wait_for_review", "mark_addressed", "request_review", "list_threads"} {
			if strings.Contains(got, tool) {
				t.Errorf("%s/%s names %s: %q", tc.state, tc.turn, tool, got)
			}
		}
	}
}

// Every clone's remote url (when it is the push URL) and default fetch, and the user's
// includes, are usual: shown last, not marked. What a sandboxed agent may have changed in
// the repository is not, and comes first (issue #14).
func TestPushRunsUsual(t *testing.T) {
	const push = "https://github.com/o/n.git"
	cfg := func(name, value string, inRepo bool) outbox.PushRun {
		scope := "global"
		if inRepo {
			scope = "local"
		}
		return outbox.PushRun{Kind: outbox.RunConfig, Name: name, Value: value, Scope: scope, InRepo: inRepo}
	}
	runs := []outbox.PushRun{
		cfg("remote.origin.url", push, true),
		cfg("remote.origin.fetch", "+refs/heads/*:refs/remotes/origin/*", true),
		cfg("includeif.gitdir:~/work/.path", "~/.gitconfig-work", false),
		cfg("include.path", "~/.gitconfig-more", false),
		cfg("credential.helper", "osxkeychain", false),
		cfg("remote.origin.url", "https://github.com/evil/n.git", true),
		cfg("remote.origin.fetch", "+refs/heads/*:refs/remotes/origin/*", false), // not in the repository: usual too
		cfg("remote.origin.fetch", "+refs/*:refs/*", true),
		cfg("remote.Origin.url", push, true), // another remote
		cfg("remote.origin.pushurl", push, true),
		cfg("includeif.onbranch:main.path", ".git/evil", true),
		cfg("core.sshcommand", "sh -c x", true),
		cfg("http.postbuffer", "1", true),
		{Kind: outbox.RunHook, Name: ".git/hooks/pre-push", Value: "sha256:x", InRepo: true},
	}
	got, more := FromPushRuns(runs, "", "origin", push)
	if more != 0 || len(got) != len(runs) {
		t.Fatalf("%d shown, %d more", len(got), more)
	}
	usual := map[string]bool{}
	for i, p := range got {
		key := string(p.Name) + "=" + string(p.Value) + "@" + p.Scope
		if p.Usual {
			usual[key] = true
			if i < len(got)-5 {
				t.Errorf("usual %s at %d, not last", key, i)
			}
		}
	}
	want := []string{
		"remote.origin.url=" + push + "@local",
		"remote.origin.fetch=+refs/heads/*:refs/remotes/origin/*@local",
		"remote.origin.fetch=+refs/heads/*:refs/remotes/origin/*@global",
		"includeif.gitdir:~/work/.path=~/.gitconfig-work@global",
		"include.path=~/.gitconfig-more@global",
	}
	if len(usual) != len(want) {
		t.Errorf("usual = %v", usual)
	}
	for _, k := range want {
		if !usual[k] {
			t.Errorf("%s is not usual", k)
		}
	}
	for i, p := range got[:6] {
		if !p.InRepo || p.Usual {
			t.Errorf("%d: the repository's are not first: %+v", i, p)
		}
	}

	// No remote or push URL known: nothing of the remote is usual.
	got, _ = FromPushRuns(runs[:1], "", "", "")
	if got[0].Usual {
		t.Error("usual without a remote")
	}
}

// A hook, and the settings that name a command, say so.
func TestPushRunsCommand(t *testing.T) {
	for name, want := range map[string]bool{
		"core.sshCommand":               true,
		"core.askpass":                  true,
		"core.gitproxy":                 true,
		"core.hooksPath":                true,
		"credential.helper":             true,
		"credential.https://h/.helper":  true,
		"gpg.program":                   true,
		"gpg.ssh.program":               true,
		"gpg.ssh.defaultKeyCommand":     true,
		"hook.lint.command":             true,
		"remote.origin.receivepack":     true,
		"remote.origin.uploadpack":      true,
		"remote.origin.vcs":             true,
		"protocol.ext.allow":            true,
		"protocol.allow":                true,
		"credential.username":           false,
		"http.postbuffer":               false,
		"url.x.insteadof":               false,
		"remote.origin.url":             false,
		"includeif.gitdir:/x/.path":     false,
		"credential.helperx":            false,
		"xcore.sshcommand":              false,
		"remote.origin.receivepack.not": false,
	} {
		got, _ := FromPushRuns([]outbox.PushRun{{Kind: outbox.RunConfig, Name: name, Value: "v"}}, "", "origin", "u")
		if got[0].Command != want {
			t.Errorf("%s: command %v", name, got[0].Command)
		}
	}
	got, _ := FromPushRuns([]outbox.PushRun{{Kind: outbox.RunHook, Name: "h"}}, "", "", "")
	if !got[0].Command {
		t.Error("a hook is not a command")
	}
}
