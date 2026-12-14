import { useSyncExternalStore } from "react"

export function useMediaQuery(query: string): boolean {
  return useSyncExternalStore(
    (cb) => {
      if (typeof window === "undefined" || !window.matchMedia) return () => {}
      const mql = window.matchMedia(query)
      mql.addEventListener("change", cb)
      return () => mql.removeEventListener("change", cb)
    },
    () => (typeof window !== "undefined" && window.matchMedia ? window.matchMedia(query).matches : true),
    () => true,
  )
}

/** Matches Tailwind's `lg` breakpoint: the persistent-sidebar desktop layout. */
export const useIsDesktop = () => useMediaQuery("(min-width: 1024px)")
