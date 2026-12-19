package main

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestLifecyclePackageCLIRequiresExplicitInputs describes: Lifecycle package CLI requires explicit inputs
//
// Run build/verify/help with injected io; standalone help no input or network, invalid/missing identity args exit2, validation/io failure1, successful build/verify0 with empty stdout and sanitized stderr. Build consumes stdin, requires new nonexistent output directory and publishes exactly three complete assets atomically; never overwrites existing outputs. Verify rejects extra/missing/empty/oversized/symlink files. No Kubernetes/registry/release access and no changes to legacy tools/release.
func TestLifecyclePackageCLIRequiresExplicitInputs(t *testing.T) {
	isolateClients(t)
	options := supportedOptions("operator-v0.2.0")
	input, _ := canonicalInput(t)
	reference := referenceArtifacts(t, options)
	for _, command := range []string{"help", "--help"} {
		t.Run(command, func(t *testing.T) {
			reader := &forbiddenReader{}
			var stdout, stderr bytes.Buffer
			exit := Run([]string{command}, reader, &stdout, &stderr)
			if exit != 0 {
				t.Errorf("standalone help exit = %d, want 0", exit)
			}
			if reader.read || stderr.Len() != 0 {
				t.Error("standalone help must not consume stdin or report failure")
			}
			for _, term := range []string{"build", "verify", "--version", "--source-revision", "--image", "--platform", "--kubernetes-minor", "--upgrade-from", "--output-dir", "--package-dir"} {
				if !strings.Contains(stdout.String(), term) {
					t.Errorf("help omits %q", term)
				}
			}
		})
	}
	for _, args := range [][]string{nil, {"publish"}, {"build", "--unknown"}, {"verify", "unexpected"}} {
		name := strings.Join(args, " ")
		if name == "" {
			name = "no-command"
		}
		t.Run(name, func(t *testing.T) {
			expectRunError(t, args, nil, 2)
		})
	}
	for _, command := range []string{"build", "verify"} {
		directoryFlag := "--output-dir"
		if command == "verify" {
			directoryFlag = "--package-dir"
		}
		for _, flag := range []string{"--version", "--source-revision", "--image", "--platform", "--kubernetes-minor", "--upgrade-from", directoryFlag} {
			t.Run(command+"-missing-"+strings.TrimPrefix(flag, "--"), func(t *testing.T) {
				args := packageArgs(command, options, filepath.Join(t.TempDir(), "asset"))
				for i := 1; i < len(args); i += 2 {
					if args[i] == flag {
						args = append(args[:i], args[i+2:]...)
						break
					}
				}
				expectRunError(t, args, nil, 2)
			})
		}
		t.Run(command+"-missing-flag-value", func(t *testing.T) {
			args := packageArgs(command, options, filepath.Join(t.TempDir(), "asset"))
			args = append(args, "--image")
			expectRunError(t, args, nil, 2)
		})
	}
	t.Run("build-publishes-only-three-complete-artifacts", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "new-package")
		var stdout, stderr bytes.Buffer
		if code := Run(packageArgs("build", options, dir), bytes.NewReader(input), &stdout, &stderr); code != 0 {
			t.Fatalf("valid offline package build exit = %d, want 0", code)
		}
		if stdout.Len() != 0 || stderr.Len() != 0 {
			t.Error("successful build must have empty stdout/stderr")
		}
		entries, err := os.ReadDir(dir)
		if err != nil || len(entries) != 3 {
			t.Fatal("successful build must publish exactly three files in its new directory")
		}
		actual := readArtifacts(t, dir)
		for _, entry := range entries {
			info, err := entry.Info()
			if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
				t.Error("all published package artifacts must be complete regular files")
			}
			if entry.Name() != "install.json" && entry.Name() != "metadata.json" && entry.Name() != "SHA256SUMS" {
				t.Error("output directory contains an unexpected asset")
			}
		}
		assertPreserved(t, actual, options)
		if err := Verify(actual, options); err != nil {
			t.Error("CLI-produced package does not verify against explicit identity")
		}
	})
	t.Run("verify-valid-independent-package", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "reference")
		writeArtifacts(t, dir, reference)
		var stdout, stderr bytes.Buffer
		reader := &forbiddenReader{}
		if code := Run(packageArgs("verify", options, dir), reader, &stdout, &stderr); code != 0 {
			t.Errorf("valid offline package verify exit = %d, want 0", code)
		}
		if reader.read || stdout.Len() != 0 || stderr.Len() != 0 {
			t.Error("successful verify must not consume stdin or emit output")
		}
	})
	t.Run("never-overwrite-existing-output", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "existing")
		writeArtifacts(t, dir, reference)
		expectRunError(t, packageArgs("build", options, dir), input, 1)
		got := readArtifacts(t, dir)
		if !bytes.Equal(got.InstallJSON, reference.InstallJSON) || !bytes.Equal(got.MetadataJSON, reference.MetadataJSON) || !bytes.Equal(got.SHA256SUMS, reference.SHA256SUMS) {
			t.Error("failed build modified preexisting package files")
		}
	})
	t.Run("existing-empty-output-is-not-new", func(t *testing.T) {
		dir := t.TempDir()
		expectRunError(t, packageArgs("build", options, dir), input, 1)
	})
	t.Run("validation-before-publication", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "must-not-exist")
		expectRunError(t, packageArgs("build", options, dir), []byte("not: [valid"), 1)
		if _, err := os.Lstat(dir); !os.IsNotExist(err) {
			t.Error("failed validation left an output directory/partial publication")
		}
	})
	t.Run("input-reader-error-before-publication", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "must-not-exist")
		var stdout, stderr bytes.Buffer
		if code := Run(packageArgs("build", options, dir), &forbiddenReader{}, &stdout, &stderr); code != 1 {
			t.Errorf("input I/O failure exit = %d, want 1", code)
		}
		if _, err := os.Lstat(dir); !os.IsNotExist(err) {
			t.Error("input I/O failure published partial output")
		}
	})
	t.Run("output-parent-is-file", func(t *testing.T) {
		parent := filepath.Join(t.TempDir(), "parent-file")
		if err := os.WriteFile(parent, []byte("preserve"), 0600); err != nil {
			t.Fatal("cannot prepare output I/O fixture")
		}
		dir := filepath.Join(parent, "package")
		expectRunError(t, packageArgs("build", options, dir), input, 1)
	})
	t.Run("missing-package-directory", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "absent")
		expectRunError(t, packageArgs("verify", options, dir), nil, 1)
	})
	for _, tc := range []struct {
		name string
		edit func(*testing.T, string)
	}{
		{"extra-file", func(t *testing.T, dir string) {
			if err := os.WriteFile(filepath.Join(dir, "extra.json"), []byte("{}"), 0600); err != nil {
				t.Fatal("cannot prepare extra-file fixture")
			}
		}},
		{"missing-file", func(t *testing.T, dir string) {
			if err := os.Remove(filepath.Join(dir, "metadata.json")); err != nil {
				t.Fatal("cannot prepare missing-file fixture")
			}
		}},
		{"empty-file", func(t *testing.T, dir string) {
			if err := os.Truncate(filepath.Join(dir, "install.json"), 0); err != nil {
				t.Fatal("cannot prepare empty-file fixture")
			}
		}},
		{"grossly-oversized-file", func(t *testing.T, dir string) {
			// A sparse 64 MiB file is a representative grossly oversized fixture,
			// not an assertion that the unspecified exact limit is 64 MiB.
			if err := os.Truncate(filepath.Join(dir, "metadata.json"), 64<<20); err != nil {
				t.Fatal("cannot prepare oversized-file fixture")
			}
		}},
		{"symlink-file", func(t *testing.T, dir string) {
			file := filepath.Join(dir, "install.json")
			target := filepath.Join(t.TempDir(), "synthetic-target")
			content, err := os.ReadFile(file)
			if err != nil || os.WriteFile(target, content, 0600) != nil || os.Remove(file) != nil || os.Symlink(target, file) != nil {
				t.Fatal("cannot prepare symlink fixture")
			}
		}},
		{"directory-instead-of-file", func(t *testing.T, dir string) {
			file := filepath.Join(dir, "SHA256SUMS")
			if os.Remove(file) != nil || os.Mkdir(file, 0700) != nil {
				t.Fatal("cannot prepare nonregular-file fixture")
			}
		}},
	} {
		t.Run("verify-rejects-"+tc.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "reference")
			writeArtifacts(t, dir, reference)
			tc.edit(t, dir)
			expectRunError(t, packageArgs("verify", options, dir), nil, 1)
		})
	}
	t.Run("verify-rejects-symlink-directory", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "reference")
		writeArtifacts(t, dir, reference)
		link := filepath.Join(t.TempDir(), "package-link")
		if err := os.Symlink(dir, link); err != nil {
			t.Fatal("cannot prepare symlink-directory fixture")
		}
		expectRunError(t, packageArgs("verify", options, link), nil, 1)
	})
	t.Run("verify-package-directory-suffixes", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "reference")
		writeArtifacts(t, dir, reference)
		link := filepath.Join(t.TempDir(), "package-link")
		if err := os.Symlink(dir, link); err != nil {
			t.Fatal("cannot prepare symlink-directory suffix fixture")
		}
		for _, suffix := range []struct{ name, value string }{
			{"bare", ""}, {"trailing-slash", "/"}, {"trailing-dot", "/."},
		} {
			t.Run("real-"+suffix.name, func(t *testing.T) {
				var stdout, stderr bytes.Buffer
				reader := &forbiddenReader{}
				// Concatenate literally: filepath.Join would clean away the
				// ordinary pathname syntax this regression needs to exercise.
				code := Run(packageArgs("verify", options, dir+suffix.value), reader, &stdout, &stderr)
				if code != 0 {
					t.Errorf("valid real package directory exit = %d, want 0", code)
				}
				if reader.read || stdout.Len() != 0 || stderr.Len() != 0 {
					t.Error("successful real-directory verification must be silent and not read stdin")
				}
			})
			t.Run("symlink-"+suffix.name, func(t *testing.T) {
				expectRunError(t, packageArgs("verify", options, link+suffix.value), nil, 1)
			})
		}
	})
}

