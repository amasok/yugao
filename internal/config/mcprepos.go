package config

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/settings"
	"github.com/amasok/yugao/internal/termsafe"
)

// maxChainLinks is the most links the way to config.toml may pass (design.md 6 章 の 1),
// as the system's own bound on resolving a path.
const maxChainLinks = 40

// errChain is a way to config.toml that cannot be followed within the bounds.
var errChain = errors.New("config: the way to the settings file cannot be followed")

// checkMCPRepos keeps [mcp] repos of cfg, read from path (the open file fi), only when
// they may be used (openspec/changes/archive/2026-12-15-mcp-repos design.md 1 章, 6 章): at most
// MaxMCPRepos, from a file no one else can write, whose way from path (ReadChain) is
// known and ends at the file that was read. Otherwise Repos is emptied and
// MCPReposRefused says why. The names' form and where the file is are the MCP server's to
// check (internal/wire).
func checkMCPRepos(cfg *settings.Config, path string, fi fs.FileInfo) {
	if len(cfg.MCP.Repos) == 0 {
		cfg.MCP.Repos = nil
		return
	}
	refuse := func(t i18n.Text) {
		cfg.MCP.Repos, cfg.ReadChain, cfg.MCPReposRefused = nil, nil, t.In(i18n.Default())
	}
	if len(cfg.MCP.Repos) > settings.MaxMCPRepos {
		refuse(tMCPReposTooMany)
		return
	}
	if writableByOthers(fi) {
		refuse(tConfigWritable)
		return
	}
	chain, ok := checkedChain(path, fi)
	if !ok {
		refuse(tConfigChain)
		return
	}
	cfg.ReadChain = chain
}

// approveProposalSet finds, in settings that cannot be parsed, a line that turns [review]
// approve_proposal on: only who wrote it is told that it is not used. It turns nothing on.
var approveProposalSet = regexp.MustCompile(`(?m)^[^#\n]*\bapprove_proposal["']?[ \t]*=[ \t]*["']?true\b`)

// checkApproveProposal keeps [review] approve_proposal of cfg, read from path (the open
// file fi), only from a file no one else can write whose way (ReadChain) is known;
// otherwise it is off and ApproveProposalRefused says why. The way is kept whatever became
// of [mcp] repos, whose refusal empties it: internal/wire refuses the setting without it.
// Called after checkMCPRepos.
func checkApproveProposal(cfg *settings.Config, path string, fi fs.FileInfo) {
	if !cfg.Review.ApproveProposal {
		return
	}
	refuse := func(t i18n.Text) {
		cfg.Review.ApproveProposal, cfg.ApproveProposalRefused = false, t.In(i18n.Default())
	}
	if writableByOthers(fi) {
		refuse(tConfigWritable)
		return
	}
	chain, ok := checkedChain(path, fi)
	if !ok {
		refuse(tConfigChain)
		return
	}
	cfg.ReadChain = chain
}

// checkStoreMigrate keeps [store] migrate = "auto" of cfg, read from path (the open file
// fi), on checkApproveProposal's conditions; otherwise it is "ask" and StoreMigrateRefused
// says why. "" is made "ask". Called after checkMCPRepos (whose refusal empties the way).
func checkStoreMigrate(cfg *settings.Config, path string, fi fs.FileInfo) {
	if !cfg.Store.Auto() {
		cfg.Store.Migrate = settings.StoreMigrateAsk
		return
	}
	refuse := func(t i18n.Text) {
		cfg.Store.Migrate, cfg.StoreMigrateRefused = settings.StoreMigrateAsk, t.In(i18n.Default())
	}
	if writableByOthers(fi) {
		refuse(tConfigWritable)
		return
	}
	chain, ok := checkedChain(path, fi)
	if !ok {
		refuse(tConfigChain)
		return
	}
	cfg.ReadChain = chain
}

// checkNotify keeps [agent] notify = "paste" or "submit" of cfg, read from path (the open
// file fi), on checkApproveProposal's conditions; otherwise it is "wait" and NotifyRefused
// says why. "" is made "wait". Called after checkMCPRepos (whose refusal empties the way).
func checkNotify(cfg *settings.Config, path string, fi fs.FileInfo) {
	if cfg.Agent.NotifyMode() == settings.NotifyWait {
		cfg.Agent.Notify = settings.NotifyWait
		return
	}
	refuse := func(t i18n.Text) {
		cfg.Agent.Notify, cfg.NotifyRefused = settings.NotifyWait, t.In(i18n.Default())
	}
	if writableByOthers(fi) {
		refuse(tConfigWritable)
		return
	}
	chain, ok := checkedChain(path, fi)
	if !ok {
		refuse(tConfigChain)
		return
	}
	cfg.ReadChain = chain
}

