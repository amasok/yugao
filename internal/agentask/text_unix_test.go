//go:build unix

package agentask

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/i18n"
)

// The errors of asking are pairs (Issue #46): in English, no Japanese, and what the
// command printed is kept as it is.
func TestErrorsInEnglish(t *testing.T) {
	exitErr := exec.Command("sh", "-c", "exit 125").Run()
	cases := []error{
		failure("sbx", exitErr, []byte("no sandbox here\n")),
		failure("agent", errors.New("boom"), nil),
		i18n.Errorf(tNoAnswerIn, minutes(5*time.Minute)),
		i18n.Errorf(tNoAnswerFolder, minutes(30*time.Second)),
		i18n.Errorf(tStopped, context.Canceled),
		errEmpty, errNotRegular,
	}
	_, err := NewCommand(nil, time.Minute, env.OS()).Ask(context.Background(), "q")
	cases = append(cases, err)
	for _, err := range cases {
		if err == nil {
			t.Fatal("no error")
		}
		en, ja := i18n.Message(i18n.En, err), i18n.Message(i18n.Ja, err)
		if en == "" || i18n.HasJapanese(en) || !i18n.HasJapanese(ja) {
			t.Errorf("English %q, Japanese %q", en, ja)
		}
	}
	sbx := failure("sbx", exitErr, []byte("no sandbox here\n"))
	if got := i18n.Message(i18n.En, sbx); got != "sbx failed (exit status 125); sbx could not run (no sandbox, for one)\nno sandbox here" {
		t.Errorf("English = %q", got)
	}
	if got := i18n.Message(i18n.Ja, sbx); got != "sbx が失敗しました (終わりの状態 125)。sbx が動かせませんでした (sandbox がない、など)\nno sandbox here" {
		t.Errorf("Japanese = %q", got)
	}
	if got := i18n.Message(i18n.En, i18n.Errorf(tNoAnswerIn, minutes(time.Minute))); got != "no answer came in 1 minute" {
		t.Errorf("one minute = %q", got)
	}
	if got := i18n.Message(i18n.Ja, i18n.Errorf(tNoAnswerIn, minutes(90*time.Second))); got != "90 秒 で答えが返りませんでした" {
		t.Errorf("Japanese seconds = %q", got)
	}
	if !errors.Is(i18n.Errorf(tStopped, context.Canceled), context.Canceled) {
		t.Error("the stop does not wrap its cause")
	}
	if strings.Contains(i18n.Message(i18n.En, i18n.Errorf(tNoAnswerIn, minutes(1500*time.Millisecond))), "分") {
		t.Error("an odd duration in Japanese")
	}
}
