<script setup>
import { ref, onMounted } from 'vue'
import { api } from './api'
import Shell from './components/Shell.vue'

const authed = ref(false)
const actor = ref('')
const loading = ref(true)
const username = ref('admin')
const password = ref('')
const loginErr = ref('')

onMounted(async () => {
  try {
    const me = await api.me()
    actor.value = me.actor
    authed.value = true
  } catch {
    /* non authentifié */
  } finally {
    loading.value = false
  }
})

async function doLogin() {
  loginErr.value = ''
  try {
    const me = await api.login(username.value, password.value)
    actor.value = me.actor
    authed.value = true
  } catch (e) {
    loginErr.value = e.message
  }
}

async function doLogout() {
  await api.logout()
  authed.value = false
  password.value = ''
}
</script>

<template>
  <div class="topbar">
    <h1 class="brand">s3ctl <span>gestion des ACL S3 (OVH / MinIO)</span></h1>
    <div v-if="authed">
      <span class="muted">{{ actor }}</span>
      <button style="margin-left: 12px" @click="doLogout">Déconnexion</button>
    </div>
  </div>

  <p v-if="loading" class="container muted">Chargement…</p>

  <div v-else-if="!authed" class="login-wrap">
    <div class="panel">
      <h2>Connexion</h2>
      <div class="field">
        <label>Utilisateur</label>
        <input v-model="username" @keyup.enter="doLogin" />
      </div>
      <div class="field">
        <label>Mot de passe</label>
        <input type="password" v-model="password" @keyup.enter="doLogin" />
      </div>
      <button class="primary" @click="doLogin">Se connecter</button>
      <div class="msg err" v-if="loginErr">{{ loginErr }}</div>
    </div>
  </div>

  <Shell v-else />
</template>
