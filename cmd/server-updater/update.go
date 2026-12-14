//go:build linux

package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	pb "p2pstream/gen/proto/p2pstream/v1"
)

const journalSchema = 2

const stateFile = dir + "/state.json"

type failure = pb.ServerUpdateFailure

const releasing = "releasing"
const verifying = "verifying"

type state struct {
	// Neither flag is needed once an activation commits. Omit both
	// from the journal exchanged with the replacement helper.
	FollowComposeChannel                    bool `json:",omitempty"`
	RollbackHeld                            bool `json:",omitempty"`
	StartupFailures                         map[string]uint32
	ManagedImages                           map[string]managedImage
	StagedImage                             string
	Schema                                  int
	RecoveryRequired                        bool `json:",omitempty"`
	OfflineRollback                         bool `json:",omitempty"` // accepted from schema 1
	emergency                               bool
	candidateStarted                        bool
	stoppedAt, previousIdentity             string
	CommitPhase                             string
	Cleanup                                 []string
	Failures                                map[string]*failure
	Repair                                  *handoff
	attempted                               string
	Disk, Health, RetryAt, LastError        string
	progress                                func(string)
	Policy                                  *policy
	Handoff                                 *handoff
	UpdaterWarning                          string
	running                                 deployment // current updater identity, never taken from the server or persisted
	Revision                                uint64
	Active                                  deployment
	Pending                                 *deployment
	Backups                                 []deployment
	History                                 []*event
	Status, Available, Checked, Quarantined string
}

func (s *state) phase(msg string) {
	if s.progress != nil {
		s.progress(msg)
	}
}

func (s *state) failed(msg string) {
	s.LastError = msg
	if s.Policy.Enabled {
		s.RetryAt = time.Now().Add(15 * time.Minute).UTC().Format(time.RFC3339)
	}
}

func (s *state) save() error {
	if s.Schema < 0 || s.Schema > journalSchema {
		return errors.New("unsupported updater journal version")
	}
	s.Schema = journalSchema
	if h := s.Handoff; h != nil && !h.Attempted {
		previous := s.Active
		previous.UpdaterImage = h.Previous.Image
		if err := write(repairConfig, previous.config()); err != nil {
			return err
		}
	}
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return write(stateFile, data)
}

func load() (*state, error) {
	data, err := os.ReadFile(stateFile)
	if err != nil {
		return nil, err
	}
	var s state
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(&s); err != nil {
		return nil, err
	}
	if decoder.Decode(new(any)) != io.EOF || s.Schema < 0 || s.Schema > journalSchema {
		return nil, errors.New("invalid or unsupported updater journal version")
	}
	// Older journals did not record policy ownership. Preserve possible
	// dashboard choices unless the original policy is still pristine.
	if s.Revision == 1 && s.Active.Transaction == "" {
		s.FollowComposeChannel = true
	}
	// Unversioned journals migrate only after every field was understood.
	s.Schema = journalSchema
	if err = validate(s.Policy); err != nil {
		return nil, err
	}
	if s.Quarantined != "" && s.Failures[s.Quarantined] == nil {
		s.quarantine(s.Quarantined, "Previous installation failed")
	}
	if s.CommitPhase == "" && s.Health == "Post-update verification pending" {
		s.CommitPhase = releasing
	}
	return &s, nil
}

func stamp() string { return time.Now().UTC().Format(time.RFC3339Nano) }

