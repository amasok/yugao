package app

// The openspec changes of a review (openspec/changes/archive/2026-12-17-tui-redesign design-review.md 7.1,
// design.md 7.2): found by name in the pull request's description and its GitHub comments,
// and by the paths of its diff (#300), read from git's objects only (never the working
// tree), from the two commits yugao decides: the head (the files of the diff) and the
// default branch's remote-tracking ref (the others). The text never picks an oid.

import (
	"context"
	"path"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The limits of the openspec tab (design.md 7.2).
const (
	maxSpecChanges  = 8
	maxSpecFiles    = 64
	maxSpecDepth    = 4
	MaxSpecFile     = 256 << 10
	maxSpecComments = 200
	maxSpecPlaces   = 3
	maxSpecListing  = 4096
	specRoot        = "openspec/changes"
	specArchive     = "archive"
)

var (
	// specNameForm is what a change's name may be: no ".", "..", "/" or capital.
	specNameForm = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,99}$`)
	// specPathForm finds openspec/changes/<name> and openspec/changes/archive/<name>, as
	// far as a name's characters go (specPaths looks at what follows).
	specPathForm = regexp.MustCompile(`openspec/changes/(?:(archive)/)?([a-z0-9._-]+)`)
	// specDateForm is the date openspec puts before an archived change's name.
	specDateForm = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}-`)
	// specTickForm finds a word in backquotes.
	specTickForm = regexp.MustCompile("`([^`\n]{1,100})`")
)

var (
	errSpecName      = i18n.Errorf(tSpecBadName)
	errSpecNotFound  = i18n.Errorf(tSpecNotFound)
	errSpecNoFile    = i18n.Errorf(tSpecNoFile)
	errSpecKind      = i18n.Errorf(tSpecKind)
	errSpecNeedsName = i18n.Errorf(tSpecNeedsName)
)

// validSpecName reports whether name may be a change's name.
func validSpecName(name string) bool {
	return specNameForm.MatchString(name) && !strings.Contains(name, "..")
}

// specKey is a change: its name, and whether it is under archive/.
type specKey struct {
	name     string
	archived bool
}

func (k specKey) dir() string {
	if k.archived {
		return specRoot + "/" + specArchive + "/" + k.name
	}
	return specRoot + "/" + k.name
}

// How a change was found, in the order the changes are shown (each in the order found).
const (
	specByPath = iota // its path in a text
	specByDiff        // a file of the diff
	specByTick        // only a word in backquotes: a change only when a tree has it
)

// specCand is a change found: how, and where.
type specCand struct {
	key    specKey
	rank   int
	places []specPlace
}

// specPlace is where a name was found, and whether the viewer may be shown it.
type specPlace struct {
	readmodel.OpenspecPlace
	shown bool
}

// specText is one text the names are looked for in.
type specText struct {
	place readmodel.OpenspecPlace
	body  string
	shown bool
}

// specPaths are the changes line names by their paths. With a / after it the name is what
// is before the /. Without one (#300) it ends at the line's end, a space, a backquote or
// punctuation, less the dots of the sentence's end; one cut short (add-* or add-{a,b}) and
// a file (notes.md) are not names.
func specPaths(line string) []specKey {
	var out []specKey
	for _, m := range specPathForm.FindAllStringSubmatchIndex(line, -1) {
		k := specKey{name: line[m[4]:m[5]], archived: m[2] >= 0}
		if rest := line[m[5]:]; !strings.HasPrefix(rest, "/") {
			k.name = strings.TrimRight(k.name, ".")
			if !specNameEnds(rest) || strings.HasSuffix(k.name, "-") || strings.HasSuffix(k.name, "_") ||
				strings.HasSuffix(k.name, ".md") {
				continue
			}
		}
		if validSpecName(k.name) && (k.archived || k.name != specArchive) {
			out = append(out, k)
		}
	}
	return out
}

// specNameEnds reports whether a name with rest after it has ended there: a letter, or a
// sign that joins words or stands for some (add*, add{a,b}), means that what was read is
// only the head of something else. ** ends one in bold.
func specNameEnds(rest string) bool {
	if rest == "" || strings.HasPrefix(rest, "**") {
		return true
	}
	r, _ := utf8.DecodeRuneInString(rest)
	return unicode.IsSpace(r) || strings.ContainsRune("`<>|", r) || unicode.IsPunct(r) && !strings.ContainsRune(`\%@&*{`, r)
}

