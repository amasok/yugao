package review

import "github.com/amasok/yugao/internal/i18n"

// The ids of a change, a thread and a comment as their own types (C13, #154): one passed
// where another is wanted does not compile. A value of these types is made only by the
// Parse functions here, which check its form (ValidID); production code outside this
// package does not convert to them (archtest/ids_test.go). The zero value "" is "no id".

// ChangeID is a change's id ("chg_" and a ULID).
type ChangeID string

// ThreadID is a thread's id ("th_" and a ULID).
type ThreadID string

// CommentID is a comment's id ("cm_" and a ULID).
type CommentID string

var (
	tBadChangeID  = i18n.New("変更の ID の形が違います", "not a change id")
	tBadThreadID  = i18n.New("スレッドの ID の形が違います", "not a thread id")
	tBadCommentID = i18n.New("コメントの ID の形が違います", "not a comment id")

	ErrBadChangeID  = i18n.Errorf(tBadChangeID)
	ErrBadThreadID  = i18n.Errorf(tBadThreadID)
	ErrBadCommentID = i18n.Errorf(tBadCommentID)
)

// ParseChangeID is s as a change's id; ErrBadChangeID when s is not of its form.
func ParseChangeID(s string) (ChangeID, error) {
	if !ValidID(PrefixChange, s) {
		return "", ErrBadChangeID
	}
	return ChangeID(s), nil
}

// ParseThreadID is s as a thread's id; ErrBadThreadID when s is not of its form.
func ParseThreadID(s string) (ThreadID, error) {
	if !ValidID(PrefixThread, s) {
		return "", ErrBadThreadID
	}
	return ThreadID(s), nil
}

// ParseCommentID is s as a comment's id; ErrBadCommentID when s is not of its form.
func ParseCommentID(s string) (CommentID, error) {
	if !ValidID(PrefixComment, s) {
		return "", ErrBadCommentID
	}
	return CommentID(s), nil
}

// String is the id as text.
func (id ChangeID) String() string { return string(id) }

// String is the id as text.
func (id ThreadID) String() string { return string(id) }

// String is the id as text.
func (id CommentID) String() string { return string(id) }
