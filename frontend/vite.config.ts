import { defineConfig } from 'vite'
import { svelte } from '@sveltejs/vite-plugin-svelte'
import tailwindcss from '@tailwindcss/vite'
import wails from '@wailsio/runtime/plugins/vite'
import { sveltePhosphorOptimize } from 'phosphor-svelte/vite'
import fs from 'node:fs'
import path from 'node:path'

function resolveAppVersion(): string {
  try {
    const appGo = fs.readFileSync(path.resolve(__dirname, '../app.go'), 'utf-8')
    const match = appGo.match(/const\s+AppVersion\s*=\s*"([^"]+)"/)
    if (match?.[1]) return match[1].replace(/^v/i, '')
  } catch {}
  try {
    const pkg = JSON.parse(fs.readFileSync(path.resolve(__dirname, './package.json'), 'utf-8'))
    if (pkg?.version) return String(pkg.version).replace(/^v/i, '')
  } catch {}
  return ''
}

// https://vitejs.dev/config/
export default defineConfig({
  define: {
    __APP_VERSION__: JSON.stringify(resolveAppVersion())
  },
  server: {
    host: '127.0.0.1',
    port: Number(process.env.WAILS_VITE_PORT) || 9245,
    strictPort: true,
    headers: {
      'Cache-Control': 'no-store'
    }
  },
  resolve: {
    dedupe: ['svelte']
  },
  optimizeDeps: {
    exclude: ['phosphor-svelte']
  },
  plugins: [
    tailwindcss(),
    svelte(),
    sveltePhosphorOptimize(),
    wails('./bindings')
  ],
  build: {
    chunkSizeWarningLimit: 700,
    rollupOptions: {
      output: {
        manualChunks(id) {
          if (id.includes('node_modules')) {
            if (id.includes('hls.js')) return 'vendor-hls';
            if (id.includes('lottie-web') || id.includes('fflate')) return 'vendor-lottie';
            if (id.includes('phosphor-svelte') || id.includes('lucide-svelte')) return 'vendor-icons';
            if (id.includes('svelte')) return 'vendor-svelte';
          }
          if (id.includes('/components/bigpicture/') || id.includes('\\components\\bigpicture\\')) {
            return 'ui-bigpicture';
          }
        }
      }
    }
  }
})
