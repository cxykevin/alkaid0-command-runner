// Package runner 在虚拟桌面上执行 shell 命令。
//
// 用法与 os/exec 一致：Command 先用一条完整的 shell 字符串构造命令，
// 桌面不是必须的——不调用 WithDesktop 时使用进程级默认本地桌面。
// 命令由桌面的 shell（Unix 默认 sh -c，Windows 默认 cmd /C）解释，
// 不做参数拆分。
//
// 每条命令在启动时按需创建沙盒，命令结束后即丢弃：
// 不传 WithSandbox 走 sandbox.IsolationNone，传了走 sandbox.IsolationOS。
package runner

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/cxykevin/alkaid0-command-runner/desktop"
	"github.com/cxykevin/alkaid0-command-runner/sandbox"
)

// Cmd 一次命令执行。
//
// 字段与 os/exec.Cmd 对应：Stdin/Stdout/Stderr/Dir/Env 在 Start 之前设置。
type Cmd struct {
	// Stdin 标准输入；nil 表示无输入。
	Stdin io.Reader
	// Stdout 标准输出；nil 表示丢弃（Output/CombinedOutput 会接管）。
	Stdout io.Writer
	// Stderr 标准错误；nil 表示丢弃（Output 会在 ExitError 里带回）。
	Stderr io.Writer
	// Dir 命令工作目录；空表示进程当前目录，相对路径按进程当前目录解析。
	Dir string
	// Env 追加或覆盖的环境变量（KEY=VALUE），桌面基础环境在前。
	Env []string

	desk        desktop.Desktop
	line        string
	ctx         context.Context
	timeout     time.Duration
	sandboxOpts *desktop.SandboxOptions

	mu       sync.Mutex
	proc     *sandbox.Command
	runCtx   context.Context
	cancel   context.CancelFunc
	started  bool
	finished bool
}

// defaultDesktop 返回进程级默认桌面（未调用 WithDesktop 时使用）。
// 默认桌面与进程同生命周期，不会被命令关闭。
var defaultDesktop = sync.OnceValue(func() *desktop.Local {
	d, err := desktop.New(desktop.Options{})
	if err != nil {
		return nil
	}
	return d
})

// Command 创建一条待执行命令。
//
// 未调用 WithDesktop 时使用默认本地桌面。
func Command(line string) *Cmd {
	return &Cmd{line: line, ctx: context.Background()}
}

// CommandContext 与 Command 相同，但执行受 ctx 控制。
func CommandContext(ctx context.Context, line string) *Cmd {
	if ctx == nil {
		ctx = context.Background()
	}
	return &Cmd{line: line, ctx: ctx}
}

// WithDesktop 指定命令运行的虚拟桌面；不指定时使用默认本地桌面。
func (c *Cmd) WithDesktop(d desktop.Desktop) *Cmd {
	c.desk = d
	return c
}

// WithSandbox 指定本命令的沙盒参数。
//
// 调用本方法即启用沙盒（IsolationOS）；不调用则命令直接在桌面上执行
// （IsolationNone）。沙盒只对本次命令生效，命令结束即释放。
func (c *Cmd) WithSandbox(opts desktop.SandboxOptions) *Cmd {
	c.sandboxOpts = &opts
	return c
}

// Timeout 设置命令超时。超时后 Run/Wait 返回 context.DeadlineExceeded。
func (c *Cmd) Timeout(d time.Duration) *Cmd {
	c.timeout = d
	return c
}

// String 返回命令的 shell 字符串。
func (c *Cmd) String() string { return c.line }

// Start 启动命令。
func (c *Cmd) Start() error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.started {
		return errors.New("runner: 命令已经启动")
	}
	if c.finished {
		return errors.New("runner: 命令已经结束")
	}

	desk := c.desk
	if desk == nil {
		desk = defaultDesktop()
		if desk == nil {
			return errors.New("runner: 无法创建默认虚拟桌面")
		}
	}

	dir, err := c.resolveDir()
	if err != nil {
		return err
	}
	env := mergeEnv(desk.Env(), c.Env)

	runCtx := c.ctx
	if runCtx == nil {
		runCtx = context.Background()
	}
	if c.timeout > 0 {
		runCtx, c.cancel = context.WithTimeout(runCtx, c.timeout)
	}

	sb, err := desk.NewSandbox(runCtx, desktop.RunSpec{
		Dir:     dir,
		Env:     env,
		Sandbox: c.sandboxOpts,
	})
	if err != nil {
		c.releaseCtx()
		return err
	}

	shell, shellArgs := desk.Shell()
	argv := append(append([]string(nil), shellArgs...), c.line)
	proc, err := sb.Execute(shell, argv...)
	if err != nil {
		c.releaseCtx()
		return err
	}
	if c.Stdin != nil {
		proc.SetStdin(c.Stdin)
	}
	if c.Stdout != nil {
		proc.SetStdout(c.Stdout)
	}
	if c.Stderr != nil {
		proc.SetStderr(c.Stderr)
	}
	if err := proc.Start(); err != nil {
		c.releaseCtx()
		return err
	}

	c.proc = proc
	c.runCtx = runCtx
	c.started = true
	return nil
}

