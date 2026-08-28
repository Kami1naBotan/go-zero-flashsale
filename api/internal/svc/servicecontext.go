package svc

import (
	"flashsale/api/internal/config"
	"flashsale/pkg/stability"
	productpb "flashsale/services/product/rpc/pb"
	seckillpb "flashsale/services/seckill/rpc/pb"
	userpb "flashsale/services/user/rpc/pb"
	"time"

	"github.com/zeromicro/go-zero/zrpc"
)

type ServiceContext struct {
	Config    config.Config
	User      userpb.UserClient
	Product   productpb.ProductServiceClient
	FlashSale seckillpb.SeckillServiceClient

	FlashSaleGate    *stability.Gate
	FlashSaleBreaker *stability.Breaker
}

func NewServiceContext(c config.Config) *ServiceContext {
	if c.Stability.FlashSaleMaxInflight <= 0 {
		c.Stability.FlashSaleMaxInflight = 128
	}
	if c.Stability.FlashSaleRPCTimeout <= 0 {
		c.Stability.FlashSaleRPCTimeout = 2 * time.Second
	}
	if c.Stability.BreakerFailures <= 0 {
		c.Stability.BreakerFailures = 5
	}
	if c.Stability.BreakerOpenFor <= 0 {
		c.Stability.BreakerOpenFor = 5 * time.Second
	}

	userClient := zrpc.MustNewClient(c.UserRpc)
	productClient := zrpc.MustNewClient(c.ProductRpc)
	seckillClient := zrpc.MustNewClient(c.FlashSaleRpc)

	return &ServiceContext{
		Config:        c,
		User:          userpb.NewUserClient(userClient.Conn()),
		Product:       productpb.NewProductServiceClient(productClient.Conn()),
		FlashSale:     seckillpb.NewSeckillServiceClient(seckillClient.Conn()),
		FlashSaleGate: stability.NewGate(c.Stability.FlashSaleMaxInflight),
		FlashSaleBreaker: stability.NewBreaker(
			c.Stability.BreakerFailures,
			c.Stability.BreakerOpenFor,
		),
	}
}
