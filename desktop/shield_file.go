//go:build windows || darwin

package main

import (
	"bytes"
	"encoding/hex"
	"io"
	"os"
)

func trackerCount() int {
	f, err := readSystemShield()
	if err != nil {
		return -1
	}
	return len(f.view.Active)
}

func readSystemShield() (shieldFile, error) {
	f, data, err := openHosts(systemHosts())
	if err != nil {
		return shieldFile{}, err
	}
	defer f.Close()
	return shieldParse(data)
}

func fileMatches(path string, expected []byte) bool {
	f, buf, err := openHosts(path)
	if err != nil {
		return false
	}
	f.Close()
	return bytes.Equal(buf, expected)
}

func rewriteHosts(path, revision, mask string) error {
	selected, err := shieldDecode(mask)
	if err != nil {
		return err
	}
	f, original, err := accessHosts(path, true)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.Mode().Perm()&0200 == 0 {
		return errDenied
	}
	if shieldDigest(original) != revision {
		return errConflict
	}
	view, err := shieldParse(original)
	if err != nil {
		return err
	}
	result, err := view.render(selected)
	if err != nil {
		return err
	}
	if bytes.Equal(result, original) {
		return nil
	}
	parsed, err := shieldParse(result)
	if err != nil || !bytes.Equal(parsed.user, view.user) {
		return errVerification
	}
	// Retain the file identity, permissions and owner. Only write the changed suffix.
	offset := 0
	for offset < len(original) && offset < len(result) && original[offset] == result[offset] {
		offset++
	}
	// Do not start a write if the host file was replaced since opening it.
	latest, err := os.Lstat(path)
	if err != nil || !os.SameFile(info, latest) {
		return errConflict
	}
	current, err := f.Stat()
	if err != nil || current.Size() != int64(len(original)) {
		return errConflict
	}
	check := make([]byte, len(original))
	if n, err := f.ReadAt(check, 0); n != len(original) || err != nil || !bytes.Equal(check, original) {
		return errConflict
	}
	return commitShieldTail(f, original, result, offset)
}

type shieldWriter interface {
	io.WriterAt
	io.ReaderAt
	Sync() error
	Truncate(int64) error
	Stat() (os.FileInfo, error)
}

// A write error, short write or failed verification rolls back through the
// same locked handle. Do not truncate before the replacement bytes exist.
func commitShieldTail(f shieldWriter, before, after []byte, offset int) error {
	write := func(data []byte) bool {
		if offset < len(data) {
			n, err := f.WriteAt(data[offset:], int64(offset))
			if err != nil || n != len(data)-offset {
				return false
			}
		}
		if f.Truncate(int64(len(data))) != nil || f.Sync() != nil {
			return false
		}
		info, err := f.Stat()
		if err != nil || info.Size() != int64(len(data)) {
			return false
		}
		buf := make([]byte, len(data))
		n, err := f.ReadAt(buf, 0)
		return (err == nil || err == io.EOF) && n == len(buf) && bytes.Equal(data, buf)
	}
	if write(after) {
		return nil
	}
	if write(before) {
		return errDenied
	}
	return errVerification
}

var shieldExit = []error{nil, errDenied, errConflict, errModified, errFormat, errChoice, errVerification}

func validShieldCommand(args []string) bool {
	if len(args) != 2 || len(args[0]) != 64 {
		return false
	}
	if _, err := hex.DecodeString(args[0]); err != nil {
		return false
	}
	_, err := shieldDecode(args[1])
	return err == nil
}
func applyShieldCommand(args []string) int {
	if !validShieldCommand(args) {
		return 5
	}
	err := rewriteHosts(systemHosts(), args[0], args[1])
	for i, v := range shieldExit {
		if v == err {
			return i
		}
	}
	return 1
}
