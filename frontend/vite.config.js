import { assistantServer } from './assistant-server.js'
import { defineConfig } from 'vite'
const target = process.env.PILOT_API
export default defineConfig(({ command }) => {
  const demo = process.env.PILOT_DEMO === '1' || (command === 'serve' && !target)
  const model = demo && command === 'serve' && process.env.PILOT_OLLAMA_MODEL
  return {
    // Keep the downloadable demo self-contained.
    build:
      process.env.PILOT_DEMO === '1'
        ? {}
        : {
            rollupOptions: {
              output: { manualChunks: { select: ['@radix-ui/react-select'] } },
            },
          },
    plugins: model ? [assistantServer(model)] : [],
    define: {
      __DEMO__: JSON.stringify(demo),
      __ASSISTANT__: JSON.stringify(
        demo
          ? model
            ? 'local'
            : 'demo'
          : process.env.PILOT_AI_ENABLED === '1'
            ? 'server'
            : 'off',
      ),
    },
    server: {
      proxy: {
        '/api/console/': {
          target: target || 'http://127.0.0.1:8090',
          ws: true,
        },
        '/api': {
          target: target || 'http://127.0.0.1:8090',
          changeOrigin: true,
        },
      },
    },
  }
})
