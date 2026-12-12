//go:build linux

package main

import (
	"log"
	"slices"
	"strings"
	"time"
)

// Ambiguous application exits and unexpected gate responses get two
// retries. Transport and infrastructure errors never count toward the limit.
func (s *state) noteStartupFailure(version, reason string, evidence failureEvidence) bool {
	if evidence == inconclusive {
		return false
	}
	if s.StartupFailures == nil {
		s.StartupFailures = map[string]uint32{}
	}
	s.StartupFailures[version]++
	if evidence == confirmedFailure || s.StartupFailures[version] >= 3 {
		s.quarantine(version, reason)
		s.Failures[version].Attempts += s.StartupFailures[version] - 1
		delete(s.StartupFailures, version)
		s.StagedImage = ""
	}
	return true
}

func (s *state) quarantine(version, reason string) {
	if s.Failures == nil {
		s.Failures = make(map[string]*failure)
	}
	f := s.Failures[version]
	if f == nil {
		f = &failure{Version: version}
		s.Failures[version] = f
	}
	f.Attempts++
	f.Time = stamp()
	f.Reason = reason
	s.Quarantined = version // compatibility for older dashboards
}

func (s *state) clearFailure(version string) {
	delete(s.StartupFailures, version)
	delete(s.Failures, version)
	if s.Quarantined == version {
		s.Quarantined = ""
		for v, f := range s.Failures {
			if s.Quarantined == "" || f.Time > s.Failures[s.Quarantined].Time {
				s.Quarantined = v
			}
		}
	}
}

func (s *state) disposable(name string) bool {
	if !strings.HasPrefix(name, "p2pstream-update-") || isOriginal(name) || name == s.Active.Volume {
		return false
	}
	return !slices.ContainsFunc(s.Backups, func(d deployment) bool { return d.Volume == name })
}

func (s *state) queueCleanup(name string) {
	if s.disposable(name) && !slices.Contains(s.Cleanup, name) {
		s.Cleanup = append(s.Cleanup, name)
	}
}

// Persist the queue before deleting anything. A missing volume also counts
// as complete if the previous process died between removal and journal sync.
func (s *state) drainCleanup() error {
	if err := s.cleanImages(); err != nil {
		return err
	}
	if len(s.Cleanup) == 0 || s.Pending != nil {
		return nil
	}
	names, err := dockerTimeout(10*time.Second, "volume", "ls", "-q")
	if err != nil {
		log.Print(err)
		return nil
	}
	existing := strings.Fields(names)
	var remaining []string
	for _, name := range s.Cleanup {
		if !s.disposable(name) || !slices.Contains(existing, name) {
			continue
		}
		if err := removeClone(name); err != nil {
			log.Print(err)
			remaining = append(remaining, name)
		}
	}
	if len(remaining) == len(s.Cleanup) {
		return nil
	}
	s.Cleanup = remaining
	return s.save()
}
