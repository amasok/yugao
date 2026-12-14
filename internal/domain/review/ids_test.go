package review

import (
	"errors"
	"strings"
	"testing"
)

// Each id type takes only its own form (C13, #154).
func TestParseIDs(t *testing.T) {
	const ulid = "01J8Z2DWC614PJ03VKDSHABH9Q"
	parsers := []struct {
		prefix string
		parse  func(string) (string, error)
		bad    error
	}{
		{PrefixChange, func(s string) (string, error) { id, err := ParseChangeID(s); return string(id), err }, ErrBadChangeID},
		{PrefixThread, func(s string) (string, error) { id, err := ParseThreadID(s); return string(id), err }, ErrBadThreadID},
		{PrefixComment, func(s string) (string, error) { id, err := ParseCommentID(s); return string(id), err }, ErrBadCommentID},
	}
	for _, p := range parsers {
		good := p.prefix + ulid
		if id, err := p.parse(good); err != nil || id != good {
			t.Errorf("%s: %q, %v", good, id, err)
		}
		for _, s := range []string{
			"", p.prefix, ulid, p.prefix + ulid[1:], p.prefix + ulid + "0", p.prefix + strings.ToLower(ulid),
			p.prefix + ulid[:25] + "U", " " + good, good + "\n", p.prefix + "%", strings.ToUpper(p.prefix) + ulid,
		} {
			id, err := p.parse(s)
			if !errors.Is(err, p.bad) || id != "" {
				t.Errorf("%q: %q, %v (want %v)", s, id, err, p.bad)
			}
		}
		// Another type's id is not one of this type.
		for _, o := range parsers {
			if o.prefix == p.prefix {
				continue
			}
			if _, err := p.parse(o.prefix + ulid); !errors.Is(err, p.bad) {
				t.Errorf("%s took %s: %v", p.prefix, o.prefix+ulid, err)
			}
		}
	}
}
