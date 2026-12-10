package outbox

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/i18n"
)

// The Asana task's link (openspec/changes/archive/2026-12-05-asana-task-linkdesign.md 3〜5 章).

func TestTaskGID(t *testing.T) {
	for _, tc := range []struct {
		in       string
		gid, why string
	}{
		{`{"task": "1203455468597469"}`, "1203455468597469", ""},
		{`{"project": "新居", "section": "家具", "task": "12"}`, "12", ""},
		{` {"task": " 12 "} ` + "\n", "12", ""},
		{`{"project": "p"}`, "", ""},
		{`{"task": ""}`, "", ""},
		{`{"task": "   "}`, "", ""},
		{`{}`, "", ""},
		{`{"task": "https://evil.example/1"}`, "", TaskBadGID.In(i18n.Ja)},
		{`{"task": "12a"}`, "", TaskBadGID.In(i18n.Ja)},
		{`{"task": "-12"}`, "", TaskBadGID.In(i18n.Ja)},
		{`{"task": "١٢"}`, "", TaskBadGID.In(i18n.Ja)}, // digits of another script
		{`{"task": "` + strings.Repeat("1", 33) + `"}`, "", TaskBadGID.In(i18n.Ja)},
		{`{"task": "` + strings.Repeat("1", 32) + `"}`, strings.Repeat("1", 32), ""},
		{`{"task": 12}`, "", TaskBadForm.In(i18n.Ja)},
		{`{"task": "12", "url": "https://evil.example"}`, "", TaskBadForm.In(i18n.Ja)},
		{`{"task": "12"} {"task": "13"}`, "", TaskBadForm.In(i18n.Ja)},
		{`{"task": "12"} x`, "", TaskBadForm.In(i18n.Ja)},
		{`["12"]`, "", TaskBadForm.In(i18n.Ja)},
		{`{"task": "12"`, "", TaskBadForm.In(i18n.Ja)},
		{"\xef\xbb\xbf" + `{"task": "12"}`, "", TaskBadForm.In(i18n.Ja)},
		{"{\"task\": \"12\"}\x00", "", TaskBadForm.In(i18n.Ja)},
		{"{\"task\": \"1\xff\"}", "", TaskBadForm.In(i18n.Ja)},
		{``, "", TaskBadForm.In(i18n.Ja)},
		{`{"task": "12", "task": "13"}`, "13", ""},
	} {
		gid, why := TaskGID([]byte(tc.in))
		if gid != tc.gid || why != tc.why {
			t.Errorf("TaskGID(%q) = %q, %q; want %q, %q", tc.in, gid, why, tc.gid, tc.why)
		}
	}
	if gid, why := TaskGID([]byte(`{"task": "1"}` + strings.Repeat(" ", MaxTaskFile))); gid != "" || why != TaskBadForm.In(i18n.Ja) {
		t.Errorf("over the bound = %q, %q", gid, why)
	}
}

func TestTaskLinkForms(t *testing.T) {
	if TaskURL("12") != "https://app.asana.com/0/0/12" || !ValidTaskLink("https://app.asana.com/0/0/12") {
		t.Error("TaskURL")
	}
	for _, bad := range []string{"", "https://app.asana.com/0/0/", "https://app.asana.com/0/0/12x", "http://app.asana.com/0/0/12",
		"https://evil.example/0/0/12", "https://app.asana.com/0/0/12/f", "https://app.asana.com/0/0/12\n"} {
		if ValidTaskLink(bad) {
			t.Errorf("ValidTaskLink(%q)", bad)
		}
	}
	for _, lang := range []struct {
		l      i18n.Lang
		prefix string
	}{
		{i18n.En, "Asana: "},
		{i18n.Ja, "Asana のタスク: "},
	} {
		for _, tc := range []struct{ body, want string }{
			{"本文", "本文\n\n" + lang.prefix + "L"},
			{"本文\n\n \t", "本文\n\n" + lang.prefix + "L"},
			{"", lang.prefix + "L"},
			{"\n\n", lang.prefix + "L"},
		} {
			if got := WithTaskLink(lang.l, tc.body, "L"); got != tc.want {
				t.Errorf("%v: WithTaskLink(%q) = %q, want %q", lang.l, tc.body, got, tc.want)
			}
		}
		if WithTaskLink(lang.l, "本文  ", "") != "本文  " {
			t.Errorf("%v: no link changed the body", lang.l)
		}
		// The marker stays the last.
		if got := WithMarker(WithTaskLink(lang.l, "本文", "L"), strings.Repeat("a", TokenLen)); !strings.HasPrefix(got, "本文\n\n"+lang.prefix+"L\n\n<!-- yugao:op=") {
			t.Errorf("%v: with the marker = %q", lang.l, got)
		}
	}
}

