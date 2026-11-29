package runner_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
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
	d, err := desktop.New(desktop.Options{})
	if err != nil {
		t.Fatalf("desktop.New: %v", err)
	}
	t.Cleanup(func() { _ = d.Close() })
	return d
}

func command(d desktop.Desktop, line string) *runner.Cmd {
	return runner.Command(line).WithDesktop(d)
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

	out, err := command(d, "printf hello").Output()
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

	out, err := command(d, "printf 'a\nb\n' | wc -l").Output()
	if err != nil {
		t.Fatalf("Output: %v", err)
	}
	if got := strings.TrimSpace(string(out)); got != "2" {
		t.Fatalf("管道输出 = %q, want 2", got)
	}
}

func TestExitError(t *testing.T) {
	d := newDesktop(t)

	err := command(d, "exit 3").Run()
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

	out, err := command(d, "echo boom 1>&2; exit 1").Output()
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

	out, err := command(d, "echo out; echo err 1>&2").CombinedOutput()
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

	err := command(d, "sleep 30").Timeout(200 * time.Millisecond).Run()
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want context.DeadlineExceeded", err)
	}
}

func TestContextCancel(t *testing.T) {
	requireUnix(t)
	d := newDesktop(t)

	ctx, cancel := context.WithCancel(context.Background())
	cmd := runner.CommandContext(ctx, "sleep 30").WithDesktop(d)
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

	sub := filepath.Join(t.TempDir(), "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}

	cmd := command(d, "pwd")
	cmd.Dir = sub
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
	cmd := command(d, "true")
	cmd.Dir = filepath.Join(t.TempDir(), "no-such-dir")
	if err := cmd.Run(); err == nil {
		t.Fatal("期望目录不存在时报错")
	}
}

func TestEnv(t *testing.T) {
	requireUnix(t)
	d := newDesktop(t)

	cmd := command(d, `printf %s "$RUNNER_TEST_VAR"`)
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

	cmd := command(d, "sleep 30")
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

func TestDefaultDesktop(t *testing.T) {
	requireUnix(t)

	out, err := runner.Command("printf default").Output()
	if err != nil {
		t.Fatalf("未指定桌面时应使用默认桌面: %v", err)
	}
	if string(out) != "default" {
		t.Fatalf("Output = %q, want default", out)
	}
}

func TestClosedDesktop(t *testing.T) {
	d := newDesktop(t)
	if err := d.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if err := command(d, "true").Run(); err == nil {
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

	err := command(d, "echo x > "+target).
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

// TestOutputReturnsWhenDescendantHoldsPipe 回归（迁移自 alkaid0 tools/tools/run）：
// 命令主进程已退出、后代进程仍持有输出管道时，Output 必须在上限内返回，
// 而不是永远等不到 EOF。
func TestOutputReturnsWhenDescendantHoldsPipe(t *testing.T) {
	requireUnix(t)
	const linger = "31415"
	t.Cleanup(func() { _ = exec.Command("pkill", "-f", "sleep "+linger).Run() })

	d := newDesktop(t)
	cmd := command(d, "sleep "+linger+" &")
	cmd.Stdout = &bytes.Buffer{}

	done := make(chan error, 1)
	go func() { done <- cmd.Run() }()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
	case <-time.After(5 * time.Second):
		_ = cmd.Kill()
		t.Fatal("命令已退出但后代仍持有输出管道时未返回")
	}
}
