package lang

import (
	"strings"
	"testing"
)

// Real case: a Persian track that opens with credits in Latin letters was not taken for Persian.
func TestIsLanguageLooksPastTheCredits(t *testing.T) {
	credits := strings.Repeat("xqz kwv RIP-GRP 1080p www.zzz.xyz\n", 150)
	body := strings.Repeat("من نمی‌دانم که چرا این کار را کردی، ولی حالا دیگر وقتش گذشته است.\n", 150)
	if !IsLanguage("fa", credits+body) {
		t.Error("the Persian text after the credits was missed")
	}
	if IsLanguage("de", credits+body) {
		t.Error("taken for German")
	}
}