type forbiddenReader struct{ read bool }

func (r *forbiddenReader) Read([]byte) (int, error) {
	r.read = true
	return 0, errors.New("synthetic input read failure")
}

func packageArgs(command string, options Options, dir string) []string {
	directoryFlag := "--output-dir"
	if command == "verify" {
		directoryFlag = "--package-dir"
	}
	return []string{command, "--version", options.Version, "--source-revision", options.SourceRevision,
		"--image", options.Image, "--platform", options.Platform, "--kubernetes-minor", options.KubernetesMinor,
		"--upgrade-from", options.UpgradeFrom, directoryFlag, dir}
}

func expectRunError(t *testing.T, args []string, input []byte, want int) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := Run(args, bytes.NewReader(input), &stdout, &stderr)
	if code != want {
		t.Errorf("Run error exit = %d, want %d", code, want)
	}
	if stdout.Len() != 0 || strings.TrimSpace(stderr.String()) == "" {
		t.Error("error must have empty stdout and an explained stderr diagnostic")
	}
	if strings.ContainsRune(stderr.String(), '\x1b') {
		t.Error("sanitized diagnostics must not contain ANSI bytes")
	}
	for _, arg := range args {
		if filepath.IsAbs(arg) && strings.Contains(stderr.String(), arg) {
			t.Error("sanitized diagnostics disclose a local package/output path")
		}
	}
}

func readArtifacts(t *testing.T, dir string) Artifacts {
	t.Helper()
	read := func(name string) []byte {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal("cannot read expected package asset")
		}
		return data
	}
	return Artifacts{InstallJSON: read("install.json"), MetadataJSON: read("metadata.json"), SHA256SUMS: read("SHA256SUMS")}
}

var _ io.Reader = (*forbiddenReader)(nil)
