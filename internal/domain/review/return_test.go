package review

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

// The turn comes back by itself only of one's own open change, on the agent's turn, with
// nothing awaiting it and a round open; the reviewed head and the round's number stay.
func TestReturnTurn(t *testing.T) {
	for _, tc := range []struct {
		role    Role
		state   State
		turn    Turn
		waiting int
		round   string // open, closed, none
		want    bool
	}{
		{RoleMine, StateOpen, TurnAgent, 0, "open", true},
		{RoleMine, StateOpen, TurnAgent, 1, "open", false},
		{RoleMine, StateOpen, TurnUser, 0, "open", false},
		{RoleMine, StatePublished, TurnAgent, 0, "open", false},
		{RoleMine, StateClosed, TurnAgent, 0, "open", false},
		{RoleTheirs, StateOpen, TurnAgent, 0, "open", false},
		{RoleMine, StateOpen, TurnAgent, 0, "closed", false},
		{RoleMine, StateOpen, TurnAgent, 0, "none", false},
	} {
		t.Run(fmt.Sprintf("%s %s %s %d %s", tc.role, tc.state, tc.turn, tc.waiting, tc.round), func(t *testing.T) {
			c := newChange()
			c.Role, c.State, c.Turn, c.Round, c.ReviewedOID = tc.role, tc.state, tc.turn, 3, strings.Repeat("9", 40)
			before := c
			r := &Round{Number: 3}
			switch tc.round {
			case "closed":
				r.ClosedBy = ClosedByTakeBack
			case "none":
				r = nil
			}
			now := t0.Add(time.Hour)
			if got := c.ReturnTurn(r, tc.waiting, now); got != tc.want {
				t.Fatalf("ReturnTurn = %v, want %v", got, tc.want)
			}
			if !tc.want {
				if c.Turn != before.Turn || !c.UpdatedAt.Equal(before.UpdatedAt) || r != nil && r.Returned() {
					t.Errorf("changed: %+v %+v", c, r)
				}
				return
			}
			if c.Turn != TurnUser || c.Round != 3 || c.ReviewedOID != before.ReviewedOID || !c.UpdatedAt.Equal(now) {
				t.Errorf("change = %+v", c)
			}
			if !r.Closed() || !r.Returned() || r.RequestedOID != "" || !r.RequestedAt.IsZero() || r.Message != "" {
				t.Errorf("round = %+v", r)
			}
		})
	}
}

// A round that came back by itself takes one request; the rounds ended otherwise take none.
func TestAddRequest(t *testing.T) {
	c := newChange()
	r, err := c.HandOff(true, t0)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.AddRequest(&r, "m", t0); !errors.Is(err, ErrUserTurn) {
		t.Errorf("on an open round: %v", err)
	}
	if !c.ReturnTurn(&r, 0, t0) {
		t.Fatal("not returned")
	}
	c.State = StatePublished
	if err := c.AddRequest(&r, "m", t0); !errors.Is(err, ErrUserTurn) {
		t.Errorf("published: %v", err)
	}
	c.State = StateOpen
	c.HeadOID = strings.Repeat("c", 40)
	if err := c.AddRequest(&r, "2 件答えました", t0); err != nil {
		t.Fatal(err)
	}
	if c.Turn != TurnUser || r.Returned() || r.RequestedOID != c.HeadOID || r.Message != "2 件答えました" || !r.RequestedAt.Equal(t0) {
		t.Errorf("after: %+v %+v", c, r)
	}
	if err := c.AddRequest(&r, "また", t0); !errors.Is(err, ErrUserTurn) || r.Message != "2 件答えました" {
		t.Errorf("twice: %v, %+v", err, r)
	}
	if r2 := (Round{Number: 1, ClosedBy: ClosedByTakeBack}); r2.Returned() || !errors.Is(c.AddRequest(&r2, "", t0), ErrUserTurn) {
		t.Error("a round taken back takes a request")
	}
}
