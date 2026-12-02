<script setup>
import { computed, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { api } from '../api'
import BrandMark from '../components/BrandMark.vue'

const router = useRouter()
const status = ref({ enabled: false, model: '', provider: '', models: [] })
const selectedImageModelKey = ref('')
const prompt = ref('')
const size = ref('1024x1024')
const quality = ref('medium')
const background = ref('opaque')
const outputFormat = ref('png')
const generating = ref(false)
const loadingStatus = ref(true)
const errorMessage = ref('')
const image = ref(null)

const selectedImageModel = computed(() =>
  (status.value.models || []).find((item) => imageModelOptionKey(item) === selectedImageModelKey.value) || null
)

const canGenerate = computed(() =>
  status.value.enabled && Boolean(selectedImageModel.value) && Boolean(prompt.value.trim()) && !generating.value
)

function imageModelOptionKey(item) {
  return String(item.provider_id) + ':' + item.model_id
}

function handleImageModelChange() {
  image.value = null
  errorMessage.value = ''
  try {
    if (selectedImageModelKey.value) {
      window.localStorage.setItem('image-generation-model', selectedImageModelKey.value)
    } else {
      window.localStorage.removeItem('image-generation-model')
    }
  } catch {
    // Model selection still works for this page when browser storage is unavailable.
  }
}

function unwrap(result) {
  const code = Number(result?.code)
  if (result?.error || (Number.isFinite(code) && ![0, 200].includes(code))) throw new Error(result?.error?.message || result?.msg || '图片生成请求失败')
  if (Number.isFinite(code) && result?.data !== undefined) return result.data
  return result ?? {}
}

async function loadStatus() {
  loadingStatus.value = true
  errorMessage.value = ''
  try {
    const data = unwrap(await api.get('/images/status'))
    const models = Array.isArray(data.models) ? data.models : []
    status.value = { ...data, models, enabled: models.length > 0 }
    let savedKey = ''
    try {
      savedKey = window.localStorage.getItem('image-generation-model') || ''
    } catch {
      // Continue with the server's preferred model or the first available model.
    }
    const preferredKey = data.default_provider_id && data.default_model
      ? String(data.default_provider_id) + ':' + data.default_model
      : ''
    const availableKeys = models.map(imageModelOptionKey)
    selectedImageModelKey.value = availableKeys.includes(savedKey)
      ? savedKey
      : (availableKeys.includes(preferredKey) ? preferredKey : (availableKeys[0] || ''))
  } catch (error) {
    errorMessage.value = error?.message || '读取图片生成服务状态失败'
  } finally {
    loadingStatus.value = false
  }
}

async function generate() {
  if (!canGenerate.value) return
  generating.value = true
  errorMessage.value = ''
  image.value = null
  try {
    const result = unwrap(await api.post('/images/generations', {
      model: selectedImageModel.value.model_id,
      provider_id: selectedImageModel.value.provider_id,
      prompt: prompt.value.trim(),
      size: size.value,
      quality: quality.value,
      background: background.value,
      output_format: outputFormat.value,
    }))
    const first = Array.isArray(result.data) ? result.data[0] : null
    if (!first) throw new Error('图片服务已响应，但没有返回图片数据。')
    const mime = first.media_type || (outputFormat.value === 'jpeg' ? 'image/jpeg' : 'image/' + outputFormat.value)
    const src = first.b64_json ? 'data:' + mime + ';base64,' + first.b64_json : (first.url || '')
    if (!src) throw new Error('图片服务没有返回可展示的图片地址或 Base64 数据。')
    image.value = {
      src,
      prompt: prompt.value.trim(),
      revisedPrompt: first.revised_prompt || '',
      format: outputFormat.value,
    }
  } catch (error) {
    errorMessage.value = error?.message || '图片生成失败，请检查模型配置或稍后重试。'
  } finally {
    generating.value = false
  }
}

onMounted(loadStatus)
</script>

<template>
  <main class="image-generation-page">
    <header class="image-generation-header">
      <div class="image-generation-brand">
        <BrandMark class="image-generation-brand-mark" />
        <div class="image-generation-brand-copy">
          <p>ZHANG XIAOCHENG AI</p>
          <h1>AI 图片创作</h1>
          <small>用文字描述你的想法，生成专属图片</small>
        </div>
      </div>
      <button class="admin-secondary" type="button" @click="router.push('/IntelligentAI')">返回对话</button>
    </header>

    <div class="image-generation-layout">
      <section class="image-generation-panel">
        <h2>描述你想生成的图片</h2>
        <p>尽量描述主体、场景、风格、光线和构图，效果会更稳定。</p>

        <label class="image-generation-field">
          <span>图片模型</span>
          <select v-model="selectedImageModelKey" :disabled="loadingStatus || generating || !status.models.length" @change="handleImageModelChange">
            <option v-for="item in status.models" :key="imageModelOptionKey(item)" :value="imageModelOptionKey(item)">
              {{ item.provider_name }} · {{ item.model_id }}
            </option>
          </select>
          <small>可切换所有已启用并标记为图片接口的模型。</small>
        </label>

        <label class="image-generation-field">
          <span>图片描述</span>
          <textarea v-model="prompt" maxlength="12000" placeholder="例如：清晨阳光照进现代校园图书馆，几位学生安静阅读，温暖自然光，电影感摄影，画面干净明亮…" />
        </label>

        <div class="image-generation-options">
          <label class="image-generation-field">
            <span>图片尺寸</span>
            <select v-model="size">
              <option value="1024x1024">正方形 · 1024 × 1024</option>
              <option value="1024x1536">竖版 · 1024 × 1536</option>
              <option value="1536x1024">横版 · 1536 × 1024</option>
              <option value="auto">自动选择</option>
            </select>
          </label>
          <label class="image-generation-field">
            <span>生成质量</span>
            <select v-model="quality">
              <option value="low">快速 · 低</option>
              <option value="medium">标准 · 中</option>
              <option value="high">精细 · 高</option>
            </select>
          </label>
          <label class="image-generation-field">
            <span>背景</span>
            <select v-model="background">
              <option value="opaque">普通背景</option>
              <option value="transparent" :disabled="outputFormat === 'jpeg'">透明背景</option>
              <option value="auto">自动</option>
            </select>
          </label>
          <label class="image-generation-field">
            <span>输出格式</span>
            <select v-model="outputFormat" @change="background = outputFormat === 'jpeg' && background === 'transparent' ? 'opaque' : background">
              <option value="png">PNG</option>
              <option value="webp">WebP</option>
              <option value="jpeg">JPEG</option>
            </select>
          </label>
        </div>

        <div v-if="!loadingStatus && !status.enabled" class="image-generation-disabled">
          当前没有可用图片模型，请联系管理员在「平台管理 → 模型供应商」中启用模型，并将接口类型标记为「图片」或「对话 + 图片」。
        </div>
        <div v-if="loadingStatus" class="image-generation-disabled">正在读取图片生成服务状态…</div>
        <div v-if="errorMessage" class="image-generation-error" role="alert">{{ errorMessage }}</div>

        <button class="image-generation-primary" type="button" :disabled="!canGenerate" @click="generate">
          <span>{{ generating ? '正在生成图片…' : '✦ 生成图片' }}</span>
        </button>
      </section>

      <section class="image-generation-result">
        <h2>生成结果</h2>
        <p>生成完成后可在此预览并下载原图。</p>
        <div v-if="generating" class="image-generation-empty">
          <span class="image-generation-empty-mark">✦</span>
          <strong>正在创作你的图片</strong>
          <small>图像生成需要一些时间，请不要关闭当前页面。</small>
        </div>
        <div v-else-if="!image" class="image-generation-empty">
          <span class="image-generation-empty-mark">▧</span>
          <strong>等待开始创作</strong>
          <small>输入图片描述并点击生成，结果会显示在这里。</small>
        </div>
        <div v-else class="image-generation-output">
          <img :src="image.src" alt="AI 生成图片" />
          <div class="image-generation-output-caption">
            <span>{{ image.revisedPrompt || image.prompt }}</span>
            <a class="image-generation-download" :href="image.src" :download="'zhangxiaocheng-image.' + image.format">下载图片</a>
          </div>
        </div>
      </section>
    </div>
  </main>
</template>
