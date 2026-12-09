<script setup>
import { ref, onMounted, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { api } from '../api'
import { formatTime, percent } from '../utils'

const props = defineProps({
  refreshTick: { type: Number, default: 0 }
})

const loading = ref(false)
const rows = ref([])

// conclusion 兼容对象 {root_cause, confidence, evidence} 与字符串。
function conclusionOf(row) {
  const c = row.conclusion
  if (c && typeof c === 'object') {
    return {
      root_cause: c.root_cause ?? '',
      confidence: c.confidence,
      evidence: c.evidence ?? ''
    }
  }
  return { root_cause: typeof c === 'string' ? c : '', confidence: undefined, evidence: '' }
}

const levelTagType = {
  P0: 'danger',
  P1: 'warning',
  P2: 'primary',
  P3: 'info'
}

async function load() {
  loading.value = true
  try {
    rows.value = (await api.getEnrichments()) || []
  } catch (e) {
    ElMessage.error(`富化卡加载失败：${e.message}`)
  } finally {
    loading.value = false
  }
}

async function feedback(row, useful) {
  try {
    await api.feedbackEnrichment({ source_fingerprint: row.source_fingerprint, useful })
    ElMessage.success(useful ? '已反馈：有用' : '已反馈：无用')
  } catch (e) {
    ElMessage.error(`反馈提交失败：${e.message}`)
  }
}

onMounted(load)
watch(() => props.refreshTick, load)
</script>

<template>
  <div v-loading="loading" class="enrichment-wrap">
    <div class="module-card">
      <div class="card-head">
        <h3>告警富化</h3>
      </div>
      <div class="card-body">
        <el-row :gutter="16">
          <el-col v-for="row in rows" :key="row.id" :xs="24" :sm="12" :md="8" :lg="6" style="margin-bottom: 16px">
            <el-card class="enrichment-card" shadow="never">
              <template #header>
                <div style="display: flex; align-items: center; justify-content: space-between; gap: 8px">
                  <span class="mono ellipsis" style="flex: 1" :title="row.source_fingerprint">
                    {{ row.source_fingerprint || '-' }}
                  </span>
                  <el-tag size="small" :type="levelTagType[row.degraded_level] || 'info'">
                    {{ row.degraded_level || '-' }}
                  </el-tag>
                </div>
              </template>
              <div>
                <div class="text-muted" style="margin-bottom: 8px">根因</div>
                <div style="margin-bottom: 12px; min-height: 20px">{{ conclusionOf(row).root_cause || '—' }}</div>
                <div v-if="conclusionOf(row).evidence" style="margin-bottom: 12px">
                  <div class="text-muted" style="margin-bottom: 4px">证据</div>
                  <div class="text-muted">{{ conclusionOf(row).evidence }}</div>
                </div>
                <div class="text-muted">
                  置信度 {{ percent(conclusionOf(row).confidence) }} · {{ formatTime(row.created_at) }}
                </div>
              </div>
              <template #footer>
                <div style="display: flex; gap: 8px">
                  <el-button size="small" @click="feedback(row, true)">👍 有用</el-button>
                  <el-button size="small" @click="feedback(row, false)">👎 无用</el-button>
                </div>
              </template>
            </el-card>
          </el-col>
        </el-row>
        <el-empty v-if="!rows.length" description="暂无告警富化卡" />
      </div>
    </div>
  </div>
</template>
