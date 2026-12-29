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
	for _, backup := range backups {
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
		byVersion[version] = append(byVersion[version], backup)
	}
	withSecrets, err := config.PrefetchSecretsData(ctx, r.client)
	if err != nil {
		return nil, fmt.Errorf("resolve archive configuration: %w", err)
	}

	selected := make([]cnpgv1.Backup, 0, len(candidates))
	for version, owned := range byVersion {
		var versionCandidates []cnpgv1.Backup
		for _, backup := range candidates {
			if backup.Labels[v1beta1.BackupPgVersionLabelName] == strconv.Itoa(version) {
				versionCandidates = append(versionCandidates, backup)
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
		for _, metadata := range catalog {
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

func planPITRRetention(candidates, backups []cnpgv1.Backup, catalog []walg.BackupMetadata, timelines []walg.WALTimelineInfo, cutoff, observed time.Time, minimum int) ([]cnpgv1.Backup, error) {
	if len(timelines) != 1 || !timelines[0].IsOK() || timelines[0].HasMissingSegments() {
		return nil, fmt.Errorf("WAL coverage requires one healthy timeline with no gaps")
	}
	timeline := timelines[0]
	timelinePrefix := fmt.Sprintf("%08X", timeline.ID)
	if timeline.ID <= 0 || !walSegmentName.MatchString(timeline.StartSegment) ||
		!walSegmentName.MatchString(timeline.EndSegment) ||
		timeline.StartSegment[:8] != timelinePrefix || timeline.EndSegment[:8] != timelinePrefix ||
		timeline.StartSegment > timeline.EndSegment {
		return nil, fmt.Errorf("WAL coverage has invalid segment bounds")
	}

	owned := make(map[string]cnpgv1.Backup, len(backups))
	for _, backup := range backups {
		id := backup.Status.BackupID
		if id == "" || owned[id].Name != "" {
			return nil, fmt.Errorf("ambiguous backup identity for %s", backup.Name)
		}
		owned[id] = backup
	}
	type archiveEntry struct {
		id, walID, parent   string
		finished            time.Time
		startLSN, finishLSN uint64
		permanent           bool
	}
	entries := make(map[string]archiveEntry, len(catalog))
	var anchor archiveEntry
	var anchorTime time.Time
	var systemID int
	verifiedBeyondCutoff := false
	byBackupID := make(map[string]archiveEntry, len(catalog))
	for _, metadata := range catalog {
		parts := archiveBackupName.FindStringSubmatch(metadata.BackupName)
		backup, found := owned[metadata.BackupName]
		finished, err := metadata.FinishTime()
		started, startErr := metadata.StartTime()
		if !found || len(parts) != 3 || parts[1][:8] != timelinePrefix ||
			metadata.WalFileName != parts[1] || metadata.SystemIdentifier == 0 ||
			metadata.UserData["cnpg-backup-name"] != backup.Name ||
			metadata.UserData["cnpg-backup-namespace"] != backup.Namespace ||
			metadata.UserData["cnpg-backup-human-name"] != backup.Status.BackupName || backup.Status.BackupName == "" || err != nil || startErr != nil || finished.Before(started) || finished.After(observed) ||
			metadata.StartLSN == 0 || metadata.FinishLSN < metadata.StartLSN || entries[parts[1]].id != "" {
			return nil, fmt.Errorf("unverified archive metadata for backup %s", metadata.BackupName)
		}
		if systemID != 0 && metadata.SystemIdentifier != systemID {
			return nil, fmt.Errorf("archive contains multiple PostgreSQL system identifiers")
		}
		systemID = metadata.SystemIdentifier
		entry := archiveEntry{
			id: metadata.BackupName, walID: parts[1], parent: parts[2],
			finished: finished, permanent: metadata.IsPermanent,
			startLSN: metadata.StartLSN, finishLSN: metadata.FinishLSN,
		}
		entries[entry.walID] = entry
		byBackupID[entry.id] = entry
		if backup.Status.Phase == cnpgv1.BackupPhaseCompleted && backup.Spec.Target == cnpgv1.BackupTargetPrimary &&
			!entry.permanent && !started.Before(cutoff) &&
			entry.walID >= timeline.StartSegment && entry.walID <= timeline.EndSegment {
			verifiedBeyondCutoff = true
		}
		if backup.Status.Phase == cnpgv1.BackupPhaseCompleted && !entry.permanent && finished.Before(cutoff) &&
			entry.walID >= timeline.StartSegment && entry.walID <= timeline.EndSegment &&
			(anchor.id == "" || finished.After(anchorTime) || (finished.Equal(anchorTime) && entry.walID > anchor.walID)) {
			anchor, anchorTime = entry, finished
		}
	}
	if len(entries) != len(owned) || anchor.id == "" || !verifiedBeyondCutoff {
		return nil, fmt.Errorf("no recoverable cutoff backup in a complete catalog")
	}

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
			owned[ancestor.id].Status.Phase != cnpgv1.BackupPhaseCompleted {
			return nil, fmt.Errorf("anchor chain lacks verified coverage for %s", ancestor.id)
		}
	}

	var full []archiveEntry
	for _, entry := range entries {
		if !entry.permanent && entry.parent == "" && owned[entry.id].Status.Phase == cnpgv1.BackupPhaseCompleted {
			full = append(full, entry)
		}
	}
	sort.Slice(full, func(i, j int) bool {
		if full[i].finished.Equal(full[j].finished) {
			return full[i].walID > full[j].walID
		}
		return full[i].finished.After(full[j].finished)
	})
	for _, entry := range full[:min(len(full), max(0, minimum))] {
		protected[entry.id] = struct{}{}
	}

	var safe []cnpgv1.Backup
	for _, backup := range candidates {
		id := backup.Status.BackupID
		entry, found := byBackupID[id]
		if !found || entry.permanent || entry.walID >= anchor.walID || !entry.finished.Before(anchorTime) {
			continue
		}
		if _, keep := protected[id]; keep {
			continue
		}
		safe = append(safe, backup)
	}
	return safe, nil
}
