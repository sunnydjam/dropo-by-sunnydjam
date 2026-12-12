// Command validate checks the exact release policy before publication.
package main

import (
	"dropocore/dnsmemory"
	"fmt"
	"io"
	"os"
	"time"
)

func main() {
	b, e := io.ReadAll(io.LimitReader(os.Stdin, dnsmemory.Limit+1))
	c, err := dnsmemory.Verify(b)
	if e != nil || err != nil || c.Expires <= time.Now().Unix() {
		fmt.Fprintln(os.Stderr, "invalid DNS publication")
		os.Exit(1)
	}
}
