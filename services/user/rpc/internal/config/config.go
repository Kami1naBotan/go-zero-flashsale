package config

import "github.com/zeromicro/go-zero/zrpc"

type Config struct {
	zrpc.RpcServerConf
	DatabaseDSN string
	CacheRedis  RedisConfig
	Mail        MailConfig
}

type RedisConfig struct {
	Addr     string
	Password string
	DB       int
}

type MailConfig struct {
	Mode       string
	Host       string
	Port       int
	Username   string
	Password   string
	From       string
	Subject    string
	ExposeCode bool
}
