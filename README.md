# nixpack

Bundle Nix installables into a portable binary cache for offline transfer or restore with `nix copy`.

`nixpack` builds the installables you give it, copies their closure into a Nix binary cache, and writes a `.tar` archive. The result can be copied into another Nix store (e.g. on an airgapped network, or imported into Attic).

## Requirements

- Linux
- `nix` in `PATH` (with the `nix-command` feature enabled)

## Install

```bash
go install github.com/leandergangso/nixpack@latest
```

Or download a prebuilt binary from GitHub Releases.

## Usage

```bash
nixpack [flags] <installable...>
```

### Examples

Pack a package:

```bash
nixpack nixpkgs#hello -out hello.tar
```

Pack multiple installables:

```bash
nixpack nixpkgs#hello nixpkgs#jq -out tools.tar
```

Include build-time dependencies (for offline rebuilds):

```bash
nixpack -build-deps .#myapp -out myapp.tar
```

### Flags

- `-out <path>`: output `.tar` archive (default: `nixpack.tar`)
- `-build-deps`: include build-time dependencies (derivations/sources)
- `-version`: print version and exit

## Restore

Extract and copy into the target store:

```bash
tar -xf nixpack.tar
nix copy --all --no-check-sigs --from file:///absolute/path/to/nixpack
```

`--no-check-sigs` is required because the cache entries created locally by `nixpack` are unsigned.

## License

MIT
