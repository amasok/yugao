package i18n

import (
	"strings"
	"testing"
)

// Detect over odd YUGAO_LANG values and settings, with the locale on or off. Only the
// language part (before _ - . @) of ja or en is a value; the rest is ignored and the
// setting, then auto, decides. None of it panics.
func TestDetectAttackValues(t *testing.T) {
	hostile := []string{
		"", " ", "\t", "\n", "\x00", "en\x00", "\x00en", "en\x1b[31m", "\x1b[31men", "en‮", "‮en",
		" en", "en ", "　en", "ＥＮ", "ｅｎ", "e n", "en ja", "ja en", "en,ja", "en;q=0.9",
		"en_", "en-", "en.", "en@", "_", "-", ".", "@", "_en", "-en", ".en", "@en", "en__US", "en..UTF-8",
		"EN_us.utf8@x", "Ja_JP", "JA", "jA-jp", "ja\nen", "english", "japanese", "jam_JM", "eng", "e", "j",
		"auto", "AUTO", strings.Repeat("a", 1<<20), strings.Repeat("en", 1<<10), string([]byte{0xff, 0xfe}),
		"en" + string([]byte{0xff}), "İn", "ı", "ſ",
	}
	for _, v := range hostile {
		for _, setting := range append([]string{"", "auto", "ja", "en", "EN", "fr", " en "}, hostile[:8]...) {
			for _, follow := range []bool{false, true} {
				got := detect(env(map[string]string{"YUGAO_LANG": v, "LANG": "ja_JP.UTF-8"}), setting, follow)
				if got != Ja && got != En {
					t.Fatalf("detect(%q, %q) = %d", v, setting, got)
				}
			}
		}
	}
	// What counts, by value alone (setting "ja" and "en" tell which one won).
	for _, c := range []struct {
		v    string
		want string // "en", "ja" (the value), or "" (ignored)
	}{
		{"en", "en"}, {"EN", "en"}, {" en ", "en"}, {"\ten\n", "en"}, {"en_US", "en"}, {"en-GB", "en"},
		{"en.UTF-8", "en"}, {"en@x", "en"}, {"en_US.UTF-8@x", "en"}, {"ja", "ja"}, {"JA_JP", "ja"},
		{"ja@x", "ja"},
		{"", ""}, {"_en", ""}, {"-en", ""}, {".en", ""}, {"@en", ""}, {"eng", ""}, {"english", ""},
		{"jam_JM", ""}, {"en ja", ""}, {"ja en", ""}, {"en\x00", ""}, {"\x00en", ""}, {"en\x1b[31m", ""},
		{"ＥＮ", ""}, {"auto", ""}, {"e n", ""}, {"en,ja", ""}, {"en;q=0.9", ""},
	} {
		// the other language as the setting shows who won
		other := "ja"
		if c.want == "ja" {
			other = "en"
		}
		got := Detect(env(map[string]string{"YUGAO_LANG": c.v}), other)
		switch c.want {
		case "":
			if got.String() != other {
				t.Errorf("YUGAO_LANG=%q was taken (%v) against the setting %q", c.v, got, other)
			}
		default:
			if got.String() != c.want {
				t.Errorf("YUGAO_LANG=%q: %v, want %s (the setting says %s)", c.v, got, c.want, other)
			}
		}
	}
}

// Detect reads the environment only through getenv, and only the keys it needs: YUGAO_LANG
// first; the locale only once the last stage turns auto on.
func TestDetectOnlyAsksForItsKeys(t *testing.T) {
	for _, follow := range []bool{false, true} {
		asked := map[string]int{}
		detect(func(k string) string { asked[k]++; return "" }, "auto", follow)
		for k, n := range asked {
			switch k {
			case "YUGAO_LANG", "LC_ALL", "LC_MESSAGES", "LANG":
			default:
				t.Errorf("follow=%v: asked for %s", follow, k)
			}
			if n > 1 {
				t.Errorf("follow=%v: asked %s %d times", follow, k, n)
			}
		}
		if !follow && len(asked) != 1 {
			t.Errorf("follow=false asked for %v, want only YUGAO_LANG", asked)
		}
	}
}

// While the stages 1 to 16 last, auto is Japanese whatever the locale (the screens do not
// change); the day auto follows the locale, C and no locale are English.
func TestDetectAutoStaysJapaneseForNow(t *testing.T) {
	for _, loc := range []string{"", "C", "POSIX", "en_US.UTF-8", "ja_JP.UTF-8", "fr_FR"} {
		if got := Detect(env(map[string]string{"LANG": loc, "LC_ALL": loc}), "auto"); got != Ja {
			t.Errorf("Detect(auto, locale %q) = %v, want ja while auto is not turned on", loc, got)
		}
	}
	if autoFollowsLocale {
		t.Error("autoFollowsLocale is on: the last stage is not this one (the screens must not change yet)")
	}
}
