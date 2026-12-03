// fzt as its own program, for the repo's tests and go run; in the world it is
// ordos's fzt role (app/fzt's Run).
package main

import (
	"os"

	"github.com/romaine-life/fzt-terminal/app/fzt"
)

func main() { os.Exit(fzt.Main(os.Args)) }
