import { useEffect, useRef, useState } from "react"

const reducedMotion = () => typeof matchMedia === "function" && matchMedia("(prefers-reduced-motion: reduce)").matches

/** A number that counts to each new value (about 450 ms, eased). Jumps straight there with reduced motion. */
export function AnimatedNumber({ value, decimals = 0, duration = 450 }: { value: number; decimals?: number; duration?: number }) {
  const [shown, setShown] = useState(value)
  const from = useRef(value)
  useEffect(() => {
    const startValue = from.current
    if (startValue === value || reducedMotion() || typeof requestAnimationFrame !== "function") {
      from.current = value
      setShown(value)
      return
    }
    let frame = 0
    const began = performance.now()
    const step = (now: number) => {
      const p = Math.min(1, (now - began) / duration)
      const eased = 1 - (1 - p) ** 3
      const next = startValue + (value - startValue) * eased
      from.current = next
      setShown(next)
      if (p < 1) frame = requestAnimationFrame(step)
    }
    frame = requestAnimationFrame(step)
    return () => cancelAnimationFrame(frame)
  }, [value, duration])
  return <>{shown.toFixed(decimals)}</>
}
