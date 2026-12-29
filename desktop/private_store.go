package main

import (
	"crypto/rand"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
)

// Anchor all operations to the validated settings directory. Reject linked
// parents before creating any missing component, including on first launch.
func privateDir(dir string, create bool) error {
	parent := filepath.Dir(dir)
	if parent == dir {
		return nil
	}
	if runtime.GOOS == "darwin" && (dir == "/var" || dir == "/tmp") {
		if resolved, err := filepath.EvalSymlinks(dir); err == nil && resolved == "/private"+dir {
			return nil
		}
	}
	if err := privateDir(parent, create); err != nil {
		return err
	}
	info, err := os.Lstat(dir)
	if create && errors.Is(err, os.ErrNotExist) {
		if err = os.Mkdir(dir, 0700); err != nil && !errors.Is(err, os.ErrExist) {
			return err
		}
		info, err = os.Lstat(dir)
	}
	if err != nil {
		return err
	}
	if !info.IsDir() || privateLinked(info) {
		return os.ErrInvalid
	}
	return nil
}

func privateRoot(path string, create bool) (*os.Root, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || !privateLocal(path) {
		return nil, os.ErrInvalid
	}
	dir := filepath.Dir(path)
	if err := privateDir(dir, create); err != nil {
		return nil, err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() || privateLinked(info) || !privateOwner(info) {
		return nil, os.ErrPermission
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	actual, err := root.Stat(".")
	if err != nil || !os.SameFile(info, actual) {
		root.Close()
		return nil, os.ErrInvalid
	}
	return root, nil
}

func privateOpen(root *os.Root, name string) (*os.File, error) {
	info, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || privateLinked(info) {
		return nil, os.ErrInvalid
	}
	f, err := root.OpenFile(name, os.O_RDONLY|privateReadFlags, 0)
	if err != nil {
		return nil, err
	}
	current, err := f.Stat()
	if err != nil || !os.SameFile(info, current) || !privateSingle(f, current) {
		f.Close()
		return nil, os.ErrInvalid
	}
	return f, nil
}

func readPrivateFile(path string, limit int) ([]byte, error) {
	root, err := privateRoot(path, false)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	f, err := privateOpen(root, filepath.Base(path))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	if err != nil {
		return nil, err
	}
	if len(data) > limit {
		return nil, os.ErrInvalid
	}
	return data, nil
}

// Write a fresh private file. Never truncate an existing file in place or
// keep extra generations of browser paths, tokens or undo records.
func writePrivateFile(path string, data []byte) error {
	root, err := privateRoot(path, true)
	if err != nil {
		return err
	}
	defer root.Close()
	name := filepath.Base(path)
	if previous, err := privateOpen(root, name); err == nil {
		previous.Close()
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	tmp := ".shifrus-" + rand.Text()
	f, err := privateCreate(root, tmp)
	if err != nil {
		return err
	}
	defer root.Remove(tmp)
	original, err := f.Stat()
	if err == nil {
		current, e := root.Lstat(tmp)
		if e != nil || !os.SameFile(original, current) || !privateSingle(f, original) {
			err = os.ErrInvalid
		}
	}
	if err == nil {
		_, err = f.Write(data)
	}
	if err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	current, err := root.Lstat(tmp)
	if err != nil || !os.SameFile(original, current) {
		return os.ErrInvalid
	}
	return root.Rename(tmp, name)
}
