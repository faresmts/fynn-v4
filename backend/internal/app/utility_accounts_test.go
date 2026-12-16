package app

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUtilityAccountAccessIsPrivateAndRequiresCSRF(t *testing.T) {
	f := setup(t)
	config := filepath.Join(t.TempDir(), "utility-accounts.json")
	if err := os.WriteFile(config, []byte(`{"owner_id":1,"household_id":1,"internet":{"username":"demo-user","password":"fixture-secret"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MF_UTILITY_CREDENTIALS_FILE", config)
	f.handler = New(f.db, "http://localhost", true, false).Handler(t.TempDir())
	path := "/api/v1/utility-accounts/internet/access"

	response := f.request("POST", path, nil, "")
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "fixture-secret") ||
		response.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("authorized access failed: status=%d, cache=%s", response.Code, response.Header().Get("Cache-Control"))
	}

	csrf := f.csrf
	f.csrf = ""
	if response = f.request("POST", path, nil, ""); response.Code != http.StatusForbidden {
		t.Fatal(response.Code)
	}
	f.csrf = csrf
	f.login("marina@test.local", "other-test-password")
	if response = f.request("POST", path, nil, ""); response.Code != http.StatusNotFound ||
		strings.Contains(response.Body.String(), "fixture-secret") {
		t.Fatalf("another household member received access: status=%d", response.Code)
	}
	f.cookie = nil
	if response = f.request("POST", path, nil, ""); response.Code != http.StatusUnauthorized {
		t.Fatal(response.Code)
	}
}
