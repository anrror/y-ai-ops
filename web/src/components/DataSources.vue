<script setup>
import { ref, computed, onMounted, watch } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Plus, Delete } from '@element-plus/icons-vue'
import { api } from '../api'

const props = defineProps({
  refreshTick: { type: Number, default: 0 }
})

const loading = ref(false)
const rows = ref([])

const typeOptions = [
  { value: 'mysql', label: 'MySQL' },
  { value: 'pgsql', label: 'PostgreSQL' },
  { value: 'redis', label: 'Redis' },
  { value: 'k8s', label: 'Kubernetes' }
]

const typeLabel = (t) => typeOptions.find((o) => o.value === t)?.label || t

const dialogVisible = ref(false)
const submitting = ref(false)
const form = ref({ name: '', type: 'mysql', dsn: '', addr: '', password: '', kubeconfigPath: '', namespace: '' })

// k8s 使用 kubeconfigPath+namespace，其余使用 DSN（可另配 addr+password）。
const isK8s = computed(() => form.value.type === 'k8s')

const submitBody = computed(() => {
  const f = form.value
  if (isK8s.value) {
    return { name: f.name, type: f.type, kubeconfigPath: f.kubeconfigPath, namespace: f.namespace }
  }
  return { name: f.name, type: f.type, dsn: f.dsn, addr: f.addr, password: f.password }
})

async function load() {
  loading.value = true
  try {
    rows.value = (await api.getDatasources()) || []
  } catch (e) {
    ElMessage.error(`数据源加载失败：${e.message}`)
  } finally {
    loading.value = false
  }
}

function openDialog() {
  form.value = { name: '', type: 'mysql', dsn: '', addr: '', password: '', kubeconfigPath: '', namespace: '' }
  dialogVisible.value = true
}

async function submit() {
  if (!form.value.name.trim()) {
    ElMessage.warning('请填写名称')
    return
  }
  submitting.value = true
  try {
    await api.createDatasource(submitBody.value)
    ElMessage.success('数据源已录入')
    dialogVisible.value = false
    load()
  } catch (e) {
    ElMessage.error(`录入失败：${e.message}`)
  } finally {
    submitting.value = false
  }
}

async function remove(row) {
  try {
    await ElMessageBox.confirm(`确认删除数据源「${row.name}」？`, '删除确认', {
      type: 'warning',
      confirmButtonText: '删除',
      cancelButtonText: '取消'
    })
  } catch {
    return
  }
  try {
    await api.deleteDatasource(row.name)
    ElMessage.success('已删除')
    load()
  } catch (e) {
    ElMessage.error(`删除失败：${e.message}`)
  }
}

onMounted(load)
watch(() => props.refreshTick, load)
</script>

<template>
  <div class="module-card">
    <div class="card-head">
      <h3>数据源总览</h3>
      <el-button type="primary" :icon="Plus" @click="openDialog">录入数据源</el-button>
    </div>
    <div class="card-body" v-loading="loading">
      <el-table :data="rows" stripe>
        <el-table-column prop="name" label="名称" min-width="160" show-overflow-tooltip />
        <el-table-column label="类型" width="130">
          <template #default="{ row }">
            <el-tag size="small" type="info">{{ typeLabel(row.type) }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column label="健康状态" width="110">
          <template #default="{ row }">
            <el-tag size="small" :type="row.healthy ? 'success' : 'danger'">
              {{ row.healthy ? '健康' : '异常' }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="error" label="错误" min-width="180" show-overflow-tooltip>
          <template #default="{ row }">{{ row.error || '-' }}</template>
        </el-table-column>
        <el-table-column prop="describe" label="描述" min-width="220" show-overflow-tooltip>
          <template #default="{ row }">{{ row.describe || '-' }}</template>
        </el-table-column>
        <el-table-column label="操作" width="90" fixed="right">
          <template #default="{ row }">
            <el-button type="danger" link :icon="Delete" @click="remove(row)">删除</el-button>
          </template>
        </el-table-column>
        <template #empty>
          <el-empty description="暂无数据源" />
        </template>
      </el-table>
    </div>

    <el-dialog v-model="dialogVisible" title="录入数据源" width="520px">
      <el-form :model="form" label-width="110px">
        <el-form-item label="名称" required>
          <el-input v-model="form.name" placeholder="数据源名称" />
        </el-form-item>
        <el-form-item label="类型" required>
          <el-select v-model="form.type" style="width: 100%">
            <el-option v-for="o in typeOptions" :key="o.value" :label="o.label" :value="o.value" />
          </el-select>
        </el-form-item>

        <template v-if="isK8s">
          <el-form-item label="kubeconfigPath">
            <el-input v-model="form.kubeconfigPath" placeholder="/path/to/kubeconfig" />
          </el-form-item>
          <el-form-item label="namespace">
            <el-input v-model="form.namespace" placeholder="default" />
          </el-form-item>
        </template>
        <template v-else>
          <el-form-item label="DSN">
            <el-input
              v-model="form.dsn"
              type="textarea"
              :rows="2"
              placeholder="例如 mysql://user:pass@host:3306/db"
            />
          </el-form-item>
          <el-form-item label="地址 addr">
            <el-input v-model="form.addr" placeholder="host:port（可选）" />
          </el-form-item>
          <el-form-item label="密码">
            <el-input v-model="form.password" type="password" show-password placeholder="（可选）" />
          </el-form-item>
        </template>
      </el-form>
      <template #footer>
        <el-button @click="dialogVisible = false">取消</el-button>
        <el-button type="primary" :loading="submitting" @click="submit">保存</el-button>
      </template>
    </el-dialog>
  </div>
</template>
