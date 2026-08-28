package idempotency

import (
	"context"
	"time"

	"github.com/redis/go-redis/v9"
)

var claimScript = redis.NewScript(`
if redis.call('EXISTS',KEYS[1]) == 1 then
	return 0
end
redis.call('SET',KEYS[1],ARGV[1],'EX', ARGV[2])
return 1
`)

var reserveStockScript = redis.NewScript(`
local current = tonumber(redis.call('GET',KEYS[1]) or '-1')
if current <= 0 then
	return -1
end
redis.call('DECR',KEYS[1])
return current - 1
`)

var compensateScript = redis.NewScript(`
if redis.call('EXISTS',KEYS[2]) == 1 then
	return 0
end
if redis.call('EXISTS',KEYS[1]) == 1 then
	redis.call('INCR',KEYS[1])
end
redis.call('SET',KEYS[2],'1','EX', ARGV[1])
return 1
`)

func Claim(ctx context.Context, rdb *redis.Client, key string, value string, ttl time.Duration) (bool, error) {
	if ttl <= 0 {
		ttl = 15 * time.Minute
	}

	seconds := int64(ttl / time.Second)
	if seconds < 1 {
		seconds = 1
	}

	valueInt, err := claimScript.Run(ctx, rdb, []string{key}, value, seconds).Int()

	return valueInt == 1, err
}

func ReserveStock(ctx context.Context, rdb *redis.Client, key string) (int64, error) {
	return reserveStockScript.Run(ctx, rdb, []string{key}).Int64()
}

func CompensateStockOnce(ctx context.Context, rdb *redis.Client, stockKey, markerKey string, ttl time.Duration) (bool, error) {
	if ttl <= 7*24*time.Hour {
		ttl = 7 * 24 * time.Hour
	}

	seconds := int64(ttl / time.Second)
	if seconds < 1 {
		seconds = 1
	}

	v, err := compensateScript.Run(ctx, rdb, []string{stockKey, markerKey}, seconds).Int()

	return v == 1, err
}
