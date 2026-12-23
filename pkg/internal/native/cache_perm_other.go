//go:build !linux && !darwin

// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: Copyright The LanceDB Authors

package native

import "os"

func canReuseReadOnlyCache(dir string, _ error) bool {
	info, err := os.Lstat(dir)
	return err == nil && info.IsDir()
}
