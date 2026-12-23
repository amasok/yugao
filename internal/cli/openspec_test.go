package cli

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// yugao openspec list says a change was found by the diff, and that none was found in the
// description, the comments or the diff (#300).
func TestWriteSpecsPlaces(t *testing.T) {
	t.Parallel()
	found := readmodel.Openspec{Changes: []readmodel.OpenspecEntry{{Name: "add-x", Dir: "openspec/changes/add-x", Found: true,
		Places: []readmodel.OpenspecPlace{{Kind: readmodel.SpecPlaceDescription, Line: 2}, {Kind: readmodel.SpecPlaceDiff}}}}}
	for _, c := range []struct {
		l    i18n.Lang
		o    readmodel.Openspec
		want string
	}{
		{i18n.Ja, found, "openspec/changes/add-x/\n  @ PR の説明の 2 行目\n  @ PR の差分\n"},
		{i18n.En, found, "openspec/changes/add-x/\n  @ line 2 of the PR's description\n  @ the PR's diff\n"},
		{i18n.Ja, readmodel.Openspec{}, "openspec の変更は見つかりません (PR の説明・コメント・差分のどこにも openspec/changes/<名前> がありません)\n"},
		{i18n.En, readmodel.Openspec{HeadMissing: true, DiffUnread: true}, "# the head's commit is not here\n" +
			"# the diff cannot be read: only the description and the comments were looked at\n" +
			"no openspec change found (no openspec/changes/<name> in the PR's description, comments or diff)\n"},
	} {
		var b strings.Builder
		writeSpecs(&b, c.l, c.o)
		if b.String() != c.want {
			t.Errorf("got %q; want %q", b.String(), c.want)
		}
	}
}
