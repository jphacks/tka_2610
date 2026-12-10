// Run against wrangler dev. Each invocation creates two local, independently seeded houses.
import assert from 'node:assert/strict'

const base = new URL(process.argv[2] ?? 'http://localhost:8787')
if (!['localhost', '127.0.0.1', '[::1]'].includes(base.hostname)) throw new Error('Use a local wrangler dev URL')

async function request(path, cookie, options = {}, status = 200) {
  const r = await fetch(new URL(path, base), { ...options, headers: { Cookie: cookie ?? '', ...options.headers } })
  if (r.status !== status) {
    throw new Error(
      `${options.method ?? 'GET'} ${path}: ${r.status}, wanted ${status}: ${(await r.text()).slice(0, 800)}`,
    )
  }
  return r
}

async function newHouse() {
  const r = await request('/house', null)
  const cookie = r.headers.get('set-cookie')?.split(';')[0]
  assert.match(cookie, /^memoria_house=[a-f\d]{32}$/)
  assert.ok((await r.text()).includes(cookie.split('=')[1]))
  return cookie
}

const a = await newHouse(), b = await newHouse()
assert.notEqual(a, b)
const get = async (path, cookie = a) => (await request(path, cookie)).json()
const update = (body) => ({
  method: 'PUT',
  headers: { 'Content-Type': 'application/json' },
  body: JSON.stringify(body),
})
const before = await get('/api/settings', b)
await request('/api/settings', a, update({ ...before, museum_name: 'Go 動作確認' }))
assert.equal((await get('/api/settings')).museum_name, 'Go 動作確認')
assert.deepEqual(await get('/api/settings', b), before)
const resumed = await request('/?house=' + a.split('=')[1] + '&age=3', b, { redirect: 'manual' }, 302)
assert.equal(resumed.headers.get('set-cookie').split(';')[0], a)
assert.equal(resumed.headers.get('location'), '/?age=3')

const library = await get('/api/artworks')
const arts = library.items
assert.equal(arts.length, 33)
const artwork = '/api/artworks/' + arts[0].id
const [favoriteA, favoriteB] = await Promise.all([
  request(artwork + '/favorite', a, update({ favorite: true })),
  request(artwork + '/favorite', b, update({ favorite: false })),
])
assert.equal((await favoriteA.json()).favorite, true)
assert.equal((await favoriteB.json()).favorite, false)
assert.equal((await get('/api/artworks?favorite=true', a)).items[0].id, arts[0].id)
assert.equal((await get('/api/artworks?favorite=true', b)).items.length, 0)
assert.equal((await get('/api/museum')).total_artworks, 33)
assert.equal((await get('/api/ages')).total_artworks, 33)
const all = await get('/api/ages/all')
assert.equal(all.rooms.map((r) => r.slots.length).reduce((x, y) => x + y, 0), 33)
assert.equal((await get('/api/ages/all/0')).slots.length, all.rooms[0].count)

const clip = new Uint8Array(5 * 1024 * 1024 + 123)
for (let i = 0; i < clip.length; i++) clip[i] = i % 239
const form = new FormData()
form.set('file', new Blob([clip], { type: 'audio/webm' }), 'voice.webm')
form.set('duration_ms', '500')
const memory =
  await (await request('/api/artworks/' + arts[0].id + '/memories', a, { method: 'POST', body: form }, 201)).json()
assert.equal(memory.bytes, clip.length)
const download = await request(memory.url, a)
assert.equal(Number(download.headers.get('content-length')), clip.length)
assert.deepEqual(new Uint8Array(await download.arrayBuffer()), clip)
const part = await request(memory.url, a, { headers: { Range: 'bytes=1048555-' } }, 206)
assert.equal(part.headers.get('content-range'), `bytes 1048555-5242858/${clip.length}`)
assert.deepEqual(new Uint8Array(await part.arrayBuffer()), clip.subarray(1048555, 5242859))
await request(memory.url, b, {}, 404)
await request(memory.url, a, { headers: { Range: 'bytes=999999999-' } }, 416)
const model = await request(arts[0].model_url, a)
assert.equal(new TextDecoder().decode((await model.arrayBuffer()).slice(0, 4)), 'glTF')
console.log('Passed isolated houses, persistent settings, seeded room views, GLB, multimedia streaming and ranges.')
