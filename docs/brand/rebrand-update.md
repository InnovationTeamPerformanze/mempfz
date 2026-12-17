# Updating from the Base Project Tag

MemPFZ maintains a two-layer branch model:

1. **`upstream`**: clean mirror of base project release tags.
2. **`patched`**: `upstream` + MemPFZ functional patches (`gate`, `privacy`, `sync`, `team`, `version`, `assets`).
3. **`main`**: generated output of `tools/rebrand` applied to `patched`. Never edit `main` directly; always regenerate it from `patched`.

## Update Procedure

1. **Fetch the new base release tag** (never track an untagged development branch):

   ```sh
   git fetch upstream --tags
   ```

2. **Rebase `patched` onto the target tag**:

   ```sh
   git checkout patched
   git rebase <base-tag>
   ```

   Resolve any conflicts inside `patched` and verify the patched tree compiles:

   ```sh
   go test ./...
   ```

3. **Generate the clean `main` tree** in a fresh worktree or staging directory:

   ```sh
   TMP_DIR=$(mktemp -d)
   go run ./tools/rebrand . "$TMP_DIR"
   ```

   Apply `$TMP_DIR` to the `main` branch worktree (excluding `.git`, `SPEC.md`, `PLAN.md`, `NOTES-WORKERS.md`).

4. **Regenerate templated dashboard files**:

   ```sh
   go tool templ generate -path ./internal/cloud/dashboard
   ```

5. **Run the full verification & brand guard**:

   ```sh
   go test ./...
   go build -o dist/mempfz ./cmd/mempfz
   scripts/check-brand.sh --self-test
   scripts/check-brand.sh --tree . --bin dist/mempfz
   ```

6. **Commit and push `main`** once all tests and `scripts/check-brand.sh` report zero matches.
