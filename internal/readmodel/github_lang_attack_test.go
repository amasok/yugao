package readmodel

import (
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/i18n"
)

func TestAttackApprovalRecordedLangNormalization(t *testing.T) {
	badLangs := []string{
		"en",
		"fr",
		"JA",
		"ja\n",
		" ja",
		"ja ",
		"ja\t",
		"\x00",
		strings.Repeat("ja", 5000),
		"ja\x1b[31m",
		strings.Repeat("a", 10000),
	}

	for _, bad := range badLangs {
		for _, ops := range [][]outbox.Op{
			{{Kind: outbox.KindPush}, {Kind: outbox.KindCreatePR, Create: &outbox.CreatePayload{Lang: bad}}},
			{{Kind: outbox.KindReply, ApprovalKind: outbox.ApprovalRespond, Respond: &outbox.RespondPayload{Lang: bad}}},
			{
				{Kind: outbox.KindPush, ApprovalKind: outbox.ApprovalRespond, Respond: &outbox.RespondPayload{Lang: "ja"}},
				{Kind: outbox.KindReply, ApprovalKind: outbox.ApprovalRespond, Respond: &outbox.RespondPayload{Lang: bad}},
			},
		} {
			a := ApprovalOf(approvalAt, mine(), nil, map[string]bool{}, ops, ApprovalSchemaVersion)
			if a.Recorded == nil || a.Recorded.Lang != "?" {
				t.Fatalf("bad=%q: recorded = %+v, want lang \"?\"", bad, a.Recorded)
			}
		}
	}

	cases := []struct {
		name     string
		ops      []outbox.Op
		visible  map[string]bool
		wantLang string
		hasKey   bool
	}{
		{
			name: "publish ja with push and request",
			ops: []outbox.Op{
				{Kind: outbox.KindPush},
				{Kind: outbox.KindCreatePR, Create: &outbox.CreatePayload{Lang: "ja"}},
				{Kind: outbox.KindRequest, Request: &outbox.RequestPayload{Owner: "octo", Name: "hello"}},
			},
			visible:  map[string]bool{},
			wantLang: "ja",
			hasKey:   true,
		},
		{
			name: "publish en with push and request",
			ops: []outbox.Op{
				{Kind: outbox.KindPush},
				{Kind: outbox.KindCreatePR, Create: &outbox.CreatePayload{Lang: ""}},
				{Kind: outbox.KindRequest, Request: &outbox.RequestPayload{Owner: "octo", Name: "hello"}},
			},
			visible:  map[string]bool{},
			wantLang: "",
			hasKey:   false,
		},
		{
			name: "review approval has no lang",
			ops: []outbox.Op{
				{Kind: outbox.KindSubmitReview, ApprovalKind: outbox.ApprovalReview, Review: &outbox.ReviewPayload{}},
			},
			visible:  map[string]bool{},
			wantLang: "",
			hasKey:   false,
		},
		{
			name: "mixed empty then ja",
			ops: []outbox.Op{
				{Kind: outbox.KindPush, ApprovalKind: outbox.ApprovalRespond, Respond: &outbox.RespondPayload{Lang: ""}},
				{Kind: outbox.KindReply, ApprovalKind: outbox.ApprovalRespond, Respond: &outbox.RespondPayload{Lang: "ja"}},
			},
			visible:  map[string]bool{},
			wantLang: "?",
			hasKey:   true,
		},
		{
			name: "hidden op still determines lang",
			ops: []outbox.Op{
				{Kind: outbox.KindReply, Target: "thr_secret", ApprovalKind: outbox.ApprovalRespond, Respond: &outbox.RespondPayload{Lang: "ja"}},
			},
			visible:  map[string]bool{},
			wantLang: "ja",
			hasKey:   true,
		},
		{
			name: "hidden op tampered lang yields question mark",
			ops: []outbox.Op{
				{Kind: outbox.KindReply, Target: "thr_secret", ApprovalKind: outbox.ApprovalRespond, Respond: &outbox.RespondPayload{Lang: "fr"}},
			},
			visible:  map[string]bool{},
			wantLang: "?",
			hasKey:   true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a := ApprovalOf(approvalAt, mine(), nil, tc.visible, tc.ops, ApprovalSchemaVersion)
			if a.Recorded == nil || a.Recorded.Lang != tc.wantLang {
				t.Fatalf("recorded = %+v, want %q", a.Recorded, tc.wantLang)
			}
			b, err := json.Marshal(a.Recorded)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(b), `"lang"`) != tc.hasKey {
				t.Errorf("json = %s, want hasKey=%v", b, tc.hasKey)
			}
		})
	}
}

func TestAttackApprovalOfLangConcurrent(t *testing.T) {
	defer i18n.SetDefault(i18n.Ja)
	var wg sync.WaitGroup
	for g := range 8 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := range 50 {
				var ops []outbox.Op
				want := "ja"
				if (id+i)%3 == 0 {
					ops = []outbox.Op{{Kind: outbox.KindCreatePR, Create: &outbox.CreatePayload{Lang: ""}}}
					want = ""
				} else if (id+i)%3 == 1 {
					ops = []outbox.Op{{Kind: outbox.KindCreatePR, Create: &outbox.CreatePayload{Lang: "ja"}}}
				} else {
					ops = []outbox.Op{{Kind: outbox.KindCreatePR, Create: &outbox.CreatePayload{Lang: "fr"}}}
					want = "?"
				}
				a := ApprovalOf(approvalAt, mine(), nil, map[string]bool{}, ops, ApprovalSchemaVersion)
				if a.Recorded == nil || a.Recorded.Lang != want {
					t.Errorf("got %+v, want %q", a.Recorded, want)
				}
			}
		}(g)
	}
	wg.Wait()
}
