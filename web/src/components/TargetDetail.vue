<script setup>
import { ref, computed, watch, onMounted } from 'vue'
import { api } from '../api'
import DiffView from './DiffView.vue'

const props = defineProps({
  account: { type: String, required: true },
  target: { type: String, required: true },
  kinds: { type: Array, default: () => ['policy'] },
  supportsDelete: { type: Boolean, default: false },
})
const emit = defineEmits(['changed'])

const kind = ref(props.kinds[0] || 'policy')
const drift = ref(null)
const editor = ref('')
const busy = ref(false)
const err = ref('')
const ok = ref('')
const modal = ref(null)
const gitMessage = ref('')
const gitOpenPR = ref(false)
const saveResult = ref(null)

const currentDrift = computed(() => (drift.value ? drift.value[kind.value] : null))

function flash(o, e) {
  ok.value = o || ''
  err.value = e || ''
}

async function load() {
  flash('', '')
  drift.value = null
  saveResult.value = null
  if (!props.target) return
  busy.value = true
  try {
    drift.value = await api.drift(props.account, props.target)
    await loadEditor()
  } catch (e) {
    err.value = e.message
  } finally {
    busy.value = false
  }
}

async function loadEditor() {
  try {
    const live = await api.live(props.account, props.target, kind.value)
    if (live.present && live.raw !== undefined) {
      editor.value = JSON.stringify(live.raw, null, 2)
    } else {
      // Pas de live : on part d'un document vide minimal.
      editor.value = kind.value === 'cors' ? '{\n  "CORSRules": []\n}' : '{\n  "Statement": []\n}'
    }
  } catch (e) {
    err.value = e.message
  }
}

function parseEditor() {
  try {
    return { doc: JSON.parse(editor.value), error: null }
  } catch (e) {
    return { doc: null, error: 'JSON invalide: ' + e.message }
  }
}

async function preview(source) {
  flash('', '')
  const payload = { kind: kind.value, action: 'put', source }
  if (source === 'inline') {
    const { doc, error } = parseEditor()
    if (error) {
      err.value = error
      return
    }
    payload.document = doc
  }
  busy.value = true
  try {
    const r = await api.preview(props.account, props.target, payload)
    modal.value = { title: `Appliquer ${kind.value} sur ${props.target} (${source})`, diff: r.drift.unifiedDiff, status: r.drift.status, token: r.confirmToken, action: 'put', source }
  } catch (e) {
    err.value = e.message
  } finally {
    busy.value = false
  }
}

async function previewDelete() {
  flash('', '')
  busy.value = true
  try {
    const r = await api.preview(props.account, props.target, { kind: kind.value, action: 'delete' })
    modal.value = { title: `SUPPRIMER ${kind.value} sur ${props.target}`, diff: r.drift.unifiedDiff, status: r.drift.status, token: r.confirmToken, action: 'delete' }
  } catch (e) {
    err.value = e.message
  } finally {
    busy.value = false
  }
}

async function confirmModal() {
  const m = modal.value
  busy.value = true
  try {
    if (m.action === 'delete') {
      await api.applyDelete(props.account, props.target, { kind: kind.value, confirmToken: m.token })
    } else {
      const payload = { kind: kind.value, source: m.source, confirmToken: m.token }
      if (m.source === 'inline') payload.document = parseEditor().doc
      await api.apply(props.account, props.target, payload)
    }
    modal.value = null
    flash('Opération appliquée.', '')
    emit('changed')
    await load()
  } catch (e) {
    modal.value = null
    err.value = e.message
  } finally {
    busy.value = false
  }
}

async function saveToGit(source) {
  flash('', '')
  saveResult.value = null
  const payload = { kind: kind.value, source, openPR: gitOpenPR.value }
  if (source === 'inline') {
    const { doc, error } = parseEditor()
    if (error) {
      err.value = error
      return
    }
    payload.document = doc
  }
  if (gitMessage.value) payload.message = gitMessage.value
  busy.value = true
  try {
    saveResult.value = await api.gitSave(props.account, props.target, payload)
    ok.value = 'Enregistré dans git (branche ' + saveResult.value.branch + ').'
    emit('changed')
  } catch (e) {
    err.value = e.message
  } finally {
    busy.value = false
  }
}

watch(() => [props.account, props.target], load)
watch(() => props.kinds, (k) => { if (!k.includes(kind.value)) kind.value = k[0] || 'policy' })
onMounted(load)
</script>

<template>
  <div>
    <div class="row" v-if="kinds.length > 1" style="margin-bottom: 12px">
      <div class="field">
        <label>Objet</label>
        <select v-model="kind" @change="loadEditor">
          <option v-for="k in kinds" :key="k" :value="k">{{ k === 'policy' ? 'Policy' : 'CORS' }}</option>
        </select>
      </div>
    </div>

    <div class="msg err" v-if="err">{{ err }}</div>
    <div class="msg ok" v-if="ok">{{ ok }}</div>

    <div v-if="currentDrift" style="margin-bottom: 14px">
      <p style="margin:0 0 8px">État git : <span class="badge" :class="currentDrift.status">{{ currentDrift.status }}</span></p>
      <DiffView :diff="currentDrift.unifiedDiff" v-if="['drift','live_absent','desired_absent'].includes(currentDrift.status)" />
    </div>

    <label class="muted" style="font-size:12px">Policy ({{ kind }})</label>
    <textarea v-model="editor" spellcheck="false"></textarea>
    <div class="row" style="margin-top: 12px">
      <button class="primary" :disabled="busy" @click="preview('inline')">Appliquer (éditeur)</button>
      <button :disabled="busy" @click="preview('git')">Appliquer depuis git</button>
      <button class="danger" v-if="supportsDelete" :disabled="busy" @click="previewDelete">Supprimer…</button>
    </div>

    <div style="margin-top:18px; border-top:1px solid var(--border); padding-top:14px">
      <div class="row">
        <div class="field" style="flex:1; min-width:200px">
          <label>Message de commit (optionnel)</label>
          <input v-model="gitMessage" placeholder="s3ctl: maj ACL…" />
        </div>
        <label class="field" style="flex-direction:row; align-items:center; gap:6px">
          <input type="checkbox" v-model="gitOpenPR" style="width:auto" /> PR
        </label>
      </div>
      <div class="row" style="margin-top:10px">
        <button :disabled="busy" @click="saveToGit('live')">Live → git</button>
        <button :disabled="busy" @click="saveToGit('inline')">Éditeur → git</button>
      </div>
      <div class="msg ok" v-if="saveResult" style="font-family:var(--mono); font-size:12px">
        branche <strong>{{ saveResult.branch }}</strong> · commit {{ (saveResult.commitSha||'').slice(0,10) }}
        · push: {{ saveResult.pushed ? 'ok' : 'non' }}
        <template v-if="saveResult.prUrl"> · <a :href="saveResult.prUrl" target="_blank">PR</a></template>
      </div>
    </div>

    <div class="overlay" v-if="modal">
      <div class="modal">
        <h3>{{ modal.title }}</h3>
        <p>Statut résultant : <span class="badge" :class="modal.status">{{ modal.status }}</span></p>
        <DiffView :diff="modal.diff" />
        <div class="actions">
          <button @click="modal = null">Annuler</button>
          <button :class="modal.action === 'delete' ? 'danger' : 'primary'" :disabled="busy" @click="confirmModal">
            {{ modal.action === 'delete' ? 'Confirmer la suppression' : 'Confirmer et appliquer' }}
          </button>
        </div>
      </div>
    </div>
  </div>
</template>
