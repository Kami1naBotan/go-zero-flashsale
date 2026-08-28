package server

import (
	"context"
	"flashsale/services/seckill/rpc/internal/logic"
	"flashsale/services/seckill/rpc/internal/svc"
	seckillpb "flashsale/services/seckill/rpc/pb"
)

type SeckillServer struct {
	seckillpb.UnimplementedSeckillServiceServer
	Svc *svc.ServiceContext
}

func NewSeckillServer(s *svc.ServiceContext) *SeckillServer {
	return &SeckillServer{Svc: s}
}

func (s *SeckillServer) List(ctx context.Context, in *seckillpb.SeckillListRequest) (*seckillpb.SeckillListResponse, error) {
	return logic.List(ctx, s.Svc, in)
}

func (s *SeckillServer) Products(ctx context.Context, in *seckillpb.ProductOptionsRequest) (*seckillpb.ProductOptionsResponse, error) {
	return logic.Products(ctx, s.Svc, in)
}

func (s *SeckillServer) Add(ctx context.Context, in *seckillpb.SeckillAddRequest) (*seckillpb.CommonResponse, error) {
	return logic.Add(ctx, s.Svc, in)
}

func (s *SeckillServer) Delete(ctx context.Context, in *seckillpb.SeckillDeleteRequest) (*seckillpb.CommonResponse, error) {
	return logic.Delete(ctx, s.Svc, in)
}

func (s *SeckillServer) Update(ctx context.Context, in *seckillpb.SeckillUpdateRequest) (*seckillpb.CommonResponse, error) {
	return logic.Update(ctx, s.Svc, in)
}

func (s *SeckillServer) Get(ctx context.Context, in *seckillpb.SeckillGetRequest) (*seckillpb.SeckillGetResponse, error) {
	return logic.Get(ctx, s.Svc, in)
}

func (s *SeckillServer) FrontList(ctx context.Context, in *seckillpb.FrontSeckillListRequest) (*seckillpb.FrontSeckillListResponse, error) {
	return logic.FrontList(ctx, s.Svc, in)
}

func (s *SeckillServer) FrontDetail(ctx context.Context, in *seckillpb.SeckillGetRequest) (*seckillpb.FrontSeckillDetailResponse, error) {
	return logic.FrontDetail(ctx, s.Svc, in)
}

func (s *SeckillServer) SubmitOrder(ctx context.Context, in *seckillpb.SubmitOrderRequest) (*seckillpb.SubmitOrderResponse, error) {
	return logic.SubmitOrder(ctx, s.Svc, in)
}

func (s *SeckillServer) GetOrderResult(ctx context.Context, in *seckillpb.OrderResultRequest) (*seckillpb.OrderResultResponse, error) {
	return logic.GetOrderResult(ctx, s.Svc, in)
}

func (s *SeckillServer) CreatePayment(ctx context.Context, in *seckillpb.CreatePaymentRequest) (*seckillpb.PaymentResponse, error) {
	return logic.CreatePayment(ctx, s.Svc, in)
}

func (s *SeckillServer) PaymentCallback(ctx context.Context, in *seckillpb.PaymentCallbackRequest) (*seckillpb.CommonResponse, error) {
	return logic.PaymentCallback(ctx, s.Svc, in)
}
