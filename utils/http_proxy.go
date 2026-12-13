package utils

import (
	"fmt"
	"net/url"
	"strings"
)

func NormalizeHTTPProxy(raw string) string {
	value := strings.TrimSpace(raw)
	if strings.EqualFold(value, "null") {
		return ""
	}
	return value
}

func ParseHTTPProxy(raw string) (*url.URL, error) {
	value := NormalizeHTTPProxy(raw)
	if value == "" {
		return nil, nil
	}

	parsed, err := url.Parse(value)
	if err != nil {
		if urlErr, ok := err.(*url.Error); ok {
			err = urlErr.Err
		}
		return nil, fmt.Errorf("invalid proxy URL: %w", err)
	}
	if parsed.Hostname() == "" {
		return nil, fmt.Errorf("proxy URL must include a host")
	}
	parsed.Scheme = strings.ToLower(parsed.Scheme)
	switch parsed.Scheme {
	case "http", "https", "socks5":
	default:
		return nil, fmt.Errorf("proxy URL scheme must be http, https, or socks5")
	}
	return parsed, nil
}
