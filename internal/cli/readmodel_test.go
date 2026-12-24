package cli

import (
	"time"

	"github.com/amasok/yugao/internal/readmodel"
)

// The read model's lists as the program makes them, for the tests of how they are written.

// approvalListOf is a list of items at at, of every lane and with no groups.
func approvalListOf(mode string, at time.Time, items []readmodel.ApprovalItem, repos []readmodel.ApprovalListRepo) readmodel.ApprovalList {
	return readmodel.ApprovalListInLane(readmodel.ApprovalListSchemaVersion, "", mode, at, "", items, repos, 0, nil, 0)
}

// reviewsOf is others read, for repos.
func reviewsOf(others readmodel.Others, repos []readmodel.CrossRepo) readmodel.StatusReviews {
	mine, notes := readmodel.UnlinkedMine(others, repos)
	return readmodel.ReviewsWithMine(others, repos, mine, notes)
}
