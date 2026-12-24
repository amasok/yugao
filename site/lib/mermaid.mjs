// Draws a mermaid block of the documents as two SVG pictures (light and dark) when the site
// is made, so that a page needs no mermaid in the browser.
import { renderMermaidSVG } from 'beautiful-mermaid'

const colors = {
  light: { bg: '#ffffff', fg: '#201d33', line: '#625d78', accent: '#5a47c4', muted: '#4d4863', surface: '#f7f5fb', border: '#b9b2d6' },
  dark: { bg: '#17152a', fg: '#ebe8f7', line: '#aaa4c6', accent: '#b9a7ff', muted: '#c4bfdb', surface: '#1f1c36', border: '#5a5384' },
}
const font = "system-ui, -apple-system, 'Hiragino Sans', 'Noto Sans JP', sans-serif"

/** The SVG of a mermaid source, asking nothing of the network. */
export function draw(source, theme) {
  const c = colors[theme]
  const svg = renderMermaidSVG(source.replace(/<br\s*\/?>/g, '<br>'), { ...c, font })
    .replace(/@import url\([^)]*\);?/g, '')
    // It puts the whole list between quotes, which makes it no list.
    .replace(/font-family:[^;}]*/g, (f) => (f.includes('system-ui') ? `font-family: ${font}` : f))
    // The words on a line are read over it.
    .replace('</style>', `text { paint-order: stroke; stroke: ${c.bg}; stroke-width: 3px; stroke-linejoin: round }</style>`)
  const outside = svg.match(/(?:url\(|href=)["']?https?:[^"')]*/)
  if (outside) throw new Error(`the picture of a mermaid block asks the network: ${outside[0]}`)
  return widen(svg)
}

/** Makes the picture as wide as its words: a long message goes past the last line of a sequence. */
function widen(svg) {
  let [, w, h] = svg.match(/viewBox="0 0 ([\d.]+) ([\d.]+)"/).map(Number)
  let left = 0
  let right = w
  for (const [, x, size, said] of svg.matchAll(/<text x="([\d.]+)"[^>]*?font-size="([\d.]+)"[^>]*?text-anchor="middle"[^>]*>([^<]*)</g)) {
    const wide = [...said].reduce((n, c) => n + (c.codePointAt(0) > 0x2e7f ? 1 : 0.6), 0) * size
    left = Math.min(left, x - wide / 2 - 8)
    right = Math.max(right, +x + wide / 2 + 8)
  }
  left = Math.floor(left)
  w = Math.ceil(right - left)
  return svg.replace(/viewBox="[^"]*" width="[^"]*" height="[^"]*"/, `viewBox="${left} 0 ${w} ${h}" width="${w}" height="${h}"`)
}

/** What the block says, for those who do not see the picture. */
export function words(source) {
  const said = []
  for (const line of source.split('\n')) {
    const message = line.match(/^\s*\w+\s*-[-.]*>+\s*\w+\s*:\s*(.+)$/)
    if (message) said.push(message[1])
    else for (const m of line.matchAll(/[[({|]+"?([^\])}|"]+)"?[\])}|]+/g)) said.push(m[1])
  }
  return said.map((s) => s.replace(/<br\s*\/?>/g, ' ').trim()).join(' / ')
}

const escape = (s) => s.replace(/&/g, '&amp;').replace(/"/g, '&quot;').replace(/</g, '&lt;')

export function figure(source, lang) {
  const alt = escape((lang === 'en' ? 'Diagram: ' : '図: ') + words(source))
  const img = (theme) => {
    const svg = draw(source, theme)
    const [, w, h] = svg.match(/viewBox="[-\d]+ 0 ([\d.]+) ([\d.]+)"/)
    const uri = 'data:image/svg+xml;base64,' + Buffer.from(svg).toString('base64')
    return `<img class="only-${theme}" src="${uri}" alt="${alt}" width="${Math.round(w)}" height="${Math.round(h)}" style="min-width: ${Math.round(w * 0.8)}px">`
  }
  return `<div class="mermaid-figure" tabindex="0">${img('light')}${img('dark')}</div>\n`
}
