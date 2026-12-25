package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/repopath"
	"github.com/amasok/yugao/internal/safefile"
)

// Opening a store that is already there, without making, migrating or mending anything
// (openspec/changes/archive/2026-12-05-cross-repo-view design.md 5.1, 5.3, 8.5): the cross-repo view opens
// the stores of other repositories, whose folders a sandbox can write, so every check of
// OpenInRepo is made without its MkdirAll, O_CREATE and chmod, and SQLite's own idea of
// the file it opened is checked against the file that was checked.

var (
	// ErrNoData is a repository without a store (no .git/yugao or no yugao.db): nothing is
	// made for it.
	ErrNoData = i18n.Errorf(tNoData)
	// ErrTooLarge is a store (yugao.db and its -wal) over MaxExistingSize.
	ErrTooLarge = i18n.Errorf(tTooLarge)
	// ErrTooBigValue is a value in the store over the length the reading allows.
	ErrTooBigValue = i18n.Errorf(tTooBigValue)
	// ErrShape is a store that is not of yugao's form: views or triggers in it, a table
	// or a column missing, not in WAL mode.
	ErrShape = i18n.Errorf(tShape)
	// ErrSwapped is a store whose file or folder changed while it was opened.
	ErrSwapped = i18n.Errorf(tSwapped)
	// ErrTimeout is a reading that took longer than it may.
	ErrTimeout = i18n.Errorf(tTimeout)
	// ErrBusy is a store another yugao holds the write lock of.
	ErrBusy = i18n.Errorf(tBusy)
	// ErrBackup is the copy to backups/ before migrating that could not be made: nothing
	// was migrated.
	ErrBackup = errors.New("the copy before migrating")
	// ErrVersionChanged is a store whose version is no longer the one shown.
	ErrVersionChanged = i18n.Errorf(tVersionChanged)
	// ErrVersion matches every *VersionError.
	ErrVersion = i18n.Errorf(tVersion)
)

// VersionError is a store of another version than this build's (Want).
type VersionError struct{ Have, Want int }

func (e *VersionError) Error() string {
	return e.Localize(i18n.Default())
}

func (e *VersionError) Localize(l i18n.Lang) string {
	if e.Older() {
		return tVersionOlder.F(l, e.Have, e.Want)
	}
	return tVersionNewer.F(l, e.Have, e.Want)
}

// Older reports whether the store was made by an older yugao (it can be migrated).
func (e *VersionError) Older() bool { return e.Have < e.Want }

func (e *VersionError) Is(target error) bool { return target == ErrVersion }

// PlaceError is a file or folder of a store that may not be used: Path is relative to the
// repository's folder (".git/yugao/yugao.db", or ".bare/…", "name.git/…" for a bare
// one), Why says what is wrong with it (in the language of
// when it was made; Error and Localize write it in the language asked for).
type PlaceError struct {
	Path, Why string
	why       i18n.Text
}

func placeError(path string, why i18n.Text) *PlaceError {
	return &PlaceError{Path: path, Why: why.In(i18n.Default()), why: why}
}

func (e *PlaceError) Error() string { return e.Localize(i18n.Default()) }

func (e *PlaceError) Localize(l i18n.Lang) string {
	if e.why == (i18n.Text{}) {
		return tPlace.F(l, e.Path, e.Why)
	}
	return tPlace.F(l, e.Path, e.why.In(l))
}

// Version is the version of the stores this build reads and writes.
func Version() int { return len(migrations) }

// MaxExistingSize bounds yugao.db and its -wal together, for the stores opened without
// being made (design.md 5.1 の 4).
const MaxExistingSize = 256 << 20

// place is a store checked before it is opened.
type place struct {
	common, dir, path string
	di, fi            fs.FileInfo
	dirBorn, fileBorn born   // yugao/ と yugao.db が作られた時刻 (Lstat の前に読んだもの)
	want              string // the file SQLite should say it opened (the real path)
	o                 *opening
}

// born は、ファイルかフォルダが作られた時刻 (ok は、その時刻を読めたか)。inode の番号は
// 消したあとに使い回されるので (Linux)、同じ場所に置き直したものを os.SameFile だけでは
// 見分けられない。作られた時刻も比べる。
type born struct {
	sec, nsec int64
	ok        bool
}

