package nodeattestor

import (
	"context"
	"path/filepath"
	"strconv"

	"golang.org/x/sys/unix"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func writeRecord(ctx context.Context, proc, record string) error {
	entry, err := entrypoint(ctx, proc)
	if err != nil {
		return err
	}

	// Pin the descriptor without opening arbitrary devices for writing.
	path, err := unix.Open(filepath.Join(entry.dir, "fd/1"), unix.O_PATH|unix.O_CLOEXEC, 0)
	if err != nil {
		return status.Error(codes.FailedPrecondition, "cannot access container stdout")
	}
	defer unix.Close(path)
	var st unix.Stat_t
	if unix.Fstat(path, &st) != nil || st.Mode&unix.S_IFMT != unix.S_IFIFO {
		return status.Error(codes.FailedPrecondition, "container stdout must be a pipe")
	}
	if err := entry.check(); err != nil {
		return err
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
