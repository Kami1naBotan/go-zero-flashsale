package auth

import (
	"net/http/httptest"
	"testing"
)

func TestIssueAndUser(t *testing.T) {
	secret := "front-secret-for-flashsale"
	token, err := Issue("demo@example.com", secret, 60)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("Authorization", "Bearer "+token)
	user, err := User(r, secret)
	if err != nil {
		t.Fatal(err)
	}
	if user != "demo@example.com" {
		t.Fatalf("unexpected subject: %s", user)
	}
}
func TestIssueRejectsShortSecret(t *testing.T) {
	if _, err := Issue("demo@example.com", "short", 60); err == nil {
		t.Fatal("expected short secret to be rejected")
	}
}
