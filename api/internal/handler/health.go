package handler

import (
	"context"
	"flashsale/api/internal/svc"
	productpb "flashsale/services/product/rpc/pb"
	seckillpb "flashsale/services/seckill/rpc/pb"
	userpb "flashsale/services/user/rpc/pb"
	"net/http"
	"time"
)

func Health() http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, response{Code: http.StatusOK, Msg: "ok"})
	}
}

func Ready(s *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), time.Second*3)
		defer cancel()

		if _, err := s.User.FrontUserList(ctx, &userpb.FrontUserListRequest{CurrentPage: 1, PageSize: 1}); err != nil {
			writeJSON(w, http.StatusServiceUnavailable, response{Code: 503, Msg: "user-rpc not ready"})
			return
		}

		if _, err := s.Product.List(ctx, &productpb.ProductListRequest{CurrentPage: 1, PageSize: 1}); err != nil {
			writeJSON(w, http.StatusServiceUnavailable, response{Code: 503, Msg: "product-rpc not ready"})
			return
		}

		if _, err := s.FlashSale.FrontList(ctx, &seckillpb.FrontSeckillListRequest{CurrentPage: 1, PageSize: 1}); err != nil {
			writeJSON(w, http.StatusServiceUnavailable, response{Code: 503, Msg: "flash-sale RPC not ready"})
			return
		}

		writeJSON(w, http.StatusOK, response{Code: http.StatusOK, Msg: "ok"})

	}
}
