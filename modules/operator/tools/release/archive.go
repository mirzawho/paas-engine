package main

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strings"
)

type savedImage struct {
	Config   string
	RepoTags []string
	Layers   []string
}

// Docker save emits both the legacy layout and, with containerd, an OCI blob
// layout with a Docker-compatible manifest.json. Neither layout is extracted.
func validateArchive(filename, image, imageID, source string) error {
	f, err := os.Open(filename)
	if err != nil {
		return errors.New("could not open image archive")
	}
	defer f.Close()
	var manifest, config, index, layout []byte
	configID := strings.TrimPrefix(imageID, "sha256:")
	members := map[string]string{}
	sizes := map[string]int64{}
	reader := tar.NewReader(f)
	for {
		header, err := reader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return errors.New("image archive is not valid Docker-save tar")
		}
		name := strings.TrimSuffix(header.Name, "/")
		if name == "" || path.Clean(name) != name || strings.HasPrefix(name, "/") || name == ".." || strings.HasPrefix(name, "../") {
			return errors.New("image archive contains an unsafe member path")
		}
		if _, exists := members[name]; exists {
			return errors.New("image archive has duplicate members")
		}
		members[name] = ""
		sizes[name] = header.Size
		if header.Typeflag == tar.TypeDir {
			continue
		}
		if header.Typeflag != tar.TypeReg && header.Typeflag != tar.TypeRegA {
			return errors.New("image archive contains a nonregular member")
		}
		hash := sha256.New()
		var body []byte
		if name == "manifest.json" || name == "index.json" || name == "oci-layout" || name == configID+".json" || name == "blobs/sha256/"+configID {
			if header.Size > 4<<20 {
				return errors.New("image archive metadata is too large")
			}
			body, err = io.ReadAll(io.TeeReader(reader, hash))
		} else {
			_, err = io.Copy(hash, reader)
		}
		if err != nil {
			return errors.New("could not read image archive member")
		}
		members[name] = fmt.Sprintf("%x", hash.Sum(nil))
		if name == "manifest.json" {
			manifest = body
		}
		if name == "index.json" {
			index = body
		}
		if name == "oci-layout" {
			layout = body
		}
		if name == configID+".json" || name == "blobs/sha256/"+configID {
			config = body
		}
	}
	var images []savedImage
	if json.Unmarshal(manifest, &images) != nil || len(images) != 1 {
		return errors.New("archive must contain exactly one Docker-save image")
	}
	saved := images[0]
	if len(saved.RepoTags) != 1 || saved.RepoTags[0] != image ||
		(saved.Config != configID+".json" && saved.Config != "blobs/sha256/"+configID) ||
		members[saved.Config] != configID || len(config) == 0 {
		return errors.New("saved image reference or config digest does not match metadata")
	}
	if strings.HasPrefix(saved.Config, "blobs/") || index != nil || layout != nil {
		if err := validateOCI(f, index, layout, saved, image, members, sizes); err != nil {
			return err
		}
	}
	var settings struct {
		OS, Architecture string
		Config           struct {
			User       string
			Entrypoint []string
			Labels     map[string]string
		}
		RootFS struct {
			Type    string
			DiffIDs []string `json:"diff_ids"`
		}
	}
	if json.Unmarshal(config, &settings) != nil || settings.OS != "linux" || settings.Architecture != "arm64" ||
		settings.Config.Labels["org.opencontainers.image.revision"] != source ||
		settings.Config.User != "65532:65532" || len(settings.Config.Entrypoint) != 1 || settings.Config.Entrypoint[0] != "/operator" ||
		settings.RootFS.Type != "layers" || len(saved.Layers) != 1 || len(saved.Layers) != len(settings.RootFS.DiffIDs) {
		return errors.New("saved image platform, revision, runtime, or rootfs is inconsistent")
	}
	// The supported Dockerfile is FROM scratch with one COPY of /operator.
	layers := map[string]string{}
	for i, name := range saved.Layers {
		if members[name] == "" || !digestPattern.MatchString(settings.RootFS.DiffIDs[i]) || layers[name] != "" {
			return errors.New("saved image layer is missing, duplicated, or malformed")
		}
		if strings.HasPrefix(name, "blobs/sha256/") && strings.TrimPrefix(name, "blobs/sha256/") != members[name] {
			return errors.New("saved image blob digest is inconsistent")
		}
		layers[name] = settings.RootFS.DiffIDs[i]
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return errors.New("could not reread image archive")
	}
	reader = tar.NewReader(f)
	for {
		header, err := reader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return errors.New("could not reread image layers")
		}
		expected, needed := layers[header.Name]
		if !needed {
			continue
		}
		var stream io.Reader = reader
		buffered := bufio.NewReader(reader)
		magic, _ := buffered.Peek(2)
		var compressed *gzip.Reader
		if len(magic) == 2 && magic[0] == 0x1f && magic[1] == 0x8b {
			compressed, err = gzip.NewReader(buffered)
			if err != nil {
				return errors.New("invalid compressed image layer")
			}
			stream = compressed
		} else {
			stream = buffered
		}
		hash := sha256.New()
		tee := io.TeeReader(stream, hash)
		layer := tar.NewReader(tee)
		count := 0
		executable := false
		for {
			entry, err := layer.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				return errors.New("saved image layer is not a tar archive")
			}
			count++
			if entry.Name == "operator" && entry.Typeflag == tar.TypeReg && entry.Size > 0 && entry.Mode&0111 != 0 {
				executable = true
			}
			if _, err := io.Copy(io.Discard, layer); err != nil {
				return errors.New("could not read saved image layer")
			}
		}
		// Include tar padding and validate gzip's trailer as part of diff_id.
		_, err = io.Copy(io.Discard, tee)
		if compressed != nil {
			_ = compressed.Close()
		}
		if err != nil || count != 1 || !executable || expected != fmt.Sprintf("sha256:%x", hash.Sum(nil)) {
			return errors.New("saved image layer contents or rootfs digest do not match")
		}
		delete(layers, header.Name)
	}
	if len(layers) != 0 {
		return errors.New("saved image layers are incomplete")
	}
	return nil
}

