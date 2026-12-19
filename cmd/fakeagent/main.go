package main

import (
	"fmt"
	"os"

	"github.com/winstonajr/mestrion/internal/testing/fakeagent"
)

func main() {
	if err := fakeagent.Serve(os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