func (s *state) snapshot() *pb.ServerUpdatesResponse {
	_, overrideErr := os.Stat(override)
	r := &pb.ServerUpdatesResponse{
		Managed: overrideErr == nil, ActiveImage: s.Active.Image, ActiveVolume: s.Active.Volume, Disk: s.Disk, Health: s.Health, RetryAt: s.RetryAt, LastError: s.LastError,
		Policy: s.Policy, Current: s.Active.Version, Available: s.Available,
		Status: s.Status, Checked: s.Checked, Revision: strconv.FormatUint(s.Revision, 10),
		History: s.History, Quarantined: s.Quarantined, UpdaterWarning: s.UpdaterWarning,
	}
	r.PendingCleanup = s.Cleanup
	for ref, im := range s.ManagedImages {
		r.ManagedImages++
		r.ManagedImageBytes += im.Size
		if !s.keepImage(ref) {
			r.PendingImages++
		}
	}
	r.RepairRequired = s.Repair != nil
	r.RecoveryRequired = s.RecoveryRequired
	for _, f := range s.Failures {
		r.Failures = append(r.Failures, f)
	}
	slices.SortFunc(r.Failures, func(a, b *failure) int {
		if a.Time == b.Time {
			return strings.Compare(a.Version, b.Version)
		}
		return strings.Compare(b.Time, a.Time)
	})
	if s.Handoff != nil {
		r.Busy = true
		r.Status = "Verifying updater replacement"
		if s.Handoff.overdue(s.Policy) {
			r.UpdaterWarning = "Updater replacement is taking longer than expected. Recovery is retrying. Check the helper logs and available storage."
		}
	}
	for _, d := range s.Backups {
		r.Backups = append(r.Backups, &event{Version: d.Version, Time: d.Saved})
	}
	return r
}

func (s *state) record(version, result, detail string, start time.Time) {
	s.Status = result + " · " + detail
	s.History = append([]*event{{Version: version, Time: stamp(), Result: result, Detail: detail, Seconds: uint32(time.Since(start).Seconds())}}, s.History...)
	s.History = s.History[:min(50, len(s.History))]
	s.Revision++
}

func (s *state) releaseGate() error {
	// Once rollback or commit has started, free the reserved blocks for
	// the gate and journal even if startup is replaying a previous crash.
	if s.Pending != nil || s.CommitPhase != "" {
		os.Remove(reserve)
		os.Remove(socketDir + "/reserve")
	}
	verify := s.CommitPhase != "" || s.RollbackHeld
	if tx := s.Active.Transaction; tx != "" {
		// Keep a transaction-specific hold through live verification. Each
		// new process must prove local readiness before admitting writes.
		if verify {
			if raw, err := os.ReadFile(socketDir + "/hold"); err != nil || string(raw) != tx {
				if err := write(socketDir+"/hold", []byte(tx)); err != nil {
					return err
				}
			}
		}
		if raw, err := os.ReadFile(socketDir + "/committed"); err != nil || string(raw) != tx {
			if err := write(socketDir+"/committed", []byte(tx)); err != nil {
				return err
			}
		}
	}
	if verify {
		return syncDir(socketDir)
	}
	return removeHold()
}

func removeHold() error {
	if err := os.Remove(socketDir + "/hold"); err != nil && !os.IsNotExist(err) {
		return err
	}
	return syncDir(socketDir)
}

