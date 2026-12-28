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
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/cloudnative-pg/cnpg-i/pkg/wal"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/wal-g/cnpg-plugin-wal-g/internal/util/cmd"
)

var _ = Describe("WALFetch", func() {
	var (
		dir     string
		testCtx context.Context
		client  *Client
	)

	BeforeEach(func() {
		dir = GinkgoT().TempDir()
		Expect(os.WriteFile(filepath.Join(dir, "wal-g"), []byte(`#!/bin/sh
set -e
[ "$#" = 5 ] && [ "$1" = --config ] && [ "$2" = /etc/wal-g/empty.json ] && [ "$3" = wal-fetch ] || exit 2
printf '%s' "$WALG_DOWNLOAD_CONCURRENCY" > "$5"
case "$4" in
  wait) read -r signal < "$0.pipe" ;;
  signal) echo done > "$0.pipe" ;;
  missing) exit 74 ;;
  failed) exit 1 ;;
esac
`), 0700)).To(Succeed())
		GinkgoT().Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

		var stop context.CancelFunc
		testCtx, stop = context.WithTimeout(ctx, 10*time.Second)
		done := make(chan error, 1)
		go func() { done <- (&cmd.ZombieProcessReaper{}).Start(testCtx) }()
		DeferCleanup(func() {
			stop()
			Eventually(done, 5*time.Second).Should(Receive(BeNil()))
		})
		client = NewClient(&Config{WalgDownloadConcurrency: 8})
	})

	It("preserves configured download concurrency when called without a mode", func() {
		dest := filepath.Join(dir, "wal")
		_, err := client.WALFetch(testCtx, "segment", dest)
		Expect(err).NotTo(HaveOccurred())
		Expect(os.ReadFile(dest)).To(Equal([]byte("8")))
	})

	DescribeTable("download concurrency", func(mode wal.WALRestoreRequest_Mode, configured int, want string) {
		client.Config().WalgDownloadConcurrency = configured
		dest := filepath.Join(dir, "wal")
		_, err := client.WALFetchWithMode(testCtx, "segment", dest, mode)
		Expect(err).NotTo(HaveOccurred())
		Expect(os.ReadFile(dest)).To(Equal([]byte(want)))
		Expect(client.Config().WalgDownloadConcurrency).To(Equal(configured))
	},
		Entry("disables prefetch for rewind", wal.WALRestoreRequest_MODE_REWIND, 8, "1"),
		Entry("keeps prefetch disabled for rewind", wal.WALRestoreRequest_MODE_REWIND, 1, "1"),
		Entry("preserves recovery settings", wal.WALRestoreRequest_MODE_RECOVERY, 8, "8"),
		Entry("treats an unspecified mode as recovery", wal.WALRestoreRequest_MODE_UNSPECIFIED, 8, "8"),
	)

	expectRecovery := func(source string) {
		GinkgoHelper()
		dest := filepath.Join(dir, source)
		_, err := client.WALFetchWithMode(testCtx, source, dest, wal.WALRestoreRequest_MODE_RECOVERY)
		Expect(err).NotTo(HaveOccurred())
		Expect(os.ReadFile(dest)).To(Equal([]byte("8")))
	}

	It("isolates overlapping and subsequent recovery fetches on the same client", func() {
		rewind := filepath.Join(dir, "rewind")
		// The rewind process waits on the FIFO until the recovery process signals it.
		Expect(syscall.Mkfifo(filepath.Join(dir, "wal-g.pipe"), 0600)).To(Succeed())
		rewindCtx, stop := context.WithCancel(testCtx)
		done := make(chan error, 1)
		go func() {
			defer close(done)
			_, err := client.WALFetchWithMode(rewindCtx, "wait", rewind, wal.WALRestoreRequest_MODE_REWIND)
			done <- err
		}()
		DeferCleanup(func() {
			stop()
			Eventually(done, 5*time.Second).Should(BeClosed())
		})
		Eventually(rewind, 5*time.Second).Should(BeAnExistingFile())
		expectRecovery("signal")
		Eventually(done, 5*time.Second).Should(Receive(BeNil()))
		Expect(os.ReadFile(rewind)).To(Equal([]byte("1")))
		expectRecovery("next")
	})

	DescribeTable("propagates rewind errors without affecting recovery", func(source string, code int) {
		dest := filepath.Join(dir, "wal")
		result, err := client.WALFetchWithMode(testCtx, source, dest, wal.WALRestoreRequest_MODE_REWIND)
		Expect(err).To(HaveOccurred())
		Expect(result.State().ExitCode()).To(Equal(code))
		Expect(os.ReadFile(dest)).To(Equal([]byte("1")))

		expectRecovery("next")
	},
		Entry("missing WAL", "missing", 74),
		Entry("other fetch failure", "failed", 1),
	)
})
