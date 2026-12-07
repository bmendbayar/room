// Throws an Error with .status on any non-2xx response.
async function call(method, path, body) {
  const res = await fetch('/api' + path, {
    method,
    headers: body ? { 'Content-Type': 'application/json' } : {}, // the session cookie is sent automatically (same origin)
    body: body && JSON.stringify(body),
  })
  const data = await res.json().catch(() => null) // 204 has no body
  if (!res.ok) throw Object.assign(new Error(data?.error ?? res.statusText), { status: res.status })
  return data
}

export const rooms = () => call('GET', '/rooms')
export const room = (id) => call('GET', `/rooms/${id}`)
export const createRoom = (name) => call('POST', '/rooms', { name })
export const join = (id, code) => call('PUT', `/rooms/${id}/members/me`, { code })
export const leave = (id) => call('DELETE', `/rooms/${id}/members/me`)
export const kick = (id, user) => call('DELETE', `/rooms/${id}/members/${user}`)
export const ban = (id, user) => call('PUT', `/rooms/${id}/bans/${user}`)
export const messages = (id) => call('GET', `/rooms/${id}/messages?limit=50`)
export const post = (id, text) => call('POST', `/rooms/${id}/messages`, { text })
export const userName = (id) => call('GET', `/users/${id}`).then((u) => u.name)
export const login = (username, password) => call('POST', '/auth/login', { username, password })
export const register = (username, password) => call('POST', '/auth/register', { username, password })
export const logout = () => call('POST', '/auth/logout')
export const me = () => call('GET', '/auth/me')
