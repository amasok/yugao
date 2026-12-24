package app

import (
	"strings"

	"github.com/amasok/yugao/internal/domain/review"
)

// expectRepo is the repository a sync or a start must be of. It is made by anyRepo and
// onlyRepo only: the zero value allows no repository, so that an entry that forgets to say
// which one is refused, not left unchecked (#340).
type expectRepo struct {
	any  bool
	name string // owner/name
}

// anyRepo allows every repository. Say why at the call.
func anyRepo() expectRepo { return expectRepo{any: true} }

// onlyRepo allows the repository name (owner/name, in any case) alone; "" allows none.
func onlyRepo(name string) expectRepo { return expectRepo{name: name} }

// allows reports whether the repository name (owner/name) may be read.
func (e expectRepo) allows(name string) bool {
	return e.any || e.name != "" && strings.EqualFold(name, e.name)
}

// repoOK reports whether m is a repository expect allows.
func repoOK(m review.RepoMeta, expect expectRepo) bool {
	return expect.allows(m.Owner + "/" + m.Name)
}
