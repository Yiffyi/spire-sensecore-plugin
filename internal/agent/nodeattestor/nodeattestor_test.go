package nodeattestor

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/spiffe/spire-plugin-sdk/pluginsdk"
	"github.com/spiffe/spire-plugin-sdk/plugintest"
	nodeattestorv1 "github.com/spiffe/spire-plugin-sdk/proto/spire/plugin/agent/nodeattestor/v1"
	configv1 "github.com/spiffe/spire-plugin-sdk/proto/spire/service/common/config/v1"
	"golang.org/x/sys/unix"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/yiffyi/spire-sensecore-plugin/internal/protocol"
)

// Model the PID namespace in a private directory. Only the selected process's
// stdout points into real procfs, always at a pipe owned by this test.
func process(t *testing.T, proc, pid, group, parent, stdout string) {
	t.Helper()
	dir := filepath.Join(proc, pid)
	if err := os.MkdirAll(filepath.Join(dir, "fd"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "cgroup"), []byte("0::/"+group+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "status"), []byte("PPid:\t"+parent+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if stdout != "" {
		if err := os.Symlink(stdout, filepath.Join(dir, "fd/1")); err != nil {
			t.Fatal(err)
		}
	}
}

func TestAidAttestation(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	// A terminal can have a different environment from the container entrypoint.
	t.Setenv("SENSECORE_JOB_NAME", "terminal-job")

	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	defer writer.Close()
	child := exec.CommandContext(ctx, "cat")
	child.Stdout = writer
	stdin, err := child.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	defer child.Wait()
	defer stdin.Close()
	proc := t.TempDir()
	process(t, proc, "1", "sandbox", "0", "")
	process(t, proc, "3", "target", "0", "/proc/"+strconv.Itoa(child.Process.Pid)+"/fd/1")
	process(t, proc, "7", "target", "1", "") // Adopted by the sandbox.
	process(t, proc, "self", "target", "7", "")
	setEnv := func(pid, data string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(proc, pid, "environ"), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	setEnv("1", "SENSECORE_JOB_NAME=sandbox\x00")
	const env = "WORKSPACE_NAME=workspace\x00ECP_APP_NAME=app\x00POD_NAME=replica\x00"
	setEnv("3", env)

	plugin := &Plugin{procDir: proc}
	client := new(nodeattestorv1.NodeAttestorPluginClient)
	config := new(configv1.ConfigServiceClient)
	plugintest.ServeInBackground(t, plugintest.Config{
		PluginServer:   nodeattestorv1.NodeAttestorPluginServer(plugin),
		PluginClient:   client,
		ServiceServers: []pluginsdk.ServiceServer{configv1.ConfigServiceServer(plugin)},
		ServiceClients: []pluginsdk.ServiceClient{config},
	})

	configure := func(hcl string) error {
		_, err := config.Configure(ctx, &configv1.ConfigureRequest{
			CoreConfiguration: &configv1.CoreConfiguration{TrustDomain: "example.org"},
			ConfigFormat:      configv1.ConfigFormat_CONFIG_FORMAT_HCL,
			Configuration:     hcl,
		})
		return err
	}
	if err := configure(`container = "train"`); err != nil {
		t.Fatal(err)
	}
	if err := configure(`platform = "acp"`); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("ACP without task must not default to the CCI app, got %v", err)
	}

	attest := func(want protocol.Hint, challenge []byte) error {
		t.Helper()
		stream, err := client.AidAttestation(ctx)
		if err != nil {
			t.Fatal(err)
		}
		payload, err := stream.Recv()
		if err != nil {
			t.Fatal(err)
		}
		got, err := protocol.ParseHint(payload.GetPayload())
		if err != nil || got != want {
			t.Fatalf("got locator %+v, want %+v: %v", got, want, err)
		}
		if err := stream.Send(&nodeattestorv1.Challenge{Challenge: challenge}); err != nil {
			t.Fatal(err)
		}
		response, err := stream.Recv()
		if err == nil && !bytes.Equal(response.GetChallengeResponse(), challenge) {
			t.Fatal("wrong challenge response")
		}
		return err
	}

	hint := protocol.Hint{Platform: "cci", Workspace: "workspace", Task: "app", Instance: "replica", Container: "train"}
	if err := attest(hint, []byte("bad\nchallenge")); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("malformed challenge returned %v", err)
	}
	challenge := protocol.NewChallenge()
	if err := attest(hint, challenge); err != nil {
		t.Fatal(err)
	}
	if err := reader.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 4096)
	n, err := reader.Read(buf)
	record, _ := protocol.Record(challenge)
	if err != nil || string(buf[:n]) != "\n"+record+"\n" {
		t.Fatalf("expected exactly one delimited record in the container pipe, got %d bytes, %v", n, err)
	}

	setEnv("3", "WORKSPACE_NAME=team\x00POD_NAME=worker\x00SENSECORE_JOB_NAME=platform-job\x00ECP_JOB_NAME=legacy-job\x00")
	if err := configure(""); err != nil {
		t.Fatal(err)
	}
	hint = protocol.Hint{Platform: "acp", Workspace: "team", Task: "platform-job", Instance: "worker"}
	if err := attest(hint, protocol.NewChallenge()); err != nil {
		t.Fatal(err)
	}
	if err := configure(`platform = "cci"`); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("CCI without app must not default to the ACP job, got %v", err)
	}

	hostname, err := os.Hostname()
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"SENSECORE_JOB_NAME", "ECP_JOB_NAME"} {
		setEnv("3", key+"=training-job\x00ECP_APP_NAME=\x00")
		if err := configure(`workspace = "team"`); err != nil {
			t.Fatalf("infer ACP from %s: %v", key, err)
		}
		if err := attest(protocol.Hint{Platform: "acp", Workspace: "team", Task: "training-job", Instance: hostname}, challenge); err != nil {
			t.Fatal(err)
		}
	}
	setEnv("3", "SENSECORE_JOB_NAME=\x00ECP_JOB_NAME=\x00")
	if err := configure(`workspace = "team" task = "job"`); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("missing platform returned %v", err)
	}

	process(t, proc, "4", "target", "0", "")
	if err := configure(`platform = "acp" workspace = "team"`); status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("ambiguous environment source returned %v", err)
	}
	if err := configure(`platform = "acp"
		workspace = "other"
		task = "job"
		instance = "worker"`); err != nil {
		t.Fatal(err)
	}
	hint = protocol.Hint{Platform: "acp", Workspace: "other", Task: "job", Instance: "worker"}
	if err := attest(hint, protocol.NewChallenge()); status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("ambiguous entrypoint returned %v", err)
	}
}