// bornBefore は、path の Lstat の前に読む、作られた時刻。Lstat の前に読むので、その間に
// 置き換えられても、still が見るものと比べて分かる。まだないもの (Lstat が ErrNoData に
// する) は zero の born にする。
func bornBefore(path string) (born, error) {
	b, err := bornOf(path)
	if errors.Is(err, fs.ErrNotExist) {
		return born{}, nil
	}
	return b, err
}

// checkExisting checks the store of the repository whose git folder is common (its
// <repo>/.git, a plain clone's: design.md 4 章), making nothing: common is a folder of the
// user's that neither the group nor others may write, without commondir; yugao/ and
// yugao.db are there and are ok for checkDir and checkFile, yugao.db only the user's
// (not mended when wider) and with one name only, -wal and -shm (when there) likewise,
// and yugao.db with its -wal at most MaxExistingSize.
func (o *opening) checkExisting(cd repopath.Common) (*place, error) {
	common := cd.String()
	// The git folder is named as it is (.git, .bare, name.git: openspec/changes/
	// ghq-anywhere design-bare.md 4.2), relative to the folder above it.
	g := filepath.Base(common)
	ci, err := os.Lstat(common)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, placeError(g, tWhyMissing)
	}
	if err != nil {
		return nil, err
	}
	if err := o.checkCommon(g, ci); err != nil {
		return nil, err
	}
	if _, err := os.Lstat(filepath.Join(common, "commondir")); err == nil {
		return nil, placeError(g+"/commondir", tWhyCommondir)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}

	p := &place{common: common, dir: filepath.Join(common, DirName), o: o}
	p.path = filepath.Join(p.dir, FileName)
	if p.dirBorn, err = bornBefore(p.dir); err != nil {
		return nil, err
	}
	if p.di, err = os.Lstat(p.dir); errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNoData
	} else if err != nil {
		return nil, err
	}
	if err := placeErr(g+"/"+DirName, o.checkDir(p.dir, p.di)); err != nil {
		return nil, err
	}
	if p.fileBorn, err = bornBefore(p.path); err != nil {
		return nil, err
	}
	if p.fi, err = os.Lstat(p.path); errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNoData
	} else if err != nil {
		return nil, err
	}
	rel := g + "/" + DirName + "/" + FileName
	if err := placeErr(rel, o.checkFile(p.path, p.fi)); err != nil {
		return nil, err
	}
	if checkPerms && p.fi.Mode().Perm()&0o077 != 0 {
		return nil, placeError(rel, tWhyOpen)
	}
	size := p.fi.Size()
	for _, suffix := range []string{"-wal", "-shm"} {
		si, err := os.Lstat(p.path + suffix)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if err := placeErr(rel+suffix, o.checkFile(p.path+suffix, si)); err != nil {
			return nil, err
		}
		if suffix == "-wal" {
			size += si.Size()
		}
	}
	if size > MaxExistingSize {
		return nil, ErrTooLarge
	}
	// The real path is that of the folder above the repository (not a sandbox's) with the
	// names checked with Lstat above joined as they are: resolving the links of the whole
	// path now would follow a .git made a link to another repository's for the moment it
	// is opened.
	if o.place != nil {
		o.place()
	}
	if cd.Resolved() {
		// Its links were all resolved when it was made (gitrepo, from git's own answer):
		// it is the real path unless a folder on its way was made a link since, which
		// makes the path SQLite says it opened differ (ErrSwapped). Not resolved again.
		p.want = filepath.Join(common, DirName, FileName)
		return p, nil
	}
	abs, err := filepath.Abs(common)
	if err != nil {
		return nil, err
	}
	repo := filepath.Dir(abs)
	real, err := filepath.EvalSymlinks(filepath.Dir(repo))
	if err != nil {
		return nil, err
	}
	p.want = filepath.Join(real, filepath.Base(repo), filepath.Base(abs), DirName, FileName)
	return p, nil
}

// checkCommon is nil when the git folder g (its name; as Lstat saw it in fi) may hold a
// store.
func (o *opening) checkCommon(g string, fi fs.FileInfo) error {
	switch {
	case fi.Mode()&fs.ModeSymlink != 0:
		return placeError(g, tWhySymlink)
	case !fi.IsDir():
		return placeError(g, tWhyNotDir)
	case !safefile.OwnedBy(fi, o.uid):
		return placeError(g, tWhyNotMine)
	case checkPerms && fi.Mode().Perm()&0o022 != 0:
		return placeError(g, tWhyGroupWrite)
	}
	return nil
}

