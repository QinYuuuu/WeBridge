// Commit the generated assets so a Go-only build also works offline.
import { build } from 'esbuild'
import { readFile, writeFile } from 'node:fs/promises'
import { fileURLToPath } from 'node:url'

const entry = import.meta.resolve('@novnc/novnc')
const root = new URL('../', entry)
const pkg = JSON.parse(await readFile(new URL('package.json', root)))
const source = 'https://github.com/novnc/noVNC/tree/v' + pkg.version
await build({
  entryPoints: [fileURLToPath(entry)],
  bundle: true,
  format: 'esm',
  minify: true,
  banner: { js: '/*! noVNC ' + pkg.version + ' | ' + source + ' | See novnc-LICENSE.txt */' },
  outfile: fileURLToPath(new URL('./vendor/novnc.js', import.meta.url)),
})
const notices = [
  'LICENSE.txt',
  'AUTHORS',
  'docs/LICENSE.MPL-2.0',
  'docs/LICENSE.BSD-2-Clause',
  'docs/LICENSE.BSD-3-Clause',
  'vendor/pako/LICENSE',
]
const texts = await Promise.all(notices.map((file) => readFile(new URL(file, root), 'utf8')))
const license = [source, ...texts].map((v) => v.trimEnd()).join('\n\n')
await writeFile(new URL('./vendor/novnc-LICENSE.txt', import.meta.url), license.replace(/[ \t]+$/gm, '') + '\n')
