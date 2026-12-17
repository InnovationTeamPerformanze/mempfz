# MemPFZ Brand Assets

Original vector and raster assets for MemPFZ, generated deterministically using Go's standard library (`assets/brand/gen.go`).

## Files

- `mempfz-logo.svg` — Horizontal wordmark + geometric "M" memory glyph
- `mempfz-icon-dark.svg` — Square icon (dark theme)
- `mempfz-icon-light.svg` — Square icon (light theme)
- `mempfz-icon-512.png` — Default 512x512 PNG icon (dark)
- `mempfz-icon-dark-512.png` — Dark 512x512 PNG icon
- `mempfz-icon-light-512.png` — Light 512x512 PNG icon
- `favicon.svg` — Vector favicon
- `favicon-32.png` — 32x32 PNG favicon
- `favicon.ico` — 32x32 ICO favicon (PNG-in-ICO)

## Regenerate

```sh
go run ./assets/brand/gen.go
```
