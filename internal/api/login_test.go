package api

import (
	"bytes"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"exa/internal/auth"
	"exa/internal/model"
)

func TestLoginByEmailAndLoginLog(t *testing.T) {
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })

	h, store, _, _, _ := setupTestAPI(t)
	const pw = "correct-horse-battery"
	hash, err := auth.HashPassword(pw)
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	for name, email := range map[string]string{"alice": "Alice@example.com", "bob": "shared@example.com", "carol": "shared@example.com", "noemail": ""} {
		if _, err := store.CreateUser(model.User{Username: name, Email: email, PasswordHash: hash, Role: model.UserRoleAdmin}); err != nil {
			t.Fatalf("CreateUser %s: %v", name, err)
		}
	}

	for _, tc := range []struct {
		name, login, password string
		want                  int
		log                   string
	}{
		{"username", "alice", pw, http.StatusOK, `msg="login successful" login=alice`},
		{"email any case", "alice@EXAMPLE.com", pw, http.StatusOK, `msg="login successful" login=alice@EXAMPLE.com`},
		{"wrong password", "alice@example.com", "nope", http.StatusUnauthorized, `reason="wrong password"`},
		{"unknown", "ghost@example.com", pw, http.StatusUnauthorized, `reason="unknown user"`},
		{"email shared by two users", "shared@example.com", pw, http.StatusUnauthorized, `reason="unknown user"`},
		{"blank does not match user without email", " ", pw, http.StatusUnauthorized, `reason="unknown user"`},
		{"log injection and size", "x\nlevel=INFO msg=forged" + strings.Repeat("A", 5000), pw, http.StatusUnauthorized, `reason="unknown user"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			buf.Reset()
			rec := doReq(t, h, http.MethodPost, "/api/v1/auth/login", map[string]string{"username": tc.login, "password": tc.password})
			if rec.Code != tc.want {
				t.Fatalf("expected %d, got %d %s", tc.want, rec.Code, rec.Body.String())
			}
			out := buf.String()
			if !strings.Contains(out, tc.log) || !strings.Contains(out, "ip=") {
				t.Fatalf("expected log containing %q and an ip, got %q", tc.log, out)
			}
			if strings.Contains(out, pw) || strings.Count(out, "\n") != 1 || len(out) > 600 {
				t.Fatalf("log must be one short line without the password, got %q", out)
			}
		})
	}
}
