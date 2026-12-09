package mdrender

import "github.com/amasok/yugao/internal/i18n"

// The words mdrender adds to what it draws, in both languages (Issue #46), written in
// i18n.Default() (the process's language, which the entry points also use).
var tImage = i18n.New("[画像: %s] ⟨%s⟩", "[image: %s] ⟨%s⟩")
