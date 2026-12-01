package controller

import (
	"strings"
	"testing"
)

func TestValidateLLMRedactionWordsOption(t *testing.T) {
	if message := validateLLMRedactionWordsOption("password\nmy-private-key\n"); message != "" {
		t.Fatalf("valid terms rejected: %s", message)
	}
	if message := validateLLMRedactionWordsOption(strings.Repeat("x", 257)); message == "" {
		t.Fatal("expected overlong term to be rejected")
	}
	if message := validateLLMRedactionWordsOption(strings.Repeat("term\n", 501)); message == "" {
		t.Fatal("expected too many terms to be rejected")
	}
	if message := validateLLMRedactionWordsOption(strings.Repeat("x", 64*1024+1)); message == "" {
		t.Fatal("expected oversized term list to be rejected")
	}
}
