//go:build !windows

package peerlink

import (
	"errors"
	"os"
	"syscall"
)

func checkKeyPermissions(fi os.FileInfo) error {
	if fi.Mode().Perm() != 0o600 {
		return errors.New("设备私钥文件权限不是 0600，已拒绝使用")
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); ok && st.Uid != uint32(os.Getuid()) {
		return errors.New("设备私钥文件不属于当前用户，已拒绝使用")
	}
	return nil
}
