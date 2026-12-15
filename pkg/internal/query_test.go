// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: Copyright The LanceDB Authors

package internal

import "testing"

func TestJoinFilters(t *testing.T) {
	tests := []struct {
		name    string
		filters []string
		want    string
	}{
		{"none", nil, ""},
		{"single is unchanged", []string{"id = 1 OR id = 2"}, "id = 1 OR id = 2"},
		{"two", []string{"score > 85", "score < 95"}, "(score > 85) AND (score < 95)"},
		{"or on the left", []string{"id = 1 OR id = 2", "id = 2"}, "(id = 1 OR id = 2) AND (id = 2)"},
		{"three", []string{"a = 1 OR a = 2", "b = 3", "c = 4 OR c = 5"}, "(a = 1 OR a = 2) AND (b = 3) AND (c = 4 OR c = 5)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := joinFilters(tt.filters); got != tt.want {
				t.Fatalf("joinFilters(%q) = %q, want %q", tt.filters, got, tt.want)
			}
		})
	}
}
