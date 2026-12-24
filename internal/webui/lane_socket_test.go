//go:build unix

package webui

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// The socket makes a token of /l/<lane> without opening a section; the web of one
// repository refuses it (#221 openspec/changes/archive/2026-12-19-approval-lane
// design-ui.md 3 章).
func TestLaneSocket(t *testing.T) {
	t.Parallel()
	se := newSockEnv(t)
	c := newCross(t, se.mark)
	serveSockets(t, c, se.dirs)
	u, err := RequestURL(context.Background(), se.rtEnv, "/l/prj-a")
	if err != nil {
		t.Fatal(err)
	}
	pu, err := url.Parse(u)
	if err != nil || pu.Path != "/l/prj-a" || !strings.HasPrefix(pu.RawQuery, "t=") {
		t.Fatalf("url %s %v", u, err)
	}
	if code, _, _ := getStatus(t, freshClient(t), c.srv, "/l/prj-a?"+pu.RawQuery); code != http.StatusOK {
		t.Errorf("use = %d", code)
	}
	if c.section("acme/api").Open || c.section("acme/web").Open {
		t.Error("a section was opened for a lane")
	}
	for _, p := range []string{"/l/a%2Fb", "/l/..", "/l/a/b"} {
		_, err := RequestURL(context.Background(), se.rtEnv, p)
		var sock *SocketError
		if !errors.As(err, &sock) || sock.Code != CodeBadPath {
			t.Errorf("%s: %v", p, err)
		}
	}
	f := newFixture(t)
	if _, err := f.srv.SocketRequest(context.Background(), SocketOpURL, "/l/prj-a"); ErrorCode(err) != CodeNotRegistered {
		t.Errorf("one repository: %v", err)
	}
}
