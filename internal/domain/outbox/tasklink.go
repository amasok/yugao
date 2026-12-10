package outbox

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/i18n"
)

// The Asana task's link in a pull request's body (openspec/changes/archive/2026-12-05-asana-task-link
// design.md 1・3・4 章). The task is read from asagao's .asana.json at the top of the work
// tree the head branch is checked out in: a file a sandboxed agent can write. Only the
// digits of its task's gid are used, and the link is made of them here: no text of the
// file is ever a link, a body or a message.

// TaskFileName is asagao's file.
const TaskFileName = ".asana.json"

// MaxTaskFile is the most .asana.json may be (asagao's bound).
const MaxTaskFile = 64 << 10

// taskURLPrefix is the link's form: the gid alone makes it, and asagao finds the task in
// a body by it (https://app.asana.com/0/<project>/<task>).
const taskURLPrefix = "https://app.asana.com/0/0/"

// maxGID is the most digits of a gid.
const maxGID = 32

// ErrNoTaskFile is no .asana.json to read: the head is checked out nowhere, or its work
// tree has none. Nothing is shown.
var ErrNoTaskFile = errors.New("no .asana.json")

// ErrBadTaskLink is an approval with a task's link that TaskURL does not make.
var ErrBadTaskLink = i18n.Errorf(tBadTaskLink)

// TaskFileError is a .asana.json that is there and was not read; Why is yugao's words.
type TaskFileError struct{ Why string }

func (e *TaskFileError) Error() string { return e.Why }

// TaskFile is a .asana.json as read: its bytes, and where it is, to show (relative to the
// repository, made safe by the caller).
type TaskFile struct {
	Data  []byte
	Where string
}

// TaskGID is the task's gid in data (a .asana.json): "" with no why when it names no task,
// "" with why when it is not of asagao's form or its task is no gid.
func TaskGID(data []byte) (gid, why string) {
	if len(data) > MaxTaskFile || !utf8.Valid(data) {
		return "", TaskBadForm.In(i18n.Default())
	}
	var c struct {
		Project *string `json:"project"`
		Section *string `json:"section"`
		Task    *string `json:"task"`
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&c); err != nil {
		return "", TaskBadForm.In(i18n.Default())
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return "", TaskBadForm.In(i18n.Default())
	}
	if c.Task == nil {
		return "", ""
	}
	t := strings.TrimSpace(*c.Task)
	if t == "" {
		return "", ""
	}
	if !validGID(t) {
		return "", TaskBadGID.In(i18n.Default())
	}
	return t, ""
}

func validGID(s string) bool {
	if len(s) == 0 || len(s) > maxGID {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// TaskURL is the task's link of gid (a valid one).
func TaskURL(gid string) string { return taskURLPrefix + gid }

// ValidTaskLink reports whether link is a link TaskURL makes.
func ValidTaskLink(link string) bool {
	gid, ok := strings.CutPrefix(link, taskURLPrefix)
	return ok && validGID(gid)
}

// WithTaskLink is body with the line naming the Asana task in l ("Asana: <link>" in
// English, "Asana のタスク: <link>" in Japanese) at its end ("" link: body as it is).
func WithTaskLink(l i18n.Lang, body, link string) string {
	if link == "" {
		return body
	}
	line := tTaskLink.F(l, link)
	b := strings.TrimRight(body, " \t\r\n")
	if b == "" {
		return line
	}
	return b + "\n\n" + line
}

// asanaTaskRE is a task's link as asagao finds it in a body: the old form (0/<project>/
// <task>, /f after it or not) and the new (1/<workspace>/(project/<p>/)?task/<task>).
var asanaTaskRE = regexp.MustCompile(`https://app\.asana\.com/(?:0/[0-9]+/([0-9]+)|1/[0-9]+/(?:project/[0-9]+/)?task/([0-9]+))(?:/f)?`)

// HasTask reports whether body has a link of the task gid already (the gid the very same,
// not a part of a longer one).
func HasTask(body, gid string) bool {
	for _, m := range asanaTaskRE.FindAllStringSubmatchIndex(body, -1) {
		end := m[1]
		if end < len(body) && body[end] >= '0' && body[end] <= '9' {
			continue
		}
		for _, g := range [][2]int{{m[2], m[3]}, {m[4], m[5]}} {
			if g[0] >= 0 && body[g[0]:g[1]] == gid {
				return true
			}
		}
	}
	return false
}
