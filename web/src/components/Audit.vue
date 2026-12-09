<script setup>
import { ref, onMounted, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { api } from '../api'
import { formatTime } from '../utils'

const props = defineProps({
  refreshTick: { type: Number, default: 0 }
})

const loading = ref(false)
const rows = ref([])

async function load() {
  loading.value = true
  try {
    rows.value = (await api.getAudit()) || []
  } catch (e) {
    ElMessage.error(`审计记录加载失败：${e.message}`)
  } finally {
    loading.value = false
  }
}

onMounted(load)
watch(() => props.refreshTick, load)
</script>

<template>
  <div class="module-card">
    <div class="card-head">
      <h3>审计记录</h3>
    </div>
    <div class="card-body" v-loading="loading">
      <el-table :data="rows" stripe>
        <el-table-column prop="who" label="操作人" min-width="120" show-overflow-tooltip>
          <template #default="{ row }">{{ row.who || '-' }}</template>
        </el-table-column>
        <el-table-column label="时间" width="180">
          <template #default="{ row }">{{ formatTime(row.when) }}</template>
        </el-table-column>
        <el-table-column prop="what" label="动作" min-width="180" show-overflow-tooltip>
          <template #default="{ row }">{{ row.what || '-' }}</template>
        </el-table-column>
        <el-table-column prop="target" label="目标" min-width="160" show-overflow-tooltip>
          <template #default="{ row }">{{ row.target || '-' }}</template>
        </el-table-column>
        <el-table-column prop="source" label="来源" min-width="140" show-overflow-tooltip>
          <template #default="{ row }">{{ row.source || '-' }}</template>
        </el-table-column>
        <el-table-column label="结果" width="100">
          <template #default="{ row }">
            <el-tag size="small" :type="row.result === 'allowed' ? 'success' : 'danger'">
              {{ row.result === 'allowed' ? '允许' : '拒绝' }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="exposed_to" label="暴露对象" min-width="140" show-overflow-tooltip>
          <template #default="{ row }">{{ row.exposed_to || '-' }}</template>
        </el-table-column>
        <template #empty>
          <el-empty description="暂无审计记录" />
        </template>
      </el-table>
    </div>
  </div>
</template>
