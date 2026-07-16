<script setup>
import { ref, computed, onMounted } from 'vue'
import { api } from '../api'
import UsersTab from './UsersTab.vue'
import BucketsTab from './BucketsTab.vue'
import AdvancedTab from './AdvancedTab.vue'

const accounts = ref([])
const account = ref('')
const tab = ref('')
const err = ref('')
const gitMsg = ref('')

const meta = computed(() => accounts.value.find((a) => a.id === account.value) || null)
const supportsDelete = computed(() => meta.value && meta.value.type === 's3')

const tabs = computed(() => {
  if (!meta.value) return []
  const t = []
  if (meta.value.type === 'ovhapi') t.push({ id: 'users', label: 'Utilisateurs' })
  t.push({ id: 'buckets', label: 'Buckets' })
  t.push({ id: 'advanced', label: 'Avancé' })
  return t
})

function onAccount() {
  gitMsg.value = ''
  tab.value = tabs.value.length ? tabs.value[0].id : ''
}

async function gitRefresh() {
  gitMsg.value = ''
  try {
    const r = await api.gitRefresh()
    gitMsg.value = 'git HEAD ' + (r.head || '').slice(0, 10)
  } catch (e) {
    gitMsg.value = 'git: ' + e.message
  }
}

onMounted(async () => {
  try {
    accounts.value = await api.accounts()
    if (accounts.value.length) {
      account.value = accounts.value[0].id
      onAccount()
    }
  } catch (e) {
    err.value = e.message
  }
})
</script>

<template>
  <div class="container">
    <div class="row" style="justify-content: space-between; align-items: flex-end">
      <div class="field">
        <label>Compte</label>
        <select v-model="account" @change="onAccount">
          <option v-for="a in accounts" :key="a.id" :value="a.id">{{ a.id }} ({{ a.type }})</option>
        </select>
      </div>
      <div class="row" style="align-items:center">
        <span class="muted" v-if="gitMsg" style="font-size:12px">{{ gitMsg }}</span>
        <button @click="gitRefresh" title="git pull">↻ git</button>
      </div>
    </div>
    <p class="muted" v-if="meta" style="margin-top:6px">
      Backend <strong>{{ meta.type }}</strong> · {{ meta.label }} · cibles = {{ meta.targetGroup }}
    </p>

    <div class="tabs" v-if="tabs.length">
      <button v-for="t in tabs" :key="t.id" class="tab" :class="{ active: tab === t.id }" @click="tab = t.id">{{ t.label }}</button>
    </div>

    <div class="msg err" v-if="err">{{ err }}</div>

    <div class="panel" v-if="meta">
      <UsersTab v-if="tab === 'users'" :account="account" :kinds="meta.kinds" :supports-delete="supportsDelete" />
      <BucketsTab v-else-if="tab === 'buckets'" :account="account" :meta="meta" :supports-delete="supportsDelete" />
      <AdvancedTab v-else-if="tab === 'advanced'" :account="account" :kinds="meta.kinds" :target-group="meta.targetGroup" :supports-delete="supportsDelete" />
    </div>
  </div>
</template>
