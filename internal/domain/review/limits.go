package review

import (
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The limits of design.md 8 章.
const (
	MaxCommentBytes      = 65536
	MaxTitleRunes        = 256
	MaxDescriptionBytes  = 65000 // GitHub's 65,536 for a PR's body, less room for yugao's marker
	MaxThreadsPerChange  = 2000
	MaxCommentsPerThread = 500
	MaxPathBytes         = 4096
)

var (
	ErrBodyEmpty       = errors.New("本文が空です")
	ErrBodyTooLong     = errors.New("本文が長すぎます (65,536 バイトまで)")
	ErrNotUTF8         = errors.New("本文が正しい UTF-8 ではありません")
	ErrTitle           = errors.New("題は 1 行・256 字までです")
	ErrDescription     = errors.New("説明が長すぎます (65,000 バイトまで)")
	ErrDescriptionUTF8 = errors.New("説明が正しい UTF-8 ではありません")
	ErrMessageTooLong  = errors.New("まとめが長すぎます (65,536 バイトまで)")
	ErrTooManyThreads  = errors.New("スレッドが多すぎます")
	ErrTooManyComments = errors.New("コメントが多すぎます")
)

// ValidateCommentBody checks a comment's body: 1 to 65,536 bytes of valid UTF-8, not only
// white space.
func ValidateCommentBody(s string) error {
	if len(s) > MaxCommentBytes {
		return ErrBodyTooLong
	}
	if !utf8.ValidString(s) {
		return ErrNotUTF8
	}
	if strings.TrimSpace(s) == "" {
		return ErrBodyEmpty
	}
	return nil
}

// ValidateTitle checks a change's title: one line of 1 to 256 characters, valid UTF-8,
// with no control characters, not only white space.
func ValidateTitle(s string) error {
	if !utf8.ValidString(s) || strings.TrimSpace(s) == "" || utf8.RuneCountInString(s) > MaxTitleRunes {
		return ErrTitle
	}
	for _, r := range s {
		if unicode.IsControl(r) || r == 0x2028 || r == 0x2029 { // line and paragraph separators
			return ErrTitle
		}
	}
	return nil
}

// ValidateDescription checks a change's description: at most 65,000 bytes of valid UTF-8
// (it may be empty).
func ValidateDescription(s string) error {
	if len(s) > MaxDescriptionBytes {
		return ErrDescription
	}
	if !utf8.ValidString(s) {
		return ErrDescriptionUTF8
	}
	return nil
}

// ValidateMessage checks the agent's summary when requesting a review (it may be empty).
func ValidateMessage(s string) error {
	if len(s) > MaxCommentBytes {
		return ErrMessageTooLong
	}
	if !utf8.ValidString(s) {
		return ErrNotUTF8
	}
	return nil
}
