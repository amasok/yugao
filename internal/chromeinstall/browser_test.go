//go:build unix

package chromeinstall

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// waits are the ways to let time go by. within is lib.mjs's limit of a wait, which is one too
// when what it is given never comes; so is a short limit given to until and the like.
var waits = regexp.MustCompile(`\bsleep\b|setTimeout|setInterval|waitForTimeout|timers/promises|Atomics\.wait\b|scheduler\.wait|AbortSignal\.timeout|\bwithin\(` +
	`|\b(?:until|when|working|changing|frame)\((?:[^()]|\([^()]*\))*, *\d{1,4}\)|^\}, *\d{1,4}\)`)

// waitsKept are the lines of the browser's tests that may have one, and why (ADR 0123).
var waitsKept = map[string]map[string]string{
	"lib.mjs": {
		"export function within(ms, p) {": "the limit of a wait",
		"return Promise.race([p, new Promise(r => { t = setTimeout(r, ms); })]).finally(() => clearTimeout(t));":          "the limit of a wait",
		"await within(on ? left : Math.min(50, left), again);":                                                            "until: Chrome tells of no change of the icon's mark or of its own state, which are looked at again",
		"timer = real.setInterval(look, 100);":                                                                            "seen: a page tells of no change of the text in a field or of the focus, which are looked at again",
		"return until(() => within(end - Date.now() + 1000, run(seen(expr, Math.max(0, end - Date.now())))).catch(e => {": "the limit of a wait",
	},
	"clock.js": {
		"for (const f of ['setTimeout', 'clearTimeout', 'setInterval', 'clearInterval']) real[f] = g[f].bind(g);": "the clock the tests move on: the real one under it",
		"if (held === null) t.real = real.setTimeout(() => fire(id), Math.max(0, t.at - now()));":                 "the clock goes as the real one until it is stopped",
		"g.setTimeout = (f, ms, ...args) => add(f, ms, args, false);":                                             "the clock itself",
		"g.setInterval = (f, ms, ...args) => add(f, ms, args, true);":                                             "the clock itself",
		"await new Promise(next => real.setTimeout(next));":                                                       "no time: what a timer began goes on before the next timer",
	},
	"cases.mjs": {
		"assert.ok(await within(120000, f({ host, browser, page, panel }).then(() => true)), 'the case does not end');": "the limit of a case",
	},
	"cases_attack.mjs": {
		"assert.ok(await within(120000, f({ host, browser, page, panel }).then(() => true)), 'the case does not end');": "the limit of a case",
	},
	"cases_page.mjs": {
		"assert.ok(await within(120000, f({ host, browser, page }).then(() => true)), 'the case does not end');": "the limit of a case",
	},
	"cases_page_attack.mjs": {
		"setInterval(() => {": "a page that never stops changing. How much of the time it is busy is of the real clock: some seconds of it, once",
		"}, 5);":              "how often that page changes",
	},
}

// The tests in the browser wait for what happens, and not for a time (ADR 0123).
func TestBrowserWaits(t *testing.T) {
	es, err := os.ReadDir(filepath.Join("testdata", "browser"))
	if err != nil {
		t.Fatal(err)
	}
	read := map[string]bool{}
	for _, e := range es {
		read[e.Name()] = true
		b, err := os.ReadFile(filepath.Join("testdata", "browser", e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		found := map[string]int{}
		for i, line := range strings.Split(string(b), "\n") {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "//") || !waits.MatchString(line) {
				continue
			}
			found[line]++
			if waitsKept[e.Name()][line] == "" || found[line] > 1 {
				t.Errorf("%s:%d waits for a time: %s\nwait for what happens (lib.mjs: until, when, settle, hold), or move the clock on (ADR 0123)", e.Name(), i+1, line)
			}
		}
		for line := range waitsKept[e.Name()] {
			if found[line] == 0 {
				t.Errorf("%s has it no more, take it off the list: %s", e.Name(), line)
			}
		}
	}
	for name := range waitsKept {
		if !read[name] {
			t.Errorf("no %s", name)
		}
	}
}
