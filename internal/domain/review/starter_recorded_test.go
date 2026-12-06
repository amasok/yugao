package review

import "testing"

// StarterRecorded: GitHub's first comment now must be the one recorded as the thread's
// start, or, with none recorded, a line comment yugao posted from a local thread — never a
// reply posted to a GitHub thread (the viewer's reply heading it after the first was
// deleted).
func TestStarterRecorded(t *testing.T) {
	gh := Thread{ID: "th_gh", ChangeID: "chg_1", Origin: OriginGitHub, GH: GHThread{NodeID: "PRRT_1", FirstComment: "PRRC_first"}}
	unrecorded := gh
	unrecorded.GH.FirstComment = ""
	local := Thread{ID: "th_local", ChangeID: "chg_1", Origin: OriginLocal}
	other := Thread{ID: "th_other", ChangeID: "chg_2", Origin: OriginLocal}
	threads := []Thread{gh, local, other}
	replies := []GHReply{
		{ID: "rp_line", ChangeID: "chg_1", ThreadID: "th_local", State: ReplyPosted, PostedNodeID: "PRRC_line"},
		{ID: "rp_reply", ChangeID: "chg_1", ThreadID: "th_gh", State: ReplyPosted, PostedNodeID: "PRRC_reply"},
		{ID: "rp_draft", ChangeID: "chg_1", ThreadID: "th_local", State: ReplyDraft, PostedNodeID: "PRRC_draft"},
		{ID: "rp_other", ChangeID: "chg_2", ThreadID: "th_other", State: ReplyPosted, PostedNodeID: "PRRC_other"},
	}
	for _, tc := range []struct {
		name  string
		t     Thread
		first string
		want  bool
	}{
		{"recorded", gh, "PRRC_first", true},
		{"another than recorded", gh, "PRRC_reply", false},
		{"recorded, yugao's line comment", gh, "PRRC_line", false},
		{"none read", gh, "", false},
		{"unrecorded, yugao's line comment", unrecorded, "PRRC_line", true},
		{"unrecorded, a reply yugao posted", unrecorded, "PRRC_reply", false},
		{"unrecorded, a draft", unrecorded, "PRRC_draft", false},
		{"unrecorded, another change's", unrecorded, "PRRC_other", false},
		{"unrecorded, unknown", unrecorded, "PRRC_x", false},
		{"a local thread", local, "PRRC_line", false},
	} {
		if got := StarterRecorded(tc.t, tc.first, threads, replies); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}
