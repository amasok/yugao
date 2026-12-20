// Command demodata makes a made-up repository with three local reviews in it, for the
// screenshots and the GIF of the documentation (docs/images). It never talks to GitHub:
// the repository has no remote, and the reviews are written through the use cases, as the
// TUI (user:tui) and an agent through the CLI (agent:cli) write them.
//
// Use it through scripts/demodata/env.sh (sourced by screenshot.sh and try.sh), which
// builds yugao and this command, points HOME and XDG_* at a temporary directory and runs
// it there. The folder given must not exist, and both it and $XDG_CONFIG_HOME
// must be in the temporary directory ($TMPDIR), so that no real repository or setting is
// touched. The commits are by a made-up author, with git's global settings not read.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/wire"
)

func main() {
	dir := flag.String("dir", "", "the new folder to make the repository in (must not exist, in $TMPDIR)")
	lang := flag.String("lang", "ja", "the language of the titles and comments: ja or en")
	flag.Parse()
	if *dir == "" {
		fmt.Fprintln(os.Stderr, "demodata: -dir is required")
		os.Exit(2)
	}
	w, ok := wordsOf[*lang]
	if !ok {
		fmt.Fprintln(os.Stderr, "demodata: -lang is ja or en")
		os.Exit(2)
	}
	if err := run(context.Background(), *dir, w); err != nil {
		fmt.Fprintln(os.Stderr, "demodata:", err)
		os.Exit(1)
	}
}

// RepoName is the name of the made-up repository's folder in the folder given.
const RepoName = "tasknote"

func run(ctx context.Context, dir string, w words) error {
	if err := checkPlaces(dir, os.Getenv("XDG_CONFIG_HOME"), os.TempDir()); err != nil {
		return err
	}
	repo := filepath.Join(dir, RepoName)
	if err := os.MkdirAll(repo, 0o700); err != nil {
		return err
	}
	g := gitRepo(repo)
	if err := g.base(); err != nil {
		return err
	}
	s, err := wire.Open(ctx, repo)
	if err != nil {
		return err
	}
	defer s.Close()
	d := demo{ctx: ctx, g: g, rv: s.Review, w: w}
	for _, step := range []func() error{d.fresh, d.agentsTurn, d.handedBack} {
		if err := step(); err != nil {
			return err
		}
	}
	// The agent works on the branch of the review the GIF opens (the newest, at the top).
	return g.run("switch", "-q", "feat/due-date")
}

// checkPlaces refuses a folder that is there already, and a folder or settings folder
// outside tmp: demodata writes a repository and a store, and must never write a real one.
func checkPlaces(dir, config, tmp string) error {
	if _, err := os.Lstat(dir); err == nil {
		return fmt.Errorf("%s already exists (give a new folder)", dir)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if config == "" {
		return errors.New("XDG_CONFIG_HOME is not set (point it at a temporary folder)")
	}
	for _, p := range []string{dir, config} {
		abs, err := filepath.Abs(p)
		if err != nil {
			return err
		}
		if !within(abs, tmp) {
			return fmt.Errorf("%s is not in the temporary directory %s", p, tmp)
		}
	}
	return nil
}

func within(p, dir string) bool {
	rel, err := filepath.Rel(filepath.Clean(dir), p)
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) &&
		!filepath.IsAbs(rel)
}

// gitRepo is the made-up repository's folder.
type gitRepo string

// run runs git in the repository as the made-up author, with no global or system settings.
func (g gitRepo) run(args ...string) error {
	cmd := exec.Command("git", args...)
	cmd.Dir = string(g)
	cmd.Env = append(gitless(os.Environ()),
		"GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=Demo Agent", "GIT_AUTHOR_EMAIL=agent@example.com",
		"GIT_COMMITTER_NAME=Demo Agent", "GIT_COMMITTER_EMAIL=agent@example.com")
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("git %s: %v: %s", strings.Join(args, " "), err, out)
	}
	return nil
}

// gitless is env without git's own variables (GIT_DIR, GIT_WORK_TREE, GIT_INDEX_FILE…):
// set by a hook or a worktree, they would make git write that repository, not the made-up one.
func gitless(env []string) []string {
	var out []string
	for _, kv := range env {
		if !strings.HasPrefix(kv, "GIT_") {
			out = append(out, kv)
		}
	}
	return out
}

