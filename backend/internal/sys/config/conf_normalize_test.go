package config

import "testing"

const testHomebox = "/homebox/"

func Test_normalizePath(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"", "/"},
		{"/", "/"},
		{"homebox", testHomebox},
		{"/homebox", testHomebox},
		{"homebox/", testHomebox},
		{"/homebox/", testHomebox},
		{"/app/inventory", "/app/inventory/"},
		{"app/inventory/", "/app/inventory/"},
		{"my.app", "/my.app/"},
		{"..app", "/..app/"},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got, err := normalizePath(tt.input)
			if err != nil {
				t.Fatalf("normalizePath(%q) returned unexpected error: %v", tt.input, err)
			}
			if got != tt.want {
				t.Errorf("normalizePath(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

func Test_normalizePath_rejectsInvalidChars(t *testing.T) {
	invalids := []string{
		"<script>",
		"path with spaces",
		"path?query",
		"path#fragment",
		"//",
		"//homebox",
		"/app//inventory",
		"/homebox//",
		"homebox//",
		".",
		"..",
		"/../",
		"/app/../other",
		"/app/./inventory",
	}
	for _, input := range invalids {
		t.Run(input, func(t *testing.T) {
			_, err := normalizePath(input)
			if err == nil {
				t.Errorf("normalizePath(%q) did not return error", input)
			}
		})
	}
}

func TestJoinAppBase(t *testing.T) {
	tests := []struct {
		origin, base, want string
	}{
		{"", testHomebox, ""},
		{"https://example.com", "/", "https://example.com"},
		{"https://example.com/", "/", "https://example.com"},
		{"https://example.com", testHomebox, "https://example.com/homebox"},
		{"https://example.com/", testHomebox, "https://example.com/homebox"},
		{"http://example.com:3100", "/app/inventory/", "http://example.com:3100/app/inventory"},
	}
	for _, tt := range tests {
		if got := JoinAppBase(tt.origin, tt.base); got != tt.want {
			t.Errorf("JoinAppBase(%q, %q) = %q, want %q", tt.origin, tt.base, got, tt.want)
		}
	}
}
