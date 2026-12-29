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

package v1beta1

import (
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// Finalizer added to CNPG BackupConfig resources managed by plugin
// It is used to ensure that backup removed from storage before Backup resource deleted
const BackupConfigFinalizerName = "cnpg-plugin-wal-g.yandex.cloud/backup-config-cleanup"

// Finalizer added to Secret resources referenced by BackupConfig to protect from accidental deletion
// It is used to ensure that Secrets are not deleted while they are still referenced by a BackupConfig
const BackupConfigSecretFinalizerName = "cnpg-plugin-wal-g.yandex.cloud/backup-config-secret-protection"

// Finalizer added to ConfigMap resources referenced by BackupConfig to protect from accidental deletion
// It is used to ensure that ConfigMap are not deleted while they are still referenced by a BackupConfig
const BackupConfigCMFinalizerName = "cnpg-plugin-wal-g.yandex.cloud/backup-config-configmap-protection"

// ValueFromSource defines a reference to a value stored in a Secret or ConfigMap
type ValueFromSource struct {
	// Reference to a key in a Secret
	// +optional
	SecretKeyRef *corev1.SecretKeySelector `json:"secretKeyRef,omitempty"`

	// Reference to a key in a ConfigMap
	// +optional
	ConfigMapKeyRef *corev1.ConfigMapKeySelector `json:"configMapKeyRef,omitempty"`
}

// S3StorageConfig defines S3-specific configuration for object storage
type S3StorageConfig struct {
	// e.g. s3://bucket/path/to/folder
	// Mutually exclusive with PrefixFrom
	Prefix string `json:"prefix,omitempty"`

	// Reference to get prefix value from Secret or ConfigMap
	// Mutually exclusive with Prefix
	// +optional
	PrefixFrom *ValueFromSource `json:"prefixFrom,omitempty"`

	// S3 Region
	// Mutually exclusive with RegionFrom
	Region string `json:"region,omitempty"`

	// Reference to get region value from Secret or ConfigMap
	// Mutually exclusive with Region
	// +optional
	RegionFrom *ValueFromSource `json:"regionFrom,omitempty"`

	// S3 endpoint url
	// Mutually exclusive with EndpointURLFrom
	EndpointURL string `json:"endpointUrl,omitempty"`

	// Reference to get endpoint URL value from Secret or ConfigMap
	// Mutually exclusive with EndpointURL
	// +optional
	EndpointURLFrom *ValueFromSource `json:"endpointUrlFrom,omitempty"`

	// To enable path-style addressing (i.e., http://s3.amazonaws.com/BUCKET/KEY)
	// when connecting to an S3-compatible service that lack of support for
	// sub-domain style bucket URLs (i.e., http://BUCKET.s3.amazonaws.com/KEY)
	ForcePathStyle bool `json:"forcePathStyle,omitempty"`

	// S3 storage class used for backup files.
	// Default is "STANDARD". Other supported values include
	// "STANDARD_IA" for Infrequent Access and
	// "REDUCED_REDUNDANCY" for Reduced Redundancy.
	StorageClass string `json:"storageClass,omitempty"`

	// Custom CA certificate reference for S3 endpoint
	// Can be specified in either ConfigMap or Secret
	CustomCA *CustomCAReference `json:"customCA,omitempty"`

	AccessKeyIDRef     *corev1.SecretKeySelector `json:"accessKeyId,omitempty"`
	AccessKeySecretRef *corev1.SecretKeySelector `json:"accessKeySecret,omitempty"`
}

// CustomCAReference defines a reference to a custom CA certificate stored in a ConfigMap or Secret
type CustomCAReference struct {
	// Kind of the resource containing the CA certificate
	// Can be either "ConfigMap" or "Secret"
	// +kubebuilder:validation:Enum=ConfigMap;Secret
	Kind string `json:"kind"`

	// Name of the ConfigMap or Secret containing the CA certificate
	Name string `json:"name"`

	// Key in the ConfigMap or Secret containing the CA certificate
	Key string `json:"key"`
}

type StorageType string

const (
	StorageTypeS3    = "s3"
	StorageTypeGCS   = "gcs"
	StorageTypeAzure = "azure"
)

// GCSStorageConfig defines Google Cloud Storage-specific configuration for object storage
type GCSStorageConfig struct {
	// e.g. gs://bucket/path/to/folder
	// Mutually exclusive with PrefixFrom
	Prefix string `json:"prefix,omitempty"`

	// Reference to get prefix value from Secret or ConfigMap
	// Mutually exclusive with Prefix
	// +optional
	PrefixFrom *ValueFromSource `json:"prefixFrom,omitempty"`

	// Reference to a Secret key containing a GCP service account JSON key.
	// If omitted, Application Default Credentials are used (e.g. GKE Workload Identity).
	// +optional
	CredentialsSecretRef *corev1.SecretKeySelector `json:"credentialsSecretRef,omitempty"`
}

// AzureStorageConfig defines Azure Blob Storage-specific configuration for object storage
type AzureStorageConfig struct {
	// e.g. azure://container/path/to/folder
	// Mutually exclusive with PrefixFrom
	Prefix string `json:"prefix,omitempty"`

	// Reference to get prefix value from Secret or ConfigMap
	// Mutually exclusive with Prefix
	// +optional
	PrefixFrom *ValueFromSource `json:"prefixFrom,omitempty"`

	// Azure storage account name
	// Mutually exclusive with StorageAccountFrom
	StorageAccount string `json:"storageAccount,omitempty"`

	// Reference to get storage account name from Secret or ConfigMap
	// Mutually exclusive with StorageAccount
	// +optional
	StorageAccountFrom *ValueFromSource `json:"storageAccountFrom,omitempty"`

	// Reference to a Secret key containing the storage account access key (Shared Key auth).
	// Mutually exclusive with SASTokenRef.
	// If neither AccessKeyRef nor SASTokenRef is set, DefaultAzureCredential is used
	// (e.g. AKS Workload Identity, Managed Identity, or AZURE_CLIENT_ID/AZURE_TENANT_ID/AZURE_CLIENT_SECRET env).
	// +optional
	AccessKeyRef *corev1.SecretKeySelector `json:"accessKey,omitempty"`

	// Reference to a Secret key containing a Shared Access Signature (SAS) token.
	// Mutually exclusive with AccessKeyRef.
	// +optional
	SASTokenRef *corev1.SecretKeySelector `json:"sasToken,omitempty"`

	// Azure cloud environment, used to derive the storage endpoint suffix.
	// Ignored when EndpointSuffix is set. Default is "AzurePublicCloud".
	// +kubebuilder:validation:Enum=AzurePublicCloud;AzureUSGovernmentCloud;AzureChinaCloud;AzureGermanCloud
	// +optional
	EnvironmentName string `json:"environmentName,omitempty"`

	// Storage endpoint suffix, e.g. "core.windows.net". Overrides EnvironmentName.
	// Blob endpoint is built as https://<storageAccount>.blob.<endpointSuffix>
	// +optional
	EndpointSuffix string `json:"endpointSuffix,omitempty"`
}

// StorageConfig defines object storage configuration for BackupConfig
type StorageConfig struct {
	StorageType StorageType         `json:"type"`            // Type of storage to use, currently supported "s3", "gcs" and "azure"
	S3          *S3StorageConfig    `json:"s3,omitempty"`    // S3-specific parameters
	GCS         *GCSStorageConfig   `json:"gcs,omitempty"`   // GCS-specific parameters
	Azure       *AzureStorageConfig `json:"azure,omitempty"` // Azure Blob Storage-specific parameters
}

// BackupConfigSpec defines the desired state of BackupConfig.
type BackupConfigSpec struct {
	// How many goroutines to use during backup && wal downloading. Default value is evaluated at runtime
	DownloadConcurrency *int `json:"downloadConcurrency,omitempty"`

	// Disk read rate limit during backup creation in bytes per second. Default value is evaluated at runtime
	UploadDiskRateLimit *int `json:"uploadDiskRateLimitBytesPerSecond,omitempty"`

	// Network upload rate limit during backup uploading in bytes per second. Default value is evaluated at runtime
	UploadNetworkRateLimit *int `json:"uploadNetworkRateLimitBytesPerSecond,omitempty"`

	// How many concurrency streams to use during backup uploading. Default value is evaluated at runtime
	UploadConcurrency *int `json:"uploadConcurrency,omitempty"`

	// How many concurrency streams are reading disk during backup uploading. Default value is evaluated at runtime
	UploadDiskConcurrency *int `json:"uploadDiskConcurrency,omitempty"`

	// How many times failed file will be retried during backup / wal download. Default: 15.
	DownloadFileRetries int `json:"downloadFileRetries,omitempty"`

	// Determines how many delta backups can be between full backups. Defaults to 0.
	DeltaMaxSteps int `json:"deltaMaxSteps,omitempty"`

	// Disable calling fsync after writing files when extracting tar files. Default: false.
	TarDisableFsync bool `json:"tarDisableFsync,omitempty"`

	// Threshold in bytes is size of one backup bundle. Default: 1073741823.
	TarSizeThreshold *int64 `json:"tarSizeThreshold,omitempty"`

	// Backups retention configuration
	Retention BackupRetentionConfig `json:"retention,omitempty"`

	// Backups storage configuration
	Storage StorageConfig `json:"storage"`

	// Resources for wal-g sidecar configurations
	//
	// IMPORTANT: resource changes will NOT trigger auto-update on clusters
	// Manual rollout with pods recreation needed instead
	Resources corev1.ResourceRequirements `json:"resources,omitempty"`

	// Backups encryption configuration
	Encryption BackupEncryptionConfig `json:"encryption,omitempty"`
}

// BackupEncryptionConfig defines the encryption method and its key Secret.
// +kubebuilder:validation:XValidation:rule="!has(self.method) || self.method != 'pgp' || (has(self.encryptionSecret) && size(self.encryptionSecret) > 0)",message="encryptionSecret is required when method is pgp"
type BackupEncryptionConfig struct {
	// Method used for backup encryption.
	// Supported methods are "libsodium" and "pgp".
	// Use "none" or leave empty to disable encryption.
	// +kubebuilder:validation:Enum="";none;libsodium;pgp
	Method string `json:"method,omitempty"`

	// Name of the existing Secret containing encryption keys in the same namespace as the BackupConfig.
	//
	// For "libsodium", the Secret must contain "libsodiumKey", a hex-encoded 32-byte key,
	// for example generated with `openssl rand -hex 32`. If encryptionSecret is omitted,
	// the plugin generates a random key in a Secret named "<backupconfig-name>-encryption".
	//
	// For "pgp", encryptionSecret is required and no key is generated automatically.
	// Use a private PGP key (including its public part) in "pgpKey" so the cluster can both
	// encrypt backups/WAL and decrypt archived WAL. Set "pgpKeyPassphrase" if the private key is passphrase-protected.
	// No Secret is required when the method is "none" or empty.
	ExistingEncryptionSecretName string `json:"encryptionSecret,omitempty"`
}

type BackupRetentionConfig struct {
	// Whether to disable S3 storage cleanup on BackupConfig deletion.
	// Useful when managing storage retention by S3 lifecycle policies.
	// When true, the operator will skip storage cleanup when BackupConfig is deleted.
	// +kubebuilder:default:=false
	// +optional
	IgnoreForBackupConfigDeletion bool `json:"ignoreForBackupConfigDeletion,omitempty"`

	// Whether to disable S3 storage cleanup on individual Backup resource deletion.
	// Useful when managing storage retention by S3 lifecycle policies.
	// When true, the operator will skip storage cleanup when individual Backup resources are deleted.
	// +kubebuilder:default:=false
	// +optional
	IgnoreForBackupDeletion bool `json:"ignoreForBackupDeletion,omitempty"`

	// Whether to ignore manually created backups in retention policy
	//
	// IMPORTANT: Automatically created backups should have OwnerReference with
	// ScheduledBackup or Cluster resource to be treated as auto backups!
	// (.spec.backupOwnerReference: "self" or "cluster" in ScheduledBackup resource)
	// +kubebuilder:default:=false
	// +optional
	IgnoreForManualBackups bool `json:"ignoreForManualBackups,omitempty"`

	// Minimal number of full backups to keep, this will keep backups
	// even if backup should be deleted due to DeleteBackupsAfter policy
	// Default is 5 backups
	// +kubebuilder:default:=5
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=99
	// +optional
	MinBackupsToKeep int `json:"minBackupsToKeep,omitempty"`

	// DeleteBackupsAfter is the retention policy to be used for backups
	// and WALs (i.e. '60d'). It is expressed in the form
	// of `XXu` where `XX` is a positive integer and `u` is in `[dwmh]` -
	// days, weeks, months, hours (i.e. '7d', '4w', '1m', '6h').
	// Different units should not be used at the same time
	// If not specified - backups will not be deleted automatically
	// +kubebuilder:validation:Pattern=^[1-9][0-9]*[dwmh]$
	// +optional
	DeleteBackupsAfter string `json:"deleteBackupsAfter,omitempty"`

	// PreserveRecoveryWindow protects the backup and WAL needed at the
	// DeleteBackupsAfter cutoff during automatic retention cleanup.
	// +kubebuilder:default:=false
	// +optional
	PreserveRecoveryWindow bool `json:"preserveRecoveryWindow,omitempty"`
}

// BackupConfigPhase represents the overall phase of a BackupConfig
type BackupConfigPhase string

const (
	// BackupConfigPhaseHealthy indicates that the backup configuration is healthy
	// and all conditions are met
	BackupConfigPhaseHealthy BackupConfigPhase = "Healthy"

	// BackupConfigPhaseDegraded indicates that the backup configuration is partially
	// operational but some conditions are not met
	BackupConfigPhaseDegraded BackupConfigPhase = "Degraded"

	// BackupConfigPhaseFailed indicates that the backup configuration has critical
	// issues preventing normal operation
	BackupConfigPhaseFailed BackupConfigPhase = "Failed"

	// BackupConfigPhaseUnknown indicates that the backup configuration status
	// cannot be determined
	BackupConfigPhaseUnknown BackupConfigPhase = "Unknown"
)

// Condition types for BackupConfig
const (
	// ConditionTypeWALIntegrityCheck indicates whether WAL data integrity check has passed
	ConditionTypeWALIntegrityCheck = "WALIntegrityCheckPassed"

	// ConditionTypeCredentialsValid indicates whether the configured credentials are valid
	ConditionTypeCredentialsValid = "CredentialsValid"

	// ConditionTypeStorageReadable indicates whether the configured storage is accessible for reading
	ConditionTypeStorageReadable = "StorageReadable"

	// ConditionTypeStorageWritable indicates whether the configured storage is accessible for writing
	ConditionTypeStorageWritable = "StorageWritable"
)

// ConsumedStorageInfo contains storage consumption details broken down by category
type ConsumedStorageInfo struct {
	// Total storage space consumed by backups and WAL files in bytes
	// +optional
	TotalBytes *int64 `json:"totalBytes,omitempty"`

	// Human-readable representation of total consumed storage space (e.g. "1.50 GiB", "256.00 MiB")
	// +optional
	Total string `json:"total,omitempty"`

	// Storage space consumed by base backups in bytes
	// +optional
	BackupsBytes *int64 `json:"backupsBytes,omitempty"`

	// Human-readable representation of base backups consumed storage space (e.g. "1.50 GiB", "256.00 MiB")
	// +optional
	Backups string `json:"backups,omitempty"`

	// Storage space consumed by WAL files in bytes
	// +optional
	WALBytes *int64 `json:"walBytes,omitempty"`

	// Human-readable representation of WAL consumed storage space (e.g. "1.50 GiB", "256.00 MiB")
	// +optional
	WAL string `json:"wal,omitempty"`
}

// BackupConfigStatus defines the observed state of BackupConfig.
type BackupConfigStatus struct {
	// Overall status of the BackupConfig
	// +kubebuilder:validation:Enum=Healthy;Degraded;Failed;Unknown
	// +optional
	Phase BackupConfigPhase `json:"phase,omitempty"`

	// First recoverability point, the earliest point in time to which
	// the database can be restored using available backups and WAL files
	// +optional
	FirstRecoverabilityPoint *metav1.Time `json:"firstRecoverabilityPoint,omitempty"`

	// Timestamp of the last successful backup
	// +optional
	LastSuccessfulBackup *metav1.Time `json:"lastSuccessfulBackup,omitempty"`

	// Timestamp of the last failed backup
	// +optional
	LastFailedBackup *metav1.Time `json:"lastFailedBackup,omitempty"`

	// Consumed storage space breakdown by category (total, WAL)
	// +optional
	ConsumedStorage *ConsumedStorageInfo `json:"consumedStorage,omitempty"`

	// Conditions represent the latest available observations of the BackupConfig state
	// +listType=map
	// +listMapKey=type
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="Phase",type="string",JSONPath=".status.phase",description="Overall status of the BackupConfig"
// +kubebuilder:printcolumn:name="Readable",type="string",JSONPath=`.status.conditions[?(@.type=="StorageReadable")].status`,description="Whether storage is accessible for reading"
// +kubebuilder:printcolumn:name="Writable",type="string",JSONPath=`.status.conditions[?(@.type=="StorageWritable")].status`,description="Whether storage is accessible for writing"
// +kubebuilder:printcolumn:name="Storage",type="string",JSONPath=".status.consumedStorage.total",description="Total consumed storage space"
// +kubebuilder:printcolumn:name="Last Successful Backup",type="date",JSONPath=".status.lastSuccessfulBackup",description="Timestamp of the last successful backup"
// +kubebuilder:printcolumn:name="First Recoverability Point",type="date",JSONPath=".status.firstRecoverabilityPoint",description="Earliest point in time to which the database can be restored"

// BackupConfig is the Schema for the backupconfigs API.
type BackupConfig struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   BackupConfigSpec   `json:"spec,omitempty"`
	Status BackupConfigStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// BackupConfigList contains a list of BackupConfig.
type BackupConfigList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []BackupConfig `json:"items"`
}