// specCands are the names texts give, in the order found, by their paths and by words in
// backquotes (which may be any word; only those a tree has are kept later).
func specCands(texts []specText) []*specCand {
	var out []*specCand
	at := map[specKey]*specCand{}
	add := func(k specKey, rank int, t specText, line int) {
		c := at[k]
		if c == nil {
			c = &specCand{key: k, rank: rank}
			at[k] = c
			out = append(out, c)
		}
		c.rank = min(c.rank, rank)
		p := t.place
		p.Line = line
		if n := len(c.places); n == 0 || c.places[n-1].OpenspecPlace != p {
			c.places = append(c.places, specPlace{OpenspecPlace: p, shown: t.shown})
		}
	}
	for _, t := range texts {
		for i, line := range strings.Split(t.body, "\n") {
			for _, k := range specPaths(line) {
				add(k, specByPath, t, i+1)
			}
			for _, m := range specTickForm.FindAllStringSubmatch(line, -1) {
				if w := m[1]; validSpecName(w) && w != specArchive {
					add(specKey{name: w}, specByTick, t, i+1)
				}
			}
		}
	}
	return out
}

// specSource is what FindOpenspec reads of the store: the change, the texts.
type specSource struct {
	change review.Change
	meta   review.RepoMeta
	texts  []specText
}

// specSourceOf reads change changeRef's description and its GitHub comments (the newest
// 200), each marked with whether viewer may be shown where it is: an agent only the
// description and the comments handed to it.
func (q *Query) specSourceOf(ctx context.Context, viewer actor.Actor, changeRef string) (specSource, error) {
	var s specSource
	id, err := q.changeID(ctx, changeRef)
	if err != nil {
		return s, err
	}
	err = q.store.View(ctx, func(tx ReadTx) error {
		c, err := tx.Change(id)
		if err != nil {
			return err
		}
		s.change = c
		if s.meta, _, err = tx.RepoMeta(); err != nil {
			return err
		}
		body := c.Body
		snap, ok, err := tx.PRSnapshot(c.ID)
		if err != nil {
			return err
		}
		if ok && snap.TextRead {
			body = snap.Body
		}
		s.texts = append(s.texts, specText{place: readmodel.OpenspecPlace{Kind: readmodel.SpecPlaceDescription}, body: body, shown: true})
		cms, err := tx.CommentsOfChange(c.ID)
		if err != nil {
			return err
		}
		var gh []review.Comment
		for _, cm := range cms {
			if cm.IsGitHub() {
				gh = append(gh, cm)
			}
		}
		sort.SliceStable(gh, func(i, j int) bool { return gh[i].CreatedAt.After(gh[j].CreatedAt) })
		if len(gh) > maxSpecComments {
			gh = gh[:maxSpecComments]
		}
		for _, cm := range gh {
			s.texts = append(s.texts, specText{
				place: readmodel.OpenspecPlace{Kind: readmodel.SpecPlaceComment,
					Author: termsafe.TextOf(strings.TrimPrefix(string(cm.Author), "github:")),
					At:     cm.CreatedAt.UTC().Format(time.RFC3339), Thread: string(cm.ThreadID)},
				body:  cm.Body,
				shown: !viewer.IsAgent() || cm.AgentVisible,
			})
		}
		return nil
	})
	return s, err
}

// specTree is one commit's listing of the changes' folders.
type specTree struct {
	oid     string
	missing bool
	names   map[specKey]bool
}

// listSpecs lists the changes' folders of commit oid ("" none).
func (q *Query) listSpecs(ctx context.Context, oid string) specTree {
	t := specTree{oid: oid, names: map[specKey]bool{}}
	if oid == "" {
		return t
	}
	for _, archived := range []bool{false, true} {
		dir := specRoot
		if archived {
			dir += "/" + specArchive
		}
		es, _, err := q.git.Tree(ctx, oid, dir, 1, maxSpecListing)
		if err != nil {
			t.missing = true
			return t
		}
		for _, e := range es {
			if e.Mode == review.ModeTree {
				name := path.Base(e.Path)
				if validSpecName(name) && (archived || name != specArchive) {
					t.names[specKey{name: name, archived: archived}] = true
				}
			}
		}
	}
	return t
}

