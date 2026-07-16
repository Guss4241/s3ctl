<script setup>
import { ref, computed, onMounted, watch } from 'vue'
import { api } from '../api'
import DiffView from './DiffView.vue'
import TargetDetail from './TargetDetail.vue'

const props = defineProps({
  account: { type: String, required: true },
  meta: { type: Object, default: null },
  supportsDelete: { type: Boolean, default: false },
})

const isOVH = computed(() => props.meta && props.meta.type === 'ovhapi')

const buckets = ref([])
const selected = ref('')
const access = ref([])
const users = ref([])
const selectedUser = ref('')
const busy = ref(false)
const err = ref('')
const ok = ref('')

// Ajout d'accès.
const showAdd = ref(false)
const addUser = ref('')
const preset = ref('ro')
const actions = ref([])
const confirmModal = ref(null)

const S3_ACTIONS = [
  's3:GetObject', 's3:PutObject', 's3:DeleteObject', 's3:ListBucket',
  's3:ListBucketMultipartUploads', 's3:ListMultipartUploadParts',
  's3:AbortMultipartUpload', 's3:GetBucketLocation',
]
const PRESETS = {
  ro: ['s3:GetObject', 's3:ListBucket', 's3:GetBucketLocation'],
  rw: ['s3:GetObject', 's3:PutObject', 's3:DeleteObject', 's3:ListBucket', 's3:ListBucketMultipartUploads', 's3:ListMultipartUploadParts', 's3:AbortMultipartUpload', 's3:GetBucketLocation'],
  admin: ['s3:*'],
}

function flash(o, e) {
  ok.value = o || ''
  err.value = e || ''
}

async function loadBuckets() {
  flash('', '')
  selected.value = ''
  access.value = []
  busy.value = true
  try {
    const r = await api.bucketList(props.account)
    buckets.value = r.buckets || []
    if (isOVH.value) {
      const t = await api.targets(props.account)
      users.value = (t.targets || []).map((u) => u.name)
    }
  } catch (e) {
    err.value = e.message
  } finally {
    busy.value = false
  }
}

async function reloadAccess() {
  const r = await api.bucketAccess(props.account, selected.value)
  access.value = r.entries || []
}

async function selectBucket(name) {
  selectedUser.value = ''
  if (selected.value === name) {
    selected.value = ''
    return
  }
  selected.value = name
  access.value = []
  busy.value = true
  try {
    await reloadAccess()
  } catch (e) {
    err.value = e.message
  } finally {
    busy.value = false
  }
}

function selectUser(name) {
  if (!isOVH.value) return
  selectedUser.value = selectedUser.value === name ? '' : name
}

function openAdd() {
  addUser.value = users.value[0] || ''
  preset.value = 'ro'
  applyPreset()
  showAdd.value = true
}

function applyPreset() {
  actions.value = PRESETS[preset.value].slice()
}

function toggleAction(a) {
  const i = actions.value.indexOf(a)
  if (i >= 0) actions.value.splice(i, 1)
  else actions.value.push(a)
}

function sidFor(bucket) {
  return 's3ctl-' + bucket.replace(/[^a-zA-Z0-9]+/g, '-').replace(/^-+|-+$/g, '')
}

async function submitAdd() {
  flash('', '')
  if (!addUser.value || !actions.value.length) {
    err.value = 'Choisir un utilisateur et au moins une action.'
    return
  }
  busy.value = true
  try {
    const live = await api.live(props.account, addUser.value, 'policy')
    const pol = live.present && live.raw ? JSON.parse(JSON.stringify(live.raw)) : { Version: '2012-10-17', Statement: [] }
    if (!Array.isArray(pol.Statement)) pol.Statement = []
    const sid = sidFor(selected.value)
    pol.Statement = pol.Statement.filter((s) => s.Sid !== sid)
    pol.Statement.push({
      Sid: sid,
      Effect: 'Allow',
      Action: actions.value.slice(),
      Resource: ['arn:aws:s3:::' + selected.value, 'arn:aws:s3:::' + selected.value + '/*'],
    })
    const r = await api.preview(props.account, addUser.value, { kind: 'policy', action: 'put', source: 'inline', document: pol })
    confirmModal.value = { user: addUser.value, diff: r.drift.unifiedDiff, status: r.drift.status, token: r.confirmToken, doc: pol }
    showAdd.value = false
  } catch (e) {
    err.value = e.message
  } finally {
    busy.value = false
  }
}

async function confirmAdd() {
  busy.value = true
  try {
    await api.apply(props.account, confirmModal.value.user, {
      kind: 'policy', source: 'inline', document: confirmModal.value.doc, confirmToken: confirmModal.value.token,
    })
    ok.value = `Accès ajouté à ${confirmModal.value.user} sur ${selected.value}.`
    confirmModal.value = null
    await reloadAccess()
  } catch (e) {
    confirmModal.value = null
    err.value = e.message
  } finally {
    busy.value = false
  }
}

watch(() => props.account, loadBuckets)
onMounted(loadBuckets)
</script>

