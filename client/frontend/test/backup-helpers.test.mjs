import assert from 'node:assert/strict'
import { describe, it } from 'node:test'

import { createBusyPoller } from '../src/components/server/backup-helpers.js'

// Minimal repeating-interval double: advance(ms) fires every timer whose
// period elapsed, re-arming it like setInterval would.
function manualTimers() {
  const entries = []
  let nextHandle = 1
  let now = 0
  return {
    entries,
    schedule: (fn, ms) => {
      const entry = { fn, period: ms, next: now + ms, cancelled: false, handle: nextHandle++ }
      entries.push(entry)
      return entry.handle
    },
    cancel: (handle) => {
      const entry = entries.find((e) => e.handle === handle)
      if (entry) entry.cancelled = true
    },
    async advance(ms) {
      const target = now + ms
      for (;;) {
        const due = entries
          .filter((e) => !e.cancelled && e.next <= target)
          .sort((a, b) => a.next - b.next)[0]
        if (!due) break
        due.next += due.period
        await due.fn()
      }
      now = target
      await new Promise((resolve) => setImmediate(resolve))
    }
  }
}

function makeServer(states) {
  let calls = 0
  return {
    getBusyState: async () => {
      const state = states[Math.min(calls, states.length - 1)]
      calls++
      if (state instanceof Error) throw state
      return state
    },
    calls: () => calls
  }
}

describe('createBusyPoller', () => {
  it('does not schedule anything for an idle server', async () => {
    const timers = manualTimers()
    const server = makeServer([{ backingUp: false, restoring: false }])
    const states = []
    const poller = createBusyPoller(server, { onBusy: (b) => states.push(b), ...timers })

    await poller.start()
    await timers.advance(120000)

    assert.deepEqual(states, [false])
    assert.equal(timers.entries.length, 0)
    assert.equal(server.calls(), 1)
  })

  it('reports busy states until the daemon goes idle, then stops', async () => {
    const timers = manualTimers()
    const server = makeServer([
      { backingUp: true, restoring: false },
      { backingUp: true, restoring: false },
      { backingUp: false, restoring: false }
    ])
    const states = []
    const poller = createBusyPoller(server, { onBusy: (b) => states.push(b), ...timers })

    await poller.start()
    await timers.advance(2000)
    await timers.advance(2000)
    // the poller settled on the third observation, so nothing may follow
    await timers.advance(120000)

    assert.deepEqual(states, [true, true, false])
    assert.equal(server.calls(), 3)
  })

  it('treats a restore in flight as busy', async () => {
    const timers = manualTimers()
    const server = makeServer([{ backingUp: false, restoring: true }])
    const states = []
    const poller = createBusyPoller(server, { onBusy: (b) => states.push(b), ...timers })

    await poller.start()
    await timers.advance(2000)

    // still busy after the first interval, so the poller keeps asking
    assert.deepEqual(states, [true, true])
    assert.equal(timers.entries.length, 1)
    assert.equal(server.calls(), 2)
  })

  it('stops on the first failed request and renders nothing', async () => {
    const timers = manualTimers()
    const server = makeServer([new Error('panel unreachable')])
    const states = []
    const poller = createBusyPoller(server, { onBusy: (b) => states.push(b), ...timers })

    await poller.start()
    await timers.advance(120000)

    assert.deepEqual(states, [])
    assert.equal(timers.entries.length, 0)
    assert.equal(server.calls(), 1)
  })

  it('manual stop cancels pending ticks', async () => {
    const timers = manualTimers()
    const server = makeServer([{ backingUp: true, restoring: false }])
    const poller = createBusyPoller(server, { ...timers })

    await poller.start()
    assert.equal(timers.entries.length, 1)
    poller.stop()

    await timers.advance(120000)
    assert.equal(server.calls(), 1)
    assert.equal(timers.entries.filter((e) => e.cancelled).length, 1)
  })
})
