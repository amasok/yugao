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
			for _, loc := range []string{"", "ja_JP.UTF-8", "en_US.UTF-8"} {
				got := Detect(env(map[string]string{"YUGAO_LANG": v, "LANG": loc}), setting)
				if got != Ja && got != En {
					t.Fatalf("Detect(%q, %q, LANG %q) = %d", v, setting, loc, got)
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
// first, then the locale (LC_ALL, LC_MESSAGES, LANG) for auto, each at most once.
func TestDetectOnlyAsksForItsKeys(t *testing.T) {
	asked := map[string]int{}
	Detect(func(k string) string { asked[k]++; return "" }, "auto")
	for k, n := range asked {
		switch k {
		case "YUGAO_LANG", "LC_ALL", "LC_MESSAGES", "LANG":
		default:
			t.Errorf("asked for %s", k)
		}
		if n > 1 {
			t.Errorf("asked %s %d times", k, n)
		}
	}
	if len(asked) != 4 {
		t.Errorf("auto asked for %v, want YUGAO_LANG and the three locale variables", asked)
	}
}

// auto follows the locale (the last stage of #46 turned it on): no locale, C, POSIX,
// en_US.UTF-8 and other languages are English; a ja locale is Japanese. The same for ""
// and settings that are not a language.
func TestDetectAutoFollowsLocale(t *testing.T) {
	for _, setting := range []string{"auto", "", "fr"} {
		for _, c := range []struct {
			loc  string
			want Lang
		}{
			{"", En}, {"C", En}, {"POSIX", En}, {"en_US.UTF-8", En}, {"fr_FR", En},
			{"ja_JP.UTF-8", Ja}, {"ja", Ja},
		} {
			if got := Detect(env(map[string]string{"LANG": c.loc}), setting); got != c.want {
				t.Errorf("Detect(%q, LANG %q) = %v, want %v", setting, c.loc, got, c.want)
			}
		}
		// No locale variable at all (not even empty ones): English.
		if got := Detect(env(nil), setting); got != En {
			t.Errorf("Detect(%q, no environment) = %v, want en", setting, got)
		}
	}
}
