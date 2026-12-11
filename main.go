package main

import (
	"archive/tar"
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"time"
)

var version = "dev"

func main() {
	out := flag.String("out", "nixpack.tar", "output .tar archive")
	buildDeps := flag.Bool("build-deps", false, "include build-time dependencies (derivations/sources) for offline rebuilds")
	showVersion := flag.Bool("version", false, "print version and exit")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "nixpack %s — Bundle Nix installables into a portable binary cache.\n\n", ver())
		fmt.Fprintf(os.Stderr, "Usage:\n  nixpack [flags] <installable...>\n\n")
		fmt.Fprintf(os.Stderr, "Examples:\n")
		fmt.Fprintf(os.Stderr, "  nixpack nixpkgs#hello\n")
		fmt.Fprintf(os.Stderr, "  nixpack -build-deps .#myapp -out myapp.tar\n\n")
		fmt.Fprintf(os.Stderr, "Restore:\n")
		fmt.Fprintf(os.Stderr, "  tar -xf nixpack.tar\n")
		fmt.Fprintf(os.Stderr, "  nix copy --all --no-check-sigs --from file:///absolute/path/to/nixpack\n\n")
		fmt.Fprintf(os.Stderr, "Flags:\n")
		flag.PrintDefaults()
	}
	flag.Parse()

	if *showVersion {
		fmt.Println(ver())
		return
	}
	args := flag.Args()
	if len(args) == 0 {
		flag.Usage()
		os.Exit(2)
	}
	if strings.TrimSpace(*out) == "" {
		fmt.Fprintln(os.Stderr, "Error: -out must not be empty")
		os.Exit(1)
	}
	if _, err := exec.LookPath("nix"); err != nil {
		fmt.Fprintln(os.Stderr, "Error: nix is required but was not found in PATH")
		os.Exit(1)
	}
	if err := run(args, *out, *buildDeps); err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(1)
	}
}

func run(args []string, out string, buildDeps bool) error {
	start := time.Now()

	tmp, err := os.MkdirTemp("", "nixpack-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)

	fmt.Fprintln(os.Stderr, "==> Building")
	if err := nixRun(os.Stderr, "build", append([]string{"--no-link", "--"}, args...)...); err != nil {
		return fmt.Errorf("build: %w", err)
	}

	to := "file://" + filepath.ToSlash(tmp) + "?compression=zstd"
	if buildDeps {
		fmt.Fprintln(os.Stderr, "==> Resolving build dependencies")
		paths, err := buildDepsPaths(args)
		if err != nil {
			return err
		}
		if len(paths) == 0 {
			return errors.New("no store paths to pack")
		}
		fmt.Fprintf(os.Stderr, "==> Copying %d store paths to cache\n", len(paths))
		if err := nixRun(os.Stderr, "copy", append([]string{"--to", to, "--"}, paths...)...); err != nil {
			return fmt.Errorf("copy to cache: %w", err)
		}
	} else {
		fmt.Fprintln(os.Stderr, "==> Copying runtime closure to cache")
		if err := nixRun(os.Stderr, "copy", append([]string{"--to", to, "--"}, args...)...); err != nil {
			return fmt.Errorf("copy to cache: %w", err)
		}
	}

	if err := os.WriteFile(filepath.Join(tmp, "README.md"), []byte(bundleReadme), 0o644); err != nil {
		return err
	}

	fmt.Fprintf(os.Stderr, "==> Writing %s\n", out)
	if err := writeTar(tmp, out); err != nil {
		return err
	}

	fmt.Fprintf(os.Stderr, "\nSuccess: wrote %s in %.2fs\n", out, time.Since(start).Seconds())
	fmt.Fprintf(os.Stderr, "On the target: tar -xf %s\n", out)
	fmt.Fprintf(os.Stderr, "Then: nix copy --all --no-check-sigs --from file:///absolute/path/to/nixpack\n")
	return nil
}

func buildDepsPaths(args []string) ([]string, error) {
	out, err := nixOut("derivation", append([]string{"show", "-r", "--no-pretty", "--"}, args...)...)
	if err != nil {
		return nil, fmt.Errorf("resolve derivations: %w", err)
	}

	// Parse both wrapped {"derivations":{...}} and unwrapped {...} shapes.
	var wrapped struct {
		Derivations map[string]json.RawMessage `json:"derivations"`
	}
	if err := json.Unmarshal(out, &wrapped); err != nil {
		return nil, fmt.Errorf("parse derivation output: %w", err)
	}
	raw := wrapped.Derivations
	if raw == nil {
		if err := json.Unmarshal(out, &raw); err != nil {
			return nil, fmt.Errorf("parse derivation output: %w", err)
		}
	}

	seen := map[string]struct{}{}
	add := func(p string) {
		if p == "" {
			return
		}
		if !strings.HasPrefix(p, "/") {
			p = filepath.Join("/nix/store", p)
		}
		seen[p] = struct{}{}
	}

	for drvPath, v := range raw {
		add(drvPath)
		var d struct {
			Outputs map[string]struct {
				Path string `json:"path"`
			} `json:"outputs"`
			InputSrcs []string `json:"inputSrcs"`
			Inputs    struct {
				Srcs []string `json:"srcs"`
			} `json:"inputs"`
		}
		if err := json.Unmarshal(v, &d); err != nil {
			return nil, fmt.Errorf("parse derivation %s: %w", drvPath, err)
		}
		for _, o := range d.Outputs {
			add(o.Path)
		}
		for _, p := range d.InputSrcs {
			add(p)
		}
		for _, p := range d.Inputs.Srcs {
			add(p)
		}
	}

	paths := make([]string, 0, len(seen))
	for p := range seen {
		paths = append(paths, p)
	}
	slices.Sort(paths)
	return existingPaths(paths)
}

func existingPaths(paths []string) ([]string, error) {
	if len(paths) == 0 {
		return nil, nil
	}
	// Ask Nix which paths are valid/registered; ignore missing ones (e.g. unbuilt outputs).
	input := []byte(strings.Join(paths, "\n") + "\n")
	out, err := nixOutWithStdin(input, "path-info", "--json", "--json-format", "2", "--stdin")
	if err != nil {
		out, err = nixOutWithStdin(input, "path-info", "--json", "--stdin")
		if err != nil {
			return nil, fmt.Errorf("query store paths: %w", err)
		}
	}
	return parsePathInfo(out)
}

func parsePathInfo(data []byte) ([]string, error) {
	// New format: {"info": {"<name>": {...}|null}, "storeDir": "/nix/store"}
	var v2 struct {
		Info     map[string]json.RawMessage `json:"info"`
		StoreDir string                     `json:"storeDir"`
	}
	if err := json.Unmarshal(data, &v2); err == nil && v2.Info != nil {
		dir := v2.StoreDir
		if dir == "" {
			dir = "/nix/store"
		}
		var paths []string
		for name, info := range v2.Info {
			if string(info) != "null" {
				paths = append(paths, filepath.Join(dir, name))
			}
		}
		slices.Sort(paths)
		return paths, nil
	}

	// Old format: {"/nix/store/...": {...}}
	var v1 map[string]json.RawMessage
	if err := json.Unmarshal(data, &v1); err != nil {
		return nil, fmt.Errorf("parse path info: %w", err)
	}
	var paths []string
	for p, info := range v1 {
		if strings.HasPrefix(p, "/") && string(info) != "null" {
			paths = append(paths, p)
		}
	}
	slices.Sort(paths)
	return paths, nil
}

func nixRun(stderr io.Writer, subcmd string, args ...string) error {
	cmd := exec.Command("nix", append([]string{subcmd}, args...)...)
	cmd.Stdout = stderr // keep stdout quiet; nix progress goes to stderr anyway
	cmd.Stderr = stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("nix %s: %w", subcmd, err)
	}
	return nil
}

