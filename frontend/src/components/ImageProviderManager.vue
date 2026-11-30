<script setup>
import { onMounted, ref } from 'vue'
import { api } from '../api'

const loading = ref(true)
const saving = ref(false)
const errorMessage = ref('')
const successMessage = ref('')
const hasApiKey = ref(false)
const form = ref({ enabled: false, base_url: '', api_key: '', model: 'gpt-image-2.5-sunburst', timeout_seconds: 300 })

function unwrap(result) {
  const code = Number(result?.code)
  if (result?.error || (Number.isFinite(code) && ![0, 200].includes(code))) throw new Error(result?.msg || '图片生成配置请求失败')
  return result?.data ?? result ?? {}
}

async function load() {
  loading.value = true
  errorMessage.value = ''
  try {
    const data = unwrap(await api.get('/admin/image-provider'))
    hasApiKey.value = Boolean(data.has_api_key)
    form.value = {
      enabled: Boolean(data.enabled),
      base_url: data.base_url || '',
      api_key: '',
      model: data.model || 'gpt-image-2.5-sunburst',
      timeout_seconds: Number(data.timeout_seconds || 300),
    }
  } catch (error) {
    errorMessage.value = error?.message || '读取图片生成配置失败'
  } finally {
    loading.value = false
  }
}

async function save() {
  saving.value = true
  errorMessage.value = ''
  successMessage.value = ''
  try {
    const data = unwrap(await api.post('/admin/image-provider/save', {
      ...form.value,
      timeout_seconds: Number(form.value.timeout_seconds || 300),
      api_key: form.value.api_key.trim(),
    }))
    hasApiKey.value = Boolean(data.has_api_key)
    form.value.api_key = ''
    successMessage.value = form.value.enabled
      ? '图片生成配置已保存并启用，用户现在可以进入“图片创作”使用。'
      : '图片生成配置已保存，目前处于停用状态。'
  } catch (error) {
    errorMessage.value = error?.message || '保存图片生成配置失败'
  } finally {
    saving.value = false
  }
}

onMounted(load)
</script>

<template>
  <section class="image-provider-manager">
    <div v-if="errorMessage" class="admin-alert admin-alert-error" role="alert">{{ errorMessage }}</div>
    <div v-if="successMessage" class="admin-alert admin-alert-success" role="status">{{ successMessage }}</div>

    <header class="image-provider-heading">
      <p class="pm-eyebrow">IMAGE GENERATION</p>
      <h2>图片生成服务</h2>
      <p>单独配置图片生成供应商和模型，不影响当前聊天模型。供应商需要兼容 OpenAI Images API 的 /images/generations 接口。</p>
    </header>

    <div v-if="loading" class="pm-empty-state">正在读取图片生成配置…</div>
    <section v-else class="image-provider-card">
      <label class="image-provider-switch">
        <input v-model="form.enabled" type="checkbox" />
        <span>启用图片生成</span>
      </label>

      <div class="image-provider-grid">
        <label class="image-provider-field wide">
          <span>API Base URL <b>*</b></span>
          <input v-model="form.base_url" spellcheck="false" placeholder="https://api.openai.com/v1" />
          <small>填写服务商 API 根地址，不要填写完整的 /images/generations。可使用 OpenAI 官方服务或兼容该接口的服务商。</small>
        </label>

        <label class="image-provider-field">
          <span>图片模型 ID <b>*</b></span>
          <input v-model="form.model" spellcheck="false" maxlength="200" placeholder="gpt-image-2.5-sunburst" />
          <small>默认建议 gpt-image-2.5-sunburst；请以所选服务商实际开放的模型 ID 为准。</small>
        </label>

        <label class="image-provider-field">
          <span>请求超时（秒）</span>
          <input v-model.number="form.timeout_seconds" type="number" min="1" max="3600" />
          <small>图片生成通常比普通聊天耗时更长，建议设置为 300 秒。</small>
        </label>

        <label class="image-provider-field wide">
          <span>API Key</span>
          <input v-model="form.api_key" type="password" autocomplete="new-password"
            :placeholder="hasApiKey ? '已保存密钥，留空则保持不变' : '粘贴图片服务商 API Key；本地无鉴权服务可留空'" />
          <small>密钥只保存在服务器 SQLite 中，不会返回给浏览器。{{ hasApiKey ? '当前已保存密钥。' : '' }}</small>
        </label>
      </div>

      <p class="image-provider-note">
        图片生成使用独立供应商配置，与聊天供应商互不影响。每次生成都会调用上游图片模型，可能产生费用。启用前请确认 Base URL、API Key 和模型 ID 对应同一个服务商，并且该服务商支持 Images API。
      </p>

      <div class="image-provider-actions">
        <button class="admin-secondary" type="button" :disabled="saving" @click="load">重新读取</button>
        <button class="admin-primary" type="button" :disabled="saving" @click="save">{{ saving ? '正在保存…' : '保存图片生成配置' }}</button>
      </div>
    </section>
  </section>
</template>
