// yugao web: the page draws only with textContent (no HTML from text), and approves only
// what the server's begin returned (openspec/changes/archive/2026-12-07-web-approval design-web.md).
// Outside a repository, every registered repository is a section, opened when pressed
// (openspec/changes/archive/2026-12-15-web-anywhere design.md 6 章); /c/<scope>/<change> opens its section and
// its screen. Its words are the pairs of T, in the server's language.
"use strict";

(function () {
  const csrf = document.querySelector('meta[name="yugao-csrf"]').getAttribute("content");
  // This load of the page: the server approves for it only the screens it gave it whole.
  const pageID = document.querySelector('meta[name="yugao-page"]').getAttribute("content");
  // The page's words, a pair for each (openspec/changes/archive/2026-12-20-i18n/design.md 4.5): the server's
  // language (the first JSON's lang) picks one. A word is drawn by textContent only; {0},
  // {1}... take the values (data, never read as words). The Go test reads these tables:
  // one entry a line, the same keys in both, no Japanese in en.
  const T = {
    ja: {
      title: "yugao · 承認",
      refresh: "作り直す",
      lane_label: "レーン",
      lane_all: "全部を見る",
      h_repos: "リポジトリ",
      h_groups: "エージェントの組",
      h_ok: "承認できるもの",
      h_tui: "TUI で承認してください",
      h_other: "承認しないもの",
      approve_btn: "選んだ画面を Touch ID で承認",
      detail_close: "閉じる",
      detail_pick: "この画面を選ぶ",
      h_results: "結果",
      confirm_merge: "merge を含みます",
      confirm_send: "承認すると、すぐに GitHub に送ります。",
      confirm_touch: "自分で押していない Touch ID の確かめには触れないでください。",
      confirm_cancel: "やめる",
      confirm_ok: "Touch ID で承認する",
      kind_publish_pr: "PR を出す",
      kind_respond_pr: "返信を送る",
      kind_merge_pr: "merge",
      kind_review_pr: "レビューを送る",
      kind_edit_pr: "題と本文の書き換え",
      kind_link_pr: "PR をつなぐ",
      kind_align_base: "base を合わせる",
      kind_artifact_pr: "artifact を付ける",
      st_waiting: "承認待ち",
      st_excluded: "外した",
      st_changed: "中身が変わった",
      st_blocked: "開けない",
      st_sending: "送っている",
      st_sent: "送った",
      st_held: "保留",
      st_failed: "失敗",
      st_gone: "もう無い",
      ev_COMMENT: "コメント (Comment)",
      ev_REQUEST_CHANGES: "変更を求める (Request changes)",
      ev_APPROVE: "承認 (Approve)",
      mode_submit: "すぐ送る",
      mode_pending: "下書きに積む",
      prop_edit_pr: "書き換えの案",
      prop_link_pr: "取り込みの案",
      prop_review_pr: "レビューの種類と送り方の案",
      failed: "失敗しました ({0})",
      join: "・",
      sum_link: "PR #{0} ({1} → {2}) とつなぐ",
      sum_align: "base {0} → {1} に合わせる",
      sum_push: "push {0} コミット → {1}",
      repos_count: "登録した {0} のリポジトリ",
      waiting_n: "承認待ち {0}",
      cannot_open: "開けません",
      press_again: "{0}  (押すともう一度開きます)",
      lane_zero: "({0} は、この絞りでは 0 件です)",
      waiting_press: "承認待ち {0}  (押すと開きます)",
      none_waiting: "承認待ちのないリポジトリ {0}",
      unscoped: "GitHub の名前のない登録 {0}",
      band_none: "レーンのない件で絞っています",
      band_lane: "レーン {0} で絞っています",
      band_counts: "{0} ({1} 件) ・ ほかに {2} 件",
      opt_all: "(全部) {0} 件",
      opt_lane: "{0}  {1} 件",
      opt_none: "(レーンなし) {0} 件",
      opening: "{0} を開いています…",
      read_at: "読んだ時刻 {0}",
      pick_after_open: "中身を開いてから選べます",
      ok_n: "承認できるもの {0} 件",
      tui_n: "TUI で承認してください {0} 件",
      other_n: "承認しないもの (あなたの番ではない) {0} 件",
      more_n: " ほか {0} 件",
      rationale_head: "承認してほしい理由 ({0} が書いた文。確かめていません)",
      groups_n: "エージェントの組 {0}",
      group_head: "◆ 組 {0}  {1}{2}  {3}  {4} 件",
      first_line: "1 行目だけにする",
      whole_text: "全文を見る",
      exclude: "外す",
      restore: "戻す",
      open: "開く",
      approve_group: "この組を承認 ({0} 件)",
      group_unopened: "まだ開いていない件: {0}。全部を開いて中身を確かめると、承認できます",
      discard_group: "組を捨てる",
      with_out: "{0} の {1} も外れます。外しますか",
      with_back: "{0} の {1} も戻ります。戻しますか",
      excluding: "外しています…",
      restoring: "戻しています…",
      gone_item: "{0} の{1}",
      discard_head: "組 {0} を捨てます。\n",
      discard_gone: "\n捨てる案 (下書きは残します):\n{0}\n",
      discard_back: "\n単独の承認待ちに戻る件:\n{0}\n",
      discard_ask: "\n捨てますか",
      discarding: "捨てています…",
      band_group: "◆ エージェントの組 {0} の件 [{1}]{2}  {3}",
      approve_from_group: "組から承認する (一覧へ)",
      approve_n: "選んだ {0} 件{1}を Touch ID で承認",
      approve_repos: " ({0} つのリポジトリ)",
      from_github: " [GitHub から来た文]",
      edit_how: "直すとき",
      edit_how_v: "案を直す・捨てるのは TUI の E で行います",
      title_before: "題 (前)",
      title_after: "題 (後)",
      title_same: "題 (変えない)",
      body: "本文",
      unchanged: "変えない",
      body_diff: "本文の差分 (前 → 後)",
      body_after: "書き換えた後の本文 (全文、文字のまま、{0} バイト)",
      markers: "引き継ぐ yugao の印",
      markers_n: "{0} つ",
      note: "注意",
      stale_note: "案を作った後に GitHub で変わりました",
      pr_title: "PR の題",
      branch: "ブランチ",
      head_now: "{0} (GitHub の今)",
      pushed_after: "案の後に push されています (案 {0})",
      author: "作った人",
      you: " (あなた)",
      proposal: "案",
      node_id: "PR の node id",
      sends: "送るもの",
      link_sends: "GitHub には何も送りません。この変更と PR をつなぎ (署名)、承認の後にすぐ取り込みます",
      link_how: "案を捨てるのは TUI の B の画面の d で行います",
      align_base: "base",
      align_base_moved: "{0} → {1} (GitHub で変えられた)",
      align_head_same: "{0} (GitHub と同じ)",
      align_head_moved: "手元 {0} / GitHub {1} (違います)",
      align_head_ahead: "手元 {0} / GitHub {1} (手元に、まだ push していないコミットがあります)",
      align_head_behind: "手元 {0} / GitHub {1} (GitHub の方が進んでいます)",
      align_head_apart: "手元 {0} / GitHub {1} (分かれています)",
      align_commands: "手元のブランチを載せ直すコマンドは、TUI の b の画面にあります",
      align_diff: "差分",
      align_diff_size: "+{0} −{1} → +{2} −{3}",
      align_diff_unknown: "新しい base のコミットが手元に無いので、まだ分かりません (承認のときに取ってきます)",
      align_mixed: "合わせると、前の base の下にあったコミットが差分に入ります。ブランチを新しい base に載せ直すと消えます",
      align_threads: "スレッド",
      align_threads_n: "{0} 件の位置を読み直します。古くなるもの {1} 件",
      align_outdated: "古くなる",
      align_more: "ほか {0} 件",
      align_dropped: "捨てる承認",
      align_dropped_n: "送っていない承認 {0} 件 ({1}) を捨てます。合わせたあとで承認し直します",
      align_sends: "GitHub には何も送りません。この変更の base と差分の起点を変え、PR とのつながりに署名し直します",
      picking: "選びを当てています…",
      picks_head: "選び (この画面の中だけ。保存しません)",
      agent_mark: "  [agent の案]",
      send_mode: "送り方",
      event_kind: "種類",
      approve_warn: "承認 (Approve) として送ります。送ったら取り消せません",
      merge_method: "merge の方法",
      layers: "入れる段",
      layers_n: "下から {0} 枚 ({1})",
      layer_in: "{0} 番目に入れる",
      layer_stays: "残す",
      layer_head: "head {0} ({1})",
      layer_approved: "✓ 承認 ({0})",
      layer_not_approved: "承認なし",
      layer_ci: "CI {0}",
      layer_threads: "ローカルのやりとり {0} 件 (未解決 {1} 件)",
      layers_all: "PR ごとに merge します。選んだ段が全部入るか、1 枚も入らないかです",
      layers_left: "残る段は開いたままです。GitHub が {0} の上に積み直し、base を変えます。手元のブランチは古くなるので、TUI の b で合わせます",
      clean_same_step: "{0} ({1} 枚)",
      clean_of: "#{0}  {1}",
      clean_when_all: "片付けは、選んだ段が全部 merge できてから行います。片付けに失敗しても merge は戻しません",
      clean_upper: "残る段の base になっているブランチは、GitHub では base が変わってから、手元では b のあとに消します (merge から 10 分を過ぎたら、TUI の一覧の ⚠ の行の X で)",
      rv_layers: "入れる段 (下から順に、全部入るか 1 枚も入らないか):",
      rv_layers_left: "開いたまま残る段: {0}",
      pub_order: "出す順 (下から {0} 枚)",
      pub_goes: "今から出す",
      pub_there: "PR #{0} (もうある)",
      pub_how: "つなぎ方",
      pub_stack: "GitHub の stack にする ({0} 枚)",
      pub_stack_with: "GitHub の stack にする ({0} と合わせて {1} 枚)",
      pub_stack_on: "GitHub の stack に足す (#{0} の上。全部で {1} 枚)",
      pub_off: "外すと、base でつなぐだけになります",
      pub_stops: "下から順に push と PR の作成をします。途中で失敗したら、そこで止めます。先に出した PR は残り、続きから出し直せます",
      pub_layer: "{0} 番目: {1}",
      rv_pub: "出す PR (下から順に):",
      rv_pub_layer: "{0} → {1}  {2}  commit {3} 個",
      rv_pub_no_stack: "GitHub の stack にはしません (base でつなぐだけ)",
      rv_pub_one: "出す PR:",
      pub_stack_also: "GitHub の stack に足す (#{0} の上。{1} も足す。全部で {2} 枚)",
      pub_stack_new: "新しい GitHub の stack を作る ({0} と合わせて {1} 枚)",
      pub_stack_cannot: "GitHub の stack には入れられません",
      pub_one_in: "PR ができたあと、GitHub の stack に入れます。外すと、base でつなぐだけになります",
      pub_one_out: "いまは入れません。PR は出して、base でつなぐだけです",
      pub_one_keeps: "stack に入れられなかったときも、PR は残ります",
      pub_one_plain: "PR は出せます。base でつなぐだけになります",
      pub_this: "この PR",
      stack_add: "stack に足す",
      stack_new: "新しい stack を作る",
      stack_none: "stack にしない",
      ask_says: "agent の案: {0}",
      ask_kept: "前の承認の選びのままにしました (agent の案: {0})",
      ask_not: "agent の案は使いません: {0}",
      cleanup: "merge したあとの片付け",
      step_worktree: "worktree を消す",
      step_branch: "ローカルのブランチを消す",
      step_gh_branch: "GitHub のブランチを消す",
      clean_base: "{0} を早送りする",
      step_fix: "@f の worktree を消す",
      clean_none: "ありません",
      clean_nothing: "片付けるものはありません",
      clean_unread: "片付けるものを読めなかったので、何も消しません: {0}",
      clean_tree_ok: "きれい ・ 未 push のコミットなし ・ 作業中の頼みごとなし",
      clean_fix_ok: "きれい ・ 作業中の頼みごとなし",
      clean_branch_if: "{0} (merge した head のときだけ)",
      clean_gh_if: "{0} (リポジトリの設定: 自動では消さない)",
      clean_base_at: "{0} ({1} を開いている所、きれい)",
      clean_base_no: "(開いている作業ツリーなし。ブランチだけ進めます)",
      clean_from: "取り先 {0} ・ merge のコミットまで ・ フックは動かしません",
      clean_run: "{0} = {1} ({2})",
      clean_hidden: "(値は隠しています)",
      clean_unused: " [使いません]",
      clean_command: " [コマンドを動かす]",
      clean_ignored: "⚠ 無視されたファイル {0} 個も消えます ({1})",
      clean_note_open: "エディターやほかの端末がこの worktree を開いているかは確かめられません",
      clean_note_shell: "消したあとも、その中にいたシェルは消えたフォルダに残ります",
      clean_note_when: "片付けは merge が GitHub で確かめられてから行います。片付けに失敗しても merge は戻しません",
      rv_clean: "merge したあとの片付け:",
      rv_no_clean: "片付けなし",
      draft_out: "draft で出す",
      task: "タスク",
      task_link: "Asana のリンクを本文の末尾に付ける",
      cannot_send: "送れません",
      resolve_too: "解決も",
      reviewers: "レビュアー",
      add_by_name: "名前で足すのは TUI の a で行います",
      body_in_tui: "本文を直すのは TUI で行います。選びを変えても GitHub は読み直しません (承認の直前に読み直します)",
      lane_in_title: "  レーン {0}",
      to: "宛先",
      push_to: "push 先",
      estimated: " (追跡しているブランチからの見積もり)",
      unseen_commits: "見ていないコミット",
      n_items: "{0} 件",
      commit: "コミット",
      unseen: " [見ていない]",
      push_runs: "push のときに動くもの",
      in_repo: " [リポジトリの中]",
      usual: " (ふつうの設定)",
      github_name: "  [GitHub から来た名前]",
      writer: "書き手",
      send_or: "送るか",
      yes_send: "送る",
      no_send: "送らない",
      cannot_send_k: "送れない",
      withdraw_suggested: "取り下げの提案あり",
      why: "わけ",
      resolve_thread: "スレッドの解決",
      yes: "する",
      no: "しない",
      text_title: "題",
      body_bytes: "本文 (文字のまま、{0} バイト)",
      hidden_part: "GitHub のページに出ない部分",
      verdict: "判定",
      agent_prop: "agent の案",
      agent_recommends: "agent ({0}) は承認を勧めています。承認するなら、上の種類で自分で選んでください",
      agent_reason: "agent の案の理由 ({0})",
      agent_as_is: "agent の案のまま承認します",
      setting_unused: "設定 approve_proposal を使っていません: {0}",
      confirm_approve: "⚠ APPROVE で送る: {0} 件 (うち agent の案のまま {1} 件)",
      rv_reason: "案の理由 ({0}):「{1}」",
      place: "場所",
      head_oid: "head の oid",
      github_head: "GitHub の head",
      failed_checks: "落ちたもの",
      merge_state: "merge の状態",
      approvers: "承認した人",
      unshown: "見せていないもの",
      read_github: "GitHub を読んだ時刻",
      changed_since: "前の承認から変わったもの",
      making: "作り直しています…",
      reading: "読んでいます…",
      not_registered: "{0} は登録にありません",
      not_in_list: "その画面は一覧にありません (承認したか、閉じた変更です)",
      checking: "中身を確かめています…",
      confirm_title_group: "組 {0} の {1} 件を承認します",
      confirm_title: "次の {0} 件を承認します",
      confirm_group: "組の件をまとめて承認します。1 件でも断られたら、どれも承認しません",
      confirm_repos: "{0} つのリポジトリにまたがります",
      rv_event: "判定 {0}",
      rv_mode: "送り方 {0}",
      rv_method: "方法 {0}",
      rv_draft: "draft {0}",
      rv_task: "Asana のリンク {0}",
      attach: "付ける",
      no_attach: "付けない",
      rv_sends: "送るもの {0} 件",
      rv_reviewers: "頼む人 {0}",
      differs: "ページの表示と違います。見直してください",
      excluded_x: "外しました: {0}  {1}",
      no_check: "本人確認ができませんでした。もう一度押してください",
      approving: "承認しています…",
      no_results: "結果を読めません。TUI で確かめてください",
      webdriver: "自動操作されているブラウザです。承認には自分のブラウザを使ってください",
      refresh_confirm: "選びは初めに戻ります。作り直しますか",
    },
    en: {
      title: "yugao · approval",
      refresh: "Make again",
      lane_label: "Lane",
      lane_all: "Show all",
      h_repos: "Repositories",
      h_groups: "Agents' groups",
      h_ok: "Can be approved",
      h_tui: "Approve in the TUI",
      h_other: "Not to approve",
      approve_btn: "Approve the chosen screens with Touch ID",
      detail_close: "Close",
      detail_pick: "Choose this screen",
      h_results: "Results",
      confirm_merge: "Includes a merge",
      confirm_send: "Once approved, it is sent to GitHub at once.",
      confirm_touch: "Do not touch a Touch ID check you did not start yourself.",
      confirm_cancel: "Cancel",
      confirm_ok: "Approve with Touch ID",
      kind_publish_pr: "Publish the PR",
      kind_respond_pr: "Send replies",
      kind_merge_pr: "Merge",
      kind_review_pr: "Send the review",
      kind_edit_pr: "Rewrite of the title and body",
      kind_link_pr: "Connect the PR",
      kind_align_base: "Align the base",
      kind_artifact_pr: "Put an artifact",
      st_waiting: "waiting",
      st_excluded: "excluded",
      st_changed: "changed",
      st_blocked: "cannot open",
      st_sending: "sending",
      st_sent: "sent",
      st_held: "held",
      st_failed: "failed",
      st_gone: "gone",
      ev_COMMENT: "Comment",
      ev_REQUEST_CHANGES: "Request changes",
      ev_APPROVE: "Approve",
      mode_submit: "Submit now",
      mode_pending: "Stack on the pending review",
      prop_edit_pr: "the proposed rewrite",
      prop_link_pr: "the proposed take-in",
      prop_review_pr: "the proposed review kind and way of sending",
      failed: "failed ({0})",
      join: ", ",
      sum_link: "connect to PR #{0} ({1} → {2})",
      sum_align: "align the base {0} → {1}",
      sum_push: "push {0} commits → {1}",
      repos_count: "{0} registered repositories",
      waiting_n: "{0} waiting",
      cannot_open: "cannot open",
      press_again: "{0}  (press to open again)",
      lane_zero: "({0}: none with this narrowing)",
      waiting_press: "{0} waiting  (press to open)",
      none_waiting: "repositories with none waiting: {0}",
      unscoped: "registered with no GitHub name: {0}",
      band_none: "Narrowed to those with no lane",
      band_lane: "Narrowed to lane {0}",
      band_counts: "{0} ({1}) · {2} others",
      opt_all: "(all) {0}",
      opt_lane: "{0}  {1}",
      opt_none: "(no lane) {0}",
      opening: "opening {0}…",
      read_at: "read at {0}",
      pick_after_open: "open it to choose it",
      ok_n: "Can be approved: {0}",
      tui_n: "Approve in the TUI: {0}",
      other_n: "Not to approve (not your turn): {0}",
      more_n: " and {0} more",
      rationale_head: "Why it asks for approval (written by {0}; not checked)",
      groups_n: "Agents' groups: {0}",
      group_head: "◆ group {0}  {1}{2}  {3}  {4} items",
      first_line: "First line only",
      whole_text: "Show it whole",
      exclude: "Exclude",
      restore: "Restore",
      open: "Open",
      approve_group: "Approve this group ({0})",
      group_unopened: "not opened yet: {0}. Open each of them and look it over to approve the group",
      discard_group: "Discard the group",
      with_out: "{1} of {0} go out with it. Exclude them?",
      with_back: "{1} of {0} come back with it. Restore them?",
      excluding: "excluding…",
      restoring: "restoring…",
      gone_item: "{1} of {0}",
      discard_head: "Discarding group {0}.\n",
      discard_gone: "\nProposals thrown away (the drafts stay):\n{0}\n",
      discard_back: "\nItems that wait alone again:\n{0}\n",
      discard_ask: "\nDiscard it?",
      discarding: "discarding…",
      band_group: "◆ item [{1}] of agent's group {0}{2}  {3}",
      approve_from_group: "Approve from the group (to the list)",
      approve_n: "Approve the {0} chosen{1} with Touch ID",
      approve_repos: " (in {0} repositories)",
      from_github: " [text from GitHub]",
      edit_how: "To change it",
      edit_how_v: "edit or drop the proposal with E in the TUI",
      title_before: "Title (before)",
      title_after: "Title (after)",
      title_same: "Title (unchanged)",
      body: "Body",
      unchanged: "unchanged",
      body_diff: "Body diff (before → after)",
      body_after: "Body after the rewrite (whole, as text, {0} bytes)",
      markers: "yugao's markers kept",
      markers_n: "{0}",
      note: "Note",
      stale_note: "changed on GitHub after the proposal was made",
      pr_title: "PR title",
      branch: "Branch",
      head_now: "{0} (on GitHub now)",
      pushed_after: "pushed after the proposal (proposal {0})",
      author: "Author",
      you: " (you)",
      proposal: "Proposal",
      node_id: "PR node id",
      sends: "Sends",
      link_sends: "Nothing is sent to GitHub: this change is connected to the PR (signed), and the PR is taken in right after the approval",
      link_how: "drop the proposal with d on the TUI's B screen",
      align_base: "Base",
      align_base_moved: "{0} → {1} (changed on GitHub)",
      align_head_same: "{0} (the same as on GitHub)",
      align_head_moved: "here {0} / GitHub {1} (they differ)",
      align_head_ahead: "here {0} / GitHub {1} (there are commits here that are not pushed yet)",
      align_head_behind: "here {0} / GitHub {1} (GitHub is ahead)",
      align_head_apart: "here {0} / GitHub {1} (they went apart)",
      align_commands: "the commands that put the local branch on GitHub's head are on the TUI's b screen",
      align_diff: "Diff",
      align_diff_size: "+{0} −{1} → +{2} −{3}",
      align_diff_unknown: "not known yet: the new base's commit is not here (it is fetched when you approve)",
      align_mixed: "once aligned, commits that were under the earlier base get in the diff; they go away when the branch is put on the new base",
      align_threads: "Threads",
      align_threads_n: "{0} read again for their places; {1} go out of date",
      align_outdated: "Goes out of date",
      align_more: "{0} more",
      align_dropped: "Approvals dropped",
      align_dropped_n: "{0} approvals not sent yet ({1}) are thrown away; approve them again once aligned",
      align_sends: "Nothing is sent to GitHub: this change's base and where its diff starts are changed, and its connection to the PR is signed again",
      picking: "putting the pick on…",
      picks_head: "Picks (this screen only; not saved)",
      agent_mark: "  [agent's proposal]",
      send_mode: "Way of sending",
      event_kind: "Kind",
      approve_warn: "Sent as Approve; it cannot be taken back once sent",
      merge_method: "Merge method",
      layers: "Layers that go in",
      layers_n: "the lowest {0} ({1})",
      layer_in: "goes in: {0}",
      layer_stays: "stays",
      layer_head: "head {0} ({1})",
      layer_approved: "✓ approved ({0})",
      layer_not_approved: "not approved",
      layer_ci: "CI {0}",
      layer_threads: "local threads: {0} (open: {1})",
      layers_all: "each pull request is merged; the layers chosen all go in, or none does",
      layers_left: "the layers left stay open. GitHub puts them on {0} and changes their base; your branches are then old, and b in the TUI aligns them",
      clean_same_step: "{0} ({1})",
      clean_of: "#{0}  {1}",
      clean_when_all: "the cleanup runs once all the layers chosen are merged; if it fails, the merges are not undone",
      clean_upper: "a branch that is the base of a layer left is deleted on GitHub once that base changed, and here after b (past 10 minutes from the merge, by X on the ⚠ row of the TUI's list)",
      rv_layers: "the layers that go in (from the bottom; all or none):",
      rv_layers_left: "layers left open: {0}",
      pub_order: "In this order (from the bottom: {0})",
      pub_goes: "goes now",
      pub_there: "PR #{0} (there already)",
      pub_how: "How they are joined",
      pub_stack: "make them a GitHub stack ({0})",
      pub_stack_with: "make them a GitHub stack ({1} with {0})",
      pub_stack_on: "add them to the GitHub stack (on #{0}, {1} in all)",
      pub_off: "without it they are only joined by their bases",
      pub_stops: "pushed and made from the bottom; if one fails, it stops there. The pull requests made stay, and the rest can be sent from there",
      pub_layer: "{0}: {1}",
      rv_pub: "the pull requests to make (from the bottom):",
      rv_pub_layer: "{0} → {1}  {2}  commits: {3}",
      rv_pub_no_stack: "not made a GitHub stack (only joined by their bases)",
      rv_pub_one: "the pull request to make:",
      pub_stack_also: "add to the GitHub stack (on #{0}, with {1} too, {2} in all)",
      pub_stack_new: "make a new GitHub stack ({1} with {0})",
      pub_stack_cannot: "cannot be put in a GitHub stack",
      pub_one_in: "put in the GitHub stack once the pull request is made; without it, only joined by its base",
      pub_one_out: "out now: the pull request is made and only joined by its base",
      pub_one_keeps: "the pull request stays even when it cannot be put in the stack",
      pub_one_plain: "the pull request can be made: it is only joined by its base",
      pub_this: "this pull request",
      stack_add: "add to the stack",
      stack_new: "make a new stack",
      stack_none: "no stack",
      ask_says: "the agent proposes: {0}",
      ask_kept: "as you chose at the approval before (the agent proposes: {0})",
      ask_not: "the agent's proposal is not used: {0}",
      cleanup: "Cleanup after the merge",
      step_worktree: "remove the worktree",
      step_branch: "delete the local branch",
      step_gh_branch: "delete GitHub's branch",
      clean_base: "fast-forward {0}",
      step_fix: "remove @f's worktree",
      clean_none: "none",
      clean_nothing: "there is nothing to clean up",
      clean_unread: "could not read what to clean up, so nothing is removed: {0}",
      clean_tree_ok: "clean · no commit not pushed · no request being worked on",
      clean_fix_ok: "clean · no request being worked on",
      clean_branch_if: "{0} (only at the head merged)",
      clean_gh_if: "{0} (the repository's setting: not deleted by itself)",
      clean_base_at: "{0} (where {1} is open, clean)",
      clean_base_no: "(not checked out: only the branch moves)",
      clean_from: "from {0} · up to the merge's commit · no hooks run",
      clean_run: "{0} = {1} ({2})",
      clean_hidden: "(value hidden)",
      clean_unused: " [not used]",
      clean_command: " [runs a command]",
      clean_ignored: "⚠ ignored files that go too: {0} ({1})",
      clean_note_open: "whether an editor or another terminal has this worktree open cannot be told",
      clean_note_shell: "a shell in it stays in a folder that is gone",
      clean_note_when: "the cleanup runs once GitHub confirms the merge; if it fails, the merge is not undone",
      rv_clean: "cleanup after the merge:",
      rv_no_clean: "no cleanup",
      draft_out: "Publish as a draft",
      task: "Task",
      task_link: "Put the Asana link at the end of the body",
      cannot_send: "cannot be sent",
      resolve_too: "Resolve too",
      reviewers: "Reviewers",
      add_by_name: "add by name with a in the TUI",
      body_in_tui: "edit the body in the TUI; changing a pick does not read GitHub again (it is read again right before the approval)",
      lane_in_title: "  lane {0}",
      to: "To",
      push_to: "Push URL",
      estimated: " (estimated from the tracked branch)",
      unseen_commits: "Commits not looked at",
      n_items: "{0}",
      commit: "Commit",
      unseen: " [not looked at]",
      push_runs: "Runs on push",
      in_repo: " [in the repository]",
      usual: " (a usual setting)",
      github_name: "  [name from GitHub]",
      writer: "Writer",
      send_or: "Send it",
      yes_send: "send",
      no_send: "do not send",
      cannot_send_k: "Cannot send",
      withdraw_suggested: "withdrawal suggested",
      why: "Why",
      resolve_thread: "Resolve the thread",
      yes: "yes",
      no: "no",
      text_title: "Title",
      body_bytes: "Body (as text, {0} bytes)",
      hidden_part: "Not shown on GitHub's page",
      verdict: "Verdict",
      agent_prop: "Agent's proposal",
      agent_recommends: "the agent ({0}) recommends Approve; to approve, pick it yourself in the kind above",
      agent_reason: "Agent's reason ({0})",
      agent_as_is: "approving as the agent proposed",
      setting_unused: "the approve_proposal setting is not used: {0}",
      confirm_approve: "⚠ sent as APPROVE: {0} ({1} as the agent proposed)",
      rv_reason: "The proposal's reason ({0}): \"{1}\"",
      place: "Place",
      head_oid: "head oid",
      github_head: "GitHub's head",
      failed_checks: "Failed checks",
      merge_state: "Merge state",
      approvers: "Approved by",
      unshown: "Not shown",
      read_github: "GitHub read at",
      changed_since: "Changed since the last approval",
      making: "making again…",
      reading: "reading…",
      not_registered: "{0} is not registered",
      not_in_list: "that screen is not in the list (approved, or a closed change)",
      checking: "checking the contents…",
      confirm_title_group: "Approving {1} items of group {0}",
      confirm_title: "Approving these {0}",
      confirm_group: "The group's items are approved together; if one is refused, none is approved",
      confirm_repos: "Spans {0} repositories",
      rv_event: "verdict {0}",
      rv_mode: "sending {0}",
      rv_method: "method {0}",
      rv_draft: "draft {0}",
      rv_task: "Asana link {0}",
      attach: "attach",
      no_attach: "do not attach",
      rv_sends: "sends {0}",
      rv_reviewers: "asks {0}",
      differs: "differs from what the page shows; look it over again",
      excluded_x: "left out: {0}  {1}",
      no_check: "the identity check did not complete; press again",
      approving: "approving…",
      no_results: "cannot read the results; check them in the TUI",
      webdriver: "this browser is driven automatically; use your own browser to approve",
      refresh_confirm: "the picks go back to the first values; make the screens again?",
    },
  };
  // The language: the browser's until the server's first JSON says its own (lang).
  let W = T[/^ja\b/i.test(navigator.language || "") ? "ja" : "en"];
  const has = (o, k) => Object.prototype.hasOwnProperty.call(o, k);
  // t is the word of key with {0}, {1}... put in (the values are not read as words).
  function t(key) {
    const args = Array.prototype.slice.call(arguments, 1);
    const s = has(W, key) ? W[key] : key;
    return s.replace(/\{(\d)\}/g, (m, i) => String(args[Number(i)]));
  }
  // word is the word of prefix + value (a kind, a state...), the value itself when none.
  function word(prefix, v) { return has(W, prefix + v) ? W[prefix + v] : v; }
  // setLang takes the server's language and draws the page's fixed words in it.
  function setLang(l) {
    if (!has(T, l)) return;
    W = T[l];
    document.documentElement.lang = l;
    drawFixed();
  }
  function drawFixed() {
    document.title = t("title");
    for (const e of document.querySelectorAll("[data-t]")) e.textContent = t(e.getAttribute("data-t"));
  }
  const $ = (id) => document.getElementById(id);
  let screens = [];
  let groups = [];
  const fullReason = new Set(); // the groups whose rationale is shown whole
  const opened = new Set(); // the screens the server gave this page whole, and it drew (openScreen)
  const picked = new Map(); // scope + change -> screen id
  const knownRev = new Map(); // screen id -> the rev of its picks this page has drawn
  let current = null;
  let cross = false;
  // The statuses a section gets only when it is opened: pressing it opens it again (the
  // server checks everything again).
  const retryable = new Set(["held", "limit", "no_meta", "unreadable"]);
  // The screen the page's path names (/c/<owner>%2F<name>/<change>): cut as the server's
  // readmodel.ParseWebPath cuts it, from the escaped path.
  const target = parseWebPath(location.pathname);
  let targetShown = false;
  // The lane the list is narrowed to (#221, openspec/changes/archive/2026-12-19-approval-lane design-ui.md
  // 3.1): null for all, "" for those with no lane (the page's own, with no path), else a
  // lane. Read from the path /l/<lane>; on a screen's /c/ path, from the list it was
  // opened from (history.state; none when the screen was opened directly: all). A lane is
  // checked as the server's review.ValidLane checks it and drawn by textContent only.
  const laneRE = /^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$/;
  function validLane(s) { return typeof s === "string" && laneRE.test(s); }
  function parseLanePath(p) { const m = /^\/l\/(.*)$/.exec(p || ""); return m && validLane(m[1]) ? m[1] : null; }
  function stateLane(st) {
    if (!st || typeof st !== "object") return null;
    return st.lane === "" || validLane(st.lane) ? st.lane : null;
  }
  function lanePathOf(l) { return l ? "/l/" + l : "/"; }
  let lane = target ? stateLane(history.state) : parseLanePath(location.pathname);
  function laneOK(l) { return lane === null || (l || "") === lane; }

  function parseWebPath(p) {
    const m = /^\/c\/([A-Za-z0-9][A-Za-z0-9-]{0,38})%2F([A-Za-z0-9._-]{1,100})\/(chg_[0-9A-HJKMNP-TV-Z]{26})$/.exec(p || "");
    if (!m) return null;
    const name = m[2];
    if (name === "." || name === ".." || name.toLowerCase().endsWith(".git")) return null;
    return { scope: m[1] + "/" + name, change: m[3] };
  }
  function pickKey(sc) { return (sc.scope || "").toLowerCase() + "\u0000" + sc.change; }
  function same(a, b) { return (a || "").toLowerCase() === (b || "").toLowerCase(); }

  function el(tag, text, cls) {
    const e = document.createElement(tag);
    if (text !== undefined && text !== null) e.textContent = String(text);
    if (cls) e.className = cls;
    return e;
  }
  function clear(e) { while (e.firstChild) e.removeChild(e.firstChild); }
  function status(text, bad) { const s = $("status"); s.textContent = text || ""; s.className = bad ? "ng" : ""; }

  async function post(path, body) {
    const r = await fetch(path, {
      method: "POST", credentials: "same-origin",
      headers: { "Content-Type": "application/json", "X-Yugao-CSRF": csrf, "X-Yugao-Page": pageID },
      body: JSON.stringify(body),
    });
    const j = await r.json().catch(() => ({}));
    if (!r.ok) {
      const err = new Error(j.error || t("failed", r.status));
      err.status = r.status;
      err.notOpened = j.not_opened || [];
      throw err;
    }
    return j;
  }

  function b64urlToBuf(s) {
    const b = atob(s.replace(/-/g, "+").replace(/_/g, "/") + "===".slice((s.length + 3) % 4));
    const u = new Uint8Array(b.length);
    for (let i = 0; i < b.length; i++) u[i] = b.charCodeAt(i);
    return u.buffer;
  }
  function bufToB64url(buf) {
    const u = new Uint8Array(buf);
    let s = "";
    for (let i = 0; i < u.length; i++) s += String.fromCharCode(u[i]);
    return btoa(s).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
  }

  function summary(sc) {
    const s = sc.screen;
    const parts = [];
    if (s.link) parts.push(t("sum_link", s.pr_number || "?", s.link.head, s.link.base));
    if (s.align) parts.push(t("sum_align", s.align.from, s.align.to));
    const ps = s.choices && s.choices.publish_stack;
    if (ps && ps.layers.length === 1) return summary(ps.layers[0]) + (ps.stack ? t("join") + stackWords(ps) : "");
    if (ps) return t("pub_order", ps.layers.length) + ": " + ps.layers.map((x) => x.head).join(" → ");
    if (s.push) parts.push(t("sum_push", (s.push.commits || []).length, s.push.base || ""));
    for (const sd of s.sends || []) parts.push(sd.label);
    return parts.slice(0, 4).join(t("join"));
  }

  // renderSections draws the sections (the cross-repo web only): open ones ▼, closed ones ▶
  // (pressing opens them), those that cannot be opened ⊘ with why; those with no approval
  // waiting are counted on one line.
  function renderSections(data) {
    const box = $("sections-box"), ul = $("sections");
    clear(ul);
    box.hidden = !cross;
    if (!cross) return;
    const secs = data.sections || [];
    $("repo").textContent = t("repos_count", secs.length + (data.unscoped || 0));
    let none = 0;
    for (const sec of secs) {
      if (sec.status === "ok" && !sec.open && !sec.approvals) { none++; continue; }
      const li = el("li");
      if (sec.status !== "ok" && retryable.has(sec.status)) {
        // Found when it was opened (another yugao web held it, the 20 were full...): it
        // may open now, so it can be pressed again.
        li.appendChild(el("span", "⊘ " + sec.scope));
        li.appendChild(el("span", t("waiting_n", sec.approvals)));
        li.appendChild(el("span", t("press_again", sec.reason || t("cannot_open")), "why"));
        li.addEventListener("click", () => openSection(sec.scope));
      } else if (sec.status !== "ok") {
        li.className = "off";
        li.appendChild(el("span", "⊘ " + sec.scope));
        li.appendChild(el("span", t("waiting_n", sec.approvals)));
        li.appendChild(el("span", sec.reason || t("cannot_open"), "why"));
      } else if (sec.open && lane !== null && !shownIn(sec.scope)) {
        // Narrowed to nothing in this section: folded to one line (design-ui.md 3.1).
        li.className = "off";
        li.appendChild(el("span", t("lane_zero", sec.scope)));
      } else if (sec.open) {
        li.appendChild(el("span", "▼ " + sec.scope));
        li.appendChild(el("span", t("waiting_n", sec.approvals)));
      } else {
        li.appendChild(el("span", "▶ " + sec.scope));
        li.appendChild(el("span", t("waiting_press", sec.approvals)));
        li.addEventListener("click", () => openSection(sec.scope));
      }
      ul.appendChild(li);
    }
    const tail = [];
    if (none) tail.push(t("none_waiting", none));
    if (data.unscoped) tail.push(t("unscoped", data.unscoped));
    if (data.note) tail.push(data.note);
    $("sections-more").textContent = tail.join(t("join"));
  }

  // shownIn reports whether the narrowing leaves a screen or a group of the section scope.
  function shownIn(scope) {
    return screens.some((s) => same(s.scope, scope) && laneOK(s.lane)) || groups.some((g) => same(g.scope, scope) && laneOK(g.lane));
  }

  // renderLane draws the choice of the lane (when a screen or a group has one, or the list
  // is narrowed) with each lane's count, and, when narrowed, the band: the lane, how many
  // are shown and how many are not, and the way back to all (design-ui.md 3.1).
  function renderLane() {
    const counts = new Map();
    let none = 0;
    for (const s of screens) {
      if (s.lane) counts.set(s.lane, (counts.get(s.lane) || 0) + 1);
      else none++;
    }
    for (const g of groups) if (g.lane && !counts.has(g.lane)) counts.set(g.lane, 0);
    if (lane && !counts.has(lane)) counts.set(lane, 0);
    const box = $("lane-box");
    box.hidden = counts.size === 0 && lane === null;
    if (box.hidden) return;
    const shown = screens.filter((s) => laneOK(s.lane)).length;
    const band = $("lane-band");
    band.hidden = lane === null;
    band.textContent = lane === null ? "" : t("band_counts", lane === "" ? t("band_none") : t("band_lane", lane), shown,
      screens.length - shown);
    const sel = $("lane-select");
    clear(sel);
    const opt = (text, value, on) => { const o = el("option", text); o.value = value; o.selected = on; sel.appendChild(o); };
    opt(t("opt_all", screens.length), "*", lane === null);
    for (const l of Array.from(counts.keys()).sort()) opt(t("opt_lane", l, counts.get(l)), "l:" + l, lane === l);
    opt(t("opt_none", none), "-", lane === "");
    $("lane-all").hidden = lane === null;
  }

  // setLane narrows the list to l (null: all, "": no lane), the path pushed when push. What
  // was picked is let go and a challenge in progress dropped: what is approved is chosen
  // from what is shown (design-ui.md 3.1). While an approval runs the lane is not changed
  // (its controls are not pressable): the approval in progress is not let go of.
  function setLane(l, push) {
    if (approving) return;
    if (l !== null && l !== "" && !validLane(l)) return;
    if (l === lane) return;
    if (push) history.pushState({ lane: l }, "", lanePathOf(l));
    lane = l;
    opening++;
    picked.clear();
    // A screen open of another lane is closed: what is shown is what may be chosen.
    if (current && !laneOK(current.lane)) { $("detail").hidden = true; current = null; }
    if (pending && !approving) giveUp(pending);
    if (!approving) pending = null;
    if ($("confirm").open) $("confirm").close();
    reloadOthers();
  }

  // screenPath is sc's own path (/c/<owner>%2F<name>/<change>), null when it has none.
  function screenPath(sc) {
    const i = (sc.scope || "").indexOf("/");
    if (i < 0) return null;
    const p = "/c/" + sc.scope.slice(0, i) + "%2F" + sc.scope.slice(i + 1) + "/" + sc.change;
    return parseWebPath(p) ? p : null;
  }

  // closeDetail closes the screen, back to the list it was opened from (its lane): a new
  // entry of the history when the user closed it, else (the screen gone while the list
  // was read again, maybe from a back or forward) in place of the screen's.
  function closeDetail(byUser) {
    opening++;
    $("detail").hidden = true;
    current = null;
    if (!parseWebPath(location.pathname)) return;
    if (byUser) history.pushState({ lane: lane }, "", lanePathOf(lane));
    else history.replaceState({ lane: lane }, "", lanePathOf(lane));
  }

  async function openSection(scope) {
    status(t("opening", scope));
    try {
      const data = await post("/api/repos/open", { scope: scope });
      lastData = data;
      render(data);
      status("");
    } catch (e) { status(e.message, true); }
  }

  function render(data) {
    setLang(data.lang);
    screens = data.screens || [];
    groups = data.groups || [];
    cross = !!data.cross;
    $("repo").textContent = data.repo || "";
    renderSections(data);
    $("read-at").textContent = data.read_at ? t("read_at", new Date(data.read_at).toLocaleTimeString()) : "";
    const ok = $("ok-list"), tui = $("tui-list");
    clear(ok); clear(tui);
    const live = new Set(screens.map((s) => s.id));
    // A screen whose picks changed elsewhere (another tab or process; not this page's own
    // pick) is to be opened and chosen again: what it sends now is not what the user saw.
    for (const sc of screens) {
      if (knownRev.has(sc.id) && knownRev.get(sc.id) !== sc.rev) {
        opened.delete(sc.id);
        if (current && current.id === sc.id) closeDetail(false);
        for (const [c, id] of Array.from(picked)) if (id === sc.id) picked.delete(c);
      }
      knownRev.set(sc.id, sc.rev);
    }
    for (const id of Array.from(knownRev.keys())) if (!live.has(id)) knownRev.delete(id);
    for (const [c, id] of Array.from(picked)) if (!live.has(id)) picked.delete(c);
    // A screen put in a group since it was picked is approved with its group only.
    const inGroup = new Set(screens.filter((s) => s.group_id).map((s) => s.id));
    for (const [c, id] of Array.from(picked)) if (inGroup.has(id)) picked.delete(c);
    // Only what is shown is approved: a screen whose lane is now another is let go.
    const shownIDs = new Set(screens.filter((s) => laneOK(s.lane)).map((s) => s.id));
    for (const [c, id] of Array.from(picked)) if (!shownIDs.has(id)) picked.delete(c);
    renderLane();
    renderGroups(data);
    let nOK = 0, nTUI = 0;
    for (const sc of screens) {
      // A screen that waits in an agent's group is approved with its group only: it is
      // drawn in the group, not among the screens to choose (#213 design-ui.md 2.1).
      if (sc.group_id || !laneOK(sc.lane)) continue;
      const li = el("li");
      if (target && same(sc.scope, target.scope) && sc.change === target.change) li.classList.add("target");
      if (sc.web_approvable) {
        const cb = el("input");
        cb.type = "checkbox";
        cb.disabled = !opened.has(sc.id);
        cb.checked = picked.get(pickKey(sc)) === sc.id;
        cb.title = cb.disabled ? t("pick_after_open") : "";
        cb.addEventListener("click", (ev) => { ev.stopPropagation(); pick(sc, cb.checked); });
        li.appendChild(cb);
        nOK++;
      } else {
        li.classList.add("off");
        li.appendChild(el("span", "⊘"));
        nTUI++;
      }
      if (sc.scope) li.appendChild(el("span", sc.scope, "scope"));
      if (sc.lane) li.appendChild(el("span", sc.lane, "lane"));
      li.appendChild(el("span", sc.head));
      li.appendChild(el("span", word("kind_", sc.screen.kind), "kind"));
      const why = sc.screen.opens ? (sc.why_not_web || []) : (sc.screen.why_not || []);
      li.appendChild(el("span", why.length ? why.join(" / ") : summary(sc), why.length ? "why" : ""));
      if (sc.approval_fp) li.appendChild(el("span", "fp " + sc.approval_fp, "fp"));
      if (sc.screen.opens) li.addEventListener("click", () => openScreen(sc, true));
      (sc.web_approvable ? ok : tui).appendChild(li);
    }
    $("ok-title").textContent = t("ok_n", nOK);
    $("tui-title").textContent = t("tui_n", nTUI);
    const others = data.not_your_turn || [];
    $("other-title").textContent = t("other_n", others.length);
    $("other").textContent = others.join(t("join")) + (data.more ? t("more_n", data.more) : "");
    updateApprove();
  }

  // The agents' groups of approvals (#213, openspec/changes/archive/2026-12-19-approval-groups design-ui.md 2
  // 章): drawn first, each with its rationale (the agent's text, not checked: textContent
  // only, in a frame naming its writer), its items, and the buttons to exclude, restore,
  // approve the group and discard it.
  function groupKey(g) { return (g.scope || "").toLowerCase() + "\u0000" + g.id; }
  function screenOf(id) { return id ? screens.find((x) => x.id === id) : undefined; }

  function rationaleBox(g, whole) {
    const box = el("div", undefined, "rationale");
    box.appendChild(el("div", t("rationale_head", g.created_by), "rationale-head"));
    const lines = String(g.rationale || "").split("\n");
    const shown = whole ? lines : lines.slice(0, 1);
    box.appendChild(el("pre", shown.map((l) => "│ " + l).join("\n")));
    return box;
  }

  function itemLabel(g, it) {
    const sc = screenOf(it.screen_id);
    return "[" + it.n + "] " + (it.head || (sc ? sc.head : it.change)) + "  " + word("kind_", it.kind) +
      (it.group ? "  " + it.group : "");
  }

  function renderGroups(data) {
    groups = data.groups || [];
    const box = $("groups-box"), root = $("groups");
    clear(root);
    // A group is shown by its own lane (design-ui.md 3.1).
    const shownGroups = groups.filter((g) => laneOK(g.lane));
    box.hidden = shownGroups.length === 0;
    $("groups-title").textContent = t("groups_n", shownGroups.length);
    for (const g of shownGroups) {
      const d = el("div", undefined, "group");
      d.appendChild(el("h3", t("group_head", g.id, (g.scope ? g.scope + "  " : "") + (g.lane ? g.lane + "  " : ""), g.created_by,
        g.created_at ? new Date(g.created_at).toLocaleString() : "", (g.items || []).length)));
      if (g.rationale) {
        const whole = fullReason.has(groupKey(g));
        d.appendChild(rationaleBox(g, whole));
        if (String(g.rationale).indexOf("\n") >= 0) {
          const more = el("button", whole ? t("first_line") : t("whole_text"));
          more.type = "button";
          more.addEventListener("click", () => {
            if (fullReason.has(groupKey(g))) fullReason.delete(groupKey(g)); else fullReason.add(groupKey(g));
            reloadOthers();
          });
          d.appendChild(more);
        }
      }
      const ul = el("ul", undefined, "screens");
      for (const it of g.items || []) {
        const li = el("li");
        li.appendChild(el("span", itemLabel(g, it)));
        li.appendChild(el("span", word("st_", it.state), it.state === "waiting" ? "" : "why"));
        if (it.state === "waiting" || it.state === "changed" || it.state === "blocked") {
          li.appendChild(button(t("exclude"), () => exclude(g, it, true)));
        } else if (it.state === "excluded") {
          li.appendChild(button(t("restore"), () => exclude(g, it, false)));
        }
        const sc = screenOf(it.screen_id);
        if (sc && sc.screen.opens) li.appendChild(button(t("open"), () => openScreen(sc, true)));
        ul.appendChild(li);
      }
      d.appendChild(ul);
      for (const n of g.notes || []) d.appendChild(el("p", n, "group-note"));
      const k = (g.approvable || []).length;
      const ok = button(t("approve_group", k), () => begin(g));
      // Every item its approval takes is opened first, as a screen alone is.
      const unread = (g.items || []).filter((it) => (g.approvable || []).indexOf(it.n) >= 0 && !opened.has(it.screen_id));
      ok.disabled = approving || k === 0 || !g.web_approvable || unread.length > 0;
      if (g.web_approvable && unread.length) {
        d.appendChild(el("p", t("group_unopened", unread.map((it) => "[" + it.n + "]").join(" ")), "group-note"));
      }
      const actions = el("div", undefined, "actions");
      if (g.why_not_web) actions.appendChild(el("span", g.why_not_web + "  ", "why"));
      actions.appendChild(ok);
      actions.appendChild(document.createTextNode(" "));
      actions.appendChild(button(t("discard_group"), () => discard(g)));
      d.appendChild(actions);
      root.appendChild(d);
    }
  }

  function button(text, onClick) {
    const b = el("button", text);
    b.type = "button";
    b.addEventListener("click", (ev) => { ev.stopPropagation(); onClick(); });
    return b;
  }

  // exclude excludes (on) or restores an item and those of its label, after asking when
  // others go with it (design-ui.md 2.1). No passkey: it only narrows what is approved.
  async function exclude(g, it, on) {
    if (approving) return;
    const with_ = (g.items || []).filter((x) => x.n !== it.n && it.group && x.group === it.group &&
      (on ? x.state === "waiting" || x.state === "changed" || x.state === "blocked" : x.state === "excluded"));
    if (with_.length) {
      const names = with_.map((x) => "[" + x.n + "]").join(" ");
      if (!window.confirm(on ? t("with_out", it.group, names) : t("with_back", it.group, names))) return;
    }
    status(on ? t("excluding") : t("restoring"));
    try {
      const data = await post("/api/groups/exclude", { scope: g.scope || "", group: g.id, n: it.n, on: on, rev: g.rev });
      lastData = data;
      render(data);
      status("");
    } catch (e) {
      const msg = e.message;
      if (e.status === 409) await load(false);
      status(msg, true);
    }
  }

  // discard discards the group after listing what goes and what stays (design-ui.md 2.1).
  async function discard(g) {
    if (approving) return;
    const gone = [], back = [];
    for (const it of g.items || []) {
      if (it.state === "waiting" && has(W, "prop_" + it.kind)) gone.push(t("gone_item", itemLabel(g, it), word("prop_", it.kind)));
      else if (it.state === "waiting" || it.state === "changed" || it.state === "excluded" || it.state === "blocked") back.push(itemLabel(g, it));
    }
    const text = t("discard_head", g.id) + (gone.length ? t("discard_gone", gone.join("\n")) : "") +
      (back.length ? t("discard_back", back.join("\n")) : "") + t("discard_ask");
    if (!window.confirm(text)) return;
    status(t("discarding"));
    try {
      const data = await post("/api/groups/discard", { scope: g.scope || "", group: g.id, rev: g.rev });
      lastData = data;
      render(data);
      status("");
    } catch (e) {
      const msg = e.message;
      if (e.status === 409) await load(false);
      status(msg, true);
    }
  }

  // groupOfScreen is the group and item a screen waits in or changed in (waiting, changed),
  // the newest group first: an excluded item's screen shows no group (design-ui.md 1.4・2.2).
  function groupOfScreen(sc) {
    for (const g of groups) {
      for (const it of g.items || []) {
        if (it.screen_id === sc.id && (it.state === "waiting" || it.state === "changed")) return { g: g, it: it };
      }
    }
    return null;
  }

  // groupBand draws, on a screen of a group's item that waits or changed, the group and its
  // rationale whole (design-ui.md 2.2); on one that waits, the way to approve it is the
  // group's.
  function groupBand(sc) {
    const band = $("detail-group");
    clear(band);
    const found = groupOfScreen(sc);
    band.hidden = !found;
    if (!found) return;
    const g = found.g, it = found.it;
    band.appendChild(el("div", t("band_group", g.id, it.n, it.group ? " " + it.group : "", word("st_", it.state))));
    if (g.rationale) band.appendChild(rationaleBox(g, true));
    if (sc.group_id) {
      band.appendChild(button(t("approve_from_group"), () => { closeDetail(true); $("groups-box").scrollIntoView(); }));
    }
  }

  function pick(sc, on) {
    if (on) picked.set(pickKey(sc), sc.id);
    else if (picked.get(pickKey(sc)) === sc.id) picked.delete(pickKey(sc));
    reloadOthers();
  }
  let lastData = null;
  function reloadOthers() { if (lastData) render(lastData); }

  function updateApprove() {
    const b = $("approve");
    b.disabled = approving || picked.size === 0;
    const repos = new Set(Array.from(picked.keys()).map((k) => k.split("\u0000")[0]));
    b.textContent = t("approve_n", picked.size, cross && repos.size > 1 ? t("approve_repos", repos.size) : "");
  }

  function dl(parent, key, value, ext) {
    if (value === undefined || value === null || value === "") return;
    parent.appendChild(el("dt", key));
    const dd = el("dd");
    if (typeof value === "string" && value.indexOf("\n") >= 0) dd.appendChild(el("pre", value));
    else dd.textContent = String(value);
    if (ext) dd.appendChild(el("span", t("from_github"), "ext"));
    parent.appendChild(dd);
  }

  // showEdit draws a rewrite of the pull request's title and body (edit_pr,
  // openspec/changes/archive/2026-12-15-pr-edit design-ui.md 2 章): the title before and after, the body's
  // lines from before to after (g.body_diff, each line by textContent), and the after's
  // body whole. What came from GitHub (the before, a field not changed) is marked.
  function showEdit(d, e, g) {
    const before = e.before || {}, after = e.after || {};
    dl(d, t("edit_how"), t("edit_how_v"));
    if (e.set_title) {
      dl(d, t("title_before"), before.title, before.title_external);
      dl(d, t("title_after"), after.title, after.title_external);
    } else {
      dl(d, t("title_same"), before.title, before.title_external);
    }
    if (!e.set_body) {
      dl(d, t("body"), t("unchanged"));
      return;
    }
    d.appendChild(el("dt", t("body_diff")));
    const dd = el("dd");
    const pre = el("pre", undefined, "diff");
    for (const l of (g && g.body_diff) || []) {
      const mark = l.op === "+" ? "+ " : l.op === "-" ? "- " : "  ";
      const cls = l.op === "+" ? "add" : l.op === "-" ? "del" : "keep";
      pre.appendChild(el("span", mark + l.text, cls));
    }
    dd.appendChild(pre);
    d.appendChild(dd);
    dl(d, t("body_after", after.bytes), after.body + "\n", after.body_external);
    if (e.inherited_markers) dl(d, t("markers"), t("markers_n", e.inherited_markers));
    if (e.stale) dl(d, t("note"), t("stale_note"));
  }

  // showLink draws link_pr (openspec/changes/archive/2026-12-15-link-own-pr design-ui.md 2 章): the pull
  // request as GitHub has it now, each value by textContent; the title and the author came
  // from GitHub.
  function showLink(d, l) {
    dl(d, t("pr_title"), l.title, true);
    dl(d, t("branch"), l.head + " → " + l.base);
    dl(d, "head", t("head_now", (l.head_oid || "").slice(0, 7)));
    if (l.pushed) dl(d, t("note"), t("pushed_after", (l.proposed_oid || "").slice(0, 7)));
    dl(d, t("author"), l.author + (l.author && l.author === l.viewer ? t("you") : ""), true);
    dl(d, t("proposal"), l.proposed_by + t("join") + (l.proposed_at ? new Date(l.proposed_at).toLocaleString() : ""));
    dl(d, t("node_id"), l.pr_node_id);
    dl(d, t("sends"), t("link_sends"));
    dl(d, t("edit_how"), t("link_how"));
  }

  // showAlign draws align_base (#367, openspec/changes/archive/2026-12-25-stacked-prs design-tui.md 8 章): what
  // GitHub changed and what aligning changes here, each value by textContent; the branches'
  // names came from GitHub.
  function showAlign(d, a) {
    const short = (o) => (o || "").slice(0, 7);
    dl(d, t("align_base"), t("align_base_moved", a.from, a.to), true);
    const lo = short(a.local_oid), gh = short(a.github_oid);
    const heads = !a.head_moved ? t("align_head_same", gh) :
      a.head_rel === "ahead" ? t("align_head_ahead", lo, gh) :
      a.head_rel === "behind" ? t("align_head_behind", lo, gh) :
      a.head_rel === "apart" ? t("align_head_apart", lo, gh) : t("align_head_moved", lo, gh);
    dl(d, "head", a.head + "  " + heads);
    if (a.commands) dl(d, t("note"), t("align_commands"));
    dl(d, t("align_diff"), a.sized ? t("align_diff_size", a.was_additions, a.was_deletions, a.additions, a.deletions) :
      t("align_diff_unknown"));
    if (a.mixed) dl(d, t("note"), t("align_mixed"));
    dl(d, t("align_threads"), t("align_threads_n", a.threads || 0, (a.outdated || []).length + (a.more_outdated || 0)));
    const out = (a.outdated || []).map((x) => x.path + ":" + x.line + "  " + x.by);
    if (a.more_outdated) out.push(t("align_more", a.more_outdated));
    if (out.length) dl(d, t("align_outdated"), out.join("\n") + "\n");
    const dropped = a.dropped || [];
    if (dropped.length) dl(d, t("align_dropped"), t("align_dropped_n", dropped.length, dropped.map((k) => word("kind_", k)).join(t("join"))));
    dl(d, t("node_id"), a.pr_node_id);
    dl(d, t("sends"), t("align_sends"));
  }

  // The browser's picks (#168, openspec/changes/archive/2026-12-15-review-proposal-web-picks design-web.md 6
  // 章): the parts are made with the DOM, their words by textContent only. A change is sent
  // to the server (POST /api/screens/pick) and the screen it returns is drawn; nothing is
  // kept on the page but that screen.
  //
  // approving is whether an approval runs: from the press until the confirmation opens, and
  // from its button until the end (the passkey, the finish and its results). The
  // confirmation itself is modal, and a change of the lane (back, forward) drops it.
  let approving = false;

  function firstOf(s, key) {
    for (const sd of s.sends || []) if (sd[key] !== undefined && sd[key] !== null && sd[key] !== "") return sd[key];
    return undefined;
  }
  function eventOf(s) { return firstOf(s, "event"); }
  // approves is whether a review's screen is sent as APPROVE: stacked on the pending review
  // no kind is sent.
  function approves(s) { return eventOf(s) === "APPROVE" && firstOf(s, "send_mode") !== "pending"; }

  // expectOf is what the page shows a screen sends, as the server's begin item has it
  // (beginItem.withSends): the dialog is drawn from the server's, and a screen whose values
  // differ from these is not approved from it.
  function expectOf(sc) { return expectScreen(sc.screen); }
  function expectScreen(s) {
    const ps = s.choices && s.choices.publish_stack;
    if (ps) {
      let n = 0;
      for (const x of ps.layers) n += expectScreen(x.screen).sends;
      return { publish: ps, stack: null, cleanup: [], send_mode: "", method: "", draft: null, task: null, sends: n, reviewers: [], event: "" };
    }
    let sends = 0;
    const reviewers = [];
    for (const sd of s.sends || []) {
      if (sd.selected === undefined || sd.selected === null || sd.selected) sends++;
      for (const r of sd.reviewers || []) if (r.selected) reviewers.push(r.name);
    }
    const draft = firstOf(s, "draft");
    const task = s.choices && s.choices.task !== undefined && s.choices.task !== null ? s.choices.task : null;
    const cleanup = ((s.choices && s.choices.cleanup) || []).filter((c) => c.selected);
    return { publish: null, stack: (s.choices && s.choices.stack) || null, cleanup: cleanup, send_mode: firstOf(s, "send_mode") || "", method: firstOf(s, "method") || "", draft: draft === undefined ? null : draft,
      task: task, sends: sends, reviewers: reviewers, event: eventOf(s) || "" };
  }
  function sameAsPage(it, sc) {
    if (!sc || sc.rev !== it.rev) return false;
    const e = expectOf(sc);
    const v = (x) => (x === undefined ? null : x);
    if (it.event && it.event !== e.event) return false;
    if (!!it.as_proposed !== !!sc.as_proposed) return false;
    return (it.send_mode || "") === e.send_mode && (it.method || "") === e.method && v(it.draft) === e.draft &&
      v(it.task) === e.task && it.sends === e.sends && JSON.stringify(it.reviewers || []) === JSON.stringify(e.reviewers) &&
      JSON.stringify(it.cleanup || []) === JSON.stringify(e.cleanup) &&
      JSON.stringify(it.stack || null) === JSON.stringify(e.stack) &&
      JSON.stringify(it.publish_stack || null) === JSON.stringify(e.publish);
  }

  // layerWords are a stack's layer in words: the same in the screen and in the dialog.
  function layerWords(x) {
    const out = [t("layer_head", x.head, (x.head_oid || "").slice(0, 7))];
    out.push((x.approvers || []).length ? t("layer_approved", x.approvers.join(", ")) : x.review_decision || t("layer_not_approved"));
    if (x.checks_state) out.push(t("layer_ci", x.checks_state + ((x.failed_checks || []).length ? " (" + x.failed_checks.join(", ") + ")" : "")));
    if (x.threads) out.push(t("layer_threads", x.threads, x.open || 0));
    return out.join("  ");
  }

  // layersBox is the layers of a GitHub stack, the topmost first, and how many go in.
  function layersBox(box, sc, st) {
    const r = row(box, t("layers"));
    const list = el("div", undefined, "pick-items");
    const sel = el("select");
    sel.disabled = approving;
    for (let n = 1; n <= st.max; n++) {
      const o = el("option", t("layers_n", n, st.layers.slice(0, n).map((x) => "#" + x.number).join(", ")));
      o.value = String(n);
      o.selected = n === st.merging;
      sel.appendChild(o);
    }
    sel.addEventListener("change", () => choose(sc, { what: "layers", value: sel.value }));
    list.appendChild(sel);
    for (let i = st.layers.length - 1; i >= 0; i--) {
      const x = st.layers[i];
      const line = el("div", undefined, x.in ? "layer-in" : "layer-out");
      line.appendChild(el("div", (x.in ? "▌ " : "   ") + "#" + x.number + "  " + x.title + "  " + (x.in ? t("layer_in", i + 1) : t("layer_stays"))));
      line.appendChild(el("div", layerWords(x) + (x.author ? "  " + x.author : ""), "ext clean-under"));
      if (x.why) line.appendChild(el("div", x.why, "why clean-under"));
      for (const w of x.warnings || []) line.appendChild(el("div", "⚠ " + w, "warn-note clean-under"));
      list.appendChild(line);
    }
    list.appendChild(el("div", t("layers_all"), "ext"));
    if (st.merging < st.layers.length) list.appendChild(el("div", t("layers_left", (sc.screen.github || {}).base || "base"), "ext"));
    r.appendChild(list);
  }

  // stackWords are how the layers published at once are joined when they are made a stack.
  function stackWords(ps) {
    const has = ps.with || [];
    if (ps.add_to && has.length > 1) return t("pub_stack_also", has[0], has.slice(1).map((n) => "#" + n).join(", "), ps.size);
    if (ps.add_to) return t("pub_stack_on", has.length ? has[0] : "?", ps.size);
    if (ps.layers.length === 1) return has.length ? t("pub_stack_new", has.map((n) => "#" + n).join(", "), ps.size) : t("pub_stack_cannot");
    if (has.length) return t("pub_stack_with", has.map((n) => "#" + n).join(", "), ps.size);
    return t("pub_stack", ps.size || ps.layers.length);
  }

  // askMark is the mark beside the stack an agent proposed, while the proposal fits: of whose
  // idea it is, whether it is in or not.
  function askMark(ps) {
    const a = ps.advice;
    return a && !a.why && !a.kept && a.choice !== "none" ? t("agent_mark") : "";
  }
  // askWords are what came of an agent's proposal of the stack, where askMark does not tell.
  function askWords(ps) {
    const a = ps.advice;
    if (!a || askMark(ps)) return "";
    if (a.why) return t("ask_not", a.why);
    return t(a.kept ? "ask_kept" : "ask_says", word("stack_", a.choice));
  }
  // stackWhy is why the layers cannot be a stack ("": askWords has it, or they can).
  function stackWhy(ps) {
    return ps.can_stack || (ps.advice && ps.advice.why === ps.why) ? "" : ps.why || "";
  }

  // showPublishOne draws a pull request published alone over one of the user's own
  // (openspec/changes/archive/2026-12-26-stack-add-one design.md 6 章): whether it goes in a GitHub stack with
  // it, then what it sends.
  function showPublishOne(body, sc, ps) {
    const x = ps.layers[0];
    const box = el("div", undefined, "picks");
    const how = el("div", undefined, "pick-items");
    const line = el("div");
    checkbox(line, ps.can_stack ? stackWords(ps) : t("pub_stack_cannot"), ps.stack, !ps.can_stack, (on) => choose(sc, { what: "stack", on: on }));
    if (askMark(ps)) line.appendChild(el("span", askMark(ps)));
    how.appendChild(line);
    if (askWords(ps)) how.appendChild(el("div", askWords(ps), ps.advice.why ? "why" : "ext"));
    if (stackWhy(ps)) how.appendChild(el("div", stackWhy(ps), "why"));
    how.appendChild(el("div", ps.can_stack ? t(ps.stack ? "pub_one_in" : "pub_one_out") : t("pub_one_plain"), "ext"));
    if (ps.can_stack) how.appendChild(el("div", t("pub_one_keeps"), "ext"));
    how.appendChild(el("div", "▌ " + x.head + "  " + t("pub_this"), "layer-in"));
    for (const u of ps.under || []) how.appendChild(el("div", "   " + u.head + "  " + t("pub_there", u.number)));
    how.appendChild(el("div", "   " + ps.trunk));
    row(box, t("pub_how")).appendChild(how);
    body.appendChild(box);
    if (x.screen.choices) body.appendChild(picksBox(sc, x.screen, x.change));
    const d = el("dl");
    facts(d, sc, x.screen);
    body.appendChild(d);
  }

  // showPublishStack draws the several layers published by one approval (openspec/changes/archive/
  // 2026-12-25-stacked-prs design-tui.md 6 章): the order (the topmost first) and how they are joined,
  // then all that each of them sends, from the bottom. None is folded away.
  function showPublishStack(body, sc, ps) {
    const box = el("div", undefined, "picks");
    const list = el("div", undefined, "pick-items");
    for (let i = ps.layers.length - 1; i >= 0; i--) list.appendChild(el("div", "▌ " + t("pub_layer", i + 1, ps.layers[i].head) + "  " + t("pub_goes"), "layer-in"));
    for (const x of ps.under || []) list.appendChild(el("div", "   " + x.head + "  " + t("pub_there", x.number)));
    list.appendChild(el("div", "   " + ps.trunk));
    row(box, t("pub_order", ps.layers.length)).appendChild(list);
    const how = el("div", undefined, "pick-items");
    checkbox(how, stackWords(ps), ps.stack, !ps.can_stack, (on) => choose(sc, { what: "stack", on: on }));
    how.appendChild(ps.can_stack ? el("div", t("pub_off"), "ext") : el("div", ps.why || "", "why"));
    if (askWords(ps)) how.appendChild(el("div", askWords(ps), ps.advice.why ? "why" : "ext"));
    row(box, t("pub_how")).appendChild(how);
    box.appendChild(el("p", t("pub_stops"), "ext"));
    body.appendChild(box);
    ps.layers.forEach((x, i) => {
      const part = el("div", undefined, "layer");
      part.appendChild(el("h3", t("pub_layer", i + 1, x.head)));
      if (x.screen.choices) part.appendChild(picksBox(sc, x.screen, x.change));
      const d = el("dl");
      facts(d, sc, x.screen);
      part.appendChild(d);
      body.appendChild(part);
    });
  }

  // cleanSteps are the steps of c, those of one step of a stack's layers together.
  function cleanSteps(steps) {
    const out = [];
    for (const x of steps) {
      const last = out[out.length - 1];
      if (x.number && last && last[0].key === x.key) last.push(x);
      else out.push([x]);
    }
    return out;
  }

  // layersClean is one step of a stack's layers: one box for all, and each layer's under it.
  function layersClean(sc, xs) {
    const line = el("div");
    const can = xs.filter((x) => x.can_pick), on = xs.filter((x) => x.selected);
    const cb = checkbox(line, t("clean_same_step", word("step_", xs[0].key), on.length + "/" + xs.length), can.length > 0 && on.length === can.length,
      !can.length, (v) => choose(sc, { what: "cleanup", key: xs[0].key, on: v }));
    cb.indeterminate = on.length > 0 && on.length < can.length;
    for (const x of xs) {
      const mark = x.selected ? "✓ " : "- ";
      line.appendChild(el("div", mark + t("clean_of", x.number, cleanWords(x)[1]) + (x.why ? "  " + x.why : ""), (x.why ? "why" : "ext") + " clean-under"));
      for (const u of cleanUnder(x)) line.appendChild(el("div", u[0], u[1] + " clean-under"));
    }
    return line;
  }

  // cleanWords are a cleanup step's name and what it is done to (#258): the same in the
  // screen's rows and in the dialog before the check.
  function cleanWords(c) {
    const name = c.key === "base" ? t("clean_base", c.branch) : word("step_", c.key);
    if (c.none) return [name, t("clean_none")];
    let what = c.place || "";
    if (c.key === "branch") what = t("clean_branch_if", c.branch);
    if (c.key === "gh_branch") what = t("clean_gh_if", c.branch);
    if (c.key === "base") what = c.place ? t("clean_base_at", c.place, c.branch) : t("clean_base_no");
    // What cannot be chosen is named only: the words above say it was looked at.
    if (!c.can_pick) what = c.key === "worktree" || c.key === "fix" || c.key === "base" ? c.place || "" : c.branch;
    return [name, what];
  }

  // cleanUnder are the lines under a step: what was looked at, the ignored files that go
  // with a worktree, and the way the base is fetched.
  function cleanUnder(c) {
    const out = [];
    if (c.none) return out;
    if (c.can_pick && c.key === "worktree") out.push([t("clean_tree_ok"), "ext"]);
    if (c.can_pick && c.key === "fix") out.push([t("clean_fix_ok"), "ext"]);
    if (c.ignored) out.push([t("clean_ignored", c.ignored, (c.ignored_names || []).join(", ")), "warn-note"]);
    if (c.url) out.push([t("clean_from", c.url), "ext"]);
    for (const r of c.runs || []) {
      out.push([t("clean_run", r.name, r.hidden ? t("clean_hidden") : r.value, r.origin || r.scope || "") + (r.in_repo ? t("in_repo") : "") +
        (r.usual ? t("usual") : "") + (r.use === "unused" ? t("clean_unused") : r.command ? t("clean_command") : ""), "ext"]);
    }
    if (c.more_runs) out.push([t("n_items", "+" + c.more_runs), "ext"]);
    return out;
  }

  function cleanBox(box, sc, c) {
    const steps = c.cleanup || [];
    if (c.cleanup_unread) {
      row(box, t("cleanup")).appendChild(el("span", t("clean_unread", c.cleanup_unread), "why"));
      return;
    }
    if (!steps.length) return;
    const r = row(box, t("cleanup"));
    if (!steps.some((x) => !x.none && (x.can_pick || x.key !== "branch"))) {
      r.appendChild(el("span", t("clean_nothing")));
      return;
    }
    const list = el("div", undefined, "pick-items");
    for (const xs of cleanSteps(steps)) {
      const x = xs[0];
      if (x.number) {
        if (x.key !== "fix" || xs.some((y) => !y.none)) list.appendChild(layersClean(sc, xs));
        continue;
      }
      const line = el("div");
      const words = cleanWords(x);
      checkbox(line, words[0] + "  " + words[1], x.selected, !x.can_pick, (on) => choose(sc, { what: "cleanup", key: x.key, on: on }));
      if (x.why) line.appendChild(el("span", "  " + x.why, "why"));
      for (const u of cleanUnder(x)) line.appendChild(el("div", u[0], u[1] + " clean-under"));
      list.appendChild(line);
    }
    if (steps.some((x) => (x.key === "worktree" || x.key === "fix") && x.can_pick)) {
      list.appendChild(el("div", t("clean_note_open"), "ext"));
      list.appendChild(el("div", t("clean_note_shell"), "ext"));
    }
    if (c.stack && c.stack.merging < c.stack.layers.length) list.appendChild(el("div", t("clean_upper"), "ext"));
    list.appendChild(el("div", c.stack ? t("clean_when_all") : t("clean_note_when"), "ext"));
    r.appendChild(list);
  }

  function replaceScreen(nsc) {
    knownRev.set(nsc.id, nsc.rev); // this page's own pick
    screens = screens.map((x) => (x.id === nsc.id ? nsc : x));
    if (lastData) lastData.screens = (lastData.screens || []).map((x) => (x.id === nsc.id ? nsc : x));
  }

  async function choose(sc, p) {
    if (approving) return;
    // One pick at a time: the parts wait for the screen the server returns.
    for (const x of $("detail").querySelectorAll(".picks input, .picks select")) x.disabled = true;
    status(t("picking"));
    try {
      const r = await post("/api/screens/pick", { screen_id: sc.id, rev: sc.rev, pick: p });
      replaceScreen(r.screen);
      status("");
      if (current && current.id === sc.id) show(r.screen);
      else reloadOthers();
    } catch (e) {
      // Put back as the server has it: the screen drawn again, and the list read again
      // when the picks changed elsewhere.
      if (current && current.id === sc.id) show(sc);
      const msg = e.message;
      if (e.status === 409) await load(false);
      status(msg, true);
    }
  }

  function row(parent, title) {
    const p = el("div", undefined, "pick-row");
    p.appendChild(el("span", title, "pick-title"));
    parent.appendChild(p);
    return p;
  }
  function checkbox(parent, text, checked, disabled, onChange) {
    const lb = el("label");
    const cb = el("input");
    cb.type = "checkbox";
    cb.checked = !!checked;
    cb.disabled = approving || !!disabled;
    cb.addEventListener("change", () => onChange(cb.checked));
    lb.appendChild(cb);
    lb.appendChild(el("span", " " + text));
    parent.appendChild(lb);
    return cb;
  }

  // picksBox is what may be picked on sc: of its layer, whose screen s is, where several are
  // published at once.
  function picksBox(sc, s, layer) {
    const c = s.choices;
    const pickHere = (p) => choose(sc, layer ? Object.assign({ layer: layer }, p) : p);
    const box = el("div", undefined, "picks");
    box.appendChild(el("h3", t("picks_head")));
    const userPicked = new Set(sc.picked || []);
    const agentMark = (what, v, p) => (p && v === p && !userPicked.has(what) ? t("agent_mark") : "");
    if ((c.send_modes || []).length) {
      const r = row(box, t("send_mode"));
      const now = firstOf(s, "send_mode");
      const name = "mode-" + sc.id;
      for (const m of c.send_modes) {
        const lb = el("label");
        const rb = el("input");
        rb.type = "radio";
        rb.name = name;
        rb.checked = m === now;
        rb.disabled = approving;
        rb.addEventListener("change", () => { if (rb.checked) choose(sc, { what: "send_mode", value: m }); });
        lb.appendChild(rb);
        lb.appendChild(el("span", " " + word("mode_", m)));
        r.appendChild(lb);
      }
      r.appendChild(el("span", agentMark("send_mode", now, firstOf(s, "proposed_send_mode")), "ext"));
    }
    if ((c.events || []).length) {
      const r = row(box, t("event_kind"));
      const now = eventOf(s);
      const sel = el("select");
      sel.disabled = approving;
      for (const ev of c.events) {
        const o = el("option", word("ev_", ev));
        o.value = ev;
        o.selected = ev === now;
        sel.appendChild(o);
      }
      sel.addEventListener("change", () => choose(sc, { what: "event", value: sel.value }));
      r.appendChild(sel);
      r.appendChild(el("span", now === "APPROVE" && !sc.as_proposed ? "" : agentMark("event", now, firstOf(s, "proposed_event")), "ext"));
      if (approves(s)) box.appendChild(el("p", t("approve_warn"), "warn-note"));
    }
    if (c.stack) layersBox(box, sc, c.stack);
    if ((c.methods || []).length) {
      const r = row(box, t("merge_method"));
      const sel = el("select");
      sel.disabled = approving;
      const now = firstOf(s, "method");
      for (const m of c.methods) {
        const o = el("option", m);
        o.value = m;
        o.selected = m === now;
        sel.appendChild(o);
      }
      sel.addEventListener("change", () => choose(sc, { what: "method", value: sel.value }));
      r.appendChild(sel);
    }
    cleanBox(box, sc, c);
    if (c.draft !== undefined && c.draft !== null) {
      checkbox(row(box, "draft"), t("draft_out"), firstOf(s, "draft"), false, (on) => pickHere({ what: "draft", on: on }));
    }
    if (c.task !== undefined && c.task !== null) {
      checkbox(row(box, t("task")), t("task_link"), c.task, false, (on) => pickHere({ what: "task", on: on }));
    }
    if ((c.items || []).length) {
      const r = row(box, t("sends"));
      const list = el("div", undefined, "pick-items");
      for (const it of c.items) {
        const sd = (s.sends || [])[it.send] || {};
        const line = el("div");
        const on = sd.selected === undefined || sd.selected === null || !!sd.selected;
        checkbox(line, sd.label || it.key, on, !on && !it.can_pick, (v) => choose(sc, { what: "item", key: it.key, on: v }));
        if (!it.can_pick && !on) line.appendChild(el("span", "  " + (sd.why || t("cannot_send")), "why"));
        if (sd.withdraw_suggested) line.appendChild(el("span", "  ⚠ " + t("withdraw_suggested"), "warn-note"));
        if (it.key.indexOf("reply:") === 0) {
          checkbox(line, t("resolve_too"), !!sd.resolve, !sd.resolve && !it.can_resolve, (v) => choose(sc, { what: "resolve", key: it.key, on: v }));
        }
        list.appendChild(line);
      }
      r.appendChild(list);
    }
    if ((c.reviewers || []).length) {
      const r = row(box, t("reviewers"));
      const list = el("div", undefined, "pick-items");
      for (const rv of c.reviewers) {
        const line = el("div");
        checkbox(line, rv.name + " (" + rv.source + ")", rv.selected, !rv.selected && !rv.can_pick,
          (v) => pickHere({ what: "reviewer", key: rv.key, on: v }));
        if (rv.why) line.appendChild(el("span", "  " + rv.why, "why"));
        list.appendChild(line);
      }
      list.appendChild(el("div", t("add_by_name"), "ext"));
      r.appendChild(list);
    }
    box.appendChild(el("p", t("body_in_tui"), "ext"));
    return box;
  }

  // facts adds to d what the screen s sends (sc's own, or that of one of its layers).
  function facts(d, sc, s) {
    if (s.push) {
      const p = s.push;
      dl(d, "push", p.remote + " " + p.head + " (head " + (p.head_oid || "").slice(0, 7) + ") → " + (p.base || ""));
      dl(d, t("push_to"), p.push_url + (p.estimated ? t("estimated") : ""));
      if (p.unreviewed) dl(d, t("unseen_commits"), t("n_items", p.unreviewed));
      for (const c of p.commits || []) dl(d, t("commit"), (c.oid || "").slice(0, 7) + " " + c.subject + (c.unreviewed ? t("unseen") : ""));
      for (const r of p.push_runs || []) dl(d, t("push_runs"), r.kind + " " + (r.name || r.path || "") + (r.in_repo ? t("in_repo") : "") + (r.usual ? t("usual") : ""));
    }
    for (const sd of s.sends || []) {
      // Each operation is named on its own line, with who wrote it from the store's
      // columns (never from the text), whether it is sent, and what it resolves.
      dl(d, t("sends"), sd.label + (sd.label_external ? t("github_name") : ""));
      if (sd.author || sd.author_kind) dl(d, t("writer"), (sd.author || "?") + (sd.author_kind ? " (" + sd.author_kind + ")" : ""));
      if (sd.selected !== undefined && sd.selected !== null) dl(d, t("send_or"), sd.selected ? t("yes_send") : t("no_send"));
      if (sd.withdraw_suggested) { // (why is on the TUI only, #318)
        dl(d, t("note"), "⚠ " + t("withdraw_suggested"));
        d.lastElementChild.classList.add("warn-note");
      }
      if (sd.can_send === false) dl(d, t("cannot_send_k"), sd.why || t("cannot_send"));
      else if (sd.why) dl(d, t("why"), sd.why);
      if (sd.resolve !== undefined && sd.resolve !== null) dl(d, t("resolve_thread"), sd.resolve ? t("yes") : t("no"));
      if (sd.text) {
        dl(d, t("text_title"), sd.text.title, sd.external);
        dl(d, t("body_bytes", sd.text.bytes), sd.text.body + "\n", sd.external);
        for (const h of sd.text.hidden || []) dl(d, t("hidden_part"), h);
      }
      if (sd.draft !== undefined && sd.draft !== null) dl(d, "draft", sd.draft ? t("yes") : t("no"));
      if (sd.task_link) dl(d, t("task"), sd.task_link);
      for (const r of sd.reviewers || []) if (r.selected) dl(d, t("reviewers"), "@" + r.name + " (" + r.source + ")");
      // An agent's proposal (#168): marked where the first choice is it; an APPROVE one is
      // the first choice only by the user's setting (#303), and then drawn as a warning. The
      // writer is the store's column, the reason the agent's text (data, by textContent only).
      // A value the user picked (sc.picked) is theirs: not marked even when the same.
      const userPicked = new Set(sc.picked || []);
      const mark = (v, p, what) => v + (p && v === p && !userPicked.has(what) ? t("agent_mark") : "");
      if (sd.event) {
        const v = sd.event === "APPROVE" && !sc.as_proposed ? sd.event : mark(sd.event, sd.proposed_event, "event");
        dl(d, t("verdict"), sc.as_proposed ? v + "  ⚠ " + t("agent_as_is") : v);
        if (sc.as_proposed) d.lastElementChild.classList.add("warn-note");
      }
      if (sd.send_mode) dl(d, t("send_mode"), mark(sd.send_mode, sd.proposed_send_mode, "send_mode"));
      if (sd.proposed_event === "APPROVE" && eventOf(s) !== "APPROVE") {
        dl(d, t("agent_prop"), t("agent_recommends", sd.proposed_by || "?"));
        if (sc.setting_unused) dl(d, t("note"), t("setting_unused", sc.setting_unused));
      }
      if (sd.proposed_reason) dl(d, t("agent_reason", sd.proposed_by || "?"), sd.proposed_reason + "\n");
      if (sd.method) dl(d, t("merge_method"), sd.method);
      if (sd.path) dl(d, t("place"), sd.path + ":" + (sd.line || ""));
      if (sd.edit) showEdit(d, sd.edit, s.github);
    }
    const g = s.github;
    if (g) {
      dl(d, "head ← base", (g.head || "") + " → " + (g.base || ""));
      dl(d, t("head_oid"), g.head_oid);
      dl(d, t("github_head"), g.github_oid);
      dl(d, t("verdict"), g.review_decision);
      dl(d, "CI", g.checks_state);
      dl(d, t("failed_checks"), (g.failed_checks || []).join(", "));
      dl(d, "mergeable", g.mergeable);
      dl(d, t("merge_state"), g.merge_state);
      dl(d, t("approvers"), (g.approvers || []).join(", "));
      if (g.unshown) dl(d, t("unshown"), t("n_items", g.unshown));
      if (g.pending_review) dl(d, "pending review", t("n_items", g.pending_review.comments));
      dl(d, t("node_id"), g.pr_node_id);
      if (g.read_at) dl(d, t("read_github"), new Date(g.read_at).toLocaleString());
    }
    for (const w of s.warnings || []) dl(d, t("note"), w);
    for (const c of s.changed || []) dl(d, t("changed_since"), c);
  }

  // openScreen asks the server for sc whole and draws what it gives: only a screen opened so
  // is chosen and approved (openspec/changes/archive/2026-12-26-send-all design-approve.md 4.3). An answer that
  // comes after another screen was opened, or this one closed, is not drawn.
  let opening = 0;
  async function openScreen(sc, byUser) {
    const at = ++opening;
    let got;
    try {
      got = (await post("/api/screens/open", { screen_id: sc.id })).screen;
    } catch (e) {
      if (at !== opening) return;
      const msg = e.message;
      if (e.status === 409) await load(false);
      status(msg, true);
      return;
    }
    if (at !== opening || !screenOf(got.id)) return;
    replaceScreen(got);
    opened.add(got.id);
    show(got, byUser);
  }

  // show draws sc's screen; pressed (byUser) from the list, the path becomes the screen's
  // own, the list it came from kept in history.state (design-ui.md 3.1). Drawn again (a
  // pick, the list read again, an approval) it leaves the path as it is.
  function show(sc, byUser) {
    current = sc;
    const own = screenPath(sc);
    if (byUser && own && location.pathname !== own) history.pushState({ lane: lane }, "", own);
    const s = sc.screen;
    // APPROVE picked: the screen's frame in the warning's colour (as the TUI's note).
    $("detail").classList.toggle("warn", approves(s));
    $("detail-title").textContent = (sc.scope ? sc.scope + "  " : "") + sc.head + " · " + word("kind_", s.kind) +
      (sc.lane ? t("lane_in_title", sc.lane) : "") + (sc.approval_fp ? "  fp " + sc.approval_fp : "");
    groupBand(sc);
    const body = $("detail-body");
    clear(body);
    const d = el("dl");
    dl(d, t("to"), s.repo + (s.pr_number ? " #" + s.pr_number : ""));
    if (s.link || s.align) {
      if (s.link) showLink(d, s.link);
      else showAlign(d, s.align);
      for (const w of s.warnings || []) dl(d, t("note"), w);
      body.appendChild(d);
      const box = $("detail-pick");
      box.disabled = !sc.web_approvable || !!sc.group_id || !laneOK(sc.lane);
      box.checked = picked.get(pickKey(sc)) === sc.id;
      $("detail").hidden = false;
      reloadOthers();
      return;
    }
    const ps = s.choices && s.choices.publish_stack;
    if (!ps) facts(d, sc, s);
    if (s.choices && !ps) body.appendChild(picksBox(sc, s));
    body.appendChild(d);
    if (ps && ps.layers.length === 1) showPublishOne(body, sc, ps);
    else if (ps) showPublishStack(body, sc, ps);
    const pickBox = $("detail-pick");
    pickBox.disabled = !sc.web_approvable || !!sc.group_id || !laneOK(sc.lane);
    pickBox.checked = picked.get(pickKey(sc)) === sc.id;
    $("detail").hidden = false;
    reloadOthers();
  }

  async function load(refresh) {
    status(refresh ? t("making") : t("reading"));
    try {
      const data = refresh ? await post("/api/screens/refresh", {}) : await (async () => {
        const r = await fetch("/api/screens", { credentials: "same-origin" });
        const j = await r.json().catch(() => ({}));
        if (!r.ok) throw new Error(j.error || t("failed", r.status));
        return j;
      })();
      lastData = data;
      render(data);
      // The screen open is drawn as the server has it now (its picks, or gone).
      if (current) {
        const n = screens.find((x) => x.id === current.id);
        if (n) show(n);
        else closeDetail(false);
      }
      status("");
      await toTarget(data);
    } catch (e) { status(e.message, true); }
  }

  // toTarget opens, once, the section and the screen the page's path names.
  async function toTarget(data) {
    if (!target || targetShown) return;
    targetShown = true;
    if (data.cross) {
      const sec = (data.sections || []).find((x) => same(x.scope, target.scope));
      if (!sec) { status(t("not_registered", target.scope), true); return; }
      if (sec.status !== "ok" && !retryable.has(sec.status)) { status(sec.scope + ": " + (sec.reason || t("cannot_open")), true); return; }
      if (!sec.open) {
        await openSection(sec.scope);
        data = lastData;
      }
    }
    const sc = screens.find((x) => (!data.cross || same(x.scope, target.scope)) && x.change === target.change);
    if (sc && sc.screen.opens) await showOwn(sc);
    else if (!sc) status(t("not_in_list"), true);
  }

  // showOwn draws the screen of the page's own /c/ path. The list it came from may now be
  // of another lane than the screen (its lane changed since): then the list is all.
  function showOwn(sc) {
    if (!laneOK(sc.lane)) {
      lane = null;
      history.replaceState({ lane: null }, "", location.pathname);
      reloadOthers();
    }
    return openScreen(sc, false);
  }

  let pending = null;
  // begin begins the approval of the screens picked, or of group g's items (its
  // approval's, all or none: design-approve.md 2.3).
  async function begin(g) {
    if (g instanceof Event) g = null;
    if (approving) return;
    // The last approval's results are not this one's.
    clear($("results"));
    $("results-box").hidden = true;
    setApproving(true);
    status(t("checking"));
    let r;
    // Each screen with the rev of its picks the page draws: one whose picks changed
    // elsewhere is left out by the server (design-web.md 3 章の 2).
    const byID = new Map(screens.map((s) => [s.id, s]));
    const ids = g ? (g.items || []).filter((it) => (g.approvable || []).indexOf(it.n) >= 0).map((it) => it.screen_id)
      : Array.from(picked.values());
    const chosen = ids.map((id) => ({ id: id, rev: byID.has(id) ? byID.get(id).rev : -1 }));
    const req = g ? { screens: chosen, group: g.id, rev: g.rev } : { screens: chosen };
    try { r = await post("/api/approve/begin", req); } catch (e) {
      setApproving(false);
      const msg = e.message;
      // Not opened on this page as they are now: to be opened and chosen again.
      for (const id of e.notOpened || []) {
        opened.delete(id);
        for (const [c, x] of Array.from(picked)) if (x === id) picked.delete(c);
      }
      if ((e.notOpened || []).length) reloadOthers();
      if (g && e.status === 409) await load(false);
      status(msg, true);
      return;
    }
    setApproving(false);
    status("");
    pending = r;
    $("confirm-title").textContent = r.group ? t("confirm_title_group", r.group, (r.items || []).length) : t("confirm_title", (r.items || []).length);
    $("confirm-group").hidden = !r.group;
    $("confirm-group").textContent = r.group ? t("confirm_group") : "";
    $("confirm-merge").hidden = !r.merge;
    $("confirm-repos").hidden = !(r.repos > 1);
    $("confirm-repos").textContent = t("confirm_repos", r.repos);
    const asApprove = (r.items || []).filter((it) => it.event === "APPROVE");
    $("confirm-approve").hidden = !asApprove.length;
    $("confirm-approve").textContent = asApprove.length ? t("confirm_approve", asApprove.length, asApprove.filter((it) => it.as_proposed).length) : "";
    // Only what is still shown and picked is approved: the list may have been read again, or
    // a pick let go of, while the server answered.
    const stillPicked = new Set(picked.values());
    const groupShown = !!g && groups.some((x) => groupKey(x) === groupKey(g) && laneOK(x.lane));
    const shownNow = (id) => (g ? groupShown : stillPicked.has(id)) ? screenOf(id) : undefined;
    const list = $("confirm-list"), ex = $("confirm-excluded");
    clear(list); clear(ex);
    let differs = false;
    for (const it of r.items || []) {
      // What is sent comes from the begin's answer (the screen made again with the picks
      // put on it), never from the page (#168 design-web.md 6 章).
      const prop = new Set(it.proposed || []);
      const rv = [];
      if (it.event) rv.push(t("rv_event", word("ev_", it.event)) + (prop.has("event") ? t("agent_mark") : ""));
      if (it.send_mode) rv.push(t("rv_mode", word("mode_", it.send_mode)) + (prop.has("send_mode") ? t("agent_mark") : ""));
      if (it.method) rv.push(t("rv_method", it.method));
      if (it.draft !== undefined && it.draft !== null) rv.push(t("rv_draft", it.draft ? t("yes") : t("no")));
      if (it.task !== undefined && it.task !== null) rv.push(t("rv_task", it.task ? t("attach") : t("no_attach")));
      rv.push(t("rv_sends", it.sends));
      if ((it.reviewers || []).length) rv.push(t("rv_reviewers", it.reviewers.join(", ")));
      const li = el("li", (it.scope ? it.scope + "  " : "") + it.head + "  " + word("kind_", it.kind) + "  " + rv.join("  ") +
        "  fp " + it.approval_fp);
      if ((it.points || []).length) {
        const pts = el("ul", undefined, "points");
        for (const p of it.points) pts.appendChild(el("li", p));
        li.appendChild(pts);
      }
      if (it.stack) {
        li.appendChild(el("div", t("rv_layers")));
        const ll = el("ul", undefined, "points");
        for (const x of it.stack.layers.filter((y) => y.in)) ll.appendChild(el("li", "#" + x.number + "  " + x.title + "  " + layerWords(x)));
        li.appendChild(ll);
        const left = it.stack.layers.filter((y) => !y.in);
        if (left.length) li.appendChild(el("div", t("rv_layers_left", left.map((x) => "#" + x.number).join(", "))));
      }
      if (it.publish_stack) {
        const ps = it.publish_stack;
        li.appendChild(el("div", ps.layers.length === 1 ? t("rv_pub_one") : t("rv_pub")));
        const ll = el("ul", undefined, "points");
        for (const x of ps.layers) {
          const e = expectScreen(x.screen), p = x.screen.push || {};
          const w = [t("rv_pub_layer", x.head, p.base || "", (firstOf(x.screen, "text") || {}).title || "", (p.commits || []).length), t("rv_draft", e.draft ? t("yes") : t("no"))];
          if (e.task !== null) w.push(t("rv_task", e.task ? t("attach") : t("no_attach")));
          if (e.reviewers.length) w.push(t("rv_reviewers", e.reviewers.join(", ")));
          ll.appendChild(el("li", w.join("  ")));
        }
        li.appendChild(ll);
        li.appendChild(el("div", ps.stack ? stackWords(ps) + askMark(ps) : t("rv_pub_no_stack")));
        // Taken out, the mark has no words of the stack to be beside.
        const asked = askWords(ps) || (askMark(ps) && !ps.stack ? t("ask_says", word("stack_", ps.advice.choice)) : "");
        if (asked) li.appendChild(el("div", asked));
        if (stackWhy(ps)) li.appendChild(el("div", stackWhy(ps)));
      }
      if (it.kind === "merge_pr") {
        li.appendChild(el("div", (it.cleanup || []).length ? t("rv_clean") : t("rv_no_clean")));
        const cl = el("ul", undefined, "points");
        for (const c of it.cleanup || []) {
          const cli = el("li", (c.number ? "#" + c.number + "  " : "") + cleanWords(c).join("  "));
          for (const u of cleanUnder(c)) cli.appendChild(el("div", u[0], u[1]));
          cl.appendChild(cli);
        }
        li.appendChild(cl);
      }
      if (it.as_proposed && it.reason) li.appendChild(el("div", t("rv_reason", it.reason_by || "?", it.reason)));
      if (it.event === "APPROVE") li.appendChild(el("div", t("approve_warn"), "warn-note"));
      if (!sameAsPage(it, shownNow(it.id))) {
        differs = true;
        li.className = "ng";
        li.appendChild(el("div", t("differs")));
      }
      list.appendChild(li);
    }
    for (const x of r.excluded || []) {
      const sc = byID.get(x.id);
      ex.appendChild(el("li", t("excluded_x", sc ? (sc.scope ? sc.scope + " " : "") + sc.head : x.id, x.message), "ng"));
    }
    $("confirm-ok").disabled = !r.session || differs;
    $("confirm").showModal();
    // A screen left out (its picks changed elsewhere, or its content) is drawn again as the
    // server has it.
    if ((r.excluded || []).length || differs) load(false);
  }

  // giveUp tells the server the begin r was cancelled: its challenge is dropped, and the
  // next press is not refused as too soon.
  function giveUp(r) {
    if (r && r.session) post("/api/approve/cancel", { session: r.session }).catch(() => {});
  }

  async function finish() {
    const r = pending;
    $("confirm").close();
    if (!r || !r.session) return;
    setApproving(true);
    try {
      let cred = null;
      try {
        cred = await navigator.credentials.get({ publicKey: {
          challenge: b64urlToBuf(r.challenge), rpId: r.rp_id, timeout: 60000, userVerification: "required",
          allowCredentials: (r.allow_credentials || []).map((id) => ({ type: "public-key", id: b64urlToBuf(id) })),
        } });
      } catch (e) { /* refused or cancelled: no cred */ }
      if (!cred) { giveUp(r); status(t("no_check"), true); return; }
      status(t("approving"));
      await approveWith(r, cred);
    } finally { setApproving(false); }
  }

  // setApproving makes the picks' parts, the lane's and what begins an approval not
  // pressable while one runs, and pressable again after it.
  function setApproving(on) {
    approving = on;
    $("lane-select").disabled = on;
    $("lane-all").disabled = on;
    if (current && !$("detail").hidden) show(current); // the list too
    else reloadOthers();
  }

  let following = 0;

  async function approveWith(r, cred) {
    following++;
    let res;
    try {
      res = await post("/api/approve/finish", {
        session: r.session, credential_id: bufToB64url(cred.rawId),
        client_data_json: bufToB64url(cred.response.clientDataJSON),
        authenticator_data: bufToB64url(cred.response.authenticatorData),
        signature: bufToB64url(cred.response.signature),
      });
    } catch (e) { status(e.message, true); return; }
    while (res && !res.done) {
      await new Promise((ok) => setTimeout(ok, 1000));
      const g = await fetch("/api/results/" + encodeURIComponent(r.session), { credentials: "same-origin" }).catch(() => null);
      if (!g || !g.ok) { status(t("no_results"), true); return; }
      res = await g.json().catch(() => null);
    }
    showResults(res ? res.results : []);
    picked.clear();
    load(false);
    if (res) followMerges(r.session, res.results);
  }

  // followMerges reads the results again while GitHub is at a stack's merge: the server
  // looks at it behind, whether or not this page does.
  async function followMerges(session, rs) {
    const at = ++following;
    while ((rs || []).some((x) => x.waiting)) {
      await new Promise((ok) => setTimeout(ok, 2000));
      const g = await fetch("/api/results/" + encodeURIComponent(session), { credentials: "same-origin" }).catch(() => null);
      if (at !== following) return; // another approval's results are shown
      if (!g || !g.ok) return;
      const res = await g.json().catch(() => null);
      if (!res || !res.done) return;
      const ended = !res.results.some((x) => x.waiting);
      rs = res.results;
      showResults(rs);
      if (ended && !approving) load(false);
    }
  }

  function showResults(rs) {
    const ul = $("results");
    clear(ul);
    for (const x of rs || []) {
      const mark = x.approved ? "✓ " : "✗ ";
      const li = el("li", mark + (x.scope ? x.scope + "  " : "") + x.head + "  " + word("kind_", x.kind) + "  " + x.message,
        x.approved ? "ok" : "ng");
      if (x.cleanup) li.appendChild(el("div", x.cleanup));
      ul.appendChild(li);
    }
    $("results-box").hidden = false;
    status("");
  }

  document.addEventListener("DOMContentLoaded", () => {
    drawFixed();
    if (navigator.webdriver) status(t("webdriver"), true);
    // Reading the list again makes every screen again: the picks go back to the first
    // values, so the user is asked first (design-web.md 3 章).
    $("refresh").addEventListener("click", () => {
      if (screens.some((x) => x.rev > 0) && !window.confirm(t("refresh_confirm"))) return;
      load(true);
    });
    $("approve").addEventListener("click", () => begin(null));
    $("confirm-cancel").addEventListener("click", () => { giveUp(pending); pending = null; $("confirm").close(); });
    // Esc closes the dialog without the button.
    $("confirm").addEventListener("cancel", () => { giveUp(pending); pending = null; });
    $("confirm-ok").addEventListener("click", finish);
    $("detail-close").addEventListener("click", () => closeDetail(true));
    $("lane-select").addEventListener("change", (ev) => {
      const v = ev.target.value;
      setLane(v === "*" ? null : v === "-" ? "" : v.startsWith("l:") ? v.slice(2) : lane, true);
    });
    $("lane-all").addEventListener("click", () => setLane(null, true));
    // Back and forward: the lane of the path (or of the list a screen came from), and the
    // screen of a /c/ path when it is in the list.
    window.addEventListener("popstate", (ev) => {
      // While an approval runs the page stays as it is: its path is put back.
      if (approving) {
        // Moved to an entry of the same path, it is replaced: not one more pushed (#224).
        const back = (current && screenPath(current)) || lanePathOf(lane);
        if (location.pathname === back) history.replaceState({ lane: lane }, "", back);
        else history.pushState({ lane: lane }, "", back);
        return;
      }
      opening++;
      const t = parseWebPath(location.pathname);
      const fromPath = parseLanePath(location.pathname);
      setLane(t ? stateLane(ev.state) : fromPath !== null ? fromPath : stateLane(ev.state) === "" ? "" : null, false);
      const sc = t ? screens.find((x) => same(x.scope, t.scope) && x.change === t.change) : null;
      if (sc && sc.screen.opens) showOwn(sc);
      else { $("detail").hidden = true; current = null; }
    });
    $("detail-pick").addEventListener("change", (ev) => { if (current) pick(current, ev.target.checked); });
    load(false);
  });
})();
