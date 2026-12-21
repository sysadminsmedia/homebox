package main

import "testing"

func TestResetBaseURL(t *testing.T) {
	tests := []struct {
		hostname, appBase, want string
	}{
		{"", "/", ""},
		{"", testBase, "/homebox"},
		{"example.com", "/", "https://example.com"},
		{"example.com", testBase, "https://example.com/homebox"},
		{"example.com/", testBase, "https://example.com/homebox"},
		{"http://example.com", testBase, "http://example.com/homebox"},
		{"https://example.com", "/app/inventory/", "https://example.com/app/inventory"},
	}
	for _, tt := range tests {
		if got := resetBaseURL(tt.hostname, tt.appBase); got != tt.want {
			t.Errorf("resetBaseURL(%q, %q) = %q, want %q", tt.hostname, tt.appBase, got, tt.want)
		}
	}
}
