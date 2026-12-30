import { execFileSync } from 'node:child_process'
import { defineConfig } from 'vite'

const target = process.env.PILOT_API || 'http://127.0.0.1:8090'
function releaseTag(merged = false) {
  const valid = /^v\d+\.\d+\.\d+$/
  if (
    process.env.GITHUB_REF_TYPE === 'tag' &&
    valid.test(process.env.GITHUB_REF_NAME)
  )
    return process.env.GITHUB_REF_NAME
  try {
    const tags = execFileSync(
      'git',
      [
        'tag',
        merged ? '--merged' : '--points-at',
        'HEAD',
        '--sort=-version:refname',
      ],
      {
        cwd: import.meta.dirname,
        encoding: 'utf8',
        stdio: ['ignore', 'pipe', 'ignore'],
      },
    )
    return tags.split('\n').find((tag) => valid.test(tag)) ?? null
  } catch {
    // Source archives can be built without Git metadata.
    return null
  }
}

// The embedded web build also controls registration of the temporary Go route.
const legacy = /^v0\.[01]\./.test(releaseTag(true) ?? '')

export default defineConfig(({ command, mode }) => ({
  plugins: legacy
    ? [
        {
          name: 'pilot-old-import',
          generateBundle() {
            this.emitFile({
              type: 'asset',
              fileName: 'pilot-old-import',
              source: '1',
            })
          },
        },
      ]
    : [],
  define: {
    __PILOT_OLD_IMPORT__: legacy,
    __PILOT_VERSION__: JSON.stringify(
      command === 'build' && mode !== 'development' ? releaseTag() : null,
    ),
  },
  build: {
    rollupOptions: {
      output: { manualChunks: { select: ['@radix-ui/react-select'] } },
    },
  },
  server: {
    proxy: {
      '/api/console/': { target, ws: true },
      '/api': { target, changeOrigin: true },
    },
  },
}))
