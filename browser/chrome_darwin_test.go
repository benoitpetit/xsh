//go:build darwin

package browser

import (
	"crypto/sha256"
	"testing"
)

func TestDecryptChromeCookieMacOSUsesAES128CBC(t *testing.T) {
	original := runKeychainCommand
	t.Cleanup(func() { runKeychainCommand = original })
	runKeychainCommand = func(args ...string) ([]byte, error) {
		return []byte("correct horse battery staple"), nil
	}

	key, err := getChromeKeyMacOS()
	if err != nil {
		t.Fatalf("getChromeKeyMacOS() error = %v", err)
	}
	if len(key) != 16 {
		t.Fatalf("getChromeKeyMacOS() key length = %d, want 16", len(key))
	}

	hostKey := ".x.com"
	value := "auth_token=ffffffffffffffffffffffffffffffff"
	hostHash := sha256.Sum256([]byte(hostKey))
	plaintext := append(append([]byte(nil), hostHash[:]...), []byte(value)...)

	blob := encryptTestChromeV10(t, key, plaintext)
	got, err := decryptChromeCookieMacOS(blob)
	if err != nil {
		t.Fatalf("decryptChromeCookieMacOS() error = %v", err)
	}
	if stripped := stripChromeHostHash(hostKey, got); stripped != value {
		t.Fatalf("stripped value = %q, want %q", stripped, value)
	}
}
