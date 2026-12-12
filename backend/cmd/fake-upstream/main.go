package main

import (
	"os"

	"github.com/bojinyuan00/aits/backend/internal/fakeupstream"
)

func main() {
	if fakeupstream.Run() != nil {
		os.Exit(1)
	}
}
