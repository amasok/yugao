package readmodel

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/termsafe"
)

// What a confirmation screen shows that came from outside is a termsafe.Text
// (openspec/changes/archive/2026-12-25-approval-flow design.md 2.4, docs/design/termsafe-text.md). A field
// of the screens that is a plain string is in the list below, with why it may be one: an
// id, an oid, one of a few words the code decides, or a value that is compared as it is.
// A string field not in the list fails: make it a Text, or say here why it is none.

// Why a field of a screen is a plain string.
const (
	whyID       = "an id (GitHub's node id, or one yugao made)"
	whyOID      = "an oid, a digest or a fingerprint (hex)"
	whyWord     = "one of a few words: the code's, or GitHub's and git's through termsafe (compared as a word)"
	whyCompared = "compared with the store's as it is (Repo, or the row's Label, is what is shown)"
	whySigned   = "what the approval signs, as git has it (Shown is what is shown)"
	whyTaskLink = "yugao's own URL, made of a gid's digits (outbox.TaskURL): what the approval compares"
	whyOwnWords = "yugao's own words only, with nothing from outside in them"
)

// screenStrings are the string fields of the screens and of the types they hold: why,
// the type, and its fields.
var screenStrings = [][3]string{
	{whyID, "PublishPreview", "ChangeID RepoID ViewerID"},
	{whyOID, "PublishPreview", "RemoteOID BaseOID HeadOID UnreviewedOf PushRunsOf"},
	{whyTaskLink, "PublishPreview", "TaskLink"},
	{whyOwnWords, "PublishPreview", "TaskNote"},
	{whyOID, "PublishCommit", "OID"},
	{whyID, "CommitPlan", "Thread"},
	{whyID, "PublishReviewer", "ID"},
	{whyWord, "PublishReviewer", "Source"},
	{whyID, "PublishWith", "NodeID"},
	{whyWord, "StackAdvice", "Choice"}, // one of three (review.StackProposal.Valid)
	{whyWord, "AutoFollow", "Kind"},
	{whyWord, "PushRun", "Kind Scope"}, // Scope is git's word for where a setting is set

	{whyID, "MergePreview", "ChangeID PRNodeID ViewerID"},
	{whyCompared, "MergePreview", "Owner Name"},
	{whyOID, "MergePreview", "HeadOID"},
	{whyWord, "MergePreview", "ReviewDecision ChecksState MergeState Mergeable Methods Method"},
	{whyID, "MergeStackLayer", "ChangeID PRNodeID"},
	{whyOID, "MergeStackLayer", "HeadOID"},
	{whyWord, "MergeStackLayer", "ReviewDecision ChecksState"},
	{whyWord, "CleanupItem", "Step"},
	{whySigned, "CleanupItem", "Path Branch"},

	{whyID, "EditPreview", "ChangeID PRNodeID ViewerID"},
	{whyCompared, "EditPreview", "Owner Name"},
	{whyWord, "EditPreview", "ProposerKind"},
	{whyWord, "EditLine", "Op"},

	{whyID, "LinkPreview", "ChangeID PRNodeID ViewerID"},
	{whyOID, "LinkPreview", "HeadOID ProposedOID Fingerprint"},

	{whyID, "FFPreview", "ChangeID"},
	{whyOID, "FFPreview", "LocalOID RemoteOID"},
	{whyOID, "FFCommit", "OID"},
	{whyWord, "FFRun", "Use"},
	{whyWord, "FFGuide", "Reason"},

	{whyID, "RespondPreview", "ChangeID PRNodeID ViewerID"},
	{whyCompared, "RespondPreview", "Owner Name"},
	{whyOID, "RespondPreview", "LocalOID GitHubOID UnreviewedOf PushRunsOf"},
	{whyWord, "RespondPreview", "SendMode"},
	{whyID, "RespondFix", "Request"},
	{whyOID, "RespondFix", "OID HeadOID"},
	{whyWord, "FixFile", "Status"}, // git's letter for what became of the file
	{whyWord, "FixWarn", "Why"},
	{whyID, "RespondPending", "NodeID"},
	{whyOID, "RespondPending", "CommitOID"},
	{whyID, "RespondItem", "NodeID"},
	{whyWord, "RespondItem", "Kind"},
	{whyID, "RespondReviewer", "ID"},
	{whyWord, "RespondReviewer", "State Source"},

	{whyID, "ReviewPreview", "ChangeID PRNodeID ViewerID WithdrawnTold"},
	{whyCompared, "ReviewPreview", "Owner Name"},
	{whyOID, "ReviewPreview", "HeadOID"},
	{whyWord, "ReviewPreview", "Event SendMode OldBody"},
	{whyOwnWords, "ReviewPreview", "ApproveProposalRefused"},
	{whyWord, "ReviewProposalView", "Event SendMode"},
	{whyCompared, "ReviewItem", "Path"}, // and looked up in the diff
	{whyWord, "ReviewItem", "Side"},
	{whyID, "SendItem", "ThreadID ReplyID"},
	{whyWord, "SendItem", "AuthorKind"},
	{whyID, "WithdrawSuggestion", "ID ThreadID Request"},
	{whyOID, "WithdrawSuggestion", "Head SuggestedHead"},
}

