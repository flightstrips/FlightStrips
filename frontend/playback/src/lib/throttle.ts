/** Trailing+leading throttle with cancel. Uses setTimeout so it works with fake timers. */
export function throttle<A extends unknown[]>(fn: (...args: A) => void, ms: number) {
  let timer: ReturnType<typeof setTimeout> | null = null
  let lastRun = -Infinity
  let pending: A | null = null

  const run = (args: A) => {
    lastRun = Date.now()
    pending = null
    fn(...args)
  }

  const throttled = (...args: A) => {
    const wait = ms - (Date.now() - lastRun)
    if (wait <= 0 && timer === null) {
      run(args)
      return
    }
    pending = args
    if (timer === null) {
      timer = setTimeout(() => {
        timer = null
        if (pending) run(pending)
      }, Math.max(0, wait))
    }
  }

  throttled.cancel = () => {
    if (timer !== null) clearTimeout(timer)
    timer = null
    pending = null
  }
  return throttled
}
