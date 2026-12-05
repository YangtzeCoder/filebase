package model

import (
	"errors"
	"reflect"
	"testing"
)

// 测试转义点号路径的设置与读取。
func TestSetAndGetPathWithEscapedKey(t *testing.T) {
	root := NewOrderedObject()
	if err := root.SetPath(`meta\.data.status`, String("ready")); err != nil {
		t.Fatal(err)
	}

	got, ok, err := root.GetPath(`meta\.data.status`)
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		t.Fatal("GetPath reported a missing value")
	}
	if text, ok := got.StringValue(); !ok || text != "ready" {
		t.Fatalf("GetPath() = %#v, want string %q", got, "ready")
	}
	if !reflect.DeepEqual(root.Keys(), []string{"meta.data"}) {
		t.Fatalf("root keys = %v, want [meta.data]", root.Keys())
	}
}

// 测试同级重命名保序及跨级移动追加。
func TestMovePathPreservesSiblingOrderAndAppendsAcrossLevels(t *testing.T) {
	root := NewOrderedObject()
	root.Set("first", String("1"))
	root.Set("old", String("2"))
	root.Set("last", String("3"))
	if err := root.MovePath("old", "renamed"); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(root.Keys(), []string{"first", "renamed", "last"}) {
		t.Fatalf("same-level rename keys = %v", root.Keys())
	}

	if err := root.MovePath("renamed", "nested.value"); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(root.Keys(), []string{"first", "last", "nested"}) {
		t.Fatalf("cross-level move keys = %v", root.Keys())
	}
	nested, ok := root.Get("nested")
	if !ok {
		t.Fatal("cross-level move did not create its destination parent")
	}
	nestedObject, ok := nested.ObjectValue()
	if !ok || !reflect.DeepEqual(nestedObject.Keys(), []string{"value"}) {
		t.Fatalf("destination object = %#v", nested)
	}
	if _, ok := root.Get("renamed"); ok {
		t.Fatal("source field remains after move")
	}
}

// 测试目标冲突时移动失败且源数据不变。
func TestMovePathRejectsConflictWithoutChangingSource(t *testing.T) {
	root := NewOrderedObject()
	root.Set("source", String("source value"))
	root.Set("target", String("target value"))

	err := root.MovePath("source", "target")
	if !errors.Is(err, ErrPathConflict) {
		t.Fatalf("MovePath error = %v, want ErrPathConflict", err)
	}
	if !reflect.DeepEqual(root.Keys(), []string{"source", "target"}) {
		t.Fatalf("keys changed after rejected move: %v", root.Keys())
	}
	if value, ok := root.Get("source"); !ok || !value.Equal(String("source value")) {
		t.Fatal("source value changed after rejected move")
	}
}

// 测试路径中间层为标量时拒绝写入。
func TestSetPathRejectsScalarIntermediate(t *testing.T) {
	root := NewOrderedObject()
	root.Set("scalar", String("unchanged"))
	err := root.SetPath("scalar.child", Null())
	if !errors.Is(err, ErrPathTypeConflict) {
		t.Fatalf("SetPath error = %v, want ErrPathTypeConflict", err)
	}
	if !reflect.DeepEqual(root.Keys(), []string{"scalar"}) {
		t.Fatalf("keys changed after rejected set: %v", root.Keys())
	}
}

// 测试对象顺序无关的等值比较及深拷贝隔离。
func TestCloneAndLogicalEquality(t *testing.T) {
	left := NewOrderedObject()
	left.Set("amount", mustNumber(t, "1.00"))
	nested := NewOrderedObject()
	nested.Set("enabled", Bool(true))
	left.Set("nested", Object(*nested))

	right := NewOrderedObject()
	right.Set("nested", Object(*nested))
	right.Set("amount", mustNumber(t, "1e0"))
	if !left.Equal(right) {
		t.Fatal("objects with equal values and different key order should compare equal")
	}

	clone := left.Clone()
	clonedNested, _ := clone.Get("nested")
	clonedNestedObject, _ := clonedNested.ObjectValue()
	clonedNestedObject.Set("enabled", Bool(false))
	if left.Equal(clone) {
		t.Fatal("deep clone mutation changed the original object")
	}
}

// 测试数字按精确十进制值比较。
func TestNumberEqualityUsesExactDecimalValue(t *testing.T) {
	for _, pair := range [][2]string{
		{"1000", "1e+3"},
		{"0.00100", "1e-3"},
		{"-0", "0.0"},
	} {
		left := mustNumber(t, pair[0])
		right := mustNumber(t, pair[1])
		if !left.Equal(right) {
			t.Errorf("%s and %s should be equal", pair[0], pair[1])
		}
	}
	if mustNumber(t, "9007199254740992").Equal(mustNumber(t, "9007199254740993")) {
		t.Fatal("distinct large integers compared equal")
	}
}

// 测试删除嵌套字段并保留空父对象。
func TestDeletePath(t *testing.T) {
	root := NewOrderedObject()
	if err := root.SetPath("meta.status", String("ready")); err != nil {
		t.Fatal(err)
	}
	deleted, ok, err := root.DeletePath("meta.status")
	if err != nil {
		t.Fatal(err)
	}
	if !ok || !deleted.Equal(String("ready")) {
		t.Fatalf("DeletePath() = (%#v, %v), want value and ok", deleted, ok)
	}
	if !reflect.DeepEqual(root.Keys(), []string{"meta"}) {
		t.Fatalf("DeletePath removed unexpected parent objects: %v", root.Keys())
	}
}

// 测试路径解析拒绝空段和无效转义。
func TestParsePathRejectsAmbiguousEmptyComponents(t *testing.T) {
	for _, path := range []string{"", ".a", "a.", "a..b", `a\q`, `a\`} {
		if _, err := ParsePath(path); !errors.Is(err, ErrInvalidPath) {
			t.Errorf("ParsePath(%q) error = %v, want ErrInvalidPath", path, err)
		}
	}
}

func mustNumber(t *testing.T, raw string) Value {
	t.Helper()
	value, err := Number(raw)
	if err != nil {
		t.Fatal(err)
	}
	return value
}