func TestHasTask(t *testing.T) {
	for _, tc := range []struct {
		body string
		want bool
	}{
		{"https://app.asana.com/0/123/456", true},
		{"https://app.asana.com/0/0/456/f", true},
		{"see https://app.asana.com/1/9/task/456 and", true},
		{"https://app.asana.com/1/9/project/8/task/456", true},
		{"https://app.asana.com/0/123/4567", false},
		{"https://app.asana.com/0/123/1456", false},
		{"https://app.asana.com/0/456/789", false},
		{"456", false},
		{"https://app.asana.com/1/9/task/4567", false},
	} {
		if got := HasTask(tc.body, "456"); got != tc.want {
			t.Errorf("HasTask(%q) = %v", tc.body, got)
		}
	}
}

// An approval with a link TaskURL does not make is refused.
func TestNewApprovalRefusesABadTaskLink(t *testing.T) {
	for _, link := range []string{"https://evil.example/0/0/1", "https://app.asana.com/0/0/1x", "javascript:alert(1)"} {
		a := Approval{By: "user:tui", Token: strings.Repeat("a", TokenLen), Values: Fingerprint{HeadBranch: "feat/x", BaseBranch: "main", TaskLink: link}}
		if _, err := NewApproval(a); err != ErrBadTaskLink {
			t.Errorf("%q: %v", link, err)
		}
	}
	a := Approval{By: "user:tui", Token: strings.Repeat("a", TokenLen), Values: Fingerprint{HeadBranch: "feat/x", BaseBranch: "main", TaskLink: TaskURL("12")}}
	ops, err := NewApproval(a)
	if err != nil || ops[1].Create.TaskLink != TaskURL("12") || Approved(ops).TaskLink != TaskURL("12") {
		t.Errorf("ops = %+v, %v", ops, err)
	}
}

// Without a link, the digest is what it was before there was one, and the create's payload
// (signed as it is) has no task_link.
func TestTaskLinkKeepsTheOldApprovals(t *testing.T) {
	f := Fingerprint{Owner: "o", Name: "n", PushURL: "u", BaseBranch: "main", BaseOID: "b", HeadBranch: "h", HeadOID: "c",
		Title: "t", Body: "b", Draft: true, ViewerID: "v", PushRuns: "r"}
	old, _ := json.Marshal([]any{"publish_pr", "o", "n", "u", "main", "b", "h", "c", "t", "b", true, "v", "r"})
	sum := sha256.Sum256(old)
	if f.Digest() != hex.EncodeToString(sum[:]) {
		t.Error("the digest without a link changed")
	}
	with := f
	with.TaskLink = TaskURL("1")
	if with.Digest() == f.Digest() {
		t.Error("the link is not in the digest")
	}
	if ch := Changes(f, with); len(ch) != 1 || ch[0] != "Asana のタスク" {
		t.Errorf("changes = %v", ch)
	}
	b, _ := json.Marshal(CreatePayload{Title: "t"})
	if strings.Contains(string(b), "task_link") || strings.Contains(string(b), "lang") {
		t.Errorf("payload = %s", b)
	}
	b, _ = json.Marshal(CreatePayload{Title: "t", TaskLink: TaskURL("1")})
	if !strings.Contains(string(b), `"task_link":"https://app.asana.com/0/0/1"`) {
		t.Errorf("payload = %s", b)
	}
	withLang := f
	withLang.Lang = "ja"
	if withLang.Digest() == f.Digest() || withLang.Digest() == with.Digest() {
		t.Error("the language is not in the digest")
	}
	if ch := Changes(f, withLang); len(ch) != 1 || ch[0] != "本文の言語" {
		t.Errorf("changes = %v", ch)
	}
	if ch := ChangesIn(i18n.En, f, withLang); len(ch) != 1 || ch[0] != "language of the body" {
		t.Errorf("changes en = %v", ch)
	}
	b, _ = json.Marshal(CreatePayload{Title: "t", Lang: "ja"})
	if !strings.Contains(string(b), `"lang":"ja"`) {
		t.Errorf("payload ja = %s", b)
	}
}
