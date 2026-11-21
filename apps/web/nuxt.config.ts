export default defineNuxtConfig({
  compatibilityDate: '2025-07-01',
  devtools: { enabled: false },
  typescript: { strict: true },
  css: ['~/assets/css/main.css'],
  app: {
    head: { title: 'Mars' },
  },
  runtimeConfig: {
    // 服务端反代目标；浏览器永远只和 Nuxt 同源通信
    apiOrigin: process.env.API_ORIGIN || 'http://127.0.0.1:8080',
  },
})
