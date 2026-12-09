<script setup>
import { ref, computed, markRaw } from 'vue'
import { Refresh, Coin, Document, Connection, Bell, ChatDotRound } from '@element-plus/icons-vue'
import DataSources from './components/DataSources.vue'
import Audit from './components/Audit.vue'
import Alignments from './components/Alignments.vue'
import Enrichments from './components/Enrichments.vue'
import Sessions from './components/Sessions.vue'

const modules = [
  { index: 'datasources', label: '数据源', icon: markRaw(Coin), component: markRaw(DataSources) },
  { index: 'audit', label: '审计', icon: markRaw(Document), component: markRaw(Audit) },
  { index: 'alignments', label: '对齐待确认', icon: markRaw(Connection), component: markRaw(Alignments) },
  { index: 'enrichments', label: '告警富化', icon: markRaw(Bell), component: markRaw(Enrichments) },
  { index: 'sessions', label: '会话记录', icon: markRaw(ChatDotRound), component: markRaw(Sessions) }
]

const active = ref('datasources')
const refreshTick = ref(0)

const current = computed(() => modules.find((m) => m.index === active.value)?.component)

function refresh() {
  refreshTick.value++
}
</script>

<template>
  <div class="layout">
    <header class="app-header">
      <div class="brand">
        <span class="logo-dot"></span>
        <span>AI 智能运维平台</span>
      </div>
      <el-button :icon="Refresh" @click="refresh">刷新</el-button>
    </header>
    <div class="layout-body">
      <aside class="app-sidebar">
        <el-menu :default-active="active" @select="(i) => (active = i)">
          <el-menu-item v-for="m in modules" :key="m.index" :index="m.index">
            <el-icon><component :is="m.icon" /></el-icon>
            <span>{{ m.label }}</span>
          </el-menu-item>
        </el-menu>
      </aside>
      <main class="app-main">
        <component :is="current" :refresh-tick="refreshTick" />
      </main>
    </div>
  </div>
</template>

<style scoped>
.layout {
  height: 100%;
  display: flex;
  flex-direction: column;
}
.layout-body {
  flex: 1;
  display: flex;
  min-height: 0;
}
</style>
