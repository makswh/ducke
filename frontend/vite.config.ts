import {defineConfig} from 'vite'
import {svelte} from '@sveltejs/vite-plugin-svelte'
import tailwindcss from '@tailwindcss/vite'

// https://vitejs.dev/config/
export default defineConfig({
  plugins: [
    tailwindcss(),
    svelte()
  ],
  build: {
    chunkSizeWarningLimit: 700,
    rollupOptions: {
      output: {
        manualChunks(id) {
          if (id.includes('node_modules')) {
            if (id.includes('hls.js')) return 'vendor-hls';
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
