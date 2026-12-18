package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"
)

type githubReleaseFixture struct {
	t                          *testing.T
	server                     *httptest.Server
	files                      map[string][]byte
	uploaded                   map[string][]byte
	downloaded                 map[string]bool
	requests                   []string
	scenario                   string
	apiURL, uploadURL          string
	created, published         bool
	releaseChecked, tagChecked bool
	listPages                  []int
	uploadAttempts             int
	failureInjected            bool
	source                     string
	byTagChecked               bool
	refCreated                 bool
	refCreateAttempts          int
	refSHA, refType            string
	refReadBeforeDraft         bool
	refReadAfterAssets         bool
	lastRefReadRequest         int
	refReads                   int
}

const testToken = "synthetic-release-token-not-a-real-credential"
const testAPIRepo = "/repos/example/operator"

func newGitHubReleaseFixture(t *testing.T, dir, scenario string) *githubReleaseFixture {
	t.Helper()
	fixture := &githubReleaseFixture{
		t: t, files: map[string][]byte{}, uploaded: map[string][]byte{},
		downloaded: map[string]bool{}, scenario: scenario,
		source:             testMetadata(t, readTestFile(t, filepath.Join(dir, "metadata.txt")))["source_revision"],
		lastRefReadRequest: -1,
	}
	for _, name := range append(append([]string{}, testAssets...), "SHA256SUMS") {
		fixture.files[name] = readTestFile(t, filepath.Join(dir, name))
	}
	fixture.server = httptest.NewServer(http.HandlerFunc(fixture.serveHTTP))
	fixture.apiURL, fixture.uploadURL = fixture.server.URL, fixture.server.URL
	t.Cleanup(fixture.server.Close)
	return fixture
}

func (f *githubReleaseFixture) client() *Client {
	return &Client{
		HTTPClient: f.server.Client(), APIBaseURL: f.server.URL,
		UploadBaseURL: f.server.URL, Owner: "example", Repository: "operator", Token: testToken,
	}
}

func (f *githubReleaseFixture) json(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		f.t.Error("fixture response failed")
	}
}

func (f *githubReleaseFixture) release() map[string]any {
	return map[string]any{
		"id": 7, "tag_name": testVersion, "target_commitish": f.source, "draft": !f.published,
		"upload_url": f.uploadURL + testAPIRepo + "/releases/7/assets{?name,label}",
		"url":        f.apiURL + testAPIRepo + "/releases/7",
		"assets_url": f.apiURL + testAPIRepo + "/releases/7/assets",
	}
}

func (f *githubReleaseFixture) reference() map[string]any {
	return map[string]any{
		"ref":    "refs/tags/" + testVersion,
		"url":    f.apiURL + testAPIRepo + "/git/refs/tags/" + testVersion,
		"object": map[string]any{"type": f.refType, "sha": f.refSHA, "url": f.apiURL + testAPIRepo + "/git/commits/" + f.refSHA},
	}
}

func (f *githubReleaseFixture) asset(name string) map[string]any {
	// Stable synthetic asset IDs; no assumption about upload order.
	names := []string{"SHA256SUMS", "install.yaml", "metadata.txt", "operator-image.tar"}
	id := 0
	for i, candidate := range names {
		if candidate == name {
			id = i + 11
		}
	}
	return map[string]any{
		"id": id, "name": name, "size": len(f.uploaded[name]), "state": "uploaded",
		"digest":               "sha256:" + testDigest(f.uploaded[name]),
		"url":                  fmt.Sprintf("%s%s/releases/assets/%d", f.apiURL, testAPIRepo, id),
		"browser_download_url": f.apiURL + "/downloads/" + name,
	}
}

