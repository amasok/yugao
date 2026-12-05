package cli

import (
	"context"
	"fmt"
	"strings"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/spf13/cobra"
)

// StatusOpener builds the status of where the command runs, opening nothing to write
// (openspec/changes/archive/2026-12-05-status-jsondesign.md 1・6 章).
type StatusOpener func(ctx context.Context) (*app.Status, error)

// StatusCommand is `yugao status [--json]`: the state of the changes and their
// operations, only read. It has no writer: it writes nothing, so it is not agent:cli's.
func StatusCommand(open StatusOpener) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "status",
		Short: "変更と送り出しの状態を出す (読むだけ。リポジトリの外では登録したリポジトリ)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			s, err := open(cmd.Context())
			if err != nil {
				return err
			}
			st, err := s.Read(cmd.Context())
			if err != nil {
				return err
			}
			if asJSON {
				return writeJSON(cmd, st)
			}
			writeStatus(cmd, st)
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "JSON で出す")
	return cmd
}

// markText is how a row's mark is shown (as the cross-repo view shows it).
var markText = map[string]string{
	readmodel.MarkFailed:   "✗ 失敗",
	readmodel.MarkHeld:     "⏸ 保留",
	readmodel.MarkSending:  "⇡ 送り出し中",
	readmodel.MarkUser:     "● あなたの番",
	readmodel.MarkAgent:    "◆ エージェント",
	readmodel.MarkPRClosed: "✗ PR 閉じた",
}

// writeStatus writes st as short lines (design.md 5 章).
func writeStatus(cmd *cobra.Command, st readmodel.Status) {
	w := out(cmd)
	folder := st.Mode == readmodel.StatusFolder
	if st.Note != "" {
		fmt.Fprintln(w, st.Note)
	}
	lines := 0
	for _, r := range st.Repos {
		prefix := ""
		if folder {
			prefix = r.Name + "  "
		}
		if r.Status != readmodel.CrossOK {
			fmt.Fprintln(w, prefix+r.Reason)
			lines++
			continue
		}
		for _, row := range r.Rows {
			var notes []string
			if row.Awaiting > 0 {
				notes = append(notes, fmt.Sprintf("返事がまだ %d", row.Awaiting))
			}
			if row.Unresolved > 0 {
				notes = append(notes, fmt.Sprintf("未解決 %d", row.Unresolved))
			}
			mark := markText[row.Mark]
			if mark == "" {
				mark = "?"
			}
			fmt.Fprintf(w, "%s%s  %s  %s", prefix, mark, row.Head, row.Title)
			if len(notes) > 0 {
				fmt.Fprint(w, "  "+strings.Join(notes, "・"))
			}
			fmt.Fprintln(w)
			lines++
		}
		if r.More > 0 {
			fmt.Fprintf(w, "%sほか %d 件\n", prefix, r.More)
			lines++
		}
	}
	if lines == 0 && st.Note == "" {
		fmt.Fprintln(w, "変更はありません")
		return
	}
	t := st.Totals
	fmt.Fprintf(w, "\nあなたの番・保留・失敗 %d 件 (エージェント %d・送り出し中 %d)。承認は yugao (TUI) で開きます\n",
		t.NeedsYou, t.Agent, t.Sending)
}
