# Design system — KB-CLOUD VALHALLA

- `tokens.json` — source of truth (colours for dark/light, spacing, radius, type, motion).
- `tokens.css` — CSS custom properties for the web client and admin panel.
  Dark, light and automatic (OS) themes; reduced motion via OS or `data-motion="reduced"`.
- `assets/brand/kb-cloud-valhalla-logo.jpg` — **official logo supplied by Castro Labs** (2000×2000 raster).
  Use for splash screens, installers and documentation.
- `assets/brand/kb-cloud-mark.svg` — lightweight vector emblem derived from the
  official logo, for favicons, tray icons and small sizes where the raster is too heavy.

Palette follows spec §3 (`#101923`, `#1B2938`, `#344858`, `#48B9F2`, `#8CD5FF`, `#E7F4FF`)
— replaced on 2026-12-13 by the palette sampled from the official logo (graphite, steel, silver, bronze gold; see tokens.json $notes). In the light theme,
the gold is darkened to reach WCAG AA contrast on white.

Pending (Phase 03): WPF ResourceDictionary and Compose theme generated from `tokens.json`,
multi-resolution `.ico` and Android adaptive icon built from the SVG mark.
