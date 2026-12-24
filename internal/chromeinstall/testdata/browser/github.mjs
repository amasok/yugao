// GitHub's screen of a pull request's diff, made up: the classic one (not signed in, /files)
// and the new one (signed in), each in one column and in two. The forms are those seen in the
// real ones on 2026-12-24 (design-page.md 2.1・2.4); the words are ours, and the names GitHub's
// build makes are other ones for every element (the classes `x-…`).
//
// The URL's query chooses: ui=new, split=1, dark=1, marks=none (GitHub changed them).
import { createHash } from 'node:crypto';

export const hashOf = path => createHash('sha256').update(path).digest('hex');

// Every row: [kind, the number before, the number after, the text]. kind: ' ', '-' or '+' of
// the diff; '~' a line of the file GitHub was asked to show around it; '@' a hunk's heading;
// '#' a comment's row.
export const FILES = [
  ['filter.go', [
    ['@', 0, 0, '@@ -9,6 +9,7 @@ package tasknote'],
    [' ', 9, 9, ''],
    [' ', 10, 10, '// match は名前に q を含むか'],
    [' ', 11, 11, ''],
    [' ', 12, 12, 'func match(t Task, q string) bool {'],
    ['-', 13, 0, '\treturn strings.Contains(t.Name, q)'],
    ['+', 0, 13, '\tn := strings.ToLower(t.Name)'],
    ['+', 0, 14, '\treturn strings.Contains(n, strings.ToLower(q))'],
    ['#', 0, 0, 'ここは EqualFold ではだめですか'],
    [' ', 14, 15, '}'],
    ['~', 15, 16, ''],
    ['~', 16, 17, '// 広げた行'],
  ]],
  ['filter_test.go', [
    ['@', 0, 0, '@@ -30,2 +30,8 @@'],
    [' ', 30, 30, 'func TestMatch(t *testing.T) {'],
    ['+', 0, 31, '\tif !match(Task{Name: "Milk"}, "milk") {'],
    ['+', 0, 32, '\t\tt.Error("<b>大文字と小文字を区別している</b>")'],
    ['+', 0, 33, '\t}'],
    ['+', 0, 34, '\t}'],
    ['+', 0, 35, '\t}'],
    ['+', 0, 36, '\t}'],
    [' ', 31, 37, '}'],
  ]],
];

// check is the comparison of the host (design-page.md 2.3), on the diff files.
export function check(files, { hash, side, line, rows }) {
  const file = files.find(([path]) => hashOf(path) === hash);
  if (!file) return { refused: 'path' };
  const here = new Map(file[1].filter(([k]) => k === ' ' || k === (side === 'L' ? '-' : '+')).map(r => [side === 'L' ? r[1] : r[2], r[3]]));
  if (!here.has(line)) return { refused: 'outside' };
  for (const r of rows) {
    const text = here.get(r.line);
    if (text !== undefined && (r.side !== side || !(r.cut ? text.startsWith(r.text) : text === r.text))) return { refused: 'text' };
  }
  const has = n => rows.some(r => r.line === n);
  if (!has(line) || [line - 1, line + 1].some(n => here.has(n) && !has(n))) return { refused: 'near' };
  return { path: file[0], head_oid: 'c'.repeat(40) };
}

const esc = s => s.replaceAll('&', '&amp;').replaceAll('<', '&lt;').replaceAll('"', '&quot;');
let built = 0;
const made = () => `x-${(++built * 7919).toString(36)}`;
// The colors of the code cut its text into elements.
const colored = s => esc(s).replace(/\b(func|return|if)\b/g, w => `<span class="${made()}">${w}</span>`);

function classic(hash, [kind, l, r, text], split, marks) {
  const color = { '-': 'deletion', '+': 'addition' }[kind] ?? 'context', wide = split ? 4 : 3;
  const id = (side, n) => marks ? `id="diff-${hash}${side}${n}"` : '';
  const num = (side, n) => n ? `<td ${id(side, n)} data-line-number="${n}" class="blob-num blob-num-${color} js-linkable-line-number"></td>`
    : `<td class="blob-num blob-num-${color} empty-cell"></td>`;
  const code = side => `<td class="blob-code blob-code-${color} js-file-line" ${side}><button class="add-line-comment" type="button">+</button><span class="blob-code-inner blob-code-marker" data-code-marker="${kind === '~' ? ' ' : kind}">${text ? colored(text) : '<br>'}</span></td>`;
  if (kind === '@') return `<tr class="js-expandable-line"><td class="blob-num blob-num-expandable" colspan="${wide - 1}"><a href="#">↕</a></td><td class="blob-code blob-code-inner blob-code-hunk">${esc(text)}</td></tr>`;
  if (kind === '#') return `<tr class="inline-comments"><td class="line-comments" colspan="${wide}"><p>${esc(text)}</p></td></tr>`;
  if (!split) return `<tr>${num('L', l)}${num('R', r)}${code('')}</tr>`;
  const half = (side, n) => n ? num(side, n) + code(`data-split-side="${side === 'L' ? 'left' : 'right'}"`)
    : '<td class="blob-num empty-cell"></td><td class="blob-code blob-code-empty empty-cell"></td>';
  return `<tr>${half('L', l)}${half('R', r)}</tr>`;
}

