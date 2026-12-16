package review

import (
	"slices"
	"testing"
	"time"
)

// Logins that come from GitHub (or a store written from the sandbox) never end up in a
// state or a role: only the fixed values do; case does not tell people apart; an empty
// or unknown viewer is no one's.
func TestAttackStatusHostileLogins(t *testing.T) {
	roles := []ThreadRole{RoleAuthor, RoleYou, RoleReviewer, RoleBot, RoleAgent}
	for _, login := range []string{"", "\x1b[2J", "bob‮", "ME", "me", "m e", string(make([]byte, 5000)), "github:me", "-"} {
		for _, viewer := range []string{"", "me", login} {
			c := ghc(login, 0, nil)
			c.Seen = false
			s := ThreadStatus(ghThread(), []Comment{c}, ThreadMark{}, viewer, login)
			for _, m := range s.Marks() {
				if !ValidStatusMark(string(m)) {
					t.Errorf("login %q: mark %q", login, m)
				}
			}
			if r := ThreadRoleOf(ghThread(), []Comment{c}, viewer, login); !slices.Contains(roles, r) {
				t.Errorf("login %q: role %q", login, r)
			}
		}
	}
	// A viewer "" is nobody: a comment with an empty login is not the viewer's.
	c := ghc("", 0, nil)
	if s := ThreadStatus(ghThread(), []Comment{c}, ThreadMark{}, "", ""); s.Waiting {
		t.Errorf("an unknown viewer was taken for the writer: %+v", s)
	}
	// Case-folded login is the viewer.
	if r := ThreadRoleOf(ghThread(), []Comment{ghc("ME", 0, nil)}, "me", "alice"); r != RoleYou {
		t.Errorf("role = %s", r)
	}
}

// A mark with the time in the far future or the far past, and a comment with none.
func TestAttackStatusExtremeTimes(t *testing.T) {
	far := time.Date(9999, 12, 31, 0, 0, 0, 0, time.UTC)
	c := ghc("alice", 0, nil)
	c.ImportedAt, c.Seen = r0, false
	if s := ThreadStatus(ghThread(), []Comment{c}, ThreadMark{SeenAt: far}, "me", "alice"); s.New {
		t.Error("a look in the far future still shows new")
	}
	if s := ThreadStatus(ghThread(), []Comment{c}, ThreadMark{SeenAt: time.Unix(1, 0)}, "me", "alice"); !s.New {
		t.Error("a look in 1970 hides a new reply")
	}
}
