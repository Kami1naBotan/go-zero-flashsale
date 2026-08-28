package svc

import (
	"context"
	"errors"
	"flashsale/pkg/database"
	"flashsale/services/user/rpc/internal/config"
	"fmt"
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

	rdb := redis.NewClient(&redis.Options{
		Addr:     c.CacheRedis.Addr,
		Password: c.CacheRedis.Password,
		DB:       c.CacheRedis.DB,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := rdb.Ping(ctx).Err(); err != nil {
		_ = rdb.Close()
		panic(fmt.Sprintf("redis connect err: %v", err))
	}
	return &ServiceContext{Config: c, DB: database.MustOpen(c.DatabaseDSN), Redis: rdb}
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
