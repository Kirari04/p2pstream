//go:build linux

package main

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"p2pstream/internal/agentupdate"
)

type fakeGitHub map[string]string

func (f fakeGitHub) RoundTrip(req *http.Request) (*http.Response, error) {
	body, ok := f[req.URL.String()]
	if !ok {
		return nil, fmt.Errorf("unexpected URL %s", req.URL)
	}
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
}

func TestReleaseDiscoveryAndVerification(t *testing.T) {
	old := github.Transport
	t.Cleanup(func() { github.Transport = old })
	const base = "https://github.com/" + repo + "/releases/download/v1.2.3/"
	const indexURL = base + "p2pstream_v1.2.3_image_index.json"
	f := fakeGitHub{
		"https://api.github.com/repos/" + repo + "/releases?per_page=100": `[
    {"tag_name":"v1.2.4","draft":true,"published_at":"2026-01-01T00:00:00Z"},
    {"tag_name":"v1.2.5-staging.1","prerelease":true,"published_at":"2026-01-01T00:00:00Z"},
    {"tag_name":"v1.2.3","published_at":"2026-01-01T00:00:00Z"},
    {"tag_name":"v1.2.2","published_at":"2026-01-01T00:00:00Z"}]`,
	}
	github.Transport = f
	p := defaults()
	r, eligible, err := lookup(p, "v1.2.1", map[string]*failure{"v1.2.3": {}})
	if err != nil || eligible.Version != "v1.2.2" || r.Version != "v1.2.3" {
		t.Fatal(r, err)
	}
	f[indexURL] = `{"schemaVersion":2,"mediaType":"application/vnd.oci.image.index.v1+json","manifests":[{"mediaType":"application/vnd.oci.image.manifest.v1+json","digest":"sha256:` + strings.Repeat("a", 64) + `","size":12,"platform":{"architecture":"amd64","os":"linux"}},{"mediaType":"application/vnd.oci.image.manifest.v1+json","digest":"sha256:` + strings.Repeat("b", 64) + `","size":12,"platform":{"architecture":"arm64","os":"linux"}}]}`
	image, err := agentupdate.ParseOCIImageIndex(registry, []byte(f[indexURL]))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	versionRange := agentupdate.VersionRange{Min: "v1.0.0", Max: "v2.0.0"}
	manifest := agentupdate.Manifest{
		SchemaVersion: 1, Channel: "stable", Version: r.Version, Commit: strings.Repeat("c", 40), Sequence: 123,
		PublishedAt: now.Add(-time.Hour).Format(time.RFC3339), ExpiresAt: now.Add(time.Hour).Format(time.RFC3339),
		MinimumSafeVersion: "v1.0.0", SecurityEpoch: 1,
		Compatibility: agentupdate.Compatibility{Server: versionRange, Updater: versionRange, Protocol: agentupdate.ProtocolRange{Min: 1, Max: 2}},
		Artifacts:     []agentupdate.Artifact{{OS: "linux", Arch: "amd64", Name: "p2pstream_v1.2.3_linux_amd64", Size: 1, SHA256: strings.Repeat("1", 64)}},
		OCIImages:     []agentupdate.OCIImage{image},
	}
	raw, err := agentupdate.CanonicalManifest(manifest)
	if err != nil {
		t.Fatal(err)
	}
	f[base+"p2pstream_agent_update_manifest.json"] = string(raw)
	if got, err := verifiedImage(r, p); err != nil || got != registry+"@"+image.Digest {
		t.Fatal(got, err)
	}
	f[indexURL] += " "
	if _, err := verifiedImage(r, p); err == nil {
		t.Fatal("accepted altered index bytes")
	}
}

func TestYoungReleaseDoesNotBlockMatureRelease(t *testing.T) {
	old := github.Transport
	t.Cleanup(func() { github.Transport = old })
	github.Transport = fakeGitHub{"https://api.github.com/repos/" + repo + "/releases?per_page=100": fmt.Sprintf(`[{"tag_name":"v1.0.2","published_at":%q},{"tag_name":"v1.0.1","published_at":%q}]`, stamp(), time.Now().Add(-48*time.Hour).Format(time.RFC3339))}
	latest, eligible, err := lookup(defaults(), "v1.0.0", nil)
	if err != nil || latest.Version != "v1.0.2" || eligible.Version != "v1.0.1" {
		t.Fatal(latest, eligible, err)
	}
}

type pageTransport func(*http.Request) (*http.Response, error)

func (f pageTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestReleasePageBoundary(t *testing.T) {
	old, pages := github.Transport, releasePages
	t.Cleanup(func() { github.Transport, releasePages = old, pages })
	const url = "https://api.github.com/repos/" + repo + "/releases?per_page=100"
	entries := make([]string, 100)
	for i := range entries {
		entries[i] = fmt.Sprintf(`{"tag_name":"v1.1.%d","published_at":"2020-01-01T00:00:00Z"}`, i)
	}
	full := "[" + strings.Join(entries, ",") + "]"
	data := fakeGitHub{
		url:             full,
		url + "&page=2": `[{"tag_name":"v1.0.2","published_at":"2020-01-01T00:00:00Z"}]`,
	}
	hits := 0
	github.Transport = pageTransport(func(req *http.Request) (*http.Response, error) {
		etag := fmt.Sprintf(`"page-%s"`, req.URL.Query().Get("page"))
		if req.Header.Get("If-None-Match") == etag {
			hits++
			return &http.Response{StatusCode: 304, Body: http.NoBody}, nil
		}
		res, err := data.RoundTrip(req)
		if err == nil {
			res.Header = http.Header{"Etag": {etag}}
		}
		return res, err
	})
	for range 2 {
		best, eligible, err := lookup(defaults(), "v1.0.1", nil)
		if err != nil || best.Version != "v1.0.2" || eligible != best {
			t.Fatal(best, eligible, err)
		}
	}
	if hits != 2 {
		t.Fatal("missing conditional page requests", hits)
	}
	for i := 2; i <= maxReleasePages; i++ {
		data[fmt.Sprintf("%s&page=%d", url, i)] = full
	}
	github.Transport = data
	if _, _, err := lookup(defaults(), "v1.0.1", nil); err != nil {
		t.Fatal("lookup exceeded page limit", err)
	}
	for key := range data {
		data[key] = strings.ReplaceAll(full, `"tag_name":`, `"prerelease":true,"tag_name":`)
	}
	data["https://api.github.com/repos/"+repo+"/releases/latest"] = `{"tag_name":"v1.0.3","published_at":"2020-01-01T00:00:00Z"}`
	if best, eligible, err := lookup(defaults(), "v1.0.1", nil); err != nil || best.Version != "v1.0.3" || eligible != best {
		t.Fatal("missed stable release beyond staging pages", best, eligible, err)
	}
}
