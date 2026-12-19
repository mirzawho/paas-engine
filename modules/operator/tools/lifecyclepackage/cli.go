package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

const packageHelp = `Offline lifecycle package adapter (provisional source catalogue).
  build  --version VALUE --source-revision VALUE --image VALUE --platform VALUE --kubernetes-minor VALUE --upgrade-from VALUE --output-dir NEW_DIRECTORY
  verify --version VALUE --source-revision VALUE --image VALUE --platform VALUE --kubernetes-minor VALUE --upgrade-from VALUE --package-dir DIRECTORY
Build reads canonical HTTPS YAML from stdin. Verify reads exactly three assets.
Limits: canonical YAML/install.json 8 MiB each; metadata.json 1 MiB; SHA256SUMS 4 KiB.
Requires existing jq for the CRD spec fingerprint. No network or cluster access.
`

func Run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 1 && (args[0] == "help" || args[0] == "--help") {
		if _, err := io.WriteString(stdout, packageHelp); err != nil {
			fmt.Fprintln(stderr, "cannot write package help")
			return 1
		}
		return 0
	}
	options, directory, err := parseInvocation(args)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	if args[0] == "build" {
		input, err := readLimited(stdin, installLimit)
		if err == nil {
			var artifacts Artifacts
			artifacts, err = Build(input, options)
			if err == nil {
				err = publishArtifacts(directory, artifacts)
			}
		}
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		return 0
	}
	artifacts, err := readPackage(directory)
	if err == nil {
		err = Verify(artifacts, options)
	}
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	return 0
}

func parseInvocation(args []string) (Options, string, error) {
	invalid := errors.New("use standalone help or build/verify with all explicit identity and directory flags")
	if len(args) == 0 || (args[0] != "build" && args[0] != "verify") {
		return Options{}, "", invalid
	}
	directoryFlag := "--output-dir"
	if args[0] == "verify" {
		directoryFlag = "--package-dir"
	}
	allowed := map[string]bool{
		"--version": true, "--source-revision": true, "--image": true, "--platform": true,
		"--kubernetes-minor": true, "--upgrade-from": true, directoryFlag: true,
	}
	values := map[string]string{}
	for i := 1; i < len(args); i++ {
		flag, value, equal := strings.Cut(args[i], "=")
		if !allowed[flag] || values[flag] != "" {
			return Options{}, "", invalid
		}
		if !equal {
			i++
			if i >= len(args) {
				return Options{}, "", invalid
			}
			value = args[i]
		}
		if value == "" || strings.HasPrefix(value, "--") {
			return Options{}, "", invalid
		}
		values[flag] = value
	}
	if len(values) != len(allowed) {
		return Options{}, "", invalid
	}
	return Options{
		Version: values["--version"], SourceRevision: values["--source-revision"], Image: values["--image"],
		Platform: values["--platform"], KubernetesMinor: values["--kubernetes-minor"], UpgradeFrom: values["--upgrade-from"],
	}, values[directoryFlag], nil
}

func readLimited(reader io.Reader, limit int64) ([]byte, error) {
	if reader == nil {
		return nil, errors.New("package input is unavailable")
	}
	data, err := io.ReadAll(io.LimitReader(reader, limit+1))
	if err != nil || len(data) == 0 || int64(len(data)) > limit {
		return nil, errors.New("package input is empty, unreadable or exceeds its documented size limit")
	}
	return data, nil
}

var assetNames = []string{"install.json", "metadata.json", "SHA256SUMS"}
var assetLimits = []int64{installLimit, metadataLimit, checksumLimit}

