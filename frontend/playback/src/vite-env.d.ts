/// <reference types="vite/client" />

interface ImportMetaEnv {
  /** HTTPS URL of a Protomaps PMTiles archive (basemap). Unset = no basemap, honest notice shown. */
  readonly VITE_PMTILES_URL?: string
  /** light | dark | white | grayscale | black. Default: dark. */
  readonly VITE_MAP_FLAVOR?: string
  /** Glyph (font) URL template for map labels. Default: Protomaps basemaps-assets. */
  readonly VITE_MAP_GLYPHS_URL?: string
  /** Sprite URL (without extension) for basemap icons. Default: Protomaps basemaps-assets for the flavor. */
  readonly VITE_MAP_SPRITE_URL?: string
  /** HTML attribution string for the basemap data. */
  readonly VITE_MAP_ATTRIBUTION?: string
}

interface ImportMeta {
  readonly env: ImportMetaEnv
}
