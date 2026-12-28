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

// Package cmd same as exec module but with zombie processes reaper support.
package cmd

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"syscall"

	"github.com/go-logr/logr"
)

type RunResult struct {
	stdout []byte
	stderr []byte
	state  *ProcessState
}

func (c *RunResult) Stdout() []byte {
	return c.stdout
}

func (c *RunResult) Stderr() []byte {
	return c.stderr
}

func (c *RunResult) State() *ProcessState {
	return c.state
}

type Builder struct {
	ctx    context.Context
	name   string
	envMap map[string]string
	args   []string
}

// Returns new command builder, which can be runned via Run() method
func New(name string, arg ...string) Builder {
	return Builder{
		ctx:    context.Background(),
		name:   name,
		envMap: make(map[string]string, 0),
		args:   arg,
	}
}

// WithEnv returns new Builder with added environment variables for command
// Added variables override existing env values with same name
func (c Builder) WithEnv(envMap map[string]string) Builder {
	for key, value := range envMap {
		c.envMap[key] = value
	}
	return c
}

// WithContext returns new Builder with context, which will be applied to command execution
func (c Builder) WithContext(ctx context.Context) Builder {
	c.ctx = ctx
	return c
}

// envsList returns list of user-specified env variables according to exec.Cmd.Env structure
func (c Builder) envsList() []string {
	envsList := make([]string, 0, len(c.envMap))
	for key, value := range c.envMap {
		envsList = append(envsList, fmt.Sprintf("%s=%s", key, value))
	}
	return envsList
}

// Run executes a command and captures its output.
func (c Builder) Run() (*RunResult, error) {
	var stdout, stderr bytes.Buffer
	result, err := c.run(&stdout, &stderr)
	result.stdout = stdout.Bytes()
	result.stderr = stderr.Bytes()
	return result, err
}

// RunWithBackgroundChildren captures bounded text diagnostics without waiting
// for descendants to close their inherited stdout and stderr.
func (c Builder) RunWithBackgroundChildren() (*RunResult, error) {
	stdout, finishStdout := c.outputPipe()
	stderr, finishStderr := c.outputPipe()
	result, err := c.run(stdout, stderr)
	result.stdout = finishStdout()
	result.stderr = finishStderr()
	return result, err
}

func (c Builder) outputPipe() (io.Writer, func() []byte) {
	r, w, err := os.Pipe()
	if err != nil {
		logr.FromContextOrDiscard(c.ctx).Error(err, "Cannot capture subprocess output")
		return nil, func() []byte { return nil }
	}

	captured := make(chan []byte, 1)
	go func() {
		defer r.Close()
		// Stop at the end marker or 64 KiB, whichever comes first.
		data, _ := bufio.NewReaderSize(r, 64*1024).ReadSlice(0)
		captured <- bytes.TrimSuffix(data, []byte{0})
		// Keep the pipe writable for wal-prefetch without retaining its output.
		_, _ = io.Copy(io.Discard, r)
	}()

	return w, func() []byte {
		// Queue a NUL after the command's text so the reader collects pending
		// diagnostics even if a descendant keeps the pipe open.
		_, _ = w.Write([]byte{0})
		_ = w.Close()
		return <-captured
	}
}

func (c Builder) run(stdout, stderr io.Writer) (*RunResult, error) {
	logger := logr.FromContextOrDiscard(c.ctx).WithValues("entrypoint", c.name, "args", c.args)
	result := &RunResult{}
	cmd := exec.CommandContext(c.ctx, c.name, c.args...)
	cmd.Env = os.Environ()
	cmd.Env = append(cmd.Env, c.envsList()...)
	cmd.Stdout = stdout
	cmd.Stderr = stderr

	cmdExitSubscription, err := startAndSubscribe(cmd)
	if err != nil {
		return result, fmt.Errorf("subprocess cmd.Start() error: %w", err)
	}
	defer unsubscribeFromProcessExits(cmd.Process.Pid, cmdExitSubscription)
	logger = logger.WithValues("pid", cmd.Process.Pid)
	logger.V(1).Info("Starting subprocess")

	cmdWaitStatus, err := wait(logr.NewContext(c.ctx, logger), cmdExitSubscription)
	_ = cmd.Wait() // Release resources after the reaper collected the exit status.

	result.state = &ProcessState{
		pid:    cmd.Process.Pid,
		status: cmdWaitStatus,
	}

	logger.V(1).Info("Finished subprocess", "result", result.State().String())

	if err != nil {
		return result, fmt.Errorf("subprocess run error while waiting cmd %s: %w", cmd.ProcessState.String(), err)
	}

	if result.State().ExitCode() != 0 {
		return result, fmt.Errorf("subprocess run cmd result %s", result.State().String())
	}

	return result, nil
}

func wait(ctx context.Context, ch chan syscall.WaitStatus) (syscall.WaitStatus, error) {
	select {
	case status := <-ch:
		logr.FromContextOrDiscard(ctx).V(1).Info("Received notification on process finished")
		return status, nil
	case <-ctx.Done():
		return 0, fmt.Errorf("context deadline exceeded")
	}
}
