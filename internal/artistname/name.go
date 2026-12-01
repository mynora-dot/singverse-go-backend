package artistname

import (
	"crypto/md5"
	"crypto/sha256"
	"fmt"
	"strings"

	"github.com/mynora-dot/singverse-go-backend/internal/platform/search"
	"golang.org/x/text/unicode/norm"
)

func Normalize(value string) string {
	return strings.TrimSpace(norm.NFKC.String(strings.TrimSpace(value)))
}

// ID returns the existing deterministic artist ID for a normalized credit.
func ID(name string) string {
	key := sha256.Sum256([]byte(name))
	b := md5.Sum(fmt.Appendf(nil, "artist:%x", key))
	b[6] = (b[6] & 15) | 48
	b[8] = (b[8] & 63) | 128
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}

func Aliases(name string, candidates []string) []string {
	seen := map[string]bool{"": true, Normalize(name): true}
	out := []string{}
	for _, alias := range candidates {
		key := Normalize(alias)
		if !seen[key] {
			seen[key] = true
			out = append(out, alias)
		}
	}
	return out
}

func Matches(name string, aliases []string, needle string) bool {
	if needle == "" || strings.Contains(search.Searchable(name), needle) {
		return true
	}
	for _, alias := range aliases {
		if strings.Contains(search.Searchable(alias), needle) {
			return true
		}
	}
	return false
}