// defaultOID is the commit of the repository's default branch: its remote-tracking ref,
// or the local branch when there is none ("" when neither is here).
func (q *Query) defaultOID(ctx context.Context, m review.RepoMeta) (branch, oid string) {
	branch = q.git.DefaultBranch(ctx, m.Remote)
	if branch == "" || q.git.CheckBranch(ctx, branch) != nil {
		return "", ""
	}
	if m.Remote != "" {
		if oid, ok, err := q.git.TrackingOID(ctx, m.Remote, branch); err == nil && ok {
			return branch, oid
		}
	}
	if oid, err := q.git.BranchOID(ctx, branch); err == nil && review.ValidOID(oid) {
		return branch, oid
	}
	return branch, ""
}

// FindOpenspec is the openspec changes change changeRef's description and GitHub comments
// name or its diff has files of (design-review.md 7.1, #300), as viewer may see them: an
// agent is not told where in a comment not handed to it a change was named (only that it
// was, Hidden). A diff that cannot be read finds none (DiffUnread).
func (q *Query) FindOpenspec(ctx context.Context, viewer actor.Actor, changeRef string) (readmodel.Openspec, error) {
	f, err := q.findSpecs(ctx, viewer, changeRef)
	return f.out, err
}

// specFound is FindOpenspec's result with what OpenspecFile reads besides it.
type specFound struct {
	out    readmodel.Openspec
	change review.Change
}

func (q *Query) findSpecs(ctx context.Context, viewer actor.Actor, changeRef string) (specFound, error) {
	src, err := q.specSourceOf(ctx, viewer, changeRef)
	if err != nil {
		return specFound{}, err
	}
	c := src.change
	out := readmodel.Openspec{ChangeID: string(c.ID), HeadOID: c.HeadOID, Changes: []readmodel.OpenspecEntry{}}
	cands := specCands(src.texts)
	head := q.listSpecs(ctx, c.HeadOID)
	out.HeadMissing = head.missing
	var diff []anchor.File
	// Without the head there is no diff: every file is read from the default branch. A
	// repository with no change's folder on either side is spared the diff when the texts
	// name nothing.
	need := len(cands) > 0 || len(head.names) > 0
	if !need && !head.missing {
		base := q.listSpecs(ctx, c.BaseOID)
		need = base.missing || len(base.names) > 0
	}
	if need && !head.missing {
		diff, err = q.git.Diff(ctx, c.BaseOID, c.HeadOID)
		out.DiffUnread = err != nil // too large, or an object not here: the texts still count
	}
	fromDiff := specDiffKeys(diff, head)
	if len(cands) == 0 && len(fromDiff) == 0 {
		return specFound{out: out, change: c}, nil
	}
	branch, def := q.defaultOID(ctx, src.meta)
	out.DefaultBranch, out.DefaultOID, out.NoDefault = branch, def, def == ""
	deft := q.listSpecs(ctx, def)
	has := func(k specKey) bool { return head.names[k] || deft.names[k] }
	var keep []*specCand
	seen := map[specKey]*specCand{}
	for _, cd := range cands {
		if cd.rank != specByPath {
			// A word in backquotes is a change only when a tree has it (archived or not).
			switch {
			case has(cd.key):
			case has(specKey{name: cd.key.name, archived: true}):
				cd.key.archived = true
			default:
				continue
			}
		}
		if seen[cd.key] != nil {
			continue
		}
		seen[cd.key] = cd
		keep = append(keep, cd)
	}
	for _, k := range fromDiff {
		cd := seen[k]
		if cd == nil {
			cd = &specCand{key: k, rank: specByDiff}
			keep = append(keep, cd)
		}
		cd.rank = min(cd.rank, specByDiff)
		// Anyone who sees the review sees its diff.
		cd.places = append(cd.places, specPlace{OpenspecPlace: readmodel.OpenspecPlace{Kind: readmodel.SpecPlaceDiff}, shown: true})
	}
	sort.SliceStable(keep, func(i, j int) bool { return keep[i].rank < keep[j].rank })
	if len(keep) > maxSpecChanges {
		out.More = len(keep) - maxSpecChanges
		keep = keep[:maxSpecChanges]
	}
	for _, cd := range keep {
		e := readmodel.OpenspecEntry{Name: cd.key.name, Archived: cd.key.archived, Dir: cd.key.dir(),
			Found: has(cd.key), Files: []readmodel.OpenspecFile{}, Places: []readmodel.OpenspecPlace{}}
		for _, p := range cd.places {
			switch {
			case !p.shown:
				e.Hidden++
			case p.Kind == readmodel.SpecPlaceDiff || len(e.Places) < maxSpecPlaces: // the diff is told besides
				e.Places = append(e.Places, p.OpenspecPlace)
			}
		}
		if e.Found || diffUnder(diff, e.Dir) {
			e.Files, e.Truncated = q.specFiles(ctx, c, e.Dir, head, deft, diff)
			e.Found = e.Found || len(e.Files) > 0
		}
		out.Changes = append(out.Changes, e)
	}
	return specFound{out: out, change: c}, nil
}

