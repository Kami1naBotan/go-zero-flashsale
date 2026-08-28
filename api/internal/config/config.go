package config

import (
	"time"

	"github.com/zeromicro/go-zero/rest"
	"github.com/zeromicro/go-zero/zrpc"
)

type Config struct {
	rest.RestConf
	UserRpc            zrpc.RpcClientConf
	ProductRpc         zrpc.RpcClientConf
	FlashSaleRpc       zrpc.RpcClientConf
	Stability          StabilityConfig
	Auth               AuthConfig
	Payment            PaymentConfig
	CORSAllowedOrigins []string
}

type StabilityConfig struct {
	FlashSaleMaxInflight int
	FlashSaleRPCTimeout  time.Duration
	BreakerFailures      int
	BreakerOpenFor       time.Duration
}

type AuthConfig struct {
	AdminSecret   string
	UserSecret    string
	ExpireSeconds int64
}

type PaymentConfig struct {
	CallbackSecret         string
	CallbackMaxSkewSeconds int64
	EnableMock             bool
}
