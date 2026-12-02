//go:build !windows

package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "fztbench: at-tmux is Windows only")
	os.Exit(2)
}