function modern(hash, [kind, l, r, text], split, marks) {
  const wide = split ? 4 : 3, sideOf = side => side === 'L' ? 'left' : 'right';
  if (kind === '@') return `<tr class="${made()}"><td colspan="${wide}" class="${made()}"><button>↕</button><code>${esc(text)}</code></td></tr>`;
  if (kind === '#') return `<tr class="${made()}"><td colspan="${wide}"><p>${esc(text)}</p></td></tr>`;
  const empty = `<td class="${made()}" data-diff-cell="empty"></td>`;
  const num = (side, n) => n ? `<td class="${made()}" data-line-number="${n}" data-diff-side="${sideOf(side)}"><code>${n}</code></td>` : empty;
  // An unchanged line's mark is the right side's, in both columns.
  const mark = marks ? `data-line-anchor="diff-${hash}${r ? `R${r}` : `L${l}`}"` : '';
  const code = (side, n) => `<td class="${made()}" ${mark} data-diff-side="${sideOf(side)}" data-line-number="${n}"><button aria-label="Add comment">+</button><code class="${made()}"><span class="${made()}">${'+-'.includes(kind) ? kind : ''}</span><div class="${made()}">${text ? colored(text) : '<br>'}</div></code></td>`;
  if (!split) return `<tr class="${made()}">${num('L', l)}${num('R', r)}${code(r ? 'R' : 'L', r || l)}</tr>`;
  const half = (side, n) => n ? num(side, n) + code(side, n) : empty + empty;
  return `<tr class="${made()}">${half('L', l)}${half('R', r)}</tr>`;
}

export const CSP = "default-src 'none'; base-uri 'self'; connect-src 'self'; img-src 'self' data:; script-src github.githubassets.com; style-src 'unsafe-inline' github.githubassets.com; frame-src viewscreen.githubusercontent.com notebooks.githubusercontent.com";

export function diffPage(url, files = FILES) {
  const q = new URL(url).searchParams, split = q.get('split') === '1', dark = q.get('dark') === '1';
  const draw = q.get('ui') === 'new' ? modern : classic;
  const line = dark ? '#3d444d' : '#d1d9e0';
  const body = files.map(([path, rows]) => {
    const hash = hashOf(path);
    return `<div id="diff-${hash}" class="file"><div class="head">⌄ <b>${esc(path)}</b></div><table><tbody>
${rows.map(r => draw(hash, r, split, q.get('marks') !== 'none')).join('\n')}</tbody></table></div>`;
  }).join('\n');
  return `<!doctype html><html lang="en"><head><meta charset="utf-8"><title>絞り込みで大文字と小文字を区別しない</title><style>
    body { font: 14px/1.5 sans-serif; margin: 0; padding: 20px 28px; background: ${dark ? '#0d1117' : '#fff'}; color: ${dark ? '#f0f6fc' : '#1f2328'}; --borderColor-default: ${line}; }
    h1 { font-size: 24px; font-weight: 600; margin: 0 0 16px; } h1 span { color: #59636e; font-weight: 400; }
    .file { border: 1px solid ${line}; border-radius: 6px; margin-bottom: 16px; overflow: hidden; }
    .head { padding: 8px 14px; background: ${dark ? '#151b23' : '#f6f8fa'}; border-bottom: 1px solid ${line}; font: 13px monospace; }
    table { width: 100%; border-collapse: collapse; } code { font: inherit; } code > div { display: inline; } td { padding: 0 10px 0 22px; font: 12.5px/22px ui-monospace, monospace; white-space: pre-wrap; vertical-align: top; }
    td.blob-num, td:not([data-line-anchor])[data-line-number], td[data-diff-cell=empty] { width: 44px; min-width: 44px; padding: 0 8px; text-align: right; color: #59636e; }
    td.blob-num::before { content: attr(data-line-number); } td button { float: left; width: 16px; margin-left: -18px; opacity: 0; }
    p { font: 14px/1.5 sans-serif; padding: 8px 40px; margin: 0; }
    .blob-code-addition { background: ${dark ? '#12261e' : '#dafbe1'}; } .blob-code-deletion { background: ${dark ? '#25171c' : '#ffebe9'}; }
    .blob-code-marker::before { content: attr(data-code-marker) ' '; }
    </style></head><body><h1>絞り込みで大文字と小文字を区別しない <span>#42</span></h1><main>${body}</main></body></html>`;
}
