package main

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Only the historical restricted release contract uses this fixed list.
const namespaces = "phase1-acceptance,phase1-secondary,operator-example"

var assets = []string{"install.yaml", "operator-image.tar", "metadata.txt"}
var versionPattern = regexp.MustCompile(`^operator-v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)
var sourcePattern = regexp.MustCompile(`^([0-9a-f]{40}|[0-9a-f]{64})$`)
var digestPattern = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

func identity(version, source string) error {
	if !versionPattern.MatchString(version) || !sourcePattern.MatchString(source) {
		return errors.New("an explicit operator-vMAJOR.MINOR.PATCH and full lowercase 40- or 64-hex Git source revision are required")
	}
	return nil
}

func Prepare(directory, version, sourceSHA string) error {
	if err := identity(version, sourceSHA); err != nil {
		return err
	}
	if err := inventory(directory, false); err != nil {
		return err
	}
	metadata, original, scope, err := validatePackage(directory, version, sourceSHA, false)
	if err != nil {
		return err
	}
	for _, key := range []string{"release_version", "target_namespaces", "namespace_scope", "ingress_class"} {
		if _, exists := metadata[key]; exists {
			return errors.New("release metadata already exists; use a fresh package")
		}
	}
	scopeMetadata := "target_namespaces=" + namespaces + "\n"
	if scope == scopeAll {
		scopeMetadata = "namespace_scope=all\n"
	}
	enriched := append(append([]byte{}, original...), []byte("release_version="+version+"\n"+scopeMetadata+"ingress_class=traefik\n")...)
	// Validate all inputs before modifying metadata. Create checksums last and
	// exclusively: an interrupted preparation must never look publish-ready.
	if err := os.WriteFile(filepath.Join(directory, "metadata.txt"), enriched, 0600); err != nil {
		return errors.New("could not write release metadata")
	}
	sums, err := checksums(directory)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(directory, "SHA256SUMS"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return errors.New("could not create new checksum asset")
	}
	_, writeErr := f.Write(sums)
	closeErr := f.Close()
	if writeErr != nil || closeErr != nil {
		_ = os.Remove(filepath.Join(directory, "SHA256SUMS"))
		return errors.New("could not finish checksum asset")
	}
	return nil
}

func Verify(directory, version, sourceSHA string) error {
	if err := identity(version, sourceSHA); err != nil {
		return err
	}
	if err := inventory(directory, true); err != nil {
		return err
	}
	expected, err := checksums(directory)
	if err != nil {
		return err
	}
	actual, err := readSmall(filepath.Join(directory, "SHA256SUMS"), 4096)
	if err != nil || !bytes.Equal(expected, actual) {
		return errors.New("checksum asset does not match the exact ordered package contents")
	}
	_, _, _, err = validatePackage(directory, version, sourceSHA, true)
	return err
}

func inventory(directory string, prepared bool) error {
	info, err := os.Lstat(directory)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("package directory must be a real directory")
	}
	entries, err := os.ReadDir(directory)
	expected := len(assets)
	if prepared {
		expected++
	}
	if err != nil || len(entries) != expected {
		return errors.New("package has missing, extra, or already prepared assets")
	}
	allowed := map[string]bool{"install.yaml": true, "operator-image.tar": true, "metadata.txt": true, "SHA256SUMS": prepared}
	for _, entry := range entries {
		info, err := os.Lstat(filepath.Join(directory, entry.Name()))
		if !allowed[entry.Name()] || err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			return errors.New("package assets must be exact, nonempty regular files without symlinks")
		}
	}
	return nil
}

func readSmall(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, errors.New("could not read package data")
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(data)) > limit {
		return nil, errors.New("package data exceeds its limit or could not be read")
	}
	return data, nil
}

func fileDigest(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, errors.New("could not open package asset")
	}
	defer f.Close()
	h := sha256.New()
	size, err := io.Copy(h, f)
	if err != nil {
		return "", 0, errors.New("could not hash package asset")
	}
	return fmt.Sprintf("%x", h.Sum(nil)), size, nil
}

func checksums(directory string) ([]byte, error) {
	var result strings.Builder
	for _, name := range assets {
		digest, _, err := fileDigest(filepath.Join(directory, name))
		if err != nil {
			return nil, err
		}
		fmt.Fprintf(&result, "%s  %s\n", digest, name)
	}
	return []byte(result.String()), nil
}

func validatePackage(directory, version, source string, prepared bool) (map[string]string, []byte, namespaceScope, error) {
	body, err := readSmall(filepath.Join(directory, "metadata.txt"), 64<<10)
	if err != nil {
		return nil, nil, "", err
	}
	metadata := map[string]string{}
	if !bytes.HasSuffix(body, []byte("\n")) {
		return nil, nil, "", errors.New("metadata must end with a newline")
	}
	for _, line := range strings.Split(strings.TrimSuffix(string(body), "\n"), "\n") {
		key, value, ok := strings.Cut(line, "=")
		if !ok || key == "" || value == "" || metadata[key] != "" || strings.ContainsAny(key+value, "\r\x00") {
			return nil, nil, "", errors.New("metadata must have unique nonempty key=value records")
		}
		metadata[key] = value
	}
	expected := map[string]string{"source_revision": source, "image_reference": "paas-engine/operator:" + source, "platform": "linux/arm64"}
	for key, value := range expected {
		if metadata[key] != value {
			return nil, nil, "", errors.New("package metadata identity or supported settings do not match")
		}
	}
	if !digestPattern.MatchString(metadata["image_id"]) {
		return nil, nil, "", errors.New("metadata requires a SHA256 image ID")
	}
	for _, key := range []string{"buildx", "go", "controller_gen", "setup_envtest", "envtest_kubernetes", "kustomize", "builder"} {
		if metadata[key] == "" {
			return nil, nil, "", errors.New("package tool metadata is incomplete")
		}
	}
	scope, err := validatedInstallScope(filepath.Join(directory, "install.yaml"), metadata["image_reference"])
	if err != nil {
		return nil, nil, "", err
	}
	if prepared {
		if metadata["release_version"] != version || metadata["ingress_class"] != "traefik" {
			return nil, nil, "", errors.New("package metadata identity or supported settings do not match")
		}
		if (scope == scopeAll && (metadata["namespace_scope"] != "all" || metadata["target_namespaces"] != "")) ||
			(scope == scopeRestricted && (metadata["target_namespaces"] != namespaces || metadata["namespace_scope"] != "")) {
			return nil, nil, "", errors.New("release metadata does not match the validated installation scope")
		}
	}
	if err := validateArchive(filepath.Join(directory, "operator-image.tar"), metadata["image_reference"], metadata["image_id"], source); err != nil {
		return nil, nil, "", err
	}
	return metadata, body, scope, nil
}