// A pending transaction always points at a disposable copy. The previous
// volume remains untouched. Repeating recovery after any crash is safe.
func (s *state) recover(reason string, start time.Time) error {
	if s.Pending == nil {
		// During a handoff the helper owns the override and journal. During
		// commit the journal is authoritative even if the gate is stale.
		if s.CommitPhase != "" {
			return nil // finishCommit owns gate publication and verification.
		}
		if s.Handoff == nil {
			if err := s.checkDeployment(); err != nil {
				s.Policy.Enabled = false
				s.RetryAt = ""
				s.Health = "Deployment mismatch · " + stamp()
				s.RecoveryRequired = true
				s.failed(err.Error() + ". Restore the matching Compose files and restart the updater.")
				if len(s.History) == 0 || s.History[0].Detail != s.LastError {
					s.record(s.Active.Version, "Recovery required", s.LastError, start)
				}
				return s.save()
			}
		}
		// A committed process that could not be verified stays fenced.
		// Resume verification on restart, without blocking emergency restore
		// indefinitely if the server still cannot start.
		if s.RecoveryRequired && s.Active.Transaction != "" {
			if _, err := os.Stat(socketDir + "/hold"); err == nil {
				s.CommitPhase = verifying
				return nil
			} else if !os.IsNotExist(err) {
				return err
			}
		}
		if err := s.releaseGate(); err != nil {
			return err
		}
		if s.RecoveryRequired && s.Handoff == nil && s.Active.healthy(15, false) == nil {
			s.RecoveryRequired = false
			s.Health = "Passed · " + stamp()
			s.LastError = ""
			s.record(s.Active.Version, "Recovered", "Server healthy. Automatic updates remain off", start)
			return s.save()
		}
		return nil
	}
	s.phase("Restoring previous server")
	os.Remove(reserve)
	// A failed copy can consume all free Docker storage. Docker refuses
	// removal of a mounted volume, so retry after replacing the candidate.
	discard := s.Pending.Volume
	removed := s.disposable(discard) && discardCandidate(discard) == nil
	// Reinstall the previous transaction's hold before Compose can
	// start it. The pending journal retains this requirement on replay.
	if s.RollbackHeld {
		if err := s.releaseGate(); err != nil {
			return err
		}
	}
	if err := s.Active.restoreService(); err != nil {
		return err
	}
	if err := s.Active.verifyServer(true); err != nil {
		return err
	}
	if s.RollbackHeld {
		s.phase("Rechecking previous server")
		s.verifyLive()
		if s.RecoveryRequired {
			if err := s.releaseGate(); err != nil {
				return err
			}
		}
		s.RollbackHeld = false
	} else {
		if err := s.releaseGate(); err != nil {
			return err
		}
		s.RecoveryRequired = s.Active.healthy(s.Policy.TimeoutSeconds, false) != nil
	}
	if s.RecoveryRequired {
		s.Policy.Enabled = false
		s.RetryAt = ""
		s.Health = "Recovery required · " + stamp()
		reason += ". Previous server restored but unhealthy. Repair it and restart the updater or use emergency restore."
	}
	s.OfflineRollback = false
	s.failed(reason)
	s.record(s.Pending.Version, "Rolled back", reason, start)
	s.Pending = nil
	if !removed {
		s.queueCleanup(discard)
	}
	if err := s.save(); err != nil {
		return err
	}
	cleanupTransaction()
	return nil
}

func (s *state) checkDeployment() error {
	if s.Active.Transaction == "" {
		if _, err := os.Stat(socketDir + "/committed"); !os.IsNotExist(err) {
			return errors.New("cannot establish an unmanaged control volume")
		}
		return nil
	}
	if _, err := os.Lstat(override); os.IsNotExist(err) {
		// Reconstruct only a missing generated file. Do not start a service
		// or replace edited settings during an ordinary updater restart.
		d := s.Active
		marker, err := os.ReadFile(socketDir + "/committed")
		if err != nil || string(marker) != d.Transaction || d.Transaction != d.Volume || !strings.HasPrefix(d.Volume, "p2pstream-update-") {
			return errors.New("missing Compose override and no matching deployment commit")
		}
		owned, err := docker("volume", "inspect", "-f", `{{index .Labels "p2pstream.server-updater"}}`, d.Volume)
		if err != nil || owned != "true" {
			return errors.New("cannot establish ownership of the committed volume")
		}
		if err := publish(override, d.config(), false); err != nil {
			return err
		}
		log.Print("recreated missing Compose override from the committed deployment")
	}
	return s.Active.verifyServer(true)
}

