//go:build !windows

package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "fztbench: fzt.dll and at-tmux are Windows only")
	os.Exit(2)
}