// placeErr turns an error of checkDir or checkFile into a PlaceError of rel (their texts
// carry the whole path, which is not shown).
func placeErr(rel string, err error) error {
	if err == nil {
		return nil
	}
	why := tWhyUnusable
	var fe *fileError
	if errors.As(err, &fe) {
		if t, ok := placeWhys[fe.reason]; ok {
			why = t
		}
	}
	return placeError(rel, why)
}

// placeWhys are the reasons of a PlaceError for those of a fileError.
var placeWhys = map[badFile]i18n.Text{
	badSymlink:    tWhySymlink,
	badNotDir:     tWhyNotDir,
	badNotRegular: tWhyNotRegular,
	badHardLink:   tWhyHardLink,
	badNotMine:    tWhyNotMine,
	badTooOpen:    tWhyOpen,
}

// still checks that yugao/ and yugao.db are the ones p checked, and that the connection
// c opened that yugao.db: SQLite opens the file a link points to, and resolves links in
// the name it keeps (PRAGMA database_list), so a yugao.db made a link for the moment it is
// opened is found.
func (p *place) still(ctx context.Context, c sqliteConn) error {
	if p.o.still != nil {
		p.o.still()
	}
	di, err1 := os.Lstat(p.dir)
	fi, err2 := os.Lstat(p.path)
	if err1 != nil || err2 != nil || !os.SameFile(p.di, di) || !os.SameFile(p.fi, fi) {
		return ErrSwapped
	}
	// 消して置き直したものは inode の番号が同じことがある (Linux) ので、作られた時刻も比べる。
	db, err1 := bornOf(p.dir)
	fb, err2 := bornOf(p.path)
	if err1 != nil || err2 != nil || db != p.dirBorn || fb != p.fileBorn {
		return ErrSwapped
	}
	name, err := mainFile(ctx, c)
	if err != nil {
		return err
	}
	if name != p.want {
		return ErrSwapped
	}
	return sameOpened(name, p.fi)
}

// mainFile is the name of the file the connection c opened as its main database, as
// SQLite keeps it (PRAGMA database_list: absolute, its links resolved). A connection
// without a main database is ErrSwapped.
func mainFile(ctx context.Context, c sqliteConn) (string, error) {
	rows, err := c.QueryContext(ctx, "PRAGMA database_list", nil)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	dest := make([]driver.Value, len(rows.Columns()))
	for {
		if err := rows.Next(dest); err != nil {
			if err == io.EOF {
				return "", ErrSwapped // no main database
			}
			return "", err
		}
		if len(dest) < 3 || text(dest[1]) != "main" {
			continue
		}
		return text(dest[2]), nil
	}
}

// sameOpened is nil when name, the file SQLite says it opened (mainFile), is the file
// checked (fi, as Lstat saw it before opening), and ErrSwapped otherwise: a file that is
// not there, a link (SQLite resolves links in the name it keeps, so it never names one)
// or another file.
//
// It compares by name, not by the descriptor SQLite opened (#63): modernc.org/sqlite does
// not hand out the descriptor (its file controls are only PERSIST_WAL and DATA_VERSION,
// and the unix VFS keeps the fd inside the transpiled C), and reopening the name
// ourselves would only check the name again. Looking for the fd among the process's own
// (/dev/fd, /proc/self/fd) cannot tell SQLite's from the others reliably either: other
// goroutines open files meanwhile, and the unix VFS reuses the descriptor of an inode it
// still holds locks on. What is left is a file renamed or hard-linked onto yugao.db for
// the moment SQLite opens it and put back before this Lstat. That needs writing yugao/,
// which checkDir allows to the user alone (0700, theirs, not a link): the user, or a
// sandbox of theirs that may write this .git (the cross-repo view, OpenExisting), which
// can already write the store itself; and the window is the one between SQLite's open
// and this check on the same connection.
func sameOpened(name string, fi fs.FileInfo) error {
	if name == "" || !filepath.IsAbs(name) {
		return ErrSwapped // a temporary or in-memory database
	}
	oi, err := os.Lstat(name)
	if err != nil || oi.Mode()&fs.ModeSymlink != 0 || !os.SameFile(fi, oi) {
		return ErrSwapped
	}
	return nil
}

