package main

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

type job struct{ src, dst string }

func packetName(path string) string {
	return strings.TrimSuffix(path, filepath.Ext(path)) + ".paku"
}

func plan(input, output string) ([]job, string, error) {
	if input != "-" {
		info, err := os.Stat(input)
		if err != nil {
			return nil, "", err
		}
		if info.IsDir() {
			return directory(input, output)
		}
		if !info.Mode().IsRegular() {
			return nil, "", fmt.Errorf("%s is not a regular file, use - for stdin", input)
		}
		if !strings.EqualFold(filepath.Ext(input), ".wav") {
			return nil, "", fmt.Errorf("%s: expected a .wav file, use FFmpeg to pipe other formats into 'paku encode -'", input)
		}
	}
	if output == "-" {
		return nil, "", nil
	}
	if input != "-" {
		if output == "" {
			output = packetName(input)
		} else if isDir(output) {
			output = filepath.Join(output, packetName(filepath.Base(input)))
		}
	}
	if !strings.EqualFold(filepath.Ext(output), ".paku") {
		if input == "-" {
			return nil, "", errors.New("stdin needs a .paku filename or - for stdout")
		}
		return nil, "", fmt.Errorf("%q: use a .paku filename or end the output directory with a slash", output)
	}
	return []job{{input, filepath.Base(output)}}, filepath.Dir(output), nil
}

func isDir(path string) bool {
	if os.IsPathSeparator(path[len(path)-1]) {
		return true
	}
	st, err := os.Stat(path)
	return err == nil && st.IsDir()
}

// Plan before writing so duplicate targets cannot silently replace each other.
func directory(input, output string) ([]job, string, error) {
	if output == "-" {
		return nil, "", errors.New("cannot write a directory to stdout, specify an output directory")
	}
	if output == "" {
		output = input
	} else if strings.EqualFold(filepath.Ext(output), ".paku") && !isDir(output) {
		return nil, "", fmt.Errorf("directory input needs an output directory, got %q", output)
	}
	var files []job
	seen := make(map[string]string)
	err := filepath.WalkDir(input, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.Type().IsRegular() || !strings.EqualFold(filepath.Ext(path), ".wav") {
			return nil
		}
		rel, err := filepath.Rel(input, path)
		if err != nil {
			return err
		}
		name := packetName(rel)
		key := strings.ToLower(name)
		if prev, ok := seen[key]; ok {
			return fmt.Errorf("conflicting output names for %s and %s", prev, path)
		}
		seen[key] = path
		files = append(files, job{path, name})
		return nil
	})
	if err != nil {
		return nil, "", err
	}
	if len(files) == 0 {
		return nil, "", fmt.Errorf("no WAV files in %s", input)
	}
	for _, f := range files {
		for dir := filepath.Dir(f.dst); dir != "."; dir = filepath.Dir(dir) {
			if prev, ok := seen[strings.ToLower(dir)]; ok {
				return nil, "", fmt.Errorf("output for %s conflicts with the directory for %s", prev, f.src)
			}
		}
	}
	return files, output, nil
}

func checkOutput(root *os.Root, name string, force bool) error {
	dst := filepath.Join(root.Name(), name)
	info, err := root.Lstat(name)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil
	case err != nil:
		return fmt.Errorf("checking %s: %w", dst, err)
	case !info.Mode().IsRegular():
		return fmt.Errorf("%s: refusing to replace a directory, symlink or special file", dst)
	case !force:
		return fmt.Errorf("%s already exists (use --force to replace)", dst)
	}
	return nil
}

// Stage the complete packet beside its destination. Rename may replace
// an existing file, so use Link for the no-overwrite path.
func save(root *os.Root, name string, packet []byte, force bool) error {
	dir := filepath.Dir(name)
	if err := root.MkdirAll(dir, 0755); err != nil {
		return err
	}
	tmp := filepath.Join(dir, ".paku-"+rand.Text())
	if err := writeNew(root, tmp, packet); err != nil {
		return err
	}
	// Best effort. A successful rename already removed the staging name.
	defer func() { _ = root.Remove(tmp) }()
	if force {
		return root.Rename(tmp, name)
	}
	if err := root.Link(tmp, name); err == nil || errors.Is(err, fs.ErrExist) {
		return err
	}
	// Some filesystems do not support hard links. Still require exclusive creation.
	return writeNew(root, name, packet)
}

func writeNew(root *os.Root, name string, packet []byte) error {
	f, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if err != nil {
		return err
	}
	_, writeErr := f.Write(packet)
	if err := errors.Join(writeErr, f.Close()); err != nil {
		return errors.Join(err, root.Remove(name))
	}
	return nil
}
