package readmodel

import "testing"

// The counts that are not known though GitHub or the worktrees were read (the review of
// cross-repo-first stage 1): a repository the reading did not come to, one's own pull
// requests of a repository whose store cannot tell which are in yugao, a cut search, and
// planned branches beyond the bound.

func TestSummarizeReposNotYetRead(t *testing.T) {
	t.Parallel()
	read := okRepo("read")
	since := okRepo("since") // registered after the reading, or not yet in its round
	local := okRepo("local")
	local.GitHub = "" // no GitHub repository: nothing to read
	others := &Others{ReadRepos: map[string]bool{"acme/read": true}}
	got := SummarizeRepos([]CrossRepo{read, since, local}, others, nil, nil)
	if s := byName(t, got, "read"); s.Asks == nil || s.Mine == nil {
		t.Errorf("read = %+v", s)
	}
	if s := byName(t, got, "since"); s.Asks != nil || s.AsksYou != nil || s.Mine != nil {
		t.Errorf("not yet read = %+v, want unknown", s)
	}
	if s := byName(t, got, "local"); s.Asks == nil {
		t.Errorf("no GitHub = %+v", s)
	}
	// The owner/name is matched whatever its case.
	read.GitHub = "ACME/Read"
	if s := SummarizeRepos([]CrossRepo{read}, others, nil, nil)[0]; s.Asks == nil {
		t.Errorf("case = %+v", s)
	}
}

func TestSummarizeReposMineUnconfirmed(t *testing.T) {
	t.Parallel()
	older := okRepo("older")
	older.Status = CrossOlder
	ok := okRepo("ok")
	others := &Others{Mine: []MinePR{{Key: older.Key, Repo: "older", Number: 5}, {Key: ok.Key, Repo: "ok", Number: 6}}}
	repos := []CrossRepo{older, ok}
	rows, _ := UnlinkedMine(*others, repos)
	got := SummarizeRepos(repos, others, rows, nil)
	if s := byName(t, got, "older"); s.Mine != nil {
		t.Errorf("an older store's own pull requests = %d, want unknown", *s.Mine)
	}
	if s := byName(t, got, "ok"); s.Mine == nil || *s.Mine != 1 || s.Group != "later" {
		t.Errorf("ok = %+v", s)
	}
	others.MinePartial = true
	for _, s := range SummarizeRepos(repos, others, rows, nil) {
		if s.Mine != nil {
			t.Errorf("%s after a cut search = %d, want unknown", s.Name, *s.Mine)
		}
	}
}

func TestSummarizeReposPlannedBeyond(t *testing.T) {
	t.Parallel()
	a, b := okRepo("a"), okRepo("b")
	planned := &StatusPlanned{State: PlannedOK, Rows: []PlannedRow{{Key: a.Key}},
		Notes: []PlannedNote{{Key: b.Key, Text: "unreadable"}}}
	got := SummarizeRepos([]CrossRepo{a, b}, nil, nil, planned)
	if s := byName(t, got, "a"); s.Planned == nil || *s.Planned != 1 {
		t.Errorf("a = %+v", s)
	}
	if s := byName(t, got, "b"); s.Planned != nil {
		t.Errorf("b's worktrees unreadable = %d, want unknown", *s.Planned)
	}
	planned.More = 3
	for _, s := range SummarizeRepos([]CrossRepo{a, b}, nil, nil, planned) {
		if s.Planned != nil {
			t.Errorf("%s beyond the bound = %d, want unknown", s.Name, *s.Planned)
		}
	}
}

func TestRepoSummaryAttentionNames(t *testing.T) {
	t.Parallel()
	for g := AttentionAct; g <= AttentionNothing; g++ {
		if attentionNames[g] == "" {
			t.Errorf("group %d has no name", g)
		}
	}
	s := SummarizeRepos([]CrossRepo{okRepo("x", MarkFailed)}, nil, nil, nil)[0]
	if s.Group != "act" {
		t.Errorf("group = %q", s.Group)
	}
}
