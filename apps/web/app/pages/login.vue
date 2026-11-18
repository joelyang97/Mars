<script setup lang="ts">
definePageMeta({ layout: false })

const route = useRoute()
const { user, fetchMe, login } = useAuth()

const email = ref('')
const password = ref('')
const error = ref('')
const submitting = ref(false)

// 只接受站内相对路径，挡掉 ?redirect=//evil.example 这类开放重定向
function safeRedirect(): string {
  const raw = route.query.redirect
  const path = typeof raw === 'string' ? raw : '/'
  return path.startsWith('/') && !path.startsWith('//') ? path : '/'
}

async function continueToTarget() {
  await navigateTo(safeRedirect(), { replace: true })
}

async function submit() {
  if (submitting.value) return
  error.value = ''
  submitting.value = true
  try {
    await login(email.value.trim(), password.value)
    await continueToTarget()
  } catch (e: unknown) {
    const err = e as { data?: { error?: { message?: string } } }
    error.value = err?.data?.error?.message ?? '登录失败，请稍后重试'
  } finally {
    submitting.value = false
  }
}

onMounted(async () => {
  if (!user.value) await fetchMe()
  if (user.value) await continueToTarget()
})
</script>

<template>
  <main class="page">
    <form class="card" @submit.prevent="submit">
      <h1>登录</h1>
      <p class="hint">本站在此没有注册入口，账号由管理员创建。</p>

      <label>
        <span>邮箱</span>
        <input
          v-model="email"
          type="email"
          name="email"
          autocomplete="username"
          required
          :disabled="submitting"
        >
      </label>

      <label>
        <span>密码</span>
        <input
          v-model="password"
          type="password"
          name="password"
          autocomplete="current-password"
          required
          :disabled="submitting"
        >
      </label>

      <p v-if="error" class="error" role="alert">{{ error }}</p>

      <button type="submit" :disabled="submitting">
        {{ submitting ? '登录中…' : '登录' }}
      </button>
    </form>
  </main>
</template>

<style scoped>
.page {
  min-height: 100dvh;
  display: grid;
  place-items: center;
  background: #0f1115;
  color: #e6e8ee;
  font-family: ui-sans-serif, system-ui, -apple-system, "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif;
}
.card {
  width: min(92vw, 360px);
  display: flex;
  flex-direction: column;
  gap: 14px;
  padding: 28px;
  border: 1px solid #262a35;
  border-radius: 14px;
  background: #151922;
}
h1 { margin: 0; font-size: 22px; }
.hint { margin: 0; font-size: 13px; color: #8b93a7; }
label { display: flex; flex-direction: column; gap: 6px; font-size: 13px; color: #aab2c5; }
input {
  padding: 10px 12px;
  border-radius: 8px;
  border: 1px solid #2d3341;
  background: #0f131b;
  color: inherit;
  font-size: 14px;
}
input:focus { outline: 2px solid #4c7dff; outline-offset: 1px; }
button {
  margin-top: 6px;
  padding: 10px 12px;
  border: 0;
  border-radius: 8px;
  background: #4c7dff;
  color: #fff;
  font-size: 14px;
  cursor: pointer;
}
button:disabled { opacity: .6; cursor: default; }
.error { margin: 0; color: #ff7a7a; font-size: 13px; }
</style>
