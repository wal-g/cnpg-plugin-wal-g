package controller

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	cnpgv1 "github.com/cloudnative-pg/cloudnative-pg/api/v1"
	v1beta1 "github.com/wal-g/cnpg-plugin-wal-g/api/v1beta1"
	"github.com/wal-g/cnpg-plugin-wal-g/pkg/walg"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestPITRRetentionArchivePlan(t *testing.T) {
	cutoff := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	segment := func(n int) string { return fmt.Sprintf("0000000100000000%08X", n) }
	for _, tc := range []struct {
		name      string
		modify    func(*[]walg.BackupMetadata, *[]walg.WALTimelineInfo)
		minimum   int
		want      int
		wantError bool
		standby   bool
	}{
		{name: "keeps delta anchor and full parent", want: 1},
		{name: "permanent leaf is never a deletion target", modify: func(m *[]walg.BackupMetadata, _ *[]walg.WALTimelineInfo) {
			(*m)[0].IsPermanent = true
		}},
		{name: "permanent backup cannot prove forward WAL coverage", wantError: true, modify: func(m *[]walg.BackupMetadata, _ *[]walg.WALTimelineInfo) {
			(*m)[3].IsPermanent = true
		}},
		{name: "finish exactly on cutoff also keeps the preceding backup", modify: func(m *[]walg.BackupMetadata, _ *[]walg.WALTimelineInfo) {
			(*m)[1].FinishTimeString = cutoff.Format(time.RFC3339)
			(*m)[2].StartTimeString = cutoff.Add(time.Second).Format(time.RFC3339)
			(*m)[2].FinishTimeString = cutoff.Add(time.Minute).Format(time.RFC3339)
		}},
		{name: "mismatched PostgreSQL systems defer deletion", wantError: true, modify: func(m *[]walg.BackupMetadata, _ *[]walg.WALTimelineInfo) {
			(*m)[2].SystemIdentifier++
		}},
		{name: "incomplete catalog defers deletion", wantError: true, modify: func(m *[]walg.BackupMetadata, _ *[]walg.WALTimelineInfo) {
			*m = (*m)[1:]
		}},
		{name: "last segment precedes the WAL witness", wantError: true, modify: func(_ *[]walg.BackupMetadata, w *[]walg.WALTimelineInfo) {
			(*w)[0].EndSegment = segment(3)
		}},
		{name: "unknown WAL status defers deletion", wantError: true, modify: func(_ *[]walg.BackupMetadata, w *[]walg.WALTimelineInfo) {
			(*w)[0].Status = ""
		}},
		{name: "inconsistent LSN bounds defer deletion", wantError: true, modify: func(m *[]walg.BackupMetadata, _ *[]walg.WALTimelineInfo) {
			(*m)[1].FinishLSN = (*m)[1].StartLSN - 1
		}},
		{name: "overlapping parent LSN defers deletion", wantError: true, modify: func(m *[]walg.BackupMetadata, _ *[]walg.WALTimelineInfo) {
			(*m)[1].FinishLSN = (*m)[2].StartLSN + 1
		}},
		{name: "keeps minimum of two full backups", minimum: 2},
		{name: "standby backup cannot prove WAL coverage", standby: true, wantError: true},
		{name: "foreign archive metadata defers deletion", wantError: true, modify: func(m *[]walg.BackupMetadata, _ *[]walg.WALTimelineInfo) {
			(*m)[0].UserData["cnpg-backup-human-name"] = "foreign"
		}},
		{name: "permanent anchor parent defers deletion", wantError: true, modify: func(m *[]walg.BackupMetadata, _ *[]walg.WALTimelineInfo) {
			(*m)[1].IsPermanent = true
		}},
		{name: "keeps base when delta finishes after cutoff", want: 1, modify: func(m *[]walg.BackupMetadata, _ *[]walg.WALTimelineInfo) {
			(*m)[2].FinishTimeString = cutoff.Add(time.Minute).Format(time.RFC3339)
		}},
		{name: "missing delta parent defers deletion", wantError: true, modify: func(m *[]walg.BackupMetadata, _ *[]walg.WALTimelineInfo) {
			*m = append((*m)[:1], (*m)[2:]...)
		}},
		{name: "WAL gap defers deletion", wantError: true, modify: func(_ *[]walg.BackupMetadata, w *[]walg.WALTimelineInfo) {
			(*w)[0].MissingSegments = []string{segment(5)}
		}},
		{name: "fork defers deletion", wantError: true, modify: func(_ *[]walg.BackupMetadata, w *[]walg.WALTimelineInfo) {
			*w = append(*w, walg.WALTimelineInfo{ID: 2, Status: "OK"})
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			meta := []walg.BackupMetadata{
				{BackupName: "base_" + segment(1), WalFileName: segment(1), FinishTimeString: cutoff.Add(-48 * time.Hour).Format(time.RFC3339)},
				{BackupName: "base_" + segment(2), WalFileName: segment(2), FinishTimeString: cutoff.Add(-24 * time.Hour).Format(time.RFC3339)},
				{BackupName: "base_" + segment(3) + "_D_" + segment(2), WalFileName: segment(3), FinishTimeString: cutoff.Add(-time.Hour).Format(time.RFC3339)},
				{BackupName: "base_" + segment(4) + "_D_" + segment(3), WalFileName: segment(4), FinishTimeString: cutoff.Add(time.Hour).Format(time.RFC3339)},
			}
			var backups []cnpgv1.Backup
			for i := range meta {
				meta[i].SystemIdentifier = 42
				meta[i].StartLSN = uint64(i+1) << 24
				meta[i].FinishLSN = meta[i].StartLSN + 1024
				finished, err := meta[i].FinishTime()
				if err != nil {
					t.Fatal(err)
				}
				meta[i].StartTimeString = finished.Add(-time.Minute).Format(time.RFC3339)
				b := cnpgv1.Backup{}
				b.Name = fmt.Sprint(i)
				b.Namespace = "fixture"
				b.Spec.Target = cnpgv1.BackupTargetPrimary
				b.Status.BackupName = "backup-" + b.Name
				meta[i].UserData = map[string]any{"cnpg-backup-name": b.Name, "cnpg-backup-namespace": b.Namespace, "cnpg-backup-human-name": b.Status.BackupName}
				b.Status.BackupID = meta[i].BackupName
				b.Status.Phase = cnpgv1.BackupPhaseCompleted
				backups = append(backups, b)
			}
			if tc.standby {
				backups[3].Spec.Target = cnpgv1.BackupTargetStandby
			}
			timelines := []walg.WALTimelineInfo{{ID: 1, Status: "OK", StartSegment: segment(1), EndSegment: segment(9)}}
			if tc.modify != nil {
				tc.modify(&meta, &timelines)
			}
			got, err := planPITRRetention(backups[:3], backups, meta, timelines, cutoff, cutoff.Add(24*time.Hour), tc.minimum)
			if (err != nil) != tc.wantError || len(got) != tc.want {
				t.Fatalf("got %d candidates, err=%v; want %d candidates, error=%t", len(got), err, tc.want, tc.wantError)
			}
			if len(got) == 1 && got[0].Name != "0" {
				t.Fatalf("selected protected backup: %s", got[0].Name)
			}
		})
	}
}

