/*
Copyright 2025 YANDEX LLC.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package walg

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/go-logr/logr"
	"github.com/samber/lo"
	"github.com/wal-g/cnpg-plugin-wal-g/internal/util/cmd"
)

// BackupMetadata represents single backup metadata returned by wal-g
// on "wal-g backup-list --detail --json"
type BackupMetadata struct {
	BackupName       string         `json:"backup_name"`
	Time             string         `json:"time"`
	WalFileName      string         `json:"wal_file_name"`
	StorageName      string         `json:"storage_name"`
	StartTimeString  string         `json:"start_time"`
	FinishTimeString string         `json:"finish_time"`
	DateFmt          string         `json:"date_fmt"`
	Hostname         string         `json:"hostname"`
	DataDir          string         `json:"data_dir"`
	PGVersion        int            `json:"pg_version"`
	StartLSN         uint64         `json:"start_lsn"`
	FinishLSN        uint64         `json:"finish_lsn"`
	IsPermanent      bool           `json:"is_permanent"`
	SystemIdentifier int            `json:"system_identifier"`
	UncompressedSize int            `json:"uncompressed_size"`
	CompressedSize   int            `json:"compressed_size"`
	UserData         map[string]any `json:"user_data"`
}

func (m *BackupMetadata) StartTime() (time.Time, error) {
	if m == nil {
		return time.Time{}, fmt.Errorf("BackupMetadata is nil")
	}
	return time.Parse(time.RFC3339Nano, m.StartTimeString)
}

func (m *BackupMetadata) FinishTime() (time.Time, error) {
	if m == nil {
		return time.Time{}, fmt.Errorf("BackupMetadata is nil")
	}
	return time.Parse(time.RFC3339Nano, m.FinishTimeString)
}

func (m *BackupMetadata) Timeline() int {
	timelineStr := "0x" + m.WalFileName[0:8]
	tid, _ := strconv.ParseInt(timelineStr, 16, 64)
	return int(tid)
}

func (m *BackupMetadata) TimelineStr() string {
	return m.WalFileName[0:8]
}

func (m *BackupMetadata) HasMatchingTimeline(targetTimeline string) bool {
	if targetTimeline == "" || targetTimeline == "latest" {
		return true // Any timeline will match, if we do not specify targetTimeline
	}

	targetTimelineID, err := strconv.ParseInt(targetTimeline, 16, 64)
	if err != nil {
		return true // Passed incorrect timeline - allowing any timeline
	}

	return m.Timeline() <= int(targetTimelineID)
}

// BackupPush runs `wal-g backup-push` for the given PGDATA directory with optional user data.
func (c *Client) BackupPush(ctx context.Context, pgdata string, userDataJSON string) (*cmd.RunResult, error) {
	logger := logr.FromContextOrDiscard(ctx)

	result, err := c.newCmd(ctx, "backup-push", pgdata, "--add-user-data", userDataJSON).Run()

	if err != nil {
		logger.Error(
			err, "Error on wal-g backup-push",
			"stdout", string(result.Stdout()), "stderr", string(result.Stderr()),
		)
	}
	return result, err
}

// BackupFetch runs `wal-g backup-fetch` to restore a named backup into targetDir.
func (c *Client) BackupFetch(ctx context.Context, targetDir, backupName string) (*cmd.RunResult, error) {
	logger := logr.FromContextOrDiscard(ctx)

	result, err := c.newCmd(ctx, "backup-fetch", "--turbo", targetDir, backupName).Run()

	if err != nil {
		logger.Error(
			err, "Error on wal-g backup-fetch",
			"stdout", string(result.Stdout()), "stderr", string(result.Stderr()),
		)
	}
	return result, err
}

// GetBackupsList fetches the full list of backups from wal-g storage.
func (c *Client) GetBackupsList(ctx context.Context) ([]BackupMetadata, error) {
	logger := logr.FromContextOrDiscard(ctx)
	result, err := c.newCmd(ctx, "backup-list", "--detail", "--json").Run()
	if err != nil {
		logger.Error(
			err, "GetBackupsList: error on wal-g backup-list --detail --json",
			"stdout", string(result.Stdout()),
			"stderr", string(result.Stderr()),
		)
		return nil, fmt.Errorf("failed to do wal-g backup-list: %w", err)
	}
	logger.V(1).Info("Finished wal-g backup-list", "stdout", string(result.Stdout()), "stderr", string(result.Stderr()))

	backupsMetadata := make([]BackupMetadata, 0)
	if err = json.Unmarshal(result.Stdout(), &backupsMetadata); err != nil {
		logger.Error(
			err, "GetBackupsList: cannot unmarshal wal-g backup-list",
			"stdout", string(result.Stdout()),
			"stderr", string(result.Stderr()),
		)
		return nil, fmt.Errorf("cannot unmarshal wal-g backup-list output: %w", err)
	}

	return backupsMetadata, nil
}

// GetBackupByUserData finds the most recent wal-g backup matching the provided user data.
// Returns (nil, nil) if no matching backup is found.
func (c *Client) GetBackupByUserData(
	ctx context.Context,
	backupList []BackupMetadata,
	userData map[string]any,
) (*BackupMetadata, error) {
	backup, _, ok := lo.FindLastIndexOf(backupList, func(b BackupMetadata) bool {
		return maps.Equal(b.UserData, userData)
	})

	if !ok {
		return nil, nil
	}

	return &backup, nil
}

// GetLatestBackup returns the latest backup from the provided list.
func (c *Client) GetLatestBackup(ctx context.Context, backupList []BackupMetadata) (*BackupMetadata, error) {
	if len(backupList) == 0 {
		return nil, fmt.Errorf("no backup found on the remote object storage")
	}

	return &backupList[len(backupList)-1], nil
}

// GetBackupByName finds a backup by name in the provided list.
// Returns nil if no backup with the given name is found.
func (c *Client) GetBackupByName(ctx context.Context, backupList []BackupMetadata, name string) *BackupMetadata {
	backup, ok := lo.Find(backupList, func(b BackupMetadata) bool {
		return b.BackupName == name
	})

	if !ok {
		return nil
	}
	return &backup
}

// MarkBackupPermanent marks a backup as permanent so it cannot be deleted by
// `wal-g delete everything` and is ignored during WAL retention.
// Marking backups as permanent is useful for user-created backups which should be stored indefinitely.
func (c *Client) MarkBackupPermanent(ctx context.Context, backupName string) error {
	logger := logr.FromContextOrDiscard(ctx)

	result, err := c.newCmd(ctx, "backup-mark", backupName).Run()

	if err != nil {
		logger.Error(
			err, fmt.Sprintf("Error while 'wal-g backup-mark %s'", backupName),
			"stdout", result.Stdout(), "stderr", result.Stderr(),
		)
	}
	return err
}

// UnmarkBackupPermanent removes the permanent mark from a backup.
// This is useful when a backup needs to be deleted after being marked permanent.
// Does nothing and returns no error if the backup is already not marked permanent.
func (c *Client) UnmarkBackupPermanent(ctx context.Context, backupName string) error {
	logger := logr.FromContextOrDiscard(ctx)

	result, err := c.unmarkBackupPermanent(ctx, backupName)

	if err != nil {
		logger.Error(
			err, fmt.Sprintf("Error while 'wal-g backup-mark -i %s'", backupName),
			"stdout", result.Stdout(), "stderr", result.Stderr(),
		)
	}
	return err
}

func (c *Client) unmarkBackupPermanent(ctx context.Context, backupName string) (*cmd.RunResult, error) {
	return c.newCmd(ctx, "backup-mark", "-i", backupName).Run()
}

// DeleteBackup deletes a backup using wal-g, then deletes WAL segments and leftover backup files
// older than the oldest backup still in storage (see deleteBeforeOldestBackup).
func (c *Client) DeleteBackup(ctx context.Context, backupName string) (*cmd.RunResult, error) {
	logger := logr.FromContextOrDiscard(ctx)

	// Ignore errors on UnmarkBackupPermanent and try our best to remove backup
	result, err := c.unmarkBackupPermanent(ctx, backupName)
	if err != nil {
		missingMetadataStr := fmt.Sprintf("/%s/metadata.json' not found in storage", backupName)
		if strings.Contains(string(result.Stderr()), missingMetadataStr) {
			logger.Info("Backup metadata is missing, attempting deletion", "backupID", backupName)
		} else {
			logger.Error(
				err, fmt.Sprintf("Error while 'wal-g backup-mark -i %s'", backupName),
				"stdout", result.Stdout(), "stderr", result.Stderr(),
			)
		}
	}

	result, err = c.newCmd(ctx, "delete", "target", backupName, "--confirm").Run()
	// If backup already not exists in storage - do not treat this as an error, return success
	backupDoesNotExistStr := fmt.Sprintf("Backup '%s' does not exist.", backupName)
	if err != nil && strings.Contains(string(result.Stderr()), backupDoesNotExistStr) {
		err = nil
	}

	// Do not abort if error not-nil and try anyway to clean up WAL segments
	c.deleteBeforeOldestBackup(ctx)

	return result, err
}

// deleteBeforeOldestBackup runs `wal-g delete before <oldest backup> --confirm`, where the oldest
// backup is chosen among all backups in storage, permanent ones included. This deletes WAL segments
// and leftover backup files older than that backup, and keeps WAL continuous from it to the latest one.
//
// Unlike `wal-g delete garbage`, which deletes everything older than the oldest non-permanent backup
// except the WAL range of each permanent backup itself, this keeps the WAL between a permanent backup
// and the next non-permanent one, so point-in-time recovery from the permanent backup stays possible.
//
// Errors do not block backup deletion, so they are only logged. If the oldest backup cannot be
// determined, nothing is deleted.
func (c *Client) deleteBeforeOldestBackup(ctx context.Context) {
	logger := logr.FromContextOrDiscard(ctx)

	backupsList, err := c.GetBackupsList(ctx)
	if err != nil {
		logger.Error(err, "Skipping WAL cleanup: cannot fetch backups list")
		return
	}

	oldestBackup, err := findOldestBackup(backupsList)
	if err != nil {
		logger.Error(err, "Skipping WAL cleanup: cannot determine the oldest backup")
		return
	}
	if oldestBackup == nil {
		logger.Info("Skipping WAL cleanup: no backups left in storage")
		return
	}

	result, err := c.newCmd(ctx, "delete", "before", oldestBackup.BackupName, "--confirm").Run()
	if err != nil {
		logger.Error(
			err, fmt.Sprintf("Error while 'wal-g delete before %s'", oldestBackup.BackupName),
			"stdout", result.Stdout(), "stderr", result.Stderr(),
		)
	}
}

// findOldestBackup returns the backup with the lowest start WAL segment, permanent or not.
// This is the same order wal-g uses to compare backups and WAL segments in `wal-g delete before`.
// Returns (nil, nil) if the list is empty.
func findOldestBackup(backupList []BackupMetadata) (*BackupMetadata, error) {
	var oldest *BackupMetadata
	for i := range backupList {
		walFileName := backupList[i].WalFileName
		if !walFileNameRegexp.MatchString(walFileName) {
			return nil, fmt.Errorf("backup %q has unexpected start WAL segment name %q",
				backupList[i].BackupName, walFileName)
		}
		// Fixed-width uppercase hex: lexicographic order is timeline, then segment number order
		if oldest == nil || walFileName < oldest.WalFileName {
			oldest = &backupList[i]
		}
	}
	return oldest, nil
}

var walFileNameRegexp = regexp.MustCompile(`^[0-9A-F]{24}$`)

// DeleteAllBackupsAndWALsInStorage removes all backups and WAL segments from storage.
func (c *Client) DeleteAllBackupsAndWALsInStorage(ctx context.Context) (*cmd.RunResult, error) {
	logger := logr.FromContextOrDiscard(ctx)
	backupsList, err := c.GetBackupsList(ctx)
	if err != nil {
		logger.Error(err, "Error occurred while deleting all backups: cannot fetch backups list")
	} else {
		// Unmarking permanent backups from latest to first to perform full cleanup on storage
		for i := len(backupsList) - 1; i >= 0; i-- {
			if backupsList[i].IsPermanent {
				err := c.UnmarkBackupPermanent(ctx, backupsList[i].BackupName)
				if err != nil {
					logger.Error(err, "Error occurred while deleting all backups: cannot unmark permanent backup")
				}
			}
		}
	}

	return c.newCmd(ctx, "delete", "everything", "FORCE", "--confirm").Run()
}

// GetDependentBackups returns a list of backups that depend on the current backup.
// This is determined by analyzing backup names, where delta backups include their base backup's WAL ID.
// For example:
// - base_000000010000000100000040 (full backup)
// - base_000000010000000100000046_D_000000010000000100000040 (delta backup depending on the full backup)
// - base_000000010000000100000061_D_000000010000000100000046 (delta backup depending on the previous delta)
//
// If includeIndirect is true, it will also include indirect dependencies (dependencies of dependencies).
// For example, if A depends on the current backup, and B depends on A, then B is an indirect dependency
// of the current backup and will be included in the result if includeIndirect is true.
func (m *BackupMetadata) GetDependentBackups(ctx context.Context, backupList []BackupMetadata, includeIndirect bool) []BackupMetadata {
	// Find direct dependencies
	directDependencies := findDirectDependencies(m, backupList)

	// If we don't need indirect dependencies, return just the direct ones
	if !includeIndirect {
		return directDependencies
	}

	// Find also indirect dependencies via queue by processing each of "new" dependency
	depsQueue := make([]*BackupMetadata, 0, len(directDependencies))
	knownDependencies := make(map[string]*BackupMetadata)

	// Add direct dependencies to the result map and to the processing queue
	for i := range directDependencies {
		backup := &directDependencies[i]
		depsQueue = append(depsQueue, backup)
		knownDependencies[backup.BackupName] = backup
	}

	for len(depsQueue) > 0 {
		dependencyBackup := depsQueue[0] // Getting first from queue
		depsQueue = depsQueue[1:]        // Removing first element from queue
		newDependencyBackups := findDirectDependencies(dependencyBackup, backupList)
		for i := range newDependencyBackups {
			newDepBackup := &newDependencyBackups[i]
			_, alreadyKnown := knownDependencies[newDepBackup.BackupName]
			if !alreadyKnown {
				knownDependencies[newDepBackup.BackupName] = newDepBackup
				depsQueue = append(depsQueue, newDepBackup)
			}
		}
	}

	// Convert map to slice
	result := make([]BackupMetadata, 0, len(knownDependencies))
	for i := range knownDependencies {
		result = append(result, *knownDependencies[i])
	}

	return result
}

// findDirectDependencies finds all direct dependencies of the given backup
func findDirectDependencies(parent *BackupMetadata, backupList []BackupMetadata) []BackupMetadata {
	// Extract the WAL ID from the backup name
	parentWalID := strings.TrimPrefix(parent.BackupName, "base_")
	if strings.Contains(parentWalID, "_D_") {
		parentWalID = strings.Split(parentWalID, "_D_")[0]
	}

	// Find direct dependencies of this backup
	result := make([]BackupMetadata, 0)
	for i := range backupList {
		backup := &backupList[i]
		// Skip if this is the current backup
		if backup.BackupName == parent.BackupName {
			continue
		}

		// Skipping non-delta backups, they cannot be dependent
		if !strings.Contains(backup.BackupName, "_D_") {
			continue
		}

		parts := strings.Split(backup.BackupName, "_D_")
		if len(parts) == 2 && parts[1] == parentWalID {
			result = append(result, *backup)
		}
	}

	return result
}
