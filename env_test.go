package runner

import (
	"reflect"
	"strings"
	"testing"
)

// TestMergeEnv 迁移自 alkaid0 tools/tools/run（python_test.go）：
// 命令级 Env 覆盖桌面基础环境中的同名变量，其余变量保持原顺序。
func TestMergeEnv(t *testing.T) {
	base := []string{"A=1", "B=2", "C=3"}
	overlay := []string{"B=20", "D=4"}

	result := mergeEnv(base, overlay)

	expected := map[string]string{
		"A": "1",
		"B": "20", // 被覆盖
		"C": "3",
		"D": "4",
	}
	if len(result) != len(expected) {
		t.Fatalf("expected %d entries, got %d: %v", len(expected), len(result), result)
	}

	resultMap := make(map[string]string, len(result))
	for _, pair := range result {
		key, value, ok := strings.Cut(pair, "=")
		if !ok {
			t.Fatalf("环境变量缺少 =: %q", pair)
		}
		resultMap[key] = value
	}
	for key, value := range expected {
		if resultMap[key] != value {
			t.Errorf("key %s: expected %s, got %s", key, value, resultMap[key])
		}
	}
}

// TestMergeEnvNoOverlay 没有命令级变量时复制基础环境，且不修改入参。
func TestMergeEnvNoOverlay(t *testing.T) {
	base := []string{"A=1", "B=2"}
	result := mergeEnv(base, nil)

	if !reflect.DeepEqual(result, base) {
		t.Fatalf("result = %v, want %v", result, base)
	}
	result[0] = "A=changed"
	if base[0] != "A=1" {
		t.Fatal("mergeEnv 不应修改基础环境切片")
	}
}

// TestMergeEnvDuplicateOverrides 同名变量按覆盖顺序后者生效。
func TestMergeEnvDuplicateOverrides(t *testing.T) {
	result := mergeEnv([]string{"A=1", "B=2"}, []string{"A=10", "A=11"})
	got := map[string]string{}
	for _, pair := range result {
		key, value, _ := strings.Cut(pair, "=")
		got[key] = value
	}
	if got["A"] != "11" {
		t.Fatalf("A = %q, want 11", got["A"])
	}
	if got["B"] != "2" {
		t.Fatalf("B = %q, want 2", got["B"])
	}
}
