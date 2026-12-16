package bot

import "testing"

func TestValidWebURL(t *testing.T) {
	tests := []struct {
		raw       string
		httpsOnly bool
		want      bool
	}{
		{raw: "https://example.com/course", httpsOnly: true, want: true},
		{raw: "https://example.com/course", httpsOnly: false, want: true},
		{raw: "http://example.com/course", httpsOnly: false, want: true},
		{raw: "http://example.com/course", httpsOnly: true, want: false},
		{raw: "example.com", httpsOnly: false, want: false},
		{raw: "", httpsOnly: false, want: false},
		{raw: "https://", httpsOnly: true, want: false},
		{raw: "ftp://example.com/file", httpsOnly: false, want: false},
	}
	for _, tt := range tests {
		if got := validWebURL(tt.raw, tt.httpsOnly); got != tt.want {
			t.Errorf("validWebURL(%q, %v) = %v, want %v", tt.raw, tt.httpsOnly, got, tt.want)
		}
	}
}