// specDiffPath splits a path of the diff into the change it is under and its path there.
func specDiffPath(p string) (k specKey, rel string, ok bool) {
	p, ok = strings.CutPrefix(p, specRoot+"/")
	if !ok {
		return k, "", false
	}
	p, k.archived = strings.CutPrefix(p, specArchive+"/")
	k.name, rel, ok = strings.Cut(p, "/")
	return k, rel, ok && validSpecName(k.name)
}

// specDiffKeys are the changes the diff has files of, in the diff's order. A change the
// head no longer has counts only by a deleted file that is listed (one read from the
// merge-base), and not at all when the diff moves it to archive/ (as it is, or with a date
// before its name): the archived one stands for it. A renamed file counts where it is now.
func specDiffKeys(diff []anchor.File, head specTree) []specKey {
	archived := map[string]bool{}
	for _, f := range diff {
		if k, _, ok := specDiffPath(f.Path); ok && k.archived && (f.Status == anchor.Added || f.Status == anchor.Renamed) {
			archived[k.name] = true
			archived[specDateForm.ReplaceAllString(k.name, "")] = true
		}
	}
	var out []specKey
	seen := map[specKey]bool{}
	for _, f := range diff {
		k, rel, ok := specDiffPath(f.Path)
		if !ok || seen[k] {
			continue
		}
		if f.Status == anchor.Deleted && !head.names[k] && (!specFilePath(rel) || !k.archived && archived[k.name]) {
			continue
		}
		seen[k] = true
		out = append(out, k)
	}
	return out
}

// diffUnder reports whether the diff has a file under dir.
func diffUnder(diff []anchor.File, dir string) bool {
	for _, f := range diff {
		if strings.HasPrefix(f.Path, dir+"/") || strings.HasPrefix(f.OldPath, dir+"/") {
			return true
		}
	}
	return false
}

// treeOf is commit oid's entries under dir by their path under it (nil when oid is "" or
// is not read).
func (q *Query) treeOf(ctx context.Context, oid, dir string) map[string]review.TreeEntry {
	if oid == "" {
		return nil
	}
	es, _, err := q.git.Tree(ctx, oid, dir, maxSpecDepth, maxSpecListing)
	if err != nil {
		return nil
	}
	out := make(map[string]review.TreeEntry, len(es))
	for _, e := range es {
		out[strings.TrimPrefix(e.Path, dir+"/")] = e
	}
	return out
}

