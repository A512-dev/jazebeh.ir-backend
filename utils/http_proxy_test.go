package utils

import (
	"strings"
	"testing"
)

func TestNormalizeHTTPProxy(t *testing.T) {
	tests := map[string]string{
		"":                            "",
		"   \t\n":                     "",
		"null":                        "",
		" NULL ":                      "",
		" http://proxy.example:8080 ": "http://proxy.example:8080",
	}
	for input, want := range tests {
		if got := NormalizeHTTPProxy(input); got != want {
			t.Errorf("NormalizeHTTPProxy(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestParseHTTPProxyAllowsMissingValue(t *testing.T) {
	for _, input := range []string{"", "  ", "null", "NULL"} {
		parsed, err := ParseHTTPProxy(input)
		if err != nil {
			t.Errorf("ParseHTTPProxy(%q) error = %v", input, err)
		}
		if parsed != nil {
			t.Errorf("ParseHTTPProxy(%q) = %v, want nil", input, parsed)
		}
	}
}

func TestParseHTTPProxyValidatesAbsoluteURL(t *testing.T) {
	for _, input := range []string{"://invalid", "null.example:8080", "http://", "ftp://proxy.example:21"} {
		if _, err := ParseHTTPProxy(input); err == nil {
			t.Errorf("ParseHTTPProxy(%q) unexpectedly succeeded", input)
		}
	}

	parsed, err := ParseHTTPProxy(" HTTP://user:password@proxy.example:8080 ")
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Scheme != "http" || parsed.Hostname() != "proxy.example" {
		t.Fatalf("ParseHTTPProxy() = %v, want normalized HTTP proxy", parsed)
	}
}

func TestParseHTTPProxyErrorDoesNotExposeCredentials(t *testing.T) {
	_, err := ParseHTTPProxy("http://user:secret@%zz")
	if err == nil {
		t.Fatal("expected invalid proxy URL error")
	}
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("proxy error exposed credentials: %v", err)
	}
}
