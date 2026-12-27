<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { ChevronDown, Pause, Play, Search, Trash2, X } from 'lucide-vue-next'
import Button from '@/components/ui/Button.vue'
import Card from '@/components/ui/Card.vue'
import Badge from '@/components/ui/Badge.vue'
import { wsUrl } from '@/lib/api'

interface LogEntry {
  time: string
  type: string
  payload: string
}

const logs = ref<LogEntry[]>([])
const level = ref('info')
const paused = ref(false)
const search = ref('')
let ws: WebSocket | null = null

const filteredLogs = computed(() => {
  const q = search.value.trim().toLowerCase()
  if (!q) return logs.value
  return logs.value.filter(
    (l) => l.payload.toLowerCase().includes(q) || l.type.toLowerCase().includes(q)
  )
})

function connect() {
  ws?.close()
  ws = new WebSocket(wsUrl(`/api/mihomo/logs?level=${level.value}`))
  ws.onmessage = (ev) => {
    if (paused.value) return
    try {
      const d = JSON.parse(ev.data)
      logs.value.unshift({
        time: new Date().toLocaleTimeString('zh-CN', { hour12: false }),
        type: d.type || 'info',
        payload: d.payload || '',
      })
      if (logs.value.length > 300) logs.value.pop()
    } catch {}
  }
}

function levelVariant(t: string) {
  if (t === 'error') return 'destructive'
  if (t === 'warning') return 'warning'
  if (t === 'debug') return 'secondary'
  return 'default'
}

watch(level, connect)
onMounted(connect)
onUnmounted(() => ws?.close())
</script>

<template>
  <div class="space-y-5">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <div>
        <h1 class="text-2xl font-bold tracking-tight">内核实时日志</h1>
        <p class="text-sm text-muted-foreground mt-0.5">实时查看 mihomo 路由命中、DNS 解析与异常信息</p>
      </div>
      <div class="flex items-center gap-2 max-md:w-full flex-wrap">
        <div class="relative max-md:min-w-0 max-md:flex-1 max-md:basis-full">
          <Search class="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-muted-foreground" />
          <input
            v-model="search"
            type="text"
            placeholder="过滤日志关键词..."
            class="h-8 w-44 max-md:h-10 max-md:w-full rounded-lg border border-input bg-background pl-8 pr-7 text-xs focus:outline-none focus:ring-2 focus:ring-ring"
          />
          <button
            v-if="search"
            type="button"
            aria-label="清空搜索"
            @click="search = ''"
            class="absolute right-2 top-1/2 -translate-y-1/2 text-muted-foreground hover:text-foreground cursor-pointer"
          >
            <X class="h-3.5 w-3.5" />
          </button>
        </div>
        <div class="relative">
          <select
            v-model="level"
            class="appearance-none rounded-lg border border-input bg-background py-[7px] pl-2.5 pr-7 text-xs leading-4 focus:outline-none focus:ring-2 focus:ring-ring"
          >
            <option value="debug">Debug</option>
            <option value="info">Info</option>
            <option value="warning">Warning</option>
            <option value="error">Error</option>
          </select>
          <ChevronDown class="pointer-events-none absolute right-2 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-muted-foreground" />
        </div>
        <Button variant="outline" size="sm" @click="paused = !paused">
          <Play v-if="paused" class="h-3.5 w-3.5" />
          <Pause v-else class="h-3.5 w-3.5" />
          {{ paused ? '继续' : '暂停' }}
        </Button>
        <Button variant="outline" size="sm" :disabled="logs.length === 0" @click="logs = []">
          <Trash2 class="h-3.5 w-3.5" />
          清空
        </Button>
      </div>
    </div>

    <Card class="p-2.5 font-mono text-xs space-y-0.5 max-h-[70vh] overflow-y-auto bg-muted/20">
      <div v-if="filteredLogs.length === 0" class="py-12 text-center text-muted-foreground">
        {{ logs.length === 0 ? '等待内核日志输出...' : '没有匹配的日志记录' }}
      </div>
      <div
        v-for="(l, idx) in filteredLogs"
        :key="idx"
        class="flex max-md:flex-wrap items-start gap-2.5 rounded px-2 py-1 leading-relaxed transition-colors hover:bg-muted/50"
      >
        <span class="text-muted-foreground shrink-0 tabular-nums">{{ l.time }}</span>
        <Badge :variant="levelVariant(l.type)" class="shrink-0 uppercase text-[10px]">{{ l.type }}</Badge>
        <span class="max-md:w-full break-all">{{ l.payload }}</span>
      </div>
    </Card>
  </div>
</template>
