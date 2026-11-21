<script setup lang="ts">
definePageMeta({ layout: false, middleware: 'auth' })

const route = useRoute()
const { login } = useAuth()

const email = ref('')
const password = ref('')
const submitError = ref('')
const submitting = ref(false)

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
    <section class="cover" aria-label="Mars 私人索引">
      <header class="brand-row">
        <span class="brand">MARS</span>
        <span class="edition">Personal index / 001</span>
      </header>

      <div class="cover-copy">
        <p class="mars-kicker">A quiet place for small things</p>
        <h1>把散落的日子，<br><em>收进一颗星球。</em></h1>
        <p class="intro">日历、订阅，以及还在生长的想法。它们都在这里，等你回来。</p>
      </div>

      <footer class="cover-foot">
        <span>Private space</span>
        <span class="foot-rule" aria-hidden="true"></span>
        <span>Est. 2026</span>
      </footer>
    </section>

    <section class="panel">
      <div class="panel-inner">
        <header class="form-head">
          <p class="mars-kicker">Access / 登录</p>
          <h2>欢迎回来。</h2>
          <p>输入站点账号，继续进入你的私人索引。</p>
        </header>

        <form class="form" @submit.prevent="submit">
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

          <button class="submit" type="submit" :disabled="submitting">
            <span>{{ submitting ? '正在验证…' : '进入 Mars' }}</span>
            <span class="submit-arrow" aria-hidden="true">↗</span>
          </button>
        </form>

        <footer class="form-foot">
          <span class="seal" aria-hidden="true"></span>
          <p>没有开放注册。账号由站点主人创建。</p>
        </footer>
      </div>
    </section>
  </main>
</template>

<style scoped>
.login-page {
  display: grid;
  grid-template-columns: minmax(0, 1.15fr) minmax(360px, 0.85fr);
  gap: clamp(14px, 2vw, 28px);
  min-height: 100dvh;
  padding: clamp(14px, 2vw, 28px);
}

.cover {
  position: relative;
  display: flex;
  flex-direction: column;
  justify-content: space-between;
  min-height: calc(100dvh - 56px);
  padding: clamp(26px, 4.5vw, 64px);
  overflow: hidden;
  border: 1px solid var(--line);
  border-radius: var(--radius-md);
  background:
    linear-gradient(135deg, rgba(250, 247, 240, 0.96), rgba(241, 236, 226, 0.94)),
    var(--paper-raised);
  box-shadow: var(--shadow-soft);
}

.cover::before {
  content: "";
  position: absolute;
  inset: 0;
  pointer-events: none;
  opacity: 0.28;
  background-image:
    linear-gradient(var(--line) 1px, transparent 1px),
    linear-gradient(90deg, var(--line) 1px, transparent 1px);
  background-size: 88px 88px;
  mask-image: linear-gradient(135deg, transparent 10%, #000 58%, transparent 100%);
}

.cover::after {
  content: "M";
  position: absolute;
  right: -0.08em;
  bottom: -0.34em;
  color: var(--accent);
  font-family: var(--font-display);
  font-size: clamp(24rem, 42vw, 40rem);
  font-weight: 400;
  line-height: 0.7;
  opacity: 0.055;
  pointer-events: none;
}

.brand-row,
.cover-copy,
.cover-foot {
  position: relative;
  z-index: 1;
}

.brand-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 18px;
}

.brand {
  font-family: var(--font-display);
  font-size: clamp(1.65rem, 2.4vw, 2.1rem);
  letter-spacing: 0.2em;
  line-height: 1;
}

.edition,
.cover-foot {
  color: var(--muted);
  font-family: var(--font-mono);
  font-size: 0.66rem;
  letter-spacing: 0.13em;
  text-transform: uppercase;
}

.cover-copy {
  width: min(100%, 54rem);
  margin-block: clamp(3rem, 9vh, 8rem);
}

.cover-copy h1 {
  margin: 1.1rem 0 1.65rem;
  font-family: var(--font-display);
  font-size: clamp(3.5rem, 5.4vw, 6.4rem);
  font-weight: 400;
  letter-spacing: -0.055em;
  line-height: 0.97;
}

.cover-copy h1 em {
  color: var(--accent);
  font-style: normal;
}

.intro {
  max-width: 31rem;
  margin: 0;
  color: var(--ink-soft);
  font-size: clamp(0.98rem, 1.15vw, 1.12rem);
  line-height: 1.8;
}

.cover-foot {
  display: flex;
  align-items: center;
  gap: 12px;
}

.foot-rule {
  width: 4.5rem;
  height: 1px;
  background: var(--line-strong);
}

.panel {
  display: grid;
  place-items: center;
  padding: clamp(28px, 4vw, 64px);
}

.panel-inner {
  display: flex;
  flex-direction: column;
  width: min(100%, 390px);
  min-height: min(680px, calc(100dvh - 120px));
}

.form-head {
  margin-bottom: clamp(2.4rem, 5vh, 4.4rem);
}

.form-head h2 {
  margin: 0.85rem 0 0.55rem;
  font-family: var(--font-display);
  font-size: clamp(2.5rem, 4vw, 3.6rem);
  font-weight: 400;
  letter-spacing: -0.045em;
  line-height: 1;
}

.form-head > p:last-child {
  max-width: 26rem;
  margin: 0;
  color: var(--muted);
  font-size: 0.89rem;
  line-height: 1.7;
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
  color: #aaa094;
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
  margin-top: auto;
  padding-top: 3rem;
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

@media (max-width: 900px) {
  .login-page {
    grid-template-columns: minmax(0, 1fr);
  }

  .cover {
    min-height: auto;
    padding: clamp(26px, 6vw, 46px);
  }

  .cover-copy {
    margin-block: clamp(4rem, 11vh, 7rem);
  }

  .panel {
    padding: 2.5rem clamp(8px, 5vw, 48px) 4rem;
  }

  .panel-inner {
    min-height: auto;
  }

  .form-foot {
    margin-top: 0;
  }
}

@media (max-width: 540px) {
  .login-page {
    padding: 8px;
    gap: 8px;
  }

  .cover {
    border-radius: 6px;
  }

  .cover-copy h1 {
    font-size: clamp(2.25rem, 10vw, 3.4rem);
  }

  .edition {
    display: none;
  }

  .cover-foot {
    font-size: 0.58rem;
  }

  .form-head h2 {
    font-size: 2.6rem;
  }
}
</style>
