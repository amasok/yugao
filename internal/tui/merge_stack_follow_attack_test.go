package tui

import "testing"

// A merge approved while an earlier one is only looked at once a minute is still waited for
// closely, so that its screen closes after two minutes at the latest.
func TestMergeStackAttackAskedAfterGivingUp(t *testing.T) {
	t.Parallel()
	m := stackMergeModel(t, 120, &stackRec{})
	m.followed = true // another merge was given up, and waits still
	_, cmd := m.Update(keyMsg("y"))
	hand(m, msgsOf(cmd))
	m.Update(sendMsg{res: atIt})
	if !m.following {
		t.Errorf("not waited for closely (followed %v, due %v)", m.followed, m.followDue)
	}
}

// y while a send is on its way: the result of that send, which was made before the
// approval, neither closes the screen nor leaves the merge unasked.
func TestMergeStackAttackApprovedDuringASend(t *testing.T) {
	t.Parallel()
	m := stackMergeModel(t, 120, &stackRec{})
	m.sending = true
	_, cmd := m.Update(keyMsg("y"))
	hand(m, msgsOf(cmd))
	m.Update(sendMsg{}) // of the send begun before y
	if !m.sending && viewOf[*mergeView](m) == nil {
		t.Errorf("the screen closed and nothing sends the approval: sending %v, %q", m.sending, m.status)
	}
}
