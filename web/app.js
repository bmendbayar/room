import { createApp, ref, reactive, computed, nextTick } from './vendor/vue.esm-browser.prod.js'
import * as api from './api.js'

createApp({
  template: `
    <div v-if="!user && !booting" class="connect">
      <form class="window-body" @submit.prevent="signIn(api.login)">
        <div>
          <p><b>Connect to Room Messenger</b></p>
          <div class="fields">
            <label for="uname">Username</label>
            <input id="uname" type="text" v-model="username" autocomplete="username" autofocus>
            <label for="pw">Password</label>
            <input id="pw" type="password" v-model="password" autocomplete="current-password">
          </div>
          <p class="err">{{ status }}</p>
          <div class="actions">
            <button>Log in</button>
            <button type="button" @click="signIn(api.register)">Register</button>
          </div>
        </div>
      </form>
    </div>

    <div v-else-if="user" class="app">
      <div class="app-body">
      <div class="toolbar">
        <button @click="newRoom">New Room</button>
        <button @click="joinByInvite">Join by Invite</button>
        <span class="grow"></span>
        <button @click="signOut">Sign Out</button>
      </div>

      <ul class="tree-view tree window-body has-scrollbar">
        <li>Room Messenger
          <ul>
            <li v-for="r in rooms" :key="r.id">
              <a href="#" :class="{ sel: current && current.id === r.id }" @click.prevent="select(r)">{{ r.name }}</a>
              <ul v-if="current && current.id === r.id && !needJoin">
                <li v-for="id in members" :key="id">{{ names[id] || '#' + id }}<span v-if="id == user"> (you)</span><span v-if="admins.includes(id)"> (admin)</span>
                  <template v-if="iAmAdmin && !admins.includes(id)">
                    <button @click="guard(() => kick(id))">Kick</button>
                    <button @click="guard(() => ban(id))">Ban</button>
                  </template>
                </li>
              </ul>
            </li>
          </ul>
        </li>
      </ul>

      <div class="info window-body has-scrollbar">
        <template v-if="current">
          <p>Room: <b>{{ current.name }}</b> &nbsp; ID: {{ current.id }}</p>
          <p v-if="needJoin">Not a member. <button @click="guard(join)">Join</button></p>
          <template v-else>
            <p>Members: {{ members.length }}</p>
            <p>Invite: <b>{{ current.id }}:{{ invite }}</b></p>
            <button @click="guard(leave)">Leave</button>
          </template>
        </template>
        <p v-else class="dim">Select a room.</p>
      </div>

      <div class="chat window-body">
        <div class="log has-scrollbar" ref="logEl">
          <template v-if="current && !needJoin">
            <div v-for="m in msgs" :key="m.id">
              &lt;{{ time(m.at) }}&gt; <b :class="m.from == user ? 'me' : 'them'">"{{ names[m.from] || '#' + m.from }}"</b>: {{ m.text }}
            </div>
          </template>
        </div>
        <form class="composer" @submit.prevent="send">
          <input type="text" v-model="text" :disabled="sending || !current || needJoin" placeholder="Enter chat message...">
          <button :disabled="sending || !current || needJoin">Send</button>
        </form>
      </div>
      </div>
      <div class="status window-body">
        <span class="grow" :class="{ err: status }">{{ status || 'Connected' }}</span>
        <span>Signed in as {{ names[user] || user }}</span>
      </div>
    </div>
  `,

  setup() {
    const user = ref('')
    const booting = ref(true) // true until /auth/me says whether a session already exists
    const username = ref('')
    const password = ref('')
    const rooms = ref([])
    const current = ref(null)
    const msgs = ref([])
    const members = ref([])
    const admins = ref([])
    const needJoin = ref(false)
    const invite = ref('')
    const text = ref('')
    const sending = ref(false)
    const status = ref('')
    const names = reactive({})
    const logEl = ref(null)
    let timer = null

    const EXPIRED = 'session expired, please log in again'
    const time = (at) => new Date(at).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })

    function signOut(why = '') {
      clearInterval(timer)
      api.logout().catch(() => {}) // idempotent; the session may already be gone
      user.value = ''
      current.value = null
      rooms.value = []
      status.value = typeof why === 'string' ? why : ''
    }

    // Runs fn; a 401 means the session is gone, so sign out. Other errors go to the status line.
    async function guard(fn) {
      try {
        status.value = ''
        await fn()
      } catch (e) {
        if (e.status === 401) signOut(EXPIRED)
        else status.value = e.message
      }
    }

    function loadName(id) {
      if (names[id]) return
      names[id] = '#' + id // placeholder so each id is fetched once
      api.userName(id).then((n) => { names[id] = n }).catch(() => {})
    }

    // auth is api.login or api.register; both return {id, name} and set the session cookie.
    async function signIn(auth) {
      let u
      try {
        u = await auth(username.value.trim(), password.value)
      } catch (e) {
        status.value = e.message
        return
      }
      const id = String(u.id)
      names[id] = u.name
      user.value = id
      username.value = password.value = status.value = ''
      await guard(loadRooms)
    }

    async function loadRooms() { rooms.value = await api.rooms() }

    async function poll() {
      const room = current.value
      if (!room) return
      try {
        const [list, info] = await Promise.all([api.messages(room.id), api.room(room.id)])
        if (current.value !== room) return // switched rooms meanwhile
        needJoin.value = false
        msgs.value = list.reverse() // API returns newest first
        members.value = info.members
        admins.value = info.admins
        invite.value = info.invite_code
        list.forEach((m) => loadName(m.from))
        info.members.forEach(loadName)
        await nextTick()
        if (logEl.value) logEl.value.scrollTop = logEl.value.scrollHeight
      } catch (e) {
        if (current.value !== room) return
        if (e.status === 403) { needJoin.value = true; msgs.value = []; members.value = []; admins.value = []; loadRooms().catch(() => {}) } // not a member (or kicked): drop it from the list
        else if (e.status === 401) signOut(EXPIRED)
        else status.value = e.message
      }
    }

    function select(room) {
      current.value = room
      msgs.value = []
      members.value = []
      needJoin.value = false
      clearInterval(timer)
      poll()
      // shortcut: refetches the latest 50 every 2 s; use an `after` param or WebSocket/SSE for busy rooms.
      timer = setInterval(poll, 2000)
    }

    const join = async () => {
      const code = prompt('invite (room-id:code)')?.trim().replace(/^\d+:/, '') // the room is already known
      if (!code) return
      await api.join(current.value.id, code)
      await loadRooms()
      await poll()
    }
    const iAmAdmin = computed(() => admins.value.includes(Number(user.value)))
    const kick = async (id) => { await api.kick(current.value.id, id); await poll() }
    const ban = async (id) => {
      if (!confirm('Ban ' + (names[id] || '#' + id) + '? They cannot rejoin, even with the invite code.')) return
      await api.ban(current.value.id, id)
      await poll()
    }
    // The room list only shows joined rooms, so leaving closes the room.
    const leave = async () => {
      await api.leave(current.value.id)
      clearInterval(timer)
      current.value = null
      await loadRooms()
    }

    // The list shows only joined rooms, so other rooms are joined with an invite: "<room id>:<code>".
    async function joinByInvite() {
      const invite = prompt('invite (room-id:code)')?.trim()
      if (!invite) return
      const m = /^(\d+):(\S+)$/.exec(invite)
      if (!m) { status.value = 'invite must look like 12:abcd-...'; return }
      const [, id, code] = m
      await guard(async () => {
        await api.join(id, code)
        await loadRooms()
        select(rooms.value.find((r) => String(r.id) === id))
      })
    }

    async function newRoom() {
      const name = prompt('room name')?.trim()
      if (!name) return
      await guard(async () => {
        const room = await api.createRoom(name) // the server makes the creator a member and admin
        await loadRooms()
        select(room)
      })
    }

    async function send() {
      const t = text.value.trim()
      if (!t) return
      sending.value = true
      await guard(() => api.post(current.value.id, t))
      sending.value = false
      text.value = ''
      await poll()
    }

    // Restore the session after a reload; a 401 just means "show the login form".
    api.me().then((u) => {
      names[u.id] = u.name
      user.value = String(u.id)
      return guard(loadRooms)
    }).catch(() => {}).finally(() => { booting.value = false })

    return { api, user, booting, username, password, rooms, current, msgs, members, admins, iAmAdmin, needJoin, invite, text, sending, status, names, logEl,
      time, signOut, signIn, select, newRoom, joinByInvite, send, guard, join, leave, kick, ban }
  },
}).mount('#app')