func (s *state) apply(source, next deployment, automatic bool, start time.Time) error {
	s.phase("Checking deployment and disk space")
	if err := s.Active.verifyServer(s.emergency); err != nil {
		return err
	}
	if err := s.Active.checkImage(); err != nil {
		return err
	}
	if err := next.checkImage(); err != nil {
		return err
	}
	if !s.emergency {
		if err := next.checkSchema(); err != nil {
			return err
		}
	}
	if err := source.preflight(&s.Disk); err != nil {
		return err
	}
	defer func() {
		if s.Pending == nil && s.Handoff == nil && s.CommitPhase == "" {
			cleanupTransaction()
		}
	}()
	if err := s.Active.prepare(s.emergency); err != nil {
		return err
	}
	if s.running.Image != "" {
		if err := verifyServices(s.emergency); err != nil {
			return err
		}
	}
	if source.Volume != s.Active.Volume {
		identity, err := s.verifyBackup(source)
		if err != nil {
			return err
		}
		source.DatabaseIdentity = identity
	} else {
		s.phase("Checking active database and credentials")
		if _, err := s.databaseIdentity(s.Active.Volume); err != nil {
			return s.sourceFailure(err)
		}
	}
	// The control volume can be on a different filesystem from the journal.
	// Reserve space for publishing the commit there before stopping anything.
	if err := write(socketDir+"/reserve", make([]byte, 1<<20)); err != nil {
		return fmt.Errorf("reserve space on updater control volume: %w", err)
	}
	// The server refuses new campaigns and rotations after this point.
	// Leave enough of its 90-second lease for a bounded Docker stop.
	reservation := socketDir + "/reservation"
	started := time.Now()
	if err := write(reservation, nil); err != nil {
		return err
	}
	defer os.Remove(reservation)
	result, probeErr := probe(5*time.Second, "")
	if result == "busy" || !s.emergency && (probeErr != nil || result != "ready") {
		return errors.New("server is not ready or an agent update or TLS rotation is in progress")
	}
	next.DatabaseIdentity = ""
	next.Volume = "p2pstream-update-" + uuid.NewString()
	next.Transaction = next.Volume
	next.Saved = ""
	next.Reference = ""
	// Keep Compose on the known working updater until the server commits.
	next.UpdaterImage = s.running.Image
	if s.emergency {
		if s.Active.Transaction != "" {
			// Capture this before activation overwrites the hold. A general
			// recovery warning alone does not mean the server was held.
			_, err := os.Stat(socketDir + "/hold")
			if err != nil && !os.IsNotExist(err) {
				return err
			}
			s.RollbackHeld = err == nil
		}
		s.Policy.Enabled = false
	}
	s.Pending = &next
	if err := s.save(); err != nil {
		return err
	}
	if time.Since(started) > 30*time.Second {
		s.Pending = nil
		s.RollbackHeld = false
		if err := s.save(); err != nil {
			return err
		}
		return errors.New("server maintenance reservation expired before shutdown")
	}
	if automatic && !allowed(s.Policy, time.Now()) {
		s.Pending = nil
		s.Status = "Waiting for maintenance window"
		return s.save()
	}
	if err := s.activate(source, next); err != nil {
		if s.candidateStarted && source.Volume == s.Active.Volume && next.Version != s.Active.Version {
			if s.noteStartupFailure(next.Version, err.Error(), activationFailure(next.Volume, err)) {
				// Keep the failure even if rollback itself is interrupted.
				if saveErr := s.save(); saveErr != nil {
					log.Print("cannot save failure before rollback: ", saveErr)
				}
			}
		}
		return s.recover(err.Error(), start)
	}
	old := s.Active
	s.Active = next
	if s.previousIdentity == "" {
		// A confirmed restore may replace unreadable data. Preserve that volume
		// for manual salvage without evicting any working recovery points.
		s.record(old.Version, "Unverified volume", "Kept outside backup rotation for manual inspection: "+old.Volume, start)
	} else {
		old.Saved = s.stoppedAt
		old.DatabaseIdentity = s.previousIdentity
		s.Backups = append([]deployment{old}, s.Backups...)
		keep := min(len(s.Backups), int(s.Policy.Retain))
		stale := s.Backups[keep:]
		s.Backups = s.Backups[:keep]
		for _, d := range stale {
			s.queueCleanup(d.Volume)
		}
	}
	s.Pending = nil
	s.RollbackHeld = false
	s.FollowComposeChannel = false
	s.RecoveryRequired = false
	s.Available = ""
	s.StagedImage = ""
	if source.Volume != old.Volume {
		s.Policy.Enabled = false
		s.record(next.Version, "Restored", "Automatic updates turned off", start)
	} else {
		s.clearFailure(next.Version)
		s.record(next.Version, "Updated", "Readiness checks passed", start)
	}
	s.phase("Committing verified server")
	s.CommitPhase = releasing
	s.Health = "Post-update verification pending"
	if s.emergency {
		// The new override already pins the working local updater.
		s.Repair = nil
		s.UpdaterWarning = ""
		if s.running.Image != s.Active.Image {
			s.UpdaterWarning = "Emergency restore kept the working updater. Retry replacement when ready."
		}
	} else {
		s.prepareHandoff()
	}
	// Commit before admitting writes. A crash here only leaves the gate closed.
	if err := s.save(); err != nil {
		// A rename may have completed even if directory sync failed.
		// Startup must decide from the durable journal.
		s.Pending = &next
		os.Remove(reserve)
		return err
	}
	// Keep the worker slot until the durable commit has opened the gate.
	// A restart replays the same phase from disk.
	for {
		err := s.finishCommit()
		if err == nil || s.CommitPhase != releasing {
			return err
		}
		s.phase("Retrying server write access")
		log.Print("committed, retrying gate release: ", err)
		time.Sleep(5 * time.Second)
	}
}

