package client

import (
	"io"
	"net/http"
	"os"
	"strings"
)

type publicFileSystem struct{ path string }

func (filesystem publicFileSystem) Open(name string) (http.File, error) {
	if strings.Contains(name, "\\") {
		return nil, os.ErrPermission
	}
	parts := strings.Split(strings.Trim(name, "/"), "/")
	if len(parts) == 1 && parts[0] == "" {
		parts = nil
	}
	for _, part := range parts {
		if strings.HasPrefix(part, ".") {
			return nil, os.ErrPermission
		}
	}
	observedRoot, err := os.Lstat(filesystem.path)
	if err != nil {
		return nil, err
	}
	if observedRoot.Mode()&os.ModeSymlink != 0 {
		return nil, os.ErrPermission
	}
	root, err := os.OpenRoot(filesystem.path)
	if err != nil {
		return nil, err
	}
	defer func() { root.Close() }()
	openedRoot, err := root.Stat(".")
	if err != nil || !os.SameFile(observedRoot, openedRoot) {
		return nil, os.ErrPermission
	}
	for _, part := range parts[:max(0, len(parts)-1)] {
		observed, statErr := root.Lstat(part)
		if statErr != nil {
			return nil, statErr
		}
		if !observed.IsDir() || observed.Mode()&os.ModeSymlink != 0 {
			return nil, os.ErrPermission
		}
		nextRoot, openErr := root.OpenRoot(part)
		if openErr != nil {
			return nil, openErr
		}
		opened, statErr := nextRoot.Stat(".")
		if statErr != nil || !os.SameFile(observed, opened) {
			nextRoot.Close()
			return nil, os.ErrPermission
		}
		root.Close()
		root = nextRoot
	}
	leaf := "."
	if len(parts) > 0 {
		leaf = parts[len(parts)-1]
	}
	observed, err := root.Lstat(leaf)
	if err != nil {
		return nil, err
	}
	if observed.Mode()&os.ModeSymlink != 0 {
		return nil, os.ErrPermission
	}
	opened, err := root.Open(leaf)
	if err != nil {
		return nil, err
	}
	info, err := opened.Stat()
	if err != nil || !os.SameFile(observed, info) {
		opened.Close()
		return nil, os.ErrPermission
	}
	return publicFile{File: opened}, nil
}

type publicFile struct{ http.File }

func (file publicFile) Readdir(count int) ([]os.FileInfo, error) {
	var visible []os.FileInfo
	for {
		remaining := count
		if count > 0 {
			remaining -= len(visible)
		}
		entries, err := file.File.Readdir(remaining)
		for _, entry := range entries {
			if !strings.HasPrefix(entry.Name(), ".") && entry.Mode()&os.ModeSymlink == 0 {
				visible = append(visible, entry)
			}
		}
		if count <= 0 || len(visible) >= count || err != nil {
			if err == io.EOF && len(visible) > 0 {
				err = nil
			}
			return visible, err
		}
	}
}
