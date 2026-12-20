import { cpSync, mkdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { basename, dirname, join, relative } from 'node:path'
import { Marked } from 'marked'
import { decode } from './assets/audio.js'

process.chdir(import.meta.dirname)
const repo = 'https://github.com/kefniark/paku'
const pages = [
  ['', 'Overview', 'index.md'],
  ['performance', 'Performance', 'performance.md'],
  ['quality', 'Quality', 'quality.md'],
  ['specification', 'File specification', '../conformance/format.md'],
  ['decoders', 'Decoders', '../decoders/README.md'],
  ['benchmark', 'Benchmark', 'benchmark.md'],
]

const read = (file) => readFileSync(file, 'utf8')
const template = (file, data) => read(file).replace(/{{(\w+)}}/g, (_, key) => data[key])
const escape = (text) => text.replaceAll('&', '&amp;').replaceAll('"', '&quot;').replaceAll('<', '&lt;')
const slug = (text) =>
  text
    .toLowerCase()
    .replaceAll('#', '-sharp')
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/-$/, '')

rmSync('dist', { recursive: true, force: true })
cpSync('assets', 'dist/assets', { recursive: true })
for (const name of ['paku.svg', 'codec-map.svg']) cpSync('../branding/' + name, 'dist/assets/' + name)
for (const font of ['dm-sans', 'outfit']) {
  const base = 'node_modules/@fontsource-variable/' + font
  cpSync(`${base}/files/${font}-latin-wght-normal.woff2`, `dist/assets/${font}.woff2`)
  cpSync(base + '/LICENSE', `dist/assets/${font}-license.txt`)
}
cpSync('../LICENSE', 'dist/assets/paku.wasm.LICENSE.txt')
cpSync('../decoders/zig/zig-out/bin/paku.wasm', 'dist/assets/paku.wasm')
const { samples, rate } = await decode(
  readFileSync('dist/assets/paku.wasm'),
  readFileSync('assets/theme.paku'),
)
const seconds = samples.length / rate

// The overview uses Markdown horizontal rules to separate the hero, metrics and guide.
function overview(md, source) {
  const [intro, stats, guide] = source.split('\n---\n').map((part) => md.parse(part))
  const wave = Array.from({ length: 72 }, (_, i) => {
    const block = samples.subarray((i * samples.length) / 72, ((i + 1) * samples.length) / 72)
    const rms = Math.sqrt(block.reduce((sum, x) => sum + x * x, 0) / block.length)
    const h = Math.max(2, Math.min(18, Math.round(rms / 480)))
    return `M${i * 5 + 2} ${20 - h}v${h * 2}`
  }).join('')
  return template('home.html', {
    intro,
    stats,
    guide,
    wave,
    seconds,
    duration: '0:' + String(seconds).padStart(2, '0'),
  })
}

for (const [id, name, file] of pages) {
  const root = id ? '../' : './'
  const url = (page) => root + (page ? page + '/' : '')
  const sections = []
  const md = new Marked({
    renderer: {
      heading({ tokens, text, depth }) {
        if (depth === 1 && id) return `<h1>${name}</h1>`
        const anchor = slug(text)
        if (depth === 2) sections.push(`<a href="#${anchor}">${escape(text)}</a>`)
        return `<h${depth} id="${anchor}">${this.parser.parseInline(tokens)}</h${depth}>`
      },
    },
    walkTokens(token) {
      if (token.type === 'image') token.href = root + 'assets/' + basename(token.href)
      if (token.type !== 'link' || /^(https?:|#)/.test(token.href)) return
      const [path, hash] = token.href.split('#')
      const target = relative('.', join(dirname(file), path)).replaceAll('\\', '/')
      const page = pages.find(([, , source]) => target === source)
      if (page) token.href = url(page[0]) + (hash ? '#' + hash : '')
      else {
        const repoPath = relative('..', target).replaceAll('\\', '/')
        token.href = `${repo}/${repoPath.includes('.') ? 'blob' : 'tree'}/main/${repoPath}`
      }
    },
  })
  const source = read(file)
  const body = id ? md.parse(source) : overview(md, source)
  const content = id
    ? `<div class="wrap docs">
    <article>${body.replaceAll('<table>', '<div class="table"><table>').replaceAll('</table>', '</table></div>')}</article>
    <aside><nav aria-label="On this page"><b>On this page</b>${sections.join('')}</nav></aside>
    </div>`
    : body
  const nav = pages
    .map(
      ([page, label]) =>
        `<a href="${url(page)}"${page === id ? ' aria-current="page"' : ''}>${label}</a>`,
    )
    .join('')
  const title = id ? name + ' · Paku' : 'Paku · A tiny audio codec for games'
  const description = body
    .match(/<p>([\s\S]*?)<\/p>/)[1]
    .replace(/<[^>]*>|\n/g, (s) => (s === '\n' ? ' ' : ''))
  const html = template('layout.html', {
    root,
    title,
    nav,
    repo,
    content,
    description: escape(description),
  })
  mkdirSync(join('dist', id), { recursive: true })
  writeFileSync(join('dist', id, 'index.html'), html)
}
console.log(`Built ${pages.length} pages in site/dist`)
