//go:build !windows

package main

import (
	"os"
	"syscall"
)

const privateReadFlags = syscall.O_NOFOLLOW | syscall.O_NONBLOCK

func privateLocal(string) bool            { return true }
func privateLinked(info os.FileInfo) bool { return info.Mode()&os.ModeSymlink != 0 }
func privateOwner(info os.FileInfo) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && st.Uid == uint32(os.Geteuid()) && info.Mode().Perm()&0022 == 0
}
func privateSingle(_ *os.File, info os.FileInfo) bool {
	return info.Mode().IsRegular() && privateOwner(info) && info.Mode().Perm()&0077 == 0 && info.Sys().(*syscall.Stat_t).Nlink == 1
}
func privateCreate(root *os.Root, name string) (*os.File, error) {
	return root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
}
