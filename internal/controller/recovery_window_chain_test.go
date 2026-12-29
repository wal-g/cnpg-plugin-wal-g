package controller

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	cnpgv1 "github.com/cloudnative-pg/cloudnative-pg/api/v1"
	v1beta1 "github.com/wal-g/cnpg-plugin-wal-g/api/v1beta1"
	"github.com/wal-g/cnpg-plugin-wal-g/pkg/walg"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// TestPITRRetentionDeltaBoundary models one daily backup and three deltas per full backup.
// The cutoff is 110 seconds after the last delta in the oldest chain.
func TestPITRRetentionDeltaBoundary(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		ageDays              int
		pending, unsetTarget bool
		wantError            string
		wantOrder            []string
	}{
		{name: "protect the last eligible delta", ageDays: 17},
		{name: "defer while ancestors are terminating", ageDays: 17, pending: true, wantError: "already being deleted"},
		{name: "defer without a primary backup", ageDays: 17, unsetTarget: true, wantError: "no recoverable cutoff backup"},
		{name: "expire the chain after the next full covers the cutoff", ageDays: 18, wantOrder: []string{"day-03", "day-02", "day-01", "day-00"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			first := time.Now().UTC().Truncate(time.Second).AddDate(0, 0, -tc.ageDays).Add(-111 * time.Second)
			segment := func(i int) string { return fmt.Sprintf("0000000100000000%08X", i+1) }
			archive := &retentionArchiveStub{}
			var backups []cnpgv1.Backup
			for i := range 18 {
				start := metav1.NewTime(first.AddDate(0, 0, i))
				finish := metav1.NewTime(start.Add(time.Second))
				b := cnpgv1.Backup{}
				b.Name, b.Namespace = fmt.Sprintf("day-%02d", i), "test"
				b.Labels = map[string]string{v1beta1.BackupPgVersionLabelName: "17"}
				if !tc.unsetTarget {
					b.Spec.Target = cnpgv1.BackupTargetPrimary
				}
				if tc.pending && i < 3 {
					marked := metav1.NewTime(start.AddDate(0, 0, 14).Add(111 * time.Second))
					b.DeletionTimestamp = &marked
				}
				b.Status.Phase = cnpgv1.BackupPhaseCompleted
				b.Status.StartedAt, b.Status.StoppedAt = &start, &finish
				b.Status.BackupName, b.Status.BackupID = b.Name, "base_"+segment(i)
				if i%4 != 0 {
					b.Status.BackupID += "_D_" + segment(i-1)
				}
				backups = append(backups, b)
				lsn := uint64(i+1) << 24
				archive.catalog = append(archive.catalog, walg.BackupMetadata{
					BackupName: b.Status.BackupID, WalFileName: segment(i), PGVersion: 170002, SystemIdentifier: 42,
					StartLSN: lsn, FinishLSN: lsn + 128, StartTimeString: start.Format(time.RFC3339), FinishTimeString: finish.Format(time.RFC3339),
					UserData: map[string]any{"cnpg-backup-name": b.Name, "cnpg-backup-namespace": b.Namespace, "cnpg-backup-human-name": b.Status.BackupName},
				})
			}
			r := NewRetentionController(nil, time.Minute)
			r.newWALClient = func(_ *v1beta1.BackupConfigWithSecrets, _ int) statusWALClient { return archive }
			cfg := &v1beta1.BackupConfig{}
			cfg.Spec.Retention = v1beta1.BackupRetentionConfig{DeleteBackupsAfter: "14d", MinBackupsToKeep: 4, PreserveRecoveryWindow: true}
			for step := 0; step <= len(tc.wantOrder); step++ {
				selected, err := r.getBackupsToDelete(t.Context(), cfg, backups)
				if tc.wantError != "" {
					if err == nil || !strings.Contains(err.Error(), tc.wantError) || len(selected) != 0 {
						t.Fatalf("expected deferral, got %d deletions and error %v", len(selected), err)
					}
					return
				}
				if err != nil {
					t.Fatal(err)
				}
				if step == len(tc.wantOrder) {
					if len(selected) != 0 || len(backups) != 18-step || archive.calls != step+1 {
						t.Fatalf("unexpected final pass: delete=%d retained=%d reads=%d", len(selected), len(backups), archive.calls)
					}
					return
				}
				if len(selected) != 1 || selected[0].Name != tc.wantOrder[step] {
					t.Fatalf("pass %d: want only %s, got %v", step+1, tc.wantOrder[step], selected)
				}
				// Model a completed finalizer before the next controller pass.
				id := selected[0].Status.BackupID
				backups = slices.DeleteFunc(backups, func(b cnpgv1.Backup) bool { return b.Status.BackupID == id })
				archive.catalog = slices.DeleteFunc(archive.catalog, func(b walg.BackupMetadata) bool { return b.BackupName == id })
			}
		})
	}
}
