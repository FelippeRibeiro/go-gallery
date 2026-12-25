import path from 'path'
import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'

// Bibliotecas em arquivos separados do código do app: mudam pouco e continuam no
// cache do navegador entre deploys. O dnd-kit só é usado na edição de álbuns e fica
// fora do carregamento inicial. "comum" junta os módulos pequenos usados por quase
// todas as páginas, que sozinhos virariam dezenas de arquivos de menos de 1 kB.
const chunks: [string, RegExp][] = [
  ['react', /[\\/]node_modules[\\/](react|react-dom|react-router|react-router-dom|@remix-run|scheduler)[\\/]/],
  ['dnd', /[\\/]node_modules[\\/]@dnd-kit[\\/]/],
  ['icons', /[\\/]node_modules[\\/]lucide-react[\\/]/],
  ['comum', /[\\/]src[\\/](api|lib|components[\\/]ui)[\\/]/],
]

export default defineConfig({
  plugins: [react()],
  resolve: {
    alias: {
      '@': path.resolve(__dirname, './src'),
    },
  },
  build: {
    outDir: '../public',
    emptyOutDir: true,
    rollupOptions: {
      output: {
        manualChunks: (id) => chunks.find(([, padrao]) => padrao.test(id))?.[0],
      },
    },
  },
  server: {
    port: 5173,
    proxy: {
      '/api': 'http://localhost:8080',
      '/ws': { target: 'ws://localhost:8080', ws: true },
    },
  },
})
