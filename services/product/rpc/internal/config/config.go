package config

import (
	"time"

	"github.com/zeromicro/go-zero/zrpc"
)

type Config struct {
	zrpc.RpcServerConf
	DatabaseDSN string
	CacheRedis  RedisConfig
	Cache       CacheConfig
}

type RedisConfig struct {
	Addr         string
	Password     string
	DB           int
	DialTimeout  time.Duration
	ReadTimeout  time.Duration
	WriteTimeout time.Duration
	PoolTimeout  time.Duration
	PoolSize     int
}

type CacheConfig struct {
	ProductTTL     time.Duration
	NegativeTTL    time.Duration
	RebuildLockTTL time.Duration
	WaitTimeout    time.Duration
}
