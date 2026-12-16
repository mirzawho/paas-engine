// This read-only registry is a bounded Phase 1 acceptance fixture, not product code.
package main

import (
	"archive/tar"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"
)

type descriptor struct {
	MediaType string `json:"mediaType"`
	Digest    string `json:"digest"`
	Size      int    `json:"size"`
}
type registry struct {
	manifest       []byte
	manifestDigest string
	blobs          map[string][]byte
	readyFile      string
}

func digest(raw []byte) string {
	sum := sha256.Sum256(raw)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func loadArchive(name string) (*registry, error) {
	file, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	entries := make(map[string][]byte)
	reader := tar.NewReader(file)
	for {
		header, err := reader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if header.Typeflag != tar.TypeReg && header.Typeflag != tar.TypeRegA {
			continue
		}
		// The fixture only accepts a small, single-image Docker-save archive.
		if header.Size < 0 || header.Size > 128<<20 {
			return nil, errors.New("archive entry exceeds fixture bound")
		}
		raw, err := io.ReadAll(reader)
		if err != nil {
			return nil, err
		}
		entries[strings.TrimPrefix(header.Name, "./")] = raw
	}
	var images []struct {
		Config string
		Layers []string
	}
	if json.Unmarshal(entries["manifest.json"], &images) != nil || len(images) != 1 {
		return nil, errors.New("one Docker-save image is required")
	}
	image := images[0]
	config, ok := entries[image.Config]
	if !ok {
		return nil, errors.New("image config is missing")
	}
	var imageConfig map[string]json.RawMessage
	if json.Unmarshal(config, &imageConfig) != nil || imageConfig == nil {
		return nil, errors.New("image config must be a JSON object")
	}
	var settings map[string]json.RawMessage
	if json.Unmarshal(imageConfig["config"], &settings) != nil || settings == nil {
		return nil, errors.New("image container config must be a JSON object")
	}
	labels := make(map[string]json.RawMessage)
	if raw, exists := settings["Labels"]; exists {
		if json.Unmarshal(raw, &labels) != nil {
			return nil, errors.New("image labels must be a JSON object")
		}
		if labels == nil {
			labels = make(map[string]json.RawMessage)
		}
	}
	const isolationLabel = "paas-engine.test/registry-outage"
	if _, exists := labels[isolationLabel]; exists {
		return nil, errors.New("source image already has the registry fixture identity label")
	}
	labels[isolationLabel] = json.RawMessage(`"true"`)
	settings["Labels"], err = json.Marshal(labels)
	if err != nil {
		return nil, err
	}
	imageConfig["config"], err = json.Marshal(settings)
	if err != nil {
		return nil, err
	}
	config, err = json.Marshal(imageConfig)
	if err != nil {
		return nil, err
	}
	result := &registry{blobs: make(map[string][]byte)}
	configDigest := digest(config)
	result.blobs[configDigest] = config
	manifest := struct {
		SchemaVersion int          `json:"schemaVersion"`
		MediaType     string       `json:"mediaType"`
		Config        descriptor   `json:"config"`
		Layers        []descriptor `json:"layers"`
	}{SchemaVersion: 2, MediaType: "application/vnd.oci.image.manifest.v1+json", Config: descriptor{MediaType: "application/vnd.oci.image.config.v1+json", Digest: configDigest, Size: len(config)}}
	for _, name := range image.Layers {
		layer, ok := entries[name]
		if !ok {
			return nil, errors.New("image layer is missing")
		}
		media := "application/vnd.oci.image.layer.v1.tar"
		if len(layer) > 2 && layer[0] == 0x1f && layer[1] == 0x8b {
			media += "+gzip"
		}
		layerDigest := digest(layer)
		result.blobs[layerDigest] = layer
		manifest.Layers = append(manifest.Layers, descriptor{MediaType: media, Digest: layerDigest, Size: len(layer)})
	}
	result.manifest, err = json.Marshal(manifest)
	if err != nil {
		return nil, err
	}
	result.manifestDigest = digest(result.manifest)
	return result, nil
}

func (r *registry) ServeHTTP(w http.ResponseWriter, request *http.Request) {
	info, err := os.Stat(r.readyFile)
	if err != nil || !info.Mode().IsRegular() {
		http.Error(w, "fixture registry unavailable", http.StatusServiceUnavailable)
		return
	}
	if request.Method != http.MethodGet && request.Method != http.MethodHead {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Docker-Distribution-Api-Version", "registry/2.0")
	var body []byte
	media := "application/octet-stream"
	contentDigest := ""
	switch {
	case request.URL.Path == "/v2/":
		body = []byte("{}")
		media = "application/json"
	case request.URL.Path == "/v2/phase1-runtime/manifests/recovery" || request.URL.Path == "/v2/phase1-runtime/manifests/"+r.manifestDigest:
		body = r.manifest
		media = "application/vnd.oci.image.manifest.v1+json"
		contentDigest = r.manifestDigest
	case strings.HasPrefix(request.URL.Path, "/v2/phase1-runtime/blobs/"):
		contentDigest = strings.TrimPrefix(request.URL.Path, "/v2/phase1-runtime/blobs/")
		var exists bool
		body, exists = r.blobs[contentDigest]
		if !exists {
			http.NotFound(w, request)
			return
		}
	default:
		http.NotFound(w, request)
		return
	}
	w.Header().Set("Content-Type", media)
	if contentDigest != "" {
		w.Header().Set("Docker-Content-Digest", contentDigest)
	}
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(http.StatusOK)
	if request.Method == http.MethodGet {
		_, _ = w.Write(body)
	}
}

func main() {
	flags := flag.NewFlagSet("phase1-registry", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	var archive, ready, state string
	flags.StringVar(&archive, "archive", "", "single runtime Docker-save archive")
	flags.StringVar(&ready, "ready-file", "", "owned marker enabling successful responses")
	flags.StringVar(&state, "state-file", "", "new private file for PID and selected port")
	if flags.Parse(os.Args[1:]) != nil || flags.NArg() != 0 || archive == "" || ready == "" || state == "" {
		os.Exit(2)
	}
	fixture, err := loadArchive(archive)
	if err != nil {
		os.Exit(1)
	}
	fixture.readyFile = ready
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		os.Exit(1)
	}
	defer listener.Close()
	stateFile, err := os.OpenFile(state, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		os.Exit(1)
	}
	err = json.NewEncoder(stateFile).Encode(struct {
		PID  int `json:"pid"`
		Port int `json:"port"`
	}{PID: os.Getpid(), Port: listener.Addr().(*net.TCPAddr).Port})
	closeErr := stateFile.Close()
	if err != nil || closeErr != nil {
		os.Exit(1)
	}
	server := &http.Server{Handler: fixture, ReadHeaderTimeout: 5 * time.Second, ErrorLog: log.New(io.Discard, "", 0)}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	go func() {
		<-ctx.Done()
		shutdown, stop := context.WithTimeout(context.Background(), 2*time.Second)
		defer stop()
		_ = server.Shutdown(shutdown)
	}()
	if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		os.Exit(1)
	}
}
