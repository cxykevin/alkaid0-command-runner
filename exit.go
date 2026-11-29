package runner

import (
	"errors"
	"fmt"
	"strings"
)

// ExitError 表示命令以非零状态退出。
type ExitError struct {
	// Code 进程退出码。
	Code int
	// Stderr 标准错误；仅在 Output 自动捕获 stderr 时填充。
	Stderr []byte
	// Err 底层错误（通常为 *exec.ExitError）。
	Err error
}

// maxStderrInMessage 限制错误信息中展示的 stderr 长度。
const maxStderrInMessage = 2000

// Error 实现 error。
func (e *ExitError) Error() string {
	msg := fmt.Sprintf("runner: exit status %d", e.Code)
	stderr := strings.TrimSpace(string(e.Stderr))
	if stderr == "" {
		return msg
	}
	runes := []rune(stderr)
	if len(runes) > maxStderrInMessage {
		stderr = string(runes[:maxStderrInMessage]) + "..."
	}
	return msg + ": " + stderr
}

// Unwrap 返回底层错误。
func (e *ExitError) Unwrap() error { return e.Err }

// exitCode 从底层错误提取退出码。
func exitCode(err error) (int, bool) {
	var coder interface{ ExitCode() int }
	if errors.As(err, &coder) {
		return coder.ExitCode(), true
	}
	return 0, false
}
