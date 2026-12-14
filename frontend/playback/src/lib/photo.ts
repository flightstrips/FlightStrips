/**
 * Aircraft photos from Planespotters (https://www.planespotters.net/photo/api). Only the registration is sent.
 * Their API terms require attribution and a link back to the photo page, so `photographer` and `link` are always
 * returned together with the image.
 */
import { registrationCandidates } from "@/lib/aircraft-info"

export interface AircraftPhoto {
  src: string
  photographer: string
  /** https://www.planespotters.net/photo/... page of the photo. */
  link: string
  registration: string
}

export type PhotoResult = { status: "ok"; photo: AircraftPhoto } | { status: "none" }

interface ApiResponse {
  photos?: { thumbnail_large?: { src?: string }; thumbnail?: { src?: string }; photographer?: string; link?: string }[]
}

const API = "https://api.planespotters.net/pub/photos/reg/"
const cache = new Map<string, PhotoResult>()

export function clearPhotoCache() {
  cache.clear()
}

export function cachedPhoto(registration: string): PhotoResult | undefined {
  return cache.get(registration.trim().toUpperCase())
}

function safeImage(src: string | undefined): string | undefined {
  try {
    const u = new URL(src ?? "")
    return u.protocol === "https:" && (u.hostname === "plnspttrs.net" || u.hostname.endsWith(".plnspttrs.net")) ? u.href : undefined
  } catch {
    return undefined
  }
}

function safeLink(link: string | undefined): string | undefined {
  try {
    const u = new URL(link ?? "")
    return u.protocol === "https:" && u.hostname === "www.planespotters.net" ? u.href : undefined
  } catch {
    return undefined
  }
}

/**
 * Looks up a photo for a registration, trying hyphenated variants. Results (including "no photo") are cached in memory
 * for the page's lifetime. Rejects with an AbortError when `signal` aborts and with the network error otherwise
 * (failures are not cached).
 */
export async function fetchAircraftPhoto(registration: string, signal?: AbortSignal, fetchImpl: typeof fetch = fetch): Promise<PhotoResult> {
  const key = registration.trim().toUpperCase()
  const hit = cache.get(key)
  if (hit) return hit
  for (const candidate of registrationCandidates(key)) {
    const res = await fetchImpl(API + encodeURIComponent(candidate), { signal, headers: { Accept: "application/json" } })
    if (res.status === 404 || !res.ok) continue
    const data = (await res.json()) as ApiResponse
    const p = data.photos?.[0]
    const src = safeImage(p?.thumbnail_large?.src ?? p?.thumbnail?.src)
    const link = safeLink(p?.link)
    if (p && src && link) {
      const result: PhotoResult = { status: "ok", photo: { src, link, photographer: p.photographer?.trim() || "Unknown", registration: candidate } }
      cache.set(key, result)
      return result
    }
  }
  const none: PhotoResult = { status: "none" }
  cache.set(key, none)
  return none
}
