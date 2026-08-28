package logic

import (
	"context"
	"encoding/json"
	"errors"
	"flashsale/services/product/rpc/internal/model"
	"flashsale/services/product/rpc/internal/svc"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
)

const negativeProductMarker = "__flashsale_nil__"

var unlockProductCacheScript = redis.NewScript(`
if redis.call('GET', KEYS[1]) == ARGV[1] then
	return redis.call('DEL', KEYS[1])
end
return 0
`)

func productCacheKey(id int32) string {
	return fmt.Sprintf("flashsale:cache:product:%d", id)
}

func productCacheLockKey(id int32) string {
	return fmt.Sprintf("flashsale:cache-lock:product:%d", id)
}

func productTTL(s *svc.ServiceContext, id int32) time.Duration {
	base := s.Config.Cache.ProductTTL
	if base <= 0 {
		base = 5 * time.Minute
	}

	jitterWindow := base / 5
	if jitterWindow <= 0 {
		return base
	}
	jitter := time.Duration((time.Now().UnixNano() + int64(id)) % int64(jitterWindow))
	return base + jitter
}

func readProductCache(ctx context.Context, s *svc.ServiceContext, id int32) (*model.Product, bool, error) {
	cacheCtx, cancel := context.WithTimeout(
		ctx,
		productCacheOperationTimeout,
	)
	defer cancel()

	value, err := s.Redis.Get(
		cacheCtx,
		productCacheKey(id),
	).Result()

	if errors.Is(err, redis.Nil) {
		return nil, false, nil
	}

	if err != nil {
		return nil, false, err
	}

	if value == negativeProductMarker {
		return nil, true, gorm.ErrRecordNotFound
	}

	var row model.Product

	if err := json.Unmarshal(
		[]byte(value),
		&row,
	); err != nil {
		invalidateProductCache(
			ctx,
			s,
			id,
		)

		return nil, false, nil
	}

	return &row, true, nil
}

func writeProductCache(ctx context.Context, s *svc.ServiceContext, id int32, row *model.Product) error {
	cacheCtx, cancel := context.WithTimeout(
		ctx,
		productCacheOperationTimeout,
	)
	defer cancel()

	if row == nil {
		ttl := s.Config.Cache.NegativeTTL
		if ttl <= 0 {
			ttl = 30 * time.Second
		}

		return s.Redis.Set(
			cacheCtx,
			productCacheKey(id),
			negativeProductMarker,
			ttl,
		).Err()
	}

	body, err := json.Marshal(row)
	if err != nil {
		return err
	}

	return s.Redis.Set(
		cacheCtx,
		productCacheKey(id),
		body,
		productTTL(s, id),
	).Err()
}

const productCacheOperationTimeout = 150 * time.Millisecond

func invalidateProductCache(ctx context.Context, s *svc.ServiceContext, id int32) {
	if s == nil || s.Redis == nil || id <= 0 {
		return
	}

	// MySQL is the source of truth.
	//
	// Cache invalidation is best-effort and must never consume the entire
	// RPC deadline after the database transaction has already succeeded.
	//
	// A short cache TTL remains the final self-healing boundary if Redis
	// is unavailable.
	cacheCtx, cancel := context.WithTimeout(
		ctx,
		productCacheOperationTimeout,
	)
	defer cancel()

	_ = s.Redis.Del(
		cacheCtx,
		productCacheKey(id),
	).Err()
}

func loadProductCacheAside(ctx context.Context, s *svc.ServiceContext, id int32) (*model.Product, error) {
	if row, hit, err := readProductCache(ctx, s, id); hit {
		return row, err
	} else if err != nil {
		return loadProductFromDB(ctx, s, id)
	}

	lockKey := productCacheLockKey(id)
	token := fmt.Sprintf("%d", time.Now().UnixNano())
	lockTTL := s.Config.Cache.RebuildLockTTL
	if lockTTL <= 0 {
		lockTTL = 3 * time.Second
	}

	lockCtx, cancel := context.WithTimeout(
		ctx,
		productCacheOperationTimeout,
	)

	acquired, err := s.Redis.SetNX(lockCtx, lockKey, token, lockTTL).Result()

	cancel()
	if err != nil {
		return loadProductFromDB(ctx, s, id)
	}

	if acquired {
		defer func() {
			_, _ = unlockProductCacheScript.Run(context.Background(), s.Redis, []string{lockKey}, token).Result()
		}()

		if row, hit, err := readProductCache(ctx, s, id); hit {
			return row, err
		} else if err != nil {
			return loadProductFromDB(ctx, s, id)
		}

		row, err := loadProductFromDB(ctx, s, id)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			_ = writeProductCache(ctx, s, id, row)
			return nil, err
		}
		if err != nil {
			return nil, err
		}
		_ = writeProductCache(ctx, s, id, row)
		return row, nil
	}

	wait := s.Config.Cache.WaitTimeout
	if wait <= 0 {
		wait = 300 * time.Millisecond
	}
	deadline := time.NewTimer(wait)
	defer deadline.Stop()
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-deadline.C:
			return loadProductFromDB(ctx, s, id)
		case <-ticker.C:
			if row, hit, err := readProductCache(ctx, s, id); hit {
				return row, err
			} else if err != nil {
				return loadProductFromDB(ctx, s, id)
			}
		}
	}
}

func loadProductFromDB(ctx context.Context, s *svc.ServiceContext, id int32) (*model.Product, error) {
	var row model.Product
	if err := s.DB.WithContext(ctx).First(&row, id).Error; err != nil {
		return nil, err
	}
	return &row, nil
}
