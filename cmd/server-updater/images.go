//go:build linux

package main

import (
	"encoding/json"
	"errors"
	"log"
	"regexp"
	"slices"
	"strings"
	"time"
)

type managedImage struct {
	ID   string
	Size uint64
}

var releaseDigest = regexp.MustCompile("^" + regexp.QuoteMeta(registry) + "@sha256:[a-f0-9]{64}$")

func localImages() ([]string, error) {
	raw, err := dockerTimeout(15*time.Second, "image", "ls", "--all", "--digests", "--no-trunc", "--format", "{{.Repository}}@{{.Digest}}")
	return strings.Fields(raw), err
}

func inspectImage(ref string) (managedImage, bool, error) {
	raw, err := dockerTimeout(10*time.Second, "image", "inspect", "-f", "{{json .}}", ref)
	if err != nil {
		return managedImage{}, false, err
	}
	var image struct {
		managedImage
		RepoTags, RepoDigests []string
	}
	if json.Unmarshal([]byte(raw), &image) != nil || image.ID == "" {
		return managedImage{}, false, errors.New("invalid image metadata")
	}
	exclusive := len(image.RepoTags) == 0 && len(image.RepoDigests) == 1 && image.RepoDigests[0] == ref
	return image.managedImage, exclusive, nil
}

func (s *state) download(d deployment) error {
	if !releaseDigest.MatchString(d.Image) {
		return errors.New("invalid release digest")
	}
	if d.checkImage() == nil {
		return nil
	}
	// An inspect error alone cannot establish that the image was absent.
	before, err := localImages()
	if err != nil {
		return err
	}
	if slices.Contains(before, d.Image) {
		return d.checkImage()
	}
	if _, err = docker("pull", d.Image); err != nil {
		return err
	}
	image, exclusive, err := inspectImage(d.Image)
	if err != nil {
		return err
	}
	if exclusive {
		if s.ManagedImages == nil {
			s.ManagedImages = map[string]managedImage{}
		}
		s.ManagedImages[d.Image] = image
		if err = s.save(); err != nil {
			return err
		}
	}
	return d.checkImage()
}

func (s *state) keepImage(ref string) bool {
	uses := func(d deployment) bool { return d.Image == ref || d.UpdaterImage == ref }
	return ref == s.StagedImage || uses(s.Active) || uses(s.running) ||
		s.Pending != nil && uses(*s.Pending) || slices.ContainsFunc(s.Backups, uses) ||
		s.Handoff != nil && uses(s.Handoff.Previous) || s.Repair != nil && uses(s.Repair.Previous)
}

// Remove only an untagged digest this updater pulled. Never prune layers,
// remove by ID or force removal. Other owners may have tagged it since.
func (s *state) cleanImages() error {
	if len(s.ManagedImages) == 0 || s.Pending != nil || s.Handoff != nil {
		return nil
	}
	var local []string
	changed := false
	for ref, owned := range s.ManagedImages {
		if s.keepImage(ref) {
			continue
		}
		if local == nil {
			var err error
			local, err = localImages()
			if err != nil {
				log.Print(err)
				return nil
			}
		}
		if releaseDigest.MatchString(ref) && slices.Contains(local, ref) {
			current, exclusive, err := inspectImage(ref)
			if err != nil {
				log.Print(err)
				continue
			}
			if exclusive && current.ID == owned.ID {
				ids, err := dockerTimeout(10*time.Second, "ps", "-aq", "--filter", "ancestor="+ref)
				if err != nil || ids != "" {
					continue
				}
				if _, err = dockerTimeout(30*time.Second, "image", "rm", "--no-prune", ref); err != nil {
					log.Print(err)
					continue
				}
			}
		}
		delete(s.ManagedImages, ref)
		changed = true
	}
	if changed {
		return s.save()
	}
	return nil
}
