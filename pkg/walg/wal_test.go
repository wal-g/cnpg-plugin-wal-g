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
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/wal-g/cnpg-plugin-wal-g/internal/util/cmd"
)

var _ = Describe("WALFetch", func() {
	It("bounds diagnostics and drains both streams after returning", func() {
		ctx, cancel := context.WithCancel(ctx)
		stopped := make(chan error, 1)
		go func() { stopped <- (&cmd.ZombieProcessReaper{}).Start(ctx) }()
		DeferCleanup(func() {
			cancel()
			Eventually(stopped, 5*time.Second).Should(Receive(BeNil()))
		})

		dir := GinkgoT().TempDir()
		GinkgoT().Setenv("TMPDIR", filepath.Join(dir, "missing"))
		Expect(os.WriteFile(filepath.Join(dir, "wal-g"), []byte(`#!/bin/sh
(
  while [ -d "$WALG_PREFETCH_DIR" ] && [ ! -f "$WALG_PREFETCH_DIR/resume" ]; do sleep 0.05; done
  dd if=/dev/zero bs=65536 count=16 2>/dev/null &&
  dd if=/dev/zero bs=65536 count=16 >&2 2>/dev/null &&
  touch "$WALG_PREFETCH_DIR/done"
) &
printf fetched
printf '%0131072d' 1 >&2
`), 0700)).To(Succeed())
		GinkgoT().Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

		client := NewClient(&Config{WalgPrefetchDir: dir, WalgDownloadConcurrency: 12})
		var result *cmd.RunResult
		done := make(chan error, 1)
		go func() {
			var err error
			result, err = client.WALFetch(ctx, "000000010000000000000001", "dest")
			done <- err
		}()
		Eventually(done, 5*time.Second).Should(Receive(BeNil()))

		// Write more than a pipe can hold after the foreground command exits.
		Expect(os.WriteFile(filepath.Join(dir, "resume"), nil, 0600)).To(Succeed())
		Eventually(filepath.Join(dir, "done"), 5*time.Second).Should(BeAnExistingFile())
		Expect(string(result.Stdout())).To(Equal("fetched"))
		Expect(result.Stderr()).To(HaveLen(64 * 1024))
	})
})
