/// <reference types="node" />
// @vitest-environment node
/**
 * Opt-in check against real sector package zips (skipped unless VTC_SECTOR_PACKAGES names a folder of them):
 *   VTC_SECTOR_PACKAGES=C:/path/to/zips npx vitest run src/sector/realPackages.test.ts
 * Sector files are licensed: they are read from that folder only, never copied into the repository, and nothing here
 * depends on the content of a particular package. Set VTC_SECTOR_REPORT=1 to print what each zip gave.
 */
import fs from 'node:fs'
import path from 'node:path'
import { describe, expect, it } from 'vitest'
import { SectorImportError, importSectorFiles } from './importer'

const dir = process.env.VTC_SECTOR_PACKAGES
const report = !!process.env.VTC_SECTOR_REPORT
const d = dir ? describe : describe.skip
const DEG = Math.PI / 180

d('real sector packages', () => {
  const zips = dir ? fs.readdirSync(dir).filter((f) => f.toLowerCase().endsWith('.zip')).sort() : []
  it('finds zips to check', () => expect(zips.length).toBeGreaterThan(0))

  for (const z of zips) {
    it(
      z,
      async () => {
        const file = new File([fs.readFileSync(path.join(dir!, z))], z)
        let pkg
        try {
          pkg = await importSectorFiles([file])
        } catch (err) {
          // A zip without a sector (e.g. a nav data pack) must be refused with a reason, not crash.
          expect(err).toBeInstanceOf(SectorImportError)
          if (report) console.log(`${z}\n  REFUSED (${(err as SectorImportError).code}): ${(err as Error).message}`)
          return
        }
        const dg = pkg.diagnostics
        expect(pkg.navPoints.length).toBeGreaterThan(100)
        expect(pkg.runways.length).toBeGreaterThan(0)
        expect(pkg.procedures.length).toBeGreaterThan(0)
        expect(pkg.airspace?.positions.length).toBeGreaterThan(0)
        expect(pkg.files.some((f) => f.toLowerCase().endsWith('.sct'))).toBe(true)

        // Every runway end has its opposite end (the final approach view needs both).
        const ends = new Set(pkg.runways.map((r) => `${r.airport}|${r.designator}`))
        expect(pkg.runways.filter((r) => !ends.has(`${r.airport}|${r.opposite}`))).toEqual([])

        // Approach paths: every AppPath line was read and names a runway. Where the end point lies relative to the .sct runway is
        // reported, not asserted: packages differ (touchdown point, glide path antenna, offset approaches, rounded courses).
        const rows: string[] = []
        for (const a of pkg.approaches ?? []) {
          const end = pkg.runways.find((r) => r.airport === a.airport && r.designator === a.runway)
          const opp = end && pkg.runways.find((r) => r.airport === a.airport && r.designator === end.opposite)
          if (!end || !opp) {
            rows.push(`  ${a.airport} ${a.name}: NO RUNWAY "${a.runway}" IN THE .sct`)
            continue
          }
          const cos = Math.cos(end.lat * DEG)
          const rx = (opp.lon - end.lon) * cos * 60
          const ry = (opp.lat - end.lat) * 60
          const len = Math.hypot(rx, ry)
          const px = (a.lon - end.lon) * cos * 60
          const py = (a.lat - end.lat) * 60
          const along = (px * rx + py * ry) / len
          const cross = Math.abs(px * ry - py * rx) / len
          let course = Math.atan2(rx, ry) / DEG
          if (course < 0) course += 360
          const off = Math.abs(((a.courseTrue - course + 540) % 360) - 180)
          rows.push(
            `  ${a.airport} ${a.name.padEnd(8)} rwy ${a.runway!.padEnd(3)} ${a.angleDeg.toFixed(2)} deg ${String(a.endAltFt).padStart(5)} ft ${a.direction}  end point ${(along * 1852).toFixed(0).padStart(5)} m past threshold, ${(cross * 1852).toFixed(0).padStart(4)} m off centreline, course ${off.toFixed(1)} deg off runway`,
          )
        }
        if (dg.approaches !== undefined) expect(pkg.approaches).toHaveLength(dg.approaches)
        expect(dg.warnings.filter((w) => /AppPath/.test(w))).toEqual([])
        expect((pkg.approaches ?? []).filter((a) => !a.runway)).toEqual([])

        if (report) {
          const airports = new Set(pkg.runways.map((r) => r.airport)).size
          console.log(
            [
              `${z}`,
              `  ${pkg.name} (AIRAC ${pkg.airac}); files: ${pkg.files.join(', ')}`,
              `  nav points ${pkg.navPoints.length}, runway ends ${pkg.runways.length} at ${airports} airports, SIDs ${dg.sids}, STARs ${dg.stars}, diagrams matched ${dg.diagrams} of ${dg.diagramsParsed} parsed`,
              `  positions ${pkg.airspace?.positions.length}, volumes ${pkg.airspace?.volumes.length}, stations ${pkg.airspace?.stations?.length}, holds ${pkg.holds?.length}, .rwy entries ${pkg.activeRunways.length}, approach paths ${pkg.approaches?.length ?? 'none'}`,
              `  unresolved fixes ${dg.unresolvedFixes}, malformed lines ${dg.malformed}, warnings: ${dg.warnings.join(' | ') || 'none'}`,
              ...rows,
            ].join('\n'),
          )
        }
      },
      120_000,
    )
  }
})
