package cmd

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/http2"

	"github.com/benoitpetit/xsh/core"
)

// newTestCA generates a self-signed CA and a server certificate for the given
// DNS names, returning the CA PEM, the TLS certificate, and any error.
func newTestCA(t *testing.T, dnsNames ...string) (caPEM []byte, cert tls.Certificate) {
	t.Helper()

	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate CA key: %v", err)
	}
	caTemplate := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{Organization: []string{"xsh test CA"}},
		NotBefore:             time.Now().Add(-time.Minute),
		NotAfter:              time.Now().Add(time.Hour),
		IsCA:                  true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTemplate, caTemplate, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatalf("create CA cert: %v", err)
	}
	caCert, err := x509.ParseCertificate(caDER)
	if err != nil {
		t.Fatalf("parse CA cert: %v", err)
	}

	var buf bytes.Buffer
	if err := pem.Encode(&buf, &pem.Block{Type: "CERTIFICATE", Bytes: caDER}); err != nil {
		t.Fatalf("encode CA PEM: %v", err)
	}
	caPEM = buf.Bytes()

	srvKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate server key: %v", err)
	}
	srvTemplate := &x509.Certificate{
		SerialNumber: big.NewInt(2),
		NotBefore:    time.Now().Add(-time.Minute),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     dnsNames,
	}
	srvDER, err := x509.CreateCertificate(rand.Reader, srvTemplate, caCert, &srvKey.PublicKey, caKey)
	if err != nil {
		t.Fatalf("create server cert: %v", err)
	}
	cert = tls.Certificate{
		Certificate: [][]byte{srvDER, caDER},
		PrivateKey:  srvKey,
	}
	return caPEM, cert
}

// newArticleExportProxy starts a CONNECT proxy that terminates TLS and
// dispatches HTTP requests by path. Paths containing /TweetDetail return a
// minimal valid TweetDetail response; all other paths return HTTP 502.
func newArticleExportProxy(t *testing.T, caPEM []byte, srvCert tls.Certificate) *httptest.Server {
	t.Helper()

	tlsConfig := &tls.Config{
		Certificates: []tls.Certificate{srvCert},
		MinVersion:   tls.VersionTLS12,
		NextProtos:   []string{"h2"},
	}

	// Create an HTTP/2 server handler
	h2Server := &http2.Server{}

	// Create a handler that dispatches by path
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var status int
		var body string
		if strings.Contains(r.URL.Path, "/TweetDetail") {
			status = http.StatusOK
			body = `{"data":{"threaded_conversation_with_injections_v2":{"instructions":[{"entries":[{"content":{"itemContent":{"itemType":"TimelineTweet","tweet_results":{"result":{"rest_id":"1234567890","legacy":{"full_text":"hello"}}}}}}]}]}}}`
			w.Header().Set("Content-Type", "application/json")
		} else {
			status = http.StatusBadGateway
			body = "proxy error"
		}
		w.WriteHeader(status)
		w.Write([]byte(body))
	})

	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodConnect {
			http.Error(w, "only CONNECT supported", http.StatusMethodNotAllowed)
			return
		}

		hj, ok := w.(http.Hijacker)
		if !ok {
			http.Error(w, "hijack not supported", http.StatusInternalServerError)
			return
		}
		conn, _, err := hj.Hijack()
		if err != nil {
			t.Logf("hijack error: %v", err)
			return
		}

		// Respond 200 Connection Established
		if _, err := fmt.Fprint(conn, "HTTP/1.1 200 Connection Established\r\n\r\n"); err != nil {
			conn.Close()
			return
		}

		// Terminate TLS
		tlsConn := tls.Server(conn, tlsConfig)
		if err := tlsConn.Handshake(); err != nil {
			t.Logf("TLS handshake error: %v", err)
			conn.Close()
			return
		}

		// Handle HTTP/2 connection
		h2Server.ServeConn(tlsConn, &http2.ServeConnOpts{
			Handler: handler,
		})
	}))

	return proxy
}

func TestArticleExportSurfacesAPIFailure(t *testing.T) {
	caPEM, srvCert := newTestCA(t, "x.com")

	// Write CA cert to a temp file so the client trusts it.
	caFile := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(caFile, caPEM, 0o600); err != nil {
		t.Fatalf("write CA cert: %v", err)
	}

	proxy := newArticleExportProxy(t, caPEM, srvCert)
	defer proxy.Close()

	cfgDir := t.TempDir()
	cfgPath := filepath.Join(cfgDir, "config.toml")
	cfgContent := "[request]\ndelay = 0\ntimeout = 5\nmax_retries = 0\n\n[network]\nproxy = \"" + proxy.URL + "\"\n"
	if err := os.WriteFile(cfgPath, []byte(cfgContent), 0o600); err != nil {
		t.Fatalf("write config.toml: %v", err)
	}

	exportPath := filepath.Join(t.TempDir(), "article.md")
	args := []string{"tweet", "view", "1234567890", "--export", exportPath}

	t.Setenv("XSH_CONFIG_DIR", cfgDir)
	t.Setenv("X_AUTH_TOKEN", "test_auth_token")
	t.Setenv("X_CT0", "test_ct0_token")
	t.Setenv("SSL_CERT_FILE", caFile)

	oldArgs := rootCmd.Flags().Args()
	defer rootCmd.SetArgs(oldArgs)
	oldJSON, oldYAML, oldCompact := jsonOutput, yamlOutput, compactMode
	defer func() { jsonOutput, yamlOutput, compactMode = oldJSON, oldYAML, oldCompact }()
	jsonOutput, yamlOutput, compactMode = false, false, false

	// Reset the export flag so it doesn't leak between tests.
	oldExport := exportArticle
	oldFormat := articleExportFormat
	defer func() { exportArticle = oldExport; articleExportFormat = oldFormat }()
	exportArticle = ""
	articleExportFormat = "markdown"

	rootCmd.SetArgs(args)

	// Capture output by redirecting os.Stdout and os.Stderr since
	// the command handlers use fmt.Println (which writes to os.Stdout)
	// rather than cobra's command output writer.
	oldStdout := os.Stdout
	oldStderr := os.Stderr
	rOut, wOut, _ := os.Pipe()
	rErr, wErr, _ := os.Pipe()
	os.Stdout = wOut
	os.Stderr = wErr

	err := ExecuteContext(context.Background(), strings.NewReader(""), io.Discard, io.Discard)

	wOut.Close()
	wErr.Close()
	os.Stdout = oldStdout
	os.Stderr = oldStderr

	var stdoutBuf, stderrBuf bytes.Buffer
	stdoutBuf.ReadFrom(rOut)
	stderrBuf.ReadFrom(rErr)

	combined := stdoutBuf.String() + stderrBuf.String()

	if err == nil {
		t.Fatalf("ExecuteContext(%v) returned nil error, want CommandError with exit=%d\noutput: %s", args, core.ExitError, combined)
	}
	var cmdErr *CommandError
	if !errors.As(err, &cmdErr) || ExitCode(err) != core.ExitError {
		t.Fatalf("ExecuteContext(%v) err=%v (exit=%d), want CommandError with exit=%d\noutput: %s", args, err, ExitCode(err), core.ExitError, combined)
	}

	if !strings.Contains(combined, "Failed to fetch article") {
		t.Errorf("output did not contain %q; got: %s", "Failed to fetch article", combined)
	}
	if strings.Contains(combined, "No article found") {
		t.Errorf("output unexpectedly contained %q; got: %s", "No article found", combined)
	}
}
