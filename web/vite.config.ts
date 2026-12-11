import { defineConfig, loadEnv } from 'vite'
import react from '@vitejs/plugin-react'
import path from 'path'

export default defineConfig(({ command, mode }) => {
  // Загружаем .env из корня проекта, а не из web/
  const env = loadEnv(mode, path.resolve(__dirname, '..'), '')
  
  const httpPort = env.HTTP_PORT || '8080'
  const devPort = parseInt(env.VITE_PORT || '3000')

  return {
    plugins: [react()],
    test: {
      environment: 'jsdom',
      setupFiles: ['./src/test/setup.ts'],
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