// foreignTypes are the structs of other packages the screens hold. They are not walked:
// what the approval runs with or signs (the domain's values, never shown as they are),
// and a time.
var foreignTypes = []string{
	"github.com/amasok/yugao/internal/domain/outbox.CleanupBase",
	"github.com/amasok/yugao/internal/domain/outbox.FFRequest",
	"github.com/amasok/yugao/internal/domain/review.IgnoredFiles",
	"time.Time",
}

// stringFields walks ty (a struct of this package) and the structs of this package it
// holds (through pointers, slices and maps), and puts in fields those whose type is a
// string that is not a termsafe.Text, by "Type.Field" (an interface too: it may hold
// one), and in foreign the structs of other packages it met.
func stringFields(ty reflect.Type, seen map[reflect.Type]bool, fields, foreign map[string]bool) {
	if seen[ty] {
		return
	}
	seen[ty] = true
	text := reflect.TypeOf(termsafe.Text(""))
	for i := range ty.NumField() {
		f := ty.Field(i)
		ft := f.Type
		if ft.Kind() == reflect.Map && ft.Key() != text && ft.Key().Kind() == reflect.String {
			fields[ty.Name()+"."+f.Name] = true // a map's keys are strings too
		}
		for slices.Contains([]reflect.Kind{reflect.Pointer, reflect.Slice, reflect.Array, reflect.Map}, ft.Kind()) {
			ft = ft.Elem()
		}
		switch {
		case ft == text:
		case ft.Kind() == reflect.String, ft.Kind() == reflect.Interface:
			fields[ty.Name()+"."+f.Name] = true
		case ft.Kind() == reflect.Struct && ft.PkgPath() == ty.PkgPath():
			stringFields(ft, seen, fields, foreign)
		case ft.Kind() == reflect.Struct:
			foreign[ft.PkgPath()+"."+ft.Name()] = true
		}
	}
}

func sortedKeys(m map[string]bool) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// Every string field of the six screens and of the fast-forward's is listed with its
// reason, and the list has nothing that is no such field (a field made a Text leaves it).
func TestScreenStringFields(t *testing.T) {
	t.Parallel()
	fields, foreign, seen := map[string]bool{}, map[string]bool{}, map[reflect.Type]bool{}
	for _, s := range []any{PublishPreview{}, RespondPreview{}, MergePreview{}, ReviewPreview{}, EditPreview{}, LinkPreview{}, FFPreview{}} {
		stringFields(reflect.TypeOf(s), seen, fields, foreign)
	}
	listed := map[string]bool{}
	for _, row := range screenStrings {
		for _, f := range strings.Fields(row[2]) {
			name := row[1] + "." + f
			if listed[name] {
				t.Errorf("%s is listed twice", name)
			}
			listed[name] = true
			if !fields[name] {
				t.Errorf("%s is listed (%s), and is no string field of a screen", name, row[0])
			}
		}
	}
	for _, name := range sortedKeys(fields) {
		if !listed[name] {
			t.Errorf("%s is a string with no reason: make it a termsafe.Text, or list it with why it is none", name)
		}
	}
	if got := sortedKeys(foreign); !slices.Equal(got, foreignTypes) {
		t.Errorf("the structs of other packages the screens hold are %q, want %q", got, foreignTypes)
	}
}

// The walk finds a string under a pointer, a slice and a map, a map's string keys, and an
// interface; a Text is none.
func TestStringFieldsWalk(t *testing.T) {
	t.Parallel()
	type inner struct {
		Safe termsafe.Text
		Raw  string
	}
	type outer struct {
		Texts []termsafe.Text
		Names []string
		Ptr   *inner
		ByKey map[string][]inner
		Any   any
		N     int
	}
	fields, foreign := map[string]bool{}, map[string]bool{}
	stringFields(reflect.TypeOf(outer{}), map[reflect.Type]bool{}, fields, foreign)
	if got, want := sortedKeys(fields), []string{"inner.Raw", "outer.Any", "outer.ByKey", "outer.Names"}; !slices.Equal(got, want) {
		t.Errorf("fields = %q, want %q", got, want)
	}
	if len(foreign) != 0 {
		t.Errorf("foreign = %v", foreign)
	}
}
