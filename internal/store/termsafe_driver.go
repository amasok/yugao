package store

import (
	"context"
	"database/sql/driver"
	"fmt"

	"modernc.org/sqlite"

	"github.com/amasok/yugao/internal/termsafe"
)

// Every TEXT (and BLOB) value read from the store passes through termsafe.String, so text from GitHub
// (or written locally, e.g. by an MCP client) cannot reach a terminal as control characters,
// whichever entry point shows it (TUI, CLI, MCP) and whenever it was stored. Doing it here,
// at the one place all reads go through, means no query can forget it.
//
// JSON kept in TEXT columns may hold control characters as \u escapes, which only decoding
// turns into raw characters; the code that decodes those columns uses termsafe.Unmarshal.
// The driver cannot tell JSON from text that merely contains a JSON snippet, which must be
// kept as written.

type safeConnector struct {
	dsn string
	drv *sqlite.Driver
	// check, when set, is run on every connection as it is made, before it is used (that
	// it opened the file that was checked: existing.go).
	check func(ctx context.Context, c sqliteConn) error
}

func (c safeConnector) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := c.drv.Open(c.dsn)
	if err != nil {
		return nil, err
	}
	sc, ok := conn.(sqliteConn)
	if !ok {
		conn.Close()
		return nil, fmt.Errorf("store: unexpected sqlite connection type %T", conn)
	}
	if c.check != nil {
		if err := c.check(ctx, sc); err != nil {
			sc.Close()
			return nil, err
		}
	}
	return safeConn{sc}, nil
}

func (c safeConnector) Driver() driver.Driver { return c.drv }

// sqliteConn is what modernc.org/sqlite's connection implements and database/sql uses.
type sqliteConn interface {
	driver.Conn
	driver.ConnBeginTx
	driver.ConnPrepareContext
	driver.ExecerContext
	driver.QueryerContext
	driver.Pinger
	driver.SessionResetter
	driver.Validator
}

type safeConn struct{ sqliteConn }

// Unwrap lets modernc's functions on a connection (sqlite.Limit) reach the driver's own.
func (c safeConn) Unwrap() driver.Conn { return c.sqliteConn }

func (c safeConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	rows, err := c.sqliteConn.QueryContext(ctx, query, args)
	if err != nil {
		return nil, err
	}
	return safeRows{rows}, nil
}

func (c safeConn) Prepare(query string) (driver.Stmt, error) {
	return wrapStmt(c.sqliteConn.Prepare(query))
}

func (c safeConn) PrepareContext(ctx context.Context, query string) (driver.Stmt, error) {
	return wrapStmt(c.sqliteConn.PrepareContext(ctx, query))
}

type sqliteStmt interface {
	driver.Stmt
	driver.StmtExecContext
	driver.StmtQueryContext
}

func wrapStmt(s driver.Stmt, err error) (driver.Stmt, error) {
	if err != nil {
		return nil, err
	}
	ss, ok := s.(sqliteStmt)
	if !ok {
		s.Close()
		return nil, fmt.Errorf("store: unexpected sqlite statement type %T", s)
	}
	return safeStmt{ss}, nil
}

type safeStmt struct{ sqliteStmt }

func (s safeStmt) Query(args []driver.Value) (driver.Rows, error) {
	rows, err := s.sqliteStmt.Query(args)
	if err != nil {
		return nil, err
	}
	return safeRows{rows}, nil
}

func (s safeStmt) QueryContext(ctx context.Context, args []driver.NamedValue) (driver.Rows, error) {
	rows, err := s.sqliteStmt.QueryContext(ctx, args)
	if err != nil {
		return nil, err
	}
	return safeRows{rows}, nil
}

type safeRows struct{ driver.Rows }

func (r safeRows) Next(dest []driver.Value) error {
	if err := r.Rows.Next(dest); err != nil {
		return err
	}
	for i, v := range dest {
		switch x := v.(type) {
		case string:
			dest[i] = safeText(x)
		case []byte:
			// A BLOB: no column is declared one and no read scans one as bytes, but a value
			// written as a BLOB (by hand, or by a process that can write the file) scans into
			// a string as it is. It stays []byte, made safe as text.
			if s := string(x); !termsafe.Safe(s) {
				dest[i] = []byte(safeText(s))
			}
		}
	}
	return nil
}

// safeText is a TEXT value as the store hands it out.
func safeText(s string) string { return termsafe.String(s) }
