package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

func Verify(listing string, required []string) error {
	if len(required) == 0 {
		return errors.New("required test suites must be configured")
	}
	discovered := make(map[string]bool)
	for _, line := range strings.Split(listing, "\n") {
		discovered[strings.TrimSuffix(line, "\r")] = true
	}
	for _, name := range required {
		if name == "" {
			return errors.New("required test names must not be empty")
		}
		if !discovered[name] {
			return errors.New("a required test suite was not discovered")
		}
	}
	return nil
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	listing, err := io.ReadAll(os.Stdin)
	if err != nil {
		return errors.New("test discovery input could not be read")
	}
	return Verify(string(listing), os.Args[1:])
}