// Replayable after a crash. Once committed, no failure here may trigger rollback.
func (s *state) finishCommit() error {
	if s.CommitPhase == "" {
		return nil
	}
	if s.CommitPhase != releasing && s.CommitPhase != verifying {
		return errors.New("unknown commit phase")
	}
	if s.Active.Transaction != "" {
		if err := s.releaseGate(); err != nil {
			return err
		}
	}
	if s.CommitPhase == releasing {
		s.CommitPhase = verifying
		if err := s.save(); err != nil {
			return err
		}
	}
	s.phase("Checking live server")
	s.verifyLive()
	if s.RecoveryRequired {
		// Make the closed gate durable even if completing verification
		// failed between unlink and reinstating the hold.
		if err := s.releaseGate(); err != nil {
			return err
		}
	}
	s.CommitPhase = ""
	if err := s.save(); err != nil {
		s.CommitPhase = verifying
		return err
	}
	return s.drainCleanup()
}

func (s *state) liveHealth() error {
	err := s.Active.healthy(s.Policy.TimeoutSeconds, false)
	if err == nil && s.Policy.HealthHost != "" {
		err = s.Active.healthCheck(s.Policy.TimeoutSeconds, false, s.Policy.HealthHost)
	}
	return err
}

func (s *state) verifyLive() {
	var err error
	if s.Active.Transaction == "" {
		err = s.liveHealth()
	} else {
		err = s.Active.verifyCommittedProcess(s.Policy.TimeoutSeconds, s.Policy.HealthHost)
	}
	s.RecoveryRequired = s.Active.Transaction != "" && err != nil && !errors.Is(err, errPublicRoute)
	if err != nil {
		log.Print("post-commit verification: ", err)
		if s.Handoff != nil {
			s.Handoff = nil
			s.UpdaterWarning = "Kept the working updater after the live check failed. Retry replacement once the server is healthy."
		}
		s.Health = "Live check failed · " + stamp()
		if s.RecoveryRequired {
			s.failed("Could not verify the committed server process. New processes remain blocked. Repair the server and restart the updater or use emergency restore.")
		} else {
			s.failed("Check the running server and public route. Traffic has resumed, so automatic rollback is unsafe.")
		}
		s.Policy.Enabled = false
		s.RetryAt = ""
		s.record(s.Active.Version, "Health warning", s.LastError, time.Now())
	} else {
		s.LastError = ""
		s.Health = "Passed · " + stamp()
	}
}

func (s *state) sourceFailure(err error) error {
	if !invalidSource(err) {
		return err
	}
	s.Policy.Enabled = false
	s.RetryAt = ""
	return fmt.Errorf("%w. Automatic updates are off. Repair the active data or restore a verified recovery point", err)
}