// checkOpenedFile is a safeConnector check: that the connection c opened the file checked
// (fi) and no other (mainFile and sameOpened).
func (o *opening) checkOpenedFile(fi fs.FileInfo) func(ctx context.Context, c sqliteConn) error {
	return func(ctx context.Context, c sqliteConn) error {
		if o.still != nil {
			o.still()
		}
		name, err := mainFile(ctx, c)
		if err != nil {
			return err
		}
		return sameOpened(name, fi)
	}
}

func text(v driver.Value) string {
	switch x := v.(type) {
	case string:
		return x
	case []byte:
		return string(x)
	}
	return ""
}

// dsnOf is the DSN of the file at path with params.
func dsnOf(path string, params ...string) string {
	return "file:" + (&url.URL{Path: path}).EscapedPath() + "?" + strings.Join(params, "&")
}

// openChecked opens the checked store p with params, every connection checked with
// p.still as it is made.
func openChecked(p *place, params ...string) *sql.DB {
	if p.o.open != nil {
		p.o.open()
	}
	return sql.OpenDB(safeConnector{dsn: dsnOf(p.path, params...), drv: &sqlite.Driver{}, check: p.still})
}

// The PRAGMAs of the connections that write to an existing store: OpenInRepo's without
// journal_mode (setting it writes; the store is checked to be in WAL mode instead), not
// creating the file (mode=rw), and with the schema not trusted (a trigger or view added
// from a sandbox may call no unsafe function).
func existingParams() []string {
	return []string{"mode=rw", "_pragma=busy_timeout(" + strconv.Itoa(int(slowed(busyTimeout)/time.Millisecond)) + ")",
		"_pragma=foreign_keys(1)", "_pragma=trusted_schema(0)", "_txlock=immediate"}
}

// OpenExisting opens the store of the repository whose git folder is common (a plain
// clone's .git), only when it is there and of this build's version (design.md 5.3): it
// makes nothing, migrates nothing, mends no permission and takes no copy. A store that is
// not there is ErrNoData; one of another version a *VersionError; one with views or
// triggers, or not in WAL mode, ErrShape; a file or folder that may not be used a
// *PlaceError. Every write transaction checks again that the store has no views or
// triggers.
func OpenExisting(ctx context.Context, common repopath.Common) (*Store, error) {
	return osOpening().openExisting(ctx, common)
}

func (o *opening) openExisting(ctx context.Context, common repopath.Common) (*Store, error) {
	p, err := o.checkExisting(common)
	if err != nil {
		return nil, err
	}
	db := openChecked(p, existingParams()...)
	s := &Store{db: db, path: p.path, guard: true, o: o}
	if err := s.checkOpened(ctx, true); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

// checkOpened checks the store just opened: in WAL mode, and (with version) of this
// build's version with no views or triggers.
func (s *Store) checkOpened(ctx context.Context, version bool) error {
	var mode string
	if err := s.db.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&mode); err != nil {
		return openErr(err)
	}
	if !strings.EqualFold(mode, "wal") {
		return ErrShape
	}
	if !version {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return openErr(err)
	}
	defer tx.Rollback()
	var v int
	if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&v); err != nil {
		return openErr(err)
	}
	if want := len(s.o.migrations()); v != want {
		return &VersionError{Have: v, Want: want}
	}
	return noViewsOrTriggers(ctx, tx)
}

