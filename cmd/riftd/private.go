package main

import (
	"log"
	"os"
	"path/filepath"
	"strings"
)

// keepPrivate closes the data directory, its logs and its databases to the other users of this computer: older versions
// left them open (decision 0230). Files with keys are not touched: one that is open is refused where it is read, as
// somebody may have seen it. What cannot be changed is no reason not to start.
func keepPrivate(dataDir string) {
	only := func(p string, mode os.FileMode) {
		fi, err := os.Lstat(p)
		if err == nil && fi.Mode()&os.ModeSymlink == 0 && fi.Mode().Perm()&0o077 != 0 {
			err = os.Chmod(p, mode)
		}
		if err != nil {
			log.Printf("没能收紧 %s 的权限，这台电脑上的其他用户可能看得到：%v", p, err)
		}
	}
	if real, err := filepath.EvalSymlinks(dataDir); err == nil {
		dataDir = real
	}
	only(dataDir, 0o700)
	ents, err := os.ReadDir(dataDir)
	if err != nil {
		log.Printf("没能查看 %s 里的文件权限：%v", dataDir, err)
	}
	for _, e := range ents {
		// Copies people made of them begin the same.
		name := e.Name()
		if e.Type().IsRegular() && (strings.HasPrefix(name, "riftd.db") || strings.HasPrefix(name, "memory.db") || strings.HasPrefix(name, "riftd.log")) {
			only(filepath.Join(dataDir, name), 0o600)
		}
	}
}
