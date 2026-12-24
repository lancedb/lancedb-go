//go:build !linux && !darwin

// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: Copyright The LanceDB Authors

package native

// canReuseReadOnlyCache always reports false: mode bits do not describe who
// can write to a file here, so the original cache error is returned instead.
func canReuseReadOnlyCache(string, error) bool {
	return false
}
