import { createHash } from 'node:crypto'
import { readFileSync } from 'node:fs'
import { svelte } from '@sveltejs/vite-plugin-svelte'
import { defineConfig, type Plugin } from 'vite'

const PUBLIC = ['theme.js', 'manifest.webmanifest', 'icon.svg', 'icon-192.png', 'icon-512.png']

/** Writes sw.js with the list of files to keep offline and a version that changes with any of them. */
function serviceWorker(): Plugin {
  return {
    name: 'service-worker',
    apply: 'build',
    generateBundle(_, bundle) {
      const hash = createHash('sha256')
      for (const f of PUBLIC) hash.update(readFileSync(`public/${f}`))
      const source = readFileSync('src/sw.js', 'utf8')
      hash.update(source).update(readFileSync('index.html'))
      const files = Object.keys(bundle).filter((f) => f.startsWith('assets/')).sort()
      hash.update(files.join())
      this.emitFile({
        type: 'asset',
        fileName: 'sw.js',
        source: source
          .replace('__VERSION__', hash.digest('hex').slice(0, 12))
          .replace('__SHELL__', ['/', ...PUBLIC.map((f) => '/' + f), ...files.map((f) => '/' + f)].join()),
      })
    },
  }
}

export default defineConfig({
  plugins: [svelte(), serviceWorker()],
  build: { target: 'es2022', modulePreload: false, assetsInlineLimit: 0, reportCompressedSize: false },
  server: { proxy: { '/api': 'http://localhost:8080' } },
  test: { include: ['src/**/*.test.ts'] },
} as Parameters<typeof defineConfig>[0])
