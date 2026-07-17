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

// Méthodes d'auth disponibles (renseignées par /api/auth/config).
const methods = ref({ local: true, oidc: false, oidcLabel: '' })

onMounted(async () => {
  // Message d'erreur éventuel renvoyé par le callback OIDC (?auth_error=…).
  const params = new URLSearchParams(window.location.search)
  const authErr = params.get('auth_error')
  if (authErr) {
    loginErr.value = authErr
    // Nettoie l'URL pour ne pas garder le message au refresh.
    window.history.replaceState({}, '', window.location.pathname)
  }
  try {
    methods.value = await api.authConfig()
  } catch {
    /* on garde le défaut local */
  }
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

function doOIDCLogin() {
  window.location.href = api.oidcLoginUrl()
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

      <template v-if="methods.oidc">
        <button class="primary" style="width: 100%" @click="doOIDCLogin">
          Se connecter avec {{ methods.oidcLabel || 'SSO' }}
        </button>
        <div class="sep" v-if="methods.local"><span>ou</span></div>
      </template>

      <template v-if="methods.local">
        <div class="field">
          <label>Utilisateur</label>
          <input v-model="username" @keyup.enter="doLogin" />
        </div>
        <div class="field">
          <label>Mot de passe</label>
          <input type="password" v-model="password" @keyup.enter="doLogin" />
        </div>
        <button class="primary" @click="doLogin">Se connecter</button>
      </template>

      <div class="msg err" v-if="loginErr">{{ loginErr }}</div>
    </div>
  </div>

  <Shell v-else />
</template>

<style scoped>
.sep {
  display: flex;
  align-items: center;
  text-align: center;
  color: var(--muted, #888);
  margin: 14px 0;
  font-size: 0.85rem;
}
.sep::before,
.sep::after {
  content: '';
  flex: 1;
  border-bottom: 1px solid var(--border, #ddd);
}
.sep span {
  padding: 0 10px;
}
</style>