// Wait 等待命令结束。
func (c *Cmd) Wait() error {
	c.mu.Lock()
	if !c.started {
		c.mu.Unlock()
		return errors.New("runner: 命令尚未启动")
	}
	if c.finished {
		c.mu.Unlock()
		return errors.New("runner: 命令已经结束")
	}
	proc := c.proc
	runCtx := c.runCtx
	c.mu.Unlock()

	waitErr := proc.Wait()

	c.mu.Lock()
	c.finished = true
	c.proc = nil
	c.releaseCtx()
	c.mu.Unlock()

	// 超时/取消优先：调用方需要能 errors.Is(err, context.DeadlineExceeded)。
	if runCtx != nil {
		if ctxErr := runCtx.Err(); ctxErr != nil && waitErr != nil {
			return ctxErr
		}
	}
	if waitErr != nil {
		if code, ok := exitCode(waitErr); ok {
			return &ExitError{Code: code, Err: waitErr}
		}
		return waitErr
	}
	return nil
}

// Run 启动命令并等待结束。
func (c *Cmd) Run() error {
	if err := c.Start(); err != nil {
		return err
	}
	return c.Wait()
}

// Output 运行命令并返回标准输出。
//
// Stdout 已设置时返回错误；Stderr 未设置时，非零退出的 stderr 会放进
// ExitError.Stderr。
func (c *Cmd) Output() ([]byte, error) {
	if c.Stdout != nil {
		return nil, errors.New("runner: Stdout 已设置")
	}
	var stdout bytes.Buffer
	c.Stdout = &stdout

	captureStderr := c.Stderr == nil
	var stderr bytes.Buffer
	if captureStderr {
		c.Stderr = &stderr
	}

	err := c.Run()
	if captureStderr {
		c.Stderr = nil
	}
	if err != nil {
		var exitErr *ExitError
		if errors.As(err, &exitErr) && len(exitErr.Stderr) == 0 {
			exitErr.Stderr = stderr.Bytes()
		}
		return stdout.Bytes(), err
	}
	return stdout.Bytes(), nil
}

// CombinedOutput 运行命令并返回标准输出与标准错误合并后的内容。
func (c *Cmd) CombinedOutput() ([]byte, error) {
	if c.Stdout != nil {
		return nil, errors.New("runner: Stdout 已设置")
	}
	if c.Stderr != nil {
		return nil, errors.New("runner: Stderr 已设置")
	}
	var combined bytes.Buffer
	c.Stdout = &combined
	c.Stderr = &combined
	err := c.Run()
	c.Stdout = nil
	c.Stderr = nil
	return combined.Bytes(), err
}

// Kill 终止正在运行的命令。
func (c *Cmd) Kill() error {
	c.mu.Lock()
	proc := c.proc
	c.mu.Unlock()
	if proc == nil {
		return errors.New("runner: 命令尚未启动或已经结束")
	}
	return proc.Kill()
}

// PID 返回命令进程 ID；未启动或已结束时返回 0。
func (c *Cmd) PID() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.proc == nil {
		return 0
	}
	return c.proc.PID()
}

// resolveDir 解析命令实际工作目录；空目录交给沙盒回退到进程当前目录。
func (c *Cmd) resolveDir() (string, error) {
	dir := strings.TrimSpace(c.Dir)
	if dir == "" {
		return "", nil
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return "", fmt.Errorf("runner: 解析工作目录失败 %q: %w", c.Dir, err)
	}
	info, err := os.Stat(dir)
	if err != nil {
		return "", fmt.Errorf("runner: 工作目录不可用 %q: %w", dir, err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("runner: 工作目录不是目录: %s", dir)
	}
	return dir, nil
}

func (c *Cmd) releaseCtx() {
	if c.cancel != nil {
		c.cancel()
		c.cancel = nil
	}
}

// mergeEnv 用 override 覆盖 base 中的同名变量（保持原有顺序，新变量追加在后）。
func mergeEnv(base, override []string) []string {
	if len(override) == 0 {
		return append([]string(nil), base...)
	}
	overridden := make(map[string]struct{}, len(override))
	for _, kv := range override {
		if key, _, ok := strings.Cut(kv, "="); ok {
			overridden[key] = struct{}{}
		}
	}
	out := make([]string, 0, len(base)+len(override))
	for _, kv := range base {
		if key, _, ok := strings.Cut(kv, "="); ok {
			if _, drop := overridden[key]; drop {
				continue
			}
		}
		out = append(out, kv)
	}
	return append(out, override...)
}
