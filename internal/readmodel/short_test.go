package readmodel

import (
	"time"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/termsafe"
)

// The program's functions called with less, for the tests that are not about what is left
// out. Each only calls the one the program calls.

// ApprovalOf is ApprovalOfLinked with no link proposal and no place for the recorded
// operations.
func ApprovalOf(readAt time.Time, c review.Change, screens []ApprovalScreenIn, visible map[string]bool, recorded []outbox.Op,
	version int) Approval {
	return ApprovalOfLinked(readAt, c, screens, visible, recorded, nil, RecordedPlace{}, version)
}

// ApprovalListOf is ApprovalListAt of the latest schema version.
func ApprovalListOf(mode string, readAt time.Time, note termsafe.Text, items []ApprovalItem, repos []ApprovalListRepo,
	unscoped int) ApprovalList {
	return ApprovalListAt(ApprovalListSchemaVersion, mode, readAt, note, items, repos, unscoped)
}

// ApprovalListAt is ApprovalListInLane of every lane, with no groups.
func ApprovalListAt(version int, mode string, readAt time.Time, note termsafe.Text, items []ApprovalItem,
	repos []ApprovalListRepo, unscoped int) ApprovalList {
	return ApprovalListInLane(version, "", mode, readAt, note, items, repos, unscoped, nil, 0)
}

// ReviewsOf is ReviewsWithMine with the viewer's pull requests found as the status finds
// them.
func ReviewsOf(others Others, repos []CrossRepo) StatusReviews {
	mine, notes := UnlinkedMine(others, repos)
	return ReviewsWithMine(others, repos, mine, notes)
}

// ReviewsFiltered is ReviewsFilteredWithMine, as ReviewsOf is ReviewsWithMine.
func ReviewsFiltered(others Others, repos []CrossRepo, m CrossMatch) (StatusReviews, ReviewCounts) {
	mine, notes := UnlinkedMine(others, repos)
	return ReviewsFilteredWithMine(others, repos, mine, notes, m)
}
