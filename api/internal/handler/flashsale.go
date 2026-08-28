package handler

import (
	"context"
	"flashsale/api/internal/svc"
	seckillpb "flashsale/services/seckill/rpc/pb"
	"net/http"
	"time"
)

type flashSaleWriteRequest struct {
	ID            int32   `json:"id"`
	Name          string  `json:"name"`
	Price         float32 `json:"price"`
	StockQuantity int32   `json:"stock_quantity"`
	ProductID     int32   `json:"product_id"`
	StartTime     string  `json:"start_time"`
	EndTime       string  `json:"end_time"`
}

type submitOrderRequest struct {
	FlashSaleID    int32  `json:"flash_sale_id"`
	IdempotencyKey string `json:"idempotency_key"`
}

func FlashSaleList(s *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := requireAdmin(w, r, s); !ok {
			return
		}
		q := r.URL.Query()
		resp, err := s.FlashSale.List(r.Context(), &seckillpb.SeckillListRequest{
			CurrentPage: parseInt32(q.Get("page"), 1),
			PageSize:    parseInt32(q.Get("page_size"), 10),
		})
		if err != nil {
			writeJSON(w, http.StatusServiceUnavailable, response{Code: http.StatusServiceUnavailable, Msg: "flash-sale RPC unavailable"})
			return
		}
		items := make([]map[string]any, 0, len(resp.Seckills))
		for _, item := range resp.Seckills {
			items = append(items, flashSaleView(item))
		}
		writeJSON(w, statusFromCode(resp.Code), map[string]any{
			"code":        resp.Code,
			"msg":         resp.Msg,
			"flash_sales": items,
			"total":       resp.Total,
			"page":        resp.Current,
			"page_size":   resp.PageSize,
		})
	}
}

func FlashSaleProducts(s *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := requireAdmin(w, r, s); !ok {
			return
		}
		resp, err := s.FlashSale.Products(r.Context(), &seckillpb.ProductOptionsRequest{})
		if err != nil {
			writeJSON(w, http.StatusServiceUnavailable, response{Code: http.StatusServiceUnavailable, Msg: "flash-sale RPC unavailable"})
			return
		}
		items := make([]map[string]any, 0, len(resp.Products))
		for _, item := range resp.Products {
			items = append(items, map[string]any{"id": item.Id, "name": item.Pname})
		}
		writeJSON(w, statusFromCode(resp.Code), map[string]any{"code": resp.Code, "msg": resp.Msg, "products": items})
	}
}

func FlashSaleAdd(s *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := requireAdmin(w, r, s); !ok {
			return
		}
		var req flashSaleWriteRequest
		if err := decodeJSON(r, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, response{Code: http.StatusBadRequest, Msg: "JSON 参数错误"})
			return
		}
		resp, err := s.FlashSale.Add(r.Context(), &seckillpb.SeckillAddRequest{
			Name: req.Name, Price: req.Price, Num: req.StockQuantity, Pid: req.ProductID,
			StartTime: req.StartTime, EndTime: req.EndTime,
		})
		if err != nil {
			writeJSON(w, http.StatusServiceUnavailable, response{Code: http.StatusServiceUnavailable, Msg: "flash-sale RPC unavailable"})
			return
		}
		writeJSON(w, statusFromCode(resp.Code), resp)
	}
}

func FlashSaleDelete(s *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := requireAdmin(w, r, s); !ok {
			return
		}
		var req idRequest
		if err := decodeJSON(r, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, response{Code: http.StatusBadRequest, Msg: "JSON 参数错误"})
			return
		}
		resp, err := s.FlashSale.Delete(r.Context(), &seckillpb.SeckillDeleteRequest{Id: req.ID})
		if err != nil {
			writeJSON(w, http.StatusServiceUnavailable, response{Code: http.StatusServiceUnavailable, Msg: "flash-sale RPC unavailable"})
			return
		}
		writeJSON(w, statusFromCode(resp.Code), resp)
	}
}

func FlashSaleUpdate(s *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := requireAdmin(w, r, s); !ok {
			return
		}
		var req flashSaleWriteRequest
		if err := decodeJSON(r, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, response{Code: http.StatusBadRequest, Msg: "JSON 参数错误"})
			return
		}
		resp, err := s.FlashSale.Update(r.Context(), &seckillpb.SeckillUpdateRequest{
			Id: req.ID, Name: req.Name, Price: req.Price, Num: req.StockQuantity, Pid: req.ProductID,
			StartTime: req.StartTime, EndTime: req.EndTime,
		})
		if err != nil {
			writeJSON(w, http.StatusServiceUnavailable, response{Code: http.StatusServiceUnavailable, Msg: "flash-sale RPC unavailable"})
			return
		}
		writeJSON(w, statusFromCode(resp.Code), resp)
	}
}

