package main

import (
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/wire"
)

// The TUI's use cases are interfaces (#147): a service that is not there (nil, as the
// MCP server's Publish and FastForward) stays nil in them, and the screen offers nothing
// for it. Only the ones there are given.
func TestRepoOptionsKeepNil(t *testing.T) {
	t.Parallel()
	o := repoOptions(&wire.Services{}, screenOptions{})
	if o.Review != nil || o.Query != nil || o.Publish != nil || o.Sync != nil || o.FastForward != nil {
		t.Fatalf("a nil service is not nil in the options: %#v %#v %#v %#v %#v",
			o.Review, o.Query, o.Publish, o.Sync, o.FastForward)
	}
	if o, _ := treeOptions(&wire.Services{}, screenOptions{}); o.Cleanup != nil {
		t.Fatalf("a nil cleanup is not nil in the options: %#v", o.Cleanup)
	}
	s := &wire.Services{Review: &app.Review{}, Sync: &app.Sync{}}
	o = repoOptions(s, screenOptions{})
	if o.Review != s.Review || o.Sync != s.Sync || o.Publish != nil || o.FastForward != nil || o.Query != nil {
		t.Fatalf("options = %#v", o)
	}
}
