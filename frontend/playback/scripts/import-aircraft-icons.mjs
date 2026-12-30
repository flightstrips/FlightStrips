// Imports the VATSIM Radar aircraft icons and their type matching.
// Usage: node scripts/import-aircraft-icons.mjs <path to a vatsim-radar checkout>
// Writes src/assets/aircraft/*.svg (unmodified) with their LICENSE, and src/data/aircraft-icons.json.
import fs from "node:fs"
import path from "node:path"

const checkout = process.argv[2]
if (!checkout) throw new Error("Pass the path to a vatsim-radar checkout")
const root = path.resolve(import.meta.dirname, "..")
const from = path.join(checkout, "app/assets/icons/aircraft")
const to = path.join(root, "src/assets/aircraft")
const source = fs.readFileSync(path.join(checkout, "app/utils/icons.ts"), "utf8")

/** Upstream sizes that are far from the real aircraft (an A320 is about 20), or too thin to read at their real size. */
const SIZE_FIXES = { r22: 14, r44: 14, r66: 14, b06: 14, glid: 14, g109: 14, s12s: 5, pite: 4 }
/** Longest side in CSS pixels at icon-size 1. The range is compressed so light aircraft stay readable. */
const longestSide = (size) => Math.min(66, Math.max(38, 52 * Math.sqrt(size / 19.8)))

/** Types upstream leaves to its default icon, matched to a close relative. */
const EXTRA_ALIASES = {
  A19N: "a319", B778: "b77l", B779: "b77w", MD81: "md80", MD87: "md80", MD90: "md80",
  C25A: "c25b", C25M: "c525", C560: "c510", C56X: "c68a", LJ45: "lj35", LJ60: "lj35", BE40: "lj35",
  D328: "sf34", SW4: "sw3", BE10: "be9l", C340: "c414", C421: "c414", BE76: "pa44",
  CRJ1: "crj2", BE30: "b350", BE55: "be58", JS31: "js41", JS32: "js41",
  LJ31: "lj35", LJ40: "lj35", LJ55: "lj35", LJ75: "lj35", C500: "c510", C501: "c510", C551: "c510",
  C404: "c414", C425: "c414", C441: "c414", C82S: "c172",
  C177: "c172", C72R: "c172", C82R: "c172", PA32: "p28x", PA46: "p46t",
}

const icons = {}
fs.mkdirSync(to, { recursive: true })
for (const [, name, coef] of source.matchAll(/icon: '(\w+)',\s*width: getAircraftSizeByCoef\(([\d.]+)/g)) {
  const svg = fs.readFileSync(path.join(from, `${name}.svg`), "utf8")
  if (/<script|<image|<foreignObject|href=|\son\w+=/i.test(svg)) throw new Error(`${name}.svg has active or external content`)
  const box = svg.match(/viewBox="0 0 ([\d.]+) ([\d.]+)"/)
  if (!box) throw new Error(`${name}.svg has no usable viewBox`)
  const [w, h] = [Number(box[1]), Number(box[2])]
  const size = SIZE_FIXES[name] ?? 30 * Number(coef) * Math.max(1, h / w)
  const scale = longestSide(size) / Math.max(w, h)
  icons[name] = [Math.round(w * scale), Math.round(h * scale)]
  fs.writeFileSync(path.join(to, `${name}.svg`), svg)
}

const aliases = {}
let cases = []
for (const [, type, target] of source.slice(source.indexOf("switch (faa)")).matchAll(/case '(\w+)':|return aircraftIcons(?:\.(\w+)|\[)/g)) {
  if (type) cases.push(type)
  else {
    // `return aircraftIcons[...]` covers the types whose icon has their own name.
    // A type with an icon of its own keeps it, also where upstream points it elsewhere.
    if (target) for (const t of cases) if (!icons[t.toLowerCase()]) aliases[t] = target
    cases = []
  }
}
for (const [type, target] of Object.entries(EXTRA_ALIASES)) if (!icons[type.toLowerCase()]) aliases[type] ??= target
for (const [type, target] of Object.entries(aliases)) if (!icons[target]) throw new Error(`${type} maps to unknown icon ${target}`)

fs.copyFileSync(path.join(checkout, "LICENSE"), path.join(to, "LICENSE"))
fs.writeFileSync(path.join(root, "src/data/aircraft-icons.json"), JSON.stringify({ icons, aliases }) + "\n")
console.log(`${Object.keys(icons).length} icons, ${Object.keys(aliases).length} aliases`)
