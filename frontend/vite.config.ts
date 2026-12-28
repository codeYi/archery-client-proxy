import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'
export default defineConfig({
  plugins: [
    vue(),
    {
      name: 'release-csp',
      apply: 'build',
      transformIndexHtml(html) {
        return html.replace(' ws://127.0.0.1:* ws://localhost:*', '')
      },
    },
  ],
  build: { target: 'es2022', chunkSizeWarningLimit: 3500 },
  worker: { format: 'es' },
})
