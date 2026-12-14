package store

import (
	"fmt"

	"github.com/amasok/yugao/internal/domain/review"
)

// The ids read from the database become review's id types here, at the store's reading
// (C13, #154): a row whose id is not of its form is an error, never a value of the type.
// The value itself is not put in the error (a row written over by another process).

func changeID(s string) (review.ChangeID, error) {
	id, err := review.ParseChangeID(s)
	if err != nil {
		return "", fmt.Errorf("store: a change's id read: %w", err)
	}
	return id, nil
}

func threadID(s string) (review.ThreadID, error) {
	id, err := review.ParseThreadID(s)
	if err != nil {
		return "", fmt.Errorf("store: a thread's id read: %w", err)
	}
	return id, nil
}

func commentID(s string) (review.CommentID, error) {
	id, err := review.ParseCommentID(s)
	if err != nil {
		return "", fmt.Errorf("store: a comment's id read: %w", err)
	}
	return id, nil
}
