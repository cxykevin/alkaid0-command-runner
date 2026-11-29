// Package desktop 提供命令运行所在的「虚拟桌面」。
//
// 桌面只描述「在哪里运行」：默认工作目录、工作区、环境变量与 shell；
// 它不持有任何沙盒实例。每条命令执行时按需创建沙盒（见 SandboxOptions），
// 命令结束后立即释放，因此同一个桌面可以被并发使用。
//
// 当前只有本地实现（Local）；远程 / 容器桌面实现同一个 Desktop 接口即可替换，
// 调用方代码不需要变化。
package desktop

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"github.com/cxykevin/alkaid0-command-runner/sandbox"
)

// SandboxOptions 单条命令的沙盒参数。
//
// 是否启用沙盒只看「有没有传入本结构体」：不传走 sandbox.IsolationNone，
// 传了走 sandbox.IsolationOS，没有第二套沙盒实现。
type SandboxOptions struct {
	// WritableDirs 额外允许读写的目录（命令目录、临时目录与工作区之外）。
	WritableDirs []string
	// TmpDir 沙盒临时目录；空表示沿用桌面 TmpDir。
	TmpDir string
	// RunAs 命令运行用户；空表示当前用户。
	RunAs string
	// UserGroup 命令运行用户组；空表示 RunAs 的主组。
	UserGroup string
}

// RunSpec 一次命令的运行位置与沙盒限制。
type RunSpec struct {
	// Dir 命令工作目录，已是绝对路径。
	Dir string
	// Env 完整的环境变量（已合并桌面默认值）。
	Env []string
	// Sandbox 非 nil 时启用沙盒（IsolationOS）；nil 表示不隔离。
	Sandbox *SandboxOptions
}

// Desktop 命令运行的虚拟桌面。
type Desktop interface {
	// Dir 返回默认工作目录。
	Dir() string
	// Workspace 返回工作区根目录（.alkaid0、git 仓库与挂载表的定位点）。
	Workspace() string
	// Shell 返回执行长字符串命令的 shell 与前置参数（例如 sh, ["-c"]）。
	Shell() (string, []string)
	// Env 返回基础环境变量。
	Env() []string
	// NewSandbox 按本次命令的 RunSpec 构造沙盒；命令结束后即可丢弃。
	NewSandbox(ctx context.Context, spec RunSpec) (*sandbox.Sandbox, error)
	// Close 释放桌面自身的资源。
	Close() error
}

// Options 本地桌面的参数。
type Options struct {
	// WorkDir 默认工作目录；空表示当前进程工作目录。
	WorkDir string
	// Workspace 工作区根目录；空表示与 WorkDir 相同。
	Workspace string
	// TmpDir 临时目录；空表示系统临时目录。
	TmpDir string
	// Env 基础环境变量；nil 表示继承当前进程环境。
	Env []string
	// Shell 执行命令的 shell；空表示平台默认（Unix sh，Windows cmd）。
	Shell string
	// ShellArgs shell 的前置参数；空时按 Shell 名称推断
	// （cmd → /C，powershell/pwsh → -Command，其它 → -c）。
	ShellArgs []string
}

// Local 本地桌面：命令直接在本机执行（是否隔离由沙盒参数决定）。
type Local struct {
	workDir   string
	workspace string
	tmpDir    string
	env       []string
	shell     string
	shellArgs []string

	mu     sync.Mutex
	closed bool
}

