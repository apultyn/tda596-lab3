package main

import (
	"os"
	"tda596-lab3/src/chord"
)

func main() {
	chord.Run(os.Args[1:], os.Stderr)
}
