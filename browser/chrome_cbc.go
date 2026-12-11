package browser

import (
	"crypto/sha256"
	"fmt"
)

// chromeMacFixedIV is the fixed IV Chrome uses for AES-128-CBC on macOS.
const chromeMacFixedIV = "                " // 16 spaces

// decryptChromeCookieV10CBC decrypts a Chrome v10 cookie using AES-128-CBC
// with the fixed IV. The caller supplies the already-derived key.
func decryptChromeCookieV10CBC(encrypted, key []byte) (string, error) {
	if len(encrypted) < 3 {
		return "", fmt.Errorf("invalid encrypted value")
	}

	prefix := string(encrypted[:3])
	if prefix != "v10" {
		return "", fmt.Errorf("unsupported encryption version: %s", prefix)
	}

	if len(key) != 16 {
		return "", fmt.Errorf("invalid AES-128 key length: %d", len(key))
	}

	return aesCBCDecrypt(key, []byte(chromeMacFixedIV), encrypted[3:])
}

// stripChromeHostHash removes the 32-byte SHA-256(host_key) prefix Chromium
// prepends to cookie plaintext since cookie DB version 24. It only strips when
// the prefix matches, leaving pre-v24 cookies untouched.
func stripChromeHostHash(hostKey, value string) string {
	if len(value) < sha256.Size {
		return value
	}

	sum := sha256.Sum256([]byte(hostKey))
	if string(value[:sha256.Size]) != string(sum[:]) {
		return value
	}

	return value[sha256.Size:]
}
