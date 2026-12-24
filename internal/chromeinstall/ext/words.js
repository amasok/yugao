'use strict';
// Every word the extension shows, in Japanese and English ({0}, {1}: the values put in).
// The worker and the pages read them with say().

const WORDS = {
  sep: [' ・ ', ' · '],
  local: ['手元だけ', 'Local only'],
  you: ['あなた', 'You'],
  back: ['← 一覧', '← List'],
  again: ['もう一度確かめる', 'Check again'],
  copy: ['写す', 'Copy'],
  copied: ['写しました', 'Copied'],

  // Where a talk is.
  line: ['{0} 行目', 'Line {0}'],
  lineBefore: ['変更前の {0} 行目', 'Line {0} before the change'],
  lineThen: ['{0} の {1} 行目 (書いたときの版)', '{0}, line {1} (as it was then)'],
  outdated: ['今の差分に無い行', 'Lines not in the diff now'],
  whole: ['変更全体', 'The whole change'],
  aboutTitle: ['PR の題', 'The title'],
  aboutBody: ['PR の説明', 'The description'],

  // What became of it.
  answered: ['答えあり', 'Answered'],
  waiting: ['返事待ち', 'Waiting'],
  waitingFor: ['返事待ち {0}', 'Waiting {0}'],
  resolved: ['解決済み', 'Resolved'],
  proposal: ['案があります。TUI で開いてください', 'There is a proposal. Open it in the TUI'],
  empty: ['この PR の会話はまだありません', 'No talks on this pull request yet'],
  more: ['会話が多いので、一部を省いています。TUI ではすべて読めます', 'There are many talks, so some are left out. The TUI shows them all'],
  unfit: ['画面の行と合わない', 'Not the line on the screen'],
  foot: ['行への新しい質問は、差分の画面で、行に重ねると出る花から。質問と答えは手元に残っています。',
    'To ask about another line, point at it in the diff and press the flower. The questions and answers stay on this computer.'],
  footHidden: ['表示に戻すと、同じ行に、書きかけもそのまま出ます。', 'Show it again, and all is on the same lines, with what you were writing.'],
  footUnread: ['行への新しい質問は、行を読めるようになるまで端末の yugao から。今までの質問と答えは手元に残っています。TUI でも読めます。',
    'Until the lines can be read, ask about a new line from yugao on your terminal. The questions and answers so far are on this computer, and the TUI shows them too.'],

  // What is put in GitHub's pages.
  show: ['GitHub のページに出す', 'Show on GitHub’s pages'],
  showOn: ['花のボタンと、行の下の質問', 'The flower button, and the questions under the lines'],
  showOff: ['隠しています。質問と答えは残っています', 'Hidden. The questions and answers are kept'],
  unread: ['行を読めません', 'The lines cannot be read'],
  unreadDo: ['GitHub の画面が変わったようです。会話はここで続けられます。', 'GitHub seems to have changed its screen. You can go on with the talks here.'],
  unreadAlso: ['差分が空のとき・全部畳んでいるときにも出ます。', 'This shows, too, when the diff is empty or all of it is folded.'],
  part: ['新しい質問は、差分の全体の画面で聞けます。', 'New questions can be asked on the screen of the whole diff.'],
  flower: ['agent に質問する (手元だけ)', 'Ask your agent (local only)'],
  flowerTip: ['青は GitHub のコメント ・ 花は agent への質問 (手元だけ)', 'Blue: a comment on GitHub · The flower: a question to your agent (local only)'],

  // The frame under a line.
  askAbout: ['{0}について {1} に質問', '{0}: ask {1}'],
  anAgent: ['agent', 'your agent'],
  rounds: ['{0} 往復', 'Rounds: {0}'],
  fold: ['畳む', 'Fold'],
  unfold: ['開く', 'Open'],
  quit: ['やめる', 'Cancel'],
  quoted: ['「{0}」', '“{0}”'],
  draft: ['書きかけ', 'Draft'],
  newAnswer: ['新しい答え', 'New answer'],

  // Times.
  now: ['たった今', 'just now'],
  ago: ['{0}前', '{0} ago'],
  mins: ['{0} 分', '{0} min'],
  hours: ['{0} 時間', '{0} h'],
  days: ['{0} 日', '{0} d'],

  // Who watches.
  watching: ['見張り中: {0}', 'Watching: {0}'],
  replying: ['返事を書いています: {0}', 'Replying: {0}'],
  watchOther: ['待っている agent はいますが、質問では起きません', 'Agents are waiting, but a question does not wake them'],
  watchNone: ['見張っている agent が見つかりません', 'No agent is found watching'],
  leftWaiting: ['質問は残しました。今は見張っている agent が見つかりません。agent に「この変更の会話を見張って」と頼むと届きます',
    'Your question is kept. No agent is found watching now. Ask yours to “watch the talks of this change” and it gets there'],
  askToWatch: ['この変更の会話を見張って', 'watch the talks of this change'],
  copyAsk: ['頼む文を写す', 'Copy the request'],

  // The field.
  goOn: ['続けて聞く', 'Ask more'],
  askLine: ['この行について聞く', 'Ask about this line'],
  checkingLine: ['手元の差分と確かめています…', 'Comparing the line with the diff here…'],
  notSame: ['この行は手元の差分と合いません。手元が古いか、画面の読み取りがずれています。TUI で取り込み直してください',
    'This line is not the same as in the diff here. The diff here is old, or the screen was not read right. Bring it in again in the TUI'],
  outside: ['差分に入っていない行には聞けません', 'Lines that are not in the diff cannot be asked about'],
  moved: ['手元の差分が新しくなりました。もう一度確かめてください', 'The diff here was brought up to date. Check the line again'],
  diffTooLarge: ['差分が大きすぎて確かめられません。端末の yugao tui で聞いてください', 'The diff is too large to compare. Ask in yugao tui on your terminal'],
  checkRate: ['少し待ってから確かめてください', 'Wait a little before checking again'],
  checkRateFor: ['少し待ってから確かめてください (あと {0} 秒)', 'Wait a little before checking again ({0} s more)'],
  checkFailed: ['行を確かめられませんでした', 'The line could not be compared'],
  ask: ['質問する', 'Ask'],
  sending: ['送っています…', 'Sending…'],
  checking: ['送れたか確かめています', 'Checking whether it was sent'],
  notSent: ['送れていませんでした。文は残してあります', 'It was not sent. Your text is kept'],
  unsure: ['送れたか確かめられませんでした。会話を見てから送り直してください', 'Whether it was sent is not known. Look at the talk before sending again'],
  tooLong: ['長すぎます (16 KiB まで)', 'Too long (up to 16 KiB)'],
  rate: ['少し待ってから送ってください', 'Wait a little before sending'],
  rateFor: ['少し待ってから送ってください (あと {0} 秒)', 'Wait a little before sending ({0} s more)'],
  closed: ['この PR は閉じています (読むだけ)', 'This pull request is closed (only to read)'],
  drafts: ['TUI で下書きを渡してから書いてください', 'Hand your drafts over in the TUI first'],
  notShown: ['agent にまだ見せていないスレッドです。TUI で見せてから書いてください', 'The agent has not been shown this thread. Show it in the TUI first'],
  full: ['この変更の会話は、これ以上増やせません', 'No more can be said on this change'],
  noThread: ['この会話は手元に見つかりません', 'This talk is not found on this computer'],
  sayFailed: ['送れませんでした。文は残してあります', 'It could not be sent. Your text is kept'],
  readFailed: ['会話を読めませんでした', 'The talk could not be read'],

  // The states of the whole panel.
  connecting: ['yugao につないでいます…', 'Connecting to yugao…'],
  reading: ['読んでいます…', 'Reading…'],
  noPR: ['PR のページを開くと、ここに会話が出ます', 'Open a pull request, and its talks show here'],
  reload: ['もう開いているなら、ページを読み込み直してください。', 'If one is open already, reload the page.'],
  lost: ['yugao につながりません', 'yugao is not connected'],
  lostDo: ['端末で yugao chrome install を打つとつながります。', 'Run yugao chrome install on your terminal to connect it.'],
  lostFoot: ['yugao につながりません。端末で yugao chrome install', 'yugao is not connected. Run yugao chrome install on your terminal'],
  versionFoot: ['yugao と拡張の版が違います。yugao chrome install のあと、拡張を読み直してください', 'yugao and the extension are of different versions. Run yugao chrome install, then reload the extension'],
  version: ['yugao と拡張の版が違います', 'yugao and the extension are of different versions'],
  versionDo: ['端末で yugao chrome install を打ち、拡張を読み直してください。', 'Run yugao chrome install on your terminal, then reload the extension.'],
  notRegistered: ['このリポジトリは登録されていません', 'This repository is not registered'],
  notRegisteredDo: ['端末で yugao repos add {0} を打つと使えます。', 'Run yugao repos add {0} on your terminal to use it.'],
  noChange: ['この PR はまだ手元にありません', 'This pull request is not on this computer yet'],
  noChangeDo: ['端末の yugao tui で開くと取り込みます。', 'Open it in yugao tui on your terminal to bring it in.'],
  manyChanges: ['この PR につながる変更が 2 つ以上あります', 'Two changes or more are linked to this pull request'],
  manyChangesDo: ['端末の yugao tui で開いてください。', 'Open it in yugao tui on your terminal.'],
  storeOld: ['手元の記録が、前の版の形です', 'The records here are of an older version'],
  storeOldDo: ['端末の yugao tui で開くと移します。', 'Open them in yugao tui on your terminal to move them on.'],
  storeNew: ['手元の記録が、新しい版の形です', 'The records here are of a newer version'],
  storeNewDo: ['端末で yugao chrome install を打ち、拡張を読み直してください。', 'Run yugao chrome install on your terminal, then reload the extension.'],
  unavailable: ['手元の記録を読めません', 'The records here cannot be read'],
  unavailableDo: ['端末の yugao tui で開けるかを確かめてください。', 'See whether yugao tui opens them on your terminal.'],

  // The icon.
  title: ['yugao', 'yugao'],
  titleNew: ['yugao: 新しい答えのある会話 {0} 件', 'yugao: talks with a new answer: {0}'],
  titleUnread: ['GitHub の画面が変わったようです。アイコンを押すと会話を続けられます', 'GitHub seems to have changed its screen. Press the icon to go on with the talks'],
  titleOff: ['yugao: GitHub のページには出していません', 'yugao: hidden on GitHub’s pages'],
};

const LANG = chrome.i18n.getUILanguage().startsWith('ja') ? 0 : 1;

const say = (key, ...values) => WORDS[key][LANG].replace(/\{(\d)\}/g, (_, i) => String(values[i]));
