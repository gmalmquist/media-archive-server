package main

import (
	"gwen/archivemedia/webserver"

  "fmt"
  "log"
)

func main() {
  if err := webserver.Serve(); err != nil {
    log.Fatal(fmt.Sprintf("error running server: %q", err))
  }
}

