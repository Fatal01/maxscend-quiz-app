package services_test

import (
	"strings"
	"testing"

	"quiz-app/services"
)

func TestGenerateActivityQR_Format(t *testing.T) {
	token := services.GenerateActivityQR(42, "secret")
	// token must contain exactly one dot separator
	if strings.Count(token, ".") != 1 {
		t.Errorf("expected token with one dot, got: %q", token)
	}
}

func TestValidateActivityQR_RoundTrip(t *testing.T) {
	secret := "test-secret"
	userID := uint(99)

	token := services.GenerateActivityQR(userID, secret)
	gotID, err := services.ValidateActivityQR(token, secret)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotID != userID {
		t.Errorf("expected userID %d, got %d", userID, gotID)
	}
}

func TestValidateActivityQR_WrongSecret(t *testing.T) {
	token := services.GenerateActivityQR(1, "secret-a")
	_, err := services.ValidateActivityQR(token, "secret-b")
	if err == nil {
		t.Fatal("expected error for wrong secret, got nil")
	}
}

func TestValidateActivityQR_Tampered(t *testing.T) {
	token := services.GenerateActivityQR(1, "secret")
	// Flip a character in the payload part
	parts := strings.SplitN(token, ".", 2)
	tampered := parts[0][:4] + "AAAA" + parts[0][8:] + "." + parts[1]
	_, err := services.ValidateActivityQR(tampered, "secret")
	if err == nil {
		t.Fatal("expected error for tampered token, got nil")
	}
}

func TestValidateActivityQR_MalformedToken(t *testing.T) {
	_, err := services.ValidateActivityQR("notavalidtoken", "secret")
	if err == nil {
		t.Fatal("expected error for malformed token, got nil")
	}
}