func TestRejectRedirectedStdout(t *testing.T) {
	proc := t.TempDir()
	process(t, proc, "self", "target", "1", "")
	process(t, proc, "1", "target", "0", "")
	if err := os.WriteFile(filepath.Join(proc, "1/fd/1"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	record, _ := protocol.Record(protocol.NewChallenge())
	if err := writeRecord(t.Context(), proc, record); status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("stdout redirected to file returned %v", err)
	}
}

func TestFullContainerPipe(t *testing.T) {
	fds := make([]int, 2)
	if err := unix.Pipe2(fds, unix.O_NONBLOCK|unix.O_CLOEXEC); err != nil {
		t.Fatal(err)
	}
	defer unix.Close(fds[0])
	defer unix.Close(fds[1])
	buf := make([]byte, 4096)
	for {
		_, err := unix.Write(fds[1], buf)
		if errors.Is(err, unix.EAGAIN) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	proc := t.TempDir()
	process(t, proc, "self", "target", "1", "")
	process(t, proc, "1", "target", "0", "/proc/self/fd/"+strconv.Itoa(fds[1]))
	record, _ := protocol.Record(protocol.NewChallenge())
	result := make(chan error, 1)
	go func() { result <- writeRecord(t.Context(), proc, record) }()
	select {
	case err := <-result:
		if status.Code(err) != codes.Unavailable {
			t.Fatalf("full pipe returned %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("write blocked on a full pipe")
	}
}
