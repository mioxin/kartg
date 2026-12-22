import { defineConfig, loadEnv } from 'vite'
import react from '@vitejs/plugin-react'
import path from 'path'
import { spawnSync } from 'node:child_process'

export default defineConfig(({ mode }) => {
  // Загружаем .env из корня проекта, а не из web/
  const root = path.resolve(__dirname, '..')
  const env = loadEnv(mode, root, '')

  const version = env.VITE_APP_VERSION || spawnSync('make', ['-s', 'version'], {
    cwd: root,
    encoding: 'utf8',
  }).stdout?.trim() || 'dev'

  const httpPort = env.HTTP_PORT || '8080'
  const devPort = parseInt(env.VITE_PORT || '3000')

  return {
    plugins: [react()],
    define: {
      'import.meta.env.VITE_APP_VERSION': JSON.stringify(version),
    },
    test: {
      environment: 'jsdom',
      passWithNoTests: true,
    },
    server: {
      host: '0.0.0.0',
      port: devPort,
      proxy: {
        '/api': {
          target: `http://localhost:${httpPort}`,
          changeOrigin: false,
        },
      },
    },
  }
})
