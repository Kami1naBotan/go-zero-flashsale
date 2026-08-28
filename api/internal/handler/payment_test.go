package handler

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"testing"
	"time"
)

func signPayment(secret, paymentID, tradeID, timestamp string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(paymentID + "\n" + tradeID + "\n" + timestamp))
	return hex.EncodeToString(mac.Sum(nil))
}
func TestValidPaymentSignature(t *testing.T) {
	secret := "flashsale-payment-secret"
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	sig := signPayment(secret, "pay-1", "trade-1", ts)
	if !validPaymentSignature(secret, 300, "pay-1", "trade-1", ts, sig) {
		t.Fatal("expected signature to validate")
	}
	if validPaymentSignature(secret, 300, "pay-1", "trade-tampered", ts, sig) {
		t.Fatal("tampered trade id must fail")
	}
}

func TestPaymentSignatureRejectsStaleTimestamp(t *testing.T) {
	secret := "flashsale-payment-secret"
	ts := strconv.FormatInt(time.Now().Add(-10*time.Minute).Unix(), 10)
	sig := signPayment(secret, "pay-1", "trade-1", ts)
	if validPaymentSignature(secret, 300, "pay-1", "trade-1", ts, sig) {
		t.Fatal("stale callback must fail")
	}
}
