package wire

import (
	"errors"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
)

// #130: Close and the board's LinkUnverified do not take any non-empty signature as
// checked, in the MCP server's services and in the TUI's.

var forgedSig = strings.Repeat("ab", 32) // well-formed hex, not made with the key

// A published change whose pull request is open (no snapshot read) closes only when its
// link does not check out. The MCP services check with the link key too.
func TestCloseLinkVerifiedByEntry(t *testing.T) {
	t.Parallel()
	for _, entry := range []string{"tui", "mcp"} {
		t.Run(entry+"/good link", func(t *testing.T) {
			f := published(t)
			s := f.s
			if entry == "mcp" {
				s = f.openMCP(t)
			}
			if err := s.Review.Close(ctx, user, f.change); !errors.Is(err, review.ErrPROpen) {
				t.Errorf("close = %v, want ErrPROpen (a good link is checked)", err)
			}
		})
		t.Run(entry+"/forged signature", func(t *testing.T) {
			f := published(t)
			if _, err := f.db(t).Exec(`UPDATE changes SET pr_link_sig = ?`, forgedSig); err != nil {
				t.Fatal(err)
			}
			s := f.s
			if entry == "mcp" {
				s = f.openMCP(t)
			}
			if err := s.Review.Close(ctx, user, f.change); err != nil {
				t.Errorf("close = %v, want closed (a forged link is not checked out)", err)
			}
		})
	}
}

// The board shows a forged signature unverified and a good one verified, in both entries.
func TestBoardForgedSignatureUnverified(t *testing.T) {
	t.Parallel()
	for _, entry := range []string{"tui", "mcp"} {
		t.Run(entry, func(t *testing.T) {
			f := published(t)
			s := f.s
			if entry == "mcp" {
				s = f.openMCP(t)
			}
			board, err := s.Query.Board(ctx, user)
			if err != nil || len(board) != 1 || board[0].GH == nil || board[0].GH.LinkUnverified {
				t.Fatalf("good link: %+v, %v", board, err)
			}
			if _, err := f.db(t).Exec(`UPDATE changes SET pr_link_sig = ?`, forgedSig); err != nil {
				t.Fatal(err)
			}
			s2 := f.s
			if entry == "mcp" {
				s2 = f.openMCP(t)
			}
			board, err = s2.Query.Board(ctx, user)
			if err != nil || len(board) != 1 || board[0].GH == nil || !board[0].GH.LinkUnverified {
				t.Fatalf("forged: %+v, %v", board, err)
			}
		})
	}
}
