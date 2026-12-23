package script

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

//go:embed lib
var embedded embed.FS

func Unpack() (string, error) {
	local := os.Getenv("LOCALAPPDATA")
	if local == "" {
		return "", errors.New("LOCALAPPDATA is not set")
	}
	entries, err := embedded.ReadDir("lib")
	if err != nil {
		return "", err
	}
	files := map[string][]byte{}
	key := sha256.New()
	for _, entry := range entries {
		content, err := embedded.ReadFile("lib/" + entry.Name())
		if err != nil {
			return "", err
		}
		files[entry.Name()] = content
		fmt.Fprintf(key, "%s %d\n", entry.Name(), len(content))
		key.Write(content)
	}
	dir := filepath.Join(local, "winuse", "lib", fmt.Sprintf("%x", key.Sum(nil)[:8]))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	for name, content := range files {
		if err := place(filepath.Join(dir, name), content); err != nil {
			return "", err
		}
	}
	return dir, nil
}

func place(path string, content []byte) error {
	if holds(path, content) {
		return nil
	}
	temp, err := os.CreateTemp(filepath.Dir(path), "*.tmp")
	if err != nil {
		return err
	}
	_, err = temp.Write(content)
	if err = errors.Join(err, temp.Close()); err == nil {
		err = os.Rename(temp.Name(), path)
	}
	if err != nil {
		os.Remove(temp.Name())
		if holds(path, content) {
			return nil
		}
	}
	return err
}

func holds(path string, content []byte) bool {
	got, err := os.ReadFile(path)
	return err == nil && bytes.Equal(got, content)
}
