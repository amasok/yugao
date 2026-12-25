package cli

import (
	"bufio"
	"context"
	"fmt"
	"io"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/charmbracelet/x/ansi"
	"github.com/spf13/cobra"
)

// `yugao repos migrate --all` (#377, openspec/changes/archive/2026-12-25-store-auto-migrate design.md 6 章):
// the stores of an older yugao, of every registered repository, migrated to this build's
// version. It goes ahead unasked only when the user's settings allow it ([store] migrate
// = "auto", as the gate says); else it asks on a terminal, and elsewhere it does nothing.
// No flag skips the question: an agent's shell could pass one, and cannot write the
// settings.

// StoreMigrateGate is what lets `yugao repos migrate` go ahead.
type StoreMigrateGate struct {
	// Auto reports whether the settings' [store] migrate = "auto" is used (then nothing is
	// asked), and why it is not: a line to show, "" when it is used or just not set.
	Auto func(ctx context.Context) (auto bool, refused string)
	// Terminal reports whether the question can be asked: the standard input, and what
	// the question is written to (the standard error with --json, else the standard
	// output), are a terminal.
	Terminal func(asJSON bool) bool
}

var (
	tMigNeedAll    = i18n.New("--all を付けてください (登録したリポジトリの全部を移します)", "pass --all (the stores of all the registered repositories are migrated)")
	tMigNotAllowed = i18n.New(`端末で動かしてください。端末でない所から移すには、config.toml に [store] migrate = "auto" を書きます (store を移すのは、利用者が端末で確かめるか、設定で許してからです)`,
		`run it on a terminal; to migrate from elsewhere, set [store] migrate = "auto" in config.toml (stores are migrated only after you confirm it on a terminal, or allow it in the settings)`)
	tMigHead      = i18n.New("store を新しい版に移します:", "to migrate the stores to the new version:")
	tMigWarn      = i18n.New("移すと、古い yugao では開けなくなります。移す前の写しを、それぞれの store の隣の backups/ に作ります (ふつうは .git/yugao/backups/)", "once migrated, an older yugao cannot open them. A copy from before is made in backups/ beside each store (.git/yugao/backups/ as a rule)")
	tMigRowDone   = i18n.New("移しました (%[1]d → %[2]d)", "migrated (%[1]d → %[2]d)")
	tMigRowCopy   = i18n.New("写し: %s", "copy: %s")
	tMigRowNow    = i18n.New("もう新しい版です", "of the new version already")
	tMigRowCannot = i18n.New("移せません: %s", "not migrated: %s")
	tMigNone      = i18n.New("移す store はありません", "no store to migrate")
	tMigSum       = i18n.New("%[1]d 個のうち %[2]d 個を移しました", "migrated %[2]d of %[1]d")
	tMigSumLeft   = i18n.New("%[1]d 個のうち %[2]d 個を移しました。%[3]d 個は移せませんでした", "migrated %[2]d of %[1]d; %[3]d could not be migrated")
	tMigOldLeft   = i18n.NewN("版の古い store (か、版を読めない store) が %d 個残っています", "%d store of an older yugao (or one whose version could not be read) is left",
		"%d stores of an older yugao (or ones whose version could not be read) are left")
)

