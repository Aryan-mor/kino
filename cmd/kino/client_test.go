package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Aryan-mor/kino/internal/panel"
)

const runMainEnv = "KINO_TEST_RUN_MAIN"

// TestMain lets a test start this program: the test binary becomes kino when the variable is set.
func TestMain(m *testing.M) {
	if os.Getenv(runMainEnv) != "" {
		main()
		return
	}
	os.Exit(m.Run())
}

func kino(t *testing.T, dir string, args ...string) *exec.Cmd {
	t.Helper()
	c := exec.CommandContext(t.Context(), os.Args[0], args...)
	c.Dir = dir
	c.Env = append(os.Environ(), runMainEnv+"=1", "APPDATA="+dir, "XDG_CONFIG_HOME="+dir, "HOME="+dir)
	return c
}

// An MCP client reads standard output, so one line of a log there breaks it. No service runs here.
func TestMCPWritesOnlyTheProtocol(t *testing.T) {
	dir := t.TempDir()
	c := kino(t, dir, "mcp")
	in, err := c.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := c.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	lines := bufio.NewScanner(out)
	answer := func(request string) string {
		t.Helper()
		if _, err := in.Write([]byte(request + "\n")); err != nil {
			t.Fatal(err)
		}
		if !lines.Scan() || !json.Valid(lines.Bytes()) {
			t.Fatalf("answered %q, %v", lines.Text(), lines.Err())
		}
		return lines.Text()
	}
	hello := answer(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}`)
	if !strings.Contains(hello, `"name":"kino"`) {
		t.Errorf("hello %s", hello)
	}
	if _, err := in.Write([]byte(`{"jsonrpc":"2.0","method":"notifications/initialized"}` + "\n")); err != nil {
		t.Fatal(err)
	}
	if got := answer(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"search_library","arguments":{}}}`); !strings.Contains(got, "kino mcp login") {
		t.Errorf("without a sign-in: %s", got)
	}
	in.Close()
	if lines.Scan() {
		t.Errorf("more output: %q", lines.Text())
	}
	if err := c.Wait(); err != nil {
		t.Errorf("ended with %v", err)
	}
	wantNoFiles(t, dir)
}

func TestCommandsLeaveTheLogOfTheServiceAlone(t *testing.T) {
	dir := t.TempDir()
	out, err := kino(t, dir, "users").CombinedOutput()
	if err == nil || !bytes.Contains(out, []byte("settings file")) {
		t.Errorf("without settings: %v, %s", err, out)
	}
	wantNoFiles(t, dir)
}

func wantNoFiles(t *testing.T, dir string) {
	t.Helper()
	if left, _ := filepath.Glob(filepath.Join(dir, "*")); len(left) > 0 {
		t.Errorf("the command left %v", left)
	}
}

func TestBotStatus(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	b := panel.LiveBot{Name: "one", OK: true, Counters: &panel.Counters{ReadBytes: 5, WaitUntilUnix: now.Unix() + 60}}
	if got := botStatusOf(b, now); got.WaitsUntil != "2023-11-14T22:14:20Z" || !got.Ready || got.ReadBytes != 5 {
		t.Errorf("waiting bot %+v", got)
	}
	if got := botStatusOf(b, now.Add(time.Hour)); got.WaitsUntil != "" {
		t.Errorf("the wait is over, got %+v", got)
	}
}
