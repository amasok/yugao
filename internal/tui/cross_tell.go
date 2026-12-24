package tui

import "github.com/amasok/yugao/internal/termsafe"

// What the view's writes, and those of a repository's screen on its way out, ended with is
// told on the screen on show then (#347): on the way in or out it is kept for the next one.

// unsaid is what the next screen says ("" text: nothing).
type unsaid struct {
	text  string
	isErr bool
}

// tellErr tells err, a write of the view that failed, on the screen on show: the one of the
// repository gone into, or the view.
func (c *CrossModel) tellErr(err error) {
	if c.inner != nil {
		c.inner.setErr(err)
		if c.leaving {
			c.keepUnsaid(c.inner.status, true)
		}
		return
	}
	c.setErr(err)
	if c.opening != "" {
		c.keepUnsaid(termsafe.ErrorText(err).String(), true)
	}
}

// keepUnsaid keeps text for the next screen, with what is kept already.
func (c *CrossModel) keepUnsaid(text string, isErr bool) {
	switch {
	case text == "":
		return
	case c.unsaid.text != "" && c.unsaid.text != text:
		text = tPubNoteJoin.F(c.lang, c.unsaid.text, text)
	}
	c.unsaid = unsaid{text: text, isErr: isErr || c.unsaid.isErr}
}

// sayUnsaid says what was kept on the screen on show now, after what it says already.
func (c *CrossModel) sayUnsaid() {
	kept := c.unsaid
	c.unsaid = unsaid{}
	if kept.text == "" {
		return
	}
	status, isErr := &c.status, &c.isErr
	if c.inner != nil {
		status, isErr = &c.inner.status, &c.inner.isErr
	}
	if *status != "" && *status != kept.text {
		kept.text, kept.isErr = tPubNoteJoin.F(c.lang, *status, kept.text), kept.isErr || *isErr
	}
	*status, *isErr = kept.text, kept.isErr
}