func FlashSaleGet(s *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := requireAdmin(w, r, s); !ok {
			return
		}
		resp, err := s.FlashSale.Get(r.Context(), &seckillpb.SeckillGetRequest{Id: parseInt32(r.URL.Query().Get("id"), 0)})
		if err != nil {
			writeJSON(w, http.StatusServiceUnavailable, response{Code: http.StatusServiceUnavailable, Msg: "flash-sale RPC unavailable"})
			return
		}
		products := make([]map[string]any, 0, len(resp.ProductsNo))
		for _, item := range resp.ProductsNo {
			products = append(products, map[string]any{"id": item.Id, "name": item.Pname})
		}
		writeJSON(w, statusFromCode(resp.Code), map[string]any{
			"code": resp.Code, "msg": resp.Msg, "flash_sale": flashSaleView(resp.Seckill), "products": products,
		})
	}
}

func PublicFlashSaleList(s *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		resp, err := s.FlashSale.FrontList(r.Context(), &seckillpb.FrontSeckillListRequest{
			CurrentPage: parseInt32(q.Get("page"), 1), PageSize: parseInt32(q.Get("page_size"), 8),
		})
		if err != nil {
			writeJSON(w, http.StatusServiceUnavailable, response{Code: http.StatusServiceUnavailable, Msg: "flash-sale RPC unavailable"})
			return
		}
		items := make([]map[string]any, 0, len(resp.SeckillList))
		for _, item := range resp.SeckillList {
			items = append(items, flashSaleView(item))
		}
		writeJSON(w, statusFromCode(resp.Code), map[string]any{
			"code": resp.Code, "msg": resp.Msg, "flash_sales": items,
			"page": resp.Current, "page_size": resp.PageSize, "total_pages": resp.TotalPage,
		})
	}
}

func PublicFlashSaleDetail(s *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		resp, err := s.FlashSale.FrontDetail(r.Context(), &seckillpb.SeckillGetRequest{Id: parseInt32(r.URL.Query().Get("id"), 0)})
		if err != nil {
			writeJSON(w, http.StatusServiceUnavailable, response{Code: http.StatusServiceUnavailable, Msg: "flash-sale RPC unavailable"})
			return
		}
		writeJSON(w, statusFromCode(resp.Code), map[string]any{"code": resp.Code, "msg": resp.Msg, "flash_sale": flashSaleView(resp.Seckill)})
	}
}

func SubmitOrder(s *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		email, ok := requireUser(w, r, s)
		if !ok {
			return
		}
		var req submitOrderRequest
		if err := decodeJSON(r, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, response{Code: http.StatusBadRequest, Msg: "JSON 参数错误"})
			return
		}
		if !s.FlashSaleGate.TryAcquire() {
			writeJSON(w, http.StatusTooManyRequests, response{Code: http.StatusTooManyRequests, Msg: "秒杀请求过多，请稍后重试"})
			return
		}
		defer s.FlashSaleGate.Release()
		if !s.FlashSaleBreaker.Allow(time.Now()) {
			writeJSON(w, http.StatusServiceUnavailable, response{Code: http.StatusServiceUnavailable, Msg: "秒杀服务暂时熔断，请稍后重试"})
			return
		}
		timeout := s.Config.Stability.FlashSaleRPCTimeout
		if timeout <= 0 {
			timeout = 2 * time.Second
		}
		ctx, cancel := context.WithTimeout(r.Context(), timeout)
		defer cancel()
		resp, err := s.FlashSale.SubmitOrder(ctx, &seckillpb.SubmitOrderRequest{
			Id: req.FlashSaleID, FrontUserEmail: email, RequestId: req.IdempotencyKey,
		})
		if err != nil {
			s.FlashSaleBreaker.Failure(time.Now())
			writeJSON(w, http.StatusServiceUnavailable, response{Code: http.StatusServiceUnavailable, Msg: "flash-sale RPC unavailable"})
			return
		}
		s.FlashSaleBreaker.Success()
		writeJSON(w, statusFromCode(resp.Code), resp)
	}
}

func OrderResult(s *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		email, ok := requireUser(w, r, s)
		if !ok {
			return
		}
		resp, err := s.FlashSale.GetOrderResult(r.Context(), &seckillpb.OrderResultRequest{
			FrontUserEmail: email, SeckillId: parseInt32(r.URL.Query().Get("flash_sale_id"), 0),
		})
		if err != nil {
			writeJSON(w, http.StatusServiceUnavailable, response{Code: http.StatusServiceUnavailable, Msg: "flash-sale RPC unavailable"})
			return
		}
		writeJSON(w, statusFromCode(resp.Code), resp)
	}
}