// specFiles are the Markdown files of the change in folder dir, each with the commit it is
// read from (design-review.md 7.1 の 4): the head when the diff has it, the merge-base when
// the diff deletes it, else the default branch (the head when only it has the file). With
// no default branch only the diff's files are listed.
func (q *Query) specFiles(ctx context.Context, c review.Change, dir string, head, deft specTree,
	diff []anchor.File) ([]readmodel.OpenspecFile, bool) {
	var headE, defE, baseE map[string]review.TreeEntry
	if !head.missing {
		headE = q.treeOf(ctx, head.oid, dir)
	}
	defE = q.treeOf(ctx, deft.oid, dir)
	status := map[string]string{}
	for _, f := range diff {
		if rel, ok := strings.CutPrefix(f.Path, dir+"/"); ok {
			status[rel] = string(f.Status)
		}
		if rel, ok := strings.CutPrefix(f.OldPath, dir+"/"); ok && f.OldPath != f.Path && f.Status == anchor.Renamed {
			status[rel] = string(anchor.Deleted)
		}
	}
	rels := map[string]bool{}
	for rel := range headE {
		rels[rel] = true
	}
	for rel := range defE {
		rels[rel] = true
	}
	for rel, st := range status {
		if st == string(anchor.Deleted) {
			rels[rel] = true
			if baseE == nil {
				baseE = q.treeOf(ctx, c.BaseOID, dir)
			}
		}
	}
	names := make([]string, 0, len(rels))
	for rel := range rels {
		if specFilePath(rel) {
			names = append(names, rel)
		}
	}
	sort.Strings(names)
	var out []readmodel.OpenspecFile
	for _, rel := range names {
		st := status[rel]
		var e review.TreeEntry
		var ok bool
		f := readmodel.OpenspecFile{Path: rel, Diff: st}
		switch {
		case st == string(anchor.Deleted):
			e, ok = baseE[rel]
			f.From, f.OID = readmodel.SpecFromBase, c.BaseOID
		case st != "":
			e, ok = headE[rel]
			f.From, f.OID = readmodel.SpecFromHead, c.HeadOID
		case deft.oid == "":
			continue // no default branch: only the diff's files
		default:
			if e, ok = defE[rel]; ok {
				f.From, f.OID = readmodel.SpecFromDefault, deft.oid
			} else if e, ok = headE[rel]; ok {
				f.From, f.OID = readmodel.SpecFromHead, c.HeadOID
			}
		}
		if !ok {
			continue
		}
		switch {
		case e.Regular():
			f.Kind = readmodel.SpecFile
		case e.Mode == review.ModeSymlink:
			f.Kind = readmodel.SpecSymlink
		case e.Mode == review.ModeSubmodule:
			f.Kind = readmodel.SpecSubmodule
		default:
			continue
		}
		if len(out) == maxSpecFiles {
			return out, true
		}
		if f.Kind == readmodel.SpecFile && path.Base(rel) == "tasks.md" {
			if b, err := q.git.File(ctx, f.OID, dir+"/"+rel, MaxSpecFile); err == nil {
				done, total, _ := countTasks(string(b))
				f.Tasks = &readmodel.OpenspecTasks{Done: done, Total: total}
			}
		}
		out = append(out, f)
	}
	return out, false
}

// specFilePath reports whether rel (a path under a change's folder) is a Markdown file
// shown as it is: at most maxSpecDepth levels, of plain names, nothing termsafe would
// change.
func specFilePath(rel string) bool {
	if !strings.HasSuffix(strings.ToLower(rel), ".md") || strings.Count(rel, "/") >= maxSpecDepth {
		return false
	}
	if termsafe.String(rel) != rel || strings.ContainsAny(rel, "\n\r\t") {
		return false
	}
	for _, n := range strings.Split(rel, "/") {
		if n == "" || n == "." || n == ".." {
			return false
		}
	}
	return true
}

// taskLine is a box of a tasks.md: "- [ ] …" or "- [x] …".
var taskLine = regexp.MustCompile(`^\s*[-*+] \[([ xX])\] (.*)$`)

// countTasks counts the boxes of text: ticked, all, and the ticked ones' text in order.
func countTasks(text string) (done, total int, ticked []string) {
	for _, l := range strings.Split(text, "\n") {
		m := taskLine.FindStringSubmatch(strings.TrimRight(l, "\r"))
		if m == nil {
			continue
		}
		total++
		if m[1] != " " {
			done++
			ticked = append(ticked, strings.TrimSpace(m[2]))
		}
	}
	return done, total, ticked
}

