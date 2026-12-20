package i18n

import "testing"

// auto follows the locale: LC_ALL, then LC_MESSAGES, then LANG, the first one that is not
// empty (or only spaces) decides, even when a later one says ja; the language part is read
// without case, up to _ - . @. LC_CTYPE is not read. YUGAO_LANG and a [ui] language of ja
// or en beat the locale.
func TestDetectLocaleAttack(t *testing.T) {
	type e = map[string]string
	for _, c := range []struct {
		name    string
		env     e
		setting string
		want    Lang
	}{
		{"LANG C", e{"LANG": "C"}, "auto", En},
		{"LANG POSIX", e{"LANG": "POSIX"}, "auto", En},
		{"LANG ja", e{"LANG": "ja"}, "auto", Ja},
		{"LANG ja_JP", e{"LANG": "ja_JP"}, "auto", Ja},
		{"LANG upper", e{"LANG": "JA_JP.UTF-8"}, "auto", Ja},
		{"LANG ja@x", e{"LANG": "ja@x"}, "auto", Ja},
		{"LANG ja-JP", e{"LANG": "ja-JP"}, "auto", Ja},
		{"LANG ja.UTF-8", e{"LANG": "ja.UTF-8"}, "auto", Ja},
		{"LANG with spaces", e{"LANG": " ja_JP "}, "auto", Ja},
		{"LANG jam_JM is not ja", e{"LANG": "jam_JM"}, "auto", En},
		{"LANG jap", e{"LANG": "jap"}, "auto", En},
		{"LANG _ja", e{"LANG": "_ja"}, "auto", En},
		{"LANG japanese", e{"LANG": "japanese"}, "auto", En},
		{"empty LC_ALL falls to LANG", e{"LC_ALL": "", "LANG": "ja_JP.UTF-8"}, "auto", Ja},
		{"spaces LC_ALL falls to LANG", e{"LC_ALL": "  ", "LANG": "ja_JP.UTF-8"}, "auto", Ja},
		{"empty LC_ALL and LC_MESSAGES fall to LANG", e{"LC_ALL": "", "LC_MESSAGES": "", "LANG": "ja"}, "auto", Ja},
		{"LC_ALL C beats LANG ja", e{"LC_ALL": "C", "LANG": "ja_JP.UTF-8"}, "auto", En},
		{"LC_ALL ja beats LANG en", e{"LC_ALL": "ja_JP.UTF-8", "LANG": "en_US.UTF-8"}, "auto", Ja},
		{"LC_ALL beats LC_MESSAGES", e{"LC_ALL": "en_US", "LC_MESSAGES": "ja_JP"}, "auto", En},
		{"LC_MESSAGES en beats LANG ja", e{"LC_MESSAGES": "en_US.UTF-8", "LANG": "ja_JP.UTF-8"}, "auto", En},
		{"LC_MESSAGES ja beats LANG en", e{"LC_MESSAGES": "ja_JP.UTF-8", "LANG": "en_US.UTF-8"}, "auto", Ja},
		{"LC_CTYPE is not read", e{"LC_CTYPE": "ja_JP.UTF-8"}, "auto", En},
		{"LC_CTYPE does not beat LANG", e{"LC_CTYPE": "ja_JP.UTF-8", "LANG": "en_US"}, "auto", En},
		{"LC_COLLATE is not read", e{"LC_COLLATE": "ja_JP.UTF-8"}, "auto", En},
		{"LANGUAGE is not read", e{"LANGUAGE": "ja"}, "auto", En},
		{"setting en beats ja locale", e{"LANG": "ja_JP.UTF-8"}, "en", En},
		{"setting ja beats en locale", e{"LANG": "en_US.UTF-8"}, "ja", Ja},
		{"setting ja beats LC_ALL C", e{"LC_ALL": "C"}, "ja", Ja},
		{"setting en beats LC_ALL ja", e{"LC_ALL": "ja_JP"}, "en", En},
		{"setting xx follows ja locale", e{"LANG": "ja_JP.UTF-8"}, "xx", Ja},
		{"setting xx follows en locale", e{"LANG": "en_US.UTF-8"}, "xx", En},
		{"setting xx and no locale", e{}, "xx", En},
		{"setting AUTO", e{"LANG": "ja_JP"}, "AUTO", Ja},
		{"setting JA", e{"LANG": "en_US"}, "JA", Ja},
		{"YUGAO_LANG en beats ja locale", e{"YUGAO_LANG": "en", "LANG": "ja_JP.UTF-8"}, "auto", En},
		{"YUGAO_LANG ja beats C locale", e{"YUGAO_LANG": "ja", "LC_ALL": "C"}, "auto", Ja},
		{"YUGAO_LANG junk follows locale", e{"YUGAO_LANG": "xx", "LANG": "ja_JP"}, "auto", Ja},
		{"YUGAO_LANG empty follows locale", e{"YUGAO_LANG": "", "LANG": "ja_JP"}, "auto", Ja},
		{"YUGAO_LANG junk goes to setting", e{"YUGAO_LANG": "xx", "LANG": "ja_JP"}, "en", En},
	} {
		if got := Detect(env(c.env), c.setting); got != c.want {
			t.Errorf("%s: Detect(%v, %q) = %v, want %v", c.name, c.env, c.setting, got, c.want)
		}
	}
}
