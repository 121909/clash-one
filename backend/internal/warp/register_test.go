package warp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRegisterWithClient(t *testing.T) {
	var patchSeen bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/reg" {
			if r.Header.Get("User-Agent") != "WARP for Android" || r.Header.Get("CF-Client-Version") == "" {
				t.Fatal("registration headers missing")
			}
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body["key_type"] != "curve25519" || body["tunnel_type"] != "wireguard" {
				t.Fatal("registration body missing fields")
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "test-device", "token": "test-token", "config": map[string]any{"peers": []any{map[string]any{"public_key": "cGVlci1rZXk="}}, "interface": map[string]any{"addresses": map[string]any{"v4": "192.0.2.1/32", "v6": "2001:db8::1/128"}}}})
			return
		}
		if r.Method == http.MethodPatch && r.URL.Path == "/reg/test-device" {
			patchSeen = true
			if r.Header.Get("Authorization") != "Bearer test-token" {
				t.Fatal("authorization missing")
			}
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["key_type"] != "secp256r1" || body["tunnel_type"] != "masque" {
				t.Fatal("masque body missing fields")
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"config": map[string]any{"peers": []any{map[string]any{"public_key": "cGVlci1rZXk="}}, "interface": map[string]any{"addresses": map[string]any{"v4": "192.0.2.1/32", "v6": "2001:db8::1/128"}}}})
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	identity, err := RegisterWithClient(context.Background(), srv.Client(), srv.URL, "test device")
	if err != nil || !patchSeen {
		t.Fatalf("registration failed: %v", err)
	}
	if identity.PrivateKey == "" || identity.PublicKey != "cGVlci1rZXk=" || identity.IP != "192.0.2.1" || identity.IPv6 != "2001:db8::1" {
		t.Fatalf("unexpected identity")
	}
}

func TestRegisterErrorsAreRedacted(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			_, _ = w.Write([]byte(`{"id":"test-device","token":"test-token","config":{"peers":[{"public_key":"cGVlci1rZXk="}],"interface":{"addresses":{"v4":"192.0.2.1/32","v6":"2001:db8::1/128"}}}}`))
			return
		}
		_, _ = w.Write([]byte(`{"config":{"peers":[]}}`))
	}))
	defer srv.Close()
	_, err := RegisterWithClient(context.Background(), srv.Client(), srv.URL, "test")
	if err == nil || strings.Contains(err.Error(), "test-token") || strings.Contains(err.Error(), "private") {
		t.Fatalf("unsafe error: %v", err)
	}
}

func TestRegister429(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusTooManyRequests) }))
	defer srv.Close()
	_, err := RegisterWithClient(context.Background(), srv.Client(), srv.URL, "test")
	status, ok := err.(*StatusError)
	if !ok || status.Code != http.StatusTooManyRequests {
		t.Fatalf("want StatusError 429, got %T %v", err, err)
	}
}
