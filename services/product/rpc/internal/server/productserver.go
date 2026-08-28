package server

import (
	"context"
	"flashsale/services/product/rpc/internal/logic"
	"flashsale/services/product/rpc/internal/svc"
	productpb "flashsale/services/product/rpc/pb"
)

type ProductServer struct {
	productpb.UnimplementedProductServiceServer
	Svc *svc.ServiceContext
}

func NewProductServer(s *svc.ServiceContext) *ProductServer {
	return &ProductServer{Svc: s}
}

func (s *ProductServer) List(ctx context.Context, in *productpb.ProductListRequest) (*productpb.ProductListResponse, error) {
	return logic.List(ctx, s.Svc, in)
}

func (s *ProductServer) Add(ctx context.Context, in *productpb.ProductAddRequest) (*productpb.CommonResponse, error) {
	return logic.Add(ctx, s.Svc, in)
}

func (s *ProductServer) Delete(ctx context.Context, in *productpb.ProductDeleteRequest) (*productpb.CommonResponse, error) {
	return logic.Delete(ctx, s.Svc, in)
}

func (s *ProductServer) Update(ctx context.Context, in *productpb.ProductUpdateRequest) (*productpb.CommonResponse, error) {
	return logic.Update(ctx, s.Svc, in)
}

func (s *ProductServer) Get(ctx context.Context, in *productpb.ProductGetRequest) (*productpb.ProductGetResponse, error) {
	return logic.Get(ctx, s.Svc, in)
}
