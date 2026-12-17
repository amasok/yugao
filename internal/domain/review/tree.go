package review

// TreeEntry is one entry of a git tree (git ls-tree): its mode (100644, 100755, 120000 a
// symbolic link, 160000 a submodule's commit, 040000 a tree), its type, its object id and
// its path from the top of the tree.
type TreeEntry struct {
	Mode string
	Type string
	OID  string
	Path string
}

// The modes of a tree's entries that are told apart.
const (
	ModeFile      = "100644"
	ModeExec      = "100755"
	ModeSymlink   = "120000"
	ModeSubmodule = "160000"
	ModeTree      = "040000"
)

// Regular reports whether the entry is a file whose content is its own (not a symbolic
// link, a submodule or a tree).
func (e TreeEntry) Regular() bool {
	return e.Type == "blob" && (e.Mode == ModeFile || e.Mode == ModeExec)
}