// commit writes files (path → content) and commits them with msg on the current branch.
func (g gitRepo) commit(files map[string]string, msg ...string) error {
	for path, content := range files {
		if err := os.WriteFile(filepath.Join(string(g), path), []byte(content), 0o600); err != nil {
			return err
		}
		if err := g.run("add", path); err != nil {
			return err
		}
	}
	args := []string{"commit", "-q"}
	for _, m := range msg {
		args = append(args, "-m", m)
	}
	return g.run(args...)
}

// The made-up repository: a small to-do list in Go.
const (
	taskGo = `package main

import "time"

// Task is one thing to do.
type Task struct {
	Title string
	Due   time.Time
	Done  bool
}
`
	mainGo = `package main

import (
	"fmt"
	"os"
)

func main() {
	tasks, err := load("tasks.json")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	for _, t := range tasks {
		fmt.Println(t.Title)
	}
}
`
	loadGo = `package main

import (
	"encoding/json"
	"os"
)

// load reads the tasks from the JSON file path.
func load(path string) ([]Task, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var tasks []Task
	return tasks, json.Unmarshal(b, &tasks)
}
`
	readme = "# tasknote\n\nA small to-do list for the terminal.\n"
)

// base makes the repository with its first commit on main.
func (g gitRepo) base() error {
	if err := g.run("init", "-q", "-b", "main"); err != nil {
		return err
	}
	return g.commit(map[string]string{"task.go": taskGo, "main.go": mainGo, "load.go": loadGo,
		"README.md": readme}, "Start tasknote")
}

type demo struct {
	ctx context.Context
	g   gitRepo
	rv  *app.Review
	w   words
}

// words are the titles, descriptions and comments of the reviews, in the language of the
// screenshots (docs/images in Japanese, docs/images/en in English).
type words struct {
	dueTitle, dueBody, dueSort, dueShow, dueFixed, dueReply, dueRequest string
	emptyTitle, emptyBody, emptyComment                                 string
	usageTitle, usageBody                                               string
}

var wordsOf = map[string]words{
	"ja": {
		dueTitle:     "期限の近い順に並べる",
		dueBody:      "一覧を期限の近い順に並べます。\n\n- `byDue` を足して、表示の前に並べ替えます",
		dueSort:      "期限のないタスク (Due がゼロ) が先頭に来てしまいます。後ろに回してください",
		dueShow:      "一覧に期限も出せますか",
		dueFixed:     "期限のないタスクを後ろに回しました (SliceStable で、同じ期限の順も保ちます)",
		dueReply:     "表示の形を変えると、ほかのコマンドの出力も変わります。別の変更にしてよいですか",
		dueRequest:   "期限のないタスクを後ろに回しました。期限の表示は別の変更にしたいので、スレッドに返事をしました",
		emptyTitle:   "題のないタスクを断る",
		emptyBody:    "題が空のタスクを保存しないようにします",
		emptyComment: "空白だけの題も断ってください (strings.TrimSpace)",
		usageTitle:   "README に使い方を書く",
		usageBody:    "README に、一覧と追加のコマンドの例を書きます",
	},
	"en": {
		dueTitle:     "Sort the tasks by their due date",
		dueBody:      "Lists the tasks with the nearest due date first.\n\n- Adds `byDue` and sorts before showing them",
		dueSort:      "Tasks with no due date (a zero Due) come first. Put them last",
		dueShow:      "Can the list show the due dates too?",
		dueFixed:     "Tasks with no due date go last now (SliceStable keeps the order of the same dates)",
		dueReply:     "Showing the dates changes the output of the other commands too. May it be another change?",
		dueRequest:   "Tasks with no due date go last now. I answered on the thread: showing the dates would be another change",
		emptyTitle:   "Refuse a task with no title",
		emptyBody:    "Tasks with an empty title are not saved",
		emptyComment: "Refuse a title of only spaces too (strings.TrimSpace)",
		usageTitle:   "Write how to use it in the README",
		usageBody:    "The README gets examples of the commands to list and to add",
	},
}

