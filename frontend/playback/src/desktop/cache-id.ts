/** The parsed radar log of a capture session is cached in IndexedDB under this id (keyed by the capture session id). */
export const CAPTURE_CACHE_PREFIX = "capture:"
export const captureCacheId = (sessionId: string) => `${CAPTURE_CACHE_PREFIX}${sessionId}`
export const isCaptureCacheId = (id: string) => id.startsWith(CAPTURE_CACHE_PREFIX)
