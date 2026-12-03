// Backup busy-state polling for the backup manager, kept free of framework
// imports so it can be tested with node --test like the other server helpers.

// Creates a poller that watches a server's backup busy state.
// The first request runs immediately, later requests follow every intervalMs.
// onBusy reports whether the daemon has a backup or restore in flight; the
// first idle observation stops the poller, so the UI does not keep asking
// after the work is done. A failed request stops polling for good and keeps
// the last observed state, so an unreachable panel cannot repeat a failing
// request every interval; no error is rendered here, which keeps translation
// keys out of this path entirely.
export function createBusyPoller(server, {
  intervalMs = 2000,
  onBusy = () => {},
  schedule = (fn, ms) => setInterval(fn, ms),
  cancel = handle => clearInterval(handle)
} = {}) {
  let handle = null
  let stopped = false
  let inFlight = false

  function stop() {
    stopped = true
    if (handle !== null) {
      cancel(handle)
      handle = null
    }
  }

  const tick = async () => {
    if (stopped || inFlight) return
    inFlight = true
    let state
    try {
      state = await server.getBusyState()
    } catch {
      stop()
      return
    } finally {
      inFlight = false
    }
    if (stopped) return
    const busy = state.backingUp || state.restoring
    onBusy(busy)
    if (!busy) {
      stop()
    } else if (handle === null) {
      handle = schedule(tick, intervalMs)
    }
  }

  return {
    start: tick,
    stop
  }
}