// New 创建本地桌面。
func New(opts Options) (*Local, error) {
	workDir := strings.TrimSpace(opts.WorkDir)
	if workDir == "" {
		cwd, err := os.Getwd()
		if err != nil {
			return nil, fmt.Errorf("desktop: 获取当前工作目录失败: %w", err)
		}
		workDir = cwd
	}
	workDir, err := filepath.Abs(workDir)
	if err != nil {
		return nil, fmt.Errorf("desktop: 解析工作目录失败: %w", err)
	}
	info, err := os.Stat(workDir)
	if err != nil {
		return nil, fmt.Errorf("desktop: 工作目录不可用 %q: %w", workDir, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("desktop: 工作目录不是目录: %s", workDir)
	}

	workspace := strings.TrimSpace(opts.Workspace)
	if workspace == "" {
		workspace = workDir
	}
	workspace, err = filepath.Abs(workspace)
	if err != nil {
		return nil, fmt.Errorf("desktop: 解析工作区失败: %w", err)
	}

	tmpDir := strings.TrimSpace(opts.TmpDir)
	if tmpDir == "" {
		tmpDir = os.TempDir()
	}
	tmpDir, err = filepath.Abs(tmpDir)
	if err != nil {
		return nil, fmt.Errorf("desktop: 解析临时目录失败: %w", err)
	}

	env := opts.Env
	if env == nil {
		env = os.Environ()
	}
	shell, shellArgs := resolveShell(opts.Shell, opts.ShellArgs)

	return &Local{
		workDir:   workDir,
		workspace: workspace,
		tmpDir:    tmpDir,
		env:       append([]string(nil), env...),
		shell:     shell,
		shellArgs: shellArgs,
	}, nil
}

// resolveShell 决定执行长字符串命令的 shell 与前置参数。
func resolveShell(name string, args []string) (string, []string) {
	name = strings.TrimSpace(name)
	if name == "" {
		if runtime.GOOS == "windows" {
			return "cmd", []string{"/C"}
		}
		return "sh", []string{"-c"}
	}
	if len(args) > 0 {
		return name, append([]string(nil), args...)
	}
	base := strings.ToLower(filepath.Base(name))
	switch {
	case strings.HasPrefix(base, "cmd"):
		return name, []string{"/C"}
	case base == "powershell" || base == "pwsh":
		return name, []string{"-Command"}
	default:
		return name, []string{"-c"}
	}
}

// Dir 返回默认工作目录。
func (l *Local) Dir() string { return l.workDir }

// Workspace 返回工作区根目录。
func (l *Local) Workspace() string { return l.workspace }

// Shell 返回 shell 与前置参数。
func (l *Local) Shell() (string, []string) {
	return l.shell, append([]string(nil), l.shellArgs...)
}

// Env 返回基础环境变量。
func (l *Local) Env() []string { return append([]string(nil), l.env...) }

// Close 标记桌面关闭；之后的 NewSandbox 会返回错误。
func (l *Local) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.closed = true
	return nil
}

func (l *Local) check() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return errors.New("desktop: 桌面已关闭")
	}
	return nil
}

// NewSandbox 按 RunSpec 构造本次命令使用的沙盒。
//
// 沙盒是即用即走的：这里每次都新建一个 sandbox.Sandbox，调用方在命令结束后
// 直接丢弃即可，不存在需要复用的实例。
func (l *Local) NewSandbox(ctx context.Context, spec RunSpec) (*sandbox.Sandbox, error) {
	if err := l.check(); err != nil {
		return nil, err
	}

	workDir := spec.Dir
	if workDir == "" {
		workDir = l.workDir
	}
	tmpDir := l.tmpDir
	env := spec.Env
	if env == nil {
		env = l.env
	}

	mode := sandbox.IsolationNone
	var writableDirs []string
	var userName, groupName string
	if spec.Sandbox != nil {
		mode = sandbox.IsolationOS
		writableDirs = spec.Sandbox.WritableDirs
		userName = spec.Sandbox.RunAs
		groupName = spec.Sandbox.UserGroup
		if spec.Sandbox.TmpDir != "" {
			tmpDir = spec.Sandbox.TmpDir
		}
	}

	return sandbox.New(sandbox.Config{
		WritableDirs:  writableDirs,
		TmpDir:        tmpDir,
		WorkDir:       workDir,
		Workspace:     l.workspace,
		Env:           env,
		Context:       ctx,
		IsolationMode: mode,
		User:          userName,
		UserGroup:     groupName,
	})
}
