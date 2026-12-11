package gitrepo

// The least that git's environment must leave out (openspec/changes/test-env
// design-process.md 3.4), written out here on its own (the union of the three lists before
// stage 2b, and the history's and diff's variables its review found), so that taking a name out of dropped fails the tests. The names that begin a
// kind (GIT_TRACE*, GIT_CONFIG_KEY_*, GIT_CONFIG_VALUE_*) are given by examples.

// mustDrop are left out by every Policy.
var mustDrop = []string{
	// Another repository, work tree, index or object store.
	"GIT_DIR", "GIT_COMMON_DIR", "GIT_WORK_TREE", "GIT_NAMESPACE", "GIT_OBJECT_DIRECTORY",
	"GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_INDEX_FILE", "GIT_IMPLICIT_WORK_TREE",
	// Another history, the diff's form.
	"GIT_GRAFT_FILE", "GIT_SHALLOW_FILE", "GIT_DIFF_OPTS",
	// Settings.
	"GIT_CONFIG", "GIT_CONFIG_PARAMETERS", "GIT_CONFIG_COUNT", "GIT_CONFIG_KEY_0", "GIT_CONFIG_VALUE_0",
	"GIT_CONFIG_KEY_12", "GIT_CONFIG_VALUE_12",
	// Another program.
	"GIT_EXEC_PATH", "GIT_EXTERNAL_DIFF", "GIT_PAGER", "GIT_EDITOR",
	// A file written.
	"GIT_TRACE", "GIT_TRACE_PACKET", "GIT_TRACE_CURL", "GIT_TRACE2", "GIT_TRACE2_EVENT", "GIT_TRACE_SETUP",
	// The protocols allowed.
	"GIT_PROTOCOL_FROM_USER",
}

// mustDropButNet are left out by every Policy but Net, which keeps the user's ssh command
// and askpass.
var mustDropButNet = []string{"GIT_SSH", "GIT_SSH_COMMAND", "GIT_ASKPASS"}