type retentionArchiveStub struct {
	statusWALClient
	catalog         []walg.BackupMetadata
	listErr, walErr error
	calls           int
}

func (a *retentionArchiveStub) GetBackupsList(context.Context) ([]walg.BackupMetadata, error) {
	a.calls++
	return a.catalog, a.listErr
}

func (a *retentionArchiveStub) WALShow(context.Context) ([]walg.WALTimelineInfo, error) {
	return []walg.WALTimelineInfo{{ID: 1, Status: "OK", StartSegment: "000000010000000000000001", EndSegment: "000000010000000000000020"}}, a.walErr
}

func TestPITRRetentionDailyWindow(t *testing.T) {
	// The second daily backup is the only usable anchor after the oldest one expires.
	cutoff := time.Now().UTC().AddDate(0, 0, -14)
	var backups []cnpgv1.Backup
	archive := &retentionArchiveStub{}
	for i := range 16 {
		start := metav1.NewTime(cutoff.Add(time.Duration(i*24-36) * time.Hour))
		finish := metav1.NewTime(start.Add(time.Hour))
		name := fmt.Sprintf("daily-%02d", i)
		segment := fmt.Sprintf("0000000100000000%08X", i+1)
		b := cnpgv1.Backup{}
		b.Name, b.Namespace = name, "test"
		b.Labels = map[string]string{v1beta1.BackupPgVersionLabelName: "17"}
		b.Spec.Target = cnpgv1.BackupTargetPrimary
		b.Status.Phase = cnpgv1.BackupPhaseCompleted
		b.Status.BackupID, b.Status.BackupName = "base_"+segment, name
		b.Status.StartedAt, b.Status.StoppedAt = &start, &finish
		backups = append(backups, b)
		lsn := uint64(i+1) << 24
		archive.catalog = append(archive.catalog, walg.BackupMetadata{
			BackupName: b.Status.BackupID, WalFileName: segment, PGVersion: 170002, SystemIdentifier: 42,
			StartLSN: lsn, FinishLSN: lsn + 1024, StartTimeString: start.Format(time.RFC3339), FinishTimeString: finish.Format(time.RFC3339),
			UserData: map[string]any{"cnpg-backup-name": name, "cnpg-backup-namespace": b.Namespace, "cnpg-backup-human-name": name},
		})
	}

	r := NewRetentionController(nil, time.Minute)
	r.newWALClient = func(_ *v1beta1.BackupConfigWithSecrets, pg int) statusWALClient {
		if pg != 17 {
			t.Fatalf("unexpected PG version %d", pg)
		}
		return archive
	}
	config := &v1beta1.BackupConfig{}
	config.Spec.Retention = v1beta1.BackupRetentionConfig{DeleteBackupsAfter: "14d", MinBackupsToKeep: 4}
	get := func() ([]cnpgv1.Backup, error) { return r.getBackupsToDelete(t.Context(), config, backups) }
	if got, err := get(); err != nil || len(got) != 2 || archive.calls != 0 {
		t.Fatalf("default policy: got %d backups, %d catalog reads, err=%v", len(got), archive.calls, err)
	}
	config.Spec.Retention.PreserveRecoveryWindow = true
	if got, err := get(); err != nil || len(got) != 1 || got[0].Name != "daily-00" || archive.calls != 1 {
		t.Fatalf("protected policy: got %d backups, %d catalog reads, err=%v", len(got), archive.calls, err)
	}
	last := &archive.catalog[len(archive.catalog)-1]
	finish := last.FinishTimeString
	last.FinishTimeString = time.Now().Add(2 * time.Hour).UTC().Format(time.RFC3339)
	if got, err := get(); err == nil || len(got) != 0 {
		t.Fatalf("future timestamp: got %d backups, err=%v", len(got), err)
	}
	last.FinishTimeString = finish
	archive.listErr = errors.New("archive unavailable")
	if got, err := get(); !errors.Is(err, archive.listErr) || len(got) != 0 {
		t.Fatalf("catalog error: got %d backups, err=%v", len(got), err)
	}
	archive.listErr = nil
	archive.walErr = errors.New("wal-show failed")
	if got, err := get(); !errors.Is(err, archive.walErr) || len(got) != 0 {
		t.Fatalf("WAL error: got %d backups, err=%v", len(got), err)
	}
}
