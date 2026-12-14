//go:build linux

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"sync"
	"time"

	"p2pstream/internal/agentupdate"
	"p2pstream/internal/releaseversion"
)

const repo = "Kirari04/p2pstream"
const registry = "ghcr.io/kirari04/p2pstream"

var github = &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(r *http.Request, via []*http.Request) error {
	if len(via) > 4 || r.URL.Scheme != "https" || !slices.Contains([]string{"github.com", "api.github.com", "release-assets.githubusercontent.com", "objects.githubusercontent.com"}, r.URL.Host) {
		return errors.New("untrusted redirect")
	}
	return nil
}}

func fetch(url string, limit int64) ([]byte, error) {
	resp, err := github.Get(url)
	if err != nil {
		return nil, errors.New("GitHub download failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("GitHub returned %s", resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || int64(len(data)) > limit {
		return nil, errors.New("invalid GitHub response")
	}
	return data, nil
}

type release struct {
	Version    string    `json:"tag_name"`
	Published  time.Time `json:"published_at"`
	Draft      bool
	Prerelease bool
}

const maxReleasePages = 5

type releasePage struct {
	etag  string
	items []release
}

// Keep only parsed release metadata, never manifests or image indexes.
// Revalidate every page separately as new publications shift page boundaries.
var releasePages [maxReleasePages]releasePage
var pageMu sync.Mutex

func readReleasePage(base string, index int) ([]release, error) {
	url := base + "?per_page=100"
	if index > 0 {
		url += fmt.Sprintf("&page=%d", index+1)
	}
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	pageMu.Lock()
	cached := releasePages[index]
	pageMu.Unlock()
	if cached.etag != "" {
		req.Header.Set("If-None-Match", cached.etag)
	}
	resp, err := github.Do(req)
	if err != nil {
		return nil, errors.New("GitHub release lookup failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotModified && cached.etag != "" {
		return cached.items, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub returned %s", resp.Status)
	}
	const limit = 8 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	var items []release
	if err != nil || len(data) > limit || json.Unmarshal(data, &items) != nil || items == nil || len(items) > 100 {
		return nil, errors.New("invalid GitHub releases page")
	}
	pageMu.Lock()
	releasePages[index] = releasePage{resp.Header.Get("ETag"), items}
	pageMu.Unlock()
	return items, nil
}

func lookup(p *policy, current string, skip map[string]*failure) (release, release, error) {
	url := "https://api.github.com/repos/" + repo + "/releases"
	var list []release
	if p.Pin != "" {
		if !matches(p, current, p.Pin) {
			return release{}, release{}, nil
		}
		raw, err := fetch(url+"/tags/"+p.Pin, 256<<10)
		if err != nil {
			return release{}, release{}, err
		}
		list = make([]release, 1)
		if err = json.Unmarshal(raw, &list[0]); err != nil {
			return release{}, release{}, err
		}
	} else {
		for i := range maxReleasePages {
			page, err := readReleasePage(url, i)
			if err != nil {
				return release{}, release{}, err
			}
			list = append(list, page...)
			if len(page) < 100 {
				break
			}
		}
	}
	// Frequent staging releases can push the latest stable build past the cap.
	if p.Channel == "stable" && len(list) == 100*maxReleasePages && !slices.ContainsFunc(list, func(r release) bool { return !r.Draft && !r.Prerelease }) {
		raw, err := fetch(url+"/latest", 256<<10)
		if err != nil {
			return release{}, release{}, err
		}
		var stable release
		if err = json.Unmarshal(raw, &stable); err != nil {
			return release{}, release{}, err
		}
		list = append(list, stable)
	}
	var best, eligible release
	cutoff := time.Now().Add(-time.Duration(p.MinimumAgeHours) * time.Hour)
	for _, r := range list {
		if !r.Draft && r.Prerelease == (p.Channel == "staging") && !r.Published.IsZero() && matches(p, current, r.Version) {
			if releaseversion.Compare(r.Version, best.Version) > 0 {
				best = r
			}
			if skip[r.Version] == nil && !r.Published.After(cutoff) && releaseversion.Compare(r.Version, eligible.Version) > 0 {
				eligible = r
			}
		}
	}
	return best, eligible, nil
}

func verifiedImage(r release, p *policy) (string, error) {
	base := "https://github.com/" + repo + "/releases/download/" + r.Version + "/"
	raw, err := fetch(base+"p2pstream_agent_update_manifest.json", agentupdate.MaxManifestBytes)
	if err != nil {
		return "", err
	}
	m, err := agentupdate.ParseManifest(raw)
	if err != nil {
		return "", err
	}
	published, err := time.Parse(time.RFC3339, m.PublishedAt)
	if err != nil || published.After(time.Now().Add(5*time.Minute)) {
		return "", errors.New("invalid publication date")
	}
	expiry, err := time.Parse(time.RFC3339, m.ExpiresAt)
	if err != nil || !expiry.After(time.Now()) || m.Channel != p.Channel || m.Version != r.Version {
		return "", errors.New("expired or mismatched release manifest")
	}
	image, err := m.OCIImageFor(registry)
	if err != nil {
		return "", err
	}
	raw, err = fetch(base+"p2pstream_"+r.Version+"_image_index.json", agentupdate.MaxManifestBytes)
	if err != nil {
		return "", err
	}
	if err := agentupdate.VerifyOCIImageIndex(raw, image); err != nil {
		return "", errors.New("release image index mismatch")
	}
	return registry + "@" + image.Digest, nil
}
