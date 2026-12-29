package v1beta1

import (
	"testing"

	api "github.com/wal-g/cnpg-plugin-wal-g/api/v1beta1"
)

func TestPreserveRecoveryWindowValidation(t *testing.T) {
	for _, tc := range []struct {
		name      string
		retention api.BackupRetentionConfig
		wantError bool
	}{
		{name: "disabled"},
		{name: "configured", retention: api.BackupRetentionConfig{PreserveRecoveryWindow: true, DeleteBackupsAfter: "14d"}},
		{name: "missing age", retention: api.BackupRetentionConfig{PreserveRecoveryWindow: true}, wantError: true},
		{name: "external cleanup", retention: api.BackupRetentionConfig{PreserveRecoveryWindow: true, DeleteBackupsAfter: "14d", IgnoreForBackupDeletion: true}, wantError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			config := &api.BackupConfig{}
			config.Spec.Retention = tc.retention
			_, err := (&BackupConfigCustomValidator{}).ValidateCreate(t.Context(), config)
			if (err != nil) != tc.wantError {
				t.Fatalf("validation error = %v, want error %t", err, tc.wantError)
			}
		})
	}
}
