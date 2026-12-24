// What only a browser does: the keys of the search, and the cheat sheet following it. The
// site that npm run build made is served from here; nothing else is asked for.
import assert from 'node:assert/strict'
import fs from 'node:fs'
import http from 'node:http'
import path from 'node:path'
import { after, before, test } from 'node:test'
import { chromium } from 'playwright-core'
import { base, siteDir } from '../lib/docs.mjs'

const dist = path.join(siteDir, '.vitepress/dist')
const types = { '.html': 'text/html', '.js': 'text/javascript', '.css': 'text/css', '.png': 'image/png', '.gif': 'image/gif', '.json': 'application/json' }
const server = http.createServer((req, res) => {
  const p = decodeURIComponent(new URL(req.url, 'http://x').pathname).slice(base.length)
  const f = [p, p + '.html', path.join(p, 'index.html')].map((x) => path.join(dist, x)).find((x) => x.startsWith(dist) && fs.statSync(x, { throwIfNoEntry: false })?.isFile())
  res.writeHead(f ? 200 : 404, { 'content-type': types[path.extname(f ?? '')] ?? 'application/octet-stream' })
  res.end(f && fs.readFileSync(f))
})

let browser, context, page, origin
const wrong = []
before(async () => {
  await new Promise((ok) => server.listen(0, '127.0.0.1', ok))
  origin = `http://127.0.0.1:${server.address().port}`
  browser = await chromium.launch({ executablePath: process.env.YUGAO_CHROME_PATH || undefined })
  context = await browser.newContext({ viewport: { width: 1280, height: 800 }, colorScheme: 'light' })
  page = await context.newPage()
  page.setDefaultTimeout(10_000)
  page.on('pageerror', (e) => wrong.push(e.message))
  page.on('request', (r) => {
    if (!r.url().startsWith(origin) && !r.url().startsWith('data:')) wrong.push('asks ' + r.url())
  })
})
after(async () => {
  await browser?.close()
  server.close()
})

const open = (p) => page.goto(origin + base + p, { waitUntil: 'networkidle' })
async function searchFor(q) {
  await page.keyboard.press('Control+k')
  await page.locator('.search-box input').fill(q)
  await page.locator('.search-box [aria-selected=true]').waitFor()
  await page.keyboard.press('Enter')
  await page.locator('.search-box').waitFor({ state: 'detached' })
}
const filterIs = (q) => page.waitForFunction((q) => document.querySelector('#key-filter')?.value === q, q)
const row = (key) => page.locator('.vp-doc td code', { hasText: new RegExp(`^${key}$`) }).first()

test('/ opens the search, enter goes to the first, esc closes with words in it', async () => {
  await open('')
  await page.keyboard.press('/')
  await page.locator('.search-box input').fill('ログインできない')
  await page.locator('.search-box [aria-selected=true]').waitFor()
  await page.keyboard.press('Enter')
  await page.waitForURL(/\/guide\/trouble#/)
  await page.locator('.search-box').waitFor({ state: 'detached' })
  await page.keyboard.press('/')
  await page.locator('.search-box input').fill('マージ')
  await page.keyboard.press('Escape')
  await page.locator('.search-box').waitFor({ state: 'detached' })
})

test('a second key searched for on the cheat sheet, and going back', async () => {
  await open('guide/keys')
  await searchFor('ctrl+s')
  await filterIs('ctrl+s')
  await searchFor('T')
  await filterIs('T')
  await row('T').waitFor({ state: 'visible' })
  await page.goBack()
  await filterIs('ctrl+s')
  await row('T').waitFor({ state: 'hidden' })
})

test('a heading the filter hides is shown when it is chosen', async () => {
  await open('guide/keys?q=ctrl%2Bs')
  await filterIs('ctrl+s')
  await page.locator('.VPDocAsideOutline a', { hasText: /^merge$/ }).click()
  await page.locator('.vp-doc h2#merge').waitFor({ state: 'visible' })
  await filterIs('')
})

test('a picture is made larger with the keyboard', async () => {
  await open('guide/start')
  await page.locator('.vp-doc img[role=button]').first().focus()
  await page.keyboard.press('Enter')
  await page.locator('dialog.big-picture[open] img').waitFor()
  await page.keyboard.press('Escape')
  await page.locator('dialog.big-picture[open]').waitFor({ state: 'detached' })
})

test('nothing went wrong, nothing was asked of another site, and no cookie was put', async () => {
  assert.deepEqual(wrong, [])
  assert.deepEqual(await context.cookies(), [])
})
