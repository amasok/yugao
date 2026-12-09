package i18n

import "strings"

// autoFollowsLocale is false while the text is being moved to pairs (stages 1–16 of
// openspec/changes/i18n/tasks.md): auto is Japanese, and English is shown only when it is
// asked for. The last stage turns it on, so auto follows the locale.
const autoFollowsLocale = false

// Detect decides the display language (openspec/changes/i18n/design-mechanism.md
// chapter 2):
//
//  1. YUGAO_LANG: its language part (as in a locale name) is ja or en; other values are
//     ignored
//  2. setting ([ui] language): ja or en; auto, "" and anything else go on
//  3. auto: the locale (localeLang). Until the last stage, Japanese.
//
// getenv is how the environment is read (os.Getenv, or a map in tests).
func Detect(getenv func(string) string, setting string) Lang {
	return detect(getenv, setting, autoFollowsLocale)
}

func detect(getenv func(string) string, setting string, followLocale bool) Lang {
	if l, ok := parseLang(localeLanguage(getenv("YUGAO_LANG"))); ok {
		return l
	}
	if l, ok := parseLang(setting); ok {
		return l
	}
	if !followLocale {
		return Ja
	}
	return localeLang(getenv)
}

// parseLang reads "ja" or "en" (case and spaces ignored).
func parseLang(s string) (Lang, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "ja":
		return Ja, true
	case "en":
		return En, true
	}
	return Ja, false
}

// localeLang follows the first non-empty of LC_ALL, LC_MESSAGES and LANG:
// Japanese when its language is "ja" (ja, ja_JP.UTF-8, ja-JP, ja.UTF-8,
// ja@x), English otherwise (C, POSIX, en_US.UTF-8, jam_JM) and when none
// is set. LC_CTYPE is not read: it says how to read bytes, not which
// language to speak.
func localeLang(getenv func(string) string) Lang {
	for _, name := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		v := strings.TrimSpace(getenv(name))
		if v == "" {
			continue
		}
		if localeLanguage(v) == "ja" {
			return Ja
		}
		return En
	}
	return En
}

// localeLanguage is the language part of a locale name, lowercased and without
// spaces around it: what comes before "_", "-", "." or "@".
func localeLanguage(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if i := strings.IndexAny(s, "_-.@"); i >= 0 {
		return s[:i]
	}
	return s
}
