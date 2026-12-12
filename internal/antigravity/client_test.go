package antigravity

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestTokenFormEncoding(t *testing.T) {
	const token = "1//token+with/special=characters"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.PostFormValue("refresh_token") != token ||
			r.PostFormValue("client_id") != clientID || r.PostFormValue("client_secret") != clientSecret ||
			r.PostFormValue("grant_type") != "refresh_token" {
			t.Error("incorrect token exchange request")
		}
		io.WriteString(w, `{"access_token":"access","expires_in":60}`)
	}))
	defer server.Close()
	client := NewClient()
	client.Endpoints.Token = server.URL
	got, err := client.refreshAccessToken(context.Background(), token)
	if err != nil || got.RefreshToken != token {
		t.Fatalf("expected the original refresh token to be preserved, got error %v", err)
	}
}
