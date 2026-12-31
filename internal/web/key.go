package web

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// KeyFile is the name of the file with the owner's key in the data folder.
const KeyFile = "web-key"

// random returns 256 random bits as text: for the key, for sessions, and for the number
// of a filter. It takes no argument, so the text says nothing about anything else.
func random() string {
	b := make([]byte, 32)
	rand.Read(b) // never fails
	return base64.RawURLEncoding.EncodeToString(b)
}

// Key returns the owner's key, and makes it if there is none.
func Key(dir string) (string, error) {
	key, err := readKey(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return ResetKey(dir)
	}
	return key, err
}

func readKey(dir string) (string, error) {
	data, err := os.ReadFile(filepath.Join(dir, KeyFile))
	if err != nil {
		return "", fmt.Errorf("cannot read the key: %w", err)
	}
	key := strings.TrimSpace(string(data))
	if b, err := base64.RawURLEncoding.DecodeString(key); err != nil || len(b) != 32 {
		return "", fmt.Errorf("the file %s is damaged; kv web-key reset makes a new key", KeyFile)
	}
	return key, nil
}

// ResetKey makes a new key. This ends all sessions, because each one knows its key.
func ResetKey(dir string) (string, error) {
	f, err := os.CreateTemp(dir, KeyFile+"-*") // with mode 0600
	if err != nil {
		return "", fmt.Errorf("cannot write the key: %w", err)
	}
	defer os.Remove(f.Name()) // does nothing after the rename
	key := random()
	_, err = f.WriteString(key + "\n")
	if err := errors.Join(err, f.Sync(), f.Close()); err != nil {
		return "", fmt.Errorf("cannot write the key: %w", err)
	}
	if err := os.Rename(f.Name(), filepath.Join(dir, KeyFile)); err != nil {
		return "", fmt.Errorf("cannot write the key: %w", err)
	}
	return key, nil
}
