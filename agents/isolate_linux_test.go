package agents

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"
)

// If the app dies without stopping claude, claude is interrupted. The test
// runs itself again as the app and kills it.
func TestInterruptedWhenAppDies(t *testing.T) {
	const dirEnv = "AGENTS_TEST_APP_DIR"
	if dir := os.Getenv(dirEnv); dir != "" {
		// The shell stands in for claude.
		script := `trap 'echo interrupted > stopped; exit' INT; echo $$ > started; while :; do sleep 0.05; done`
		New(context.Background(), Config{Command: []string{"sh", "-c", script}, Dir: dir}, "hi", nil)
		return
	}
	dir := t.TempDir()
	app := exec.Command(os.Args[0], "-test.run=^TestInterruptedWhenAppDies$")
	app.Env = append(os.Environ(), dirEnv+"="+dir)
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	waitForFile := func(name string) string {
		t.Helper()
		for range 200 {
			if b, err := os.ReadFile(dir + "/" + name); err == nil && len(b) > 0 {
				return strings.TrimSpace(string(b))
			}
			time.Sleep(50 * time.Millisecond)
		}
		app.Process.Kill()
		t.Fatalf("no file %s", name)
		return ""
	}
	waitForFile("started")
	if err := app.Process.Signal(syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	app.Wait()
	waitForFile("stopped")
}
