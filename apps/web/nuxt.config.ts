import { env } from 'node:process'

export default defineNuxtConfig({
  compatibilityDate: '2025-07-01',
  devtools: { enabled: false },
  typescript: { strict: true },
  css: ['~/assets/css/main.css', '~/assets/css/ledger.css'],
  app: {
    head: { title: 'Mars' },
  },
  routeRules: {
    '/world-clock': { redirect: { to: '/#world-clock', statusCode: 302 } },
  },
  runtimeConfig: {
    // 服务端反代目标；浏览器永远只和 Nuxt 同源通信。
    // 这是私有配置（不在 public 里），内网地址不会下发到浏览器。
    // 注意两种覆盖方式不同：
    //   - process.env.API_ORIGIN 只在构建期求值，构建完成后就固定了；
    //   - 运行期覆盖必须用 Nuxt 的惯例名 NUXT_API_ORIGIN（容器/进程环境变量）。
    apiOrigin: env.API_ORIGIN || 'http://127.0.0.1:8080',
    trustedProxies: '',
  },
})
