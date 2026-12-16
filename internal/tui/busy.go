package tui

// busyView is a confirmation screen while what it approved runs: it takes no esc then (what
// comes of it closes the screen), and the keys that move (H, L, gh: motion.go) do not take
// the stack from under it either.
type busyView interface {
	view
	approving() bool
}

func (ps *pubView) approving() bool        { return ps.busy }
func (ss *sendView) approving() bool       { return ss.busy }
func (lv *linkView) approving() bool       { return lv.busy }
func (ms *mergeView) approving() bool      { return ms.busy }
func (ev *editView) approving() bool       { return ev.busy }
func (rs *reviewSendView) approving() bool { return rs.busy }
func (fs *ffView) approving() bool         { return fs.busy }

// approvingOnTop reports whether the screen on show waits for what it approved.
func (m *Model) approvingOnTop() bool {
	v, ok := m.top().(busyView)
	return ok && v.approving()
}
