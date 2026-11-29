package services

import "testing"

// googleClaims trusts only a Google-verified email, falls back to the email for a
// missing name, and keeps a picture only when it's an https URL.
func TestGoogleClaims(t *testing.T) {
	// Happy path: verified email, name + https picture all pass through.
	email, name, photo, err := googleClaims(map[string]any{
		"email": "Ada@Example.com", "email_verified": true,
		"name": "Ada", "picture": "https://pic/a.png",
	})
	if err != nil || email != "ada@example.com" || name != "Ada" || photo == nil || *photo != "https://pic/a.png" {
		t.Fatalf("happy path: %q %q %v err=%v", email, name, photo, err)
	}

	// Unverified or missing email is rejected.
	if _, _, _, err := googleClaims(map[string]any{"email": "x@y.com", "email_verified": false}); err == nil {
		t.Fatal("unverified email should be rejected")
	}
	if _, _, _, err := googleClaims(map[string]any{"email_verified": true}); err == nil {
		t.Fatal("missing email should be rejected")
	}

	// Missing name falls back to the email; non-https picture is dropped.
	_, name, photo, err = googleClaims(map[string]any{
		"email": "b@y.com", "email_verified": true, "picture": "http://insecure/x.png",
	})
	if err != nil || name != "b@y.com" || photo != nil {
		t.Fatalf("fallbacks: name=%q photo=%v err=%v", name, photo, err)
	}
}
