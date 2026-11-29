// Builds the FreeSewing pattern editor into an offline app folder.
//
//   node build.mjs <outdir>
//
// Writes index.html, main.js, export-worker.js and main.css to <outdir>.
// Run `npm ci` in this folder first.
import { execFileSync } from 'node:child_process'
import { copyFileSync, mkdirSync, readFileSync, statSync } from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { build } from 'esbuild'

const here = path.dirname(fileURLToPath(import.meta.url))
const fromHere = (...parts) => path.join(here, ...parts)

const outdir = process.argv[2]
if (!outdir) {
  console.error('usage: node build.mjs <outdir>')
  process.exit(2)
}
mkdirSync(outdir, { recursive: true })

// The design picker shows example photos from cdn.freesewing.eu unless its
// "Show Line Drawings" toggle is on. Offline those photos never load, so the
// picker always shows the bundled line drawings and the toggle is removed.
// Each patch must match exactly, so a new @freesewing/react fails the build
// here instead of quietly fetching photos again.
const collectionModule = /@freesewing[\\/]react[\\/]components[\\/]Collection[\\/]index\.mjs$/
const photoToggle =
  /<button\s+className="[^"]*"\s+onClick=\{\(\) => updateFilter\('ld', !filter\.ld\)\}\s*>[\s\S]*?<\/button>/g

function patch(source, pattern, replacement, want, what) {
  const found = typeof pattern === 'string' ? source.split(pattern).length - 1 : (source.match(pattern) || []).length
  if (found !== want) {
    throw new Error(`Collection patch "${what}": found ${found} matches, want ${want}`)
  }
  return typeof pattern === 'string' ? source.replaceAll(pattern, replacement) : source.replace(pattern, replacement)
}

const lineDrawingsOnly = {
  name: 'line-drawings-only',
  setup(b) {
    b.onLoad({ filter: collectionModule }, (args) => {
      let source = readFileSync(args.path, 'utf8')
      source = patch(source, 'lineDrawing={filter.ld ? true : false}', 'lineDrawing', 1, 'always line drawings')
      source = patch(source, photoToggle, '', 2, 'remove the photo toggle')
      return { contents: source, loader: 'jsx' }
    })
  },
}

const common = {
  absWorkingDir: here,
  bundle: true,
  format: 'esm',
  minify: true,
  logLevel: 'warning',
  jsx: 'automatic',
  loader: { '.js': 'jsx', '.mjs': 'jsx' },
  define: { 'process.env.NODE_ENV': '"production"' },
  // The react package imports two Docusaurus modules; small stand-ins replace them.
  alias: {
    '@docusaurus/theme-common': fromHere('src/shims/theme-common.js'),
    '@theme/Admonition': fromHere('src/shims/admonition.js'),
  },
  plugins: [lineDrawingsOnly],
}

await build({ ...common, entryPoints: [fromHere('src/main.jsx')], outfile: path.join(outdir, 'main.js') })

// The editor starts its PDF export worker with
// new URL('./export-worker.js', import.meta.url), so it sits next to main.js.
await build({
  ...common,
  entryPoints: [fromHere('node_modules/@freesewing/react/components/Editor/lib/export/export-worker.js')],
  outfile: path.join(outdir, 'export-worker.js'),
})

execFileSync(
  process.execPath,
  [
    fromHere('node_modules/@tailwindcss/cli/dist/index.mjs'),
    '--input', fromHere('css/custom.css'),
    '--output', path.join(outdir, 'main.css'),
    '--minify',
  ],
  { cwd: here, stdio: 'inherit' }
)

copyFileSync(fromHere('index.html'), path.join(outdir, 'index.html'))

for (const name of ['index.html', 'main.js', 'export-worker.js', 'main.css']) {
  const size = statSync(path.join(outdir, name)).size
  console.log(`${name}\t${(size / 1024).toFixed(0)} KB`)
}
