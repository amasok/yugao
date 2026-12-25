package review

import "testing"

// Every field of a thing to send is in its digest, and none can take a part of the next.
func TestSeenDigest(t *testing.T) {
	t.Parallel()
	th := ThreadID("th_01")
	ch := func(a, b string) *SeenChange { return &SeenChange{a, b} }
	items := []SendItem{
		SeenPushItem("o/r", "b", "1", "2"), SeenPushItem("o/r2", "b", "1", "2"), SeenPushItem("o/r", "b2", "1", "2"),
		SeenPushItem("o/r", "b", "", "2"), SeenPushItem("o/r", "b", "1", "3"), SeenPushItem("o/r", "b1", "", "2"),
		SeenPushRunsItem("a"), SeenPushRunsItem("b"),
		SeenPublishItem("o/r", "main", "b", "t", "body"), SeenPublishItem("o/r", "main2", "b", "t", "body"),
		SeenPublishItem("o/r", "main", "b2", "t", "body"), SeenPublishItem("o/r", "main", "b", "t2", "body"),
		SeenPublishItem("o/r", "main", "b", "t", "body2"), SeenPublishItem("o/r", "main", "b", "tb", "ody"),
		SeenEditItem("P", ch("a", "b"), nil), SeenEditItem("P", nil, ch("a", "b")), SeenEditItem("P2", ch("a", "b"), nil),
		SeenEditItem("P", ch("a2", "b"), nil), SeenEditItem("P", ch("a", "b2"), nil), SeenEditItem("P", ch("a", "b"), ch("a", "b")),
		SeenEditItem("P", ch("", ""), nil), SeenEditItem("P", nil, nil),
		SeenReplyItem(th, "N", "x"), SeenReplyItem(th, "N2", "x"), SeenReplyItem(th, "N", "y"), SeenReplyItem("th_02", "N", "x"),
		SeenCommentItem(th, "N", "x"), SeenCommentItem(th, "N", "y"),
		SeenLineItem(th, "N", "a.go", "RIGHT", 1, 2, "x"), SeenLineItem(th, "N", "b.go", "RIGHT", 1, 2, "x"),
		SeenLineItem(th, "N", "a.go", "LEFT", 1, 2, "x"), SeenLineItem(th, "N", "a.go", "RIGHT", 2, 2, "x"),
		SeenLineItem(th, "N", "a.go", "RIGHT", 1, 3, "x"), SeenLineItem(th, "N", "a.go", "RIGHT", 1, 2, "y"),
		SeenReviewItem("P", "x"), SeenReviewItem("P2", "x"), SeenReviewItem("P", "y"),
		SeenVerdictItem("P", ReviewProposal{Event: "APPROVE"}), SeenVerdictItem("P", ReviewProposal{Event: "COMMENT"}),
		SeenVerdictItem("P", ReviewProposal{Event: "APPROVE", SendMode: "pending"}), SeenVerdictItem("P", ReviewProposal{Event: "APPROVE", Reason: "r"}),
		SeenArtifactItem("P", "n", "x", 0, ""), SeenArtifactItem("P", "n", "y", 0, ""), SeenArtifactItem("P", "n", "x", 3, ""),
		SeenArtifactItem("P", "n", "x", 3, "s"), SeenArtifactItem("P2", "n", "x", 0, ""), SeenArtifactItem("P", "n2", "x", 0, ""),
	}
	of := map[string]int{}
	for i, it := range items {
		d := SeenDigest(it)
		if len(d) != 64 {
			t.Errorf("%d: %q", i, d)
		}
		if j, ok := of[d]; ok {
			t.Errorf("%+v and %+v are one", items[j], it)
		}
		of[d] = i
	}
	if SeenDigest(SeenPushItem("O/R", "b", "1", "2")) != SeenDigest(items[0]) {
		t.Error("the repository's case counts")
	}
	if SeenDigest(SeenLineItem(th, "N", "a.go", "RIGHT", 0, 2, "x")) != SeenDigest(SeenLineItem(th, "N", "a.go", "RIGHT", 2, 2, "x")) {
		t.Error("one line is said in two ways")
	}
}

// The signed message changes with the repository, the change, the item and the digest.
func TestSeenMessage(t *testing.T) {
	t.Parallel()
	of := map[string]string{}
	for _, c := range []struct {
		repo string
		s    SendSeen
	}{
		{"o/r", SendSeen{ChangeID: "c1", Item: "push", Digest: "d"}},
		{"o/r2", SendSeen{ChangeID: "c1", Item: "push", Digest: "d"}},
		{"o/r", SendSeen{ChangeID: "c2", Item: "push", Digest: "d"}},
		{"o/r", SendSeen{ChangeID: "c1", Item: "push-runs", Digest: "d"}},
		{"o/r", SendSeen{ChangeID: "c1", Item: "push", Digest: "d2"}},
		{"o/r", SendSeen{ChangeID: "c1p", Item: "ush", Digest: "d"}},
		{"o/r", SendSeen{ChangeID: "c1", Item: "pushd", Digest: ""}},
	} {
		m := string(SeenMessage(c.repo, c.s))
		if other, ok := of[m]; ok {
			t.Errorf("%+v signs as %s", c.s, other)
		}
		of[m] = string(c.s.ChangeID) + string(c.s.Item)
	}
}

func TestSendItemNames(t *testing.T) {
	t.Parallel()
	const id = PrefixThread + "01JZ0000000000000000000001"
	if got, ok := ThreadItemName(id).Thread(); !ok || got != id {
		t.Errorf("thread = %q %v", got, ok)
	}
	if got, ok := ArtifactItemName("a:b").Artifact(); !ok || got != "a:b" {
		t.Errorf("artifact = %q %v", got, ok)
	}
	for _, n := range []SendItemName{SendPush, "", "thread:", "thread:x", "artifact:"} {
		if _, ok := n.Thread(); ok {
			t.Errorf("%q names a thread", n)
		}
		if _, ok := n.Artifact(); ok {
			t.Errorf("%q names an artifact", n)
		}
	}
}
