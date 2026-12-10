import { DurableObject } from 'cloudflare:workers'
import '../build/wasm_exec.js'
import wasm from '../build/museum.wasm'
import models from '../generated/museum.json'
import seeds from '../generated/seed.json'
import schema from './schema.sql'
import v2 from './v2.sql'
import housePage from './house.html'

const validHouse = /^[a-f0-9]{32}$/
const newHouse = () => crypto.randomUUID().replaceAll('-', '')
const cookie = (id) => `memoria_house=${id}; Path=/; Max-Age=31536000; SameSite=Lax; Secure; HttpOnly`
const staticMedia = (path) =>
  path.startsWith('/media/museum/') || (path.startsWith('/media/') && path.includes('-seed.'))

function remember(response, id) {
  const result = new Response(response.body, response)
  result.headers.append('Set-Cookie', cookie(id))
  result.headers.set('Cache-Control', 'private, no-store')
  return result
}

export default {
  async fetch(request, env) {
    const url = new URL(request.url)
    const path = url.pathname
    if (path === '/healthz') return new Response('ok')
    if (staticMedia(path)) return env.ASSETS.fetch(request)
    const data = path.startsWith('/api/') || path.startsWith('/media/')
    const wanted = url.searchParams.get('house')
    if (!data && (wanted === 'new' || validHouse.test(wanted))) {
      url.searchParams.delete('house')
      return remember(
        new Response(null, { status: 302, headers: { Location: url.pathname + url.search } }),
        wanted === 'new' ? newHouse() : wanted,
      )
    }
    const stored = (request.headers.get('Cookie') || '').split(';')
      .map((c) => c.trim()).filter((c) => c.startsWith('memoria_house='))
      .map((c) => c.slice('memoria_house='.length)).find((c) => validHouse.test(c))
    const id = stored || newHouse()
    let response
    if (path === '/house') {
      response = new Response(housePage.replaceAll('{{LINK}}', `${url.origin}/?house=${id}`), {
        headers: { 'Content-Type': 'text/html; charset=utf-8' },
      })
    } else if (data) {
      response = await env.MUSEUM.get(env.MUSEUM.idFromName('house-' + id)).fetch(request)
    } else {
      response = await env.ASSETS.fetch(request)
    }
    return stored ? response : remember(response, id)
  },
}

let runtime
function startGo() {
  if (!runtime) {
    runtime = (async () => {
      const go = new Go()
      const instance = await WebAssembly.instantiate(wasm, go.importObject)
      const done = go.run(instance)
      if (!globalThis.memoriaWorker) throw new Error('Go worker did not initialize')
      done.catch((error) => console.error('Go worker stopped', error))
      return globalThis.memoriaWorker
    })()
  }
  return runtime
}

// These tables and migration numbers are shared with houses created by the Rust Worker.
function migrate(storage) {
  const sql = storage.sql
  storage.transactionSync(() => {
    sql.exec(schema)
    const version = Number(sql.exec("SELECT value FROM meta WHERE key='schema_version'").toArray()[0]?.value ?? 1)
    if (version < 2) {
      sql.exec(v2)
      sql.exec("INSERT INTO meta(key,value) VALUES ('schema_version','2') ON CONFLICT(key) DO UPDATE SET value='2'")
    }
    sql.exec('DELETE FROM media_chunks WHERE path IN (SELECT path FROM media_files WHERE size<0)')
    sql.exec('DELETE FROM media_files WHERE size<0')
    sql.exec(
      "INSERT INTO museum_settings(id,museum_name,owner_name,child_birthday) VALUES(1,'はるのミュージアム','はると','2021-06-01') ON CONFLICT(id) DO NOTHING",
    )
  })
}

function sqlValue(v) {
  if (v instanceof Uint8Array) return v.buffer.slice(v.byteOffset, v.byteOffset + v.byteLength)
  return v
}

