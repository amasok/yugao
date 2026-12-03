package settings

import (
	"slices"
	"testing"

	"github.com/amasok/yugao/internal/testguard"
)

func TestMain(m *testing.M) { testguard.Main(m) }

func TestDefault(t *testing.T) {
	d := Default()
	if d.UI.Theme != "auto" || d.UI.Editor != "" {
		t.Errorf("Default = %+v", d)
	}
	if !slices.Contains(Themes, d.UI.Theme) {
		t.Errorf("the default theme %q is not one of %q", d.UI.Theme, Themes)
	}
}
