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

type entryProcess struct {
	dir   string
	group []byte
}

func entrypoint(ctx context.Context, proc string) (*entryProcess, error) {
	group, err := os.ReadFile(filepath.Join(proc, "self/cgroup"))
	if err != nil || len(group) == 0 {
		return nil, status.Error(codes.FailedPrecondition, "cannot read agent cgroup")
	}
	entries, err := os.ReadDir(proc)
	if err != nil {
		return nil, status.Error(codes.FailedPrecondition, "cannot enumerate container processes")
	}
	var root string
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, status.FromContextError(err).Err()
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
			return nil, status.Error(codes.FailedPrecondition, "cannot inspect container processes")
		}
		if match {
			if root != "" {
				return nil, status.Error(codes.FailedPrecondition, "ambiguous container entrypoint")
			}
			root = dir
		}
	}
	if root == "" {
		return nil, status.Error(codes.FailedPrecondition, "cannot locate container entrypoint")
	}
	return &entryProcess{dir: root, group: group}, nil
}

func (e *entryProcess) check() error {
	if ok, err := isEntry(e.dir, e.group); err != nil || !ok {
		return status.Error(codes.FailedPrecondition, "container entrypoint changed")
	}
	return nil
}

// Keep only the platform locator fields. Other environment values may be secret.
func (e *entryProcess) environment() (map[string]string, error) {
	data, err := os.ReadFile(filepath.Join(e.dir, "environ"))
	if err != nil {
		return nil, status.Error(codes.FailedPrecondition, "cannot read container entrypoint environment")
	}
	defer clear(data)
	if err := e.check(); err != nil {
		return nil, err
	}
	env := make(map[string]string, 5)
	for item := range bytes.SplitSeq(data, []byte{0}) {
		key, value, ok := bytes.Cut(item, []byte{'='})
		if !ok {
			continue
		}
		switch string(key) {
		case "WORKSPACE_NAME", "ECP_APP_NAME", "SENSECORE_JOB_NAME", "ECP_JOB_NAME", "POD_NAME":
			env[string(key)] = string(value)
		}
	}
	return env, nil
}
