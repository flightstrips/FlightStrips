import { zipSync } from 'fflate'
import { describe, expect, it } from 'vitest'
import { importSectorFiles, readSectorFiles } from './importer'
import { SectorImportError } from './parser'
import { ESE, RWY, SCT } from './testFixtures'

const latin1 = (s: string) => Uint8Array.from(s, (c) => c.charCodeAt(0) & 0xff)
const file = (name: string, data: string | Uint8Array, type = '') => new File([data as BlobPart], name, { type })

describe('importSectorFiles', () => {
  it('imports loose .sct/.ese/.rwy files', async () => {
    const pkg = await importSectorFiles([file('a.sct', SCT), file('a.ese', ESE), file('a.rwy', RWY)])
    expect(pkg.procedures).toHaveLength(11)
    expect(pkg.activeRunways).toHaveLength(2)
  })

  it('decodes Latin-1 bytes', async () => {
    const ese = ESE.replace('LANGO2C:RUBAT', 'LANGÅO2C:RUBAT')
    const pkg = await importSectorFiles([file('a.sct', latin1(SCT)), file('a.ese', latin1(ese))])
    expect(pkg.procedures.some((p) => p.name === 'LANGÅO2C')).toBe(true)
  })

  it('imports a zip, ignoring unrelated entries and picking the first set when there are several', async () => {
    const zip = zipSync({
      'sector/b.sct': latin1(SCT),
      'sector/b.ese': latin1(ESE),
      'sector/a.sct': latin1(SCT),
      'sector/a.ese': latin1(ESE),
      'readme.txt': latin1('hello'),
      '__MACOSX/._a.sct': latin1('junk'),
    })
    const pkg = await importSectorFiles([file('bundle.zip', zip)])
    expect(pkg.files).toEqual(['sector/a.sct', 'sector/a.ese'])
    expect(pkg.diagnostics.warnings.some((w) => /Several/.test(w))).toBe(true)
  })

  it('reads approach paths from the plugin settings of a full package zip, and nothing else from it', async () => {
    const settings = '[EKXX]\nAirportElevation=17\nAppPath=EKXX:22L:55.622764:12.663489:221.7:L:008:3.0:1.0:1.0\nAppPath=EKXX:04R:55.6:12.6:nonsense:R:12:3.0\n'
    const zip = zipSync({
      'EKXX-Sector_2026.sct': latin1(SCT),
      'EKXX-Sector_2026.ese': latin1(ESE),
      'EKXX/Plugins/GRplugin/GRpluginSettings.txt': latin1(settings),
      'EKXX/Plugins/GRplugin/GRpluginSettingsLocal.txt': latin1(''),
      'EKXX/Plugins/GRplugin/GRpluginStands.txt': latin1('AppPath=EKXX:99:1:1:1:L:1:3'),
      'EKXX/Plugins/TopSky/TopSkySettings.txt': latin1('AppPath=EKXX:98:1:1:1:L:1:3'),
      'EKXX/Sounds/alert.wav': new Uint8Array(1000),
    })
    const pkg = await importSectorFiles([file('EKXX-Full-Package.zip', zip)])
    expect(pkg.approaches).toEqual([{ airport: 'EKXX', name: '22L', runway: '22L', lat: 55.622764, lon: 12.663489, courseTrue: 221.7, direction: 'L', endAltFt: 8, angleDeg: 3, xteLeftNm: 1, xteRightNm: 1 }])
    expect(pkg.diagnostics.approaches).toBe(1)
    expect(pkg.diagnostics.warnings).toContain('1 AppPath line(s) in the Ground Radar plugin settings could not be read.')
    // The settings file that gave the approaches is listed; the empty Local file is not.
    expect(pkg.files).toEqual(['EKXX-Sector_2026.sct', 'EKXX-Sector_2026.ese', 'EKXX/Plugins/GRplugin/GRpluginSettings.txt'])
    // Same sector files, same package: importing the full zip replaces a package imported from the loose files.
    const loose = await importSectorFiles([file('EKXX-Sector_2026.sct', SCT), file('EKXX-Sector_2026.ese', ESE)])
    expect(pkg.id).toBe(loose.id)
    expect(loose.approaches).toBeUndefined()
    expect(loose.diagnostics.approaches).toBeUndefined()
  })

  it('takes a loose GRpluginSettings.txt with the sector files, the Local file overriding it', async () => {
    const pkg = await importSectorFiles([
      file('GRpluginSettingsLocal.txt', 'AppPath=EKXX:22L:55.6:12.6:221.7:L:8:3.5'),
      file('a.sct', SCT),
      file('GRpluginSettings.txt', 'AppPath=EKXX:22L:55.6:12.6:221.7:L:8:3.0\nAppPath=EKXX:04R:55.5:12.5:41.7:R:12:3.0'),
      file('a.ese', ESE),
    ])
    expect(pkg.approaches?.map((a) => `${a.name} ${a.angleDeg}`)).toEqual(['22L 3.5', '04R 3'])
    // On its own it is not a sector.
    await expect(importSectorFiles([file('GRpluginSettings.txt', 'AppPath=EKXX:22L:55.6:12.6:221.7:L:8:3.0')])).rejects.toMatchObject({ code: 'unsupported' })
  })

  it('reports typed errors', async () => {
    const code = async (files: File[]) => {
      try {
        await importSectorFiles(files)
      } catch (e) {
        return e instanceof SectorImportError ? e.code : 'other'
      }
      return 'none'
    }
    expect(await code([])).toBe('no-files')
    expect(await code([file('notes.txt', 'x')])).toBe('unsupported')
    expect(await code([file('a.sct', SCT)])).toBe('no-ese')
    expect(await code([file('a.ese', ESE)])).toBe('no-sct')
    expect(await code([file('bad.zip', latin1('definitely not a zip'))])).toBe('zip')
    expect(await code([file('bad.zip', Uint8Array.from([0x50, 0x4b, 0x03, 0x04, 1, 2, 3]))])).toBe('zip')
  })

  it('rejects with an AbortError when cancelled', async () => {
    const ctrl = new AbortController()
    ctrl.abort()
    await expect(importSectorFiles([file('a.sct', SCT)], ctrl.signal)).rejects.toMatchObject({ name: 'AbortError' })
  })

  it('checks the extension before reading: unrelated files are never read in full', async () => {
    const big = file('huge-recording.txt', 'x')
    big.arrayBuffer = () => Promise.reject(new Error('must not be read'))
    const realSlice = big.slice.bind(big)
    big.slice = (start?: number, end?: number) => {
      if (start !== 0 || end !== 4) throw new Error('only the 4-byte magic may be read')
      return realSlice(start, end)
    }
    const texts = await readSectorFiles([big, file('a.sct', SCT)])
    expect(texts.map((t) => t.name)).toEqual(['a.sct'])
    await expect(importSectorFiles([big])).rejects.toMatchObject({ code: 'unsupported' })
  })

  it('sniffs only the first 4 bytes of files with an unknown extension', async () => {
    const sniffed = file('misc.dat', 'plain text')
    sniffed.arrayBuffer = () => Promise.reject(new Error('must not be read in full'))
    expect(await readSectorFiles([sniffed])).toEqual([])
    const zipped = file('renamed.bin', zipSync({ 'a.sct': latin1(SCT), 'a.ese': latin1(ESE) }))
    expect((await importSectorFiles([zipped])).files).toEqual(['a.sct', 'a.ese'])
  })

  it('enforces a total uncompressed cap across entries (declared sizes and real inflated output)', async () => {
    const zip = zipSync({ 'a.sct': latin1(SCT), 'a.ese': latin1(ESE), 'a.rwy': latin1(RWY) })
    const total = SCT.length + ESE.length + RWY.length
    await expect(readSectorFiles([file('z.zip', zip)], undefined, { maxEntryBytes: 1e9, maxTotalBytes: total - 1 })).rejects.toMatchObject({ code: 'zip' })
    expect(await readSectorFiles([file('z.zip', zip)], undefined, { maxEntryBytes: 1e9, maxTotalBytes: total })).toHaveLength(3)

    // Forge the declared sizes (local + central headers) to 1 byte: only the real inflated output can trip the cap.
    const forged = zipSync({ 'a.sct': latin1(SCT.repeat(50)) })
    const dv = new DataView(forged.buffer, forged.byteOffset, forged.byteLength)
    for (let i = 0; i + 4 <= forged.length; i++) {
      const sig = dv.getUint32(i, true)
      if (sig === 0x04034b50) dv.setUint32(i + 22, 1, true)
      else if (sig === 0x02014b50) dv.setUint32(i + 24, 1, true)
    }
    await expect(readSectorFiles([file('f.zip', forged)], undefined, { maxEntryBytes: 1e9, maxTotalBytes: SCT.length * 10 })).rejects.toMatchObject({ code: 'zip' })
  })
})
