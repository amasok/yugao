package config

import (
	"fmt"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/env"
)

func reviewersTOML(names ...string) string {
	q := make([]string, len(names))
	for i, n := range names {
		q[i] = fmt.Sprintf("%q", n)
	}
	return "[review]\nreviewers = [" + strings.Join(q, ", ") + "]\n"
}

func TestAttackReviewReviewers(t *testing.T) {
	var fifty []string
	for i := 0; i < 50; i++ {
		fifty = append(fifty, fmt.Sprintf("user%d", i))
	}
	writeConfig(t, reviewersTOML(fifty...))
	cfg, err := Load(env.OS())
	if err != nil || len(cfg.Review.Reviewers) != 50 {
		t.Fatalf("50: %d, %v", len(cfg.Review.Reviewers), err)
	}

	writeConfig(t, reviewersTOML(append(fifty, "user50")...))
	if _, err := Load(env.OS()); err == nil || !strings.Contains(err.Error(), "review.reviewers") {
		t.Errorf("51: %v", err)
	}

	// Teams of any organization may be listed; users and teams share the 50.
	writeConfig(t, reviewersTOML("@Octocat", "someorg/core", "other/team-1"))
	if cfg, err := Load(env.OS()); err != nil || len(cfg.Review.Reviewers) != 3 {
		t.Errorf("mixed: %v %v", cfg.Review.Reviewers, err)
	}

	for _, bad := range []string{"bad name", "a/b/c", "-a", strings.Repeat("a", 40), "org/", "ａ", "@@a"} {
		writeConfig(t, reviewersTOML("ok", bad))
		_, err := Load(env.OS())
		if err == nil || !strings.Contains(err.Error(), "2 件目") {
			t.Errorf("%q: %v", bad, err)
		}
	}

	// The name in the error is cut and has no control character.
	writeConfig(t, reviewersTOML("a\x1b[2J‮"+strings.Repeat("z", 300)))
	_, err = Load(env.OS())
	if err == nil || strings.ContainsAny(err.Error(), "\x1b‮") || len(err.Error()) > 300 {
		t.Errorf("error = %q", err)
	}

	// Not a list of strings.
	writeConfig(t, "[review]\nreviewers = \"octocat\"\n")
	if _, err := Load(env.OS()); err == nil {
		t.Error("a string accepted")
	}
	writeConfig(t, "[review]\nreviewers = [1, 2]\n")
	if _, err := Load(env.OS()); err == nil {
		t.Error("numbers accepted")
	}
	// Without [review] it is empty.
	writeConfig(t, "[ui]\ntheme = \"dark\"\n")
	if cfg, err := Load(env.OS()); err != nil || len(cfg.Review.Reviewers) != 0 {
		t.Errorf("none: %v %v", cfg.Review.Reviewers, err)
	}
}
