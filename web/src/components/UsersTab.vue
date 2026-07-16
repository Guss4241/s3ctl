<script setup>
import { ref, onMounted, watch } from 'vue'
import { api } from '../api'
import TargetDetail from './TargetDetail.vue'

const props = defineProps({
  account: { type: String, required: true },
  kinds: { type: Array, default: () => ['policy'] },
  supportsDelete: { type: Boolean, default: false },
})

const items = ref([])
const selected = ref('')
const busy = ref(false)
const err = ref('')
const ok = ref('')
const confirmBulk = ref(false)

async function loadOverview() {
  err.value = ''
  busy.value = true
  try {
    const r = await api.overview(props.account)
    items.value = r.items || []
  } catch (e) {
    err.value = e.message
  } finally {
    busy.value = false
  }
}

function select(name) {
  selected.value = selected.value === name ? '' : name
}

async function syncAllToGit() {
  err.value = ''
  ok.value = ''
  busy.value = true
  try {
    const r = await api.gitSaveAll(props.account, { openPR: false })
    ok.value = `${r.saved} policy(s) enregistrées dans git — branche ${r.result.branch}` + (r.result.pushed ? ' (pushée)' : '')
    await loadOverview()
  } catch (e) {
    err.value = e.message
  } finally {
    busy.value = false
  }
}

async function syncAllFromGit() {
  err.value = ''
  ok.value = ''
  busy.value = true
  try {
    const r = await api.applyAllFromGit(props.account, { confirm: true })
    ok.value = `${r.applied} policy(s) appliquée(s) depuis git.`
    confirmBulk.value = false
    await loadOverview()
  } catch (e) {
    err.value = e.message
  } finally {
    busy.value = false
  }
}

const driftCount = () => items.value.filter((i) => i.sync.policy && i.sync.policy !== 'in_sync' && i.sync.policy !== 'both_absent').length

watch(() => props.account, () => { selected.value = ''; loadOverview() })
onMounted(loadOverview)
</script>

<template>
  <div>
    <div class="row" style="justify-content: space-between; align-items: center">
      <h2 style="margin:0; text-transform:none; letter-spacing:0; font-size:15px">Utilisateurs</h2>
      <div class="row">
        <button :disabled="busy" @click="syncAllToGit">⭱ Tout enregistrer vers git</button>
        <button :disabled="busy" @click="confirmBulk = true">⭳ Tout appliquer depuis git</button>
        <button :disabled="busy" @click="loadOverview" title="rafraîchir">↻</button>
      </div>
    </div>

    <div class="msg err" v-if="err">{{ err }}</div>
    <div class="msg ok" v-if="ok">{{ ok }}</div>

    <table class="tbl">
      <thead>
        <tr><th>Utilisateur</th><th>Description</th><th>État git</th></tr>
      </thead>
      <tbody>
        <tr v-for="it in items" :key="it.target" class="clickable" @click="select(it.target)">
          <td><strong>{{ it.target }}</strong></td>
          <td class="muted">{{ it.description !== it.target ? it.description : '' }}</td>
          <td><span class="badge" :class="it.sync.policy">{{ it.sync.policy }}</span></td>
        </tr>
        <tr v-if="!items.length && !busy"><td colspan="3" class="muted">Aucun utilisateur.</td></tr>
      </tbody>
    </table>

    <div class="overlay" v-if="selected">
      <div class="modal wide">
        <div class="modal-head">
          <h3>Policy — {{ selected }}</h3>
          <button class="close" @click="selected = ''">×</button>
        </div>
        <TargetDetail :account="account" :target="selected" :kinds="kinds" :supports-delete="supportsDelete" @changed="loadOverview" />
      </div>
    </div>

    <div class="overlay" v-if="confirmBulk">
      <div class="modal">
        <h3>Appliquer tout depuis git ?</h3>
        <p>Les policies déclarées dans git seront écrites sur le live pour les cibles qui divergent
          (<strong>{{ driftCount() }}</strong> en écart actuellement). Les cibles alignées sont ignorées.</p>
        <p class="muted">Cette opération écrit sur le backend réel.</p>
        <div class="actions">
          <button @click="confirmBulk = false">Annuler</button>
          <button class="primary" :disabled="busy" @click="syncAllFromGit">Confirmer</button>
        </div>
      </div>
    </div>
  </div>
</template>