// branch makes name from main with one commit of files.
func (d demo) branch(name, msg string, files map[string]string) error {
	if err := d.g.run("switch", "-q", "-c", name, "main"); err != nil {
		return err
	}
	return d.g.commit(files, msg)
}

func (d demo) start(head, title, body string) (string, error) {
	c, err := d.rv.StartReview(d.ctx, actor.AgentCLI, app.StartInput{Head: head, Base: "main", Title: title, Body: body})
	return string(c.ID), err
}

func (d demo) comment(change, path string, line int, body string) (string, error) {
	th, err := d.rv.AddComment(d.ctx, actor.UserTUI, app.CommentInput{Change: change, Path: path, Line: line, Body: body})
	return string(th.ID), err
}

const sortV1 = `package main

import "sort"

// byDue sorts the tasks by their due date.
func byDue(tasks []Task) {
	sort.Slice(tasks, func(i, j int) bool {
		return tasks[i].Due.Before(tasks[j].Due)
	})
}
`

const sortV2 = `package main

import "sort"

// byDue sorts the tasks by their due date, the tasks with no date last.
func byDue(tasks []Task) {
	sort.SliceStable(tasks, func(i, j int) bool {
		a, b := tasks[i].Due, tasks[j].Due
		if a.IsZero() != b.IsZero() {
			return b.IsZero()
		}
		return a.Before(b)
	})
}
`

// handedBack is feat/due-date in its second round: the user commented, the agent fixed one
// thread in a fix commit, answered the other and handed it back (the user's turn).
func (d demo) handedBack() error {
	main := strings.Replace(mainGo, "\tfor _, t := range tasks {", "\tbyDue(tasks)\n\tfor _, t := range tasks {", 1)
	if err := d.branch("feat/due-date", "Sort the tasks by their due date",
		map[string]string{"sort.go": sortV1, "main.go": main}); err != nil {
		return err
	}
	id, err := d.start("feat/due-date", d.w.dueTitle, d.w.dueBody)
	if err != nil {
		return err
	}
	sortTh, err := d.comment(id, "sort.go", 7, d.w.dueSort)
	if err != nil {
		return err
	}
	showTh, err := d.comment(id, "main.go", 16, d.w.dueShow)
	if err != nil {
		return err
	}
	if _, err := d.rv.HandOff(d.ctx, actor.UserTUI, id); err != nil {
		return err
	}
	if err := d.g.commit(map[string]string{"sort.go": sortV2},
		"Put the tasks with no due date last", "Yugao-Thread: "+sortTh); err != nil {
		return err
	}
	if _, err := d.rv.MarkAddressed(d.ctx, actor.AgentCLI, sortTh, nil, d.w.dueFixed); err != nil {
		return err
	}
	if _, err := d.rv.Reply(d.ctx, actor.AgentCLI, showTh, d.w.dueReply); err != nil {
		return err
	}
	_, _, err = d.rv.RequestReview(d.ctx, actor.AgentCLI, "", id, d.w.dueRequest)
	return err
}

// agentsTurn is fix/empty-title, handed to the agent with one comment (the agent's turn).
func (d demo) agentsTurn() error {
	task := taskGo + `
// Valid reports whether the task can be saved.
func (t Task) Valid() bool {
	return t.Title != ""
}
`
	if err := d.branch("fix/empty-title", "Refuse a task with no title", map[string]string{"task.go": task}); err != nil {
		return err
	}
	id, err := d.start("fix/empty-title", d.w.emptyTitle, d.w.emptyBody)
	if err != nil {
		return err
	}
	if _, err := d.comment(id, "task.go", 14, d.w.emptyComment); err != nil {
		return err
	}
	_, err = d.rv.HandOff(d.ctx, actor.UserTUI, id)
	return err
}

// fresh is docs/usage, just started by the agent (the user's turn, round 1).
func (d demo) fresh() error {
	doc := readme + "\n## Usage\n\n```sh\ntasknote            # list the tasks, the nearest due date first\ntasknote add \"Buy milk\" --due 2027-01-10\n```\n"
	if err := d.branch("docs/usage", "Write how to use it in the README", map[string]string{"README.md": doc}); err != nil {
		return err
	}
	_, err := d.start("docs/usage", d.w.usageTitle, d.w.usageBody)
	return err
}
