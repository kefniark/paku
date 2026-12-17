package main

import (
	"bytes"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
)

func TestArguments(t *testing.T) {
	for _, args := range [][]string{
		{"encode", "--force", "click.wav", "-o", "out.paku"},
		{"encode", "--output=out.paku", "click.wav", "--force"},
		{"encode", "click.wav", "--force", "--output", "out.paku"},
	} {
		o, err := parse(args)
		if err != nil || o != (options{input: "click.wav", output: "out.paku", force: true}) {
			t.Errorf("%v: %+v %v", args, o, err)
		}
	}
	if o, err := parse([]string{"encode", "--", "-click.wav"}); err != nil || o.input != "-click.wav" {
		t.Fatal(o, err)
	}
	for _, tc := range []struct {
		args []string
		hint string
	}{
		{[]string{"encdoe"}, "unknown command"},
		{[]string{"encode"}, "missing input"},
		{[]string{"encode", "a.wav", "b.wav"}, "multiple files"},
		{[]string{"encode", "a.wav", "--outpu"}, "unknown option"},
		{[]string{"encode", "a.wav", "--output="}, "needs a path"},
		{[]string{"encode", "a.wav", "-o"}, "needs a path"},
		{[]string{"encode", "a.wav", "-o", "--force"}, "needs a path"},
		{[]string{"encode", "a.wav", "-o", "one.paku", "--output=two.paku"}, "only once"},
		{[]string{"encode", "-", "--force"}, "file destination"},
	} {
		var out bytes.Buffer
		err := run(tc.args, nil, &out)
		if !errors.Is(err, errUsage) || !strings.Contains(err.Error(), tc.hint) || out.Len() != 0 {
			t.Errorf("%v: err=%v output=%s", tc.args, err, out.String())
		}
	}
}

func TestDestinationChecks(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.Mkdir("src", 0755); err != nil {
		t.Fatal(err)
	}
	writeWAV(t, "src/a.wav", 1, 2, []int16{1, 2, 3})
	writeWAV(t, "src/b.wav", 1, 2, []int16{4, 5, 6})
	if err := os.WriteFile("src/b.paku", []byte("keep"), 0644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"encode", "src"}, {"encode", "src", "-o", "single.paku"}, {"encode", "src", "-o", "-"}} {
		var out bytes.Buffer
		if err := run(args, nil, &out); err == nil || out.Len() != 0 {
			t.Errorf("%v: %v, output %s", args, err, out.String())
		}
	}
	for _, name := range []string{"src/a.paku", "single.paku"} {
		if _, err := os.Stat(name); !os.IsNotExist(err) {
			t.Fatalf("%s created before checking destinations", name)
		}
	}
	if err := os.Mkdir("src/a.paku", 0755); err != nil {
		t.Fatal(err)
	}
	writeWAV(t, "src/a.paku/child.wav", 1, 2, []int16{1, 2})
	err := run([]string{"encode", "src", "-o", "out", "--force"}, nil, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "conflicts") {
		t.Fatalf("file/directory conflict: %v", err)
	}
}

func TestSaveRace(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := root.Close(); err != nil {
			t.Error(err)
		}
	})
	if err := checkOutput(root, "sound.paku", false); err != nil {
		t.Fatal(err)
	}
	if err := root.WriteFile("sound.paku", []byte("other writer"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := save(root, "sound.paku", []byte("second"), false); !errors.Is(err, os.ErrExist) {
		t.Fatal(err)
	}
	if data, err := root.ReadFile("sound.paku"); err != nil || string(data) != "other writer" {
		t.Fatal(string(data), err)
	}
	if err := root.Mkdir("blocked.paku", 0755); err != nil {
		t.Fatal(err)
	}
	if err := save(root, "blocked.paku", []byte("test"), true); err == nil {
		t.Fatal("replaced directory")
	}
	if entries, err := os.ReadDir(root.Name()); err != nil || len(entries) != 2 {
		t.Fatal("staging file left behind", entries, err)
	}
}

func TestForceRefusesSymlink(t *testing.T) {
	t.Chdir(t.TempDir())
	writeWAV(t, "click.wav", 1, 2, []int16{5, 8})
	if err := os.Symlink("click.wav", "click.paku"); err != nil {
		t.Skip(err)
	}
	err := run([]string{"encode", "click.wav", "--force"}, nil, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatal(err)
	}
}

type shortWriter struct{}

func (shortWriter) Write(p []byte) (int, error) { return len(p) - 1, nil }

func TestShortStdoutWrite(t *testing.T) {
	t.Chdir(t.TempDir())
	writeWAV(t, "clip.wav", 1, 2, []int16{4, 9})
	err := run([]string{"encode", "clip.wav", "-o", "-"}, nil, shortWriter{})
	if !errors.Is(err, io.ErrShortWrite) || !strings.Contains(err.Error(), "stdout") {
		t.Fatal(err)
	}
}
