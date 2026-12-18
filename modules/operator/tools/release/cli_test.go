package main

import (
	"bytes"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
)

func releaseCLIArgs(mode, dir string) []string {
	return []string{"--mode=" + mode, "--package-dir=" + dir, "--version=" + testVersion, "--source-revision=" + testSource}
}

type releaseRoundTripper func(*http.Request) (*http.Response, error)

func (fn releaseRoundTripper) RoundTrip(request *http.Request) (*http.Response, error) {
	return fn(request)
}

// Intercept the process's default HTTP transport. Even an incorrect CLI cannot
// contact the real GitHub API or another external destination during this test.
func interceptReleaseCLIHTTP(t *testing.T, handler releaseRoundTripper) {
	t.Helper()
	original := http.DefaultTransport
	http.DefaultTransport = handler
	t.Cleanup(func() { http.DefaultTransport = original })
}

func TestReleaseCLIRequiresExplicitValidatedInputs(t *testing.T) {
	interceptReleaseCLIHTTP(t, func(request *http.Request) (*http.Response, error) {
		t.Error("invalid CLI input attempted HTTP access")
		return nil, &url.Error{Op: "test", URL: "https://example.test", Err: http.ErrNotSupported}
	})
	t.Setenv("GITHUB_TOKEN", "")
	t.Setenv("GITHUB_REPOSITORY", "")
	t.Run("prepare", func(t *testing.T) {
		dir := testBasePackage(t)
		if err := run(releaseCLIArgs("prepare", dir)); err != nil {
			t.Fatalf("explicit prepare rejected: %v", err)
		}
		readTestFile(t, filepath.Join(dir, "SHA256SUMS"))
	})
	t.Run("verify", func(t *testing.T) {
		if err := run(releaseCLIArgs("verify", testPreparedPackage(t))); err != nil {
			t.Fatalf("explicit verify rejected: %v", err)
		}
	})
	for _, missing := range []string{"mode", "package-dir", "version", "source-revision"} {
		t.Run("missing "+missing, func(t *testing.T) {
			dir := testBasePackage(t)
			var args []string
			for _, arg := range releaseCLIArgs("prepare", dir) {
				if !strings.HasPrefix(arg, "--"+missing+"=") {
					args = append(args, arg)
				}
			}
			if err := run(args); err == nil {
				t.Error("missing explicit CLI input accepted")
			}
		})
	}
	for _, extra := range []string{"--unknown=value", "unexpected-positional", "--api-base-url=https://example.test", "--upload-base-url=https://example.test", "--token=" + testToken} {
		t.Run("unsupported "+strings.Split(extra, "=")[0], func(t *testing.T) {
			dir := testBasePackage(t)
			before := readTestFile(t, filepath.Join(dir, "metadata.txt"))
			err := run(append(releaseCLIArgs("prepare", dir), extra))
			if err == nil {
				t.Error("unknown or unsafe CLI argument accepted")
			}
			if err != nil && strings.Contains(err.Error(), testToken) {
				t.Error("CLI error disclosed supplied token material")
			}
			if !bytes.Equal(before, readTestFile(t, filepath.Join(dir, "metadata.txt"))) {
				t.Error("argument rejection occurred after mutating package metadata")
			}
		})
	}
	t.Run("unknown mode", func(t *testing.T) {
		if err := run(releaseCLIArgs("unapproved", testBasePackage(t))); err == nil {
			t.Error("unknown mode accepted")
		}
	})
	for _, credentials := range []struct{ name, token, repository string }{
		{"missing token", "", "example/operator"},
		{"missing repository", testToken, ""},
		{"invalid repository", testToken, "example/operator/extra"},
	} {
		t.Run(credentials.name, func(t *testing.T) {
			t.Setenv("GITHUB_TOKEN", credentials.token)
			t.Setenv("GITHUB_REPOSITORY", credentials.repository)
			if err := run(releaseCLIArgs("publish", testPreparedPackage(t))); err == nil {
				t.Error("publication without valid environment credentials accepted")
			}
		})
	}
}

func TestReleaseCLIPublishesOnlyThroughFixedGitHubEndpoints(t *testing.T) {
	dir := testPreparedPackage(t)
	server := newGitHubReleaseFixture(t, dir, "")
	server.apiURL, server.uploadURL = "https://api.github.com", "https://uploads.github.com"
	t.Setenv("GITHUB_TOKEN", testToken)
	t.Setenv("GITHUB_REPOSITORY", "example/operator")
	target, err := url.Parse(server.server.URL)
	if err != nil {
		t.Fatal(err)
	}
	localTransport := server.server.Client().Transport
	interceptReleaseCLIHTTP(t, func(request *http.Request) (*http.Response, error) {
		if request.URL.Scheme != "https" || (request.URL.Host != "api.github.com" && request.URL.Host != "uploads.github.com") {
			t.Error("CLI attempted a nonfixed GitHub endpoint")
			return nil, http.ErrNotSupported
		}
		if request.Method == http.MethodPost && strings.HasSuffix(request.URL.Path, "/assets") && request.URL.Host != "uploads.github.com" {
			t.Error("CLI asset upload did not use the fixed upload endpoint")
		}
		clone := request.Clone(request.Context())
		copyURL := *request.URL
		clone.URL = &copyURL
		clone.URL.Scheme, clone.URL.Host = target.Scheme, target.Host
		return localTransport.RoundTrip(clone)
	})
	// Production-shaped response URLs still pass through the local interception.
	if err := run(releaseCLIArgs("publish", dir)); err != nil {
		t.Fatalf("valid explicit CLI publication rejected: %v", err)
	}
	if !server.published {
		t.Error("CLI did not complete validated draft publication")
	}
}
