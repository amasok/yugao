package github

import "testing"

func TestAttackSameToken(t *testing.T) {
	mk := func(tok, ep string) *Client {
		c, err := New(tok, WithEndpoint(ep))
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	a := mk("gho_abc", "http://x/graphql")
	cases := []struct {
		name string
		o    *Client
		want bool
	}{
		{"same", mk("gho_abc", "http://x/graphql"), true},
		{"other token", mk("gho_abd", "http://x/graphql"), false},
		{"prefix", mk("gho_ab", "http://x/graphql"), false},
		{"longer", mk("gho_abcd", "http://x/graphql"), false},
		{"other endpoint", mk("gho_abc", "http://y/graphql"), false},
		{"nil", nil, false},
	}
	for _, c := range cases {
		if got := a.SameToken(c.o); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
	var nilc *Client
	if nilc.SameToken(a) || nilc.SameToken(nil) {
		t.Error("a nil client is the same as nothing")
	}
}
