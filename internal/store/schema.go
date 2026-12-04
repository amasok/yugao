package store

// migrations are applied in order; PRAGMA user_version records how many have run.
// Never edit or reorder an existing entry: append a new one at the end. Branches that add
// migrations at the same time get the same number, so the leader decides the order they
// are merged in.
var migrations = []string{
	// 1: the local review (openspec/changes/local-self-review design.md 2 章). The store is
	// one per repository (ADR 0106), so the repository is one row of repo_meta.
	`CREATE TABLE repo_meta (
  id          INTEGER PRIMARY KEY CHECK (id = 1),
  owner       TEXT, name TEXT,
  remote      TEXT,
  updated_at  TEXT NOT NULL
);
CREATE TABLE changes (
  id            TEXT PRIMARY KEY,
  role          TEXT NOT NULL CHECK (role IN ('mine')),
  base_branch   TEXT NOT NULL,
  head_branch   TEXT NOT NULL,
  start_oid     TEXT NOT NULL,
  base_oid      TEXT NOT NULL,
  head_oid      TEXT NOT NULL,
  reviewed_oid  TEXT,
  turn          TEXT NOT NULL CHECK (turn IN ('user','agent')),
  round         INTEGER NOT NULL DEFAULT 0,
  state         TEXT NOT NULL CHECK (state IN ('open','published','closed')),
  title         TEXT NOT NULL,
  body          TEXT NOT NULL DEFAULT '',
  pr_number     INTEGER, pr_node_id TEXT, pr_url TEXT,
  created_by    TEXT NOT NULL,
  created_at    TEXT NOT NULL, updated_at TEXT NOT NULL
);
CREATE UNIQUE INDEX changes_live_head ON changes(head_branch) WHERE state IN ('open','published');
CREATE TABLE rounds (
  change_id     TEXT NOT NULL REFERENCES changes(id),
  number        INTEGER NOT NULL,
  handed_off_at TEXT NOT NULL, handed_off_oid TEXT NOT NULL,
  requested_at  TEXT, requested_oid TEXT, message TEXT,
  closed_by     TEXT CHECK (closed_by IN ('request','take_back')),
  PRIMARY KEY (change_id, number)
);
CREATE TABLE threads (
  id            TEXT PRIMARY KEY,
  change_id     TEXT NOT NULL REFERENCES changes(id),
  state         TEXT NOT NULL CHECK (state IN ('open','addressed','resolved')),
  path TEXT, side TEXT CHECK (side IN ('LEFT','RIGHT')),
  start_line INTEGER, line INTEGER, commit_oid TEXT, base_oid TEXT,
  cur_path TEXT, cur_start_line INTEGER, cur_line INTEGER,
  outdated      INTEGER NOT NULL DEFAULT 0,
  created_by    TEXT NOT NULL, created_at TEXT NOT NULL, updated_at TEXT NOT NULL
);
CREATE INDEX threads_change ON threads(change_id);
CREATE TABLE comments (
  id         TEXT PRIMARY KEY,
  thread_id  TEXT NOT NULL REFERENCES threads(id),
  author     TEXT NOT NULL,
  state      TEXT NOT NULL CHECK (state IN ('draft','sent_local')),
  body       TEXT NOT NULL,
  round      INTEGER,
  created_at TEXT NOT NULL, updated_at TEXT NOT NULL
);
CREATE INDEX comments_thread ON comments(thread_id);
CREATE TABLE fix_links (
  thread_id  TEXT NOT NULL REFERENCES threads(id),
  oid        TEXT NOT NULL,
  source     TEXT NOT NULL CHECK (source IN ('trailer','explicit')),
  lost       INTEGER NOT NULL DEFAULT 0,
  linked_by  TEXT NOT NULL, linked_at TEXT NOT NULL,
  PRIMARY KEY (thread_id, oid)
);`,
	// 2: the outbox, what is sent to GitHub once the user approved it (design.md 2 章 and
	// 7 章, ADR 0100). approved_by's CHECK backs up the use case's actor.Can.
	`CREATE TABLE outbox (
  id          TEXT PRIMARY KEY,
  change_id   TEXT NOT NULL REFERENCES changes(id),
  approval_id TEXT NOT NULL,
  seq         INTEGER NOT NULL,
  kind        TEXT NOT NULL CHECK (kind IN ('push_branch','create_pr')),
  payload     TEXT NOT NULL,
  digest      TEXT NOT NULL,
  approved_by TEXT NOT NULL CHECK (approved_by = 'user:tui'),
  approved_at TEXT NOT NULL,
  viewer_id   TEXT NOT NULL, viewer_login TEXT NOT NULL,
  state       TEXT NOT NULL CHECK (state IN ('pending','sending','done','failed','held','discarded')),
  verify      INTEGER NOT NULL DEFAULT 0,
  marker      TEXT,
  attempts    INTEGER NOT NULL DEFAULT 0,
  first_sent_at TEXT,
  result      TEXT,
  signature   TEXT NOT NULL DEFAULT '',
  created_at  TEXT NOT NULL, updated_at TEXT NOT NULL,
  UNIQUE (approval_id, seq)
);
CREATE INDEX outbox_change ON outbox(change_id, state);`,
}