<template>
  <div>
    <div class="row" style="justify-content: space-between; align-items: center">
      <h2 style="margin:0; text-transform:none; letter-spacing:0; font-size:15px">Buckets</h2>
      <button :disabled="busy" @click="loadBuckets" title="rafraîchir">↻</button>
    </div>

    <div class="msg err" v-if="err">{{ err }}</div>
    <div class="msg ok" v-if="ok">{{ ok }}</div>

    <table class="tbl">
      <thead>
        <tr><th>Bucket</th><th>Région</th><th>État</th></tr>
      </thead>
      <tbody>
        <template v-for="b in buckets" :key="b.name">
          <tr class="clickable" :class="{ sel: selected === b.name }" @click="selectBucket(b.name)">
            <td><strong>{{ b.name }}</strong></td>
            <td class="muted">{{ b.region || '—' }}</td>
            <td>
              <span class="badge" :class="b.real ? 'in_sync' : 'live_absent'">{{ b.real ? 'réel' : 'référencé' }}</span>
              <span class="badge" v-if="b.referenced" style="margin-left:6px; background:transparent; color:var(--muted)">policy</span>
            </td>
          </tr>
          <tr v-if="selected === b.name" class="detail-row">
            <td colspan="3">
              <div class="row" style="justify-content: space-between; align-items:center">
                <strong>Accès à « {{ b.name }} »</strong>
                <button v-if="isOVH" class="primary" :disabled="busy" @click="openAdd">+ Ajouter l'accès d'un utilisateur</button>
              </div>
              <table class="tbl" style="margin-top:8px">
                <thead><tr><th>{{ isOVH ? 'Utilisateur' : 'Principal' }}</th><th>Effet</th><th>Actions</th></tr></thead>
                <tbody>
                  <tr v-for="(e, i) in access" :key="i" :class="{ clickable: isOVH, sel: selectedUser === e.principal }" @click="selectUser(e.principal)">
                    <td><strong>{{ e.principal }}</strong><span v-if="isOVH" class="muted" style="font-weight:400"> ✎</span></td>
                    <td><span class="badge" :class="e.effect === 'Deny' ? 'drift' : 'in_sync'">{{ e.effect }}</span></td>
                    <td class="muted" style="font-family:var(--mono); font-size:12px">{{ (e.actions || []).join(', ') }}</td>
                  </tr>
                  <tr v-if="!access.length && !busy"><td colspan="3" class="muted">Aucun accès explicite trouvé pour ce bucket.</td></tr>
                </tbody>
              </table>

            </td>
          </tr>
        </template>
        <tr v-if="!buckets.length && !busy"><td colspan="3" class="muted">Aucun bucket.</td></tr>
      </tbody>
    </table>

    <!-- Éditeur de policy d'un utilisateur (modale) -->
    <div class="overlay" v-if="selectedUser">
      <div class="modal wide">
        <div class="modal-head">
          <h3>Policy — {{ selectedUser }}</h3>
          <button class="close" @click="selectedUser = ''">×</button>
        </div>
        <TargetDetail :account="account" :target="selectedUser" :kinds="['policy']" :supports-delete="false" @changed="reloadAccess" />
      </div>
    </div>

    <!-- Ajout d'accès -->
    <div class="overlay" v-if="showAdd">
      <div class="modal">
        <h3>Ajouter l'accès à « {{ selected }} »</h3>
        <div class="field">
          <label>Utilisateur</label>
          <select v-model="addUser">
            <option v-for="u in users" :key="u" :value="u">{{ u }}</option>
          </select>
        </div>
        <div class="field" style="margin-top:10px">
          <label>Preset</label>
          <div class="row">
            <label v-for="pr in ['ro','rw','admin']" :key="pr" style="flex-direction:row; align-items:center; gap:5px">
              <input type="radio" :value="pr" v-model="preset" @change="applyPreset" style="width:auto" />
              {{ pr === 'ro' ? 'Lecture seule' : pr === 'rw' ? 'Lecture-écriture' : 'Admin (s3:*)' }}
            </label>
          </div>
        </div>
        <div class="field" style="margin-top:10px" v-if="preset !== 'admin'">
          <label>Actions</label>
          <div class="row" style="gap:10px">
            <label v-for="a in S3_ACTIONS" :key="a" style="flex-direction:row; align-items:center; gap:5px; font-size:12px">
              <input type="checkbox" :checked="actions.includes(a)" @change="toggleAction(a)" style="width:auto" /> {{ a }}
            </label>
          </div>
        </div>
        <p class="muted" style="font-size:12px; margin-top:10px">
          Un statement <code>{{ sidFor(selected) }}</code> sera ajouté/remplacé dans la policy de l'utilisateur, scopé à ce bucket.
        </p>
        <div class="actions">
          <button @click="showAdd = false">Annuler</button>
          <button class="primary" :disabled="busy" @click="submitAdd">Prévisualiser</button>
        </div>
      </div>
    </div>

    <!-- Confirmation (diff avant écriture) -->
    <div class="overlay" v-if="confirmModal">
      <div class="modal">
        <h3>Confirmer la modification de policy — {{ confirmModal.user }}</h3>
        <p>Statut résultant : <span class="badge" :class="confirmModal.status">{{ confirmModal.status }}</span></p>
        <DiffView :diff="confirmModal.diff" />
        <div class="actions">
          <button @click="confirmModal = null">Annuler</button>
          <button class="primary" :disabled="busy" @click="confirmAdd">Confirmer et appliquer</button>
        </div>
      </div>
    </div>
  </div>
</template>
