# alkaid0-command-runner

从 [alkaid0](https://github.com/cxykevin/alkaid0) 抽出的命令执行核心：伪终端、终端缓冲/颜色解析、跨平台沙盒策略与隔离、Python 虚拟环境管理。

代码来源于 alkaid0 的 `terminal/*` 与 `internal/shellutil`，对宿主配置、日志、技能目录的依赖已改为可注入钩子，因此可以独立成库，被 alkaid0 或其他宿主复用。

## 包结构

| 包 | 说明 |
|---|---|
| `sandbox` | 命令执行沙盒：全局只读 + 定向放开的访问策略、Linux 挂载 / Windows DACL 隔离、运行用户切换、挂载表 |
| `pty` | 伪终端封装（Linux / macOS / Windows 分别实现） |
| `buffer` | 终端输出缓冲与 ANSI 序列解析（颜色、光标、截断） |
| `pythonenv` | 全局 IPython 虚拟环境的创建、校验与依赖升级 |
| `internal/shellutil` | 按平台返回默认 shell |
| `internal/configutil` | 配置路径展开（`~`、环境变量） |
| `internal/logging` | 最小日志门面，可由宿主接管 |

## 安装

```bash
go get github.com/cxykevin/alkaid0-command-runner
```

## 快速开始

```go
package main

import (
	"os"
	"time"

	"github.com/cxykevin/alkaid0-command-runner/sandbox"
)

func main() {
	sb, err := sandbox.New(sandbox.Config{
		WorkDir:       "/path/to/project",
		Workspace:     "/path/to/project",
		IsolationMode: sandbox.IsolationOS,
		Timeout:       30 * time.Second,
	})
	if err != nil {
		panic(err)
	}

	cmd, err := sb.Execute("bash", "-lc", "ls -la")
	if err != nil {
		panic(err)
	}
	cmd.SetStdout(os.Stdout)
	cmd.SetStderr(os.Stderr)
	if err := cmd.Run(); err != nil {
		panic(err)
	}
}
```

沙盒的访问策略为「全盘只读 + 命中规则的目录才放开」：工作目录、临时目录、显式白名单、工作区 `.alkaid0/temp`、已挂载目标可写；`.alkaid0` 本身只能列出条目，`skills`/`images` 只读，配置目录与日志目录整体不可读写（venv 除外）。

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

- Linux：挂载命名空间隔离（需要 `unshare` 与相应权限），运行用户切换参考 `sandbox.Config.User` / `UserGroup`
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
