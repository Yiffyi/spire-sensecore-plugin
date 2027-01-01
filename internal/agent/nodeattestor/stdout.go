package nodeattestor

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"

	"golang.org/x/sys/unix"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// The runtime parent is outside the PID namespace (PPid 0). In a shared
// namespace PID 1 can be the pod sandbox and can adopt unrelated orphans.
func isEntry(dir string, group []byte) (bool, error) {
	cgroup, err := os.ReadFile(filepath.Join(dir, "cgroup"))
	if err != nil || !bytes.Equal(cgroup, group) {
		return false, err
	}
	info, err := os.ReadFile(filepath.Join(dir, "status"))
	if err != nil {
		return false, err
	}
	for line := range bytes.Lines(info) {
		if value, ok := bytes.CutPrefix(line, []byte("PPid:")); ok {
			return string(bytes.TrimSpace(value)) == "0", nil
		}
	}
	return false, errors.New("missing parent PID")
}

func entrypoint(ctx context.Context, proc string, group []byte) (string, error) {
	entries, err := os.ReadDir(proc)
	if err != nil {
		return "", status.Error(codes.FailedPrecondition, "cannot enumerate container processes")
	}
	var root string
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return "", status.FromContextError(err).Err()
		}
		if _, err := strconv.Atoi(entry.Name()); err != nil {
			continue
		}
		dir := filepath.Join(proc, entry.Name())
		match, err := isEntry(dir, group)
		if errors.Is(err, os.ErrNotExist) || errors.Is(err, unix.ESRCH) {
			continue // Process exited during enumeration.
		}
		if err != nil {
			return "", status.Error(codes.FailedPrecondition, "cannot inspect container processes")
		}
		if match {
			if root != "" {
				return "", status.Error(codes.FailedPrecondition, "ambiguous container entrypoint")
			}
			root = dir
		}
	}
	if root == "" {
		return "", status.Error(codes.FailedPrecondition, "cannot locate container entrypoint")
	}
	return root, nil
}

func writeRecord(ctx context.Context, proc, record string) error {
	group, err := os.ReadFile(filepath.Join(proc, "self/cgroup"))
	if err != nil || len(group) == 0 {
		return status.Error(codes.FailedPrecondition, "cannot read agent cgroup")
	}
	dir, err := entrypoint(ctx, proc, group)
	if err != nil {
		return err
	}

	// Pin the descriptor without opening arbitrary devices for writing.
	path, err := unix.Open(filepath.Join(dir, "fd/1"), unix.O_PATH|unix.O_CLOEXEC, 0)
	if err != nil {
		return status.Error(codes.FailedPrecondition, "cannot access container stdout")
	}
	defer unix.Close(path)
	var st unix.Stat_t
	if unix.Fstat(path, &st) != nil || st.Mode&unix.S_IFMT != unix.S_IFIFO {
		return status.Error(codes.FailedPrecondition, "container stdout must be a pipe")
	}
	if ok, err := isEntry(dir, group); err != nil || !ok {
		return status.Error(codes.FailedPrecondition, "container entrypoint changed")
	}

	// Reopen independently, leaving the application's descriptor flags alone.
	fd, err := unix.Open("/proc/self/fd/"+strconv.Itoa(path), unix.O_WRONLY|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return status.Error(codes.FailedPrecondition, "cannot open container stdout for writing")
	}
	defer unix.Close(fd)
	if err := ctx.Err(); err != nil {
		return status.FromContextError(err).Err()
	}
	// One write below PIPE_BUF keeps the record intact even with other writers.
	line := []byte("\n" + record + "\n")
	if n, err := unix.Write(fd, line); err != nil || n != len(line) {
		return status.Error(codes.Unavailable, "cannot write attestation record to container stdout")
	}
	return nil
}
