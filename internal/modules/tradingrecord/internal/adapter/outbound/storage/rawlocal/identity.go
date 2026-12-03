package rawlocal

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
)

const storageIdentityFile = "go-upload-storage-id"

func openStorageID(root *os.Root) (string, error) {
	id, err := readStorageID(root)
	if !errors.Is(err, fs.ErrNotExist) {
		return id, err
	}

	id, err = newObjectID()
	if err != nil {
		return "", err
	}
	stage := path.Join(stagingDir, id+".identity")
	file, err := root.OpenFile(stage, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", err
	}
	defer root.Remove(stage)
	_, writeErr := file.WriteString(id)
	syncErr := file.Sync()
	if err := errors.Join(writeErr, syncErr, file.Close()); err != nil {
		return "", err
	}
	if err := root.Link(stage, storageIdentityFile); err != nil && !errors.Is(err, fs.ErrExist) {
		return "", err
	}
	return readStorageID(root)
}

func readStorageID(root *os.Root) (string, error) {
	info, err := root.Lstat(storageIdentityFile)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Size() != 36 {
		return "", fs.ErrInvalid
	}
	file, err := root.Open(storageIdentityFile)
	if err != nil {
		return "", err
	}
	defer file.Close()

	var content [37]byte
	n, err := io.ReadFull(file, content[:])
	id := string(content[:n])
	if err != io.ErrUnexpectedEOF || !validComponent(id, 36, true) {
		return "", fs.ErrInvalid
	}
	return id, nil
}