func (s *state) activate(source, next deployment) error {
	s.candidateStarted = false
	s.phase("Stopping server")
	if _, err := composeTimeout(45*time.Second, "stop", "-t", "30", "p2pstream"); err != nil {
		return err
	}
	os.Remove(socketDir + "/reservation")
	s.stoppedAt = stamp()
	if err := write(socketDir+"/hold", []byte(next.Transaction)); err != nil {
		return err
	}
	identity, err := s.databaseIdentity(s.Active.Volume)
	if err != nil {
		if source.Volume == s.Active.Volume {
			return s.sourceFailure(err)
		}
		// A verified backup is the source of a restore. A damaged live
		// volume must not prevent recovery or enter normal retention.
		if !s.emergency && !invalidSource(err) {
			return err
		}
	}
	s.previousIdentity = identity
	s.phase("Copying data volume")
	if err := source.clone(next.Volume); err != nil {
		return err
	}
	s.phase("Starting candidate and checking readiness")
	if err := next.up(); err != nil {
		return err
	}
	s.candidateStarted = true
	deadline := readinessDeadline(s.Policy.TimeoutSeconds)
	process, err := next.runningProcess(deadline)
	if err != nil {
		return err
	}
	if err := next.healthCheckBefore(deadline, true, ""); err != nil {
		return err
	}
	status, instance, err := processReadiness(process.id, deadline)
	if err != nil || status != "held" {
		return readinessFailure
	}
	expected := source.DatabaseIdentity
	if source.Volume == s.Active.Volume {
		expected = s.previousIdentity
	}
	actual, err := s.databaseIdentity(next.Volume)
	if err != nil {
		return err
	}
	if actual != expected {
		return errIdentityChanged
	}
	s.phase("Confirming candidate readiness")
	return next.confirmCandidate(process, instance, readinessDeadline(s.Policy.TimeoutSeconds))
}

func (s *state) run(action, target string) error {
	start := time.Now()
	if action == "retry-updater" {
		if err := s.Active.checkSchema(); err != nil {
			return err
		}
		if err := s.liveHealth(); err != nil {
			return fmt.Errorf("check the running server and public route before retrying updater replacement: %w", err)
		}
		if err := s.Active.checkImage(); err != nil {
			return err
		}
		if err := s.Active.prepare(s.emergency); err != nil {
			cleanupTransaction()
			return err
		}
		if err := verifyServices(s.emergency); err != nil {
			cleanupTransaction()
			return err
		}
		s.Health = "Passed · " + stamp()
		s.LastError = ""
		s.prepareHandoff()
		if s.Handoff == nil {
			cleanupTransaction()
		}
		return nil
	}
	if action == "restore" {
		if s.emergency {
			if err := s.checkEmergencyRestore(); err != nil {
				return err
			}
		}
		for _, d := range s.Backups {
			if d.Saved == target {
				s.attempted = d.Version
				return s.apply(d, d, false, start)
			}
		}
		return errors.New("backup no longer available")
	}
	p := s.Policy
	r, eligible, err := lookup(p, s.Active.Version, s.Failures)
	if err != nil {
		return err
	}
	s.Checked = stamp()
	if action != "check" {
		s.StagedImage = ""
	}
	s.Available = r.Version
	if r.Version == "" {
		s.Status = "No newer matching release"
		return nil
	}
	if action == "check" {
		s.Status = "Release found"
		return nil
	}
	if action == "install" && target != r.Version {
		return errors.New("release changed; check again")
	}
	if action == "auto" && eligible.Version != "" {
		r = eligible
	}
	s.attempted = r.Version
	if action == "auto" && s.Failures[r.Version] != nil {
		s.Status = "Failed release skipped"
		return nil
	}
	due := action == "install" || allowed(p, time.Now())
	if action == "auto" && eligible.Version == "" && !p.DownloadAhead {
		s.Status = fmt.Sprintf("Waiting for release age · %d hours", p.MinimumAgeHours)
		return nil
	}
	if !due && !p.DownloadAhead {
		s.Status = "Waiting for maintenance window"
		return nil
	}
	s.phase("Verifying and downloading " + r.Version)
	image, err := verifiedImage(r, p)
	if err != nil {
		return err
	}
	candidate := deployment{Image: image, Version: r.Version}
	if err = s.download(candidate); err != nil {
		return err
	}

	s.StagedImage = image
	if action == "auto" && time.Now().Before(r.Published.Add(time.Duration(p.MinimumAgeHours)*time.Hour)) {
		s.Status = fmt.Sprintf("Waiting for release age · %d hours", p.MinimumAgeHours)
		return nil
	}
	if !due {
		s.Status = "Downloaded · waiting for maintenance window"
		return nil
	}
	return s.apply(s.Active, candidate, action == "auto", start)
}
