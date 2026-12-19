package cli

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/winstonajr/mestrion/internal/i18n"
)

func TestLatestReleaseEndpointIsDecoded(t *testing.T) {
	setUpdateTestLanguage(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("method = %s, want GET", r.Method)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"tag_name":"v9.8.7"}`))
	}))
	defer server.Close()

	tag, err := fetchLatestRelease(context.Background(), server.Client(), server.URL)
	if err != nil {
		t.Fatal(err)
	}
	if tag != "v9.8.7" {
		t.Fatalf("latest release = %q, want v9.8.7", tag)
	}
}

func TestUpdateHelpDoesNotContactGitHub(t *testing.T) {
	setUpdateTestLanguage(t)
	originalArgs := os.Args
	os.Args = []string{"msn"}
	t.Cleanup(func() { os.Args = originalArgs })
	var out, errOut strings.Builder
	if err := runUpdate(context.Background(), []string{"-h"}, &out, &errOut); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(errOut.String(), "checksum-verifying installers") {
		t.Fatalf("update help = %q", errOut.String())
	}
	if !strings.Contains(errOut.String(), "Usage: msn update") {
		t.Fatalf("update help did not use invoked command name: %q", errOut.String())
	}
}

func TestLatestReleaseRejectsBadResponses(t *testing.T) {
	setUpdateTestLanguage(t)
	tests := []struct {
		name       string
		status     int
		body       string
		wantErrSub string
	}{
		{"http error", http.StatusServiceUnavailable, "down", "HTTP 503"},
		{"invalid JSON", http.StatusOK, "{", "decode"},
		{"missing tag", http.StatusOK, `{}`, "empty release tag"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer server.Close()
			_, err := fetchLatestRelease(context.Background(), server.Client(), server.URL)
			if err == nil || !strings.Contains(err.Error(), tc.wantErrSub) {
				t.Fatalf("fetchLatestRelease() error = %v, want substring %q", err, tc.wantErrSub)
			}
		})
	}
}

func setUpdateTestLanguage(t *testing.T) {
	t.Helper()
	if err := i18n.SetOverride("en"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := i18n.SetOverride(""); err != nil {
			t.Error(err)
		}
	})
}
