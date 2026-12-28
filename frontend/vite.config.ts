import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'
export default defineConfig({
  plugins: [
    // 由 Wails 从 public 提供根路径资源，避免在 Windows 上把 /mark.svg 解析为文件导入。
    vue({ template: { transformAssetUrls: { includeAbsolute: false } } }),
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
