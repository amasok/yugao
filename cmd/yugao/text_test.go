package main

import (
	"testing"

	"github.com/amasok/yugao/internal/i18n"
)

// archtest cannot import main, so the pairs of this binary (main's and every package it
// links) are checked here (internal/archtest/texts_test.go's mainPackage).
func TestTextsHaveBothLanguages(t *testing.T) {
	if p := i18n.Problems(); len(p) > 0 {
		t.Errorf("pairs of text with a mistake:\n%v", p)
	}
}
