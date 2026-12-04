import assert from 'node:assert/strict'
import { afterEach, beforeEach, describe, it, mock } from 'node:test'
import { ApiClient } from '../src/client.js'
import { InMemorySessionStore } from '../src/sessionStore.js'

// A Server instance opens a websocket as soon as it is created. The tests
// replace the global with a fake that never connects, so nothing touches the
// network and readyState can be pinned per test (CLOSED means the Server
// reports needing polling, which is the state the components poll in).
const realWebSocket = globalThis.WebSocket

function fakeWebSocket(readyState) {
  class FakeWebSocket {
    constructor(url) {
      this.url = url
      this.readyState = readyState
    }

    addEventListener() {}
  }
  FakeWebSocket.CONNECTING = 0
  FakeWebSocket.OPEN = 1
  FakeWebSocket.CLOSING = 2
  FakeWebSocket.CLOSED = 3
  return FakeWebSocket
}

const serverData = {
  server: { id: 'sid', name: 'test', node: 1, port: 25565, type: 'minecraft' },
  permissions: { scopes: ['server.status', 'server.stats', 'server.console', 'server.files.view'] }
}

function makeAxios(implementation = {}) {
  const calls = []
  const axios = Object.fromEntries(['head', 'get', 'post', 'put', 'delete'].map(method => [
    method,
    async (...args) => {
      calls.push({ method, args })
      return implementation[method] ? implementation[method](...args) : { data: null }
    }
  ]))
  return { axios, calls }
}

function sleep(ms) {
  return new Promise(resolve => setTimeout(resolve, ms))
}

// The first GET is the Server lookup; queued responses drain into it and
// every later request hits the rejection used by the test.
async function makeServer(responses, errorHandler) {
  const queue = [...responses]
  const { axios, calls } = makeAxios({
    get: async () => {
      if (queue.length > 0) return queue.shift()
      throw Object.assign(new Error('offline'), { config: { url: 'poll' } })
    }
  })
  const client = new ApiClient('https://panel.example', new InMemorySessionStore(), errorHandler, axios)
  const server = await client.server.get('sid', true)
  return { server, client, calls }
}

afterEach(() => mock.restoreAll())

describe('Server background polling', () => {
  let restoreWebSocket

  beforeEach(() => {
    globalThis.WebSocket = fakeWebSocket(3)
    restoreWebSocket = () => { globalThis.WebSocket = realWebSocket }
  })

  afterEach(() => {
    restoreWebSocket()
  })

  it('rejects quiet background reads without the global error handler', async () => {
    const handled = []
    const errorLog = mock.method(console, 'error', () => {})
    const { server } = await makeServer([{ data: serverData }], e => handled.push(e))

    // every read the components use for background refreshes
    const reads = [
      () => server.getStatus({ quiet: true }),
      () => server.getStats({ quiet: true }),
      () => server.getConsole(0, { quiet: true }),
      () => server.getFile('/file.txt', false, { quiet: true })
    ]
    for (const read of reads) {
      await assert.rejects(read(), e => {
        assert.equal(e.code, 'ErrUnknownError')
        assert.equal(e.status, undefined)
        return true
      })
    }

    assert.deepEqual(handled, [])
    assert.equal(errorLog.mock.calls.length, 0)
  })

  it('routes foreground read failures through the global error handler', async () => {
    const handled = []
    const errorLog = mock.method(console, 'error', () => {})
    const { server } = await makeServer([{ data: serverData }], e => handled.push(e))

    await assert.rejects(server.getStatus(), e => {
      assert.equal(e.code, 'ErrUnknownError')
      return true
    })

    assert.equal(handled.length, 1)
    assert.equal(errorLog.mock.calls.length, 1)
  })

  it('forwards raw and quiet options to file requests', async () => {
    const { axios, calls } = makeAxios()
    const client = new ApiClient('https://panel.example', new InMemorySessionStore(), undefined, axios)
    await client.server.getFile('sid', '/a.txt', true, { quiet: true })

    assert.equal(calls[0].args[0], 'https://panel.example/api/servers/sid/file/a.txt')
    assert.equal(calls[0].args[1].responseType, 'arraybuffer')
    assert.equal(calls[0].args[1].quiet, true)
  })

  it('does not run a task before the first interval', async () => {
    const { server } = await makeServer([{ data: serverData }])
    let calls = 0
    const task = server.startTask(() => { calls += 1 }, 10000)

    await sleep(15)
    server.stopTask(task)

    // every caller fetches its own initial data on mount, so an immediate
    // call would duplicate that request (the files view listed twice)
    assert.equal(calls, 0)
  })

  it('keeps polling when a task rejects, without unhandled rejections', async () => {
    const { server } = await makeServer([{ data: serverData }])
    const unhandled = []
    const onUnhandled = e => unhandled.push(e)
    process.on('unhandledRejection', onUnhandled)
    const warn = mock.method(console, 'warn', () => {})
    let calls = 0

    const task = server.startTask(async () => {
      calls += 1
      throw new Error('poll failed')
    }, 5)
    try {
      await sleep(30)
    } finally {
      server.stopTask(task)
      process.off('unhandledRejection', onUnhandled)
    }
    await sleep(20)

    assert.ok(calls >= 2, 'task kept running after failures: ' + calls)
    assert.ok(warn.mock.calls.length >= 2, 'each failure is logged, not dropped')
    assert.deepEqual(unhandled, [])

    const stopped = calls
    await sleep(20)
    assert.ok(calls <= stopped + 1, 'interval cleared by stopTask')
  })

  it('removes only the stopped task handle', async () => {
    const { server } = await makeServer([{ data: serverData }])
    const first = server.startTask(() => {}, 10000)
    let secondCalls = 0
    const second = server.startTask(() => { secondCalls += 1 }, 5)

    server.stopTask(first)
    assert.equal(server._tasks.includes(first), false)
    assert.equal(server._tasks.includes(second), true)

    await sleep(20)
    server.stopTask(second)
    assert.ok(secondCalls >= 2, 'unrelated task keeps ticking')
    assert.equal(server._tasks.length, 0)
  })
})
