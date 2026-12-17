package complexity

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDecoderBudget(t *testing.T) {
	b, err := Measure("../../..")
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("Paku decoder uses %d/%d decisions (%d remaining), %v", b.Decisions, Limit, Limit-b.Decisions, b.ByStage)
	if err := b.Check(); err != nil {
		t.Fatal(err)
	}
}

func TestMeasureWithoutBenchmark(t *testing.T) {
	root := t.TempDir()
	src := []byte("package p; func Open(n int) { if n < 1 { return } }")
	if err := os.WriteFile(filepath.Join(root, "decode.go"), src, 0600); err != nil {
		t.Fatal(err)
	}
	b, err := Measure(root)
	if err != nil {
		t.Fatal(err)
	}
	if b.Functions != 1 || b.Decisions != 1 || b.ByStage[Format] != 1 {
		t.Fatalf("unexpected decoder budget: %+v", b)
	}
}

func TestBoundary(t *testing.T) {
	if (Budget{Decisions: 50}).Check() != nil || (Budget{Decisions: 51}).Check() == nil {
		t.Fatal("decoder must allow exactly 50 decisions and reject 51")
	}
}

func TestCount(t *testing.T) {
	path := filepath.Join(t.TempDir(), "example.go")
	const src = `package p
func Encode() { if true {} }
type receiver struct{}
func (r *receiver) Read() {
	if true && (false || true) {}
	for i:=0;i<3;i++ {}
	for range 3 {}
	switch 1 {case 0,1: default:}
}
`
	if err := os.WriteFile(path, []byte(src), 0600); err != nil {
		t.Fatal(err)
	}
	f, n, err := countNamed(path, "receiver.Read")
	if err != nil || f != 1 || n != 6 {
		t.Fatalf("got %d functions, %d decisions, %v", f, n, err)
	}
	if _, _, err := countNamed(path, "missing"); err == nil {
		t.Fatal("silently skipped a missing method")
	}
}
