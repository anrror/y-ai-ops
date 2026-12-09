<script setup>
import { ref, onMounted, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { Check } from '@element-plus/icons-vue'
import { api } from '../api'
import { formatTime } from '../utils'

const props = defineProps({
  refreshTick: { type: Number, default: 0 }
})

const activeTab = ref('pending')
const loading = ref(false)
const pendingItems = ref([])
const confirmedItems = ref([])
const pendingTotal = ref(0)
const confirmedTotal = ref(0)

// confidence 兼容 0~1 比例与 0~100 百分比。
function toPct(v) {
  if (v === null || v === undefined) return 0
  const n = Number(v)
  if (Number.isNaN(n)) return 0
  return n <= 1 ? Math.round(n * 100) : Math.round(n)
}

async function load() {
  loading.value = true
  try {
    const [p, c] = await Promise.all([
      api.getAlignments('pending'),
      api.getAlignments('confirmed')
    ])
    pendingItems.value = p?.items || []
    pendingTotal.value = p?.total ?? pendingItems.value.length
    confirmedItems.value = c?.items || []
    confirmedTotal.value = c?.total ?? confirmedItems.value.length
  } catch (e) {
    ElMessage.error(`对齐记录加载失败：${e.message}`)
  } finally {
    loading.value = false
  }
}

const confirmDialog = ref(false)
const confirming = ref(false)
const current = ref(null)
const confirmedBy = ref('')

function openConfirm(row) {
  current.value = row
  confirmedBy.value = ''
  confirmDialog.value = true
}

async function submitConfirm() {
  if (!confirmedBy.value.trim()) {
    ElMessage.warning('请填写确认人')
    return
  }
  confirming.value = true
  try {
    await api.confirmAlignment({ alignment_id: current.value.id, confirmed_by: confirmedBy.value.trim() })
    ElMessage.success('已确认对齐')
    confirmDialog.value = false
    load()
  } catch (e) {
    ElMessage.error(`确认失败：${e.message}`)
  } finally {
    confirming.value = false
  }
}

onMounted(load)
watch(() => props.refreshTick, load)
</script>

<template>
  <div class="module-card">
    <div class="card-head">
      <h3>对齐关系</h3>
    </div>
    <div class="card-body" v-loading="loading">
      <el-tabs v-model="activeTab">
        <el-tab-pane label="待确认" name="pending">
          <el-table :data="pendingItems" stripe>
            <el-table-column prop="id" label="ID" width="90" show-overflow-tooltip />
            <el-table-column prop="service_id" label="服务 ID" min-width="140" show-overflow-tooltip>
              <template #default="{ row }">{{ row.service_id || '-' }}</template>
            </el-table-column>
            <el-table-column prop="source" label="来源" min-width="120" show-overflow-tooltip>
              <template #default="{ row }">{{ row.source || '-' }}</template>
            </el-table-column>
            <el-table-column prop="external_id" label="外部 ID" min-width="140" show-overflow-tooltip>
              <template #default="{ row }">{{ row.external_id || '-' }}</template>
            </el-table-column>
            <el-table-column label="置信度" width="160">
              <template #default="{ row }">
                <el-progress :percentage="toPct(row.confidence)" :stroke-width="10" />
              </template>
            </el-table-column>
            <el-table-column prop="match_rule" label="匹配规则" min-width="150" show-overflow-tooltip>
              <template #default="{ row }">{{ row.match_rule || '-' }}</template>
            </el-table-column>
            <el-table-column prop="evidence" label="证据" min-width="180" show-overflow-tooltip>
              <template #default="{ row }">{{ row.evidence || '-' }}</template>
            </el-table-column>
            <el-table-column label="操作" width="90" fixed="right">
              <template #default="{ row }">
                <el-button type="primary" link :icon="Check" @click="openConfirm(row)">确认</el-button>
              </template>
            </el-table-column>
            <template #empty>
              <el-empty description="暂无待确认对齐" />
            </template>
          </el-table>
        </el-tab-pane>

        <el-tab-pane label="已确认" name="confirmed">
          <el-table :data="confirmedItems" stripe>
            <el-table-column prop="id" label="ID" width="90" show-overflow-tooltip />
            <el-table-column prop="service_id" label="服务 ID" min-width="140" show-overflow-tooltip>
              <template #default="{ row }">{{ row.service_id || '-' }}</template>
            </el-table-column>
            <el-table-column prop="source" label="来源" min-width="120" show-overflow-tooltip>
              <template #default="{ row }">{{ row.source || '-' }}</template>
            </el-table-column>
            <el-table-column prop="external_id" label="外部 ID" min-width="140" show-overflow-tooltip>
              <template #default="{ row }">{{ row.external_id || '-' }}</template>
            </el-table-column>
            <el-table-column label="置信度" width="160">
              <template #default="{ row }">
                <el-progress :percentage="toPct(row.confidence)" :stroke-width="10" />
              </template>
            </el-table-column>
            <el-table-column label="生效区间" min-width="220">
              <template #default="{ row }">
                <span class="text-muted">{{ formatTime(row.valid_from) }} ~ {{ formatTime(row.valid_to) }}</span>
              </template>
            </el-table-column>
            <el-table-column label="确认时间" width="180">
              <template #default="{ row }">{{ formatTime(row.aligned_at) }}</template>
            </el-table-column>
            <template #empty>
              <el-empty description="暂无已确认对齐" />
            </template>
          </el-table>
        </el-tab-pane>
      </el-tabs>
    </div>

    <el-dialog v-model="confirmDialog" title="确认对齐" width="420px">
      <el-form label-width="90px">
        <el-form-item label="对齐 ID">
          <span class="mono">{{ current?.id }}</span>
        </el-form-item>
        <el-form-item label="确认人" required>
          <el-input v-model="confirmedBy" placeholder="请输入确认人" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="confirmDialog = false">取消</el-button>
        <el-button type="primary" :loading="confirming" @click="submitConfirm">确认</el-button>
      </template>
    </el-dialog>
  </div>
</template>