// OpenspecInput is what get_openspec and `yugao openspec` ask: the review's change, and
// the openspec change's name ("" all of them) and one of its files ("" none).
type OpenspecInput struct {
	Change string
	Name   string
	File   string
}

// ReadOpenspec is get_openspec's and `yugao openspec --json`'s result, read through the
// agents' side q (so that the two give the same): the changes found, only the one named
// when a name is given, and the file read when one is.
func ReadOpenspec(ctx context.Context, q AgentQuery, viewer actor.Actor, in OpenspecInput) (readmodel.OpenspecResult, error) {
	if in.File != "" && in.Name == "" {
		return readmodel.OpenspecResult{}, inputErr("name", errSpecNeedsName)
	}
	if in.Name != "" && !validSpecName(in.Name) {
		return readmodel.OpenspecResult{}, inputErr("name", errSpecName)
	}
	o, err := q.FindOpenspec(ctx, viewer, in.Change)
	if err != nil {
		return readmodel.OpenspecResult{}, err
	}
	out := readmodel.OpenspecResult{Openspec: o}
	if in.Name == "" {
		return out, nil
	}
	i := slices.IndexFunc(o.Changes, func(e readmodel.OpenspecEntry) bool { return e.Name == in.Name })
	if i < 0 {
		return readmodel.OpenspecResult{}, inputErr("name", errSpecNotFound)
	}
	out.Changes, out.More = o.Changes[i:i+1], 0
	if in.File == "" {
		return out, nil
	}
	c, err := q.OpenspecFile(ctx, viewer, in.Change, in.Name, in.File)
	if err != nil {
		return readmodel.OpenspecResult{}, err
	}
	out.File = &c
	return out, nil
}

// OpenspecFile is file of the openspec change name that FindOpenspec found for change
// changeRef, read from the commit it lists it with (256 KiB at most): a name not found or
// a file not listed is an error, and so is a file that is not a file (a symbolic link, a
// submodule). A tasks.md the diff changes tells which boxes the pull request ticked.
func (q *Query) OpenspecFile(ctx context.Context, viewer actor.Actor, changeRef, name, file string) (readmodel.OpenspecContent, error) {
	if !validSpecName(name) {
		return readmodel.OpenspecContent{}, inputErr("name", errSpecName)
	}
	f, err := q.findSpecs(ctx, viewer, changeRef)
	if err != nil {
		return readmodel.OpenspecContent{}, err
	}
	i := slices.IndexFunc(f.out.Changes, func(e readmodel.OpenspecEntry) bool { return e.Name == name })
	if i < 0 {
		return readmodel.OpenspecContent{}, inputErr("name", errSpecNotFound)
	}
	e := f.out.Changes[i]
	j := slices.IndexFunc(e.Files, func(sf readmodel.OpenspecFile) bool { return sf.Path == file })
	if j < 0 {
		return readmodel.OpenspecContent{}, inputErr("file", errSpecNoFile)
	}
	sf := e.Files[j]
	if sf.Kind != readmodel.SpecFile {
		return readmodel.OpenspecContent{}, errSpecKind
	}
	full := e.Dir + "/" + sf.Path
	b, err := q.git.File(ctx, sf.OID, full, MaxSpecFile)
	if err != nil {
		return readmodel.OpenspecContent{}, err
	}
	out := readmodel.OpenspecContent{Change: name, OpenspecFile: sf, Text: termsafe.TextOf(string(b))}
	if path.Base(sf.Path) == "tasks.md" {
		done, total, now := countTasks(string(b))
		t := &readmodel.OpenspecTasks{Done: done, Total: total}
		if sf.From == readmodel.SpecFromHead && sf.Diff == string(anchor.Modified) {
			if old, err := q.git.File(ctx, f.change.BaseOID, full, MaxSpecFile); err == nil {
				_, _, was := countTasks(string(old))
				before := make(map[string]bool, len(was))
				for _, item := range was {
					before[item] = true
				}
				var ticked []string
				for _, item := range now {
					if !before[item] {
						ticked = append(ticked, item)
					}
				}
				t.Ticked = termsafe.TextsOf(ticked)
			}
		}
		out.Tasks = t
	}
	return out, nil
}
