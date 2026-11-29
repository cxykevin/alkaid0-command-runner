// Package logging 提供命令执行层使用的最小日志门面。
//
// 库本身不绑定宿主的日志实现：默认只把 Warn/Error 写到 stderr，
// 宿主（例如 alkaid0）可以通过 SetSink 接管全部日志。
package logging

import (
	"fmt"
	"os"
	"sync"
)

// Level 日志级别。
type Level int

const (
	// LevelDebug 调试信息。
	LevelDebug Level = iota
	// LevelInfo 常规信息。
	LevelInfo
	// LevelWarn 警告。
	LevelWarn
	// LevelError 错误。
	LevelError
)

// String 返回级别名称。
func (l Level) String() string {
	switch l {
	case LevelDebug:
		return "debug"
	case LevelInfo:
		return "info"
	case LevelWarn:
		return "warn"
	case LevelError:
		return "error"
	default:
		return "unknown"
	}
}

// Sink 接收一条已格式化的日志记录。
type Sink func(level Level, module, message string)

var (
	sinkMu sync.RWMutex
	sink   Sink = defaultSink
)

// defaultSink 只输出 Warn/Error，避免库在宿主未接管日志时刷屏。
func defaultSink(level Level, module, message string) {
	if level < LevelWarn {
		return
	}
	fmt.Fprintf(os.Stderr, "[%s] %s: %s\n", level, module, message)
}

// SetSink 替换全局日志出口；传 nil 恢复默认（仅 Warn/Error 输出到 stderr）。
func SetSink(s Sink) {
	sinkMu.Lock()
	defer sinkMu.Unlock()
	if s == nil {
		sink = defaultSink
		return
	}
	sink = s
}

// Logger 带模块名的日志器。
type Logger struct {
	module string
}

// New 创建带模块名的日志器。
func New(module string) *Logger {
	return &Logger{module: module}
}

func (l *Logger) log(level Level, format string, args ...any) {
	message := format
	if len(args) > 0 {
		message = fmt.Sprintf(format, args...)
	}
	sinkMu.RLock()
	s := sink
	sinkMu.RUnlock()
	s(level, l.module, message)
}

// Debug 输出调试日志。
func (l *Logger) Debug(format string, args ...any) { l.log(LevelDebug, format, args...) }

// Info 输出信息日志。
func (l *Logger) Info(format string, args ...any) { l.log(LevelInfo, format, args...) }

// Warn 输出警告日志。
func (l *Logger) Warn(format string, args ...any) { l.log(LevelWarn, format, args...) }

// Error 输出错误日志。
func (l *Logger) Error(format string, args ...any) { l.log(LevelError, format, args...) }