type ociDescriptor struct {
	Digest      string
	MediaType   string
	Size        int64
	Annotations map[string]string
}

// When the optional OCI entrypoint is present, Docker/containerd must not see a
// different image from manifest.json. Validate that second path to the image.
func validateOCI(f *os.File, index, layout []byte, saved savedImage, image string, members map[string]string, sizes map[string]int64) error {
	var layoutInfo struct{ ImageLayoutVersion string }
	var indexInfo struct {
		SchemaVersion int
		Manifests     []ociDescriptor
	}
	if json.Unmarshal(layout, &layoutInfo) != nil || layoutInfo.ImageLayoutVersion != "1.0.0" ||
		json.Unmarshal(index, &indexInfo) != nil || indexInfo.SchemaVersion != 2 || len(indexInfo.Manifests) != 1 {
		return errors.New("OCI archive layout or index is inconsistent")
	}
	descriptor := indexInfo.Manifests[0]
	member := func(d ociDescriptor) string {
		if !digestPattern.MatchString(d.Digest) {
			return ""
		}
		name := "blobs/sha256/" + strings.TrimPrefix(d.Digest, "sha256:")
		if members[name] != strings.TrimPrefix(d.Digest, "sha256:") || sizes[name] != d.Size || d.Size <= 0 {
			return ""
		}
		return name
	}
	name := member(descriptor)
	if name == "" || descriptor.MediaType != "application/vnd.oci.image.manifest.v1+json" {
		return errors.New("OCI archive manifest descriptor does not match its blob")
	}
	for key, value := range descriptor.Annotations {
		if (key == "io.containerd.image.name" && value != image && value != "docker.io/"+image) ||
			(key == "org.opencontainers.image.ref.name" && value != strings.TrimPrefix(image, "paas-engine/operator:")) {
			return errors.New("OCI archive image reference does not match Docker-save metadata")
		}
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return errors.New("could not read OCI image manifest")
	}
	reader := tar.NewReader(f)
	var body []byte
	for {
		header, err := reader.Next()
		if err != nil {
			return errors.New("could not find OCI image manifest")
		}
		if header.Name == name {
			if header.Size > 4<<20 {
				return errors.New("OCI image manifest exceeds size limit")
			}
			body, err = io.ReadAll(reader)
			if err != nil {
				return errors.New("could not read OCI image manifest")
			}
			break
		}
	}
	var manifest struct {
		SchemaVersion int
		Config        ociDescriptor
		Layers        []ociDescriptor
	}
	if json.Unmarshal(body, &manifest) != nil || manifest.SchemaVersion != 2 || member(manifest.Config) != saved.Config ||
		manifest.Config.MediaType != "application/vnd.oci.image.config.v1+json" || len(manifest.Layers) != len(saved.Layers) {
		return errors.New("OCI and Docker-save image configurations disagree")
	}
	for i, layer := range manifest.Layers {
		if member(layer) != saved.Layers[i] || (layer.MediaType != "application/vnd.oci.image.layer.v1.tar" &&
			layer.MediaType != "application/vnd.oci.image.layer.v1.tar+gzip") {
			return errors.New("OCI and Docker-save image layers disagree")
		}
	}
	return nil
}
