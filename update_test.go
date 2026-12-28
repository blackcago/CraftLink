package main

import (
	"crypto/sha256"
	"fmt"
	"io"
	"strings"
	"testing"
)

func TestUpdate(t *testing.T) {
	if !newer("v4.0.10", "v4.0.9") || newer("v4.1.0", "v4.1.0") || newer("v4.1.2-beta", "v4.0.1") {
		t.Fatal("version")
	}
	a := asset{Size: 3, Digest: fmt.Sprintf("sha256:%x", sha256.Sum256([]byte("abc")))}
	for _, x := range []string{"abc", "abd", "abcd", "ab"} {
		if (verify(a, strings.NewReader(x), io.Discard) == nil) != (x == "abc") {
			t.Fatal(x)
		}
	}
}
