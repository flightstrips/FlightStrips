# Aircraft icons

Source: [VATSIM Radar](https://github.com/VATSIM-Radar/vatsim-radar), `app/assets/icons/aircraft`,
commit `e27554328fa8d3b306c56420f5e2c91fd4dbbf79`.
The type matching and relative sizes in `src/data/aircraft-icons.json` come from its `app/utils/icons.ts`, adjusted in
`scripts/import-aircraft-icons.mjs`.

Licence: [CC BY-NC 4.0](https://creativecommons.org/licenses/by-nc/4.0/), full text in `LICENSE`. The MIT licence of
the playback package and the repository's GPL do not apply to these files. The licence requires attribution, which the
app gives in Settings → Credits.

Changes: the SVG files are unmodified. The app recolours them for the sector state and scales them when it draws them.

Update with `node scripts/import-aircraft-icons.mjs <vatsim-radar checkout>`, then update the commit above.
