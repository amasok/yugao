package termsafe

// Marked reports whether Visible shows a character of s as ⟨U+XXXX⟩ (a direction control,
// a tag character, …): Visible differs from String only there. It reads s itself: text
// that already reads "⟨U+202E⟩" is not marked.
func Marked(s string) bool {
	if Safe(s) {
		return false
	}
	return Visible(s) != String(s)
}