// queryRower is a *sql.Tx or a *sql.Conn.
type queryRower interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// noViewsOrTriggers is ErrShape when the schema has a view or a trigger (yugao's has
// neither: one is something written from a sandbox to run SQL on a reading or a write).
func noViewsOrTriggers(ctx context.Context, q queryRower) error {
	var n int
	if err := q.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_schema WHERE type IN ('view','trigger')`).Scan(&n); err != nil {
		return openErr(err)
	}
	if n != 0 {
		return ErrShape
	}
	return nil
}

// openErr is err as the cross-repo view says it: busy, a time out, a value too big, a
// file that is not a database.
func openErr(err error) error {
	var se *sqlite.Error
	switch {
	case err == nil:
		return nil
	case errors.Is(err, context.DeadlineExceeded):
		return ErrTimeout
	case isBusy(err):
		return ErrBusy
	case errors.As(err, &se) && se.Code()&0xff == sqlite3.SQLITE_TOOBIG:
		return ErrTooBigValue
	case errors.As(err, &se) && (se.Code()&0xff == sqlite3.SQLITE_NOTADB || se.Code()&0xff == sqlite3.SQLITE_CORRUPT):
		return ErrShape
	}
	return err
}

// MigrateError is a migration (design.md 8.5) that failed after the copy was taken:
// migration Step failed and none is kept (the migrations are one transaction, #86), so the
// store is still at version Reached, the one it was migrated from. Backup is the copy's
// file name in backups/ ("" when none was taken).
type MigrateError struct {
	Reached, Step int
	Backup        string
	Err           error
}

func (e *MigrateError) Error() string {
	return e.Localize(i18n.Default())
}

func (e *MigrateError) Localize(l i18n.Lang) string {
	return tMigrateFailed.F(l, e.Step, i18n.Message(l, e.Err))
}

func (e *MigrateError) Unwrap() error { return e.Err }

// OpenMigrateFrom opens the store of the repository whose git folder is common and
// migrates it to this build's version, only from version from, the one the user was
// shown (design.md 8.5). It checks the store as OpenExisting does before migrating, and
// under the write lock that the store is still of version from and has no views or
// triggers: a store of another version is ErrVersionChanged (even one already migrated
// meanwhile), one whose lock another yugao holds ErrBusy. The copy to backups/ is taken
// before the first migration, and nothing is migrated without it. The migrations are
// applied in one transaction: a migration that fails is a *MigrateError, and leaves the
// store at version from.
func OpenMigrateFrom(ctx context.Context, common repopath.Common, from int) (*Store, error) {
	return osOpening().openMigrateFrom(ctx, common, from)
}

func (o *opening) openMigrateFrom(ctx context.Context, common repopath.Common, from int) (*Store, error) {
	if from < 0 || from >= len(o.migrations()) {
		return nil, ErrVersionChanged
	}
	p, err := o.checkExisting(common)
	if err != nil {
		return nil, err
	}
	db := openChecked(p, existingParams()...)
	s := &Store{db: db, path: p.path, guard: true, o: o}
	if err := s.checkOpened(ctx, false); err != nil {
		db.Close()
		return nil, err
	}
	if err := s.migrateFrom(ctx, from); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

// migrateFrom applies the migrations from version from, all in one transaction (as
// migrate does, #86), begun by checking that there are no views or triggers and that the
// store is still of version from: another process opening the store meanwhile never sees
// (nor copies) a store between two migrations, and a failing migration leaves it at
// version from (a *MigrateError whose Reached is from).
func (s *Store) migrateFrom(ctx context.Context, from int) error {
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return openErr(err)
	}
	defer conn.Close()
	migs := s.o.migrations()
	if anyFKOff(migs[from:]) {
		restore, err := foreignKeysOff(ctx, conn)
		if err != nil {
			return openErr(err)
		}
		defer restore()
	}
	tx, err := conn.BeginTx(ctx, nil) // BEGIN IMMEDIATE: the write lock, held to the end
	if err != nil {
		return openErr(err)
	}
	defer tx.Rollback()
	if err := noViewsOrTriggers(ctx, tx); err != nil {
		return err
	}
	var v int
	if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&v); err != nil {
		return openErr(err)
	}
	if v != from {
		return ErrVersionChanged
	}
	backup := ""
	if from > 0 {
		// Under the write lock: the copy is of the version migrated from.
		if backup, err = s.backupNamed(ctx, from); err != nil {
			return err
		}
	}
	s.copied = backup
	failed := func(step int, err error) error {
		return &MigrateError{Reached: from, Step: step, Backup: backup, Err: err}
	}
	for i := from; i < len(migs); i++ {
		if _, err := tx.ExecContext(ctx, migs[i]); err != nil {
			return failed(i+1, err)
		}
		if isFKOff(migs[i]) {
			if err := fkCheck(ctx, tx); err != nil {
				return failed(i+1, err)
			}
		}
		if s.o != nil && s.o.migrateStep != nil {
			s.o.migrateStep(i + 1)
		}
	}
	if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", len(migs))); err != nil {
		return failed(len(migs), err)
	}
	if err := tx.Commit(); err != nil {
		return failed(len(migs), openErr(err))
	}
	return nil
}
