package crypt

import (
	"bytes"
	"strings"
	"testing"
)

// initConfig generates the web password, auth_key, auth_crypt_key and
// public_vkey back to back; a time-seeded generator gave them the same
// characters and made them guessable from the start time.
func TestGetRandomStringIsUnpredictable(t *testing.T) {
	const charset = "0123456789abcdefghijklmnopqrstuvwxyz"
	seen := map[string]bool{}
	for i := 0; i < 200; i++ {
		a, b := GetRandomString(8), GetRandomString(8)
		if a == b || seen[a] {
			t.Fatalf("repeated random string %q", a)
		}
		seen[a] = true
		for _, r := range a {
			if !strings.ContainsRune(charset, r) {
				t.Fatalf("%q has a character outside the charset", a)
			}
		}
	}
	if n := len(GetRandomString(64)); n != 64 {
		t.Fatalf("length %d, want 64", n)
	}
}

func TestPKCS5UnPaddingRejectsBadInput(t *testing.T) {
	for _, in := range [][]byte{nil, {}, {0}, {5, 5}, {1, 2, 3, 17}} {
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("PKCS5UnPadding(%v) panicked: %v", in, r)
				}
			}()
			if err, _ := PKCS5UnPadding(in); err == nil {
				t.Errorf("PKCS5UnPadding(%v) accepted", in)
			}
		}()
	}
	if err, out := PKCS5UnPadding([]byte{'a', 'b', 2, 2}); err != nil || !bytes.Equal(out, []byte("ab")) {
		t.Fatalf("valid padding: %q, %v", out, err)
	}
}

func TestAesRoundTrip(t *testing.T) {
	key := []byte("0123456789abcdef")
	for _, msg := range []string{"", "a", "exactly16bytes!!", strings.Repeat("x", 100)} {
		enc, err := AesEncrypt([]byte(msg), key)
		if err != nil {
			t.Fatal(err)
		}
		dec, err := AesDecrypt(enc, key)
		if err != nil || string(dec) != msg {
			t.Fatalf("round trip %q -> %q, %v", msg, dec, err)
		}
	}
}
