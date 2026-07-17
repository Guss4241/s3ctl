// Client API de s3ctl. Session par cookie (credentials: 'include') + token CSRF
// obtenu au login/me et renvoyé dans l'en-tête X-CSRF-Token sur les mutations.

let csrfToken = ''

async function request(method, path, body) {
  const opts = {
    method,
    credentials: 'include',
    headers: {},
  }
  if (body !== undefined) {
    opts.headers['Content-Type'] = 'application/json'
    opts.body = JSON.stringify(body)
  }
  if (method !== 'GET' && csrfToken) {
    opts.headers['X-CSRF-Token'] = csrfToken
  }
  const res = await fetch(path, opts)
  const text = await res.text()
  let data = null
  if (text) {
    try {
      data = JSON.parse(text)
    } catch {
      data = { error: text }
    }
  }
  if (!res.ok) {
    const err = new Error((data && data.error) || `HTTP ${res.status}`)
    err.status = res.status
    err.data = data
    throw err
  }
  return data
}

export const api = {
  setCSRF(t) {
    csrfToken = t || ''
  },
  authConfig() {
    return request('GET', '/api/auth/config')
  },
  oidcLoginUrl() {
    return '/api/auth/oidc/login'
  },
  async me() {
    const r = await request('GET', '/api/auth/me')
    this.setCSRF(r.csrfToken)
    return r
  },
  async login(username, password) {
    const r = await request('POST', '/api/auth/login', { username, password })
    this.setCSRF(r.csrfToken)
    return r
  },
  async logout() {
    await request('POST', '/api/auth/logout')
    this.setCSRF('')
  },
  accounts() {
    return request('GET', '/api/accounts')
  },
  targets(account) {
    return request('GET', `/api/accounts/${encodeURIComponent(account)}/targets`)
  },
  overview(account) {
    return request('GET', `/api/accounts/${encodeURIComponent(account)}/overview`)
  },
  bucketList(account) {
    return request('GET', `/api/accounts/${encodeURIComponent(account)}/bucketview`)
  },
  bucketAccess(account, bucket) {
    return request('GET', `/api/accounts/${encodeURIComponent(account)}/bucketview/${encodeURIComponent(bucket)}/access`)
  },
  gitSaveAll(account, payload) {
    return request('POST', `/api/accounts/${encodeURIComponent(account)}/git/save-all`, payload)
  },
  applyAllFromGit(account, payload) {
    return request('POST', `/api/accounts/${encodeURIComponent(account)}/apply-all-from-git`, payload)
  },
  live(account, target, kind) {
    return request('GET', `/api/accounts/${encodeURIComponent(account)}/targets/${encodeURIComponent(target)}/live/${kind}`)
  },
  desired(account, target, kind) {
    return request('GET', `/api/accounts/${encodeURIComponent(account)}/targets/${encodeURIComponent(target)}/desired/${kind}`)
  },
  drift(account, target) {
    return request('GET', `/api/accounts/${encodeURIComponent(account)}/targets/${encodeURIComponent(target)}/drift`)
  },
  preview(account, target, payload) {
    return request('POST', `/api/accounts/${encodeURIComponent(account)}/targets/${encodeURIComponent(target)}/apply/preview`, payload)
  },
  apply(account, target, payload) {
    return request('POST', `/api/accounts/${encodeURIComponent(account)}/targets/${encodeURIComponent(target)}/apply`, payload)
  },
  applyDelete(account, target, payload) {
    return request('POST', `/api/accounts/${encodeURIComponent(account)}/targets/${encodeURIComponent(target)}/apply/delete`, payload)
  },
  gitSave(account, target, payload) {
    return request('POST', `/api/accounts/${encodeURIComponent(account)}/targets/${encodeURIComponent(target)}/git/save`, payload)
  },
  gitRefresh() {
    return request('POST', '/api/git/refresh')
  },
  audit(limit = 50) {
    return request('GET', `/api/audit?limit=${limit}`)
  },
}
