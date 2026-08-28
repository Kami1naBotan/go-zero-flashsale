package handler

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"flashsale/api/internal/svc"
	seckillpb "flashsale/services/seckill/rpc/pb"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type paymentCreateRequest struct {
	OrderID string `json:"order_id"`
}

type paymentCallbackRequest struct {
	PaymentID             string `json:"payment_id"`
	ProviderTransactionID string `json:"provider_transaction_id"`
	Timestamp             string `json:"timestamp,omitempty"`
	Signature             string `json:"signature,omitempty"`
}

type mockPaymentRequest struct {
	OrderID               string `json:"order_id"`
	ProviderTransactionID string `json:"provider_transaction_id,omitempty"`
}

func CreatePayment(s *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		email, ok := requireUser(w, r, s)
		if !ok {
			return
		}
		var req paymentCreateRequest
		if err := decodeJSON(r, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, response{Code: http.StatusBadRequest, Msg: "JSON 参数错误"})
			return
		}

		resp, err := s.FlashSale.CreatePayment(r.Context(), &seckillpb.CreatePaymentRequest{
			OrderId:        strings.TrimSpace(req.OrderID),
			FrontUserEmail: email,
		})
		if err != nil {
			writeJSON(w, http.StatusServiceUnavailable, response{Code: http.StatusServiceUnavailable, Msg: "flash-sale RPC unavailable"})
			return
		}

		writeJSON(w, statusFromCode(resp.Code), resp)
	}
}

func PaymentCallback(s *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req paymentCallbackRequest

		if err := decodeJSON(r, &req); err != nil {
			writeJSON(
				w,
				http.StatusBadRequest,
				response{
					Code: 400,
					Msg:  "JSON 参数错误",
				},
			)
			return
		}

		paymentID := strings.TrimSpace(req.PaymentID)
		tradeID := strings.TrimSpace(req.ProviderTransactionID)

		timestamp := strings.TrimSpace(
			r.Header.Get("X-Payment-Timestamp"),
		)
		if timestamp == "" {
			timestamp = strings.TrimSpace(req.Timestamp)
		}

		signature := strings.TrimSpace(
			r.Header.Get("X-Payment-Signature"),
		)
		if signature == "" {
			signature = strings.TrimSpace(req.Signature)
		}

		if paymentID == "" ||
			tradeID == "" ||
			timestamp == "" ||
			signature == "" {

			writeJSON(
				w,
				http.StatusBadRequest,
				response{
					Code: 400,
					Msg:  "支付回调参数不完整",
				},
			)
			return
		}

		if !validPaymentSignature(
			s.Config.Payment.CallbackSecret,
			s.Config.Payment.CallbackMaxSkewSeconds,
			paymentID,
			tradeID,
			timestamp,
			signature,
		) {
			writeJSON(
				w,
				http.StatusUnauthorized,
				response{
					Code: 401,
					Msg:  "支付回调签名无效",
				},
			)
			return
		}

		resp, err := s.FlashSale.PaymentCallback(
			r.Context(),
			&seckillpb.PaymentCallbackRequest{
				PaymentId:       paymentID,
				ProviderTradeId: tradeID,
			},
		)
		if err != nil {
			writeJSON(
				w,
				http.StatusServiceUnavailable,
				response{
					Code: 503,
					Msg:  "flash-sale RPC unavailable",
				},
			)
			return
		}

		writeJSON(
			w,
			statusFromCode(resp.Code),
			resp,
		)
	}
}

func MockPayment(s *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.Config.Payment.EnableMock {
			writeJSON(w, http.StatusNotFound, response{Code: http.StatusNotFound, Msg: "模拟支付未启用"})
			return
		}
		email, ok := requireUser(w, r, s)
		if !ok {
			return
		}
		var req mockPaymentRequest
		if err := decodeJSON(r, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, response{Code: http.StatusBadRequest, Msg: "JSON 参数错误"})
			return
		}
		payment, err := s.FlashSale.CreatePayment(r.Context(), &seckillpb.CreatePaymentRequest{
			OrderId:        strings.TrimSpace(req.OrderID),
			FrontUserEmail: email,
		})
		if err != nil {
			writeJSON(w, http.StatusServiceUnavailable, response{Code: http.StatusServiceUnavailable, Msg: "flash-sale RPC unavailable"})
			return
		}
		if payment.Code != http.StatusOK {
			writeJSON(w, statusFromCode(payment.Code), payment)
			return
		}
		tradeID := strings.TrimSpace(req.ProviderTransactionID)
		if tradeID == "" {
			tradeID = fmt.Sprintf("mock-%d-%s", time.Now().UnixNano(), payment.PaymentId)
		}
		paid, err := s.FlashSale.PaymentCallback(r.Context(), &seckillpb.PaymentCallbackRequest{
			PaymentId:       payment.PaymentId,
			ProviderTradeId: tradeID,
		})
		if err != nil {
			writeJSON(w, http.StatusServiceUnavailable, response{Code: http.StatusServiceUnavailable, Msg: "flash-sale RPC unavailable"})
			return
		}
		status := "PENDING"
		if paid.Code == http.StatusOK {
			status = "PAID"
		}
		writeJSON(w, statusFromCode(paid.Code), map[string]any{
			"code":                    paid.Code,
			"msg":                     paid.Msg,
			"payment_id":              payment.PaymentId,
			"provider_transaction_id": tradeID,
			"status":                  status,
		})
	}
}

func validPaymentSignature(secret string, maxSkewSeconds int64, paymentID, tradeID, timestamp, signature string) bool {
	if len(secret) < 16 {
		return false
	}
	ts, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil {
		return false
	}
	if maxSkewSeconds <= 0 {
		maxSkewSeconds = 300
	}
	delta := time.Now().Unix() - ts
	if delta < 0 {
		delta = -delta
	}
	if delta > maxSkewSeconds {
		return false
	}
	provided, err := hex.DecodeString(signature)
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(paymentID + "\n" + tradeID + "\n" + timestamp))
	return hmac.Equal(provided, mac.Sum(nil))
}
