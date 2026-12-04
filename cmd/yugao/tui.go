package main

import (
	"errors"
	"os"
	"os/exec"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/term"
	"github.com/spf13/cobra"

	"github.com/amasok/yugao/internal/config"
	"github.com/amasok/yugao/internal/tui"
	"github.com/amasok/yugao/internal/wire"
)

// tuiCommand is `yugao tui`: the user's review of the repository of the current
// directory. `yugao` with no command runs it too.
func tuiCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "tui",
		Short: "このリポジトリのレビューを TUI で開く",
		Args:  cobra.NoArgs,
		RunE:  runTUI,
	}
}

func runTUI(cmd *cobra.Command, _ []string) error {
	ctx := cmd.Context()
	// Before opening (making) the store: without a terminal, say what to do instead.
	if !term.IsTerminal(os.Stdin.Fd()) || !term.IsTerminal(os.Stdout.Fd()) {
		return errors.New("TUI は端末で開いてください。エージェントからは yugao review・yugao thread・yugao diff (または yugao mcp) を使います")
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	dir, err := os.Getwd()
	if err != nil {
		return err
	}
	theme := tui.ThemeFor(cfg.UI.Theme) // before the TUI takes the terminal
	s, err := wire.Open(ctx, dir)
	if err != nil {
		return err
	}
	defer s.Close()
	return tui.Run(ctx, tui.Options{
		Review:      s.Review,
		Query:       s.Query,
		Publish:     s.Publish,
		Sync:        s.Sync,
		FastForward: s.FastForward,
		DataVersion: s.DataVersion,
		RunEditor:   runEditor,
		Theme:       theme,
	})
}

// editorCommand is $VISUAL, $EDITOR or vi, split on spaces ("code --wait").
func editorCommand() []string {
	for _, v := range []string{"VISUAL", "EDITOR"} {
		if f := strings.Fields(os.Getenv(v)); len(f) > 0 {
			return f
		}
	}
	return []string{"vi"}
}

// runEditor opens path in the user's editor while the TUI is suspended.
func runEditor(path string, done func(error) tea.Msg) tea.Cmd {
	args := editorCommand()
	if _, err := exec.LookPath(args[0]); err != nil {
		return func() tea.Msg { return done(errors.New("エディター (" + args[0] + ") が見つかりません")) }
	}
	return tea.ExecProcess(exec.Command(args[0], append(args[1:], path)...), done)
}
