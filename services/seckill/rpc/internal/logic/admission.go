package logic

import (
	"context"
	"encoding/json"
	"errors"
	"flashsale/services/seckill/rpc/internal/model"
	"flashsale/services/seckill/rpc/internal/svc"
	"fmt"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"
)

type admissionMeta struct {
	ID        int32 `json:"id"`
	ProductID int64 `json:"product_id"`
	Status    int   `json:"status"`
	StartUnix int64 `json:"start_unix"`
	EndUnix   int64 `json:"end_unix"`
}

var unlockAdmissionRebuildScript = redis.NewScript(`
if redis.call('GET', KEYS[1]) == ARGV[1] then
	return redis.call('DEL', KEYS[1])
end
return 0
`)

func admissionMetaKey(id int32) string {
	return fmt.Sprintf("flashsale:admission-meta:%d", id)
}

func admissionRebuildLockKey(id int32) string {
	return fmt.Sprintf("flashsale:admission-rebuild-lock:%d", id)
}

func admissionTTL(s *svc.ServiceContext, endTime time.Time) time.Duration {
	ttl := s.Config.AdmissionTTL
	if ttl <= 0 {
		ttl = 24 * time.Hour
	}
	if until := time.Until(endTime.Add(time.Hour)); until > ttl {
		ttl = until
	}
	if ttl < time.Minute {
		ttl = time.Minute
	}
	return ttl
}

func validateAdmissionMeta(meta admissionMeta, now time.Time) error {
	if meta.Status != 0 {
		return errors.New("seckill disabled")
	}
	if now.Unix() < meta.StartUnix {
		return errors.New("seckill not started")
	}
	if now.Unix() >= meta.EndUnix {
		return errors.New("seckill ended")
	}
	return nil
}

func seckillToAdmissionMeta(sk model.Seckill) admissionMeta {
	return admissionMeta{
		ID:        int32(sk.ID),
		ProductID: sk.ProductID,
		Status:    sk.Status,
		StartUnix: sk.StartTime.Unix(),
		EndUnix:   sk.EndTime.Unix(),
	}
}

func cacheAdmissionState(ctx context.Context, s *svc.ServiceContext, sk model.Seckill, stock int) error {
	if stock < 0 {
		stock = 0
	}
	metaBody, err := json.Marshal(seckillToAdmissionMeta(sk))
	if err != nil {
		return err
	}
	ttl := admissionTTL(s, sk.EndTime)
	pipe := s.Redis.TxPipeline()
	pipe.Set(ctx, seckillStockKey(int32(sk.ID)), stock, ttl)
	pipe.Set(ctx, admissionMetaKey(int32(sk.ID)), metaBody, ttl)
	_, err = pipe.Exec(ctx)
	return err
}

func pendingReserveSlots(ctx context.Context, s *svc.ServiceContext, seckillID int32) (int64, error) {
	var pending int64
	err := s.DB.WithContext(ctx).
		Table("order_command_outbox oc").
		Joins("LEFT JOIN message_inbox mi ON mi.id = oc.message_id").
		Where("oc.flash_sale_id = ? AND oc.terminal_at IS NULL AND mi.id IS NULL", seckillID).
		Count(&pending).Error
	return pending, err
}

func loadConservativeAdmissionState(ctx context.Context, s *svc.ServiceContext, id int32) (model.Seckill, int, error) {
	var sk model.Seckill
	if err := s.DB.WithContext(ctx).First(&sk, id).Error; err != nil {
		return sk, 0, err
	}
	if err := validateAdmissionMeta(seckillToAdmissionMeta(sk), time.Now()); err != nil {
		return sk, 0, err
	}

	var product struct {
		Num int `gorm:"column:stock_quantity"`
	}
	if err := s.DB.WithContext(ctx).Table("products").Select("stock_quantity").Where("id = ?", sk.ProductID).Take(&product).Error; err != nil {
		return sk, 0, err
	}

	available := sk.Num
	if product.Num < available {
		available = product.Num
	}

	pending, err := pendingReserveSlots(ctx, s, id)
	if err != nil {
		return sk, 0, err
	}
	available -= int(pending)
	if available < 0 {
		available = 0
	}
	return sk, available, nil
}

func readAdmissionCache(ctx context.Context, s *svc.ServiceContext, id int32) (admissionMeta, bool, bool, error) {
	var meta admissionMeta
	values, err := s.Redis.MGet(ctx, admissionMetaKey(id), seckillStockKey(id)).Result()
	if err != nil {
		return meta, false, false, err
	}

	metaExists := len(values) > 0 && values[0] != nil
	stockExists := len(values) > 0 && values[1] != nil
	if stockExists {
		if _, err := strconv.Atoi(fmt.Sprint(values[1])); err == nil {
			_ = s.Redis.Del(ctx, seckillStockKey(id)).Err()
			stockExists = false
		}
	}
	if metaExists {
		if err := json.Unmarshal([]byte(fmt.Sprint(values[0])), &meta); err != nil {
			_ = s.Redis.Del(ctx, admissionMetaKey(id)).Err()
			metaExists = false
		}
	}
	return meta, metaExists, stockExists, nil
}

