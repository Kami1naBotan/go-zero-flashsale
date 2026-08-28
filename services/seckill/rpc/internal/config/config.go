package config

import (
	"time"

	"github.com/zeromicro/go-zero/zrpc"
)

type Config struct {
	zrpc.RpcServerConf

	DatabaseDSN string

	CacheRedis RedisConfig

	RabbitMQ RabbitMQConfig

	Kafka KafkaConfig

	ResultTTL    time.Duration
	AdmissionTTL time.Duration

	AdmissionRebuild AdmissionRebuildConfig

	FaultInjection FaultInjectionConfig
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

type RabbitMQConfig struct {
	URL        string
	Exchange   string
	Queue      string
	RoutingKey string
}

type KafkaConfig struct {
	Brokers  []string
	Topic    string
	ClientID string
}

type AdmissionRebuildConfig struct {
	LockTTL        time.Duration
	WaitTimeout    time.Duration
	PollInterval   time.Duration
	ReconcileEvery time.Duration
}

type FaultInjectionConfig struct {
	Enabled bool
	Prefix  string
}
