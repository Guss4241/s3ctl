<script setup>
import { ref, onMounted, watch } from 'vue'
import { api } from '../api'
import TargetDetail from './TargetDetail.vue'

const props = defineProps({
  account: { type: String, required: true },
  kinds: { type: Array, default: () => ['policy'] },
  targetGroup: { type: String, default: 'targets' },
  supportsDelete: { type: Boolean, default: false },
})

const targets = ref([])
const target = ref('')
const err = ref('')

const groupLabels = { buckets: 'Bucket', users: 'Utilisateur' }

async function loadTargets() {
  err.value = ''
  target.value = ''
  try {
    const r = await api.targets(props.account)
    targets.value = r.targets || []
    if (targets.value.length) target.value = targets.value[0].name
  } catch (e) {
    err.value = e.message
  }
}

watch(() => props.account, loadTargets)
onMounted(loadTargets)
</script>

<template>
  <div>
    <div class="row" style="margin-bottom: 14px">
      <div class="field">
        <label>{{ groupLabels[targetGroup] || 'Cible' }}</label>
        <select v-model="target">
          <option v-for="t in targets" :key="t.id" :value="t.name">
            {{ t.name }}<template v-if="t.description && t.description !== t.name"> — {{ t.description }}</template>
          </option>
        </select>
      </div>
    </div>
    <div class="msg err" v-if="err">{{ err }}</div>
    <TargetDetail v-if="target" :account="account" :target="target" :kinds="kinds" :supports-delete="supportsDelete" />
  </div>
</template>
