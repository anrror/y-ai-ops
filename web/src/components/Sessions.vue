<script setup>
import { ref, onMounted, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { api } from '../api'
import { formatTime } from '../utils'

const props = defineProps({
  refreshTick: { type: Number, default: 0 }
})

const activeTab = ref('sessions')
const loading = ref(false)
const sessions = ref([])
const tasks = ref([])

const taskStatus = {
  pending: { label: '待处理', type: 'info' },
  running: { label: '执行中', type: 'primary' },
  done: { label: '已完成', type: 'success' },
  failed: { label: '失败', type: 'danger' },
  rejected: { label: '已拒绝', type: 'warning' }
}

const sessionStatus = {
  active: { label: '活跃', type: 'success' },
  closed: { label: '已关闭', type: 'info' },
  idle: { label: '空闲', type: 'warning' }
}

function statusOf(map, s) {
  return map[s] || { label: s || '-', type: 'info' }
}

async function load() {
  loading.value = true
  try {
    const [s, t] = await Promise.all([api.getSessions(), api.getTasks()])
    sessions.value = s || []
    tasks.value = t || []
  } catch (e) {
    ElMessage.error(`会话数据加载失败：${e.message}`)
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
      <h3>会话记录</h3>
    </div>
    <div class="card-body" v-loading="loading">
      <el-tabs v-model="activeTab">
        <el-tab-pane label="会话" name="sessions">
          <el-table :data="sessions" stripe>
            <el-table-column prop="id" label="ID" min-width="120" show-overflow-tooltip />
            <el-table-column prop="channel" label="渠道" width="110">
              <template #default="{ row }">{{ row.channel || '-' }}</template>
            </el-table-column>
            <el-table-column prop="channel_ref" label="渠道引用" min-width="140" show-overflow-tooltip>
              <template #default="{ row }">{{ row.channel_ref || '-' }}</template>
            </el-table-column>
            <el-table-column prop="identity_id" label="身份 ID" min-width="140" show-overflow-tooltip>
              <template #default="{ row }">{{ row.identity_id || '-' }}</template>
            </el-table-column>
            <el-table-column label="状态" width="100">
              <template #default="{ row }">
                <el-tag size="small" :type="statusOf(sessionStatus, row.status).type">
                  {{ statusOf(sessionStatus, row.status).label }}
                </el-tag>
              </template>
            </el-table-column>
            <el-table-column prop="context" label="上下文" min-width="200" show-overflow-tooltip>
              <template #default="{ row }">{{ row.context || '-' }}</template>
            </el-table-column>
            <el-table-column label="创建时间" width="180">
              <template #default="{ row }">{{ formatTime(row.created_at) }}</template>
            </el-table-column>
            <el-table-column label="最后活跃" width="180">
              <template #default="{ row }">{{ formatTime(row.last_active_at) }}</template>
            </el-table-column>
            <template #empty>
              <el-empty description="暂无会话" />
            </template>
          </el-table>
        </el-tab-pane>

        <el-tab-pane label="任务" name="tasks">
          <el-table :data="tasks" stripe>
            <el-table-column prop="id" label="ID" min-width="120" show-overflow-tooltip />
            <el-table-column prop="session_id" label="会话 ID" min-width="120" show-overflow-tooltip>
              <template #default="{ row }">{{ row.session_id || '-' }}</template>
            </el-table-column>
            <el-table-column prop="intent" label="意图" min-width="140" show-overflow-tooltip>
              <template #default="{ row }">{{ row.intent || '-' }}</template>
            </el-table-column>
            <el-table-column label="状态" width="100">
              <template #default="{ row }">
                <el-tag size="small" :type="statusOf(taskStatus, row.status).type">
                  {{ statusOf(taskStatus, row.status).label }}
                </el-tag>
              </template>
            </el-table-column>
            <el-table-column prop="input" label="输入" min-width="200" show-overflow-tooltip>
              <template #default="{ row }">{{ row.input || '-' }}</template>
            </el-table-column>
            <el-table-column prop="result" label="结果" min-width="200" show-overflow-tooltip>
              <template #default="{ row }">{{ row.result || '-' }}</template>
            </el-table-column>
            <el-table-column prop="error_reason" label="失败原因" min-width="160" show-overflow-tooltip>
              <template #default="{ row }">{{ row.error_reason || '-' }}</template>
            </el-table-column>
            <el-table-column label="创建时间" width="180">
              <template #default="{ row }">{{ formatTime(row.created_at) }}</template>
            </el-table-column>
            <template #empty>
              <el-empty description="暂无任务" />
            </template>
          </el-table>
        </el-tab-pane>
      </el-tabs>
    </div>
  </div>
</template>