func nixOut(subcmd string, args ...string) ([]byte, error) {
	return nixOutWithStdin(nil, subcmd, args...)
}

func nixOutWithStdin(stdin []byte, subcmd string, args ...string) ([]byte, error) {
	cmd := exec.Command("nix", append([]string{subcmd}, args...)...)
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return nil, fmt.Errorf("nix %s: %s", subcmd, msg)
	}
	return stdout.Bytes(), nil
}

func writeTar(srcDir, out string) error {
	if !strings.HasSuffix(out, ".tar") {
		return fmt.Errorf("output must end with .tar: %s", out)
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(out), ".nixpack-*.tar.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	ok := false
	defer func() {
		if !ok {
			_ = f.Close()
			_ = os.Remove(tmp)
		}
	}()

	tw := tar.NewWriter(f)
	err = filepath.WalkDir(srcDir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(srcDir, path)
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if rel != "." && !info.IsDir() && !info.Mode().IsRegular() {
			return fmt.Errorf("unsupported file type in cache: %s", path)
		}
		h, err := tar.FileInfoHeader(info, "")
		if err != nil {
			return err
		}
		if rel == "." {
			h.Name = "nixpack/"
		} else {
			h.Name = "nixpack/" + filepath.ToSlash(rel)
			if info.IsDir() {
				h.Name += "/"
			}
		}
		if err := tw.WriteHeader(h); err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(tw, in)
		closeErr := in.Close()
		if copyErr != nil {
			return copyErr
		}
		return closeErr
	})
	if err != nil {
		_ = tw.Close()
		return err
	}
	if err := tw.Close(); err != nil {
		return err
	}
	if err := f.Chmod(0o644); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, out); err != nil {
		return err
	}
	ok = true
	return nil
}

func ver() string {
	if version != "" && version != "dev" {
		return version
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	return "dev"
}

const bundleReadme = "# nixpack bundle\n\n" +
	"This directory is a Nix binary cache created by nixpack.\n\n" +
	"## Install on another machine\n\n" +
	"    tar -xf nixpack.tar\n" +
	"    nix copy --all --no-check-sigs --from file:///absolute/path/to/nixpack\n\n" +
	"`--no-check-sigs` is needed because the cache entries are unsigned.\n"