// openMarkShown is how much of a mark that is not known is shown.
const openMarkShown = 40

// checkOpenCommand keeps [open] command of cfg, read from path (the open file fi), when it
// is of the form (settings.CheckOpenCommand) and on checkApproveProposal's conditions;
// otherwise it is emptied and OpenCommandRefused says why (what is wrong with the form, with
// no more of the settings than a mark that is not known, made safe and cut). An empty
// command is not set. Called after checkMCPRepos (whose refusal empties the way).
func checkOpenCommand(cfg *settings.Config, path string, fi fs.FileInfo) {
	if len(cfg.Open.Command) == 0 {
		cfg.Open.Command = nil
		return
	}
	l := i18n.Default()
	refuse := func(why string) { cfg.Open.Command, cfg.OpenCommandRefused = nil, why }
	switch problem, mark := settings.CheckOpenCommand(cfg.Open.Command); problem {
	case settings.OpenOK:
	case settings.OpenTooMany:
		refuse(tOpenTooMany.F(l, settings.MaxOpenArgs))
		return
	case settings.OpenTooLong:
		refuse(tOpenTooLong.F(l, settings.MaxOpenArgBytes))
		return
	case settings.OpenControl:
		refuse(tOpenControl.In(l))
		return
	case settings.OpenProgramMark:
		refuse(tOpenProgramMark.In(l))
		return
	case settings.OpenUnknownMark:
		refuse(tOpenUnknownMark.F(l, termsafe.Clip(termsafe.Visible(mark), openMarkShown)))
		return
	case settings.OpenNoTarget:
		refuse(tOpenNoTarget.In(l))
		return
	default:
		refuse(tOpenProgram.In(l))
		return
	}
	if writableByOthers(fi) {
		refuse(tConfigWritable.In(l))
		return
	}
	chain, ok := checkedChain(path, fi)
	if !ok {
		refuse(tConfigChain.In(l))
		return
	}
	cfg.ReadChain = chain
}

// checkedChain is the way to path (ReadChain), and whether it is known and ends at the
// file that was read (fi): a link changed between the read and the walk is refused.
func checkedChain(path string, fi fs.FileInfo) ([]string, bool) {
	chain, err := ReadChain(path)
	if err != nil || len(chain) == 0 {
		return nil, false
	}
	end, err := os.Lstat(chain[len(chain)-1])
	if err != nil || !end.Mode().IsRegular() || !os.SameFile(end, fi) {
		return nil, false
	}
	return chain, true
}

// ReadChain is the way to path (design.md 6 章 の 1): its elements resolved one at a time
// with Lstat and Readlink, every link passed listed at its own place (a file's link and a
// folder's alike), then the real path at the end. At most maxChainLinks links are
// followed. A part that is not there is an error.
func ReadChain(path string) ([]string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	vol := filepath.VolumeName(abs)
	root := vol + string(filepath.Separator)
	cur := root
	todo := splitPath(abs[len(vol):])
	var chain []string
	links := 0
	for len(todo) > 0 {
		name := todo[0]
		todo = todo[1:]
		switch name {
		case "", ".":
			continue
		case "..":
			cur = filepath.Dir(cur)
			continue
		}
		next := filepath.Join(cur, name)
		fi, err := os.Lstat(next)
		if err != nil {
			return nil, err
		}
		if fi.Mode()&fs.ModeSymlink == 0 {
			cur = next
			continue
		}
		links++
		if links > maxChainLinks {
			return nil, errChain
		}
		chain = append(chain, next)
		target, err := os.Readlink(next)
		if err != nil {
			return nil, err
		}
		if filepath.IsAbs(target) {
			tv := filepath.VolumeName(target)
			cur = tv + string(filepath.Separator)
			target = target[len(tv):]
		}
		todo = append(splitPath(target), todo...)
	}
	return append(chain, cur), nil
}

// splitPath is p's elements.
func splitPath(p string) []string {
	return strings.FieldsFunc(p, func(r rune) bool { return r == '/' || r == filepath.Separator })
}
