package selfrestart

import (
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"testing"
	"time"
)

func TestMode(t *testing.T) {
	t.Setenv("INVOCATION_ID", "")
	t.Setenv(EnvMode, "exit")
	if Mode() != ModeExit {
		t.Fatal("CODEWAY_RESTART_MODE=exit must force exit mode")
	}
	t.Setenv(EnvMode, "respawn")
	if Mode() != ModeRespawn {
		t.Fatal("CODEWAY_RESTART_MODE=respawn must force respawn mode")
	}
	t.Setenv(EnvMode, "")
	t.Setenv("INVOCATION_ID", "abc")
	if Mode() != ModeExit {
		t.Fatal("systemd units are restarted by systemd: exit mode expected")
	}
}

func TestArgsAddsNoOpenOnlyForDesktop(t *testing.T) {
	if got := Args([]string{"desktop"}); !reflect.DeepEqual(got, []string{"desktop", "--no-open"}) {
		t.Fatalf("got %v", got)
	}
	if got := Args([]string{"desktop", "--no-open"}); !reflect.DeepEqual(got, []string{"desktop", "--no-open"}) {
		t.Fatalf("must not duplicate: %v", got)
	}
	if got := Args([]string{"serve", "--port", "3847"}); !reflect.DeepEqual(got, []string{"serve", "--port", "3847"}) {
		t.Fatalf("serve args must stay intact: %v", got)
	}
}

func TestPortsRoundTrip(t *testing.T) {
	if got := joinPorts([]int{3847, 0, 3848}); got != "3847,3848" {
		t.Fatalf("got %q", got)
	}
	if got := parsePorts("3847, x ,3848,70000"); !reflect.DeepEqual(got, []int{3847, 3848}) {
		t.Fatalf("got %v", got)
	}
}

func TestWaitIfRestartedBlocksUntilPortIsFree(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	t.Setenv(EnvPorts, strconv.Itoa(port))

	done := make(chan struct{})
	go func() {
		WaitIfRestarted()
		close(done)
	}()

	select {
	case <-done:
		t.Fatal("returned while the port was still in use")
	case <-time.After(400 * time.Millisecond):
	}
	_ = l.Close()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("did not return after the port was released")
	}
	if os.Getenv(EnvPorts) != "" {
		t.Fatal("env var must be removed after waiting")
	}
}

func TestWaitIfRestartedNoopWithoutEnv(t *testing.T) {
	t.Setenv(EnvPorts, "")
	done := make(chan struct{})
	go func() { WaitIfRestarted(); close(done) }()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("must be a no-op when not restarted")
	}
}

// TestHelperProcess is executed by TestSpawnStartsDetachedChild as the "new" process.
func TestHelperProcess(t *testing.T) {
	out := os.Getenv("SELFRESTART_HELPER_OUT")
	if out == "" {
		t.Skip("helper only")
	}
	_ = os.WriteFile(out, []byte(os.Getenv(EnvPorts)), 0o600)
}

func TestSpawnStartsDetachedChild(t *testing.T) {
	out := filepath.Join(t.TempDir(), "child.txt")
	env := append(os.Environ(), "SELFRESTART_HELPER_OUT="+out, EnvPorts+"=3847,3848")
	if err := spawn(os.Args[0], []string{"-test.run=^TestHelperProcess$"}, env); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if b, err := os.ReadFile(out); err == nil {
			if string(b) != "3847,3848" {
				t.Fatalf("child did not receive the ports: %q", b)
			}
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("child process did not run")
}
