package browser

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha1"
	"crypto/sha256"
	"strings"
	"testing"

	"golang.org/x/crypto/pbkdf2"
)

func deriveTestKey(t *testing.T, password string, keyLen int) []byte {
	t.Helper()
	return pbkdf2.Key([]byte(password), []byte("saltysalt"), 1003, keyLen, sha1.New)
}

func padTestPKCS7(t *testing.T, data []byte) []byte {
	t.Helper()
	padding := aes.BlockSize - len(data)%aes.BlockSize
	padded := make([]byte, len(data)+padding)
	copy(padded, data)
	for i := len(data); i < len(padded); i++ {
		padded[i] = byte(padding)
	}
	return padded
}

func encryptTestChromeV10(t *testing.T, key, plaintext []byte) []byte {
	t.Helper()
	if len(key) != 16 {
		t.Fatalf("test key length = %d, want 16", len(key))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		t.Fatalf("new AES cipher: %v", err)
	}
	padded := padTestPKCS7(t, plaintext)
	ciphertext := make([]byte, len(padded))
	cipher.NewCBCEncrypter(block, []byte(chromeMacFixedIV)).CryptBlocks(ciphertext, padded)
	return append([]byte("v10"), ciphertext...)
}

func TestChromeMacFixedIVLength(t *testing.T) {
	if got := len(chromeMacFixedIV); got != 16 {
		t.Fatalf("chromeMacFixedIV length = %d, want 16", got)
	}
}

func TestDecryptChromeCookieV10CBCWithHostHash(t *testing.T) {
	hostKey := ".x.com"
	value := "auth_token=ffffffffffffffffffffffffffffffff"
	key := deriveTestKey(t, "correct horse battery staple", 16)
	hostHash := sha256.Sum256([]byte(hostKey))
	plaintext := append(append([]byte(nil), hostHash[:]...), []byte(value)...)

	blob := encryptTestChromeV10(t, key, plaintext)
	got, err := decryptChromeCookieV10CBC(blob, key)
	if err != nil {
		t.Fatalf("decryptChromeCookieV10CBC() error = %v", err)
	}
	if got != string(plaintext) {
		t.Fatalf("decrypted plaintext = %q, want hash-prefixed value", got)
	}
	if stripped := stripChromeHostHash(hostKey, got); stripped != value {
		t.Fatalf("stripChromeHostHash() = %q, want %q", stripped, value)
	}
}

func TestDecryptChromeCookieV10CBCLegacyWithoutHostHash(t *testing.T) {
	hostKey := "x.com"
	value := "ct0=csrf-token-value"
	key := deriveTestKey(t, "correct horse battery staple", 16)

	blob := encryptTestChromeV10(t, key, []byte(value))
	got, err := decryptChromeCookieV10CBC(blob, key)
	if err != nil {
		t.Fatalf("decryptChromeCookieV10CBC() error = %v", err)
	}
	if got != value {
		t.Fatalf("decrypted plaintext = %q, want %q", got, value)
	}
	if stripped := stripChromeHostHash(hostKey, got); stripped != value {
		t.Fatalf("stripChromeHostHash() = %q, want legacy value unchanged", stripped)
	}
}

func TestDecryptChromeCookieV10CBCRejectsUnsupportedVersion(t *testing.T) {
	key := deriveTestKey(t, "correct horse battery staple", 16)
	blob := append([]byte("v11"), make([]byte, 32)...)

	if _, err := decryptChromeCookieV10CBC(blob, key); err == nil {
		t.Fatal("decryptChromeCookieV10CBC() error = nil, want unsupported version error")
	}
}

func TestDecryptChromeCookieV10CBCRejectsWrongKeyLength(t *testing.T) {
	key := deriveTestKey(t, "correct horse battery staple", 32)
	blob := append([]byte("v10"), make([]byte, 32)...)

	if _, err := decryptChromeCookieV10CBC(blob, key); err == nil {
		t.Fatal("decryptChromeCookieV10CBC() error = nil, want key length error")
	}
}

func TestStripChromeHostHashMatchingAndNonMatching(t *testing.T) {
	hostKey := "x.com"
	value := "auth_token=ffffffffffffffffffffffffffffffff"
	hostHash := sha256.Sum256([]byte(hostKey))
	prefixed := string(hostHash[:]) + value

	if got := stripChromeHostHash(hostKey, prefixed); got != value {
		t.Fatalf("stripChromeHostHash() = %q, want %q", got, value)
	}

	legacy := strings.Repeat("a", 40)
	if got := stripChromeHostHash(hostKey, legacy); got != legacy {
		t.Fatalf("stripChromeHostHash() = %q, want legacy value unchanged", got)
	}
	if got := stripChromeHostHash(hostKey, "short"); got != "short" {
		t.Fatalf("stripChromeHostHash() = %q, want short value unchanged", got)
	}
}
