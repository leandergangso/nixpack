# nixpack

Bundle Nix installables, derivations, and store paths into a portable binary cache for offline transfer or restore with `nix copy`.

`nixpack` resolves the inputs you give it, builds what is needed, computes the full runtime closure, and writes a Nix binary cache as a directory or a `.tar` archive. The result can be copied into another Nix store without rebuilding.

## Requirements

- Linux
- `nix` in `PATH` (with the `nix-command` feature enabled)
- A Nix store with the requested paths available (or buildable)

## Install

### Prebuilt binary

Download a release from the GitHub Releases page and place `nixpack` in your `PATH`.

### Go

```bash
go install github.com/leandergangso/nixpack@latest
```

## Usage

```bash
nixpack [flags] <installable|store-path|file...>
```

### Examples

Pack a flake installable:

```bash
nixpack nixpkgs#hello -out hello.tar
```

Pack a local flake output and include build-time dependencies:

```bash
nixpack .#myapp -build-deps -out ./cache
```

Pack an existing store path closure (no rebuild):

```bash
nixpack /nix/store/...-hello -out hello.tar
```

Pack a derivation without building it:

```bash
nixpack -no-build /nix/store/...-hello.drv -out hello-drv.tar
```

Pack from a list file (one installable or store path per line, `#` comments and empty lines ignored):

```bash
nixpack -file packages.txt -out nixpack.tar
```

Read the list from stdin:

```bash
printf '%s\n' nixpkgs#hello nixpkgs#jq | nixpack -file - -out tools.tar
```

### Flags

- `-out <path>`: output `.tar` archive or directory (default: `nixpack.tar`)
- `-file <path>`: read installables/store paths from a file, or `-` for stdin
- `-build-deps`: include outputs of all build-time dependencies
- `-no-build`: do not build installables; pack resolved derivations/sources only
- `-version`: print version and exit

## Restore

If you created a tar archive, extract it first:

```bash
tar -xf nixpack.tar
```

Then copy the bundle into the target store:

```bash
nix copy --all --no-check-sigs --from file:///absolute/path/to/nixpack
```

For directory output, point `--from` at that directory instead.

`--no-check-sigs` is required because the cache entries created locally by `nixpack` are unsigned.

## What gets packed

- Flake refs / installables: resolved to derivations, built by default, then packed as their runtime store closure.
- `.nix` files: evaluated with `nix ... --file`.
- `.drv` paths: resolved/built like installables.
- Existing store paths: packed as their runtime store closure.
- `-build-deps`: also includes build-time dependency outputs and sources from the derivation graph.
- `-no-build`: skips local builds and packs the resolved derivation closure plus any outputs already present.

## Notes

- Output is a Nix binary cache (`nix copy --to file://...`), not a `nix store export`/import stream.
- Tar archives contain a top-level `nixpack/` directory.
- The target machine must be able to use the copied store paths (compatible platform/architecture).

## License

MIT