func (r *reposCmd) migrate() *cobra.Command {
	var all, asJSON bool
	cmd := hReposMigrate.set(&cobra.Command{
		Use: "migrate --all",
		Example: `  yugao repos migrate --all
  yugao repos migrate --all --json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if !all {
				return &ExitError{Code: ExitUsage, Err: i18n.Errorf(tMigNeedAll)}
			}
			return r.runMigrate(cmd, asJSON)
		},
	})
	cmd.Flags().BoolVar(&all, "all", false, hl(hfReposMigrateAll))
	cmd.Flags().BoolVar(&asJSON, "json", false, hl(hfReposMigrateJSON))
	return cmd
}

func (r *reposCmd) runMigrate(cmd *cobra.Command, asJSON bool) error {
	ctx, lang := cmd.Context(), Lang(cmd)
	errW := termsafe.Writer(cmd.ErrOrStderr())
	// The settings first, then the terminal: nothing is opened before one of them allows.
	auto, refused := false, ""
	if r.gate.Auto != nil {
		auto, refused = r.gate.Auto(ctx)
	}
	if refused != "" {
		fmt.Fprintln(errW, oneLine(refused))
	}
	if !auto && (r.gate.Terminal == nil || !r.gate.Terminal(asJSON)) {
		return &ExitError{Code: ExitUsage, Err: i18n.Errorf(tMigNotAllowed)}
	}
	s, err := r.open(ctx)
	if err != nil {
		return err
	}
	l, err := s.Stores(ctx)
	if err != nil {
		return err
	}
	// What people read: the standard output, or the standard error beside the JSON.
	w := out(cmd)
	if asJSON {
		w = errW
	}
	if l.Skipped > 0 {
		// Said first, on the standard error: their stores are not among those below.
		fmt.Fprintln(errW, tReposSkipped.N(lang, l.Skipped, l.Skipped))
	}
	todo, labelW := 0, 0
	for _, m := range l.Repos {
		labelW = max(labelW, ansi.StringWidth(oneLine(m.Label())))
		if m.Result == readmodel.StoreOlder {
			todo++
		}
	}
	if !auto && todo > 0 {
		fmt.Fprintln(w, tMigHead.In(lang))
		for _, m := range l.Repos {
			if m.Result == readmodel.StoreOlder {
				fmt.Fprintf(w, "  %s  %d → %d\n", pad(oneLine(m.Label()), labelW), m.From, l.Version)
			}
		}
		fmt.Fprintln(w, tMigWarn.In(lang))
		if !confirmOn(w, bufio.NewReader(cmd.InOrStdin()), tReposConfirm.In(lang)) {
			fmt.Fprintln(w, tReposCancelled.In(lang))
			return oldLeft(l)
		}
	}
	done, failed := 0, 0
	for i, m := range l.Repos {
		if m.Result == readmodel.StoreOlder {
			if err := ctx.Err(); err != nil {
				return err
			}
			m = s.MigrateStore(ctx, m)
			if m.Result == readmodel.StoreOlder {
				// (never: a migration ends as one of the three)
				m.Result = readmodel.StoreNotMigrated
			}
			l.Repos[i] = m
			switch m.Result {
			case readmodel.StoreMigrated:
				done++
			case readmodel.StoreNotMigrated:
				failed++
			}
		}
		if !asJSON {
			fmt.Fprintln(w, pad(oneLine(m.Label()), labelW)+"  "+migrateLine(lang, m, l.Version))
		}
	}
	if asJSON {
		if err := writeJSON(cmd, l); err != nil {
			return err
		}
	} else {
		writeMigrateSum(w, lang, todo, done, failed)
	}
	return oldLeft(l)
}

// migrateLine is how the migration of m ended, on a line after its name.
func migrateLine(lang i18n.Lang, m readmodel.StoreMigration, version int) string {
	switch {
	case m.Result == readmodel.StoreMigrated && m.Backup != "":
		return tMigRowDone.F(lang, m.From, version) + "  " + tMigRowCopy.F(lang, oneLine(m.Backup))
	case m.Result == readmodel.StoreMigrated:
		return tMigRowDone.F(lang, m.From, version)
	case m.Result == readmodel.StoreCurrent:
		return tMigRowNow.In(lang)
	}
	why := oneLine(m.Detail)
	if why == "" {
		why = m.Reason
	}
	if !m.Old {
		// Nothing of an older yugao is there (no store, not on this computer, a newer one).
		return why
	}
	return tMigRowCannot.F(lang, why)
}

func writeMigrateSum(w io.Writer, lang i18n.Lang, todo, done, failed int) {
	switch {
	case todo == 0:
		fmt.Fprintln(w, tMigNone.In(lang))
	case failed == 0:
		fmt.Fprintln(w, tMigSum.F(lang, todo, done))
	default:
		fmt.Fprintln(w, tMigSumLeft.F(lang, todo, done, failed))
	}
}

// oldLeft is the error repos migrate ends with (exit code 1) while a store of an older
// yugao is left, or one whose version could not be read (an entry of the registration
// that could not be read is one); nil when none is.
func oldLeft(l readmodel.StoreMigrations) error {
	n := l.Skipped
	for _, m := range l.Repos {
		if m.Old {
			n++
		}
	}
	if n == 0 {
		return nil
	}
	return &ExitError{Code: 1, Err: i18n.ErrorfN(tMigOldLeft, n, n)}
}
