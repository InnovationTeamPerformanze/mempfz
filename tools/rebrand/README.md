# `tools/rebrand`

Deterministic, idempotent brand transformer that converts a `patched` source tree into the MemPFZ `main` tree using Go stdlib only.

## Invocation

From the repository root:

```sh
go run ./tools/rebrand <srcDir> <dstDir>
```

- `<srcDir>` and `<dstDir>` may be distinct (copy + transform) or identical (in-place transform).
- After generating `main`, regenerate templated dashboard files:

```sh
go tool templ generate -path ./internal/cloud/dashboard
```

## Transformation Rules

1. **Module & Repo URLs**: `github.com/<upstream-org>/<upstream-repo>/v3` and `github.com/<upstream-org>/<upstream-repo>` -> `github.com/InnovationTeamPerformanze/mempfz`.
2. **Paths & Directories**: any path segment containing the base project name (or `.` + base name) is renamed to `mempfz` / `MemPFZ` / `MEMPFZ` (e.g., `cmd/mempfz`, `.mempfz`).
3. **Ordered Text Identifiers**:
   - Cloud product name -> `MemPFZ Cloud` / `MEMPFZ CLOUD` / `mempfz-cloud`
   - Title/Upper/Lower/mixed-case -> `MemPFZ` / `MEMPFZ` / `mempfz`
4. **Default Port**: word-bounded `7438` -> `7438` (leaving non-default ports such as `17437` untouched).
5. **Preserved Verbatim**: `LICENSE`, `NOTICE`, and `go.sum` are copied without text rewriting.
6. **Skipped Internal Files**: `.git`, `.atl`, `SPEC.md`, `PLAN.md`, `NOTES-WORKERS.md`, and `assets/branding/`.
7. **Binary Files**: detected by extension or NUL byte in the first 8 KiB; copied without text rewriting.

## Asset Mapping

Original upstream branding assets in `assets/branding/` are deleted from the generated tree. Text references are mapped to `assets/brand/`:

| Upstream Reference | MemPFZ Destination |
|---|---|
| `assets/branding/*-banner.gif`, `*-banner.png`, `*-cloud-logo.png`, `sponsor-banner.svg` | `assets/brand/mempfz-logo.svg` |
| `assets/branding/*-logo-only.png`, `*-cloud-elephant*.png` | `assets/brand/mempfz-icon-512.png` |
| `plugin/pi/assets/*-logo-only.png` | Replaced with `assets/brand/mempfz-icon-512.png` at `plugin/pi/assets/mempfz-logo-only.png` |

Replacement patterns are decoded at runtime from base64 so `tools/rebrand` itself passes `scripts/check-brand.sh` on `main`.
