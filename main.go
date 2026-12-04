package main

import (
	"fmt"
	"os"
	"runtime/debug"

	"github.com/leandergangso/nixpack/internal/nixpack"
)

var version = "dev" // -X main.version="1.0.0"

func main() {
	if err := nixpack.Run(os.Args[1:], resolveVersion(version)); err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(1)
	}
}

func resolveVersion(v string) string {
	if v != "" && v != "dev" {
		return v
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	return "dev"
}
