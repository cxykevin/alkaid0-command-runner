package runner_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	runner "github.com/cxykevin/alkaid0-command-runner"
	"github.com/cxykevin/alkaid0-command-runner/desktop"
	"github.com/cxykevin/alkaid0-command-runner/sandbox"
)

func newDesktop(t *testing.T) *desktop.Local {
	t.Helper()
	d, err := desktop.New(desktop.Options{WorkDir: t.TempDir()})
	if err != nil {
		t.Fatalf("desktop.New: %v", err)
	}
	t.Cleanup(func() { _ = d.Close() })
	return d
}

func requireUnix(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("该用例依赖 Unix shell")
	}
}

func TestOutput(t *testing.T) {
	requireUnix(t)
	d := newDesktop(t)

	out, err := runner.Command(d, "printf hello").Output()
	if err != nil {
		t.Fatalf("Output: %v", err)
	}
	if string(out) != "hello" {
		t.Fatalf("Output = %q, want %q", out, "hello")
	}
}

func TestShellPipeline(t *testing.T) {
	requireUnix(t)
	d := newDesktop(t)

	out, err := runner.Command(d, "printf 'a\nb\n' | wc -l").Output()
	if err != nil {
		t.Fatalf("Output: %v", err)
	}
	if got := strings.TrimSpace(string(out)); got != "2" {
		t.Fatalf("管道输出 = %q, want 2", got)
	}
}

func TestExitError(t *testing.T) {
	d := newDesktop(t)

	err := runner.Command(d, "exit 3").Run()
	var exitErr *runner.ExitError
	if !errors.As(err, &exitErr) {
		t.Fatalf("期望 *runner.ExitError，got %v", err)
	}
	if exitErr.Code != 3 {
		t.Fatalf("ExitCode = %d, want 3", exitErr.Code)
	}
}

func TestOutputCapturesStderr(t *testing.T) {
	requireUnix(t)
	d := newDesktop(t)

	out, err := runner.Command(d, "echo boom 1>&2; exit 1").Output()
	if len(out) != 0 {
		t.Fatalf("stdout = %q, want empty", out)
	}
	var exitErr *runner.ExitError
	if !errors.As(err, &exitErr) {
		t.Fatalf("期望 *runner.ExitError，got %v", err)
	}
	if !strings.Contains(string(exitErr.Stderr), "boom") {
		t.Fatalf("ExitError.Stderr = %q, want 包含 boom", exitErr.Stderr)
	}
}

func TestCombinedOutput(t *testing.T) {
	requireUnix(t)
	d := newDesktop(t)

	out, err := runner.Command(d, "echo out; echo err 1>&2").CombinedOutput()
	if err != nil {
		t.Fatalf("CombinedOutput: %v", err)
	}
	text := string(out)
	if !strings.Contains(text, "out") || !strings.Contains(text, "err") {
		t.Fatalf("CombinedOutput = %q, want 同时包含 out 与 err", text)
	}
}

func TestTimeout(t *testing.T) {
	requireUnix(t)
	d := newDesktop(t)

	err := runner.Command(d, "sleep 30").Timeout(200 * time.Millisecond).Run()
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want context.DeadlineExceeded", err)
	}
}

func TestContextCancel(t *testing.T) {
	requireUnix(t)
	d := newDesktop(t)

	ctx, cancel := context.WithCancel(context.Background())
	cmd := runner.CommandContext(ctx, d, "sleep 30")
	if err := cmd.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	cancel()

	if err := cmd.Wait(); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

func TestDir(t *testing.T) {
	requireUnix(t)
	d := newDesktop(t)

	sub := filepath.Join(d.Dir(), "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}

	cmd := runner.Command(d, "pwd")
	cmd.Dir = "sub"
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("Output: %v", err)
	}
	want, _ := filepath.EvalSymlinks(sub)
	got, _ := filepath.EvalSymlinks(strings.TrimSpace(string(out)))
	if got != want {
		t.Fatalf("pwd = %q, want %q", got, want)
	}
}

func TestDirNotFound(t *testing.T) {
	d := newDesktop(t)
	cmd := runner.Command(d, "true")
	cmd.Dir = "no-such-dir"
	err := cmd.Run()
	if err == nil {
		t.Fatal("期望目录不存在时报错")
	}
}

func TestEnv(t *testing.T) {
	requireUnix(t)
	d := newDesktop(t)

	cmd := runner.Command(d, `printf %s "$RUNNER_TEST_VAR"`)
	cmd.Env = []string{"RUNNER_TEST_VAR=ok"}
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("Output: %v", err)
	}
	if string(out) != "ok" {
		t.Fatalf("输出 = %q, want ok", out)
	}
}

func TestStartWaitKill(t *testing.T) {
	requireUnix(t)
	d := newDesktop(t)

	cmd := runner.Command(d, "sleep 30")
	if err := cmd.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if cmd.PID() == 0 {
		t.Fatal("PID = 0, want 非 0")
	}
	if err := cmd.Kill(); err != nil {
		t.Fatalf("Kill: %v", err)
	}
	if err := cmd.Wait(); err == nil {
		t.Fatal("Kill 后 Wait 应返回错误")
	}
}

func TestClosedDesktop(t *testing.T) {
	d := newDesktop(t)
	if err := d.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if err := runner.Command(d, "true").Run(); err == nil {
		t.Fatal("桌面关闭后执行应失败")
	}
}

func TestSandboxEnablesIsolation(t *testing.T) {
	requireUnix(t)
	if !sandbox.IsSandboxSupported() {
		t.Skip("当前环境不支持沙盒")
	}
	d := newDesktop(t)

	target := filepath.Join(string(filepath.Separator), "alkaid0-command-runner-denied")
	_ = os.Remove(target)

	err := runner.Command(d, "echo x > "+target).
		WithSandbox(desktop.SandboxOptions{}).
		Run()
	var exitErr *runner.ExitError
	if !errors.As(err, &exitErr) {
		t.Fatalf("期望沙盒拒绝写入（非零退出），got %v", err)
	}
	if _, statErr := os.Stat(target); statErr == nil {
		_ = os.Remove(target)
		t.Fatal("沙盒外路径不应被写入")
	}
}
