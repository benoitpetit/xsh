//go:build linux

package browser

import (
	"crypto/sha1"
	"crypto/sha256"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/pbkdf2"
)

func TestChromeCookieExtractionStripsV24HostHashAndKeepsLegacyValues(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "Cookies")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open cookie database: %v", err)
	}
	if _, err := db.Exec(`CREATE TABLE cookies (host_key TEXT, name TEXT, value TEXT, encrypted_value BLOB, path TEXT)`); err != nil {
		db.Close()
		t.Fatalf("create cookies table: %v", err)
	}

	linuxKey := pbkdf2.Key([]byte("peanuts"), []byte("saltysalt"), 1, 16, sha1.New)
	legacyValue := strings.Repeat("a", 40)
	hashedValue := "ct0=csrf-token-with-v24-prefix"

	cookies := []struct {
		name     string
		hostKey  string
		value    string
		hostHash bool
	}{
		{name: "auth_token", hostKey: "x.com", value: legacyValue, hostHash: false},
		{name: "ct0", hostKey: "x.com", value: hashedValue, hostHash: true},
	}
	for _, cookie := range cookies {
		plaintext := []byte(cookie.value)
		if cookie.hostHash {
			hostHash := sha256.Sum256([]byte(cookie.hostKey))
			plaintext = append(append([]byte(nil), hostHash[:]...), plaintext...)
		}
		encrypted := encryptTestChromeV10(t, linuxKey, plaintext)
		if _, err := db.Exec(
			`INSERT INTO cookies (host_key, name, value, encrypted_value, path) VALUES (?, ?, ?, ?, '/')`,
			cookie.hostKey, cookie.name, "", encrypted,
		); err != nil {
			db.Close()
			t.Fatalf("insert %s cookie: %v", cookie.name, err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close cookie database: %v", err)
	}

	creds, err := (&ChromeCookieExtractor{Name: "Chrome", Path: dbPath}).ExtractCookies()
	if err != nil {
		t.Fatalf("ExtractCookies() error = %v", err)
	}
	if creds.AuthToken != legacyValue {
		t.Fatalf("AuthToken = %q, want legacy 40-byte value unchanged", creds.AuthToken)
	}
	if creds.Ct0 != hashedValue {
		t.Fatalf("Ct0 = %q, want %q", creds.Ct0, hashedValue)
	}
}
