package i18n

import "testing"

// SetDefaultForTests sets the default for the rest of the test, and puts back the one
// before it (not always Japanese) when the test ends; nested, each puts back its own.
func TestSetDefaultForTestsPutsBackTheOneBefore(t *testing.T) {
	SetDefaultForTests(t, Ja)
	t.Run("en", func(t *testing.T) {
		SetDefaultForTests(t, En)
		if Default() != En {
			t.Fatalf("default %v, want en", Default())
		}
		t.Run("ja", func(t *testing.T) {
			SetDefaultForTests(t, Ja)
			if Default() != Ja {
				t.Fatalf("default %v, want ja", Default())
			}
		})
		if Default() != En {
			t.Errorf("after the inner test: default %v, want en (the one before it)", Default())
		}
	})
	if Default() != Ja {
		t.Errorf("after the test: default %v, want ja", Default())
	}
}
