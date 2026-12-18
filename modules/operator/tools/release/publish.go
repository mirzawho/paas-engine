package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type Client struct {
	HTTPClient    *http.Client
	APIBaseURL    string
	UploadBaseURL string
	Owner         string
	Repository    string
	Token         string
}

var repositoryPart = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]*$`)

type releaseResponse struct {
	ID              int64  `json:"id"`
	Tag             string `json:"tag_name"`
	TargetCommitish string `json:"target_commitish"`
	Draft           bool   `json:"draft"`
}

type referenceResponse struct {
	Ref    string `json:"ref"`
	Object struct {
		Type string `json:"type"`
		SHA  string `json:"sha"`
	} `json:"object"`
}

type assetResponse struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	State  string `json:"state"`
	Digest string `json:"digest"`
}

type assetIdentity struct {
	size   int64
	digest string
}

func (client *Client) Publish(ctx context.Context, directory, version, sourceSHA string) error {
	if err := Verify(directory, version, sourceSHA); err != nil {
		return err
	}
	if client.Token == "" || !repositoryPart.MatchString(client.Owner) || !repositoryPart.MatchString(client.Repository) {
		return errors.New("publication requires an environment token and valid owner/repository")
	}
	for _, base := range []string{client.APIBaseURL, client.UploadBaseURL} {
		u, err := url.Parse(base)
		if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != "" ||
			(u.Scheme != "http" && u.Scheme != "https") {
			return errors.New("invalid publication API configuration")
		}
	}
	// Copy rather than mutate an injected caller's HTTP client. Bound each
	// request and prevent credentials following asset redirects to another host.
	httpClient := http.Client{Timeout: 15 * time.Minute}
	if client.HTTPClient != nil {
		httpClient = *client.HTTPClient
		if httpClient.Timeout == 0 {
			httpClient.Timeout = 15 * time.Minute
		}
	}
	httpClient.CheckRedirect = func(request *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return errors.New("too many redirects")
		}
		if request.URL.Scheme != via[0].URL.Scheme || request.URL.Host != via[0].URL.Host {
			request.Header.Del("Authorization")
		}
		if via[0].URL.Scheme == "https" && request.URL.Scheme != "https" {
			return errors.New("insecure redirect")
		}
		return nil
	}
	copyClient := *client
	copyClient.HTTPClient = &httpClient
	client = &copyClient
	repoPath := "/repos/" + client.Owner + "/" + client.Repository
	api := client.APIBaseURL + repoPath
	names := append(append([]string{}, assets...), "SHA256SUMS")
	local := map[string]assetIdentity{}
	for _, name := range names {
		digest, size, err := fileDigest(filepath.Join(directory, name))
		if err != nil {
			return err
		}
		local[name] = assetIdentity{size, "sha256:" + digest}
	}
	// GET releases/tags alone does not promise draft visibility. Enumerate the
	// authenticated list and its pagination before any mutation.
	for page := 1; ; page++ {
		if page > 10000 {
			return errors.New("release inventory exceeds the safe lookup limit")
		}
		var releases []releaseResponse
		headers, err := client.json(ctx, http.MethodGet, api+"/releases?per_page=100&page="+strconv.Itoa(page), nil, http.StatusOK, &releases)
		if err != nil {
			return err
		}
		if releases == nil {
			return errors.New("GitHub release inventory is not a JSON array")
		}
		for _, release := range releases {
			if release.Tag == version {
				return errors.New("release version already exists, including drafts; inspect remote state before recovery")
			}
		}
		if !strings.Contains(headers.Get("Link"), `rel="next"`) && len(releases) < 100 {
			break
		}
	}
	if err := client.requireAbsent(ctx, api+"/releases/tags/"+version); err != nil {
		return err
	}
	if err := client.requireAbsent(ctx, api+"/git/ref/tags/"+version); err != nil {
		return err
	}
	// Creation, unlike the preceding absence lookup, atomically rejects a
	// concurrent writer. Never adopt, update, or delete an existing version ref.
	var reference referenceResponse
	_, err := client.json(ctx, http.MethodPost, api+"/git/refs", map[string]string{
		"ref": "refs/tags/" + version, "sha": sourceSHA,
	}, http.StatusCreated, &reference)
	if err != nil {
		return err
	}
	if !matchesReference(reference, version, sourceSHA) {
		return errors.New("created tag ref does not match the requested commit; inspect remote state before recovery")
	}
	if err := client.requirePinnedReference(ctx, api, version, sourceSHA); err != nil {
		return err
	}
	var release releaseResponse
	_, err = client.json(ctx, http.MethodPost, api+"/releases", map[string]any{
		"tag_name": version, "target_commitish": sourceSHA, "name": version, "draft": true,
	}, http.StatusCreated, &release)
	if err != nil {
		return err
	}
	if release.ID <= 0 || !release.Draft || release.Tag != version || release.TargetCommitish != sourceSHA {
		return errors.New("created release response does not match the requested draft; inspect remote state")
	}
	releasePath := repoPath + "/releases/" + strconv.FormatInt(release.ID, 10)
	uploaded := map[string]int64{}
	ids := map[int64]bool{}
	for _, name := range names {
		expected := local[name]
		f, err := os.Open(filepath.Join(directory, name))
		if err != nil {
			return errors.New("could not open validated upload asset; draft remains unpublished")
		}
		hash := sha256.New()
		response, err := client.request(ctx, http.MethodPost, client.UploadBaseURL+releasePath+"/assets?name="+url.QueryEscape(name),
			io.TeeReader(f, hash), expected.size, "application/octet-stream", "application/vnd.github+json")
		if err != nil {
			_ = f.Close()
			return err
		}
		var asset assetResponse
		err = decodeResponse(response, http.StatusCreated, &asset)
		_ = f.Close()
		if err != nil {
			return err
		}
		if !matchesAsset(asset, name, expected) || ids[asset.ID] || expected.digest != fmt.Sprintf("sha256:%x", hash.Sum(nil)) {
			return errors.New("uploaded asset identity, size, state, or digest is inconsistent; draft remains unpublished")
		}
		uploaded[name], ids[asset.ID] = asset.ID, true
	}
	var listed []assetResponse
	headers, err := client.json(ctx, http.MethodGet, client.APIBaseURL+releasePath+"/assets?per_page=100", nil, http.StatusOK, &listed)
	if err != nil {
		return err
	}
	if len(listed) != len(names) || strings.Contains(headers.Get("Link"), `rel="next"`) {
		return errors.New("draft asset inventory is incomplete or unexpected")
	}
	seen := map[string]bool{}
	for _, asset := range listed {
		expected, exists := local[asset.Name]
		if !exists || seen[asset.Name] || uploaded[asset.Name] != asset.ID || !matchesAsset(asset, asset.Name, expected) {
			return errors.New("draft asset metadata does not match validated uploads")
		}
		seen[asset.Name] = true
		response, err := client.request(ctx, http.MethodGet, api+"/releases/assets/"+strconv.FormatInt(asset.ID, 10),
			nil, 0, "", "application/octet-stream")
		if err != nil {
			return err
		}
		if response.StatusCode != http.StatusOK {
			_ = response.Body.Close()
			return errors.New("uploaded asset download failed; draft remains unpublished")
		}
		hash := sha256.New()
		size, readErr := io.Copy(hash, io.LimitReader(response.Body, expected.size+1))
		_ = response.Body.Close()
		if readErr != nil || size != expected.size || expected.digest != fmt.Sprintf("sha256:%x", hash.Sum(nil)) {
			return errors.New("uploaded asset download bytes do not match the package; draft remains unpublished")
		}
	}
	if err := Verify(directory, version, sourceSHA); err != nil {
		return err
	}
	// target_commitish is not proof of the tag's actual target. Read the ref
	// after verifying all asset bytes, immediately before requesting publication.
	if err := client.requirePinnedReference(ctx, api, version, sourceSHA); err != nil {
		return err
	}
	var published releaseResponse
	_, err = client.json(ctx, http.MethodPatch, client.APIBaseURL+releasePath, map[string]any{"draft": false}, http.StatusOK, &published)
	if err != nil {
		return err
	}
	if published.ID != release.ID || published.Draft || published.Tag != version || published.TargetCommitish != sourceSHA {
		return errors.New("publication response is inconsistent; inspect remote state before retrying")
	}
	// A separate writer can still mutate a ref between service calls. Do not
	// report success without checking its actual identity after publication.
	return client.requirePinnedReference(ctx, api, version, sourceSHA)
}

func matchesReference(reference referenceResponse, version, source string) bool {
	return reference.Ref == "refs/tags/"+version && reference.Object.Type == "commit" && reference.Object.SHA == source
}

func (client *Client) requirePinnedReference(ctx context.Context, api, version, source string) error {
	var reference referenceResponse
	_, err := client.json(ctx, http.MethodGet, api+"/git/ref/tags/"+version, nil, http.StatusOK, &reference)
	if err != nil {
		return err
	}
	if !matchesReference(reference, version, source) {
		return errors.New("actual tag ref does not match the validated commit; inspect remote state before recovery")
	}
	return nil
}

func matchesAsset(asset assetResponse, name string, expected assetIdentity) bool {
	return asset.ID > 0 && asset.Name == name && asset.Size == expected.size && asset.State == "uploaded" && asset.Digest == expected.digest
}

func (client *Client) request(ctx context.Context, method, endpoint string, body io.Reader, size int64, contentType, accept string) (*http.Response, error) {
	request, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return nil, errors.New("could not construct GitHub request")
	}
	request.ContentLength = size
	request.Header.Set("Authorization", "Bearer "+client.Token)
	request.Header.Set("Accept", accept)
	request.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	request.Header.Set("User-Agent", "paas-engine-operator-release")
	if contentType != "" {
		request.Header.Set("Content-Type", contentType)
	}
	response, err := client.HTTPClient.Do(request)
	if err != nil {
		// Transport errors can contain endpoint or credential data. Do not echo
		// them or response bodies, including through CLI diagnostics.
		return nil, errors.New("GitHub request failed; inspect remote state before retrying")
	}
	return response, nil
}

func decodeResponse(response *http.Response, status int, output any) error {
	defer response.Body.Close()
	if response.StatusCode != status {
		return fmt.Errorf("GitHub request returned HTTP %d; inspect remote state before retrying", response.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, (4<<20)+1))
	if err != nil || len(data) > 4<<20 || json.Unmarshal(data, output) != nil {
		return errors.New("GitHub response was invalid or exceeded its size limit")
	}
	return nil
}

func (client *Client) json(ctx context.Context, method, endpoint string, input any, status int, output any) (http.Header, error) {
	var body []byte
	var err error
	if input != nil {
		body, err = json.Marshal(input)
		if err != nil {
			return nil, errors.New("could not encode GitHub request")
		}
	}
	response, err := client.request(ctx, method, endpoint, bytes.NewReader(body), int64(len(body)), "application/json", "application/vnd.github+json")
	if err != nil {
		return nil, err
	}
	return response.Header, decodeResponse(response, status, output)
}

func (client *Client) requireAbsent(ctx context.Context, endpoint string) error {
	response, err := client.request(ctx, http.MethodGet, endpoint, nil, 0, "", "application/vnd.github+json")
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusNotFound {
		return nil
	}
	if response.StatusCode == http.StatusOK {
		return errors.New("release or tag already exists; overwrites and automatic draft recovery are forbidden")
	}
	return fmt.Errorf("GitHub absence check returned HTTP %d; publication refused", response.StatusCode)
}
