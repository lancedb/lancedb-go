//go:build linux || darwin

// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: Copyright The LanceDB Authors

package native

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
)

// canReuseReadOnlyCache reports whether the library at path is safe to load
// after verification without holding the cache lock. The loader opens path
// again after the digest check, so no other user may be able to change it in
// between: the filesystem must be read-only (EROFS), or both the library and
// its directory must pass onlyTrustedWriters.
func canReuseReadOnlyCache(path string, cause error) bool {
	if errors.Is(cause, syscall.EROFS) {
		return true
	}
	return onlyTrustedWriters(filepath.Dir(path)) && onlyTrustedWriters(path)
}

// onlyTrustedWriters reports whether path is owned by root or the current
// effective user and is not writable by group or others.
func onlyTrustedWriters(path string) bool {
	info, err := os.Lstat(path)
	if err != nil || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0o022 != 0 {
		return false
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return false
	}
	uid := int(stat.Uid)
	return uid == 0 || uid == os.Geteuid()
}
