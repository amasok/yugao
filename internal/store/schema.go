package store

// migrations are applied in order; PRAGMA user_version records how many have run.
// Never edit or reorder an existing entry: append a new one at the end. Branches that add
// migrations at the same time get the same number, so the leader decides the order they
// are merged in.
var migrations = []string{
	// 1: the local review (openspec/changes/archive/2026-12-04-local-self-review design.md
	// 2 章). The store is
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
	// 3: the pull request's side (openspec/changes/archive/2026-12-04-review-response design.md 3.1): the
	// link's signature, the GitHub threads and comments the sync copies, the pull request
	// as last read, and the pause after GitHub's rate limit. Columns are added; no table
	// is made again.
	`ALTER TABLE changes ADD COLUMN pr_link_sig TEXT;
ALTER TABLE threads ADD COLUMN origin TEXT NOT NULL DEFAULT 'local' CHECK (origin IN ('local','github'));
ALTER TABLE threads ADD COLUMN gh_node_id TEXT;
ALTER TABLE threads ADD COLUMN gh_subject TEXT CHECK (gh_subject IN ('line','file','conversation'));
ALTER TABLE threads ADD COLUMN gh_outdated_local INTEGER NOT NULL DEFAULT 0;
ALTER TABLE threads ADD COLUMN gh_can_reply INTEGER NOT NULL DEFAULT 0;
ALTER TABLE threads ADD COLUMN gh_can_resolve INTEGER NOT NULL DEFAULT 0;
ALTER TABLE threads ADD COLUMN gh_gone INTEGER NOT NULL DEFAULT 0;
ALTER TABLE threads ADD COLUMN gh_awaiting INTEGER NOT NULL DEFAULT 0;
ALTER TABLE threads ADD COLUMN gh_local_at TEXT;
CREATE UNIQUE INDEX threads_gh ON threads(change_id, gh_node_id) WHERE gh_node_id IS NOT NULL;
CREATE UNIQUE INDEX threads_conversation ON threads(change_id) WHERE gh_subject = 'conversation';
CREATE INDEX threads_awaiting ON threads(gh_awaiting) WHERE gh_awaiting = 1;
ALTER TABLE comments ADD COLUMN origin TEXT NOT NULL DEFAULT 'local' CHECK (origin IN ('local','github'));
ALTER TABLE comments ADD COLUMN gh_node_id TEXT;
ALTER TABLE comments ADD COLUMN gh_url TEXT;
ALTER TABLE comments ADD COLUMN gh_kind TEXT CHECK (gh_kind IN ('review_comment','review_body','pr_comment'));
ALTER TABLE comments ADD COLUMN gh_review_state TEXT;
ALTER TABLE comments ADD COLUMN gh_author_type TEXT;
ALTER TABLE comments ADD COLUMN gh_insider INTEGER NOT NULL DEFAULT 0;
ALTER TABLE comments ADD COLUMN gh_edited INTEGER NOT NULL DEFAULT 0;
ALTER TABLE comments ADD COLUMN gh_local_at TEXT;
ALTER TABLE comments ADD COLUMN hidden_html INTEGER NOT NULL DEFAULT 0;
ALTER TABLE comments ADD COLUMN truncated INTEGER NOT NULL DEFAULT 0;
ALTER TABLE comments ADD COLUMN seen INTEGER NOT NULL DEFAULT 1;
ALTER TABLE comments ADD COLUMN agent_visible INTEGER NOT NULL DEFAULT 1;
CREATE UNIQUE INDEX comments_gh ON comments(thread_id, gh_node_id) WHERE gh_node_id IS NOT NULL;
CREATE TABLE pr_snapshots (
  change_id       TEXT PRIMARY KEY REFERENCES changes(id),
  number          INTEGER NOT NULL, node_id TEXT NOT NULL,
  state           TEXT NOT NULL CHECK (state IN ('OPEN','CLOSED','MERGED')),
  is_draft        INTEGER NOT NULL,
  head_oid        TEXT NOT NULL,
  base_branch     TEXT NOT NULL,
  review_decision TEXT,
  mergeable       TEXT, merge_state TEXT,
  merge_methods   TEXT NOT NULL,
  checks          TEXT NOT NULL,
  reviewers       TEXT NOT NULL,
  viewer_id       TEXT NOT NULL, viewer_login TEXT NOT NULL,
  complete        INTEGER NOT NULL,
  read_at         TEXT NOT NULL,
  synced_at       TEXT NOT NULL
);
CREATE TABLE gh_backoff (
  id          INTEGER PRIMARY KEY CHECK (id = 1),
  until_at    TEXT NOT NULL,
  backoff_sec INTEGER NOT NULL CHECK (backoff_sec BETWEEN 60 AND 900)
);`,
	// 4: the round trip after the pull request (openspec/changes/archive/2026-12-04-review-response design.md
	// 3.2): the replies to GitHub drafted here, the user's choices of resolving on sending
	// and of holding a thread from the agent, and who closed a change (the sync closing a
	// merged pull request's change is GitHub's, 2.4 の 10).
	`CREATE TABLE gh_replies (
  id             TEXT PRIMARY KEY,
  change_id      TEXT NOT NULL REFERENCES changes(id),
  thread_id      TEXT NOT NULL REFERENCES threads(id),
  body           TEXT NOT NULL,
  written_by     TEXT NOT NULL,
  picked         INTEGER NOT NULL DEFAULT 0,
  state          TEXT NOT NULL CHECK (state IN ('draft','posted')),
  posted_node_id TEXT, posted_url TEXT,
  created_at     TEXT NOT NULL, updated_at TEXT NOT NULL
);
CREATE UNIQUE INDEX gh_replies_live ON gh_replies(thread_id) WHERE state = 'draft';
CREATE INDEX gh_replies_change ON gh_replies(change_id);
ALTER TABLE threads ADD COLUMN resolve_on_send INTEGER NOT NULL DEFAULT 0;
ALTER TABLE threads ADD COLUMN hold TEXT NOT NULL DEFAULT 'auto' CHECK (hold IN ('auto','hold','give'));
ALTER TABLE changes ADD COLUMN closed_by TEXT;`,
	// 5: the outbox made again for the kinds of operations of the second stage
	// (openspec/changes/archive/2026-12-04-review-response design.md 3.3): SQLite cannot change a CHECK, so the
	// table is made anew with the approval's kind and the operation's target, and the first
	// stage's rows are copied as publish_pr with the same values (their signatures stay
	// v1's). Nothing refers to the outbox, so no foreign key breaks.
	`CREATE TABLE outbox_v2 (
  id            TEXT PRIMARY KEY,
  change_id     TEXT NOT NULL REFERENCES changes(id),
  approval_id   TEXT NOT NULL,
  approval_kind TEXT NOT NULL DEFAULT 'publish_pr',
  seq           INTEGER NOT NULL,
  kind          TEXT NOT NULL,
  target        TEXT,
  payload       TEXT NOT NULL,
  digest        TEXT NOT NULL,
  approved_by   TEXT NOT NULL CHECK (approved_by = 'user:tui'),
  approved_at   TEXT NOT NULL,
  viewer_id     TEXT NOT NULL, viewer_login TEXT NOT NULL,
  state         TEXT NOT NULL CHECK (state IN ('pending','sending','done','failed','held','discarded')),
  verify        INTEGER NOT NULL DEFAULT 0,
  marker        TEXT,
  attempts      INTEGER NOT NULL DEFAULT 0,
  first_sent_at TEXT,
  result        TEXT,
  signature     TEXT NOT NULL DEFAULT '',
  created_at    TEXT NOT NULL, updated_at TEXT NOT NULL,
  UNIQUE (approval_id, seq),
  CHECK ((approval_kind = 'publish_pr' AND kind IN ('push_branch','create_pr'))
      OR (approval_kind = 'respond_pr' AND kind IN ('push_branch','reply_thread','comment_pr','resolve_thread','request_reviews'))
      OR (approval_kind = 'merge_pr'   AND kind = 'merge_pr'))
);
INSERT INTO outbox_v2 (id, change_id, approval_id, approval_kind, seq, kind, payload, digest, approved_by, approved_at,
  viewer_id, viewer_login, state, verify, marker, attempts, first_sent_at, result, signature, created_at, updated_at)
SELECT id, change_id, approval_id, 'publish_pr', seq, kind, payload, digest, approved_by, approved_at,
  viewer_id, viewer_login, state, verify, marker, attempts, first_sent_at, result, signature, created_at, updated_at
FROM outbox;
DROP TABLE outbox;
ALTER TABLE outbox_v2 RENAME TO outbox;
CREATE INDEX outbox_change ON outbox(change_id, state);
CREATE INDEX outbox_target ON outbox(target) WHERE target IS NOT NULL;`,
	// 6: the reviewers to ask (openspec/changes/archive/2026-12-05-request-reviewers design.md 6 章): the
	// approval to publish may end with a review request, so the outbox is made again (as in
	// 5) with ('publish_pr', 'request_reviews') in its CHECK, every row copied as it is; and
	// a change keeps the names an agent proposed (a JSON list of strings).
	`CREATE TABLE outbox_v3 (
  id            TEXT PRIMARY KEY,
  change_id     TEXT NOT NULL REFERENCES changes(id),
  approval_id   TEXT NOT NULL,
  approval_kind TEXT NOT NULL DEFAULT 'publish_pr',
  seq           INTEGER NOT NULL,
  kind          TEXT NOT NULL,
  target        TEXT,
  payload       TEXT NOT NULL,
  digest        TEXT NOT NULL,
  approved_by   TEXT NOT NULL CHECK (approved_by = 'user:tui'),
  approved_at   TEXT NOT NULL,
  viewer_id     TEXT NOT NULL, viewer_login TEXT NOT NULL,
  state         TEXT NOT NULL CHECK (state IN ('pending','sending','done','failed','held','discarded')),
  verify        INTEGER NOT NULL DEFAULT 0,
  marker        TEXT,
  attempts      INTEGER NOT NULL DEFAULT 0,
  first_sent_at TEXT,
  result        TEXT,
  signature     TEXT NOT NULL DEFAULT '',
  created_at    TEXT NOT NULL, updated_at TEXT NOT NULL,
  UNIQUE (approval_id, seq),
  CHECK ((approval_kind = 'publish_pr' AND kind IN ('push_branch','create_pr','request_reviews'))
      OR (approval_kind = 'respond_pr' AND kind IN ('push_branch','reply_thread','comment_pr','resolve_thread','request_reviews'))
      OR (approval_kind = 'merge_pr'   AND kind = 'merge_pr'))
);
INSERT INTO outbox_v3 (id, change_id, approval_id, approval_kind, seq, kind, target, payload, digest, approved_by, approved_at,
  viewer_id, viewer_login, state, verify, marker, attempts, first_sent_at, result, signature, created_at, updated_at)
SELECT id, change_id, approval_id, approval_kind, seq, kind, target, payload, digest, approved_by, approved_at,
  viewer_id, viewer_login, state, verify, marker, attempts, first_sent_at, result, signature, created_at, updated_at
FROM outbox;
DROP TABLE outbox;
ALTER TABLE outbox_v3 RENAME TO outbox;
CREATE INDEX outbox_change ON outbox(change_id, state);
CREATE INDEX outbox_target ON outbox(target) WHERE target IS NOT NULL;
ALTER TABLE changes ADD COLUMN proposed_reviewers TEXT NOT NULL DEFAULT '[]';`,
	// 7: the replies stacked on the pending review (openspec/changes/archive/2026-12-06-review-others
	// design-pending.md 6 章): the outbox made again (as in 5) with ('respond_pr',
	// 'pending_review') and ('respond_pr', 'review_body') in its CHECK, every row copied as it
	// is; and a sent reply says whether it is on the viewer's pending review (1: stacked, not
	// submitted; 2: gone from it; 0: submitted, or sent at once).
	`CREATE TABLE outbox_v4 (
  id            TEXT PRIMARY KEY,
  change_id     TEXT NOT NULL REFERENCES changes(id),
  approval_id   TEXT NOT NULL,
  approval_kind TEXT NOT NULL DEFAULT 'publish_pr',
  seq           INTEGER NOT NULL,
  kind          TEXT NOT NULL,
  target        TEXT,
  payload       TEXT NOT NULL,
  digest        TEXT NOT NULL,
  approved_by   TEXT NOT NULL CHECK (approved_by = 'user:tui'),
  approved_at   TEXT NOT NULL,
  viewer_id     TEXT NOT NULL, viewer_login TEXT NOT NULL,
  state         TEXT NOT NULL CHECK (state IN ('pending','sending','done','failed','held','discarded')),
  verify        INTEGER NOT NULL DEFAULT 0,
  marker        TEXT,
  attempts      INTEGER NOT NULL DEFAULT 0,
  first_sent_at TEXT,
  result        TEXT,
  signature     TEXT NOT NULL DEFAULT '',
  created_at    TEXT NOT NULL, updated_at TEXT NOT NULL,
  UNIQUE (approval_id, seq),
  CHECK ((approval_kind = 'publish_pr' AND kind IN ('push_branch','create_pr','request_reviews'))
      OR (approval_kind = 'respond_pr' AND kind IN ('push_branch','reply_thread','comment_pr','resolve_thread',
                                                     'request_reviews','pending_review','review_body'))
      OR (approval_kind = 'merge_pr'   AND kind = 'merge_pr'))
);
INSERT INTO outbox_v4 (id, change_id, approval_id, approval_kind, seq, kind, target, payload, digest, approved_by, approved_at,
  viewer_id, viewer_login, state, verify, marker, attempts, first_sent_at, result, signature, created_at, updated_at)
SELECT id, change_id, approval_id, approval_kind, seq, kind, target, payload, digest, approved_by, approved_at,
  viewer_id, viewer_login, state, verify, marker, attempts, first_sent_at, result, signature, created_at, updated_at
FROM outbox;
DROP TABLE outbox;
ALTER TABLE outbox_v4 RENAME TO outbox;
CREATE INDEX outbox_change ON outbox(change_id, state);
CREATE INDEX outbox_target ON outbox(target) WHERE target IS NOT NULL;
ALTER TABLE gh_replies ADD COLUMN on_pending INTEGER NOT NULL DEFAULT 0 CHECK (on_pending IN (0,1,2));`,
	// 8: another person's pull request reviewed here (openspec/changes/archive/2026-12-06-review-others
	// design-theirs.md 1.2): changes made again with ('mine','theirs') in role's CHECK, every
	// column and row copied as it is; a live head branch is unique among one's own changes,
	// an open pull request among the theirs ones. threads, rounds, outbox, gh_replies and
	// pr_snapshots refer to changes, so the foreign keys are off while it runs (fkOff) and
	// checked before it commits. The snapshot keeps the author of a theirs pull request.
	fkOff + `CREATE TABLE changes_v2 (
  id                 TEXT PRIMARY KEY,
  role               TEXT NOT NULL CHECK (role IN ('mine','theirs')),
  base_branch        TEXT NOT NULL,
  head_branch        TEXT NOT NULL,
  start_oid          TEXT NOT NULL,
  base_oid           TEXT NOT NULL,
  head_oid           TEXT NOT NULL,
  reviewed_oid       TEXT,
  turn               TEXT NOT NULL CHECK (turn IN ('user','agent')),
  round              INTEGER NOT NULL DEFAULT 0,
  state              TEXT NOT NULL CHECK (state IN ('open','published','closed')),
  title              TEXT NOT NULL,
  body               TEXT NOT NULL DEFAULT '',
  pr_number          INTEGER, pr_node_id TEXT, pr_url TEXT,
  created_by         TEXT NOT NULL,
  created_at         TEXT NOT NULL, updated_at TEXT NOT NULL,
  pr_link_sig        TEXT,
  closed_by          TEXT,
  proposed_reviewers TEXT NOT NULL DEFAULT '[]'
);
INSERT INTO changes_v2 (id, role, base_branch, head_branch, start_oid, base_oid, head_oid, reviewed_oid, turn, round, state,
  title, body, pr_number, pr_node_id, pr_url, created_by, created_at, updated_at, pr_link_sig, closed_by, proposed_reviewers)
SELECT id, role, base_branch, head_branch, start_oid, base_oid, head_oid, reviewed_oid, turn, round, state,
  title, body, pr_number, pr_node_id, pr_url, created_by, created_at, updated_at, pr_link_sig, closed_by, proposed_reviewers
FROM changes;
DROP TABLE changes;
ALTER TABLE changes_v2 RENAME TO changes;
CREATE UNIQUE INDEX changes_live_head ON changes(head_branch) WHERE role = 'mine' AND state IN ('open','published');
CREATE UNIQUE INDEX changes_live_pr ON changes(pr_number) WHERE role = 'theirs' AND state = 'open';
ALTER TABLE pr_snapshots ADD COLUMN author TEXT NOT NULL DEFAULT '';`,
	// 9: the review of another person's pull request (openspec/changes/archive/2026-12-06-review-others
	// design-review.md 3.4): the outbox made again (as in 7) with ('review_pr', its kinds) in
	// its CHECK, every column and row copied as it is.
	`CREATE TABLE outbox_v5 (
  id            TEXT PRIMARY KEY,
  change_id     TEXT NOT NULL REFERENCES changes(id),
  approval_id   TEXT NOT NULL,
  approval_kind TEXT NOT NULL DEFAULT 'publish_pr',
  seq           INTEGER NOT NULL,
  kind          TEXT NOT NULL,
  target        TEXT,
  payload       TEXT NOT NULL,
  digest        TEXT NOT NULL,
  approved_by   TEXT NOT NULL CHECK (approved_by = 'user:tui'),
  approved_at   TEXT NOT NULL,
  viewer_id     TEXT NOT NULL, viewer_login TEXT NOT NULL,
  state         TEXT NOT NULL CHECK (state IN ('pending','sending','done','failed','held','discarded')),
  verify        INTEGER NOT NULL DEFAULT 0,
  marker        TEXT,
  attempts      INTEGER NOT NULL DEFAULT 0,
  first_sent_at TEXT,
  result        TEXT,
  signature     TEXT NOT NULL DEFAULT '',
  created_at    TEXT NOT NULL, updated_at TEXT NOT NULL,
  UNIQUE (approval_id, seq),
  CHECK ((approval_kind = 'publish_pr' AND kind IN ('push_branch','create_pr','request_reviews'))
      OR (approval_kind = 'respond_pr' AND kind IN ('push_branch','reply_thread','comment_pr','resolve_thread',
                                                     'request_reviews','pending_review','review_body'))
      OR (approval_kind = 'merge_pr'   AND kind = 'merge_pr')
      OR (approval_kind = 'review_pr'  AND kind IN ('reply_thread','resolve_thread','submit_review','pending_review',
                                                     'review_thread','review_body')))
);
INSERT INTO outbox_v5 (id, change_id, approval_id, approval_kind, seq, kind, target, payload, digest, approved_by, approved_at,
  viewer_id, viewer_login, state, verify, marker, attempts, first_sent_at, result, signature, created_at, updated_at)
SELECT id, change_id, approval_id, approval_kind, seq, kind, target, payload, digest, approved_by, approved_at,
  viewer_id, viewer_login, state, verify, marker, attempts, first_sent_at, result, signature, created_at, updated_at
FROM outbox;
DROP TABLE outbox;
ALTER TABLE outbox_v5 RENAME TO outbox;
CREATE INDEX outbox_change ON outbox(change_id, state);
CREATE INDEX outbox_target ON outbox(target) WHERE target IS NOT NULL;`,
	// 10: a GitHub review thread's first comment as first read (review.StarterRecorded): a
	// thread whose first comment is another on GitHub now (the first deleted, so that a reply
	// heads it) is not resolved. Filled from the oldest GitHub comment the store has of each
	// review thread, when its writer is the one who started the thread as first copied
	// (created_by): else that first comment may have been deleted already. The sync fills
	// the others (on the same condition) and never writes it again.
	`ALTER TABLE threads ADD COLUMN gh_first_comment TEXT;
UPDATE threads SET gh_first_comment = (
  SELECT c.gh_node_id FROM comments c
  WHERE c.thread_id = threads.id AND c.origin = 'github' AND c.gh_node_id IS NOT NULL AND c.gh_node_id <> ''
    AND c.author = threads.created_by
    AND NOT EXISTS (SELECT 1 FROM comments o WHERE o.thread_id = threads.id AND o.origin = 'github' AND o.rowid <> c.rowid
      AND (o.created_at < c.created_at OR (o.created_at = c.created_at AND o.rowid < c.rowid)))
  LIMIT 1)
WHERE origin = 'github' AND gh_subject IN ('line','file');`,
	// 11: the approval in the browser (openspec/changes/archive/2026-12-07-web-approval design.md 2 章・4.3, ADR
	// 0112): the outbox made again (as in 9) with approved_by IN ('user:tui','user:web'),
	// every column and row copied as it is; and web_approvals, the passkey's results of each
	// browser approval, kept to check what was approved again (never read before sending:
	// whether an operation is sent stays the approval key's HMAC's). Its binary values are
	// TEXT holding base64url (the store's driver makes every value it reads safe as text).
	`CREATE TABLE outbox_v6 (
  id            TEXT PRIMARY KEY,
  change_id     TEXT NOT NULL REFERENCES changes(id),
  approval_id   TEXT NOT NULL,
  approval_kind TEXT NOT NULL DEFAULT 'publish_pr',
  seq           INTEGER NOT NULL,
  kind          TEXT NOT NULL,
  target        TEXT,
  payload       TEXT NOT NULL,
  digest        TEXT NOT NULL,
  approved_by   TEXT NOT NULL CHECK (approved_by IN ('user:tui','user:web')),
  approved_at   TEXT NOT NULL,
  viewer_id     TEXT NOT NULL, viewer_login TEXT NOT NULL,
  state         TEXT NOT NULL CHECK (state IN ('pending','sending','done','failed','held','discarded')),
  verify        INTEGER NOT NULL DEFAULT 0,
  marker        TEXT,
  attempts      INTEGER NOT NULL DEFAULT 0,
  first_sent_at TEXT,
  result        TEXT,
  signature     TEXT NOT NULL DEFAULT '',
  created_at    TEXT NOT NULL, updated_at TEXT NOT NULL,
  UNIQUE (approval_id, seq),
  CHECK ((approval_kind = 'publish_pr' AND kind IN ('push_branch','create_pr','request_reviews'))
      OR (approval_kind = 'respond_pr' AND kind IN ('push_branch','reply_thread','comment_pr','resolve_thread',
                                                     'request_reviews','pending_review','review_body'))
      OR (approval_kind = 'merge_pr'   AND kind = 'merge_pr')
      OR (approval_kind = 'review_pr'  AND kind IN ('reply_thread','resolve_thread','submit_review','pending_review',
                                                     'review_thread','review_body')))
);
INSERT INTO outbox_v6 (id, change_id, approval_id, approval_kind, seq, kind, target, payload, digest, approved_by, approved_at,
  viewer_id, viewer_login, state, verify, marker, attempts, first_sent_at, result, signature, created_at, updated_at)
SELECT id, change_id, approval_id, approval_kind, seq, kind, target, payload, digest, approved_by, approved_at,
  viewer_id, viewer_login, state, verify, marker, attempts, first_sent_at, result, signature, created_at, updated_at
FROM outbox;
DROP TABLE outbox;
ALTER TABLE outbox_v6 RENAME TO outbox;
CREATE INDEX outbox_change ON outbox(change_id, state);
CREATE INDEX outbox_target ON outbox(target) WHERE target IS NOT NULL;
CREATE TABLE web_approvals (
  approval_id        TEXT PRIMARY KEY,
  credential_id      TEXT NOT NULL,
  challenge_input    TEXT NOT NULL,
  client_data_json   TEXT NOT NULL,
  authenticator_data TEXT NOT NULL,
  signature          TEXT NOT NULL,
  created_at         TEXT NOT NULL
);`,
	// 12: the head's repository of another person's pull request from a fork (#42 の 5),
	// "owner/name" or '' (the same repository, or not known: every change before this).
	// Shown only, as owner:branch; the head branch and the signed link are as they were.
	`ALTER TABLE changes ADD COLUMN head_repo TEXT NOT NULL DEFAULT '' CHECK (length(head_repo) <= 200);`,
	// 13: the title and body of a pull request rewritten after it is opened (#166,
	// openspec/changes/archive/2026-12-15-pr-edit design.md 2 章). pr_edits holds the proposal (one a change):
	// a NULL field keeps GitHub's; seen_* is the SHA-256 (hex) of pr_snapshots' title / body
	// the proposal was made on, only for the fields it changes. pr_snapshots gets GitHub's
	// title and body as read (text_read = 0: a row from before 13, not read yet). The outbox
	// is made again (as in 11), every column and row copied as it is, with
	// ('edit_pr','update_pr') in its CHECK. No table refers to the outbox: no fkOff.
	`CREATE TABLE pr_edits (
  change_id  TEXT PRIMARY KEY REFERENCES changes(id),
  title      TEXT CHECK (title IS NULL OR length(title) BETWEEN 1 AND 256),
  body       TEXT CHECK (body IS NULL OR length(CAST(body AS BLOB)) <= 65000),
  seen_title TEXT CHECK (seen_title IS NULL OR length(seen_title) = 64),
  seen_body  TEXT CHECK (seen_body IS NULL OR length(seen_body) = 64),
  created_by TEXT NOT NULL CHECK (length(created_by) BETWEEN 1 AND 200),
  created_at TEXT NOT NULL, updated_at TEXT NOT NULL,
  CHECK (title IS NOT NULL OR body IS NOT NULL),
  CHECK ((title IS NULL) = (seen_title IS NULL) AND (body IS NULL) = (seen_body IS NULL))
);
ALTER TABLE pr_snapshots ADD COLUMN title TEXT NOT NULL DEFAULT '';
ALTER TABLE pr_snapshots ADD COLUMN body TEXT NOT NULL DEFAULT '';
ALTER TABLE pr_snapshots ADD COLUMN body_cut INTEGER NOT NULL DEFAULT 0;
ALTER TABLE pr_snapshots ADD COLUMN text_read INTEGER NOT NULL DEFAULT 0;
CREATE TABLE outbox_v7 (
  id            TEXT PRIMARY KEY,
  change_id     TEXT NOT NULL REFERENCES changes(id),
  approval_id   TEXT NOT NULL,
  approval_kind TEXT NOT NULL DEFAULT 'publish_pr',
  seq           INTEGER NOT NULL,
  kind          TEXT NOT NULL,
  target        TEXT,
  payload       TEXT NOT NULL,
  digest        TEXT NOT NULL,
  approved_by   TEXT NOT NULL CHECK (approved_by IN ('user:tui','user:web')),
  approved_at   TEXT NOT NULL,
  viewer_id     TEXT NOT NULL, viewer_login TEXT NOT NULL,
  state         TEXT NOT NULL CHECK (state IN ('pending','sending','done','failed','held','discarded')),
  verify        INTEGER NOT NULL DEFAULT 0,
  marker        TEXT,
  attempts      INTEGER NOT NULL DEFAULT 0,
  first_sent_at TEXT,
  result        TEXT,
  signature     TEXT NOT NULL DEFAULT '',
  created_at    TEXT NOT NULL, updated_at TEXT NOT NULL,
  UNIQUE (approval_id, seq),
  CHECK ((approval_kind = 'publish_pr' AND kind IN ('push_branch','create_pr','request_reviews'))
      OR (approval_kind = 'respond_pr' AND kind IN ('push_branch','reply_thread','comment_pr','resolve_thread',
                                                     'request_reviews','pending_review','review_body'))
      OR (approval_kind = 'merge_pr'   AND kind = 'merge_pr')
      OR (approval_kind = 'review_pr'  AND kind IN ('reply_thread','resolve_thread','submit_review','pending_review',
                                                     'review_thread','review_body'))
      OR (approval_kind = 'edit_pr'    AND kind = 'update_pr'))
);
INSERT INTO outbox_v7 (id, change_id, approval_id, approval_kind, seq, kind, target, payload, digest, approved_by, approved_at,
  viewer_id, viewer_login, state, verify, marker, attempts, first_sent_at, result, signature, created_at, updated_at)
SELECT id, change_id, approval_id, approval_kind, seq, kind, target, payload, digest, approved_by, approved_at,
  viewer_id, viewer_login, state, verify, marker, attempts, first_sent_at, result, signature, created_at, updated_at
FROM outbox;
DROP TABLE outbox;
ALTER TABLE outbox_v7 RENAME TO outbox;
CREATE INDEX outbox_change ON outbox(change_id, state);
CREATE INDEX outbox_target ON outbox(target) WHERE target IS NOT NULL;`,
	// 14: an agent's proposal to link a change to the user's own pull request (#169,
	// openspec/changes/archive/2026-12-15-link-own-pr design.md 2 章). One row a change: approved_* NULL is a
	// proposal waiting for the user; once approved the row stays as the record. Not
	// trusted (the screen reads GitHub again). web_approvals gets the kind of what was
	// approved and, for link_pr, the fingerprint (the rows before 14 are outbox approvals).
	`CREATE TABLE link_proposals (
  change_id   TEXT PRIMARY KEY REFERENCES changes(id),
  repo        TEXT NOT NULL CHECK (length(repo) BETWEEN 3 AND 200),
  pr_number   INTEGER NOT NULL CHECK (pr_number BETWEEN 1 AND 1000000000),
  pr_node_id  TEXT NOT NULL CHECK (length(pr_node_id) BETWEEN 1 AND 200),
  head_branch TEXT NOT NULL CHECK (length(head_branch) BETWEEN 1 AND 255),
  base_branch TEXT NOT NULL CHECK (length(base_branch) BETWEEN 1 AND 255),
  head_oid    TEXT NOT NULL CHECK (length(head_oid) IN (40, 64)),
  author      TEXT NOT NULL CHECK (length(author) BETWEEN 1 AND 39),
  title       TEXT NOT NULL CHECK (length(title) <= 256),
  proposed_by TEXT NOT NULL CHECK (length(proposed_by) BETWEEN 1 AND 200),
  proposed_at TEXT NOT NULL,
  approval_id TEXT,
  approved_by TEXT CHECK (approved_by IS NULL OR approved_by IN ('user:tui','user:web')),
  approved_at TEXT,
  fingerprint TEXT CHECK (fingerprint IS NULL OR length(fingerprint) = 64),
  CHECK ((approved_by IS NULL) = (approved_at IS NULL)
     AND (approved_by IS NULL) = (fingerprint IS NULL)
     AND (approved_by IS NULL) = (approval_id IS NULL))
);
CREATE INDEX link_proposals_pr ON link_proposals(pr_number);
ALTER TABLE web_approvals ADD COLUMN kind TEXT NOT NULL DEFAULT 'outbox' CHECK (kind IN ('outbox','link_pr'));
ALTER TABLE web_approvals ADD COLUMN fingerprint TEXT CHECK (fingerprint IS NULL OR length(fingerprint) = 64);`,
	// 15: an agent's proposal of the kind and the way of sending the review of another
	// person's pull request (#168, openspec/changes/archive/2026-12-15-review-proposal-web-picks design.md 2 章).
	// One row a change, replaced when put again. Only the confirmation screen's first
	// choice; not trusted (a row read back out of the table is none). proposed_by's CHECK
	// backs actor.Check: no row of a user's.
	`CREATE TABLE review_proposals (
  change_id   TEXT PRIMARY KEY REFERENCES changes(id),
  event       TEXT NOT NULL DEFAULT '' CHECK (event IN ('', 'COMMENT', 'APPROVE', 'REQUEST_CHANGES')),
  send_mode   TEXT NOT NULL DEFAULT '' CHECK (send_mode IN ('', 'submit', 'pending')),
  reason      TEXT NOT NULL DEFAULT '' CHECK (length(CAST(reason AS BLOB)) <= 1024),
  head_oid    TEXT NOT NULL,
  proposed_by TEXT NOT NULL CHECK (substr(proposed_by, 1, 6) = 'agent:'),
  proposed_at TEXT NOT NULL,
  CHECK (event <> '' OR send_mode <> '')
);`,
	// 16: the threads' marks of the viewer (openspec/changes/archive/2026-12-17-tui-redesign design-store.md 1
	// 章): when the user last opened a thread, the newest commit that changed its lines and
	// the head checked up to; the head the user last saw of a change; when the sync copied a
	// comment (or its edit) here. A thread with no unseen comment is taken as seen at the
	// migration, so that the old threads do not all come in as new.
	`CREATE TABLE thread_marks (
  thread_id    TEXT PRIMARY KEY REFERENCES threads(id),
  seen_at      TEXT,
  touched_oid  TEXT,
  touched_seen INTEGER NOT NULL DEFAULT 0,
  checked_oid  TEXT
);
ALTER TABLE changes ADD COLUMN seen_head_oid TEXT;
ALTER TABLE comments ADD COLUMN imported_at TEXT;
INSERT INTO thread_marks (thread_id, seen_at)
SELECT t.id, strftime('%Y-%m-%dT%H:%M:%f', 'now') || '000000Z' FROM threads t
WHERE NOT EXISTS (SELECT 1 FROM comments c WHERE c.thread_id = t.id AND c.seen = 0);`,
	// 17: the local memos (openspec/changes/archive/2026-12-17-tui-redesign design-store.md 2 章): a draft the
	// user took out on the screen to send and approved without stays a draft, marked. The
	// rows there are no memos. An older yugao reads the column not, and shows a memo as a
	// draft not picked (it refuses a newer store anyway, VersionError).
	`ALTER TABLE gh_replies ADD COLUMN memo INTEGER NOT NULL DEFAULT 0 CHECK (memo IN (0,1));`,
	// 18: the conversation with the agent and the proposals (openspec/changes/archive/2026-12-17-tui-redesign
	// design-store.md 3 章). An agent's draft the user had put in what to send (or made a
	// memo) before is taken as accepted then: until now putting it in was taking it.
	`CREATE TABLE agent_messages (
  id         TEXT PRIMARY KEY,
  change_id  TEXT NOT NULL REFERENCES changes(id),
  author     TEXT NOT NULL,
  kind       TEXT NOT NULL DEFAULT 'say' CHECK (kind IN ('say','discarded','accepted','edited','request')),
  body       TEXT NOT NULL CHECK (length(CAST(body AS BLOB)) BETWEEN 1 AND 65536),
  path       TEXT,
  line       INTEGER,
  thread_id  TEXT,
  created_at TEXT NOT NULL
);
CREATE INDEX agent_messages_change ON agent_messages(change_id, created_at);
ALTER TABLE gh_replies ADD COLUMN accepted_at TEXT;
UPDATE gh_replies SET accepted_at = updated_at
WHERE substr(written_by, 1, 5) <> 'user:' AND (picked = 1 OR memo = 1);`,
	// 19: what the user asks an agent (openspec/changes/archive/2026-12-17-tui-redesign design-store.md 4 章).
	// The messages and drafts tied to a request refer to it by id only, not as a foreign
	// key, so that old requests may go and the conversation stays.
	`CREATE TABLE agent_requests (
  id          TEXT PRIMARY KEY,
  change_id   TEXT NOT NULL REFERENCES changes(id),
  kind        TEXT NOT NULL CHECK (kind IN ('reply','fix','review')),
  note        TEXT NOT NULL DEFAULT '' CHECK (length(CAST(note AS BLOB)) <= 2048),
  threads     TEXT NOT NULL DEFAULT '[]',
  head_oid    TEXT NOT NULL,
  state       TEXT NOT NULL CHECK (state IN ('queued','taken','done','failed','withdrawn','canceled')),
  taken_by    TEXT,
  taken_at    TEXT,
  worktree    TEXT,
  result_oid  TEXT,
  result_note TEXT CHECK (result_note IS NULL OR length(CAST(result_note AS BLOB)) <= 4096),
  created_by  TEXT NOT NULL CHECK (substr(created_by, 1, 5) = 'user:'),
  created_at  TEXT NOT NULL,
  updated_at  TEXT NOT NULL
);
CREATE INDEX agent_requests_change ON agent_requests(change_id, state);
ALTER TABLE agent_messages ADD COLUMN request_id TEXT;
ALTER TABLE gh_replies ADD COLUMN request_id TEXT;`,
	// 20: the fix's commit the user accepted (@f, openspec/changes/archive/2026-12-17-tui-redesign
	// design-agent.md 5.3): the push of the confirmation to respond is made of it; and the
	// one pushed (it is not pushed again, nor checked again).
	`ALTER TABLE agent_requests ADD COLUMN accepted_oid TEXT;
ALTER TABLE agent_requests ADD COLUMN pushed_oid TEXT;`,
	// 21: the events for the tools outside (#197, openspec/changes/archive/2026-12-17-external-tools design.md
	// 2.2). No column of text: kinds, counts and the change's id only. seq is AUTOINCREMENT
	// so that a deleted one is never used again (the cursors). The epoch names the store:
	// made again, it is another.
	`CREATE TABLE events (
  seq INTEGER PRIMARY KEY AUTOINCREMENT,
  at TEXT NOT NULL CHECK (length(at) <= 40),
  kind TEXT NOT NULL CHECK (kind IN ('thread_handed','approval_queued','approval_sent',
                                     'approval_rejected','approval_failed','agent_request')),
  change_id TEXT NOT NULL CHECK (length(change_id) <= 40),
  approval TEXT CHECK (approval IS NULL OR approval IN
    ('publish_pr','respond_pr','merge_pr','review_pr','edit_pr','link_pr')),
  reason TEXT CHECK (reason IS NULL OR reason IN ('failed','held')),
  request TEXT CHECK (request IS NULL OR (length(request) <= 64 AND substr(request,1,4) = 'req_')),
  request_kind TEXT CHECK (request_kind IS NULL OR request_kind IN ('reply','fix','review')),
  count INTEGER NOT NULL DEFAULT 0 CHECK (count BETWEEN 0 AND 100000),
  by TEXT NOT NULL CHECK (by IN ('user','agent'))
);
CREATE TABLE event_meta (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  epoch TEXT NOT NULL CHECK (length(epoch) = 12)
);
INSERT INTO event_meta (id, epoch) VALUES (1, lower(hex(randomblob(6))));`,
	// 22: a change's references outside (#216, openspec/changes/archive/2026-12-18-change-refs design.md 3 章):
	// any keys, one value each, with the writer's kind only. No value is a key the user
	// cleared (the user only). At most 8 rows a change are kept by the app, not here.
	`CREATE TABLE change_refs (
  change_id  TEXT NOT NULL REFERENCES changes(id),
  key        TEXT NOT NULL CHECK (typeof(key) = 'text' AND length(key) BETWEEN 1 AND 32
               AND key GLOB '[a-z]*' AND key NOT GLOB '*[^a-z0-9_-]*'),
  value      TEXT CHECK (value IS NULL OR (typeof(value) = 'text'
               AND length(value) BETWEEN 1 AND 200 AND value NOT GLOB '*[^!-~]*')),
  written_by TEXT NOT NULL CHECK (written_by IN ('user','agent')),
  CHECK (value IS NOT NULL OR written_by = 'user'),
  PRIMARY KEY (change_id, key)
) WITHOUT ROWID;`,
	// 23: an agent's groups of approvals and their reason (#213, openspec/changes/archive/2026-12-19-approval-groups
	// design-store.md 1 章). The reason is stored in its visible form; the items are bound
	// to their contents' digest and the change's head when the group was made.
	`CREATE TABLE approval_groups (
  id           TEXT PRIMARY KEY CHECK (length(id) = 24 AND substr(id,1,4) = 'grp_'
                 AND substr(id,5) NOT GLOB '*[^a-z2-7]*'),
  reason       TEXT CHECK (reason IS NULL OR length(reason) BETWEEN 1 AND 6000),
  created_by   TEXT NOT NULL CHECK (length(created_by) BETWEEN 7 AND 128 AND created_by GLOB 'agent:*'),
  created_at   TEXT NOT NULL,
  rev          INTEGER NOT NULL DEFAULT 0 CHECK (rev BETWEEN 0 AND 1000000),
  discarded_at TEXT,
  discarded_by TEXT CHECK (discarded_by IS NULL OR discarded_by IN ('user:tui','user:web'))
) WITHOUT ROWID;
CREATE TABLE approval_group_items (
  group_id     TEXT NOT NULL REFERENCES approval_groups(id),
  n            INTEGER NOT NULL CHECK (n BETWEEN 1 AND 10),
  change_id    TEXT NOT NULL REFERENCES changes(id),
  kind         TEXT NOT NULL CHECK (kind IN ('publish_pr','respond_pr','merge_pr','review_pr','edit_pr','link_pr')),
  digest       TEXT NOT NULL CHECK (length(digest) = 64 AND digest NOT GLOB '*[^0-9a-f]*'),
  head_oid     TEXT NOT NULL,
  label        TEXT CHECK (label IS NULL OR (length(label) BETWEEN 1 AND 64 AND label NOT GLOB '*[^A-Za-z0-9._-]*')),
  excluded_at  TEXT,
  excluded_by  TEXT CHECK (excluded_by IS NULL OR excluded_by IN ('user:tui','user:web')),
  approved_at  TEXT,
  approval_id  TEXT,
  PRIMARY KEY (group_id, n),
  UNIQUE (group_id, change_id)
) WITHOUT ROWID;`,
	// 24: the lane of an approval waiting (#221, openspec/changes/archive/2026-12-19-approval-lane design.md
	// 4.1): a mark to narrow and show only, never in a fingerprint, a signature or what
	// is approved. '' is no lane.
	`ALTER TABLE changes ADD COLUMN lane TEXT NOT NULL DEFAULT ''
  CHECK (lane = '' OR (length(lane) BETWEEN 1 AND 64
         AND lane GLOB '[A-Za-z0-9]*' AND lane NOT GLOB '*[^A-Za-z0-9._-]*'));
ALTER TABLE approval_groups ADD COLUMN lane TEXT NOT NULL DEFAULT ''
  CHECK (lane = '' OR (length(lane) BETWEEN 1 AND 64
         AND lane GLOB '[A-Za-z0-9]*' AND lane NOT GLOB '*[^A-Za-z0-9._-]*'));`,
	// 25: the approvals whose revocations a send saw made (#237 の 3): every operation
	// finished and what it revokes in the list of the revoked. A send reads again only the
	// approvals with one done and not settled (OpStatesOfDone, through the partial index),
	// so what it reads does not grow with the approvals done. A mark only: never in a
	// fingerprint, a signature or what is approved.
	`ALTER TABLE outbox ADD COLUMN revoke_settled INTEGER NOT NULL DEFAULT 0 CHECK (revoke_settled IN (0,1));
CREATE INDEX outbox_unsettled ON outbox(approval_id) WHERE state = 'done' AND revoke_settled = 0;`,
	// 26: a request in one line, ask (#243), and when the user last read a change's
	// conversation (#246; openspec/changes/archive/2026-12-22-agent-watch design.md 6 章). agent_requests and
	// events are made again with 'ask' in their kinds, every column and row copied as it is
	// (no table refers to either). events keeps its next seq: a seq deleted is never used
	// again, and sqlite_sequence keeps one row for it. The messages before are taken as read.
	`CREATE TABLE agent_requests_v2 (
  id          TEXT PRIMARY KEY,
  change_id   TEXT NOT NULL REFERENCES changes(id),
  kind        TEXT NOT NULL CHECK (kind IN ('reply','fix','review','ask')),
  note        TEXT NOT NULL DEFAULT '' CHECK (length(CAST(note AS BLOB)) <= 2048),
  threads     TEXT NOT NULL DEFAULT '[]',
  head_oid    TEXT NOT NULL,
  state       TEXT NOT NULL CHECK (state IN ('queued','taken','done','failed','withdrawn','canceled')),
  taken_by    TEXT,
  taken_at    TEXT,
  worktree    TEXT,
  result_oid  TEXT,
  result_note TEXT CHECK (result_note IS NULL OR length(CAST(result_note AS BLOB)) <= 4096),
  created_by  TEXT NOT NULL CHECK (substr(created_by, 1, 5) = 'user:'),
  created_at  TEXT NOT NULL,
  updated_at  TEXT NOT NULL,
  accepted_oid TEXT,
  pushed_oid   TEXT
);
INSERT INTO agent_requests_v2 (id, change_id, kind, note, threads, head_oid, state, taken_by, taken_at, worktree,
  result_oid, result_note, created_by, created_at, updated_at, accepted_oid, pushed_oid)
SELECT id, change_id, kind, note, threads, head_oid, state, taken_by, taken_at, worktree,
  result_oid, result_note, created_by, created_at, updated_at, accepted_oid, pushed_oid
FROM agent_requests ORDER BY rowid;
DROP TABLE agent_requests;
ALTER TABLE agent_requests_v2 RENAME TO agent_requests;
CREATE INDEX agent_requests_change ON agent_requests(change_id, state);
CREATE TABLE events_v2 (
  seq INTEGER PRIMARY KEY AUTOINCREMENT,
  at TEXT NOT NULL CHECK (length(at) <= 40),
  kind TEXT NOT NULL CHECK (kind IN ('thread_handed','approval_queued','approval_sent',
                                     'approval_rejected','approval_failed','agent_request')),
  change_id TEXT NOT NULL CHECK (length(change_id) <= 40),
  approval TEXT CHECK (approval IS NULL OR approval IN
    ('publish_pr','respond_pr','merge_pr','review_pr','edit_pr','link_pr')),
  reason TEXT CHECK (reason IS NULL OR reason IN ('failed','held')),
  request TEXT CHECK (request IS NULL OR (length(request) <= 64 AND substr(request,1,4) = 'req_')),
  request_kind TEXT CHECK (request_kind IS NULL OR request_kind IN ('reply','fix','review','ask')),
  count INTEGER NOT NULL DEFAULT 0 CHECK (count BETWEEN 0 AND 100000),
  by TEXT NOT NULL CHECK (by IN ('user','agent'))
);
INSERT INTO events_v2 (seq, at, kind, change_id, approval, reason, request, request_kind, count, by)
SELECT seq, at, kind, change_id, approval, reason, request, request_kind, count, by FROM events;
UPDATE sqlite_sequence SET seq = max(seq, (SELECT seq FROM sqlite_sequence WHERE name = 'events'))
WHERE name = 'events_v2' AND EXISTS (SELECT 1 FROM sqlite_sequence WHERE name = 'events');
INSERT INTO sqlite_sequence (name, seq) SELECT 'events_v2', seq FROM sqlite_sequence
WHERE name = 'events' AND NOT EXISTS (SELECT 1 FROM sqlite_sequence WHERE name = 'events_v2');
DROP TABLE events;
ALTER TABLE events_v2 RENAME TO events;
CREATE TABLE message_reads (
  change_id TEXT PRIMARY KEY REFERENCES changes(id),
  read_at   TEXT NOT NULL CHECK (length(read_at) BETWEEN 1 AND 40)
) WITHOUT ROWID;
INSERT INTO message_reads (change_id, read_at)
SELECT change_id, max(created_at) FROM agent_messages
WHERE typeof(created_at) = 'text' AND length(created_at) BETWEEN 1 AND 40
GROUP BY change_id;`,
	// 27: the threads' plans and the proposals' versions (openspec/changes/archive/2026-12-22-review-layout
	// design-thread.md 3・4・6 章). A plan is a thread's (one at most); a proposal rewritten
	// or thrown away keeps its text in proposal_versions. gh_replies keeps its draft's
	// version (1 for the rows before), and the records of the proposals which proposal they
	// were and its version (none for the rows before: read as a reply draft's). No table is
	// made again.
	`CREATE TABLE thread_plans (
  thread_id   TEXT PRIMARY KEY REFERENCES threads(id),
  change_id   TEXT NOT NULL REFERENCES changes(id),
  body        TEXT NOT NULL CHECK (length(CAST(body AS BLOB)) BETWEEN 1 AND 16384),
  written_by  TEXT NOT NULL,
  version     INTEGER NOT NULL CHECK (version >= 1),
  state       TEXT NOT NULL CHECK (state IN ('waiting','accepted')),
  request_id  TEXT,
  created_at  TEXT NOT NULL, updated_at TEXT NOT NULL,
  accepted_at TEXT, accepted_by TEXT
);
CREATE INDEX thread_plans_change ON thread_plans(change_id);
CREATE TABLE proposal_versions (
  thread_id  TEXT NOT NULL REFERENCES threads(id),
  kind       TEXT NOT NULL CHECK (kind IN ('reply','plan')),
  version    INTEGER NOT NULL CHECK (version >= 1),
  body       TEXT NOT NULL CHECK (length(CAST(body AS BLOB)) BETWEEN 1 AND 65536),
  written_by TEXT NOT NULL,
  created_at TEXT NOT NULL,
  PRIMARY KEY (thread_id, kind, version)
);
ALTER TABLE gh_replies ADD COLUMN version INTEGER NOT NULL DEFAULT 1;
ALTER TABLE agent_messages ADD COLUMN proposal_kind TEXT CHECK (proposal_kind IN ('reply','plan'));
ALTER TABLE agent_messages ADD COLUMN proposal_version INTEGER;`,
	// 28: the user's message and a plan accepted as events (#263, openspec/changes/archive/
	// 2026-12-22-user-message-event design.md 4 章). events is made again as in 26, with the two
	// kinds and message, the id of the message (never its text or thread): every row keeps its
	// seq, the next seq goes on from the last one given, and event_meta (the epoch) is not
	// touched, so that a cursor kept before reads on.
	`CREATE TABLE events_v3 (
  seq INTEGER PRIMARY KEY AUTOINCREMENT,
  at TEXT NOT NULL CHECK (length(at) <= 40),
  kind TEXT NOT NULL CHECK (kind IN ('thread_handed','approval_queued','approval_sent',
                                     'approval_rejected','approval_failed','agent_request',
                                     'user_message','plan_accepted')),
  change_id TEXT NOT NULL CHECK (length(change_id) <= 40),
  approval TEXT CHECK (approval IS NULL OR approval IN
    ('publish_pr','respond_pr','merge_pr','review_pr','edit_pr','link_pr')),
  reason TEXT CHECK (reason IS NULL OR reason IN ('failed','held')),
  request TEXT CHECK (request IS NULL OR (length(request) <= 64 AND substr(request,1,4) = 'req_')),
  request_kind TEXT CHECK (request_kind IS NULL OR request_kind IN ('reply','fix','review','ask')),
  count INTEGER NOT NULL DEFAULT 0 CHECK (count BETWEEN 0 AND 100000),
  message TEXT CHECK (message IS NULL OR (length(message) <= 64 AND substr(message,1,4) = 'msg_')),
  by TEXT NOT NULL CHECK (by IN ('user','agent'))
);
INSERT INTO events_v3 (seq, at, kind, change_id, approval, reason, request, request_kind, count, by)
SELECT seq, at, kind, change_id, approval, reason, request, request_kind, count, by FROM events;
UPDATE sqlite_sequence SET seq = max(seq, (SELECT seq FROM sqlite_sequence WHERE name = 'events'))
WHERE name = 'events_v3' AND EXISTS (SELECT 1 FROM sqlite_sequence WHERE name = 'events');
INSERT INTO sqlite_sequence (name, seq) SELECT 'events_v3', seq FROM sqlite_sequence
WHERE name = 'events' AND NOT EXISTS (SELECT 1 FROM sqlite_sequence WHERE name = 'events_v3');
DROP TABLE events;
ALTER TABLE events_v3 RENAME TO events;`,
	// 29: the cleanup after a merge (#258, openspec/changes/archive/2026-12-23-pr-followup design-merge.md 7
	// 章). outbox is made again as in 13, every row and column copied (revoke_settled of 25
	// and its index too; no table refers to it), only its CHECK changed: an approval to merge
	// may have delete_branch. events is made again as in 28, with merged. merge_cleanups is
	// how each step of a cleanup went: never what it is on (no path), which is read from the
	// signed payload only.
	`CREATE TABLE outbox_v8 (
  id            TEXT PRIMARY KEY,
  change_id     TEXT NOT NULL REFERENCES changes(id),
  approval_id   TEXT NOT NULL,
  approval_kind TEXT NOT NULL DEFAULT 'publish_pr',
  seq           INTEGER NOT NULL,
  kind          TEXT NOT NULL,
  target        TEXT,
  payload       TEXT NOT NULL,
  digest        TEXT NOT NULL,
  approved_by   TEXT NOT NULL CHECK (approved_by IN ('user:tui','user:web')),
  approved_at   TEXT NOT NULL,
  viewer_id     TEXT NOT NULL, viewer_login TEXT NOT NULL,
  state         TEXT NOT NULL CHECK (state IN ('pending','sending','done','failed','held','discarded')),
  verify        INTEGER NOT NULL DEFAULT 0,
  marker        TEXT,
  attempts      INTEGER NOT NULL DEFAULT 0,
  first_sent_at TEXT,
  result        TEXT,
  signature     TEXT NOT NULL DEFAULT '',
  created_at    TEXT NOT NULL, updated_at TEXT NOT NULL,
  revoke_settled INTEGER NOT NULL DEFAULT 0 CHECK (revoke_settled IN (0,1)),
  UNIQUE (approval_id, seq),
  CHECK ((approval_kind = 'publish_pr' AND kind IN ('push_branch','create_pr','request_reviews'))
      OR (approval_kind = 'respond_pr' AND kind IN ('push_branch','reply_thread','comment_pr','resolve_thread',
                                                     'request_reviews','pending_review','review_body'))
      OR (approval_kind = 'merge_pr'   AND kind IN ('merge_pr','delete_branch'))
      OR (approval_kind = 'review_pr'  AND kind IN ('reply_thread','resolve_thread','submit_review','pending_review',
                                                     'review_thread','review_body'))
      OR (approval_kind = 'edit_pr'    AND kind = 'update_pr'))
);
INSERT INTO outbox_v8 (id, change_id, approval_id, approval_kind, seq, kind, target, payload, digest, approved_by, approved_at,
  viewer_id, viewer_login, state, verify, marker, attempts, first_sent_at, result, signature, created_at, updated_at, revoke_settled)
SELECT id, change_id, approval_id, approval_kind, seq, kind, target, payload, digest, approved_by, approved_at,
  viewer_id, viewer_login, state, verify, marker, attempts, first_sent_at, result, signature, created_at, updated_at, revoke_settled
FROM outbox;
DROP TABLE outbox;
ALTER TABLE outbox_v8 RENAME TO outbox;
CREATE INDEX outbox_change ON outbox(change_id, state);
CREATE INDEX outbox_target ON outbox(target) WHERE target IS NOT NULL;
CREATE INDEX outbox_unsettled ON outbox(approval_id) WHERE state = 'done' AND revoke_settled = 0;
CREATE TABLE events_v4 (
  seq INTEGER PRIMARY KEY AUTOINCREMENT,
  at TEXT NOT NULL CHECK (length(at) <= 40),
  kind TEXT NOT NULL CHECK (kind IN ('thread_handed','approval_queued','approval_sent',
                                     'approval_rejected','approval_failed','agent_request',
                                     'user_message','plan_accepted','merged')),
  change_id TEXT NOT NULL CHECK (length(change_id) <= 40),
  approval TEXT CHECK (approval IS NULL OR approval IN
    ('publish_pr','respond_pr','merge_pr','review_pr','edit_pr','link_pr')),
  reason TEXT CHECK (reason IS NULL OR reason IN ('failed','held')),
  request TEXT CHECK (request IS NULL OR (length(request) <= 64 AND substr(request,1,4) = 'req_')),
  request_kind TEXT CHECK (request_kind IS NULL OR request_kind IN ('reply','fix','review','ask')),
  count INTEGER NOT NULL DEFAULT 0 CHECK (count BETWEEN 0 AND 100000),
  message TEXT CHECK (message IS NULL OR (length(message) <= 64 AND substr(message,1,4) = 'msg_')),
  by TEXT NOT NULL CHECK (by IN ('user','agent'))
);
INSERT INTO events_v4 (seq, at, kind, change_id, approval, reason, request, request_kind, count, message, by)
SELECT seq, at, kind, change_id, approval, reason, request, request_kind, count, message, by FROM events;
UPDATE sqlite_sequence SET seq = max(seq, (SELECT seq FROM sqlite_sequence WHERE name = 'events'))
WHERE name = 'events_v4' AND EXISTS (SELECT 1 FROM sqlite_sequence WHERE name = 'events');
INSERT INTO sqlite_sequence (name, seq) SELECT 'events_v4', seq FROM sqlite_sequence
WHERE name = 'events' AND NOT EXISTS (SELECT 1 FROM sqlite_sequence WHERE name = 'events_v4');
DROP TABLE events;
ALTER TABLE events_v4 RENAME TO events;
CREATE TABLE merge_cleanups (
  change_id   TEXT NOT NULL REFERENCES changes(id),
  approval_id TEXT NOT NULL,
  step        TEXT NOT NULL CHECK (step IN ('gh_branch','base','fix','worktree','branch')),
  state       TEXT NOT NULL CHECK (state IN ('pending','running','done','kept','failed')),
  reason      TEXT CHECK (reason IS NULL OR reason IN ('outside','unpushed','dirty','ignored','locked','busy',
                'settings','moved','base_dirty','base_not_ff','base_moved','other_pr_base','protected',
                'fork','base_branch','gh_auto','failed')),
  owner       TEXT CHECK (owner IS NULL OR length(owner) <= 64),
  lease_until TEXT,
  updated_at  TEXT NOT NULL,
  PRIMARY KEY (change_id, step)
);`,

	// 30: the head a draft's text was written at (#278, openspec/changes/archive/2026-12-23-review-parity
	// design.md 3.5). NULL: not known (written before).
	`ALTER TABLE gh_replies ADD COLUMN head_oid TEXT;`,

	// 31: when an agent last wrote a proposal on a thread, its reply draft or its plan (#274).
	// Editing, sending and throwing a proposal away leave no other trace of it: updated_at
	// moves with each. The rows before get the last time known, which of a proposal taken is
	// when it was taken (as they were read until now).
	`ALTER TABLE threads ADD COLUMN proposed_at TEXT;
UPDATE threads SET proposed_at = (SELECT max(t) FROM (
  SELECT v.created_at AS t FROM proposal_versions v WHERE v.thread_id = threads.id AND substr(v.written_by, 1, 6) = 'agent:'
  UNION ALL
  SELECT m.created_at FROM agent_messages m WHERE m.thread_id = threads.id AND m.change_id = threads.change_id
    AND m.kind = 'edited' AND substr(m.author, 1, 6) = 'agent:'
  UNION ALL
  SELECT ifnull(r.accepted_at, r.updated_at) FROM gh_replies r WHERE r.thread_id = threads.id AND r.change_id = threads.change_id
    AND (r.accepted_at IS NOT NULL OR (r.state = 'draft' AND substr(r.written_by, 1, 6) = 'agent:'))
  UNION ALL
  SELECT CASE WHEN substr(p.written_by, 1, 6) = 'agent:' THEN p.updated_at ELSE p.accepted_at END FROM thread_plans p
    WHERE p.thread_id = threads.id AND p.change_id = threads.change_id));`,

	// 32: the threads about the title or the body (about, the text it was made on) with the
	// texts their lines are of, and the proposals of rewriting them (#253,
	// openspec/changes/archive/2026-12-23-body-threads design.md 3.2). Every row before has NULL, and means what
	// it did.
	`ALTER TABLE threads ADD COLUMN about TEXT CHECK (about IS NULL OR about IN ('title','body'));
ALTER TABLE threads ADD COLUMN about_quote TEXT
  CHECK (about_quote IS NULL OR length(CAST(about_quote AS BLOB)) <= 4096);
CREATE TABLE body_texts (
  change_id  TEXT PRIMARY KEY REFERENCES changes(id),
  title      TEXT NOT NULL,
  body       TEXT NOT NULL CHECK (length(CAST(body AS BLOB)) <= 65536),
  updated_at TEXT NOT NULL
);
ALTER TABLE thread_plans ADD COLUMN new_title TEXT;
ALTER TABLE thread_plans ADD COLUMN new_body TEXT
  CHECK (new_body IS NULL OR length(CAST(new_body AS BLOB)) <= 65000);
ALTER TABLE thread_plans ADD COLUMN base_digest TEXT CHECK (base_digest IS NULL OR length(base_digest) = 64);
ALTER TABLE proposal_versions ADD COLUMN new_title TEXT;
ALTER TABLE proposal_versions ADD COLUMN new_body TEXT
  CHECK (new_body IS NULL OR length(CAST(new_body AS BLOB)) <= 65000);`,

	// 33: a thread made to ask the agent about a line of another person's pull request
	// (openspec/changes/archive/2026-12-24-chrome-ask design.md 3.2): never sent to GitHub, and never changed
	// after it is made. Every row before is 0, and means what it did.
	`ALTER TABLE threads ADD COLUMN question INTEGER NOT NULL DEFAULT 0 CHECK (question IN (0,1));`,

	// 34: the line drafts an agent withdrew while it reviewed another person's pull request
	// again (#316, openspec/changes/archive/2026-12-24-withdraw-proposals design.md 3.1): the gh_replies row as it
	// was, with why, by whom and when, and when the user put it back. Out of gh_replies, so
	// that nothing that reads the drafts can send or count one. Only a new table: every row
	// there stays.
	`CREATE TABLE withdrawn_drafts (
  reply_id          TEXT PRIMARY KEY,
  change_id         TEXT NOT NULL REFERENCES changes(id),
  thread_id         TEXT NOT NULL REFERENCES threads(id),
  body              TEXT NOT NULL CHECK (length(CAST(body AS BLOB)) <= 65000),
  written_by        TEXT NOT NULL CHECK (written_by LIKE 'agent:%'),
  version           INTEGER NOT NULL,
  head_oid          TEXT NOT NULL,
  request_id        TEXT,
  created_at        TEXT NOT NULL,
  updated_at        TEXT NOT NULL,
  reason            TEXT NOT NULL CHECK (length(CAST(reason AS BLOB)) BETWEEN 1 AND 1024),
  withdrawn_by      TEXT NOT NULL CHECK (withdrawn_by LIKE 'agent:%'),
  withdrawn_request TEXT NOT NULL,
  withdrawn_head    TEXT NOT NULL,
  withdrawn_at      TEXT NOT NULL,
  restored_at       TEXT
);
CREATE INDEX withdrawn_drafts_change ON withdrawn_drafts(change_id, withdrawn_at);`,

	// 35: an agent's suggestions to withdraw drafts the user accepted, and what the user
	// decided (#318, openspec/changes/archive/2026-12-24-withdraw-accepted design.md 3.1). The draft stays in
	// gh_replies; the row outlives it. Only a new table: every row there stays.
	`CREATE TABLE withdraw_suggestions (
  reply_id     TEXT PRIMARY KEY,
  change_id    TEXT NOT NULL REFERENCES changes(id),
  thread_id    TEXT NOT NULL REFERENCES threads(id),
  version      INTEGER NOT NULL,
  reason       TEXT NOT NULL CHECK (length(CAST(reason AS BLOB)) BETWEEN 1 AND 1024),
  suggested_by TEXT NOT NULL CHECK (suggested_by LIKE 'agent:%'),
  request_id   TEXT NOT NULL,
  head_oid     TEXT NOT NULL,
  suggested_at TEXT NOT NULL,
  decision     TEXT CHECK (decision IN ('kept', 'taken')),
  decided_at   TEXT
);
CREATE INDEX withdraw_suggestions_change ON withdraw_suggestions(change_id);`,

	// 36: the browser's approval of taking the base GitHub changed as the change's (#367,
	// openspec/changes/archive/2026-12-25-stacked-prs design-base.md 4 章). web_approvals is made again with
	// align_base in its kind's CHECK: every row and column copied as it is (the passkey's
	// results, the kinds and the fingerprints do not change). No table refers to it, and it
	// has no index: no fkOff.
	`CREATE TABLE web_approvals_v2 (
  approval_id        TEXT PRIMARY KEY,
  credential_id      TEXT NOT NULL,
  challenge_input    TEXT NOT NULL,
  client_data_json   TEXT NOT NULL,
  authenticator_data TEXT NOT NULL,
  signature          TEXT NOT NULL,
  created_at         TEXT NOT NULL,
  kind               TEXT NOT NULL DEFAULT 'outbox' CHECK (kind IN ('outbox','link_pr','align_base')),
  fingerprint        TEXT CHECK (fingerprint IS NULL OR length(fingerprint) = 64)
);
INSERT INTO web_approvals_v2 (approval_id, credential_id, challenge_input, client_data_json, authenticator_data, signature,
  created_at, kind, fingerprint)
SELECT approval_id, credential_id, challenge_input, client_data_json, authenticator_data, signature, created_at, kind, fingerprint
FROM web_approvals;
DROP TABLE web_approvals;
ALTER TABLE web_approvals_v2 RENAME TO web_approvals;`,

	// 37: what a change stacked on another keeps (openspec/changes/archive/2026-12-25-stacked-prs design.md
	// 3.1): the lower layer's head last seen in its history ('' for none), whether the
	// lower layer's history had that head no more when a refresh last looked (rewritten:
	// what tells a rebase from commits added without asking git on reading), and GitHub's
	// stack its pull request was in when last synced (0 for none). Only columns with a
	// default: every row there stays as it is.
	`ALTER TABLE changes ADD COLUMN under_oid TEXT NOT NULL DEFAULT '';
ALTER TABLE changes ADD COLUMN under_rewritten INTEGER NOT NULL DEFAULT 0;
ALTER TABLE changes ADD COLUMN stack_number INTEGER NOT NULL DEFAULT 0;
ALTER TABLE changes ADD COLUMN stack_position INTEGER NOT NULL DEFAULT 0;
ALTER TABLE changes ADD COLUMN stack_size INTEGER NOT NULL DEFAULT 0;`,

	// 38: the artifacts of a change's pull request as the sync copies them, and how the last
	// reading of them ended (#387, openspec/changes/archive/2026-12-25-pr-artifacts design.md 3.1). body is cut
	// at 65,536 bytes; body_sha is of the whole body as GitHub gave it. handed_mark is what
	// the user handed to the agent (the name, type and body_sha then). viewer_id is the
	// account the reading was made with, which says whose an artifact is. Only new tables.
	`CREATE TABLE pr_artifacts (
  change_id    TEXT NOT NULL REFERENCES changes(id) ON DELETE CASCADE,
  gh_id        INTEGER NOT NULL CHECK (gh_id > 0),
  number       INTEGER NOT NULL CHECK (number > 0),
  name         TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 231),
  type         TEXT NOT NULL CHECK (type IN ('generic', 'embedded_html', 'other')),
  body         TEXT NOT NULL CHECK (length(CAST(body AS BLOB)) <= 65536),
  body_bytes   INTEGER NOT NULL CHECK (body_bytes >= 0),
  body_sha     TEXT NOT NULL CHECK (length(body_sha) = 64),
  body_exact   INTEGER NOT NULL CHECK (body_exact IN (0,1)),
  creator      TEXT NOT NULL,
  creator_id   INTEGER NOT NULL CHECK (creator_id > 0),
  updater      TEXT,
  updater_id   INTEGER,
  commit_oid   TEXT,
  created_at   TEXT,
  updated_at   TEXT,
  handed_mark  TEXT CHECK (handed_mark IS NULL OR length(handed_mark) = 64),
  handed_at    TEXT,
  missing      INTEGER NOT NULL DEFAULT 0 CHECK (missing IN (0,1)),
  PRIMARY KEY (change_id, gh_id)
);
CREATE TABLE pr_artifact_reads (
  change_id TEXT PRIMARY KEY REFERENCES changes(id) ON DELETE CASCADE,
  read_at   TEXT NOT NULL,
  ok_at     TEXT,
  outcome   TEXT NOT NULL CHECK (outcome IN ('ok','refused','changed','failed')),
  http      INTEGER,
  reason    TEXT CHECK (reason IS NULL OR length(CAST(reason AS BLOB)) <= 1024),
  skipped   INTEGER NOT NULL DEFAULT 0,
  more      INTEGER NOT NULL DEFAULT 0 CHECK (more IN (0,1)),
  viewer_id INTEGER NOT NULL DEFAULT 0
);`,

	// 39: the artifacts a change proposes to put on its own pull request (#387,
	// openspec/changes/archive/2026-12-25-pr-artifacts design-write.md 3.1): one for a name, kept until the
	// user approves and sends it or it is withdrawn. proposed_by is the last to write it
	// (shown, never trusted). seen_number and seen_sha are the viewer's artifact of the
	// same name among the copies when it was written (NULL: none). Only a new table.
	`CREATE TABLE artifact_drafts (
  change_id   TEXT NOT NULL REFERENCES changes(id) ON DELETE CASCADE,
  name        TEXT NOT NULL CHECK (length(CAST(name AS BLOB)) BETWEEN 1 AND 200),
  body        TEXT NOT NULL CHECK (length(CAST(body AS BLOB)) BETWEEN 1 AND 65536),
  proposed_by TEXT NOT NULL,
  seen_number INTEGER CHECK (seen_number IS NULL OR seen_number > 0),
  seen_sha    TEXT CHECK (seen_sha IS NULL OR length(seen_sha) = 64),
  created_at  TEXT NOT NULL,
  updated_at  TEXT NOT NULL,
  PRIMARY KEY (change_id, name),
  CHECK ((seen_number IS NULL) = (seen_sha IS NULL))
);`,

	// 40: the approval to put an artifact on a pull request (#387, openspec/changes/archive/2026-12-25-pr-artifacts
	// design-write.md 5・8 章). outbox is made again as in 29, every row and column copied
	// as it is (the payloads, the fingerprints, the signatures and the marks of the
	// revocations do not change; no table refers to it), only its CHECK changed: an
	// approval artifact_pr has put_artifact, no other has it, and only the TUI's user
	// approved one (design-write.md 5 章: not the browser). events is made again as
	// in 29, with artifact_pr an approval's kind: every row keeps its seq, the next seq
	// goes on from the last one given, and event_meta is not touched. approval_group_items
	// is not changed: an artifact waits in no group.
	`CREATE TABLE outbox_v9 (
  id            TEXT PRIMARY KEY,
  change_id     TEXT NOT NULL REFERENCES changes(id),
  approval_id   TEXT NOT NULL,
  approval_kind TEXT NOT NULL DEFAULT 'publish_pr',
  seq           INTEGER NOT NULL,
  kind          TEXT NOT NULL,
  target        TEXT,
  payload       TEXT NOT NULL,
  digest        TEXT NOT NULL,
  approved_by   TEXT NOT NULL CHECK (approved_by IN ('user:tui','user:web')),
  approved_at   TEXT NOT NULL,
  viewer_id     TEXT NOT NULL, viewer_login TEXT NOT NULL,
  state         TEXT NOT NULL CHECK (state IN ('pending','sending','done','failed','held','discarded')),
  verify        INTEGER NOT NULL DEFAULT 0,
  marker        TEXT,
  attempts      INTEGER NOT NULL DEFAULT 0,
  first_sent_at TEXT,
  result        TEXT,
  signature     TEXT NOT NULL DEFAULT '',
  created_at    TEXT NOT NULL, updated_at TEXT NOT NULL,
  revoke_settled INTEGER NOT NULL DEFAULT 0 CHECK (revoke_settled IN (0,1)),
  UNIQUE (approval_id, seq),
  CHECK ((approval_kind = 'publish_pr' AND kind IN ('push_branch','create_pr','request_reviews'))
      OR (approval_kind = 'respond_pr' AND kind IN ('push_branch','reply_thread','comment_pr','resolve_thread',
                                                     'request_reviews','pending_review','review_body'))
      OR (approval_kind = 'merge_pr'   AND kind IN ('merge_pr','delete_branch'))
      OR (approval_kind = 'review_pr'  AND kind IN ('reply_thread','resolve_thread','submit_review','pending_review',
                                                     'review_thread','review_body'))
      OR (approval_kind = 'edit_pr'    AND kind = 'update_pr')
      OR (approval_kind = 'artifact_pr' AND kind = 'put_artifact' AND approved_by = 'user:tui'))
);
INSERT INTO outbox_v9 (id, change_id, approval_id, approval_kind, seq, kind, target, payload, digest, approved_by, approved_at,
  viewer_id, viewer_login, state, verify, marker, attempts, first_sent_at, result, signature, created_at, updated_at, revoke_settled)
SELECT id, change_id, approval_id, approval_kind, seq, kind, target, payload, digest, approved_by, approved_at,
  viewer_id, viewer_login, state, verify, marker, attempts, first_sent_at, result, signature, created_at, updated_at, revoke_settled
FROM outbox;
DROP TABLE outbox;
ALTER TABLE outbox_v9 RENAME TO outbox;
CREATE INDEX outbox_change ON outbox(change_id, state);
CREATE INDEX outbox_target ON outbox(target) WHERE target IS NOT NULL;
CREATE INDEX outbox_unsettled ON outbox(approval_id) WHERE state = 'done' AND revoke_settled = 0;
CREATE TABLE events_v5 (
  seq INTEGER PRIMARY KEY AUTOINCREMENT,
  at TEXT NOT NULL CHECK (length(at) <= 40),
  kind TEXT NOT NULL CHECK (kind IN ('thread_handed','approval_queued','approval_sent',
                                     'approval_rejected','approval_failed','agent_request',
                                     'user_message','plan_accepted','merged')),
  change_id TEXT NOT NULL CHECK (length(change_id) <= 40),
  approval TEXT CHECK (approval IS NULL OR approval IN
    ('publish_pr','respond_pr','merge_pr','review_pr','edit_pr','link_pr','artifact_pr')),
  reason TEXT CHECK (reason IS NULL OR reason IN ('failed','held')),
  request TEXT CHECK (request IS NULL OR (length(request) <= 64 AND substr(request,1,4) = 'req_')),
  request_kind TEXT CHECK (request_kind IS NULL OR request_kind IN ('reply','fix','review','ask')),
  count INTEGER NOT NULL DEFAULT 0 CHECK (count BETWEEN 0 AND 100000),
  message TEXT CHECK (message IS NULL OR (length(message) <= 64 AND substr(message,1,4) = 'msg_')),
  by TEXT NOT NULL CHECK (by IN ('user','agent'))
);
INSERT INTO events_v5 (seq, at, kind, change_id, approval, reason, request, request_kind, count, message, by)
SELECT seq, at, kind, change_id, approval, reason, request, request_kind, count, message, by FROM events;
UPDATE sqlite_sequence SET seq = max(seq, (SELECT seq FROM sqlite_sequence WHERE name = 'events'))
WHERE name = 'events_v5' AND EXISTS (SELECT 1 FROM sqlite_sequence WHERE name = 'events');
INSERT INTO sqlite_sequence (name, seq) SELECT 'events_v5', seq FROM sqlite_sequence
WHERE name = 'events' AND NOT EXISTS (SELECT 1 FROM sqlite_sequence WHERE name = 'events_v5');
DROP TABLE events;
ALTER TABLE events_v5 RENAME TO events;`,

	// 41: the merge of a stack (#368, openspec/changes/archive/2026-12-25-stacked-prs design-github.md 3.2).
	// outbox is made again as in 40, every row and column copied as it is (the payloads, the
	// fingerprints, the signatures and the marks of the revocations do not change), with
	// one state more, waiting (GitHub took what was asked and is at it), and GitHub's id of
	// what was asked (request_ref, NULL in every row there). outbox_layers are the changes an
	// operation of several is of, from the bottom, none for the others: written once with
	// the operation and compared with its signed payload whenever it is read
	// (outbox.LayersMatch). It names no foreign key to outbox, which a migration makes again.
	`CREATE TABLE outbox_v10 (
  id            TEXT PRIMARY KEY,
  change_id     TEXT NOT NULL REFERENCES changes(id),
  approval_id   TEXT NOT NULL,
  approval_kind TEXT NOT NULL DEFAULT 'publish_pr',
  seq           INTEGER NOT NULL,
  kind          TEXT NOT NULL,
  target        TEXT,
  payload       TEXT NOT NULL,
  digest        TEXT NOT NULL,
  approved_by   TEXT NOT NULL CHECK (approved_by IN ('user:tui','user:web')),
  approved_at   TEXT NOT NULL,
  viewer_id     TEXT NOT NULL, viewer_login TEXT NOT NULL,
  state         TEXT NOT NULL CHECK (state IN ('pending','sending','waiting','done','failed','held','discarded')),
  verify        INTEGER NOT NULL DEFAULT 0,
  marker        TEXT,
  attempts      INTEGER NOT NULL DEFAULT 0,
  first_sent_at TEXT,
  result        TEXT,
  signature     TEXT NOT NULL DEFAULT '',
  created_at    TEXT NOT NULL, updated_at TEXT NOT NULL,
  revoke_settled INTEGER NOT NULL DEFAULT 0 CHECK (revoke_settled IN (0,1)),
  request_ref   TEXT CHECK (request_ref IS NULL OR length(CAST(request_ref AS BLOB)) BETWEEN 1 AND 64),
  UNIQUE (approval_id, seq),
  CHECK ((approval_kind = 'publish_pr' AND kind IN ('push_branch','create_pr','request_reviews'))
      OR (approval_kind = 'respond_pr' AND kind IN ('push_branch','reply_thread','comment_pr','resolve_thread',
                                                     'request_reviews','pending_review','review_body'))
      OR (approval_kind = 'merge_pr'   AND kind IN ('merge_pr','delete_branch'))
      OR (approval_kind = 'review_pr'  AND kind IN ('reply_thread','resolve_thread','submit_review','pending_review',
                                                     'review_thread','review_body'))
      OR (approval_kind = 'edit_pr'    AND kind = 'update_pr')
      OR (approval_kind = 'artifact_pr' AND kind = 'put_artifact' AND approved_by = 'user:tui'))
);
INSERT INTO outbox_v10 (id, change_id, approval_id, approval_kind, seq, kind, target, payload, digest, approved_by, approved_at,
  viewer_id, viewer_login, state, verify, marker, attempts, first_sent_at, result, signature, created_at, updated_at, revoke_settled)
SELECT id, change_id, approval_id, approval_kind, seq, kind, target, payload, digest, approved_by, approved_at,
  viewer_id, viewer_login, state, verify, marker, attempts, first_sent_at, result, signature, created_at, updated_at, revoke_settled
FROM outbox;
DROP TABLE outbox;
ALTER TABLE outbox_v10 RENAME TO outbox;
CREATE INDEX outbox_change ON outbox(change_id, state);
CREATE INDEX outbox_target ON outbox(target) WHERE target IS NOT NULL;
CREATE INDEX outbox_unsettled ON outbox(approval_id) WHERE state = 'done' AND revoke_settled = 0;
CREATE TABLE outbox_layers (
  op_id     TEXT NOT NULL,
  change_id TEXT NOT NULL REFERENCES changes(id),
  position  INTEGER NOT NULL CHECK (position BETWEEN 1 AND 100),
  PRIMARY KEY (op_id, position),
  UNIQUE (op_id, change_id)
);
CREATE INDEX outbox_layers_change ON outbox_layers(change_id);`,

	// 42: several pull requests made at once (#368, openspec/changes/archive/2026-12-25-stacked-prs
	// design-github.md 4.2). outbox is made again as in 41, every row and column copied as it
	// is, with the approval's and the operation's kind publish_stack. Its changes are in
	// outbox_layers, which stays as it is (it names no foreign key to outbox).
	`CREATE TABLE outbox_v11 (
  id            TEXT PRIMARY KEY,
  change_id     TEXT NOT NULL REFERENCES changes(id),
  approval_id   TEXT NOT NULL,
  approval_kind TEXT NOT NULL DEFAULT 'publish_pr',
  seq           INTEGER NOT NULL,
  kind          TEXT NOT NULL,
  target        TEXT,
  payload       TEXT NOT NULL,
  digest        TEXT NOT NULL,
  approved_by   TEXT NOT NULL CHECK (approved_by IN ('user:tui','user:web')),
  approved_at   TEXT NOT NULL,
  viewer_id     TEXT NOT NULL, viewer_login TEXT NOT NULL,
  state         TEXT NOT NULL CHECK (state IN ('pending','sending','waiting','done','failed','held','discarded')),
  verify        INTEGER NOT NULL DEFAULT 0,
  marker        TEXT,
  attempts      INTEGER NOT NULL DEFAULT 0,
  first_sent_at TEXT,
  result        TEXT,
  signature     TEXT NOT NULL DEFAULT '',
  created_at    TEXT NOT NULL, updated_at TEXT NOT NULL,
  revoke_settled INTEGER NOT NULL DEFAULT 0 CHECK (revoke_settled IN (0,1)),
  request_ref   TEXT CHECK (request_ref IS NULL OR length(CAST(request_ref AS BLOB)) BETWEEN 1 AND 64),
  UNIQUE (approval_id, seq),
  CHECK ((approval_kind = 'publish_pr' AND kind IN ('push_branch','create_pr','request_reviews'))
      OR (approval_kind = 'respond_pr' AND kind IN ('push_branch','reply_thread','comment_pr','resolve_thread',
                                                     'request_reviews','pending_review','review_body'))
      OR (approval_kind = 'merge_pr'   AND kind IN ('merge_pr','delete_branch'))
      OR (approval_kind = 'review_pr'  AND kind IN ('reply_thread','resolve_thread','submit_review','pending_review',
                                                     'review_thread','review_body'))
      OR (approval_kind = 'edit_pr'    AND kind = 'update_pr')
      OR (approval_kind = 'artifact_pr' AND kind = 'put_artifact' AND approved_by = 'user:tui')
      OR (approval_kind = 'publish_stack' AND kind = 'publish_stack'))
);
INSERT INTO outbox_v11 (id, change_id, approval_id, approval_kind, seq, kind, target, payload, digest, approved_by, approved_at,
  viewer_id, viewer_login, state, verify, marker, attempts, first_sent_at, result, signature, created_at, updated_at, revoke_settled, request_ref)
SELECT id, change_id, approval_id, approval_kind, seq, kind, target, payload, digest, approved_by, approved_at,
  viewer_id, viewer_login, state, verify, marker, attempts, first_sent_at, result, signature, created_at, updated_at, revoke_settled, request_ref
FROM outbox;
DROP TABLE outbox;
ALTER TABLE outbox_v11 RENAME TO outbox;
CREATE INDEX outbox_change ON outbox(change_id, state);
CREATE INDEX outbox_target ON outbox(target) WHERE target IS NOT NULL;
CREATE INDEX outbox_unsettled ON outbox(approval_id) WHERE state = 'done' AND revoke_settled = 0;`,

	// 43: what the user saw of what is to be sent (#419, openspec/changes/archive/2026-12-26-send-all
	// design-approve.md 1.1): one row an item of a change (review.SendItemName), the digest of
	// the content seen and its signature, without which a row says nothing. No row is made for
	// what was accepted or written before: it is seen again once.
	`CREATE TABLE send_seen (
  change_id TEXT NOT NULL REFERENCES changes(id) ON DELETE CASCADE,
  item      TEXT NOT NULL,
  digest    TEXT NOT NULL,
  seen_at   TEXT NOT NULL,
  mac       TEXT NOT NULL,
  PRIMARY KEY (change_id, item)
);`,

	// 44: what yugao moved here by itself to be as on GitHub (#419, openspec/changes/archive/2026-12-26-send-all
	// design-follow.md 5 章): the base's name, or the head, before and after. Only to show; the
	// newest review.MaxAutoFollows of a change are kept.
	`CREATE TABLE auto_follows (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  change_id  TEXT NOT NULL REFERENCES changes(id) ON DELETE CASCADE,
  kind       TEXT NOT NULL CHECK (kind IN ('base','head')),
  from_value TEXT NOT NULL,
  to_value   TEXT NOT NULL,
  commits    INTEGER NOT NULL DEFAULT 0,
  at         TEXT NOT NULL
);
CREATE INDEX auto_follows_change ON auto_follows(change_id, id);`,

	// 45: the changes linked to the user's own pull request without asking (#419,
	// openspec/changes/archive/2026-12-26-send-all design-link.md 4 章): what the screens say of it, and the
	// pull requests the user took off (undone_at), which are not linked so again whichever
	// the change. It guards nothing. Only a new table.
	`CREATE TABLE auto_links (
  change_id   TEXT NOT NULL REFERENCES changes(id) ON DELETE CASCADE,
  pr_node_id  TEXT NOT NULL,
  pr_number   INTEGER NOT NULL,
  head_oid    TEXT NOT NULL,
  proposed_by TEXT NOT NULL DEFAULT '',
  linked_at   TEXT NOT NULL,
  undone_at   TEXT,
  PRIMARY KEY (change_id, pr_node_id)
);
CREATE INDEX auto_links_pr ON auto_links(pr_node_id) WHERE undone_at IS NOT NULL;`,

	// 46: the files of a change's diff the user marked seen (#432, openspec/changes/archive/2026-12-26-diff-reading
	// design-seen.md 4 章): the SHA-256 of the path and the digest of the file's diff then
	// (anchor.FileDigest). A bookmark for reading: it guards nothing, and is not what was seen
	// of what is to be sent (send_seen). Only a new table.
	`CREATE TABLE file_seen (
  change_id TEXT NOT NULL REFERENCES changes(id),
  path_key  BLOB NOT NULL CHECK (typeof(path_key) = 'blob' AND length(path_key) = 32),
  digest    BLOB NOT NULL CHECK (typeof(digest) = 'blob' AND length(digest) = 32),
  PRIMARY KEY (change_id, path_key)
) WITHOUT ROWID;`,

	// 47: an agent's proposal of what becomes of GitHub's stack when a change's pull request
	// is made (#413, openspec/changes/archive/2026-12-26-stack-add-one design-agent.md 5 章): one a change, with
	// the base and the change below it when it was put. It decides only what is in at first on
	// the list of what to send, and is read as none when not of its form. Only a new table.
	`CREATE TABLE stack_proposals (
  change_id    TEXT PRIMARY KEY REFERENCES changes(id) ON DELETE CASCADE,
  choice       TEXT NOT NULL CHECK (choice IN ('add','new','none')),
  base_branch  TEXT NOT NULL,
  under_change TEXT NOT NULL DEFAULT '',
  proposed_by  TEXT NOT NULL CHECK (substr(proposed_by, 1, 6) = 'agent:'),
  proposed_at  TEXT NOT NULL
);`,
}

// fkOff starts a migration that makes a table others refer to again: it runs with the
// foreign keys off on its connection, and commits only when PRAGMA foreign_key_check finds
// nothing (store.go, migrateWith).
const fkOff = "-- yugao: foreign keys off\n"
