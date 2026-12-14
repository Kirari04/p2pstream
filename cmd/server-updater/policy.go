//go:build linux

package main

import (
	"errors"
	"regexp"
	"slices"
	"time"
	_ "time/tzdata"

	"golang.org/x/mod/semver"
	pb "p2pstream/gen/proto/p2pstream/v1"
	"p2pstream/internal/releaseversion"
)

type policy = pb.ServerUpdatePolicy
type window = pb.ServerUpdateWindow
type event = pb.ServerUpdateEvent

func defaults() *policy {
	return &policy{
		Channel: "stable", Scope: "patch", MinimumAgeHours: 24, Timezone: "UTC",
		Windows:       []*window{{Days: []uint32{1, 2, 3, 4, 5, 6, 0}, Start: "02:00", End: "05:00"}},
		DownloadAhead: true, Retain: 3, TimeoutSeconds: 120,
	}
}

var dnsName = regexp.MustCompile(`^([a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?\.)+[A-Za-z]{2,63}$`)
var clockPattern = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)
var stagingPattern = regexp.MustCompile(`-staging\.[1-9][0-9]*$`)

func validTag(tag, channel string) bool {
	return releaseversion.ValidForChannel(tag, channel) && (channel == "stable" || stagingPattern.MatchString(tag))
}

func validate(p *policy) error {
	if p == nil || !slices.Contains([]string{"stable", "staging"}, p.Channel) || !slices.Contains([]string{"patch", "minor", "all"}, p.Scope) {
		return errors.New("choose a release channel and update scope")
	}
	if p.MinimumAgeHours > 8760 || p.Retain < 1 || p.Retain > 20 || p.TimeoutSeconds < 15 || p.TimeoutSeconds > 900 {
		return errors.New("use 0–8760 hours, 1–20 backups and a 15–900 second timeout")
	}
	if p.HealthHost != "" && (len(p.HealthHost) > 253 || !dnsName.MatchString(p.HealthHost)) {
		return errors.New("enter a public hostname without a scheme, port or path")
	}
	if p.Pin != "" && !validTag(p.Pin, p.Channel) {
		return errors.New("pin an exact release tag matching the channel")
	}
	if _, err := time.LoadLocation(p.Timezone); err != nil || p.Timezone == "" || p.Timezone == "Local" {
		return errors.New("choose a valid IANA time zone")
	}
	if p.PausedUntil != "" {
		if _, err := time.Parse(time.RFC3339, p.PausedUntil); err != nil {
			return errors.New("invalid pause date")
		}
	}
	if len(p.Windows) > 14 {
		return errors.New("use at most 14 windows")
	}
	for _, w := range p.Windows {
		if w == nil || len(w.Days) == 0 || len(w.Days) > 7 || slices.Max(w.Days) > 6 || !clockPattern.MatchString(w.Start) || !clockPattern.MatchString(w.End) || w.Start == w.End {
			return errors.New("each window needs weekdays and distinct 24-hour start and end times")
		}
	}
	return nil
}

// Test local wall time, so both occurrences of a repeated hour follow the same rules.
func inside(p *policy, local time.Time) bool {
	if len(p.Windows) == 0 {
		return true
	}
	day, clock := uint32(local.Weekday()), local.Format("15:04")
	for _, w := range p.Windows {
		if w.Start < w.End {
			if slices.Contains(w.Days, day) && clock >= w.Start && clock < w.End {
				return true
			}
		} else if (clock >= w.Start && slices.Contains(w.Days, day)) || (clock < w.End && slices.Contains(w.Days, (day+6)%7)) {
			return true
		}
	}
	return false
}

func nextWindow(p *policy, now time.Time) string {
	loc, _ := time.LoadLocation(p.Timezone)
	pause, _ := time.Parse(time.RFC3339, p.PausedUntil)
	if pause.After(now) {
		now = pause
	}
	t := now.In(loc)
	if inside(p, t) {
		return t.Format(time.RFC3339)
	}
	for t, end := t.Truncate(time.Minute).Add(time.Minute), t.Add(15*24*time.Hour); t.Before(end); t = t.Add(time.Minute) {
		if inside(p, t) {
			return t.Format(time.RFC3339)
		}
	}
	return ""
}

func allowed(p *policy, now time.Time) bool {
	loc, _ := time.LoadLocation(p.Timezone)
	pause, _ := time.Parse(time.RFC3339, p.PausedUntil)
	return p.Enabled && !now.Before(pause) && inside(p, now.In(loc))
}

func matches(p *policy, current, target string) bool {
	if !validTag(target, p.Channel) || semver.Compare(target, current) <= 0 {
		return false
	}
	if p.Pin != "" {
		return p.Pin == target
	}
	switch p.Scope {
	case "patch":
		return semver.MajorMinor(current) == semver.MajorMinor(target)
	case "minor":
		return semver.Major(current) == semver.Major(target)
	default:
		return true
	}
}