export class Museum extends DurableObject {
  constructor(ctx, env) {
    super(ctx, env)
    this.host = {
      query(statement, values) {
        const cursor = ctx.storage.sql.exec(statement, ...values.map(sqlValue))
        return { columns: cursor.columnNames, rows: cursor.raw(), cursor }
      },
      atomic(fn) {
        return ctx.storage.transactionSync(() => {
          const e = fn()
          if (e) throw new Error(e)
        })
      },
      async asset(path) {
        const response = await env.ASSETS.fetch(new Request('https://assets.local' + path))
        if (!response.ok) throw new Error('Asset ' + path + ' returned ' + response.status)
        return new Uint8Array(await response.arrayBuffer())
      },
      models: JSON.stringify(models),
      geminiKey: env.GEMINI_API_KEY ?? '',
      geminiModel: env.GEMINI_MEMO_MODEL,
    }
    ctx.blockConcurrencyWhile(async () => {
      migrate(ctx.storage)
      this.go = await startGo()
      await this.go(this.host, JSON.stringify(seeds))
    })
  }

  async fetch(request) {
    const url = new URL(request.url)
    if (url.pathname.startsWith('/media/')) return serveMedia(this.ctx.storage.sql, request, url.pathname.slice(7))
    const result = await this.go(this.host, {
      method: request.method,
      url: request.url,
      headers: [...request.headers],
      reader: request.body?.getReader(),
    })
    return new Response(request.method === 'HEAD' || [204, 205, 304].includes(result.status) ? null : result.body, {
      status: result.status,
      headers: result.headers,
    })
  }
}

const maxRange = 4 * 1024 * 1024
function mediaRange(value, size) {
  if (value === null) return [0, size]
  const m = /^bytes=(\d*)-(\d*)$/.exec(value)
  if (!m || (!m[1] && !m[2])) return null
  const start = m[1] ? Number(m[1]) : Math.max(0, size - Number(m[2]))
  const end = m[1] && m[2] ? Math.min(size, Number(m[2]) + 1) : size
  return start < end ? [start, Math.min(end, start + maxRange)] : null
}
function serveMedia(sql, request, name) {
  if (request.method !== 'GET' && request.method !== 'HEAD') {
    return new Response(null, { status: 405, headers: { Allow: 'GET, HEAD' } })
  }
  const file = sql.exec('SELECT mime,size,chunk_size FROM media_files WHERE path=? AND size>=0', name).toArray()[0]
  if (!file) return new Response('Not Found', { status: 404 })
  const range = request.headers.get('Range')
  const span = mediaRange(range, file.size)
  if (!span) return new Response(null, { status: 416, headers: { 'Content-Range': 'bytes */' + file.size } })
  let [position, end] = span
  const length = end - position
  const headers = new Headers({
    'Content-Type': file.mime,
    'Content-Length': String(length),
    'Accept-Ranges': 'bytes',
    'Cache-Control': 'public, max-age=31536000, immutable',
  })
  if (range !== null) headers.set('Content-Range', `bytes ${position}-${end - 1}/${file.size}`)
  const status = range === null ? 200 : 206
  if (request.method === 'HEAD' || length === 0) return new Response(null, { status, headers })
  const stream = new ReadableStream({
    pull(controller) {
      const idx = Math.floor(position / file.chunk_size)
      const row = sql.exec('SELECT data FROM media_chunks WHERE path=? AND idx=?', name, idx).toArray()[0]
      if (!row) throw new Error('Missing media chunk')
      const offset = position % file.chunk_size
      const part = new Uint8Array(row.data).subarray(offset, offset + end - position)
      if (!part.length) throw new Error('Empty media chunk')
      controller.enqueue(part)
      position += part.length
      if (position === end) controller.close()
    },
  })
  const fixed = new FixedLengthStream(length)
  stream.pipeTo(fixed.writable).catch(() => {})
  return new Response(fixed.readable, { status, headers })
}
