package services

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

const qrTTL = 5 * time.Minute

// GenerateActivityQR returns a signed, time-limited QR token for the given user.
// Format: base64url(payload) + "." + base64url(hmac-sha256 signature)
// where payload = "<userID>:<unix_timestamp>"
func GenerateActivityQR(userID uint, secret string) string {
	payload := fmt.Sprintf("%d:%d", userID, time.Now().Unix())
	sig := qrHMAC(payload, secret)
	return base64.RawURLEncoding.EncodeToString([]byte(payload)) + "." +
		base64.RawURLEncoding.EncodeToString(sig)
}

// ValidateActivityQR parses and verifies a QR token, returning the userID.
// Returns an error if the signature is invalid or the token has expired.
func ValidateActivityQR(token string, secret string) (uint, error) {
	if secret == "" {
		return 0, errors.New("server misconfiguration: empty QR secret")
	}

	parts := strings.SplitN(token, ".", 2)
	if len(parts) != 2 {
		return 0, errors.New("invalid token format")
	}

	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return 0, errors.New("invalid token payload encoding")
	}
	sigBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return 0, errors.New("invalid token signature encoding")
	}

	payload := string(payloadBytes)
	if !hmac.Equal(sigBytes, qrHMAC(payload, secret)) {
		return 0, errors.New("invalid token signature")
	}

	segs := strings.SplitN(payload, ":", 2)
	if len(segs) != 2 {
		return 0, errors.New("invalid token payload")
	}
	uid, err := strconv.ParseUint(segs[0], 10, 64)
	if err != nil {
		return 0, errors.New("invalid token payload")
	}
	ts, err := strconv.ParseInt(segs[1], 10, 64)
	if err != nil {
		return 0, errors.New("invalid token payload")
	}
	if time.Since(time.Unix(ts, 0)) > qrTTL {
		return 0, errors.New("token expired")
	}

	return uint(uid), nil
}

func qrHMAC(payload string, secret string) []byte {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(payload))
	return mac.Sum(nil)
}
