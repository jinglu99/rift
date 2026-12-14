// Command fake-tsapi serves the fake Tailscale API for desktop e2e tests and prints its URL.
package main

import (
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"rift/internal/server/tsapi/tsapitest"
)

func main() {
	s := tsapitest.New(`{}`)
	defer s.Close()
	fmt.Println(s.URL)
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, os.Interrupt, syscall.SIGTERM)
	<-ch
}
