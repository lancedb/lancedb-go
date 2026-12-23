//go:build linux || darwin

// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: Copyright The LanceDB Authors

package native

import (
	"errors"
	"os"
	"syscall"
)

// canReuseReadOnlyCache reports whether dir is safe to load a verified library
// from without holding the cache lock. It allows read-only filesystems (EROFS)
// or directories owned by root or the current effective user that are not
// writable by group or others.
func canReuseReadOnlyCache(dir string, cause error) bool {
	if errors.Is(cause, syscall.EROFS) {
		return true
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() {
		return false
	}
	if info.Mode().Perm()&0o022 != 0 {
		return false
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return false
	}
	uid := int(stat.Uid)
	return uid == 0 || uid == os.Geteuid()
}
