import { createApp, ref, reactive, nextTick } from './vendor/vue.esm-browser.prod.js'
import * as api from './api.js'

createApp({
  template: `
    <header>
      room
      <template v-if="user"> | {{ names[user] || user }} | <button class="link" @click="signOut">[sign out]</button></template>
    </header>

    <form v-if="!user" @submit.prevent="signIn">
      user id: <input v-model="idInput" inputmode="numeric" autofocus>
      <button>[sign in]</button>
    </form>

    <main v-else>
      <nav>
        <div class="dim">rooms</div>
        <button v-for="r in rooms" :key="r.id" class="link room" :class="{ sel: current && current.id === r.id }"
          @click="select(r)">{{ r.name }}</button>
        <button class="link" @click="newRoom">[+ new room]</button>
        <button class="link" @click="joinById">[join by id]</button>
      </nav>

      <section v-if="current">
        <div class="title">
          #{{ current.name }} <span class="dim">(id {{ current.id }})</span>
          <button v-if="!needJoin" class="link" @click="guard(leave)">[leave]</button>
        </div>
        <div v-if="needJoin" class="log">
          not a member. <button class="link" @click="guard(join)">[join]</button>
        </div>
        <div v-else ref="logEl" class="log">
          <div v-for="m in msgs" :key="m.id">
            <span class="dim">{{ time(m.at) }}</span>
            <span :class="m.from == user ? 'me' : 'them'">{{ names[m.from] || '#' + m.from }}</span>: {{ m.text }}
          </div>
        </div>
        <form v-if="!needJoin" @submit.prevent="send">
          &gt; <input v-model="text" :disabled="sending" autofocus>
        </form>
      </section>
    </main>

    <footer>{{ status }}</footer>
  `,

  setup() {
    const user = ref(localStorage.getItem('user') || '')
    const idInput = ref('')
    const rooms = ref([])
    const current = ref(null)
    const msgs = ref([])
    const needJoin = ref(false)
    const text = ref('')
    const sending = ref(false)
    const status = ref('')
    const names = reactive({})
    const logEl = ref(null)
    let timer = null

    const time = (at) => new Date(at).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })

    function signOut(why = '') {
      clearInterval(timer)
      localStorage.removeItem('user')
      api.setUser('')
      user.value = ''
      current.value = null
      rooms.value = []
      status.value = typeof why === 'string' ? why : ''
    }

    // Runs fn; a 401 means the user doesn't exist, so sign out. Other errors go to the status line.
    async function guard(fn) {
      try {
        status.value = ''
        await fn()
      } catch (e) {
        if (e.status === 401) signOut('unknown user')
        else status.value = e.message
      }
    }

    function loadName(id) {
      if (names[id]) return
      names[id] = '#' + id // placeholder so each id is fetched once
      api.userName(id).then((n) => { names[id] = n }).catch(() => {})
    }

    async function signIn() {
      const id = idInput.value.trim()
      if (!/^\d+$/.test(id)) { status.value = 'user id must be a number'; return }
      api.setUser(id)
      try {
        names[id] = await api.userName(id)
      } catch (e) {
        api.setUser('')
        status.value = e.status === 404 ? 'unknown user' : e.message
        return
      }
      user.value = id
      localStorage.setItem('user', id)
      idInput.value = ''
      status.value = ''
      await guard(loadRooms)
    }

    async function loadRooms() { rooms.value = await api.rooms() }

    async function poll() {
      const room = current.value
      if (!room) return
      try {
        const list = await api.messages(room.id)
        if (current.value !== room) return // switched rooms meanwhile
        needJoin.value = false
        msgs.value = list.reverse() // API returns newest first
        list.forEach((m) => loadName(m.from))
        await nextTick()
        if (logEl.value) logEl.value.scrollTop = logEl.value.scrollHeight
      } catch (e) {
        if (current.value !== room) return
        if (e.status === 403) { needJoin.value = true; msgs.value = [] } // not a member
        else if (e.status === 401) signOut('unknown user')
        else status.value = e.message
      }
    }

    function select(room) {
      current.value = room
      msgs.value = []
      needJoin.value = false
      clearInterval(timer)
      poll()
      // shortcut: refetches the latest 50 every 2 s; use an `after` param or WebSocket/SSE for busy rooms.
      timer = setInterval(poll, 2000)
    }

    const join = async () => { await api.join(current.value.id); await loadRooms(); await poll() }
    // The room list only shows joined rooms, so leaving closes the room.
    const leave = async () => {
      await api.leave(current.value.id)
      clearInterval(timer)
      current.value = null
      await loadRooms()
    }

    // The list shows only joined rooms, so other rooms are joined by their id.
    async function joinById() {
      const id = prompt('room id')?.trim()
      if (!id) return
      if (!/^\d+$/.test(id)) { status.value = 'room id must be a number'; return }
      await guard(async () => {
        await api.join(id)
        await loadRooms()
        select(rooms.value.find((r) => String(r.id) === id))
      })
    }

    async function newRoom() {
      const name = prompt('room name')?.trim()
      if (!name) return
      await guard(async () => {
        const room = await api.createRoom(name) // creating doesn't join, so join explicitly
        await api.join(room.id)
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

    if (user.value) { api.setUser(user.value); loadName(user.value); guard(loadRooms) }

    return { user, idInput, rooms, current, msgs, needJoin, text, sending, status, names, logEl,
      time, signOut, signIn, select, newRoom, joinById, send, guard, join, leave }
  },
}).mount('#app')