func (f *githubReleaseFixture) serveHTTP(w http.ResponseWriter, r *http.Request) {
	f.requests = append(f.requests, r.Method+" "+r.URL.Path)
	auth := r.Header.Get("Authorization")
	if auth != "Bearer "+testToken && auth != "token "+testToken {
		f.t.Error("GitHub API request lacks the injected authentication")
		f.json(w, http.StatusUnauthorized, map[string]string{"message": "authentication required"})
		return
	}
	switch {
	case r.Method == http.MethodGet && r.URL.Path == testAPIRepo+"/releases":
		page := 1
		if raw := r.URL.Query().Get("page"); raw != "" {
			parsed, err := strconv.Atoi(raw)
			if err != nil || parsed < 1 {
				f.t.Error("invalid release-list page")
			} else {
				page = parsed
			}
		}
		f.listPages = append(f.listPages, page)
		switch f.scenario {
		case "release lookup forbidden":
			f.json(w, http.StatusForbidden, map[string]string{"message": "denied " + testToken})
		case "existing public release", "existing draft release":
			f.releaseChecked = true
			release := f.release()
			release["draft"] = f.scenario == "existing draft release"
			f.json(w, http.StatusOK, []any{release})
		case "draft collision on second page", "second release page unavailable":
			if page == 1 {
				perPage := 30
				if requested, err := strconv.Atoi(r.URL.Query().Get("per_page")); err == nil && requested > 0 && requested <= 100 {
					perPage = requested
				}
				others := make([]map[string]any, perPage)
				for i := range others {
					others[i] = map[string]any{"id": 100 + i, "tag_name": fmt.Sprintf("operator-v0.0.%d", i), "draft": false}
				}
				w.Header().Set("Link", fmt.Sprintf(`<%s%s/releases?per_page=%d&page=2>; rel="next", <%s%s/releases?per_page=%d&page=2>; rel="last"`, f.apiURL, testAPIRepo, perPage, f.apiURL, testAPIRepo, perPage))
				f.json(w, http.StatusOK, others)
			} else if page == 2 {
				if f.scenario == "second release page unavailable" {
					f.failureInjected = true
					f.json(w, http.StatusServiceUnavailable, map[string]string{"message": "unavailable " + testToken})
					return
				}
				f.releaseChecked = true
				f.json(w, http.StatusOK, []any{f.release()})
			} else {
				f.t.Error("requested a nonexistent release page")
				f.json(w, http.StatusOK, []any{})
			}
		default:
			f.releaseChecked = true
			f.json(w, http.StatusOK, []any{})
		}
	case r.Method == http.MethodGet && r.URL.Path == testAPIRepo+"/releases/tags/"+testVersion:
		f.byTagChecked = true
		switch f.scenario {
		case "existing public release":
			value := f.release()
			value["draft"] = false
			f.json(w, http.StatusOK, value)
		case "release lookup forbidden":
			f.json(w, http.StatusForbidden, map[string]string{"message": "denied " + testToken})
		default:
			f.json(w, http.StatusNotFound, map[string]string{"message": "Not Found"})
		}
	case r.Method == http.MethodGet && r.URL.Path == testAPIRepo+"/git/ref/tags/"+testVersion:
		f.tagChecked = true
		if f.refSHA != "" {
			f.refReads++
			f.lastRefReadRequest = len(f.requests) - 1
			if !f.created {
				f.refReadBeforeDraft = true
			}
			if f.created && !f.published && len(f.downloaded) == 4 {
				f.refReadAfterAssets = true
			}
			if f.scenario == "ref lookup unavailable before draft" && !f.created {
				f.failureInjected = true
				f.json(w, http.StatusServiceUnavailable, map[string]string{"message": "ref lookup unavailable " + testToken})
				return
			}
			if f.scenario == "ref lookup unavailable after assets" && len(f.downloaded) == 4 {
				f.failureInjected = true
				f.json(w, http.StatusServiceUnavailable, map[string]string{"message": "ref lookup unavailable " + testToken})
				return
			}
			f.json(w, http.StatusOK, f.reference())
			return
		}
		switch f.scenario {
		case "existing tag":
			f.json(w, http.StatusOK, map[string]any{"ref": "refs/tags/" + testVersion, "object": map[string]string{"sha": f.source, "type": "commit"}})
		case "tag lookup unavailable":
			f.json(w, http.StatusServiceUnavailable, map[string]string{"message": "unavailable " + testToken})
		default:
			f.json(w, http.StatusNotFound, map[string]string{"message": "Not Found"})
		}
	case r.Method == http.MethodPost && r.URL.Path == testAPIRepo+"/git/refs":
		f.refCreateAttempts++
		if !f.releaseChecked || !f.byTagChecked || !f.tagChecked {
			f.t.Error("reserved tag before release and tag absence checks")
		}
		if f.refSHA != "" || f.refCreateAttempts != 1 {
			f.t.Error("retried or replaced a version ref")
			f.json(w, http.StatusUnprocessableEntity, map[string]string{"message": "Reference already exists"})
			return
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			f.t.Error("invalid create-reference JSON")
		}
		if body["ref"] != "refs/tags/"+testVersion || body["sha"] != f.source {
			f.t.Error("atomic tag reservation did not preserve exact ref and full source")
		}
		switch f.scenario {
		case "concurrent tag":
			// The initial GET was 404; another writer won before POST /git/refs.
			f.failureInjected = true
			f.refSHA, f.refType = strings.Repeat("f", len(f.source)), "commit"
			f.json(w, http.StatusUnprocessableEntity, map[string]string{"message": "Reference already exists " + testToken})
			return
		case "ref creation unavailable", "ref creation wrong status", "ref creation invalid JSON":
			f.failureInjected = true
			if f.scenario == "ref creation invalid JSON" {
				w.WriteHeader(http.StatusCreated)
				_, _ = w.Write([]byte("{"))
			} else {
				status := http.StatusServiceUnavailable
				if f.scenario == "ref creation wrong status" {
					status = http.StatusOK
				}
				f.json(w, status, map[string]string{"message": "ref creation failed " + testToken})
			}
			return
		}
		f.refCreated, f.refSHA, f.refType = true, f.source, "commit"
		reference := f.reference()
		switch f.scenario {
		case "ref creation wrong name":
			f.failureInjected = true
			reference["ref"] = "refs/tags/operator-v9.9.9"
		case "ref creation wrong SHA":
			f.failureInjected = true
			objectMap(reference["object"])["sha"] = strings.Repeat("f", len(f.source))
		case "ref creation wrong type":
			f.failureInjected = true
			objectMap(reference["object"])["type"] = "tag"
		case "ref creation missing object":
			f.failureInjected = true
			delete(reference, "object")
		case "ref changed before draft":
			// Creation returned the requested commit; a subsequent actual-ref
			// read sees a change. target_commitish deliberately stays original.
			f.failureInjected = true
			f.refSHA = strings.Repeat("f", len(f.source))
		case "ref type changed before draft":
			f.failureInjected = true
			f.refType = "tag"
		}
		f.json(w, http.StatusCreated, reference)
	case r.Method == http.MethodPost && r.URL.Path == testAPIRepo+"/releases":
		if !f.releaseChecked || !f.tagChecked {
			f.t.Error("created release before both absence checks")
		}
		if f.created {
			f.t.Error("created more than one release")
		}
		if !f.refCreated || !f.refReadBeforeDraft || f.refSHA != f.source || f.refType != "commit" {
			f.t.Error("draft created without an atomically reserved and freshly read source-pinned commit ref")
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			f.t.Error("invalid release creation JSON")
		}
		if body["draft"] != true || body["tag_name"] != testVersion || body["target_commitish"] != f.source {
			f.t.Error("release creation must be draft, explicitly versioned and pinned to validated SHA")
		}
		f.created = true
		f.json(w, http.StatusCreated, f.release())
	case r.Method == http.MethodPost && r.URL.Path == testAPIRepo+"/releases/7/assets":
		f.uploadAttempts++
		if !f.created || f.published {
			f.t.Error("asset uploaded outside the new draft phase")
		}
		name := r.URL.Query().Get("name")
		expected, allowed := f.files[name]
		if !allowed {
			f.t.Error("uploaded nonallowlisted asset")
		}
		if _, exists := f.uploaded[name]; exists {
			f.t.Error("replaced an already uploaded asset")
		}
		data, err := io.ReadAll(r.Body)
		if err != nil || !bytes.Equal(data, expected) {
			f.t.Error("upload bytes differ from validated local asset")
		}
		if r.Header.Get("Content-Type") == "" {
			f.t.Error("upload lacks GitHub-required Content-Type")
		}
		if f.scenario == "upload failure" && f.uploadAttempts == 2 {
			f.failureInjected = true
			f.json(w, http.StatusBadGateway, map[string]string{"message": "upload failed " + testToken})
			return
		}
		f.uploaded[name] = data
		asset := f.asset(name)
		if f.uploadAttempts == 2 {
			switch f.scenario {
			case "wrong uploaded name":
				f.failureInjected = true
				asset["name"] = "unrelated.txt"
			case "wrong uploaded size":
				f.failureInjected = true
				asset["size"] = len(data) + 1
			case "incomplete uploaded state":
				f.failureInjected = true
				asset["state"] = "starter"
			case "missing upload response":
				f.failureInjected = true
				f.json(w, http.StatusCreated, map[string]any{})
				return
			}
		}
		f.json(w, http.StatusCreated, asset)
	case r.Method == http.MethodGet && r.URL.Path == testAPIRepo+"/releases/7/assets":
		var assets []map[string]any
		for name := range f.uploaded {
			assets = append(assets, f.asset(name))
		}
		f.json(w, http.StatusOK, assets)
	case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, testAPIRepo+"/releases/assets/"):
		var name string
		for candidate := range f.uploaded {
			if f.asset(candidate)["url"] == f.apiURL+r.URL.Path {
				name = candidate
			}
		}
		if name == "" {
			f.json(w, http.StatusNotFound, map[string]string{"message": "Not Found"})
			return
		}
		if r.Header.Get("Accept") != "application/octet-stream" {
			// Metadata is not proof of downloaded bytes.
			f.json(w, http.StatusOK, f.asset(name))
			return
		}
		if f.scenario == "download failure" {
			f.failureInjected = true
			f.json(w, http.StatusServiceUnavailable, map[string]string{"message": "download failed " + testToken})
			return
		}
		data := append([]byte(nil), f.uploaded[name]...)
		if f.scenario == "download corruption" && len(data) > 0 {
			f.failureInjected = true
			data[0] ^= 1
		}
		f.downloaded[name] = true
		if f.scenario == "ref changed after assets" && len(f.downloaded) == 4 {
			f.failureInjected = true
			f.refSHA = strings.Repeat("f", len(f.source))
		}
		if f.scenario == "ref type changed after assets" && len(f.downloaded) == 4 {
			f.failureInjected = true
			f.refType = "tag"
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.WriteHeader(http.StatusOK)
		if _, err := w.Write(data); err != nil {
			f.t.Error("download fixture failed")
		}
	case r.Method == http.MethodPatch && r.URL.Path == testAPIRepo+"/releases/7":
		if !f.created || f.published || len(f.uploaded) != 4 || len(f.downloaded) != 4 {
			f.t.Error("publication occurred before all four exact assets were uploaded and downloaded")
		}
		if !f.refCreated || !f.refReadAfterAssets || f.lastRefReadRequest != len(f.requests)-2 || f.refSHA != f.source || f.refType != "commit" {
			f.t.Error("publication lacked an immediately preceding actual-ref check after asset verification")
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body["draft"] != false {
			f.t.Error("publication must explicitly change draft to false")
		}
		if target, ok := body["target_commitish"]; ok && target != f.source {
			f.t.Error("publication changed the validated source")
		}
		if tag, ok := body["tag_name"]; ok && tag != testVersion {
			f.t.Error("publication changed the version")
		}
		f.published = true
		f.json(w, http.StatusOK, f.release())
	default:
		// In particular DELETE, tag overwrites, and asset replacement are forbidden.
		f.t.Errorf("unexpected GitHub operation: %s %s", r.Method, r.URL.Path)
		f.json(w, http.StatusNotFound, map[string]string{"message": "Not Found"})
	}
}

func TestPublishOnlyCompleteNewVersion(t *testing.T) {
	t.Run("complete new version", func(t *testing.T) {
		dir := testPreparedPackage(t)
		server := newGitHubReleaseFixture(t, dir, "")
		if err := server.client().Publish(context.Background(), dir, testVersion, testSource); err != nil {
			t.Fatalf("valid complete release rejected: %v", err)
		}
		if !server.created || !server.published || !server.releaseChecked || !server.tagChecked {
			t.Error("did not execute absence checks, draft creation and publication")
		}
		var names []string
		for name := range server.uploaded {
			names = append(names, name)
		}
		sort.Strings(names)
		if !reflect.DeepEqual(names, []string{"SHA256SUMS", "install.yaml", "metadata.txt", "operator-image.tar"}) {
			t.Error("did not upload exactly the four coordinated assets")
		}
		if len(server.downloaded) != 4 {
			t.Error("did not verify every authenticated asset download")
		}
	})
	for _, scenario := range []string{"existing public release", "existing draft release", "draft collision on second page", "second release page unavailable", "existing tag", "release lookup forbidden", "tag lookup unavailable"} {
		t.Run(scenario, func(t *testing.T) {
			dir := testPreparedPackage(t)
			server := newGitHubReleaseFixture(t, dir, scenario)
			err := server.client().Publish(context.Background(), dir, testVersion, testSource)
			if err == nil {
				t.Error("unsafe or indeterminate version availability accepted")
			}
			if err != nil && strings.Contains(err.Error(), testToken) {
				t.Error("error leaked authentication material")
			}
			if len(server.requests) == 0 {
				t.Error("did not exercise release/tag lookup behavior")
			}
			if scenario == "existing draft release" && len(server.listPages) == 0 {
				t.Error("did not search authenticated draft releases")
			}
			if scenario == "draft collision on second page" && !reflect.DeepEqual(server.listPages, []int{1, 2}) {
				t.Error("did not follow release-list pagination to find the draft collision")
			}
			if scenario == "second release page unavailable" && !server.failureInjected {
				t.Error("did not reach the paginated lookup failure")
			}
			if (scenario == "existing tag" || scenario == "tag lookup unavailable") && !server.tagChecked {
				t.Error("did not check the tag")
			}
			if server.created || server.uploadAttempts != 0 || server.published {
				t.Error("mutated an existing or unverified version")
			}
		})
	}
	for _, scenario := range []string{"upload failure", "wrong uploaded name", "wrong uploaded size", "incomplete uploaded state", "missing upload response", "download failure", "download corruption"} {
		t.Run(scenario, func(t *testing.T) {
			dir := testPreparedPackage(t)
			server := newGitHubReleaseFixture(t, dir, scenario)
			err := server.client().Publish(context.Background(), dir, testVersion, testSource)
			if err == nil {
				t.Error("incomplete or corrupted release accepted")
			}
			if err != nil && strings.Contains(err.Error(), testToken) {
				t.Error("error leaked authentication material")
			}
			if !server.created || server.uploadAttempts == 0 {
				t.Error("did not reach the draft upload/verification failure")
			}
			if !server.failureInjected {
				t.Error("did not reach the scenario's injected upload/download defect")
			}
			if server.published {
				t.Error("failure exposed a public partial release")
			}
		})
	}
	for _, defect := range []string{"changed manifest", "missing checksum", "rehashed semantic mismatch"} {
		t.Run("local "+defect, func(t *testing.T) {
			dir := testPreparedPackage(t)
			server := newGitHubReleaseFixture(t, dir, "")
			switch defect {
			case "changed manifest":
				replaceTestText(t, dir, "install.yaml", testImage, "paas-engine/operator:other")
			case "missing checksum":
				writeTestFile(t, filepath.Join(dir, "SHA256SUMS"), nil)
			case "rehashed semantic mismatch":
				replaceTestText(t, dir, "install.yaml", testImage, "paas-engine/operator:other")
				rewriteTestChecksums(t, dir)
			}
			if err := server.client().Publish(context.Background(), dir, testVersion, testSource); err == nil {
				t.Error("invalid local package accepted")
			}
			if len(server.requests) != 0 {
				t.Error("invalid package reached GitHub before local validation")
			}
		})
	}
}
