package hprocess

import (
	"os"
	"os/exec"
	"testing"
)

const childVariable = "HPROCESS_TEST_CHILD"

func TestMain(m *testing.M) {
	if os.Getenv(childVariable) != "" {
		// the child lives until its input closes
		_, _ = os.Stdin.Read(make([]byte, 1))
		return
	}
	os.Exit(m.Run())
}

// An ended process is gone, also while someone holds a handle to it (Windows keeps it that long).
func TestAlive(t *testing.T) {
	command := exec.Command(os.Args[0])
	command.Env = append(os.Environ(), childVariable+"=1")
	input, err := command.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	pid := command.Process.Pid
	holder, err := os.FindProcess(pid)
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Release()
	if !Alive(int32(pid)) {
		t.Fatal("a running process reads as gone")
	}
	input.Close()
	if err := command.Wait(); err != nil {
		t.Fatal(err)
	}
	if Alive(int32(pid)) {
		t.Fatal("an ended process reads as running")
	}
}
