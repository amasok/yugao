package mcpserver

import (
	"context"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/i18n"
)

// withLang runs the rest of the test with i18n's default language l (the language
// readmodel's text is made in, which the root sets to the server's: design.md 4.3, 7 章),
// and puts it back to Japanese after it. Not with t.Parallel (t.Setenv forbids it): the
// default is the process's.
func withLang(t *testing.T, l i18n.Lang) {
	t.Helper()
	t.Setenv("YUGAO_LANG", l.String())
	i18n.SetDefault(l)
	t.Cleanup(func() { i18n.SetDefault(i18n.Ja) })
}

var tLangTestFailed = i18n.New("失敗しました: %s", "it failed: %s")

type langTestIn struct {
	Field bool `json:"field,omitempty"`
}

type langTestOut struct {
	OK bool `json:"ok"`
}

// langTestSession is a server in l with one tool, fail, whose handler returns an error
// made of a pair (wrapped in app.InputError when field), and a client connected to it.
func langTestSession(t *testing.T, l i18n.Lang) *mcp.ClientSession {
	t.Helper()
	s := &Server{Lang: l, Version: "test"}
	srv := s.New()
	addTool(s, srv, &mcp.Tool{Name: "fail", Description: "fails"}, false,
		func(_ context.Context, _ actor.Actor, in langTestIn) (langTestOut, error) {
			err := i18n.Errorf(tLangTestFailed, "x\x1b[31m")
			if in.Field {
				return langTestOut{}, &app.InputError{Field: "change", Err: err}
			}
			return langTestOut{}, err
		})
	ctx := context.Background()
	st, ct := mcp.NewInMemoryTransports()
	ss, err := srv.Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ss.Close() })
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "c", Version: "1"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	return cs
}

// The errors of the tools are written in Server.Lang (the wrapper, toolError), not in
// i18n's default: a server started in English answers in English even while the default
// is Japanese, and the other way round. They stay terminal-safe.
func TestToolErrorsInServerLang(t *testing.T) {
	for _, c := range []struct {
		server, def i18n.Lang
		want        string
	}{
		{i18n.En, i18n.Ja, "it failed: x[31m"},
		{i18n.Ja, i18n.En, "失敗しました: x[31m"},
	} {
		t.Run(c.server.String(), func(t *testing.T) {
			withLang(t, c.def)
			cs := langTestSession(t, c.server)
			res := call(t, cs, "fail", map[string]any{}, nil)
			if !res.IsError || text(res) != c.want {
				t.Errorf("error = %v %q, want %q", res.IsError, text(res), c.want)
			}
			res = call(t, cs, "fail", map[string]any{"field": true}, nil)
			if !res.IsError || text(res) != "change: "+c.want {
				t.Errorf("input error = %v %q, want %q", res.IsError, text(res), "change: "+c.want)
			}
		})
	}
}

// toolError writes an error without pairs as it is.
func TestToolErrorPlain(t *testing.T) {
	err := toolError(i18n.En, &app.InputError{Field: "path", Err: errPlain("bad\x07 path")})
	if err.Error() != "path: bad path" {
		t.Errorf("toolError = %q", err)
	}
}

type errPlain string

func (e errPlain) Error() string { return string(e) }
