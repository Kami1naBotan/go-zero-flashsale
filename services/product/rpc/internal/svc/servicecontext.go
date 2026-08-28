package svc

import (
	"errors"
	"flashsale/pkg/database"
	"flashsale/services/product/rpc/internal/config"
	"time"

	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
)

type ServiceContext struct {
	Config config.Config
	DB     *gorm.DB
	Redis  *redis.Client
}

func NewServiceContext(c config.Config) *ServiceContext {
	if c.DatabaseDSN == "" {
		panic("database DSN is empty")
	}
	if c.CacheRedis.Addr == "" {
		panic("redis address is empty")
	}
	if c.Cache.ProductTTL <= 0 {
		c.Cache.ProductTTL = 5 * time.Minute
	}
	if c.Cache.NegativeTTL <= 0 {
		c.Cache.NegativeTTL = 30 * time.Second
	}
	if c.Cache.RebuildLockTTL <= 0 {
		c.Cache.RebuildLockTTL = 3 * time.Second
	}
	if c.Cache.WaitTimeout <= 0 {
		c.Cache.WaitTimeout = 300 * time.Millisecond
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
		c.CacheRedis.PoolSize = 32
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

	return &ServiceContext{
		Config: c,
		DB:     database.MustOpen(c.DatabaseDSN),
		Redis:  rdb,
	}
}

func (s *ServiceContext) Close() error {
	var errs []error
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
