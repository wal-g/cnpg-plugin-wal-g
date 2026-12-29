package controller

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"time"

	cnpgv1 "github.com/cloudnative-pg/cloudnative-pg/api/v1"
	v1beta1 "github.com/wal-g/cnpg-plugin-wal-g/api/v1beta1"
	"github.com/wal-g/cnpg-plugin-wal-g/pkg/walg"
)

var (
	walSegmentName    = regexp.MustCompile(`^[0-9A-F]{24}$`)
	archiveBackupName = regexp.MustCompile(`^base_([0-9A-F]{24})(?:_D_([0-9A-F]{24}))?$`)
)

func (r *RetentionController) protectRecoveryWindow(ctx context.Context, config *v1beta1.BackupConfig, candidates, backups []cnpgv1.Backup, cutoff time.Time) ([]cnpgv1.Backup, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	byVersion := make(map[int][]cnpgv1.Backup)
	for i := range backups {
		backup := &backups[i]
		if backup.DeletionTimestamp != nil {
			return nil, fmt.Errorf("backup %s is already being deleted", backup.Name)
		}
		switch backup.Status.Phase {
		case cnpgv1.BackupPhasePending, cnpgv1.BackupPhaseStarted, cnpgv1.BackupPhaseRunning, cnpgv1.BackupPhaseFinalizing:
			return nil, fmt.Errorf("backup %s is still running", backup.Name)
		}
		if backup.Status.BackupID == "" && backup.Status.Phase != cnpgv1.BackupPhaseCompleted {
			continue
		}
		version, err := strconv.Atoi(backup.Labels[v1beta1.BackupPgVersionLabelName])
		if err != nil || version < minKnownPGMajorVersion || version > maxKnownPGMajorVersion {
			return nil, fmt.Errorf("backup %s has no supported PostgreSQL version", backup.Name)
		}
		byVersion[version] = append(byVersion[version], *backup)
	}
	withSecrets, err := config.PrefetchSecretsData(ctx, r.client)
	if err != nil {
		return nil, fmt.Errorf("resolve archive configuration: %w", err)
	}

	selected := make([]cnpgv1.Backup, 0, len(candidates))
	for version, owned := range byVersion {
		var versionCandidates []cnpgv1.Backup
		for i := range candidates {
			backup := &candidates[i]
			if backup.Labels[v1beta1.BackupPgVersionLabelName] == strconv.Itoa(version) {
				versionCandidates = append(versionCandidates, *backup)
			}
		}
		if len(versionCandidates) == 0 {
			continue
		}

		wal := r.newWALClient(withSecrets, version)
		catalog, err := wal.GetBackupsList(ctx)
		if err != nil {
			return nil, fmt.Errorf("read backup catalog for PostgreSQL %d: %w", version, err)
		}
		for i := range catalog {
			metadata := &catalog[i]
			if metadata.PGVersion/10000 != version {
				return nil, fmt.Errorf("backup %s does not match PostgreSQL %d", metadata.BackupName, version)
			}
		}
		timelines, err := wal.WALShow(ctx)
		if err != nil {
			return nil, fmt.Errorf("inspect WAL for PostgreSQL %d: %w", version, err)
		}
		safe, err := planPITRRetention(versionCandidates, owned, catalog, timelines, cutoff, time.Now(), config.Spec.Retention.MinBackupsToKeep)
		if err != nil {
			return nil, fmt.Errorf("protect recovery window for PostgreSQL %d: %w", version, err)
		}
		selected = append(selected, safe...)
	}
	return selected, nil
}

type pitrEntry struct {
	id, walID, parent             string
	started, finished             time.Time
	startLSN, finishLSN           uint64
	permanent, completed, primary bool
}

func (e pitrEntry) newerThan(other pitrEntry) bool {
	if e.finished.Equal(other.finished) {
		return e.walID > other.walID
	}
	return e.finished.After(other.finished)
}

func planPITRRetention(candidates, backups []cnpgv1.Backup, catalog []walg.BackupMetadata, timelines []walg.WALTimelineInfo, cutoff, observed time.Time, minimum int) ([]cnpgv1.Backup, error) {
	if err := checkPITRTimeline(timelines); err != nil {
		return nil, err
	}
	timeline := &timelines[0]
	owned := make(map[string]*cnpgv1.Backup, len(backups))
	for i := range backups {
		backup := &backups[i]
		id := backup.Status.BackupID
		if id == "" || owned[id] != nil {
			return nil, fmt.Errorf("ambiguous backup identity for %s", backup.Name)
		}
		owned[id] = backup
	}

	entries := make(map[string]pitrEntry, len(catalog))
	byBackupID := make(map[string]pitrEntry, len(catalog))
	var systemID int
	for i := range catalog {
		metadata := &catalog[i]
		entry, err := parsePITREntry(metadata, owned[metadata.BackupName], timeline.StartSegment[:8], observed)
		if err != nil {
			return nil, err
		}
		if entries[entry.walID].id != "" {
			return nil, fmt.Errorf("unverified archive metadata for backup %s", metadata.BackupName)
		}
		if systemID != 0 && metadata.SystemIdentifier != systemID {
			return nil, fmt.Errorf("archive contains multiple PostgreSQL system identifiers")
		}
		systemID = metadata.SystemIdentifier
		entries[entry.walID] = entry
		byBackupID[entry.id] = entry
	}
	anchor := findPITRAnchor(entries, timeline, cutoff)
	if len(entries) != len(owned) || anchor.id == "" {
		return nil, fmt.Errorf("no recoverable cutoff backup in a complete catalog")
	}
	protected, err := protectedPITRBackups(entries, anchor, timeline, minimum)
	if err != nil {
		return nil, err
	}

	var safe []cnpgv1.Backup
	for i := range candidates {
		id := candidates[i].Status.BackupID
		entry, found := byBackupID[id]
		if !found || entry.permanent || entry.walID >= anchor.walID || !entry.finished.Before(anchor.finished) {
			continue
		}
		if _, keep := protected[id]; keep {
			continue
		}
		safe = append(safe, candidates[i])
	}
	return safe, nil
}