func ensureStock(ctx context.Context, s *svc.ServiceContext, id int32) (*model.Seckill, error) {
	if id <= 0 {
		return nil, errors.New("invalid seckill id")
	}

	meta, metaExists, stockExists, err := readAdmissionCache(ctx, s, id)
	if err != nil {
		return nil, err
	}
	if metaExists && stockExists {
		if err := validateAdmissionMeta(meta, time.Now()); err != nil {
			return nil, err
		}
		return &model.Seckill{
			ID:        int64(meta.ID),
			ProductID: meta.ProductID,
			Status:    meta.Status,
			StartTime: time.Unix(meta.StartUnix, 0),
			EndTime:   time.Unix(meta.EndUnix, 0),
		}, nil
	}

	lockTTL := s.Config.AdmissionRebuild.LockTTL
	if lockTTL <= 0 {
		lockTTL = 3 * time.Second
	}
	token := strconv.FormatInt(time.Now().UnixNano(), 10)
	acquired, err := s.Redis.SetNX(ctx, admissionRebuildLockKey(id), token, lockTTL).Result()
	if err != nil {
		return nil, err
	}

	if acquired {
		defer func() {
			_, _ = unlockAdmissionRebuildScript.Run(context.Background(), s.Redis, []string{admissionRebuildLockKey(id)}, token).Result()
		}()

		meta, metaExists, stockExists, err = readAdmissionCache(ctx, s, id)
		if err != nil {
			return nil, err
		}
		if metaExists && stockExists {
			if err := validateAdmissionMeta(meta, time.Now()); err != nil {
				return nil, err
			}
			return &model.Seckill{
				ID:        int64(meta.ID),
				ProductID: meta.ProductID,
				Status:    meta.Status,
				StartTime: time.Unix(meta.StartUnix, 0),
				EndTime:   time.Unix(meta.EndUnix, 0),
			}, nil
		}

		if stockExists && !metaExists {
			var sk model.Seckill
			if err := s.DB.WithContext(ctx).First(&sk, id).Error; err != nil {
				return nil, err
			}
			if err := validateAdmissionMeta(seckillToAdmissionMeta(sk), time.Now()); err != nil {
				return nil, err
			}
			body, _ := json.Marshal(seckillToAdmissionMeta(sk))
			if err := s.Redis.Set(ctx, admissionMetaKey(id), body, admissionTTL(s, sk.EndTime)).Err(); err != nil {
				return nil, err
			}
			return &sk, nil
		}

		sk, available, err := loadConservativeAdmissionState(ctx, s, id)
		if err != nil {
			return nil, err
		}
		if err := cacheAdmissionState(ctx, s, sk, available); err != nil {
			return nil, err
		}
		return &sk, nil
	}

	wait := s.Config.AdmissionRebuild.WaitTimeout
	if wait <= 0 {
		wait = 800 * time.Millisecond
	}
	poll := s.Config.AdmissionRebuild.PollInterval
	if poll <= 0 {
		poll = 25 * time.Millisecond
	}
	deadline := time.NewTimer(wait)
	defer deadline.Stop()
	ticker := time.NewTicker(poll)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-deadline.C:
			return nil, errors.New("admission cache rebuilding")
		case <-ticker.C:
			meta, metaExists, stockExists, err = readAdmissionCache(ctx, s, id)
			if err != nil {
				return nil, err
			}
			if metaExists && stockExists {
				if err := validateAdmissionMeta(meta, time.Now()); err != nil {
					return nil, err
				}
				return &model.Seckill{
					ID:        int64(meta.ID),
					ProductID: meta.ProductID,
					Status:    meta.Status,
					StartTime: time.Unix(meta.StartUnix, 0),
					EndTime:   time.Unix(meta.EndUnix, 0),
				}, nil
			}
		}
	}
}

func ReconcileAdmissionStocks(ctx context.Context, s *svc.ServiceContext) {
	interval := s.Config.AdmissionRebuild.ReconcileEvery
	if interval <= 0 {
		interval = 10 * time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		reconcileActiveAdmissionStocks(ctx, s)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func reconcileActiveAdmissionStocks(ctx context.Context, s *svc.ServiceContext) {
	var ids []int32
	now := time.Now()
	if err := s.DB.WithContext(ctx).Table("flash_sales").Where("status = 0 AND start_time <= ? AND end_time > ?", now, now).Pluck("id", &ids).Error; err != nil {
		return
	}

	for _, id := range ids {
		_, safe, err := loadConservativeAdmissionState(ctx, s, id)
		if err != nil {
			continue
		}
		currentText, err := s.Redis.Get(ctx, seckillStockKey(id)).Result()
		if errors.Is(err, redis.Nil) {
			continue
		}
		if err != nil {
			continue
		}
		current, err := strconv.Atoi(currentText)
		if err != nil {
			_ = s.Redis.Del(ctx, seckillStockKey(id)).Err()
			continue
		}
		if current > safe {
			_ = s.Redis.Set(ctx, seckillStockKey(id), safe, s.Config.AdmissionTTL).Err()
		}
	}
}
