package repository

import "strings"

func upstreamGzipHostAllowed(host string, patterns []string) bool {
	host = strings.ToLower(strings.TrimSpace(host))
	if host == "" {
		return false
	}
	for _, pattern := range patterns {
		pattern = strings.ToLower(strings.TrimSpace(pattern))
		if strings.HasPrefix(pattern, "*.") {
			if len(pattern) > 2 && strings.HasSuffix(host, pattern[1:]) {
				return true
			}
		} else if pattern != "" && host == pattern {
			return true
		}
	}
	return false
}