func checkPITRTimeline(timelines []walg.WALTimelineInfo) error {
	if len(timelines) != 1 || !timelines[0].IsOK() || timelines[0].HasMissingSegments() {
		return fmt.Errorf("WAL coverage requires one healthy timeline with no gaps")
	}
	timeline := timelines[0]
	timelinePrefix := fmt.Sprintf("%08X", timeline.ID)
	if timeline.ID <= 0 || !walSegmentName.MatchString(timeline.StartSegment) ||
		!walSegmentName.MatchString(timeline.EndSegment) ||
		timeline.StartSegment[:8] != timelinePrefix || timeline.EndSegment[:8] != timelinePrefix ||
		timeline.StartSegment > timeline.EndSegment {
		return fmt.Errorf("WAL coverage has invalid segment bounds")
	}
	return nil
}

func parsePITREntry(metadata *walg.BackupMetadata, backup *cnpgv1.Backup, timelinePrefix string, observed time.Time) (pitrEntry, error) {
	parts := archiveBackupName.FindStringSubmatch(metadata.BackupName)
	finished, err := metadata.FinishTime()
	started, startErr := metadata.StartTime()
	if backup == nil || len(parts) != 3 || parts[1][:8] != timelinePrefix ||
		metadata.WalFileName != parts[1] || metadata.SystemIdentifier == 0 ||
		metadata.UserData["cnpg-backup-name"] != backup.Name ||
		metadata.UserData["cnpg-backup-namespace"] != backup.Namespace ||
		metadata.UserData["cnpg-backup-human-name"] != backup.Status.BackupName || backup.Status.BackupName == "" ||
		err != nil || startErr != nil || finished.Before(started) || finished.After(observed) ||
		metadata.StartLSN == 0 || metadata.FinishLSN < metadata.StartLSN {
		return pitrEntry{}, fmt.Errorf("unverified archive metadata for backup %s", metadata.BackupName)
	}
	return pitrEntry{
		id: metadata.BackupName, walID: parts[1], parent: parts[2],
		started: started, finished: finished, permanent: metadata.IsPermanent,
		startLSN: metadata.StartLSN, finishLSN: metadata.FinishLSN,
		completed: backup.Status.Phase == cnpgv1.BackupPhaseCompleted,
		primary:   backup.Spec.Target == cnpgv1.BackupTargetPrimary,
	}, nil
}

func findPITRAnchor(entries map[string]pitrEntry, timeline *walg.WALTimelineInfo, cutoff time.Time) pitrEntry {
	var anchor pitrEntry
	verifiedBeyondCutoff := false
	for _, entry := range entries {
		if !entry.completed || entry.permanent || entry.walID < timeline.StartSegment || entry.walID > timeline.EndSegment {
			continue
		}
		if entry.primary && !entry.started.Before(cutoff) {
			verifiedBeyondCutoff = true
		}
		if entry.finished.Before(cutoff) && (anchor.id == "" || entry.newerThan(anchor)) {
			anchor = entry
		}
	}
	if !verifiedBeyondCutoff {
		return pitrEntry{}
	}
	return anchor
}

func protectedPITRBackups(entries map[string]pitrEntry, anchor pitrEntry, timeline *walg.WALTimelineInfo, minimum int) (map[string]struct{}, error) {
	// Keep each direct parent for this pass. The delete controller handles
	// Backup finalizers asynchronously. A later pass can remove a former
	// parent only after the catalog no longer lists its last child.
	protected := make(map[string]struct{})
	for _, entry := range entries {
		if entry.parent == "" {
			continue
		}
		parent, found := entries[entry.parent]
		if !found || parent.walID >= entry.walID || parent.finishLSN > entry.startLSN {
			return nil, fmt.Errorf("missing or invalid delta parent for %s", entry.id)
		}
		protected[parent.id] = struct{}{}
	}
	for ancestor := anchor; ancestor.id != ""; ancestor = entries[ancestor.parent] {
		if ancestor.permanent || ancestor.walID < timeline.StartSegment || ancestor.walID > timeline.EndSegment ||
			!ancestor.completed {
			return nil, fmt.Errorf("anchor chain lacks verified coverage for %s", ancestor.id)
		}
	}

	var full []pitrEntry
	for _, entry := range entries {
		if !entry.permanent && entry.parent == "" && entry.completed {
			full = append(full, entry)
		}
	}
	sort.Slice(full, func(i, j int) bool {
		return full[i].newerThan(full[j])
	})
	for _, entry := range full[:min(len(full), max(0, minimum))] {
		protected[entry.id] = struct{}{}
	}
	return protected, nil
}
