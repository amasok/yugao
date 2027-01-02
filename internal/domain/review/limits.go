package review

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/i18n"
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
	ErrBodyEmpty       = i18n.Errorf(tBodyEmpty)
	ErrBodyTooLong     = i18n.Errorf(tBodyTooLong)
	ErrNotUTF8         = i18n.Errorf(tNotUTF8)
	ErrTitle           = i18n.Errorf(tTitle)
	ErrDescription     = i18n.Errorf(tDescription)
	ErrDescriptionUTF8 = i18n.Errorf(tDescriptionUTF8)
	ErrMessageTooLong  = i18n.Errorf(tMessageTooLong)
	ErrTooManyThreads  = i18n.Errorf(tTooManyThreads)
	ErrTooManyComments = i18n.Errorf(tTooManyComments)
)

// blankText reports whether nothing of s is seen: only white space, controls and invisible
// characters (format characters, variation selectors, fillers, noncharacters; the joiners
// too, which join nothing here). The screens and the store drop them, so that such a text
// reads as empty.
func blankText(s string) bool {
	return !strings.ContainsFunc(s, func(r rune) bool {
		return !unicode.IsSpace(r) && !unicode.IsControl(r) &&
			!unicode.In(r, unicode.Cf, unicode.Variation_Selector, unicode.Other_Default_Ignorable_Code_Point,
				unicode.Noncharacter_Code_Point)
	})
}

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
