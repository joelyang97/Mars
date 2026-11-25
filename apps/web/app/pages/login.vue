<script setup lang="ts">
definePageMeta({ layout: false, middleware: 'auth' })

const route = useRoute()
const { login } = useAuth()

const email = ref('')
const password = ref('')
const submitError = ref('')
const submitting = ref(false)
const canSubmit = ref(false)

onMounted(() => {
  canSubmit.value = true
})

// 回跳目标由 utils/safeRedirect.ts 的 safeRedirectTarget 统一清洗（Nuxt 自动导入）：
// 只接受站内相对路径，挡掉 ?redirect=//evil.example 这类开放重定向。
// 「已登录就跳走」也在那个 middleware 里，SSR 阶段即生效，不会先渲染表单再闪一下。

function respondWith(error: unknown): void {
  const err = error as {
    statusCode?: number
    data?: { error?: { message?: string }; requestId?: string }
    response?: { status?: number }
  }
  const status = err?.response?.status ?? err?.statusCode ?? 0
  const requestId = err?.data?.requestId

  if (status === 401) {
    // 凭据错误：后端对「账号不存在」与「密码错误」返回同一文案，直接沿用
    submitError.value = err?.data?.error?.message || '邮箱或密码错误'
  } else if (status === 429) {
    submitError.value = '尝试次数过多，请稍后再试'
  } else if (status >= 500 || status === 0) {
    submitError.value = '服务暂时不可用，请稍后重试'
  } else {
    submitError.value = err?.data?.error?.message || '登录失败，请稍后重试'
  }

  // requestId 是后端错误响应里的固定字段，报障时能直接定位到那条日志
  if (requestId) {
    submitError.value += `（请求 ID：${requestId}）`
  }
}

async function submit() {
  if (submitting.value) return
  submitError.value = ''
  submitting.value = true
  try {
    await login(email.value.trim(), password.value)
    await navigateTo(safeRedirectTarget(route.query.redirect), { replace: true })
  } catch (error: unknown) {
    respondWith(error)
  } finally {
    submitting.value = false
  }
}
</script>

<template>
  <main class="login-page">
    <section class="panel" aria-labelledby="login-title">
      <div class="panel-inner">
        <header class="form-head">
          <span class="brand">MARS</span>
          <h2 id="login-title">欢迎回来。</h2>
        </header>

        <form class="form" method="post" @submit.prevent="submit">
          <label class="field">
            <span class="field-label">
              <span>邮箱</span>
              <span class="field-hint">Email</span>
            </span>
            <input
              v-model="email"
              type="email"
              name="email"
              autocomplete="username"
              placeholder="you@example.com"
              required
              :disabled="submitting"
            >
          </label>

          <label class="field">
            <span class="field-label">
              <span>密码</span>
              <span class="field-hint">Password</span>
            </span>
            <input
              v-model="password"
              type="password"
              name="password"
              autocomplete="current-password"
              placeholder="••••••••"
              required
              :disabled="submitting"
            >
          </label>

          <p v-if="submitError" class="error" role="alert">{{ submitError }}</p>

          <button class="submit" type="submit" :disabled="!canSubmit || submitting">
            <span>{{ submitting ? '正在验证…' : '进入 Mars' }}</span>
            <span class="submit-arrow" aria-hidden="true">↗</span>
          </button>
        </form>

        <footer class="form-foot">
          <span class="seal" aria-hidden="true"></span>
          <p>账号由站点主人创建。</p>
        </footer>
      </div>
    </section>
  </main>
</template>

<style scoped>
.login-page {
  display: grid;
  place-items: center;
  min-height: 100dvh;
  padding: clamp(16px, 4vw, 48px);
}

.brand {
  font-family: var(--font-brand);
  font-size: clamp(1.65rem, 2.4vw, 2.1rem);
  letter-spacing: 0.2em;
  line-height: 1;
}

.panel {
  width: min(100%, 430px);
  padding: clamp(26px, 4.5vw, 42px);
  border: 1px solid var(--line);
  border-radius: var(--radius-md);
  background: var(--paper-raised);
}

.panel-inner {
  display: flex;
  flex-direction: column;
  width: 100%;
}

.form-head {
  display: flex;
  flex-direction: column;
  gap: 2rem;
  margin-bottom: 2.4rem;
}

.form-head h2 {
  margin: 0;
  font-family: var(--font-display);
  font-size: clamp(2.3rem, 4vw, 3.2rem);
  font-weight: 400;
  letter-spacing: -0.045em;
  line-height: 1;
}

.form {
  display: flex;
  flex-direction: column;
  gap: 1.8rem;
}

.field {
  display: flex;
  flex-direction: column;
  gap: 0.45rem;
}

.field-label {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 16px;
  color: var(--ink-soft);
  font-size: 0.8rem;
  font-weight: 600;
}

.field-hint {
  color: var(--muted);
  font-family: var(--font-mono);
  font-size: 0.6rem;
  font-weight: 400;
  letter-spacing: 0.12em;
  text-transform: uppercase;
}

input {
  width: 100%;
  padding: 0.72rem 0 0.8rem;
  border: 0;
  border-bottom: 1px solid var(--line-strong);
  border-radius: 0;
  background: transparent;
  color: inherit;
  font-size: 1.03rem;
  transition: border-color 160ms ease;
}

input::placeholder {
  color: #8a99a1;
}

input:focus {
  border-color: var(--accent);
  outline: 0;
}

input:disabled {
  opacity: 0.6;
}

.error {
  margin: -0.35rem 0 0;
  padding: 0.65rem 0 0.65rem 0.85rem;
  border-left: 2px solid var(--danger);
  color: var(--danger);
  font-size: 0.8rem;
  line-height: 1.55;
}

.submit {
  display: flex;
  align-items: center;
  justify-content: space-between;
  width: 100%;
  min-height: 54px;
  margin-top: 0.4rem;
  padding: 0 1.15rem;
  border: 1px solid var(--ink);
  border-radius: var(--radius-sm);
  background: var(--ink);
  color: var(--paper-raised);
  font-size: 0.83rem;
  font-weight: 600;
  letter-spacing: 0.04em;
  cursor: pointer;
  transition:
    background-color 170ms ease,
    border-color 170ms ease,
    transform 170ms ease;
}

.submit:hover:not(:disabled) {
  border-color: var(--accent);
  background: var(--accent);
  transform: translateY(-1px);
}

.submit:disabled {
  opacity: 0.55;
  cursor: default;
}

.submit-arrow {
  font-family: var(--font-display);
  font-size: 1.35rem;
  font-weight: 400;
  line-height: 1;
}

.form-foot {
  display: flex;
  align-items: center;
  gap: 0.65rem;
  margin-top: 2.4rem;
  padding-top: 1.2rem;
  border-top: 1px solid var(--line);
  color: var(--muted);
  font-size: 0.72rem;
  line-height: 1.5;
}

.form-foot p {
  margin: 0;
}

.seal {
  width: 0.44rem;
  height: 0.44rem;
  flex: none;
  border-radius: 50%;
  background: var(--accent);
  box-shadow: 0 0 0 4px var(--accent-soft);
}

@media (max-width: 540px) {
  .login-page {
    padding: 12px;
  }

  .panel {
    padding: 24px 20px;
    border-radius: 14px;
  }

  .form-head h2 {
    font-size: 2.3rem;
  }
}
</style>
