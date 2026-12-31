<script setup lang="ts">
import type { TodoTag } from '~/utils/todo'
import { TODO_TAG_COLORS } from '~/utils/todo'

const props = defineProps<{
  open: boolean
  tags: TodoTag[]
}>()

const emit = defineEmits<{
  close: []
  changed: []
}>()

const api = useTodoApi()

const name = ref('')
const color = ref<string>(TODO_TAG_COLORS[0])
const editingId = ref('')
const editName = ref('')
const editColor = ref<string>(TODO_TAG_COLORS[0])
const busy = ref(false)
const error = ref('')

watch(
  () => props.open,
  (opened) => {
    if (!opened) return
    name.value = ''
    color.value = TODO_TAG_COLORS[0]
    editingId.value = ''
    error.value = ''
  },
)

function startEdit(tag: TodoTag): void {
  editingId.value = tag.id
  editName.value = tag.name
  editColor.value = tag.color || TODO_TAG_COLORS[0]
  error.value = ''
}

async function saveEdit(tag: TodoTag): Promise<void> {
  if (!editName.value.trim() || busy.value) return
  busy.value = true
  error.value = ''
  try {
    await api.updateTag(tag.id, editName.value.trim(), editColor.value)
    editingId.value = ''
    emit('changed')
  } catch (err: unknown) {
    error.value = todoErrorMessage(err, '更新标签失败')
  } finally {
    busy.value = false
  }
}

async function addTag(): Promise<void> {
  if (!name.value.trim() || busy.value) return
  busy.value = true
  error.value = ''
  try {
    await api.createTag(name.value.trim(), color.value)
    name.value = ''
    emit('changed')
  } catch (err: unknown) {
    error.value = todoErrorMessage(err, '创建标签失败')
  } finally {
    busy.value = false
  }
}

async function removeTag(tag: TodoTag): Promise<void> {
  if (busy.value) return
  busy.value = true
  error.value = ''
  try {
    await api.deleteTag(tag.id)
    emit('changed')
  } catch (err: unknown) {
    error.value = todoErrorMessage(err, '删除标签失败')
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <Teleport to="body">
    <div v-if="open" class="modal-backdrop" role="dialog" aria-modal="true" @click.self="emit('close')">
      <section class="modal-card">
        <header class="modal-head">
          <h2>标签管理</h2>
          <button type="button" class="close-btn" aria-label="关闭" @click="emit('close')">×</button>
        </header>

        <div class="modal-body">
          <form class="add-row" @submit.prevent="addTag">
            <input v-model="name" type="text" maxlength="24" placeholder="输入新标签名称…">
            <div class="color-dots">
              <button
                v-for="c in TODO_TAG_COLORS"
                :key="c"
                type="button"
                class="color-dot"
                :class="{ active: color === c }"
                :style="{ background: c }"
                @click="color = c"
              />
            </div>
            <button type="submit" class="btn-add" :disabled="!name.trim() || busy">新增</button>
          </form>

          <p v-if="error" class="error" role="alert">{{ error }}</p>

          <ul v-if="tags.length" class="tag-list">
            <li v-for="tag in tags" :key="tag.id" class="tag-row">
              <template v-if="editingId === tag.id">
                <div class="edit-row">
                  <input v-model="editName" type="text" maxlength="24">
                  <div class="color-dots">
                    <button
                      v-for="c in TODO_TAG_COLORS"
                      :key="c"
                      type="button"
                      class="color-dot"
                      :class="{ active: editColor === c }"
                      :style="{ background: c }"
                      @click="editColor = c"
                    />
                  </div>
                  <button type="button" class="btn-add" :disabled="!editName.trim() || busy" @click="saveEdit(tag)">保存</button>
                  <button type="button" class="btn-ghost" @click="editingId = ''">取消</button>
                </div>
              </template>
              <template v-else>
                <span class="tag-info">
                  <span class="dot" :style="{ background: tag.color || '#2f7f96' }"></span>
                  <span class="tag-name">{{ tag.name }}</span>
                  <span v-if="tag.itemCount !== undefined" class="tag-cnt">{{ tag.itemCount }} 项</span>
                </span>
                <span class="tag-actions">
                  <button type="button" class="btn-ghost" :disabled="busy" @click="startEdit(tag)">编辑</button>
                  <button type="button" class="btn-del" :disabled="busy" @click="removeTag(tag)">删除</button>
                </span>
              </template>
            </li>
          </ul>
          <p v-else class="empty">还没有自定义标签，添加一个用于分类筛选吧。</p>
        </div>
      </section>
    </div>
  </Teleport>
</template>

<style scoped>
.modal-backdrop {
  position: fixed;
  inset: 0;
  z-index: 60;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 16px;
  background: rgba(29, 42, 48, 0.36);
}

.modal-card {
  width: min(100%, 440px);
  background: var(--paper-raised);
  border: 1px solid var(--line);
  border-radius: var(--radius-md);
  box-shadow: 0 18px 44px rgba(29, 42, 48, 0.18);
}

.modal-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 14px 20px;
  border-bottom: 1px solid var(--line);
}

.modal-head h2 {
  margin: 0;
  font-size: 1.05rem;
}

.close-btn {
  width: 32px;
  height: 32px;
  border: 0;
  background: transparent;
  font-size: 1.3rem;
  color: var(--ink-soft);
  cursor: pointer;
}

.modal-body {
  padding: 16px 20px 20px;
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.add-row {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
}

.add-row input {
  flex: 1;
  min-width: 140px;
  padding: 7px 10px;
  border: 1px solid var(--line-strong);
  border-radius: var(--radius-sm);
}

.color-dots {
  display: flex;
  gap: 5px;
}

.color-dot {
  width: 18px;
  height: 18px;
  padding: 0;
  border: 2px solid transparent;
  border-radius: 50%;
  cursor: pointer;
}

.color-dot.active {
  border-color: var(--ink);
}

.btn-add {
  padding: 7px 14px;
  border: 1px solid var(--accent);
  border-radius: var(--radius-sm);
  background: var(--accent);
  color: #fff;
  font-weight: 600;
  cursor: pointer;
}

.tag-list {
  list-style: none;
  margin: 0;
  padding: 0;
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.tag-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 8px 10px;
  border: 1px solid var(--line);
  border-radius: var(--radius-sm);
  background: var(--paper);
}

.tag-info {
  display: flex;
  align-items: center;
  gap: 8px;
}

.dot {
  width: 9px;
  height: 9px;
  border-radius: 50%;
}

.tag-name {
  font-weight: 600;
}

.tag-cnt {
  font-family: var(--font-mono);
  font-size: 0.78rem;
  color: var(--muted);
}

.btn-del {
  padding: 3px 9px;
  border: 1px solid #dfb4af;
  border-radius: 6px;
  background: var(--paper-raised);
  color: var(--danger);
  font-size: 0.8rem;
  cursor: pointer;
}

.btn-ghost {
  padding: 3px 9px;
  border: 1px solid var(--line-strong);
  border-radius: 6px;
  background: var(--paper-raised);
  color: var(--ink-soft);
  font-size: 0.8rem;
  cursor: pointer;
}

.tag-actions {
  display: flex;
  gap: 6px;
}

.edit-row {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
  width: 100%;
}

.edit-row input {
  flex: 1;
  min-width: 100px;
  padding: 4px 8px;
  border: 1px solid var(--line-strong);
  border-radius: 6px;
}

.error {
  margin: 0;
  color: var(--danger);
  font-size: 0.82rem;
}

.empty {
  margin: 0;
  color: var(--muted);
  font-size: 0.84rem;
}
</style>
