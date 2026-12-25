package readmodel

import (
	"time"

	"github.com/amasok/yugao/internal/termsafe"
)

// AutoFollow is one thing yugao moved here by itself to be as on GitHub (review.AutoFollow),
// for the TUI's screens.
type AutoFollow struct {
	ID       int64
	Kind     string // review.FollowBase or review.FollowHead
	From, To termsafe.Text
	Commits  int
	At       time.Time
}
