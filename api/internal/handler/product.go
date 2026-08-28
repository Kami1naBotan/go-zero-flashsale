package handler

import (
	"flashsale/api/internal/svc"
	productpb "flashsale/services/product/rpc/pb"
	"net/http"
)

type productWriteRequest struct {
	ID            int32   `json:"id"`
	Name          string  `json:"name"`
	Price         float32 `json:"price"`
	StockQuantity int32   `json:"stock_quantity"`
	Unit          string  `json:"unit"`
	ImageURL      string  `json:"image_url"`
	Description   string  `json:"description"`
}

type idRequest struct {
	ID int32 `json:"id"`
}

func ProductList(s *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		resp, err := s.Product.List(r.Context(), &productpb.ProductListRequest{
			CurrentPage: parseInt32(query.Get("page"), 1),
			PageSize:    parseInt32(query.Get("page_size"), 10),
		})
		if err != nil {
			writeJSON(w, http.StatusServiceUnavailable, response{Code: http.StatusServiceUnavailable, Msg: "product-rpc call failed"})
			return
		}

		products := make([]map[string]any, 0, len(resp.Products))
		for _, item := range resp.Products {
			products = append(products, productView(item))
		}
		writeJSON(w, statusFromCode(resp.Code), map[string]any{
			"code":      resp.Code,
			"msg":       resp.Msg,
			"products":  products,
			"total":     resp.Total,
			"page":      resp.Current,
			"page_size": resp.PageSize,
		})
	}
}

func ProductGet(s *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		resp, err := s.Product.Get(r.Context(), &productpb.ProductGetRequest{Id: parseInt32(r.URL.Query().Get("id"), 0)})
		if err != nil {
			writeJSON(w, http.StatusServiceUnavailable, response{Code: http.StatusServiceUnavailable, Msg: "product-rpc call failed"})
			return
		}
		writeJSON(w, statusFromCode(resp.Code), map[string]any{
			"code":    resp.Code,
			"msg":     resp.Msg,
			"product": productView(resp.Product),
		})
	}
}

func ProductAdd(s *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := requireAdmin(w, r, s); !ok {
			return
		}
		var req productWriteRequest
		if err := decodeJSON(r, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, response{Code: http.StatusBadRequest, Msg: "JSON 参数错误"})
			return
		}
		resp, err := s.Product.Add(r.Context(), &productpb.ProductAddRequest{
			Name:  req.Name,
			Price: req.Price,
			Num:   req.StockQuantity,
			Unit:  req.Unit,
			Pic:   req.ImageURL,
			Desc:  req.Description,
		})
		if err != nil {
			writeJSON(w, http.StatusServiceUnavailable, response{Code: http.StatusServiceUnavailable, Msg: "product-rpc call failed"})
			return
		}
		writeJSON(w, statusFromCode(resp.Code), resp)
	}
}

func ProductDelete(s *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := requireAdmin(w, r, s); !ok {
			return
		}
		var req idRequest
		if err := decodeJSON(r, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, response{Code: http.StatusBadRequest, Msg: "JSON 参数错误"})
			return
		}
		resp, err := s.Product.Delete(r.Context(), &productpb.ProductDeleteRequest{Id: req.ID})
		if err != nil {
			writeJSON(w, http.StatusServiceUnavailable, response{Code: http.StatusServiceUnavailable, Msg: "product-rpc call failed"})
			return
		}
		writeJSON(w, statusFromCode(resp.Code), resp)
	}
}

func ProductUpdate(s *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := requireAdmin(w, r, s); !ok {
			return
		}
		var req productWriteRequest
		if err := decodeJSON(r, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, response{Code: http.StatusBadRequest, Msg: "JSON 参数错误"})
			return
		}
		resp, err := s.Product.Update(r.Context(), &productpb.ProductUpdateRequest{
			Id:    req.ID,
			Name:  req.Name,
			Price: req.Price,
			Num:   req.StockQuantity,
			Unit:  req.Unit,
			Pic:   req.ImageURL,
			Desc:  req.Description,
		})
		if err != nil {
			writeJSON(w, http.StatusServiceUnavailable, response{Code: http.StatusServiceUnavailable, Msg: "product-rpc call failed"})
			return
		}
		writeJSON(w, statusFromCode(resp.Code), resp)
	}
}
