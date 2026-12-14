package review

// The arguments of the store's writes that would otherwise be several strings in a row
// (C13, #154): named fields, so that two of them swapped are seen where they are given.

// HeadMove is what SetChangeHead writes: change ID's head and merge-base read from git,
// only when its head is still FromHead (what the reader saw when it began reading).
type HeadMove struct {
	ID       ChangeID
	FromHead string
	Head     string
	Base     string
}

// PRCreated is the pull request a create made for change ChangeID (SetPublished).
type PRCreated struct {
	ChangeID ChangeID
	Number   int
	NodeID   string
	URL      string
}

// SignedPRLink is change ChangeID's link to its pull request with the link's signature
// (SetPRLink).
type SignedPRLink struct {
	ChangeID ChangeID
	Number   int
	NodeID   string
	URL      string
	Sig      string
}

// PostedReply is draft reply ID of thread ThreadID as sent (PostReply): the body that was
// sent and GitHub's comment. OnPending: it was stacked on the viewer's pending review.
type PostedReply struct {
	ID        string
	ThreadID  ThreadID
	Body      string
	NodeID    string
	URL       string
	OnPending bool
}
