<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { ArrowDownToLine, ArrowUpToLine, Loader2 } from 'lucide-vue-next'
import Dialog from '@/components/ui/Dialog.vue'
import Button from '@/components/ui/Button.vue'
import { api, type Profile } from '@/lib/api'
import { toast } from '@/lib/toast'

const props = defineProps<{ profile: Profile }>()
const emit = defineEmits<{ close: []; saved: [] }>()
const before = ref('')
const after = ref('')
const initial = ref({ before: '', after: '', revision: '' })
const kind = ref<keyof typeof types>('DOMAIN-SUFFIX')
const value = ref('')
const target = ref('DIRECT')
const builtins: Record<string, string> = {
  DIRECT: '直接连接 (DIRECT)', REJECT: '拦截请求 (REJECT)',
  'REJECT-DROP': '丢弃请求 (REJECT-DROP)', PASS: '跳过此项 (PASS)',
}
const targets = ref<string[]>([])
const groups = ref<string[]>([])
const loading = ref(true)
const types = {
  'DOMAIN-SUFFIX': ['匹配域名后缀', 'example.com'],
  DOMAIN: ['匹配完整域名', 'www.example.com'],
  'DOMAIN-KEYWORD': ['匹配域名关键词', 'example'],
  'IP-CIDR': ['匹配 IPv4 网段', '192.0.2.0/24'],
  'IP-CIDR6': ['匹配 IPv6 网段', '2001:db8::/32'],
  GEOSITE: ['匹配域名分类', 'github'],
  GEOIP: ['匹配 IP 所属地区', 'CN'],
  'PROCESS-NAME': ['匹配进程名称', 'chrome.exe'],
  'DST-PORT': ['匹配目标端口', '443'],
  'RULE-SET': ['匹配已定义的规则集', 'my-rules'],
} as const
const error = ref('')
const saving = ref(false)
const lines = (text: string) => text.split(/\r?\n/).map(s => s.trim()).filter(Boolean)
const changed = computed(() => before.value !== initial.value.before || after.value !== initial.value.after)

onMounted(async () => {
  try {
    const data = await api.getProfileRules(props.profile.id)
    before.value = data.prependRules.join('\n')
    after.value = data.appendRules.join('\n')
    initial.value = { before: before.value, after: after.value, revision: data.revision }
    groups.value = data.groups
    targets.value = data.nodes
  } catch (e: any) {
    error.value = '策略列表加载失败，请重新打开。' + e.message
  } finally {
    loading.value = false
  }
})

function add(position: 'before' | 'after') {
  const list = position === 'before' ? before : after
  const rule = [kind.value, value.value.trim(), target.value.trim()].join(',')
  list.value = [...lines(list.value), rule].join('\n')
  value.value = ''
  error.value = ''
}

async function save() {
  if (value.value.trim()) {
    error.value = '还有未添加的匹配内容，请先添加到前置或后置规则，或清空匹配内容。'
    return
  }
  saving.value = true
  error.value = ''
  try {
    await api.updateProfile(props.profile.id, { ruleRevision: initial.value.revision, prependRules: lines(before.value), appendRules: lines(after.value) })
    toast.success('规则已保存')
    emit('saved')
  } catch (e: any) {
    error.value = e.message
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <Dialog :open="true" :title="'编辑规则 · ' + profile.name" description="仅用于此配置，更新订阅后保留。每行一条，可直接粘贴、调整顺序或删除。"
    @update:open="open => { if (!open && !saving) emit('close') }">
    <fieldset class="space-y-4 min-w-0" :disabled="loading || saving || !initial.revision">
      <div class="rounded-lg border bg-muted/30 p-3 space-y-3">
        <div class="grid gap-2 sm:grid-cols-[1.6fr_1fr_1.3fr]">
          <label>规则类型
            <select v-model="kind">
              <option v-for="(info, code) in types" :key="code" :value="code">{{ info[0] }}（{{ code }}）</option>
            </select>
          </label>
          <label>匹配内容<input v-model="value" :placeholder="'例如 ' + types[kind][1]" /></label>
          <label>代理策略
            <select v-model="target" :disabled="loading">
              <optgroup label="内置策略">
                <option v-for="(label, key) in builtins" :key="key" :value="key">{{ label }}</option>
              </optgroup>
              <optgroup v-if="groups.length" label="策略组">
                <option v-for="name in groups" :key="name" :value="name">{{ name }}</option>
              </optgroup>
              <optgroup v-if="targets.length" label="节点">
                <option v-for="name in targets" :key="name" :value="name">{{ name }}</option>
              </optgroup>
            </select>
          </label>
        </div>
        <div class="flex flex-wrap gap-2">
          <Button size="sm" :disabled="!value.trim() || !target.trim()" @click="add('before')"><ArrowUpToLine class="size-4" />添加前置规则</Button>
          <Button size="sm" variant="outline" :disabled="!value.trim() || !target.trim()" @click="add('after')"><ArrowDownToLine class="size-4" />添加后置规则</Button>
        </div>
      </div>
      <label>前置规则 · {{ lines(before).length }} 条
        <span class="text-muted-foreground">优先于模板或订阅规则</span>
        <textarea v-model="before" spellcheck="false" rows="4" placeholder="DOMAIN-SUFFIX,example.com,DIRECT" />
      </label>
      <label>后置规则 · {{ lines(after).length }} 条
        <span class="text-muted-foreground">在普通规则之后、首条 MATCH 或 FINAL 之前匹配</span>
        <textarea v-model="after" spellcheck="false" rows="4" placeholder="DOMAIN,ads.example.com,REJECT" />
      </label>
      <p v-if="error" role="alert" class="text-sm text-destructive break-all">{{ error }}</p>
      <div class="flex justify-end gap-2">
        <Button variant="outline" @click="emit('close')">取消</Button>
        <Button :disabled="!changed || saving" @click="save"><Loader2 v-if="saving" class="size-4 animate-spin" />保存并应用</Button>
      </div>
    </fieldset>
  </Dialog>
</template>

<style scoped>
label { display: block; min-width: 0; font-size: .825rem; font-weight: 500; }
span { font-size: .75rem; font-weight: normal; margin-left: .5rem; }
input, select, textarea {
  display: block; width: 100%; margin-top: .35rem; padding: .5rem;
  border: 1px solid var(--border); border-radius: .45rem;
  background: var(--background); outline-color: var(--primary); font-weight: normal;
}
textarea { font-family: ui-monospace, monospace; resize: vertical; }
</style>
