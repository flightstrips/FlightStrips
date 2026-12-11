RADIS direction icons exported without modification from the selected local
Figma section `2676:1558` (Project FS / Flightstrps by VATSCA), 2026-11-06.
Arrival: image node `2676:455`; departure: image node `2676:3101`.
Both occupy the direction marker above the selected airport suffix; their aspect
ratio is preserved. See the reference notes under `.github/specs/multi-airport-support`.

Bin, view, aircraft and tray icons were supplied by the project owner on 2026-12-10 as small PNGs
(31x39, 33x33, 91x91 and 53x52). They were redrawn as SVGs (`bin.svg`, `view.svg`, `aircraft.svg`,
`tray.svg`) on the grid of each image cropped to its visible shape, so they stay sharp on
high-resolution screens while keeping the supplied proportions.
The bin sits in the drag handle at the strip's right edge and the view icon in a same-width column
at its left edge; both fill 90% of their column's width, the bin at the top and the view icon
centred. The tray and aircraft sit in square markers at the right of the ACTIVE and PASSIVE
headings, leaving 10% of each marker between the icon and the marker's sides.
