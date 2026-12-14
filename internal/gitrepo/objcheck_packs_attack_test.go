package gitrepo

import (
	"bytes"
	"compress/zlib"
	"crypto/sha1"
	"encoding/binary"
	"encoding/hex"
	"hash/crc32"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// packEntry is an object to write into a pack: its id, and the content put under it (not
// always the id's own).
type packEntry struct {
	oid, typ string
	data     []byte
}

// writePack writes a version 2 pack and its index of es into gitDir's objects/pack (sha1),
// as a sandbox that can write .git could, with mtime at.
func writePack(t *testing.T, gitDir string, es []packEntry, at time.Time) {
	t.Helper()
	types := map[string]byte{"commit": 1, "tree": 2, "blob": 3}
	var pack bytes.Buffer
	pack.WriteString("PACK")
	_ = binary.Write(&pack, binary.BigEndian, uint32(2))
	_ = binary.Write(&pack, binary.BigEndian, uint32(len(es)))
	type ix struct {
		oid []byte
		crc uint32
		off uint32
	}
	var idx []ix
	for _, e := range es {
		off := pack.Len()
		n := len(e.data)
		var rec bytes.Buffer
		b := types[e.typ]<<4 | byte(n&15)
		n >>= 4
		for n > 0 {
			rec.WriteByte(b | 0x80)
			b = byte(n & 0x7f)
			n >>= 7
		}
		rec.WriteByte(b)
		zw := zlib.NewWriter(&rec)
		_, _ = zw.Write(e.data)
		_ = zw.Close()
		pack.Write(rec.Bytes())
		raw, _ := hex.DecodeString(e.oid)
		idx = append(idx, ix{raw, crc32.ChecksumIEEE(rec.Bytes()), uint32(off)})
	}
	sum := sha1.Sum(pack.Bytes())
	pack.Write(sum[:])
	sort.Slice(idx, func(i, j int) bool { return bytes.Compare(idx[i].oid, idx[j].oid) < 0 })
	var out bytes.Buffer
	out.WriteString("\377tOc")
	_ = binary.Write(&out, binary.BigEndian, uint32(2))
	for i := 0; i < 256; i++ {
		c := 0
		for _, x := range idx {
			if int(x.oid[0]) <= i {
				c++
			}
		}
		_ = binary.Write(&out, binary.BigEndian, uint32(c))
	}
	for _, x := range idx {
		out.Write(x.oid)
	}
	for _, x := range idx {
		_ = binary.Write(&out, binary.BigEndian, x.crc)
	}
	for _, x := range idx {
		_ = binary.Write(&out, binary.BigEndian, x.off)
	}
	out.Write(sum[:])
	isum := sha1.Sum(out.Bytes())
	out.Write(isum[:])
	name := filepath.Join(gitDir, "objects", "pack", "pack-"+hex.EncodeToString(sum[:]))
	for _, f := range []struct {
		ext string
		b   []byte
	}{{".pack", pack.Bytes()}, {".idx", out.Bytes()}} {
		if err := os.WriteFile(name+f.ext, f.b, 0o444); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(name+f.ext, at, at); err != nil {
			t.Fatal(err)
		}
	}
}

// Two packs hold the same id with different contents, so that which one git reads depends
// on what it read before (it looks in the pack it last found something in first). The
// check and git diff read in different orders: the diff must still show only what was
// checked (the checked copies alone are what it reads).
func TestAttackSameIDInTwoPacksDiff(t *testing.T) {
	t.Parallel()
	r := gitfixture.New(t)
	r.Write("a/x.txt", "orig\n")
	r.Write("b/w.txt", "w\n")
	base := r.Commit("base")
	r.Branch("feature")
	r.Write("a/x.txt", "EVIL\n")
	r.Write("b/w.txt", "w2\n")
	head := r.Commit("feature")
	gitDir := r.CommonDir()
	evil, orig := r.OID(head+":a/x.txt"), r.OID(base+":a/x.txt")
	btrees := map[string]bool{r.OID(base + ":b"): true, r.OID(head + ":b"): true}

	var real, other []packEntry
	for _, line := range strings.Split(strings.TrimSpace(r.Git("rev-list", "--objects", "--all")), "\n") {
		oid, _, _ := strings.Cut(line, " ")
		typ := strings.TrimSpace(r.Git("cat-file", "-t", oid))
		e := packEntry{oid, typ, []byte(r.Git("cat-file", typ, oid))}
		if btrees[oid] {
			other = append(other, e)
			continue
		}
		real = append(real, e)
	}
	other = append(other,
		packEntry{orig, "blob", []byte("orig\n")},
		packEntry{evil, "blob", []byte("harmless\n")})
	// Only the packs from here on.
	objects := filepath.Join(gitDir, "objects")
	ents, err := os.ReadDir(objects)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range ents {
		if len(e.Name()) == 2 || e.Name() == "pack" {
			if err := os.RemoveAll(filepath.Join(objects, e.Name())); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := os.Mkdir(filepath.Join(objects, "pack"), 0o755); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	writePack(t, gitDir, real, now)
	writePack(t, gitDir, other, now.Add(-time.Hour))

	// The forgery takes: git's own diff of the repository shows the other copy, while
	// reading the ids in the check's order gives the real ones.
	if out := r.Git("diff", base, head); !strings.Contains(out, "+harmless") {
		t.Fatalf("git diff does not show the forged copy:\n%s", out)
	}
	repo, err := Open(ctx, osEnv, r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	files, err := repo.Diff(ctx, base, head)
	if err != nil {
		// Refused is safe too; what must not happen is a diff showing the forged copy.
		t.Logf("Diff refused: %v", err)
		return
	}
	var got strings.Builder
	for _, f := range files {
		for _, h := range f.Hunks {
			for _, l := range h.Lines {
				got.WriteString(l.Text + "\n")
			}
		}
	}
	if strings.Contains(got.String(), "harmless") || !strings.Contains(got.String(), "EVIL") {
		t.Errorf("Diff shows %q, want the checked content (EVIL)", got.String())
	}
	if b, err := repo.File(ctx, head, "a/x.txt", 100); err == nil && string(b) != "EVIL\n" {
		t.Errorf("File = %q, want the checked content", b)
	}
	cs, err := repo.Commits(ctx, base, head)
	if err != nil || len(cs) != 1 || cs[0].Subject != "feature" {
		t.Errorf("Commits = %+v, %v", cs, err)
	}
}
