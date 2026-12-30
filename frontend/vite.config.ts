import { execFileSync } from 'node:child_process'
import { defineConfig } from 'vite'

const target = process.env.PILOT_API || 'http://127.0.0.1:8090'
function releaseTag() {
  const valid = /^v\d+\.\d+\.\d+$/
  if (
    process.env.GITHUB_REF_TYPE === 'tag' &&
    valid.test(process.env.GITHUB_REF_NAME)
  )
    return process.env.GITHUB_REF_NAME
  try {
    const tags = execFileSync(
      'git',
      ['tag', '--points-at', 'HEAD', '--sort=-version:refname'],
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

export default defineConfig(({ command, mode }) => ({
  define: {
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
