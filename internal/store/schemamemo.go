package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"sync"
)

// The stores whose schema CrossSummary checked (no views or triggers, the tables and
// columns it reads, #157): for each yugao.db, the digest of the schema checked. A reading
// whose schema has the same digest skips the checks. The digest is of the schema itself
// (sqlite_schema, read in the reading's transaction, and user_version), not of the
// file's identity or of PRAGMA schema_version: a schema written with writable_schema or
// by hand into the file keeps schema_version, and a file put in place of another may have
// its identity. What the checks look at depends on nothing else, so a schema of the same
// digest passes them as the one checked did.
//
// Only the checks of the schema are skipped: OpenReadOnly still checks the file
// (checkExisting, still) every time.
var checkedSchemas = schemaMemo{m: map[string][sha256.Size]byte{}}

// maxCheckedSchemas bounds checkedSchemas: past it, it starts again empty.
const maxCheckedSchemas = 256

type schemaMemo struct {
	mu sync.Mutex
	m  map[string][sha256.Size]byte // yugao.db's path → the digest of its schema checked
}

func (s *schemaMemo) checked(path string, d [sha256.Size]byte) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	have, ok := s.m[path]
	return ok && have == d
}

func (s *schemaMemo) put(path string, d [sha256.Size]byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.m[path]; !ok && len(s.m) >= maxCheckedSchemas {
		clear(s.m)
	}
	s.m[path] = d
}

// schemaDigest is the digest of the store's schema as tx reads it: user_version v and
// every row of sqlite_schema (its type, name, table and SQL). The values are read as hex,
// so that the driver's termsafe (which would make two texts the same) does not touch them,
// and each is written with its length.
func schemaDigest(ctx context.Context, tx *sql.Tx, v int) ([sha256.Size]byte, error) {
	h := sha256.New()
	var n [8]byte
	put := func(s string) {
		binary.BigEndian.PutUint64(n[:], uint64(len(s)))
		h.Write(n[:])
		h.Write([]byte(s))
	}
	binary.BigEndian.PutUint64(n[:], uint64(int64(v)))
	h.Write(n[:])
	// With each value its storage class: the checks compare type and name as text, so a
	// BLOB of the same bytes is another schema to them.
	rows, err := tx.QueryContext(ctx, `SELECT typeof(type) || ':' || hex(type), typeof(name) || ':' || hex(name),
  typeof(tbl_name) || ':' || hex(tbl_name), typeof(sql) || ':' || hex(sql) FROM sqlite_schema`)
	if err != nil {
		return [sha256.Size]byte{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var vals [4]string
		if err := rows.Scan(&vals[0], &vals[1], &vals[2], &vals[3]); err != nil {
			return [sha256.Size]byte{}, err
		}
		for _, s := range vals {
			put(s)
		}
	}
	if err := rows.Err(); err != nil {
		return [sha256.Size]byte{}, err
	}
	var out [sha256.Size]byte
	h.Sum(out[:0])
	return out, nil
}
