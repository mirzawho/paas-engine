package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	flags := flag.NewFlagSet("release", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	mode := flags.String("mode", "", "prepare, verify, or publish")
	directory := flags.String("package-dir", "", "exact coordinated package directory")
	version := flags.String("version", "", "explicit operator-vMAJOR.MINOR.PATCH")
	source := flags.String("source-revision", "", "explicit full lowercase 40- or 64-hex Git source ID")
	if err := flags.Parse(args); err != nil || flags.NArg() != 0 || *mode == "" || *directory == "" || *version == "" || *source == "" {
		return errors.New("invalid release arguments: mode, package-dir, version, and source-revision are required")
	}
	switch *mode {
	case "prepare":
		return Prepare(*directory, *version, *source)
	case "verify":
		return Verify(*directory, *version, *source)
	case "publish":
		parts := strings.Split(os.Getenv("GITHUB_REPOSITORY"), "/")
		if len(parts) != 2 {
			return errors.New("GITHUB_REPOSITORY must identify owner/repository")
		}
		client := Client{
			APIBaseURL: "https://api.github.com", UploadBaseURL: "https://uploads.github.com",
			Owner: parts[0], Repository: parts[1], Token: os.Getenv("GITHUB_TOKEN"),
		}
		return client.Publish(context.Background(), *directory, *version, *source)
	default:
		return errors.New("release mode must be prepare, verify, or publish")
	}
}
