package cmd

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/benoitpetit/xsh/core"
)

func TestTweetCommandsReturnNonZeroExitCodeOnAPIFailure(t *testing.T) {
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "proxy error", http.StatusBadGateway)
	}))
	defer proxy.Close()

	cfgDir := t.TempDir()
	cfgPath := filepath.Join(cfgDir, "config.toml")
	cfgContent := "[request]\ndelay = 0\ntimeout = 2\nmax_retries = 0\n\n[network]\nproxy = \"" + proxy.URL + "\"\n"
	if err := os.WriteFile(cfgPath, []byte(cfgContent), 0o600); err != nil {
		t.Fatalf("write config.toml: %v", err)
	}

	tests := []struct {
		name string
		args []string
	}{
		{name: "tweet view", args: []string{"tweet", "view", "1234567890"}},
		{name: "tweet post", args: []string{"tweet", "post", "--json", "--", "hello world"}},
		{name: "tweet delete", args: []string{"tweet", "delete", "--force", "1234567890"}},
		{name: "tweet like", args: []string{"tweet", "like", "1234567890"}},
		{name: "tweet unlike", args: []string{"tweet", "unlike", "1234567890"}},
		{name: "tweet retweet", args: []string{"tweet", "retweet", "1234567890"}},
		{name: "tweet unretweet", args: []string{"tweet", "unretweet", "1234567890"}},
		{name: "tweet bookmark", args: []string{"tweet", "bookmark", "1234567890"}},
		{name: "tweet unbookmark", args: []string{"tweet", "unbookmark", "1234567890"}},
		{name: "bookmarks", args: []string{"bookmarks"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("XSH_CONFIG_DIR", cfgDir)
			t.Setenv("X_AUTH_TOKEN", "test_auth_token")
			t.Setenv("X_CT0", "test_ct0_token")

			oldArgs := rootCmd.Flags().Args()
			defer rootCmd.SetArgs(oldArgs)
			oldJSON, oldYAML, oldCompact := jsonOutput, yamlOutput, compactMode
			defer func() { jsonOutput, yamlOutput, compactMode = oldJSON, oldYAML, oldCompact }()
			jsonOutput, yamlOutput, compactMode = false, false, false

			rootCmd.SetArgs(tt.args)

			var stdout, stderr bytes.Buffer
			err := ExecuteContext(context.Background(), strings.NewReader(""), &stdout, &stderr)
			if err == nil {
				t.Fatalf("ExecuteContext(%v) returned nil error, want ExitError (%d)", tt.args, core.ExitError)
			}
			var cmdErr *CommandError
			if !errors.As(err, &cmdErr) || ExitCode(err) != core.ExitError {
				t.Fatalf("ExecuteContext(%v) err=%v (exit=%d), want CommandError with exit=%d", tt.args, err, ExitCode(err), core.ExitError)
			}
		})
	}
}
