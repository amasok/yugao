package cli

import "testing"

// --body-file that is no file of a body: refused before the store is opened.
func TestAttackArtifactProposeBodyFile(t *testing.T) {
	t.Parallel()
	for name, path := range map[string]string{"a folder": t.TempDir(), "an empty path": ""} {
		if err, opened := runArtifact(t, "", "propose", "feat/x", "--name", "notes", "--body-file", path); err == nil || opened {
			t.Errorf("%s: err %v, opened %v", name, err, opened)
		}
	}
	// --withdraw with an empty --body-file is still the two together.
	if err, opened := runArtifact(t, "", "propose", "feat/x", "--name", "notes", "--withdraw", "--body-file", ""); err == nil || opened {
		t.Errorf("withdraw and an empty path: err %v, opened %v", err, opened)
	}
}
