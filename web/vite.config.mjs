import { defineConfig } from 'vite'

// 后端只监听环回地址；前端开发服务器监听 0.0.0.0，由虚机端口映射对外访问。
const backend = process.env.OPENITER_BACKEND || 'http://127.0.0.1:8086'

export default defineConfig({
  server: {
    host: '0.0.0.0',
    port: 5173,
    strictPort: true,
    // 虚机/反向代理的域名不固定，开发环境放开 Host 校验。
    allowedHosts: true,
    proxy: {
      // `/api` 同时覆盖普通 HTTP、SSE 流式响应和 WebSocket 升级请求。
      '/api': {
        target: backend,
        changeOrigin: true,
        ws: true,
      },
    },
  },
  preview: {
    host: '0.0.0.0',
    port: 5173,
    proxy: {
      '/api': {
        target: backend,
        changeOrigin: true,
        ws: true,
      },
    },
  },
  build: {
    outDir: 'dist',
    emptyOutDir: true,
  },
})
