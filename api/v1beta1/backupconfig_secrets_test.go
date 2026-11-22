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
	"context"
	"os"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

var _ = Describe("BackupConfig Secrets", func() {
	var (
		ctx        context.Context
		fakeClient client.Client
		scheme     *runtime.Scheme
		namespace  string
	)

	BeforeEach(func() {
		ctx = context.Background()
		namespace = "test-namespace"
		scheme = runtime.NewScheme()
		Expect(corev1.AddToScheme(scheme)).To(Succeed())
		Expect(AddToScheme(scheme)).To(Succeed())
	})

	Context("extractValueFromSource", func() {
		var (
			testSecret    *corev1.Secret
			testConfigMap *corev1.ConfigMap
		)

		BeforeEach(func() {
			testSecret = &corev1.Secret{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "test-secret",
					Namespace: namespace,
				},
				Data: map[string][]byte{
					"prefix":     []byte("s3://test-bucket/prefix"),
					"region":     []byte("us-west-2"),
					"endpoint":   []byte("https://s3.example.com"),
					"access-key": []byte("test-access-key"),
					"secret-key": []byte("test-secret-key"),
				},
			}

			testConfigMap = &corev1.ConfigMap{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "test-configmap",
					Namespace: namespace,
				},
				Data: map[string]string{
					"prefix":   "s3://test-bucket/cm-prefix",
					"region":   "eu-west-1",
					"endpoint": "https://s3.configmap.com",
				},
			}

			fakeClient = fake.NewClientBuilder().
				WithScheme(scheme).
				WithObjects(testSecret, testConfigMap).
				Build()
		})

		It("should extract value from Secret reference", func() {
			valueFrom := &ValueFromSource{
				SecretKeyRef: &corev1.SecretKeySelector{
					LocalObjectReference: corev1.LocalObjectReference{Name: "test-secret"},
					Key:                  "prefix",
				},
			}

			value, err := extractValueFromSource(ctx, fakeClient, valueFrom, namespace)
			Expect(err).NotTo(HaveOccurred())
			Expect(value).To(Equal("s3://test-bucket/prefix"))
		})

		It("should extract value from ConfigMap reference", func() {
			valueFrom := &ValueFromSource{
				ConfigMapKeyRef: &corev1.ConfigMapKeySelector{
					LocalObjectReference: corev1.LocalObjectReference{Name: "test-configmap"},
					Key:                  "region",
				},
			}

			value, err := extractValueFromSource(ctx, fakeClient, valueFrom, namespace)
			Expect(err).NotTo(HaveOccurred())
			Expect(value).To(Equal("eu-west-1"))
		})

		It("should return error when both SecretKeyRef and ConfigMapKeyRef are specified", func() {
			valueFrom := &ValueFromSource{
				SecretKeyRef: &corev1.SecretKeySelector{
					LocalObjectReference: corev1.LocalObjectReference{Name: "test-secret"},
					Key:                  "prefix",
				},
				ConfigMapKeyRef: &corev1.ConfigMapKeySelector{
					LocalObjectReference: corev1.LocalObjectReference{Name: "test-configmap"},
					Key:                  "prefix",
				},
			}

			_, err := extractValueFromSource(ctx, fakeClient, valueFrom, namespace)
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("cannot specify both secretKeyRef and configMapKeyRef"))
		})

		It("should return error when neither SecretKeyRef nor ConfigMapKeyRef are specified", func() {
			valueFrom := &ValueFromSource{}

			_, err := extractValueFromSource(ctx, fakeClient, valueFrom, namespace)
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("must specify either secretKeyRef or configMapKeyRef"))
		})

		It("should return error when valueFrom is nil", func() {
			_, err := extractValueFromSource(ctx, fakeClient, nil, namespace)
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("valueFrom is nil"))
		})

		It("should return error when Secret does not exist", func() {
			valueFrom := &ValueFromSource{
				SecretKeyRef: &corev1.SecretKeySelector{
					LocalObjectReference: corev1.LocalObjectReference{Name: "non-existent-secret"},
					Key:                  "prefix",
				},
			}

			_, err := extractValueFromSource(ctx, fakeClient, valueFrom, namespace)
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("while getting secret non-existent-secret"))
		})

		It("should return error when ConfigMap does not exist", func() {
			valueFrom := &ValueFromSource{
				ConfigMapKeyRef: &corev1.ConfigMapKeySelector{
					LocalObjectReference: corev1.LocalObjectReference{Name: "non-existent-configmap"},
					Key:                  "prefix",
				},
			}

			_, err := extractValueFromSource(ctx, fakeClient, valueFrom, namespace)
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("while getting ConfigMap non-existent-configmap"))
		})

		It("should return error when Secret key does not exist", func() {
			valueFrom := &ValueFromSource{
				SecretKeyRef: &corev1.SecretKeySelector{
					LocalObjectReference: corev1.LocalObjectReference{Name: "test-secret"},
					Key:                  "non-existent-key",
				},
			}

			_, err := extractValueFromSource(ctx, fakeClient, valueFrom, namespace)
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("missing key non-existent-key, inside secret test-secret"))
		})

		It("should return error when ConfigMap key does not exist", func() {
			valueFrom := &ValueFromSource{
				ConfigMapKeyRef: &corev1.ConfigMapKeySelector{
					LocalObjectReference: corev1.LocalObjectReference{Name: "test-configmap"},
					Key:                  "non-existent-key",
				},
			}

			_, err := extractValueFromSource(ctx, fakeClient, valueFrom, namespace)
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("missing key non-existent-key, inside ConfigMap test-configmap"))
		})
	})

	Context("resolveStringValue", func() {
		var (
			backupConfig  *BackupConfig
			testSecret    *corev1.Secret
			testConfigMap *corev1.ConfigMap
		)

		BeforeEach(func() {
			testSecret = &corev1.Secret{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "test-secret",
					Namespace: namespace,
				},
				Data: map[string][]byte{
					"prefix": []byte("s3://test-bucket/secret-prefix"),
				},
			}

			testConfigMap = &corev1.ConfigMap{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "test-configmap",
					Namespace: namespace,
				},
				Data: map[string]string{
					"prefix": "s3://test-bucket/cm-prefix",
				},
			}

			backupConfig = &BackupConfig{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "test-backup-config",
					Namespace: namespace,
				},
			}

			fakeClient = fake.NewClientBuilder().
				WithScheme(scheme).
				WithObjects(testSecret, testConfigMap).
				Build()
		})

		It("should return direct value when provided", func() {
			directValue := "s3://test-bucket/direct-prefix"

			value, err := backupConfig.resolveStringValue(ctx, fakeClient, directValue, nil, "prefix")
			Expect(err).NotTo(HaveOccurred())
			Expect(value).To(Equal(directValue))
		})

		It("should return value from Secret reference when direct value is empty", func() {
			valueFrom := &ValueFromSource{
				SecretKeyRef: &corev1.SecretKeySelector{
					LocalObjectReference: corev1.LocalObjectReference{Name: "test-secret"},
					Key:                  "prefix",
				},
			}

			value, err := backupConfig.resolveStringValue(ctx, fakeClient, "", valueFrom, "prefix")
			Expect(err).NotTo(HaveOccurred())
			Expect(value).To(Equal("s3://test-bucket/secret-prefix"))
		})

		It("should return value from ConfigMap reference when direct value is empty", func() {
			valueFrom := &ValueFromSource{
				ConfigMapKeyRef: &corev1.ConfigMapKeySelector{
					LocalObjectReference: corev1.LocalObjectReference{Name: "test-configmap"},
					Key:                  "prefix",
				},
			}

			value, err := backupConfig.resolveStringValue(ctx, fakeClient, "", valueFrom, "prefix")
			Expect(err).NotTo(HaveOccurred())
			Expect(value).To(Equal("s3://test-bucket/cm-prefix"))
		})

		It("should return empty string when both direct value and reference are nil", func() {
			value, err := backupConfig.resolveStringValue(ctx, fakeClient, "", nil, "prefix")
			Expect(err).NotTo(HaveOccurred())
			Expect(value).To(Equal(""))
		})

		It("should return error when both direct value and reference are provided", func() {
			directValue := "s3://test-bucket/direct-prefix"
			valueFrom := &ValueFromSource{
				SecretKeyRef: &corev1.SecretKeySelector{
					LocalObjectReference: corev1.LocalObjectReference{Name: "test-secret"},
					Key:                  "prefix",
				},
			}

			_, err := backupConfig.resolveStringValue(ctx, fakeClient, directValue, valueFrom, "prefix")
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("cannot specify both prefix and prefixFrom"))
		})
	})

	Context("makeS3StorageConfigWithPrefilledSecrets", func() {
		var (
			backupConfig  *BackupConfig
			testSecret    *corev1.Secret
			testConfigMap *corev1.ConfigMap
		)

		BeforeEach(func() {
			testSecret = &corev1.Secret{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "test-secret",
					Namespace: namespace,
				},
				Data: map[string][]byte{
					"access-key": []byte("test-access-key"),
					"secret-key": []byte("test-secret-key"),
					"prefix":     []byte("s3://test-bucket/secret-prefix"),
					"region":     []byte("us-west-2"),
					"endpoint":   []byte("https://s3.secret.com"),
				},
			}

			testConfigMap = &corev1.ConfigMap{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "test-configmap",
					Namespace: namespace,
				},
				Data: map[string]string{
					"prefix":   "s3://test-bucket/cm-prefix",
					"region":   "eu-west-1",
					"endpoint": "https://s3.configmap.com",
				},
			}

			fakeClient = fake.NewClientBuilder().
				WithScheme(scheme).
				WithObjects(testSecret, testConfigMap).
				Build()
		})

		It("should resolve values from direct fields", func() {
			backupConfig = &BackupConfig{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "test-backup-config",
					Namespace: namespace,
				},
				Spec: BackupConfigSpec{
					Storage: StorageConfig{
						StorageType: StorageTypeS3,
						S3: &S3StorageConfig{
							Prefix:      "s3://test-bucket/direct-prefix",
							Region:      "us-east-1",
							EndpointURL: "https://s3.direct.com",
							AccessKeyIDRef: &corev1.SecretKeySelector{
								LocalObjectReference: corev1.LocalObjectReference{Name: "test-secret"},
								Key:                  "access-key",
							},
							AccessKeySecretRef: &corev1.SecretKeySelector{
								LocalObjectReference: corev1.LocalObjectReference{Name: "test-secret"},
								Key:                  "secret-key",
							},
						},
					},
				},
			}

			s3Config, err := backupConfig.makeS3StorageConfigWithPrefilledSecrets(ctx, fakeClient)
			Expect(err).NotTo(HaveOccurred())
			Expect(s3Config).NotTo(BeNil())
			Expect(s3Config.AccessKeyID).To(Equal("test-access-key"))
			Expect(s3Config.AccessKeySecret).To(Equal("test-secret-key"))
			Expect(s3Config.ResolvedPrefix).To(Equal("s3://test-bucket/direct-prefix"))
			Expect(s3Config.ResolvedRegion).To(Equal("us-east-1"))
			Expect(s3Config.ResolvedEndpointURL).To(Equal("https://s3.direct.com"))
		})

		It("should resolve values from Secret references", func() {
			backupConfig = &BackupConfig{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "test-backup-config",
					Namespace: namespace,
				},
				Spec: BackupConfigSpec{
					Storage: StorageConfig{
						StorageType: StorageTypeS3,
						S3: &S3StorageConfig{
							PrefixFrom: &ValueFromSource{
								SecretKeyRef: &corev1.SecretKeySelector{
									LocalObjectReference: corev1.LocalObjectReference{Name: "test-secret"},
									Key:                  "prefix",
								},
							},
							RegionFrom: &ValueFromSource{
								SecretKeyRef: &corev1.SecretKeySelector{
									LocalObjectReference: corev1.LocalObjectReference{Name: "test-secret"},
									Key:                  "region",
								},
							},
							EndpointURLFrom: &ValueFromSource{
								SecretKeyRef: &corev1.SecretKeySelector{
									LocalObjectReference: corev1.LocalObjectReference{Name: "test-secret"},
									Key:                  "endpoint",
								},
							},
							AccessKeyIDRef: &corev1.SecretKeySelector{
								LocalObjectReference: corev1.LocalObjectReference{Name: "test-secret"},
								Key:                  "access-key",
							},
							AccessKeySecretRef: &corev1.SecretKeySelector{
								LocalObjectReference: corev1.LocalObjectReference{Name: "test-secret"},
								Key:                  "secret-key",
							},
						},
					},
				},
			}

			s3Config, err := backupConfig.makeS3StorageConfigWithPrefilledSecrets(ctx, fakeClient)
			Expect(err).NotTo(HaveOccurred())
			Expect(s3Config).NotTo(BeNil())
			Expect(s3Config.AccessKeyID).To(Equal("test-access-key"))
			Expect(s3Config.AccessKeySecret).To(Equal("test-secret-key"))
			Expect(s3Config.ResolvedPrefix).To(Equal("s3://test-bucket/secret-prefix"))
			Expect(s3Config.ResolvedRegion).To(Equal("us-west-2"))
			Expect(s3Config.ResolvedEndpointURL).To(Equal("https://s3.secret.com"))
		})

		It("should resolve values from ConfigMap references", func() {
			backupConfig = &BackupConfig{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "test-backup-config",
					Namespace: namespace,
				},
				Spec: BackupConfigSpec{
					Storage: StorageConfig{
						StorageType: StorageTypeS3,
						S3: &S3StorageConfig{
							PrefixFrom: &ValueFromSource{
								ConfigMapKeyRef: &corev1.ConfigMapKeySelector{
									LocalObjectReference: corev1.LocalObjectReference{Name: "test-configmap"},
									Key:                  "prefix",
								},
							},
							RegionFrom: &ValueFromSource{
								ConfigMapKeyRef: &corev1.ConfigMapKeySelector{
									LocalObjectReference: corev1.LocalObjectReference{Name: "test-configmap"},
									Key:                  "region",
								},
							},
							EndpointURLFrom: &ValueFromSource{
								ConfigMapKeyRef: &corev1.ConfigMapKeySelector{
									LocalObjectReference: corev1.LocalObjectReference{Name: "test-configmap"},
									Key:                  "endpoint",
								},
							},
							AccessKeyIDRef: &corev1.SecretKeySelector{
								LocalObjectReference: corev1.LocalObjectReference{Name: "test-secret"},
								Key:                  "access-key",
							},
							AccessKeySecretRef: &corev1.SecretKeySelector{
								LocalObjectReference: corev1.LocalObjectReference{Name: "test-secret"},
								Key:                  "secret-key",
							},
						},
					},
				},
			}

			s3Config, err := backupConfig.makeS3StorageConfigWithPrefilledSecrets(ctx, fakeClient)
			Expect(err).NotTo(HaveOccurred())
			Expect(s3Config).NotTo(BeNil())
			Expect(s3Config.AccessKeyID).To(Equal("test-access-key"))
			Expect(s3Config.AccessKeySecret).To(Equal("test-secret-key"))
			Expect(s3Config.ResolvedPrefix).To(Equal("s3://test-bucket/cm-prefix"))
			Expect(s3Config.ResolvedRegion).To(Equal("eu-west-1"))
			Expect(s3Config.ResolvedEndpointURL).To(Equal("https://s3.configmap.com"))
		})

		It("should return nil when S3 config is nil", func() {
			backupConfig = &BackupConfig{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "test-backup-config",
					Namespace: namespace,
				},
				Spec: BackupConfigSpec{
					Storage: StorageConfig{
						StorageType: StorageTypeS3,
						S3:          nil,
					},
				},
			}

			s3Config, err := backupConfig.makeS3StorageConfigWithPrefilledSecrets(ctx, fakeClient)
			Expect(err).NotTo(HaveOccurred())
			Expect(s3Config).To(BeNil())
		})

		It("should return error when both direct value and reference are provided", func() {
			backupConfig = &BackupConfig{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "test-backup-config",
					Namespace: namespace,
				},
				Spec: BackupConfigSpec{
					Storage: StorageConfig{
						StorageType: StorageTypeS3,
						S3: &S3StorageConfig{
							Prefix: "s3://test-bucket/direct-prefix",
							PrefixFrom: &ValueFromSource{
								SecretKeyRef: &corev1.SecretKeySelector{
									LocalObjectReference: corev1.LocalObjectReference{Name: "test-secret"},
									Key:                  "prefix",
								},
							},
							AccessKeyIDRef: &corev1.SecretKeySelector{
								LocalObjectReference: corev1.LocalObjectReference{Name: "test-secret"},
								Key:                  "access-key",
							},
							AccessKeySecretRef: &corev1.SecretKeySelector{
								LocalObjectReference: corev1.LocalObjectReference{Name: "test-secret"},
								Key:                  "secret-key",
							},
						},
					},
				},
			}

			_, err := backupConfig.makeS3StorageConfigWithPrefilledSecrets(ctx, fakeClient)
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("cannot specify both prefix and prefixFrom"))
		})

		It("should handle mixed direct values and references", func() {
			backupConfig = &BackupConfig{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "test-backup-config",
					Namespace: namespace,
				},
				Spec: BackupConfigSpec{
					Storage: StorageConfig{
						StorageType: StorageTypeS3,
						S3: &S3StorageConfig{
							Prefix: "s3://test-bucket/direct-prefix", // Direct value
							RegionFrom: &ValueFromSource{ // From Secret
								SecretKeyRef: &corev1.SecretKeySelector{
									LocalObjectReference: corev1.LocalObjectReference{Name: "test-secret"},
									Key:                  "region",
								},
							},
							EndpointURLFrom: &ValueFromSource{ // From ConfigMap
								ConfigMapKeyRef: &corev1.ConfigMapKeySelector{
									LocalObjectReference: corev1.LocalObjectReference{Name: "test-configmap"},
									Key:                  "endpoint",
								},
							},
							AccessKeyIDRef: &corev1.SecretKeySelector{
								LocalObjectReference: corev1.LocalObjectReference{Name: "test-secret"},
								Key:                  "access-key",
							},
							AccessKeySecretRef: &corev1.SecretKeySelector{
								LocalObjectReference: corev1.LocalObjectReference{Name: "test-secret"},
								Key:                  "secret-key",
							},
						},
					},
				},
			}

			s3Config, err := backupConfig.makeS3StorageConfigWithPrefilledSecrets(ctx, fakeClient)
			Expect(err).NotTo(HaveOccurred())
			Expect(s3Config).NotTo(BeNil())
			Expect(s3Config.AccessKeyID).To(Equal("test-access-key"))
			Expect(s3Config.AccessKeySecret).To(Equal("test-secret-key"))
			Expect(s3Config.ResolvedPrefix).To(Equal("s3://test-bucket/direct-prefix"))
			Expect(s3Config.ResolvedRegion).To(Equal("us-west-2"))
			Expect(s3Config.ResolvedEndpointURL).To(Equal("https://s3.configmap.com"))
		})
	})

	Context("makeGCSStorageConfigWithPrefilledSecrets", func() {
		var (
			backupConfig  *BackupConfig
			testSecret    *corev1.Secret
			testConfigMap *corev1.ConfigMap
		)

		BeforeEach(func() {
			testSecret = &corev1.Secret{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "test-secret",
					Namespace: namespace,
				},
				Data: map[string][]byte{
					"credentials.json": []byte(`{"type":"service_account"}`),
					"prefix":           []byte("gs://test-bucket/secret-prefix"),
				},
			}

			testConfigMap = &corev1.ConfigMap{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "test-configmap",
					Namespace: namespace,
				},
				Data: map[string]string{
					"prefix": "gs://test-bucket/cm-prefix",
				},
			}

			fakeClient = fake.NewClientBuilder().
				WithScheme(scheme).
				WithObjects(testSecret, testConfigMap).
				Build()
		})

		It("should resolve values from direct fields", func() {
			backupConfig = &BackupConfig{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "test-backup-config",
					Namespace: namespace,
				},
				Spec: BackupConfigSpec{
					Storage: StorageConfig{
						StorageType: StorageTypeGCS,
						GCS: &GCSStorageConfig{
							Prefix: "gs://test-bucket/direct-prefix",
							CredentialsSecretRef: &corev1.SecretKeySelector{
								LocalObjectReference: corev1.LocalObjectReference{Name: "test-secret"},
								Key:                  "credentials.json",
							},
						},
					},
				},
			}

			gcsConfig, err := backupConfig.makeGCSStorageConfigWithPrefilledSecrets(ctx, fakeClient)
			Expect(err).NotTo(HaveOccurred())
			Expect(gcsConfig).NotTo(BeNil())
			Expect(gcsConfig.CredentialsData).To(Equal(`{"type":"service_account"}`))
			Expect(gcsConfig.ResolvedPrefix).To(Equal("gs://test-bucket/direct-prefix"))
		})

		It("should resolve prefix from Secret reference", func() {
			backupConfig = &BackupConfig{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "test-backup-config",
					Namespace: namespace,
				},
				Spec: BackupConfigSpec{
					Storage: StorageConfig{
						StorageType: StorageTypeGCS,
						GCS: &GCSStorageConfig{
							PrefixFrom: &ValueFromSource{
								SecretKeyRef: &corev1.SecretKeySelector{
									LocalObjectReference: corev1.LocalObjectReference{Name: "test-secret"},
									Key:                  "prefix",
								},
							},
						},
					},
				},
			}

			gcsConfig, err := backupConfig.makeGCSStorageConfigWithPrefilledSecrets(ctx, fakeClient)
			Expect(err).NotTo(HaveOccurred())
			Expect(gcsConfig).NotTo(BeNil())
			Expect(gcsConfig.CredentialsData).To(BeEmpty())
			Expect(gcsConfig.ResolvedPrefix).To(Equal("gs://test-bucket/secret-prefix"))
		})

		It("should resolve prefix from ConfigMap reference", func() {
			backupConfig = &BackupConfig{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "test-backup-config",
					Namespace: namespace,
				},
				Spec: BackupConfigSpec{
					Storage: StorageConfig{
						StorageType: StorageTypeGCS,
						GCS: &GCSStorageConfig{
							PrefixFrom: &ValueFromSource{
								ConfigMapKeyRef: &corev1.ConfigMapKeySelector{
									LocalObjectReference: corev1.LocalObjectReference{Name: "test-configmap"},
									Key:                  "prefix",
								},
							},
						},
					},
				},
			}

			gcsConfig, err := backupConfig.makeGCSStorageConfigWithPrefilledSecrets(ctx, fakeClient)
			Expect(err).NotTo(HaveOccurred())
			Expect(gcsConfig).NotTo(BeNil())
			Expect(gcsConfig.ResolvedPrefix).To(Equal("gs://test-bucket/cm-prefix"))
		})

		It("should return nil when GCS config is nil", func() {
			backupConfig = &BackupConfig{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "test-backup-config",
					Namespace: namespace,
				},
				Spec: BackupConfigSpec{
					Storage: StorageConfig{
						StorageType: StorageTypeGCS,
						GCS:         nil,
					},
				},
			}

			gcsConfig, err := backupConfig.makeGCSStorageConfigWithPrefilledSecrets(ctx, fakeClient)
			Expect(err).NotTo(HaveOccurred())
			Expect(gcsConfig).To(BeNil())
		})

		It("should return error when both direct prefix and prefixFrom are provided", func() {
			backupConfig = &BackupConfig{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "test-backup-config",
					Namespace: namespace,
				},
				Spec: BackupConfigSpec{
					Storage: StorageConfig{
						StorageType: StorageTypeGCS,
						GCS: &GCSStorageConfig{
							Prefix: "gs://test-bucket/direct-prefix",
							PrefixFrom: &ValueFromSource{
								SecretKeyRef: &corev1.SecretKeySelector{
									LocalObjectReference: corev1.LocalObjectReference{Name: "test-secret"},
									Key:                  "prefix",
								},
							},
						},
					},
				},
			}

			_, err := backupConfig.makeGCSStorageConfigWithPrefilledSecrets(ctx, fakeClient)
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("cannot specify both prefix and prefixFrom"))
		})

		It("should return error when credentials secret does not exist", func() {
			backupConfig = &BackupConfig{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "test-backup-config",
					Namespace: namespace,
				},
				Spec: BackupConfigSpec{
					Storage: StorageConfig{
						StorageType: StorageTypeGCS,
						GCS: &GCSStorageConfig{
							Prefix: "gs://test-bucket/direct-prefix",
							CredentialsSecretRef: &corev1.SecretKeySelector{
								LocalObjectReference: corev1.LocalObjectReference{Name: "non-existent-secret"},
								Key:                  "credentials.json",
							},
						},
					},
				},
			}

			_, err := backupConfig.makeGCSStorageConfigWithPrefilledSecrets(ctx, fakeClient)
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("while getting secret non-existent-secret"))
		})

		It("should leave CredentialsData empty when credentialsSecretRef is not set", func() {
			backupConfig = &BackupConfig{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "test-backup-config",
					Namespace: namespace,
				},
				Spec: BackupConfigSpec{
					Storage: StorageConfig{
						StorageType: StorageTypeGCS,
						GCS: &GCSStorageConfig{
							Prefix: "gs://test-bucket/direct-prefix",
						},
					},
				},
			}

			gcsConfig, err := backupConfig.makeGCSStorageConfigWithPrefilledSecrets(ctx, fakeClient)
			Expect(err).NotTo(HaveOccurred())
			Expect(gcsConfig).NotTo(BeNil())
			Expect(gcsConfig.CredentialsData).To(BeEmpty())
		})
	})

	Context("encryption Secret resolution", func() {
		privateKey := readPGPTestKey("private.asc")
		protectedKey := readPGPTestKey("protected.asc")
		var backupConfig *BackupConfig

		BeforeEach(func() {
			backupConfig = &BackupConfig{
				ObjectMeta: metav1.ObjectMeta{Name: "test-backup-config", Namespace: namespace},
			}
			fakeClient = fake.NewClientBuilder().WithScheme(scheme).Build()
		})

		DescribeTable("resolves the selected method without changing Secret values",
			func(method, secretName string, data map[string][]byte, expectedKey, expectedPassphrase string) {
				backupConfig.Spec.Encryption = BackupEncryptionConfig{
					Method: method, ExistingEncryptionSecretName: secretName,
				}
				if data != nil {
					name := secretName
					if name == "" {
						name = backupConfig.Name + "-encryption"
					}
					Expect(fakeClient.Create(ctx, &corev1.Secret{
						ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace}, Data: data,
					})).To(Succeed())
				}

				original := backupConfig.DeepCopy()
				resolved, err := backupConfig.PrefetchSecretsData(ctx, fakeClient)
				Expect(err).NotTo(HaveOccurred())
				Expect(resolved.Spec.Encryption.EncryptionKeyData).To(Equal(expectedKey))
				Expect(resolved.Spec.Encryption.EncryptionKeyPassphrase).To(Equal(expectedPassphrase))
				Expect(backupConfig).To(Equal(original))
			},
			Entry("an omitted method does not require a Secret", "", "", nil, "", ""),
			Entry("none does not require a Secret", "none", "", nil, "", ""),
			Entry("none ignores a missing Secret reference", "none", "missing-secret", nil, "", ""),
			Entry("libsodium uses an explicit Secret", "libsodium", "libsodium-secret",
				map[string][]byte{"libsodiumKey": []byte("libsodium-key")}, "libsodium-key", ""),
			Entry("libsodium uses the generated Secret name", "libsodium", "",
				map[string][]byte{"libsodiumKey": []byte("generated-key")}, "generated-key", ""),
			Entry("PGP reads a private key without a passphrase", "pgp", "pgp-secret",
				map[string][]byte{"pgpKey": []byte(privateKey)}, privateKey, ""),
			Entry("PGP preserves the complete key and passphrase", "pgp", "pgp-secret",
				map[string][]byte{
					"pgpKey": []byte(protectedKey), "pgpKeyPassphrase": []byte(pgpTestPassphrase),
				}, protectedKey, pgpTestPassphrase),
			Entry("PGP accepts expired keys for archive recovery", "pgp", "pgp-secret",
				map[string][]byte{"pgpKey": []byte(readPGPTestKey("expired.asc"))},
				readPGPTestKey("expired.asc"), ""),
			Entry("PGP accepts escaped newlines as WAL-G does", "pgp", "pgp-secret",
				map[string][]byte{"pgpKey": []byte(strings.ReplaceAll(privateKey, "\n", `\n`))},
				strings.ReplaceAll(privateKey, "\n", `\n`), ""),
			Entry("PGP accepts an explicitly empty passphrase", "pgp", "pgp-secret",
				map[string][]byte{"pgpKey": []byte(privateKey), "pgpKeyPassphrase": {}}, privateKey, ""),
		)

		DescribeTable("rejects invalid encryption configuration without exposing Secret contents",
			func(method, secretName string, data map[string][]byte, message string, notFound bool) {
				backupConfig.Spec.Encryption = BackupEncryptionConfig{
					Method: method, ExistingEncryptionSecretName: secretName,
				}
				if data != nil {
					name := secretName
					if name == "" {
						name = backupConfig.Name + "-encryption"
					}
					Expect(fakeClient.Create(ctx, &corev1.Secret{
						ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace}, Data: data,
					})).To(Succeed())
				}

				resolved, err := backupConfig.PrefetchSecretsData(ctx, fakeClient)
				Expect(err).To(HaveOccurred())
				Expect(resolved).To(BeNil())
				Expect(err.Error()).To(ContainSubstring(message))
				Expect(apierrors.IsNotFound(err)).To(Equal(notFound))
				Expect(err.Error()).NotTo(ContainSubstring("sensitive-key"))
				Expect(err.Error()).NotTo(ContainSubstring("sensitive-passphrase"))
			},
			Entry("PGP requires an explicit reference even when the generated Secret name exists", "pgp", "",
				map[string][]byte{"pgpKey": []byte("sensitive-key")}, "encryptionSecret is required", false),
			Entry("the PGP Secret is missing", "pgp", "missing-secret", nil,
				"while getting PGP encryption secret test-namespace/missing-secret", true),
			Entry("pgpKey is missing", "pgp", "pgp-secret",
				map[string][]byte{"pgpKeyPassphrase": []byte("sensitive-passphrase")}, "missing pgpKey", false),
			Entry("pgpKey is empty", "pgp", "pgp-secret",
				map[string][]byte{"pgpKey": {}, "pgpKeyPassphrase": []byte("sensitive-passphrase")}, "empty pgpKey", false),
			Entry("pgpKey contains only whitespace", "pgp", "pgp-secret",
				map[string][]byte{"pgpKey": []byte(" \n\t ")}, "empty pgpKey", false),
			Entry("pgpKey is malformed", "pgp", "pgp-secret",
				map[string][]byte{"pgpKey": []byte("sensitive-key")}, "valid armored PGP private key", false),
			Entry("pgpKey is public-only", "pgp", "pgp-secret",
				map[string][]byte{"pgpKey": []byte(readPGPTestKey("public.asc"))}, "private key material", false),
			Entry("a protected private key requires a passphrase", "pgp", "pgp-secret",
				map[string][]byte{"pgpKey": []byte(protectedKey)}, "pgpKeyPassphrase is required", false),
			Entry("an incorrect passphrase is rejected", "pgp", "pgp-secret",
				map[string][]byte{"pgpKey": []byte(protectedKey), "pgpKeyPassphrase": []byte("sensitive-passphrase")},
				"cannot unlock PGP private key", false),
			Entry("a signing-only key cannot decrypt", "pgp", "pgp-secret",
				map[string][]byte{"pgpKey": []byte(readPGPTestKey("signing-only.asc"))}, "usable for decryption", false),
			Entry("mismatched public and private encryption key material is rejected", "pgp", "pgp-secret",
				map[string][]byte{"pgpKey": []byte(readPGPTestKey("mismatched.asc"))}, "valid armored PGP private key", false),
			Entry("the libsodium Secret is missing", "libsodium", "missing-secret", nil,
				"while getting secret missing-secret", true),
			Entry("libsodiumKey is missing", "libsodium", "libsodium-secret",
				map[string][]byte{}, "missing key libsodiumKey", false),
			Entry("the method is unknown", "unknown", "", nil, "unknown encryption method", false),
		)

		It("does not resolve a PGP Secret from another namespace", func() {
			backupConfig.Spec.Encryption = BackupEncryptionConfig{
				Method: "pgp", ExistingEncryptionSecretName: "pgp-secret",
			}
			Expect(fakeClient.Create(ctx, &corev1.Secret{
				ObjectMeta: metav1.ObjectMeta{Name: "pgp-secret", Namespace: "other-namespace"},
				Data:       map[string][]byte{"pgpKey": []byte("public-key")},
			})).To(Succeed())

			_, err := backupConfig.PrefetchSecretsData(ctx, fakeClient)
			Expect(apierrors.IsNotFound(err)).To(BeTrue())
		})

		It("resolves updated PGP data and Secret references without retaining the old passphrase", func() {
			backupConfig.Spec.Encryption = BackupEncryptionConfig{
				Method: "pgp", ExistingEncryptionSecretName: "pgp-secret",
			}
			secret := &corev1.Secret{
				ObjectMeta: metav1.ObjectMeta{Name: "pgp-secret", Namespace: namespace},
				Data: map[string][]byte{
					"pgpKey": []byte(protectedKey), "pgpKeyPassphrase": []byte(pgpTestPassphrase),
				},
			}
			Expect(fakeClient.Create(ctx, secret)).To(Succeed())
			original, err := backupConfig.PrefetchSecretsData(ctx, fakeClient)
			Expect(err).NotTo(HaveOccurred())

			secret.Data["pgpKey"] = []byte(privateKey)
			delete(secret.Data, "pgpKeyPassphrase")
			Expect(fakeClient.Update(ctx, secret)).To(Succeed())
			updated, err := backupConfig.PrefetchSecretsData(ctx, fakeClient)
			Expect(err).NotTo(HaveOccurred())
			Expect(updated.Spec.Encryption.EncryptionKeyData).To(Equal(privateKey))
			Expect(updated.Spec.Encryption.EncryptionKeyPassphrase).To(BeEmpty())
			Expect(original.Spec.Encryption.EncryptionKeyData).To(Equal(protectedKey))
			Expect(original.Spec.Encryption.EncryptionKeyPassphrase).To(Equal(pgpTestPassphrase))

			Expect(fakeClient.Create(ctx, &corev1.Secret{
				ObjectMeta: metav1.ObjectMeta{Name: "another-pgp-secret", Namespace: namespace},
				Data:       map[string][]byte{"pgpKey": []byte("\n" + privateKey)},
			})).To(Succeed())
			backupConfig.Spec.Encryption.ExistingEncryptionSecretName = "another-pgp-secret"
			updated, err = backupConfig.PrefetchSecretsData(ctx, fakeClient)
			Expect(err).NotTo(HaveOccurred())
			Expect(updated.Spec.Encryption.EncryptionKeyData).To(Equal("\n" + privateKey))
			Expect(updated.Spec.Encryption.EncryptionKeyPassphrase).To(BeEmpty())
		})
	})

	Context("makeAzureStorageConfigWithPrefilledSecrets", func() {
		newAzureBackupConfig := func(azure *AzureStorageConfig) *BackupConfig {
			return &BackupConfig{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "test-backup-config",
					Namespace: namespace,
				},
				Spec: BackupConfigSpec{
					Storage: StorageConfig{
						StorageType: StorageTypeAzure,
						Azure:       azure,
					},
				},
			}
		}

		secretRef := func(key string) *corev1.SecretKeySelector {
			return &corev1.SecretKeySelector{
				LocalObjectReference: corev1.LocalObjectReference{Name: "test-secret"},
				Key:                  key,
			}
		}

		BeforeEach(func() {
			testSecret := &corev1.Secret{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "test-secret",
					Namespace: namespace,
				},
				Data: map[string][]byte{
					"accessKey":      []byte("test-access-key"),
					"sasToken":       []byte("sv=2022-11-02&sig=abc"),
					"prefix":         []byte("azure://test-container/secret-prefix"),
					"storageAccount": []byte("secretaccount"),
				},
			}

			testConfigMap := &corev1.ConfigMap{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "test-configmap",
					Namespace: namespace,
				},
				Data: map[string]string{
					"prefix":         "azure://test-container/cm-prefix",
					"storageAccount": "cmaccount",
				},
			}

			fakeClient = fake.NewClientBuilder().
				WithScheme(scheme).
				WithObjects(testSecret, testConfigMap).
				Build()
		})

		It("should resolve direct values and access key", func() {
			backupConfig := newAzureBackupConfig(&AzureStorageConfig{
				Prefix:          "azure://test-container/direct-prefix",
				StorageAccount:  "directaccount",
				AccessKeyRef:    secretRef("accessKey"),
				EnvironmentName: "AzureChinaCloud",
			})

			azureConfig, err := backupConfig.makeAzureStorageConfigWithPrefilledSecrets(ctx, fakeClient)
			Expect(err).NotTo(HaveOccurred())
			Expect(azureConfig).NotTo(BeNil())
			Expect(azureConfig.ResolvedPrefix).To(Equal("azure://test-container/direct-prefix"))
			Expect(azureConfig.ResolvedStorageAccount).To(Equal("directaccount"))
			Expect(azureConfig.AccessKey).To(Equal("test-access-key"))
			Expect(azureConfig.SASToken).To(BeEmpty())
			Expect(azureConfig.EnvironmentName).To(Equal("AzureChinaCloud"))
		})

		It("should resolve SAS token", func() {
			backupConfig := newAzureBackupConfig(&AzureStorageConfig{
				Prefix:         "azure://test-container/direct-prefix",
				StorageAccount: "directaccount",
				SASTokenRef:    secretRef("sasToken"),
			})

			azureConfig, err := backupConfig.makeAzureStorageConfigWithPrefilledSecrets(ctx, fakeClient)
			Expect(err).NotTo(HaveOccurred())
			Expect(azureConfig.SASToken).To(Equal("sv=2022-11-02&sig=abc"))
			Expect(azureConfig.AccessKey).To(BeEmpty())
		})

		It("should resolve prefix and storage account from Secret references", func() {
			backupConfig := newAzureBackupConfig(&AzureStorageConfig{
				PrefixFrom:         &ValueFromSource{SecretKeyRef: secretRef("prefix")},
				StorageAccountFrom: &ValueFromSource{SecretKeyRef: secretRef("storageAccount")},
			})

			azureConfig, err := backupConfig.makeAzureStorageConfigWithPrefilledSecrets(ctx, fakeClient)
			Expect(err).NotTo(HaveOccurred())
			Expect(azureConfig.ResolvedPrefix).To(Equal("azure://test-container/secret-prefix"))
			Expect(azureConfig.ResolvedStorageAccount).To(Equal("secretaccount"))
			// No credentials: rely on DefaultAzureCredential
			Expect(azureConfig.AccessKey).To(BeEmpty())
			Expect(azureConfig.SASToken).To(BeEmpty())
		})

		It("should resolve prefix and storage account from ConfigMap references", func() {
			cmRef := func(key string) *ValueFromSource {
				return &ValueFromSource{ConfigMapKeyRef: &corev1.ConfigMapKeySelector{
					LocalObjectReference: corev1.LocalObjectReference{Name: "test-configmap"},
					Key:                  key,
				}}
			}
			backupConfig := newAzureBackupConfig(&AzureStorageConfig{
				PrefixFrom:         cmRef("prefix"),
				StorageAccountFrom: cmRef("storageAccount"),
			})

			azureConfig, err := backupConfig.makeAzureStorageConfigWithPrefilledSecrets(ctx, fakeClient)
			Expect(err).NotTo(HaveOccurred())
			Expect(azureConfig.ResolvedPrefix).To(Equal("azure://test-container/cm-prefix"))
			Expect(azureConfig.ResolvedStorageAccount).To(Equal("cmaccount"))
		})

		It("should return nil when Azure config is nil", func() {
			azureConfig, err := newAzureBackupConfig(nil).makeAzureStorageConfigWithPrefilledSecrets(ctx, fakeClient)
			Expect(err).NotTo(HaveOccurred())
			Expect(azureConfig).To(BeNil())
		})

		It("should return error when both accessKey and sasToken are provided", func() {
			backupConfig := newAzureBackupConfig(&AzureStorageConfig{
				Prefix:         "azure://test-container/direct-prefix",
				StorageAccount: "directaccount",
				AccessKeyRef:   secretRef("accessKey"),
				SASTokenRef:    secretRef("sasToken"),
			})

			_, err := backupConfig.makeAzureStorageConfigWithPrefilledSecrets(ctx, fakeClient)
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("cannot specify both accessKey and sasToken"))
		})

		It("should return error when both storageAccount and storageAccountFrom are provided", func() {
			backupConfig := newAzureBackupConfig(&AzureStorageConfig{
				Prefix:             "azure://test-container/direct-prefix",
				StorageAccount:     "directaccount",
				StorageAccountFrom: &ValueFromSource{SecretKeyRef: secretRef("storageAccount")},
			})

			_, err := backupConfig.makeAzureStorageConfigWithPrefilledSecrets(ctx, fakeClient)
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("cannot specify both storageAccount and storageAccountFrom"))
		})

		It("should return error when access key secret does not exist", func() {
			backupConfig := newAzureBackupConfig(&AzureStorageConfig{
				Prefix:         "azure://test-container/direct-prefix",
				StorageAccount: "directaccount",
				AccessKeyRef: &corev1.SecretKeySelector{
					LocalObjectReference: corev1.LocalObjectReference{Name: "non-existent-secret"},
					Key:                  "accessKey",
				},
			})

			_, err := backupConfig.makeAzureStorageConfigWithPrefilledSecrets(ctx, fakeClient)
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("while getting secret non-existent-secret"))
		})
	})

	Context("PrefetchSecretsData", func() {
		var (
			backupConfig  *BackupConfig
			testSecret    *corev1.Secret
			testConfigMap *corev1.ConfigMap
		)

		BeforeEach(func() {
			testSecret = &corev1.Secret{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "test-secret",
					Namespace: namespace,
				},
				Data: map[string][]byte{
					"access-key":   []byte("test-access-key"),
					"secret-key":   []byte("test-secret-key"),
					"prefix":       []byte("s3://test-bucket/secret-prefix"),
					"libsodiumKey": []byte("0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"),
				},
			}

			testConfigMap = &corev1.ConfigMap{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "test-configmap",
					Namespace: namespace,
				},
				Data: map[string]string{
					"region": "eu-west-1",
				},
			}

			backupConfig = &BackupConfig{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "test-backup-config",
					Namespace: namespace,
				},
				Spec: BackupConfigSpec{
					Storage: StorageConfig{
						StorageType: StorageTypeS3,
						S3: &S3StorageConfig{
							PrefixFrom: &ValueFromSource{
								SecretKeyRef: &corev1.SecretKeySelector{
									LocalObjectReference: corev1.LocalObjectReference{Name: "test-secret"},
									Key:                  "prefix",
								},
							},
							RegionFrom: &ValueFromSource{
								ConfigMapKeyRef: &corev1.ConfigMapKeySelector{
									LocalObjectReference: corev1.LocalObjectReference{Name: "test-configmap"},
									Key:                  "region",
								},
							},
							EndpointURL: "https://s3.direct.com",
							AccessKeyIDRef: &corev1.SecretKeySelector{
								LocalObjectReference: corev1.LocalObjectReference{Name: "test-secret"},
								Key:                  "access-key",
							},
							AccessKeySecretRef: &corev1.SecretKeySelector{
								LocalObjectReference: corev1.LocalObjectReference{Name: "test-secret"},
								Key:                  "secret-key",
							},
						},
					},
					Encryption: BackupEncryptionConfig{
						Method:                       "libsodium",
						ExistingEncryptionSecretName: "test-secret",
					},
				},
			}

			fakeClient = fake.NewClientBuilder().
				WithScheme(scheme).
				WithObjects(testSecret, testConfigMap).
				Build()
		})

		It("should prefetch all secrets data including resolved values", func() {
			configWithSecrets, err := backupConfig.PrefetchSecretsData(ctx, fakeClient)
			Expect(err).NotTo(HaveOccurred())
			Expect(configWithSecrets).NotTo(BeNil())

			// Check S3 configuration
			Expect(configWithSecrets.Spec.Storage.S3).NotTo(BeNil())
			Expect(configWithSecrets.Spec.Storage.S3.AccessKeyID).To(Equal("test-access-key"))
			Expect(configWithSecrets.Spec.Storage.S3.AccessKeySecret).To(Equal("test-secret-key"))
			Expect(configWithSecrets.Spec.Storage.S3.ResolvedPrefix).To(Equal("s3://test-bucket/secret-prefix"))
			Expect(configWithSecrets.Spec.Storage.S3.ResolvedRegion).To(Equal("eu-west-1"))
			Expect(configWithSecrets.Spec.Storage.S3.ResolvedEndpointURL).To(Equal("https://s3.direct.com"))

			// Check encryption configuration
			Expect(configWithSecrets.Spec.Encryption).NotTo(BeNil())
			Expect(configWithSecrets.Spec.Encryption.EncryptionKeyData).To(Equal("0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"))

			// Check that original BackupConfig is preserved
			Expect(configWithSecrets.BackupConfig.Name).To(Equal("test-backup-config"))
			Expect(configWithSecrets.BackupConfig.Namespace).To(Equal(namespace))
		})
	})
})

const pgpTestPassphrase = " passphrase\n "

func readPGPTestKey(name string) string {
	data, err := os.ReadFile("../../internal/testdata/pgp/" + name)
	if err != nil {
		panic(err)
	}
	return string(data)
}
