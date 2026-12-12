// Command agygate sets up account access from an Antigravity refresh token.
package main

import (
	"fmt"
	"os"

	"github.com/andreeyka/agygate/internal/cli"
)

func main() {
	if err := cli.Run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintf(os.Stderr, "agygate: error: %v\n", err)
		os.Exit(1)
	}
}
