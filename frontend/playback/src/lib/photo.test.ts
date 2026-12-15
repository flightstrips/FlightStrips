import { beforeEach, describe, expect, it, vi } from "vitest"
import { cachedPhoto, clearPhotoCache, fetchAircraftPhoto } from "./photo"

const ok = (body: unknown) => new Response(JSON.stringify(body), { status: 200 })
const photoBody = {
  photos: [
    {
      thumbnail_large: { src: "https://t.plnspttrs.net/1/large.jpg" },
      photographer: "Jane Doe",
      link: "https://www.planespotters.net/photo/123/d-aizd",
    },
  ],
}

beforeEach(() => clearPhotoCache())

describe("fetchAircraftPhoto", () => {
  it("returns image, photographer and link, trying the hyphenated registration after a 404", async () => {
    const f = vi.fn(async (url: RequestInfo | URL) => (String(url).endsWith("/DAIZD") ? new Response("", { status: 404 }) : ok(photoBody)))
    const r = await fetchAircraftPhoto("daizd", undefined, f as unknown as typeof fetch)
    expect(r).toEqual({
      status: "ok",
      photo: { src: "https://t.plnspttrs.net/1/large.jpg", photographer: "Jane Doe", link: "https://www.planespotters.net/photo/123/d-aizd", registration: "D-AIZD" },
    })
    expect(f.mock.calls.map((c) => String(c[0]))).toEqual([
      "https://api.planespotters.net/pub/photos/reg/DAIZD",
      "https://api.planespotters.net/pub/photos/reg/D-AIZD",
    ])
  })

  it("reports none for 404 or an empty photo list, and caches the answer", async () => {
    const f = vi.fn(async () => ok({ photos: [] }))
    expect(await fetchAircraftPhoto("N123AB", undefined, f as unknown as typeof fetch)).toEqual({ status: "none" })
    expect(await fetchAircraftPhoto("N123AB", undefined, f as unknown as typeof fetch)).toEqual({ status: "none" })
    expect(f).toHaveBeenCalledTimes(1)
    expect(cachedPhoto("n123ab")).toEqual({ status: "none" })

    const nf = vi.fn(async () => new Response("", { status: 404 }))
    expect(await fetchAircraftPhoto("OYABC", undefined, nf as unknown as typeof fetch)).toEqual({ status: "none" })
  })

  it("ignores images and links from unexpected hosts", async () => {
    const bad = { photos: [{ thumbnail_large: { src: "https://evil.example/x.jpg" }, photographer: "x", link: "https://www.planespotters.net/photo/1" }] }
    const f = vi.fn(async () => ok(bad))
    expect(await fetchAircraftPhoto("N1", undefined, f as unknown as typeof fetch)).toEqual({ status: "none" })
  })

  it("rejects on abort without caching, and on network errors", async () => {
    const ac = new AbortController()
    const f = vi.fn(
      (_url: RequestInfo | URL, init?: RequestInit) =>
        new Promise<Response>((_res, rej) => init?.signal?.addEventListener("abort", () => rej(new DOMException("aborted", "AbortError")))),
    )
    const p = fetchAircraftPhoto("N2", ac.signal, f as unknown as typeof fetch)
    ac.abort()
    await expect(p).rejects.toMatchObject({ name: "AbortError" })
    expect(cachedPhoto("N2")).toBeUndefined()

    const down = vi.fn(async () => {
      throw new TypeError("network")
    })
    await expect(fetchAircraftPhoto("N3", undefined, down as unknown as typeof fetch)).rejects.toThrow("network")
    expect(cachedPhoto("N3")).toBeUndefined()
  })
})
