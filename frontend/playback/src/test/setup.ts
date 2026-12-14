import "@testing-library/jest-dom/vitest"
import { afterEach } from "vitest"
import { cleanup, configure } from "@testing-library/react"

afterEach(() => cleanup())

// findBy*/waitFor give up after 1 s by default. With 60 test files running in parallel on a busy machine the heavier UI tests
// (whole App, Radix selects driven by userEvent) occasionally miss that, so a test fails without anything being wrong. Waiting longer
// changes no assertion: a condition that never becomes true still fails, only after 5 s.
configure({ asyncUtilTimeout: 5000 })

// jsdom gaps that Radix UI primitives rely on.
class RO {
  observe() {}
  unobserve() {}
  disconnect() {}
}
globalThis.ResizeObserver ??= RO as unknown as typeof ResizeObserver

if (typeof window !== "undefined") {
  window.matchMedia ??= ((query: string) => ({
    matches: false,
    media: query,
    onchange: null,
    addEventListener: () => {},
    removeEventListener: () => {},
    addListener: () => {},
    removeListener: () => {},
    dispatchEvent: () => false,
  })) as unknown as typeof window.matchMedia
  Element.prototype.scrollIntoView ??= () => {}
  Element.prototype.hasPointerCapture ??= () => false
  Element.prototype.setPointerCapture ??= () => {}
  Element.prototype.releasePointerCapture ??= () => {}
}