func readPackage(directory string) (Artifacts, error) {
	invalid := errors.New("package must contain exactly three nonempty regular assets within their size limits, without symlinks")
	// Remove trailing slash/dot traversal before checking the final directory;
	// otherwise Lstat can observe a symlink's target instead of the link.
	directory = filepath.Clean(directory)
	info, err := os.Lstat(directory)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return Artifacts{}, invalid
	}
	root, err := os.OpenRoot(directory)
	if err != nil {
		return Artifacts{}, invalid
	}
	defer root.Close()
	dir, err := root.Open(".")
	if err != nil {
		return Artifacts{}, invalid
	}
	opened, statErr := dir.Stat()
	entries, readErr := dir.ReadDir(-1)
	closeErr := dir.Close()
	if statErr != nil || !os.SameFile(info, opened) || readErr != nil || closeErr != nil || len(entries) != 3 {
		return Artifacts{}, invalid
	}
	contents := make([][]byte, 3)
	for i, name := range assetNames {
		before, err := root.Lstat(name)
		if err != nil || !before.Mode().IsRegular() || before.Size() <= 0 || before.Size() > assetLimits[i] {
			return Artifacts{}, invalid
		}
		file, err := root.Open(name)
		if err != nil {
			return Artifacts{}, invalid
		}
		opened, statErr := file.Stat()
		// Compare the open handle and both no-follow observations. OpenRoot
		// also prevents a raced symlink from escaping the package directory.
		after, afterErr := root.Lstat(name)
		if statErr != nil || afterErr != nil || !opened.Mode().IsRegular() ||
			!after.Mode().IsRegular() || !os.SameFile(before, opened) || !os.SameFile(after, opened) {
			file.Close()
			return Artifacts{}, invalid
		}
		data, readErr := readLimited(file, assetLimits[i])
		closeErr := file.Close()
		if readErr != nil || closeErr != nil {
			return Artifacts{}, invalid
		}
		contents[i] = data
	}
	return Artifacts{contents[0], contents[1], contents[2]}, nil
}

func publishArtifacts(directory string, artifacts Artifacts) error {
	failed := errors.New("cannot publish a new package directory; existing outputs are never overwritten")
	directory = filepath.Clean(directory)
	if _, err := os.Lstat(directory); !os.IsNotExist(err) {
		return failed
	}
	parent := filepath.Dir(directory)
	stage, err := os.MkdirTemp(parent, ".lifecyclepackage-")
	if err != nil {
		return failed
	}
	// Only this private, newly created staging directory is recursively removed.
	ownedStage, err := os.Lstat(stage)
	if err != nil {
		return failed
	}
	defer func() {
		if stage != "" {
			if current, err := os.Lstat(stage); err == nil && os.SameFile(ownedStage, current) {
				_ = os.RemoveAll(stage)
			}
		}
	}()
	for i, data := range [][]byte{artifacts.InstallJSON, artifacts.MetadataJSON, artifacts.SHA256SUMS} {
		file, err := os.OpenFile(filepath.Join(stage, assetNames[i]), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return failed
		}
		_, writeErr := file.Write(data)
		syncErr := file.Sync()
		closeErr := file.Close()
		if writeErr != nil || syncErr != nil || closeErr != nil {
			return failed
		}
	}
	// Mkdir reserves the absent output atomically, even if another builder
	// published after our initial check. Rename replaces only our own empty
	// reservation, so readers see no partial assets. The parent must not be
	// concurrently modified by an untrusted actor.
	if err := os.Mkdir(directory, 0700); err != nil {
		return failed
	}
	reservation, err := os.Lstat(directory)
	if err != nil {
		return failed
	}
	// os.Rename deliberately rejects an existing directory. POSIX rename
	// permits replacing our owned empty reservation with the completed stage.
	if err := syscall.Rename(stage, directory); err != nil {
		// Never recursively remove an output. Remove only an unchanged, empty
		// reservation created above; a populated/raced output is preserved.
		if current, statErr := os.Lstat(directory); statErr == nil && os.SameFile(reservation, current) {
			_ = os.Remove(directory)
		}
		return failed
	}
	stage = "" // The stage has moved; never clean up a reused staging pathname.
	return nil
}
