# nixpack

Bundle Nix installables into a portable binary cache (directory or `.tar`) for offline restore with `nix copy`.

## Requirements

- Linux
- `nix` and `nix-store` in `PATH`

## Restore

```bash
tar -xf nixpack.tar
nix copy --all --no-check-sigs --from file:///absolute/path/to/nixpack
```

For directory output, point `--from` at that directory. `--no-check-sigs` is required for locally created unsigned cache entries.

## License

MIT
