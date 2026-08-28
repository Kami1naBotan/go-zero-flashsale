package svc

import (
	"context"
	"errors"
	"flashsale/pkg/database"
	"flashsale/pkg/faultinjection"
	"flashsale/pkg/messaging"
	"flashsale/services/seckill/rpc/internal/config"
	"flashsale/services/seckill/rpc/internal/model"
	"fmt"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
)

type ServiceContext struct {
	Config config.Config
	DB     *gorm.DB
	Redis  *redis.Client
	Rabbit *messaging.RabbitPublisher
	Kafka  *messaging.KafkaPublisher
	Faults *faultinjection.Injector
}

func NewServiceContext(c config.Config) *ServiceContext {
	if c.DatabaseDSN == "" {
		panic("database DSN is empty")
	}
	if c.CacheRedis.Addr == "" {
		panic("redis address is empty")
	}
	if c.RabbitMQ.URL == "" || c.RabbitMQ.Exchange == "" || c.RabbitMQ.Queue == "" || strings.TrimSpace(c.RabbitMQ.RoutingKey) == "" {
		panic("rabbitmq configuration is incomplete")
	}
	if len(c.Kafka.Brokers) == 0 || c.Kafka.Topic == "" {
		panic("kafka configuration is incomplete")
	}
	if c.ResultTTL <= 0 {
		c.ResultTTL = 30 * time.Minute
	}
	if c.AdmissionTTL <= 0 {
		c.AdmissionTTL = 24 * time.Hour
	}
	if c.CacheRedis.DialTimeout <= 0 {
		c.CacheRedis.DialTimeout = 2 * time.Second
	}
	if c.CacheRedis.ReadTimeout <= 0 {
		c.CacheRedis.ReadTimeout = 500 * time.Millisecond
	}
	if c.CacheRedis.WriteTimeout <= 0 {
		c.CacheRedis.WriteTimeout = 500 * time.Millisecond
	}
	if c.CacheRedis.PoolTimeout <= 0 {
		c.CacheRedis.PoolTimeout = time.Second
	}
	if c.CacheRedis.PoolSize <= 0 {
		c.CacheRedis.PoolSize = 64
	}
	if c.AdmissionRebuild.LockTTL <= 0 {
		c.AdmissionRebuild.LockTTL = 3 * time.Second
	}
	if c.AdmissionRebuild.WaitTimeout <= 0 {
		c.AdmissionRebuild.WaitTimeout = 800 * time.Millisecond
	}
	if c.AdmissionRebuild.PollInterval <= 0 {
		c.AdmissionRebuild.PollInterval = 25 * time.Millisecond
	}
	if c.AdmissionRebuild.ReconcileEvery <= 0 {
		c.AdmissionRebuild.ReconcileEvery = 10 * time.Second
	}

	rdb := redis.NewClient(&redis.Options{
		Addr:         c.CacheRedis.Addr,
		Password:     c.CacheRedis.Password,
		DB:           c.CacheRedis.DB,
		DialTimeout:  c.CacheRedis.DialTimeout,
		ReadTimeout:  c.CacheRedis.ReadTimeout,
		WriteTimeout: c.CacheRedis.WriteTimeout,
		PoolTimeout:  c.CacheRedis.PoolTimeout,
		PoolSize:     c.CacheRedis.PoolSize,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := rdb.Ping(ctx).Err(); err != nil {
		_ = rdb.Close()
		panic(fmt.Sprintf("connect to redis failed: %v", err))
	}

	db := database.MustOpen(c.DatabaseDSN)

	for _, table := range []any{
		"orders",
		"message_inbox",
		"order_command_outbox",
		"event_outbox",
	} {
		if !db.Migrator().HasTable(table) {
			_ = rdb.Close()
			_ = database.Close(db)
			panic(fmt.Sprintf("flashsale required database table is missing: %s", table))
		}
	}

	if !db.Migrator().HasColumn(&model.OrderCommandOutbox{}, "idempotency_key") {
		_ = rdb.Close()
		_ = database.Close(db)
		panic("database schema is outdated: order_command_outbox.idempotency_key is missing")
	}
	if !db.Migrator().HasColumn(&model.OrderCommandOutbox{}, "terminal_at") {
		_ = rdb.Close()
		_ = database.Close(db)
		panic("database schema is outdated: order_command_outbox.terminal_at is missing")
	}

	kafkaPublisher, err := messaging.NewKafkaPublisher(
		messaging.KafkaConfig{
			Brokers: c.Kafka.Brokers,
			Topic:   c.Kafka.Topic,
			Client:  c.Kafka.ClientID,
		},
	)
	if err != nil {
		_ = rdb.Close()
		_ = database.Close(db)
		panic(err)
	}

	return &ServiceContext{
		Config: c,
		DB:     db,
		Redis:  rdb,
		Rabbit: messaging.NewRabbitPublisher(
			messaging.RabbitConfig{
				URL:        c.RabbitMQ.URL,
				Exchange:   c.RabbitMQ.Exchange,
				Queue:      c.RabbitMQ.Queue,
				RoutingKey: c.RabbitMQ.RoutingKey,
			},
		),
		Kafka: kafkaPublisher,
		Faults: faultinjection.New(
			rdb,
			c.FaultInjection.Enabled,
			c.FaultInjection.Prefix,
		),
	}
}

func (s *ServiceContext) Close() error {
	var errs []error

	if s.Kafka != nil {
		if err := s.Kafka.Close(); err != nil {
			errs = append(errs, err)
		}
	}

	if s.Rabbit != nil {
		if err := s.Rabbit.Close(); err != nil {
			errs = append(errs, err)
		}
	}

	if s.Redis != nil {
		if err := s.Redis.Close(); err != nil {
			errs = append(errs, err)
		}
	}

	if err := database.Close(s.DB); err != nil {
		errs = append(errs, err)
	}

	return errors.Join(errs...)
}
