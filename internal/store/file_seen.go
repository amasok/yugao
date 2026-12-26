package store

import (
	"encoding/hex"

	"github.com/amasok/yugao/internal/domain/review"
)

// The files of a change's diff the user marked seen (file_seen, migration 46,
// openspec/changes/archive/2026-12-26-diff-reading design-seen.md 4 章): the SHA-256 of a path and the digest of
// its diff then, no text of either. Anyone who can write the .git directory can write a row:
// it is a bookmark that guards nothing, and a row not of its form is read as none.

// SeenFiles are the digests of the files of change id marked seen, by the paths' keys: at
// most review.MaxSeenFiles.
func (t *ReadTx) SeenFiles(id review.ChangeID) (map[[32]byte][32]byte, error) {
	// In hex: the driver makes what it reads safe as text, a BLOB too (termsafe_driver.go).
	rows, err := t.tx.QueryContext(t.ctx, `SELECT hex(path_key), hex(digest) FROM file_seen WHERE change_id = ?
  AND typeof(path_key) = 'blob' AND length(path_key) = 32 AND typeof(digest) = 'blob' AND length(digest) = 32
  ORDER BY path_key LIMIT ?`, id, review.MaxSeenFiles)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[[32]byte][32]byte{}
	for rows.Next() {
		var keyHex, digestHex string
		if err := rows.Scan(&keyHex, &digestHex); err != nil {
			return nil, err
		}
		key, kerr := hex.DecodeString(keyHex)
		digest, derr := hex.DecodeString(digestHex)
		if kerr == nil && derr == nil && len(key) == 32 && len(digest) == 32 {
			out[[32]byte(key)] = [32]byte(digest)
		}
	}
	return out, rows.Err()
}

// PutSeenFile marks the file of pathKey seen with digest, in the place of the mark it has.
func (t *Tx) PutSeenFile(id review.ChangeID, pathKey, digest [32]byte) error {
	_, err := t.tx.ExecContext(t.ctx, `INSERT INTO file_seen (change_id, path_key, digest) VALUES (?,?,?)
  ON CONFLICT (change_id, path_key) DO UPDATE SET digest = excluded.digest`, id, pathKey[:], digest[:])
	return err
}

// DeleteSeenFile takes the mark off the file of pathKey (nothing when it has none).
func (t *Tx) DeleteSeenFile(id review.ChangeID, pathKey [32]byte) error {
	_, err := t.tx.ExecContext(t.ctx, `DELETE FROM file_seen WHERE change_id = ? AND path_key = ?`, id, pathKey[:])
	return err
}
