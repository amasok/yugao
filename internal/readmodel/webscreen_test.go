package readmodel

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/termsafe"
)

// The fields of kind fieldWeb (openspec/changes/archive/2026-12-07-web-approval design.md 6.1) are what
// `yugao web` adds in WebScreen.GitHub: each one set alone reaches it, and approval show
// still does not print it.
func TestWebScreenShowsTheWebFields(t *testing.T) {
	const mark = "WEBMARK"
	for _, base := range []any{RespondPreview{}, MergePreview{}, ReviewPreview{}} {
		typ := reflect.TypeOf(base)
		for name, kind := range previewFields[typ.Name()] {
			if kind != fieldWeb {
				continue
			}
			v := reflect.New(typ).Elem()
			f := v.FieldByName(name)
			switch f.Kind() {
			case reflect.String:
				f.SetString(mark)
			case reflect.Int:
				f.SetInt(7)
			case reflect.Slice:
				s := reflect.MakeSlice(f.Type(), 1, 1) // of strings, or of termsafe.Texts
				s.Index(0).SetString(mark)
				f.Set(s)
			case reflect.Pointer:
				f.Set(reflect.ValueOf(&RespondPending{CommitOID: mark, Comments: 7}))
			default:
				t.Fatalf("%s.%s: kind %s", typ.Name(), name, f.Kind())
			}
			in := ApprovalScreenIn{Kind: ScreenRespond}
			switch pv := v.Interface().(type) {
			case RespondPreview:
				in.Respond = &pv
			case MergePreview:
				in.Kind, in.Merge = ScreenMerge, &pv
			case ReviewPreview:
				in.Kind, in.Review = ScreenReview, &pv
			}
			w := WebScreenOf(in, nil)
			if w.GitHub == nil {
				t.Fatalf("%s.%s: no github", typ.Name(), name)
			}
			g, _ := json.Marshal(w.GitHub)
			if !strings.Contains(string(g), mark) && !strings.Contains(string(g), ":7") {
				t.Errorf("%s.%s: not in github: %s", typ.Name(), name, g)
			}
			a, _ := json.Marshal(ApprovalOf(approvalAt, mine(), []ApprovalScreenIn{in}, nil, nil, ApprovalSchemaVersion))
			if strings.Contains(string(a), mark) || strings.Contains(string(a), `"unshown"`) ||
				strings.Contains(string(a), `"comments":7`) {
				t.Errorf("%s.%s: approval show prints it: %s", typ.Name(), name, a)
			}
		}
	}
}

// A screen that does not open has no GitHub values, nor any of its contents.
func TestWebScreenNotOpening(t *testing.T) {
	w := WebScreenOf(ApprovalScreenIn{Kind: ScreenMerge, WhyNot: []string{"保留があります"},
		Merge: &MergePreview{Mergeable: "MERGEABLE"}}, nil)
	if w.Opens || w.GitHub != nil || len(w.WhyNot) != 1 {
		t.Errorf("screen = %+v", w)
	}
}

// The GitHub values are washed as the rest of the screen: no control characters.
func TestWebScreenWashesGitHubValues(t *testing.T) {
	w := WebScreenOf(ApprovalScreenIn{Kind: ScreenMerge, Merge: &MergePreview{Approvers: []termsafe.Text{"oc\x1b[31mto"},
		FailedChecks: []termsafe.Text{"ci\x07"}, Head: "feat/\x1bx"}}, nil)
	b, _ := json.Marshal(w)
	if strings.Contains(string(b), `\u001b`) || strings.Contains(string(b), `\u0007`) {
		t.Errorf("not washed: %s", b)
	}
}

// recorded.approved_by is the store's approved_by when it is the user (the TUI's or the
// browser's), else "?" (design.md 7 章).
func TestApprovalRecordedApprovedBy(t *testing.T) {
	for by, want := range map[actor.Actor]string{actor.UserTUI: "user:tui", actor.UserWeb: "user:web",
		actor.AgentCLI: "?", "user:evil": "?", "": "?"} {
		ops := []outbox.Op{{Seq: 1, Kind: outbox.KindMerge, ApprovalKind: outbox.ApprovalMerge, State: outbox.Pending,
			Digest: strings.Repeat("1", 64), ApprovedBy: by, ApprovedAt: approvalAt}}
		a := ApprovalOf(approvalAt, mine(), nil, nil, ops, ApprovalSchemaVersion)
		if a.Recorded == nil || a.Recorded.ApprovedBy != want {
			t.Errorf("%q: recorded = %+v, want %q", by, a.Recorded, want)
		}
		b, _ := json.Marshal(a)
		if !strings.Contains(string(b), `"approved_by":"`+want+`"`) {
			t.Errorf("%q: %s", by, b)
		}
	}
}
