# alkaid0-command-runner

从 [alkaid0](https://github.com/cxykevin/alkaid0) 抽出的命令执行核心：统一 API、虚拟桌面、跨平台沙盒、伪终端与终端缓冲。

代码来源于 alkaid0 的 `terminal/*` 与 `internal/shellutil`，对宿主配置、日志、技能目录的依赖已改为可注入钩子，因此可以独立成库，被 alkaid0 或其他宿主复用。

## 包结构

| 包 | 说明 |
|---|---|
| `runner`（仓库根） | 执行入口：`Command` / `CommandContext` 与 `Cmd`，命令是一条 shell 字符串 |
| `desktop` | 虚拟桌面：工作区、环境变量、shell；按需创建沙盒 |
| `sandbox` | 沙盒：全局只读 + 定向放开的访问策略、Linux 挂载 / Windows DACL 隔离、运行用户切换、挂载表 |
| `pty` | 伪终端封装（Linux / macOS / Windows 分别实现） |
| `buffer` | 终端输出缓冲与 ANSI 序列解析（颜色、光标、截断） |
| `pythonenv` | 全局 IPython 虚拟环境的创建、校验与依赖升级 |
| `logging` | 最小日志门面，可由宿主接管 |
| `internal/shellutil` | 按平台返回默认 shell |
| `internal/configutil` | 配置路径展开（`~`、环境变量） |

## 快速开始

```go
import (
	"fmt"
	"time"

	runner "github.com/cxykevin/alkaid0-command-runner"
	"github.com/cxykevin/alkaid0-command-runner/desktop"
)

// 1) 桌面不是必须的：不指定时使用进程级默认本地桌面
out, err := runner.Command("ls -la | wc -l").Output()
if err != nil {
	panic(err)
}
fmt.Printf("%s", out)

// 2) 需要自定义工作区/环境时，再实例化桌面并绑定
d, err := desktop.New(desktop.Options{Workspace: "/path/to/project"})
if err != nil {
	panic(err)
}
defer d.Close()

out, err = runner.Command("git status").WithDesktop(d).Output()
if err != nil {
	panic(err)
}

// 3) 工作目录、环境变量是命令参数；需要隔离时再传沙盒参数
cmd := runner.Command("make test")
cmd.Dir = "/path/to/project"
cmd.Env = []string{"CI=1"}
cmd.WithDesktop(d).
	WithSandbox(desktop.SandboxOptions{WritableDirs: []string{"/tmp/cache"}}).
	Timeout(5 * time.Minute)
if err := cmd.Run(); err != nil {
	panic(err)
}
```

## 设计

三类参数分开：

| 归属 | 参数 | 生命周期 |
|---|---|---|
| `desktop.Options` | Workspace / TmpDir / Env / Shell / ShellArgs | 桌面对象存活期间 |
| `runner.Cmd` | `WithDesktop` + 字段 Dir / Env / Stdin / Stdout / Stderr | 单条命令 |
| `desktop.SandboxOptions` | WritableDirs / TmpDir / RunAs / UserGroup | 单条命令，即用即走 |

- **桌面是可选的**：不调用 `WithDesktop` 时使用进程级默认本地桌面（继承进程环境、系统临时目录、平台默认 shell）；需要自定义工作区/环境/SHELL 时才实例化桌面。
- **桌面不绑定工作目录**：工作目录是命令参数 `Cmd.Dir`（空表示进程当前目录），因此同一个桌面可以在任意目录跑命令。
- **沙盒不预创建**：`Cmd.Start` 时按本次 `RunSpec` 调用 `Desktop.NewSandbox` 新建，`Wait` 结束后直接丢弃；桌面本身不持有沙盒实例，可并发使用。
- **只有一套沙盒实现**：不传 `WithSandbox` 时用 `sandbox.IsolationNone`（直接运行），传了用 `sandbox.IsolationOS`（文件系统访问策略生效）。
- **超时属于命令**：`Cmd.Timeout(d)` / `CommandContext` 控制，不属于沙盒参数。
- **虚拟桌面可替换**：`desktop.Desktop` 是接口；以后远程 / 容器桌面实现同一接口，`runner.Command(...).WithDesktop(d)` 调用方式不变。

## API

```go
func Command(line string) *Cmd
func CommandContext(ctx context.Context, line string) *Cmd

func (c *Cmd) WithDesktop(d desktop.Desktop) *Cmd
func (c *Cmd) WithSandbox(opts desktop.SandboxOptions) *Cmd
func (c *Cmd) Timeout(d time.Duration) *Cmd
func (c *Cmd) Run() error
func (c *Cmd) Start() error
func (c *Cmd) Wait() error
func (c *Cmd) Output() ([]byte, error)         // 非零退出返回 *ExitError，带 stderr
func (c *Cmd) CombinedOutput() ([]byte, error)
func (c *Cmd) Kill() error
func (c *Cmd) PID() int
func (c *Cmd) String() string
```

非零退出返回 `*runner.ExitError`（`Code`、`Stderr`），超时/取消失败返回 `context.DeadlineExceeded` / `context.Canceled`，均可用 `errors.Is` / `errors.As` 判断。

## 宿主接管点

库不假设宿主的存在，以下钩子由宿主按需设置：

```go
// 配置文件路径：其所在目录会被设为不可读写（其中的 venv 除外）
sandbox.ConfigPath = func() string { return "/home/me/.config/alkaid0/config.json" }

// 日志目录：整体不可读写
sandbox.LogDir = func() string { return "/home/me/.config/alkaid0/log" }

// 挂载表文件与新建目录的属主（配置了运行用户时）
sandbox.MountOwner = func() (string, string) { return "me", "me" }

// 日志出口；默认只把 Warn/Error 打到 stderr
logging.SetSink(func(level logging.Level, module, message string) { /* ... */ })
```

## 平台

- Linux：挂载命名空间隔离（需要 `unshare` 与相应权限）
- macOS：`sandbox-exec` 策略
- Windows：受限令牌 + DACL，内置 `sandbox/scripts/windows` 辅助实现

## 开发

```bash
go vet ./...
go test ./...
```

Linux 上部分沙盒测试会实际创建用户命名空间与挂载，需要相应内核/容器权限。

## License

GPL-3.0，见 [LICENSE](LICENSE)。
