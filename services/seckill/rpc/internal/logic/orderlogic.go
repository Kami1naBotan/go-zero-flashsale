package logic

import (
	"context"
	"encoding/json"
	"errors"
	"flashsale/pkg/faultinjection"
	"flashsale/pkg/idempotency"
	"flashsale/pkg/messaging"
	"flashsale/services/seckill/rpc/internal/model"
	"flashsale/services/seckill/rpc/internal/svc"
	seckillpb "flashsale/services/seckill/rpc/pb"
	"net/http"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var errDuplicateOrder = errors.New("duplicate order")

func isDuplicateDBError(err error) bool {
	if err == nil {
		return false
	}

	if errors.Is(err, gorm.ErrRecordNotFound) {
		return true
	}

	text := strings.ToLower(err.Error())
	return strings.Contains(text, "duplicate") || strings.Contains(text, "unique constraint")
}

func SubmitOrder(ctx context.Context, s *svc.ServiceContext, in *seckillpb.SubmitOrderRequest) (*seckillpb.SubmitOrderResponse, error) {
	email := strings.ToLower(strings.TrimSpace(in.FrontUserEmail))
	if email == "" {
		return &seckillpb.SubmitOrderResponse{
			Code: http.StatusUnauthorized,
			Msg:  "未登录",
		}, nil
	}
	if in.Id <= 0 {
		return &seckillpb.SubmitOrderResponse{
			Code: http.StatusBadRequest,
			Msg:  "活动ID错误",
		}, nil
	}

	requestID := strings.TrimSpace(in.RequestId)
	if requestID == "" {
		return &seckillpb.SubmitOrderResponse{
			Code: 400,
			Msg:  "idempotency_key 不能为空",
		}, nil
	}

	claimed, err := idempotency.Claim(ctx, s.Redis, orderClaimKey(email, in.Id), requestID, 15*time.Minute)
	if err != nil {
		return &seckillpb.SubmitOrderResponse{
			Code: http.StatusInternalServerError,
			Msg:  "幂等服务暂不可用",
		}, err
	}
	if !claimed {
		return &seckillpb.SubmitOrderResponse{
			Code: http.StatusAccepted,
			Msg:  "订单已提交，请查询结果",
		}, nil
	}

	var durableCommand model.OrderCommandOutbox

	durableQuery := s.DB.WithContext(ctx).Select("message_id").Where("user_email = ? AND flash_sale_id = ? AND idempotency_key = ?", email, in.Id, requestID).Limit(1).Find(&durableCommand)

	if durableQuery.Error != nil {
		releaseClaim(ctx, s, email, in.Id)

		return &seckillpb.SubmitOrderResponse{
			Code: http.StatusServiceUnavailable,
			Msg:  "持久化幂等检查失败，请稍后重试",
		}, durableQuery.Error
	}

	if durableQuery.RowsAffected > 0 {
		return &seckillpb.SubmitOrderResponse{
			Code: http.StatusAccepted,
			Msg:  "重复请求已合并，请查询原订单结果",
		}, nil
	}

	_, err = ensureStock(ctx, s, in.Id)
	if err != nil {
		releaseClaim(ctx, s, email, in.Id)
		switch err.Error() {
		case "seckill not started":
			return &seckillpb.SubmitOrderResponse{
				Code: http.StatusConflict,
				Msg:  "抢购还未开始",
			}, nil
		case "seckill ended":
			return &seckillpb.SubmitOrderResponse{
				Code: http.StatusConflict,
				Msg:  "抢购已经结束",
			}, nil
		case "seckill disabled":
			return &seckillpb.SubmitOrderResponse{
				Code: http.StatusConflict,
				Msg:  "活动已关闭",
			}, nil
		default:
			return &seckillpb.SubmitOrderResponse{
				Code: http.StatusServiceUnavailable,
				Msg:  "库存服务暂不可用",
			}, nil
		}
	}

	remaining, err := idempotency.ReserveStock(
		ctx,
		s.Redis,
		seckillStockKey(in.Id),
	)

	if err != nil {
		releaseClaim(ctx, s, email, in.Id)
		return &seckillpb.SubmitOrderResponse{
			Code: http.StatusServiceUnavailable,
			Msg:  "库存服务暂不可用",
		}, err
	}
	if remaining < 0 {
		releaseClaim(ctx, s, email, in.Id)
		setResult(ctx, s, email, in.Id, cachedOrderResult{
			Code:   http.StatusConflict,
			Msg:    "库存不足",
			Status: "SOLD_OUT",
		})
		return &seckillpb.SubmitOrderResponse{
			Code: http.StatusConflict,
			Msg:  "库存不足",
		}, nil
	}

	command := messaging.OrderCommand{
		MessageID: newID(),
		OrderID:   newID(),
		SeckillID: in.Id,
		Email:     email,
		RequestID: requestID,
		CreateAt:  time.Now(),
	}

	hit, faultErr := s.Faults.Hit(ctx, faultinjection.PointSubmitAfterReserveBeforeOutbox)
	if faultErr != nil || hit {
		_, compensateErr := idempotency.CompensateStockOnce(ctx, s.Redis, seckillStockKey(in.Id), stockCompensationKey(command.MessageID), s.Config.AdmissionTTL)
		if compensateErr != nil {
			return &seckillpb.SubmitOrderResponse{
				Code: http.StatusServiceUnavailable,
				Msg:  "故障恢复失败，请稍后重试",
			}, compensateErr
		}

		releaseClaim(ctx, s, email, in.Id)
		setResult(ctx, s, email, in.Id, cachedOrderResult{
			Code:   http.StatusServiceUnavailable,
			Msg:    "flashsale 注入：命令持久化前失败，Redis 名额已幂等补偿",
			Status: "FAILED",
		})

		if faultErr != nil {
			return &seckillpb.SubmitOrderResponse{
				Code: http.StatusServiceUnavailable,
				Msg:  "故障注入服务器暂不可用",
			}, faultErr
		}

		return &seckillpb.SubmitOrderResponse{
			Code: http.StatusServiceUnavailable,
			Msg:  "flashsale 已模拟命令持久化失败，可重新提交",
		}, nil
	}

	payload, err := json.Marshal(command)
	if err != nil {
		_, _ = idempotency.CompensateStockOnce(ctx, s.Redis, seckillStockKey(in.Id), stockCompensationKey(command.MessageID), s.Config.AdmissionTTL)
		releaseClaim(ctx, s, email, in.Id)
		return &seckillpb.SubmitOrderResponse{
			Code: http.StatusInternalServerError,
			Msg:  "下单命令创建失败",
		}, err
	}

	outbox := &model.OrderCommandOutbox{
		MessageID:  command.MessageID,
		UserEmail:  email,
		SeckillID:  int64(in.Id),
		RequestID:  requestID,
		Payload:    string(payload),
		CreateTime: time.Now(),
	}

	if requestID == "" || command.RequestID == "" || outbox.RequestID == "" {

		_, _ = idempotency.CompensateStockOnce(
			ctx,
			s.Redis,
			seckillStockKey(in.Id),
			stockCompensationKey(command.MessageID),
			s.Config.AdmissionTTL,
		)

		releaseClaim(ctx, s, email, in.Id)

		return &seckillpb.SubmitOrderResponse{
			Code: http.StatusInternalServerError,
			Msg:  "内部错误：idempotency_key 在持久化前丢失",
		}, nil
	}

	if err := s.DB.WithContext(ctx).Create(outbox).Error; err != nil {
		var existing model.OrderCommandOutbox

		queryErr := s.DB.WithContext(ctx).Where("user_email = ? AND flash_sale_id = ? AND idempotency_key = ?", email, in.Id, requestID).First(&existing).Error

		if queryErr == nil {
			_, compensateErr := idempotency.CompensateStockOnce(ctx, s.Redis, seckillStockKey(in.Id), stockCompensationKey(command.MessageID), s.Config.AdmissionTTL)

			if compensateErr != nil {
				return &seckillpb.SubmitOrderResponse{
					Code: http.StatusServiceUnavailable,
					Msg:  "重复请求库存恢复失败",
				}, compensateErr
			}

			return &seckillpb.SubmitOrderResponse{
				Code: http.StatusAccepted,
				Msg:  "重复请求已合并，请查询原订单结果",
			}, nil
		}

		_, _ = idempotency.CompensateStockOnce(ctx, s.Redis, seckillStockKey(in.Id), stockCompensationKey(command.MessageID), s.Config.AdmissionTTL)

		releaseClaim(ctx, s, email, in.Id)

		setResult(ctx, s, email, in.Id, cachedOrderResult{
			Code:   http.StatusServiceUnavailable,
			Msg:    "下单队列暂不可用，请重试",
			Status: "FAILED",
		})

		return &seckillpb.SubmitOrderResponse{
			Code: http.StatusServiceUnavailable,
			Msg:  "下单队列暂不可用，请重试: " + err.Error(),
		}, nil
	}

	setResult(ctx, s, email, in.Id, cachedOrderResult{
		Code:   http.StatusAccepted,
		Msg:    "命令已持久化，等待 RabbitMQ 异步下单",
		Status: "QUEUED",
	})

	return &seckillpb.SubmitOrderResponse{
		Code: http.StatusAccepted,
		Msg:  "下单中，请稍后",
	}, nil
}

func ProcessOrder(ctx context.Context, s *svc.ServiceContext, command messaging.OrderCommand) error {
	result := cachedOrderResult{
		Code:   http.StatusInternalServerError,
		Msg:    "下单失败，请重试",
		Status: "FAILED",
	}

	compensateAdmission := false
	releaseIdempotency := false
	duplicateMessage := false
	createdOrder := false

	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		inbox := &model.MessageInbox{
			ID:          command.MessageID,
			MessageType: "order.command",
			ProcessedAt: time.Now(),
			CreateTime:  time.Now(),
		}

		if err := tx.Create(inbox).Error; err != nil {
			if isDuplicateDBError(err) {
				duplicateMessage = true
				return nil
			}
			return err
		}

		hit, faultErr := s.Faults.Hit(ctx, faultinjection.PointOrderAfterInboxBeforeBusiness)
		if faultErr != nil {
			return faultErr
		}
		if hit {
			return faultinjection.Error(faultinjection.PointOrderAfterInboxBeforeBusiness)
		}

		var sk model.Seckill
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&sk, command.SeckillID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				result = cachedOrderResult{
					Code:   http.StatusNotFound,
					Msg:    "活动不存在",
					Status: "FAILED",
				}
				compensateAdmission = true
				releaseIdempotency = true
				return nil
			}
			return err
		}

		now := time.Now()
		if sk.Status != 0 {
			result = cachedOrderResult{
				Code:   http.StatusConflict,
				Msg:    "活动已关闭",
				Status: "FAILED",
			}
			compensateAdmission = true
			releaseIdempotency = true
			return nil
		}
		if now.Before(sk.StartTime) {
			result = cachedOrderResult{
				Code:   http.StatusConflict,
				Msg:    "抢购还未开始",
				Status: "FAILED",
			}
			compensateAdmission = true
			releaseIdempotency = true
			return nil
		}
		if !now.Before(sk.EndTime) {
			result = cachedOrderResult{
				Code:   http.StatusConflict,
				Msg:    "抢购已经结束",
				Status: "FAILED",
			}
			compensateAdmission = true
			releaseIdempotency = true
			return nil
		}

		var existing model.Order
		err := tx.Where("user_email = ? AND flash_sale_id = ?", command.Email, command.SeckillID).First(&existing).Error
		if err == nil {
			result = cachedOrderResult{
				Code:    http.StatusOK,
				Msg:     "订单已存在",
				OrderID: existing.ID,
				Status:  existing.Status,
			}
			compensateAdmission = true
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}

		if sk.Num <= 0 {
			result = cachedOrderResult{
				Code:   http.StatusConflict,
				Msg:    "你来晚了，活动库存已抢完",
				Status: "SOLD_OUT",
			}
			compensateAdmission = true
			releaseIdempotency = true
			return nil
		}

		var product struct {
			ID  int64
			Num int `gorm:"column:stock_quantity"`
		}

		if err := tx.Table("products").Clauses(clause.Locking{Strength: "UPDATE"}).Select("id, stock_quantity").Where("id = ?", sk.ProductID).Take(&product).Error; err != nil {
			return err
		}

		if product.Num <= 0 {
			result = cachedOrderResult{
				Code:   http.StatusConflict,
				Msg:    "商品真实库存不足",
				Status: "SOLD_OUT",
			}
			compensateAdmission = true
			releaseIdempotency = true
			return nil
		}

		if err := tx.Table("products").Where("id = ?", product.ID).UpdateColumn("stock_quantity", gorm.Expr("stock_quantity - 1")).Error; err != nil {
			return err
		}

		sk.Num--
		if err := tx.Save(&sk).Error; err != nil {
			return err
		}

		order := model.Order{
			ID:         command.OrderID,
			UserEmail:  command.Email,
			SeckillID:  int64(command.SeckillID),
			Status:     "PENDING_PAYMENT",
			Amount:     sk.Price,
			CreateTime: time.Now(),
			Version:    1,
		}

		if err := tx.Create(&order).Error; err != nil {
			if isDuplicateDBError(err) {
				return errDuplicateOrder
			}
			return err
		}

		event, err := newDomainEvent(
			"order.created",
			"order",
			order.ID,
			1,
			messaging.OrderCreatedData{
				OrderID:   order.ID,
				UserEmail: order.UserEmail,
				SeckillID: order.SeckillID,
				ProductID: sk.ProductID,
				Amount:    order.Amount,
				Status:    order.Status,
			},
		)
		if err != nil {
			return err
		}
		if err := appendDomainEvent(tx, event); err != nil {
			return err
		}

		createdOrder = true
		result = cachedOrderResult{
			Code:    http.StatusOK,
			Msg:     "下单成功",
			OrderID: order.ID,
			Status:  order.Status,
		}

		return nil
	})

	if duplicateMessage {
		return nil
	}

	if errors.Is(err, errDuplicateOrder) {
		var existing model.Order
		queryErr := s.DB.WithContext(ctx).Where("user_email = ? AND flash_sale_id = ?", command.Email, command.SeckillID).Find(&existing).Error
		if queryErr != nil {
			setResult(ctx, s, command.Email, command.SeckillID, cachedOrderResult{
				Code:   http.StatusAccepted,
				Msg:    "订单状态确认中",
				Status: "PENDING",
			})
			return queryErr
		}

		_, compensateErr := idempotency.CompensateStockOnce(ctx, s.Redis, seckillStockKey(command.SeckillID), stockCompensationKey(command.MessageID), s.Config.AdmissionTTL)
		if compensateErr != nil {
			return compensateErr
		}

		_ = s.DB.WithContext(ctx).
			Clauses(clause.OnConflict{DoNothing: true}).
			Create(&model.MessageInbox{
				ID:          command.MessageID,
				MessageType: "order.command",
				ProcessedAt: time.Now(),
				CreateTime:  time.Now(),
			}).Error

		setResult(ctx, s, command.Email, command.SeckillID, cachedOrderResult{
			Code:    http.StatusOK,
			Msg:     "订单已存在",
			OrderID: existing.ID,
			Status:  existing.Status,
		})

		return nil
	}

	if err != nil {
		setResult(ctx, s, command.Email, command.SeckillID, cachedOrderResult{
			Code:   http.StatusAccepted,
			Msg:    "下单处理中，正在重试",
			Status: "RETRYING",
		})
		return err
	}

	if compensateAdmission {
		_, compensateErr := idempotency.CompensateStockOnce(ctx, s.Redis, seckillStockKey(command.SeckillID), stockCompensationKey(command.MessageID), s.Config.AdmissionTTL)
		if compensateErr != nil {
			_ = s.DB.WithContext(ctx).Delete(&model.MessageInbox{}, "id = ?", command.MessageID).Error
			return compensateErr
		}
	}

	if releaseIdempotency {
		releaseClaim(ctx, s, command.Email, command.SeckillID)
	}

	setResult(ctx, s, command.Email, command.SeckillID, result)

	if createdOrder {
		hit, faultErr := s.Faults.Hit(ctx, faultinjection.PointOrderAfterCommitBeforeAck)
		if faultErr != nil {
			return faultErr
		}
		if hit {
			return faultinjection.Error(faultinjection.PointOrderAfterCommitBeforeAck)
		}
	}

	return nil
}

func ProcessDeadOrder(ctx context.Context, s *svc.ServiceContext, command messaging.OrderCommand) error {
	var existing model.Order
	err := s.DB.WithContext(ctx).Where("user_email = ? AND flash_sale_id = ?", command.Email, command.SeckillID).First(&existing).Error
	if err == nil {
		setResult(ctx, s, command.Email, command.SeckillID, cachedOrderResult{
			Code:    http.StatusOK,
			Msg:     "下单成功",
			OrderID: existing.ID,
			Status:  existing.Status,
		})
		return nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}

	_, err = idempotency.CompensateStockOnce(ctx, s.Redis, seckillStockKey(command.SeckillID), stockCompensationKey(command.MessageID), s.Config.AdmissionTTL)
	if err != nil {
		return err
	}

	if err := markCommandTerminal(ctx, s, command.MessageID, "dead-letter compensated"); err != nil {
		return err
	}

	releaseClaim(ctx, s, command.Email, command.SeckillID)

	setResult(ctx, s, command.Email, command.SeckillID, cachedOrderResult{
		Code:   http.StatusInternalServerError,
		Msg:    "下单失败，消息已进入死信队列，可重新尝试",
		Status: "FAILED",
	})
	return nil
}

func GetOrderResult(ctx context.Context, s *svc.ServiceContext, in *seckillpb.OrderResultRequest) (*seckillpb.OrderResultResponse, error) {
	email := strings.ToLower(strings.TrimSpace(in.FrontUserEmail))
	if email == "" || in.SeckillId <= 0 {
		return &seckillpb.OrderResultResponse{
			Code:   http.StatusBadRequest,
			Msg:    "查询参数错误",
			Status: "INVALID",
		}, nil
	}

	value, err := s.Redis.Get(ctx, orderResultKey(email, in.SeckillId)).Result()
	if errors.Is(err, redis.Nil) {
		return orderResultFromDB(ctx, s, email, in.SeckillId, "下单中，请稍后")
	}
	if err != nil {
		return orderResultFromDB(ctx, s, email, in.SeckillId, "结果缓存不可用，已回源数据库")
	}

	var result cachedOrderResult
	if err := json.Unmarshal([]byte(value), &result); err != nil {
		_ = s.Redis.Del(ctx, orderResultKey(email, in.SeckillId)).Err()
		return orderResultFromDB(ctx, s, email, in.SeckillId, "结果缓存损坏，已回源数据库")
	}

	return &seckillpb.OrderResultResponse{
		Code:    result.Code,
		Msg:     result.Msg,
		OrderId: result.OrderID,
		Status:  result.Status,
	}, nil
}

func orderResultFromDB(ctx context.Context, s *svc.ServiceContext, email string, seckillID int32, pendingMessage string) (*seckillpb.OrderResultResponse, error) {
	var order model.Order
	err := s.DB.WithContext(ctx).Where("user_email = ? AND flash_sale_id = ?", email, seckillID).Order("created_at DESC").Find(&order).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return &seckillpb.OrderResultResponse{
			Code:   http.StatusAccepted,
			Msg:    pendingMessage,
			Status: "PENDING",
		}, nil
	}
	if err != nil {
		return nil, err
	}

	return &seckillpb.OrderResultResponse{
		Code:    http.StatusOK,
		Msg:     "下单成功",
		OrderId: order.ID,
		Status:  order.Status,
	}, nil
}

func CreatePayment(ctx context.Context, s *svc.ServiceContext, in *seckillpb.CreatePaymentRequest) (*seckillpb.PaymentResponse, error) {
	orderID := strings.TrimSpace(in.OrderId)
	email := strings.ToLower(strings.TrimSpace(in.FrontUserEmail))
	if orderID == "" || email == "" {
		return &seckillpb.PaymentResponse{
			Code:   http.StatusBadRequest,
			Msg:    "订单号和用户不能为空",
			Status: "INVALID",
		}, nil
	}

	resp := &seckillpb.PaymentResponse{
		Code:   http.StatusInternalServerError,
		Msg:    "创建订单失败",
		Status: "FAILED",
	}

	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var order model.Order
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", orderID).First(&order).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				resp = &seckillpb.PaymentResponse{
					Code:   http.StatusNotFound,
					Msg:    "订单不存在",
					Status: "NOT_FOUND",
				}
				return nil
			}
			return err
		}

		if !strings.EqualFold(order.UserEmail, email) {
			resp = &seckillpb.PaymentResponse{
				Code:   http.StatusForbidden,
				Msg:    "无权支付该订单",
				Status: "FORBIDDEN",
			}
			return nil
		}

		var existing model.Payment
		err := tx.Where("order_id = ?", orderID).First(&existing).Error
		if err == nil {
			resp = &seckillpb.PaymentResponse{
				Code:      http.StatusOK,
				Msg:       "支付单已存在",
				PaymentId: existing.ID,
				Status:    existing.Status,
			}
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}

		if order.Status != "PENDING_PAYMENT" {
			resp = &seckillpb.PaymentResponse{
				Code:   http.StatusConflict,
				Msg:    "订单当前状态不能创建支付单",
				Status: order.Status,
			}
			return nil
		}

		payment := model.Payment{
			ID:         newID(),
			OrderID:    order.ID,
			UserEmail:  order.UserEmail,
			Amount:     order.Amount,
			Status:     "PENDING",
			CreateTime: time.Now(),
			Version:    1,
		}

		if err := tx.Create(payment).Error; err != nil {
			if isDuplicateDBError(err) {
				var duplicate model.Payment
				if queryErr := tx.Where("order_id = ?", order.ID).First(&duplicate).Error; queryErr == nil {
					resp = &seckillpb.PaymentResponse{
						Code:      http.StatusOK,
						Msg:       "支付单已存在",
						PaymentId: duplicate.ID,
						Status:    duplicate.Status,
					}
					return nil
				}
			}
			return err
		}

		event, err := newDomainEvent(
			"payment.created",
			"payment",
			payment.ID,
			1,
			messaging.PaymentCreatedData{
				PaymentID: payment.ID,
				OrderID:   payment.OrderID,
				UserEmail: payment.UserEmail,
				Amount:    payment.Amount,
				Status:    payment.Status,
			},
		)
		if err != nil {
			return err
		}
		if err := appendDomainEvent(tx, event); err != nil {
			return err
		}

		resp = &seckillpb.PaymentResponse{
			Code:      http.StatusOK,
			Msg:       "支付单创建成功",
			PaymentId: payment.ID,
			Status:    payment.Status,
		}
		return nil
	})
	if err != nil {
		return &seckillpb.PaymentResponse{
			Code:   http.StatusInternalServerError,
			Msg:    "创建支付单失败",
			Status: "FAILED",
		}, err
	}

	return resp, nil
}

func PaymentCallback(ctx context.Context, s *svc.ServiceContext, in *seckillpb.PaymentCallbackRequest) (*seckillpb.CommonResponse, error) {
	paymentID := strings.TrimSpace(in.PaymentId)
	providerTradeID := strings.TrimSpace(in.ProviderTradeId)
	if paymentID == "" || providerTradeID == "" {
		return &seckillpb.CommonResponse{
			Code: http.StatusBadRequest,
			Msg:  "支付单号和渠道流水号不能为空",
		}, nil
	}

	resp := &seckillpb.CommonResponse{
		Code: http.StatusInternalServerError,
		Msg:  "支付回调处理失败",
	}

	var paidOrder *model.Order

	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var payment model.Payment
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", paymentID).First(&payment).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				resp = &seckillpb.CommonResponse{
					Code: http.StatusNotFound,
					Msg:  "支付单不存在",
				}
				return nil
			}
			return err
		}

		if payment.Status == "PAID" {
			if payment.ProviderTradeID != nil && *payment.ProviderTradeID == providerTradeID {
				resp = &seckillpb.CommonResponse{
					Code: http.StatusOK,
					Msg:  "支付回调已处理",
				}
				return nil
			}
			resp = &seckillpb.CommonResponse{
				Code: http.StatusConflict,
				Msg:  "支付单已由其他渠道流水完成",
			}
			return nil
		}

		var used int64
		if err := tx.Model(&model.Payment{}).Where("provider_transaction_id = ? AND id <> ?", providerTradeID, paymentID).Count(&used).Error; err != nil {
			return err
		}
		if used > 0 {
			resp = &seckillpb.CommonResponse{
				Code: http.StatusConflict,
				Msg:  "渠道流水号已被其他支付单使用",
			}
			return nil
		}

		var order model.Order
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", payment.OrderID).First(&order).Error; err != nil {
			return err
		}

		if order.Status != "PENDING_PAYMENT" && order.Status != "PAID" {
			resp = &seckillpb.CommonResponse{
				Code: http.StatusConflict,
				Msg:  "订单当前状态不能完成支付",
			}
			return nil
		}

		paidAt := time.Now()
		payment.Status = "PAID"
		payment.ProviderTradeID = &providerTradeID
		payment.PaidTime = &paidAt
		payment.Version++
		if err := tx.Save(&payment).Error; err != nil {
			if isDuplicateDBError(err) {
				resp = &seckillpb.CommonResponse{
					Code: http.StatusConflict,
					Msg:  "渠道流水号已存在",
				}
				return nil
			}
			return err
		}
		order.Status = "PAID"
		order.PaidTime = &paidAt
		order.Version++
		if err := tx.Save(&order).Error; err != nil {
			return err
		}

		hit, faultErr := s.Faults.Hit(ctx, faultinjection.PointPaymentAfterUpdateBeforeEvent)
		if faultErr != nil {
			return faultErr
		}
		if hit {
			return faultinjection.Error(faultinjection.PointPaymentAfterUpdateBeforeEvent)
		}

		event, err := newDomainEvent(
			"payment.paid",
			"payment",
			payment.ID,
			2,
			messaging.PaymentPaidData{
				PaymentID:       payment.ID,
				OrderID:         payment.OrderID,
				UserEmail:       payment.UserEmail,
				Amount:          payment.Amount,
				ProviderTradeID: providerTradeID,
				PaidAt:          paidAt,
			},
		)
		if err != nil {
			return err
		}
		if err := appendDomainEvent(tx, event); err != nil {
			return err
		}

		paidOrder = &order
		resp = &seckillpb.CommonResponse{
			Code: http.StatusOK,
			Msg:  "支付成功",
		}
		return nil
	})

	if err != nil {
		if faultinjection.IsInjected(err) {
			return &seckillpb.CommonResponse{
				Code: http.StatusServiceUnavailable,
				Msg:  "flashsale 已模拟支付事务中断，事务已回滚，可安全重试回调",
			}, nil
		}
		return &seckillpb.CommonResponse{
			Code: http.StatusInternalServerError,
			Msg:  "支付回调处理失败",
		}, err
	}

	if paidOrder != nil && resp.Code == http.StatusOK {
		setResult(
			ctx,
			s,
			paidOrder.UserEmail,
			int32(paidOrder.SeckillID),
			cachedOrderResult{
				Code:    http.StatusOK,
				Msg:     "支付成功",
				OrderID: paidOrder.ID,
				Status:  paidOrder.Status,
			},
		)
	}

	return resp, nil
}

func DispatchOrderCommands(ctx context.Context, s *svc.ServiceContext) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()

	for {
		dispatchOrderCommandBatch(ctx, s)

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func dispatchOrderCommandBatch(ctx context.Context, s *svc.ServiceContext) {
	token := newID()
	now := time.Now()
	lockedUntil := now.Add(30 * time.Second)

	var rows []model.OrderCommandOutbox

	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{
			Strength: "UPDATE",
			Options:  "SKIP LOCKED",
		}).
			Where("published_at IS NULL AND"+
				"(locked_until IS NULL OR locked_until < ?) AND"+
				"(next_attempt_at IS NULL OR next_attempt_at <= ?)",
				now,
				now,
			).
			Order("created_at").
			Limit(50).
			Find(&rows).Error; err != nil {
			return err
		}

		if len(rows) == 0 {
			return nil
		}

		ids := make([]string, 0, len(rows))
		for _, row := range rows {
			ids = append(ids, row.MessageID)
		}

		return tx.Model(&model.OrderCommandOutbox{}).Where("message_id IN ?", ids).Updates(map[string]any{
			"lock_token":   token,
			"locked_until": lockedUntil,
		}).Error
	})

	if err != nil || len(rows) == 0 {
		return
	}

	for _, row := range rows {
		var command messaging.OrderCommand
		if err := json.Unmarshal([]byte(row.Payload), &command); err != nil || command.MessageID != row.MessageID {
			markCommandPublishFailure(ctx, s, row, token, "invalid order command payload")
			continue
		}
		publishCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
		err := s.Rabbit.PublishOrder(publishCtx, command)
		cancel()

		if err != nil {
			markCommandPublishFailure(ctx, s, row, token, err.Error())
			continue
		}

		hit, faultErr := s.Faults.Hit(ctx, faultinjection.PointCommandAfterPublishBeforeMark)
		if faultErr != nil {
			markCommandPublishFailure(ctx, s, row, token, faultErr.Error())
			continue
		}
		if hit {
			markCommandPublishFailure(ctx, s, row, token, faultinjection.Error(faultinjection.PointCommandAfterPublishBeforeMark).Error())
			continue
		}

		publishedAt := time.Now()
		_ = s.DB.WithContext(ctx).
			Model(&model.OrderCommandOutbox{}).
			Where("message_id = ? AND lock_token = ?", row.MessageID, token).
			Updates(map[string]any{
				"published_at":    &publishedAt,
				"attempts":        row.Attempts + 1,
				"next_attempt_at": nil,
				"locked_until":    nil,
				"lock_token":      "",
				"last_error":      "",
			}).Error
	}
}

func markCommandPublishFailure(ctx context.Context, s *svc.ServiceContext, row model.OrderCommandOutbox, token, message string) {
	attempts := row.Attempts + 1
	next := time.Now().Add(outboxBackoff(attempts))

	if len(message) > 1000 {
		message = message[:1000]
	}

	_ = s.DB.WithContext(ctx).Model(&model.OrderCommandOutbox{}).
		Where("message_id = ? AND lock_token = ?", row.MessageID, token).
		Updates(map[string]any{
			"attempts":        attempts,
			"next_attempt_at": &next,
			"locked_until":    nil,
			"lock_token":      "",
			"last_error":      message,
		}).Error
}

func markCommandTerminal(ctx context.Context, s *svc.ServiceContext, messageID, reason string) error {
	if len(reason) > 255 {
		reason = reason[:255]
	}
	now := time.Now()
	return s.DB.WithContext(ctx).Model(&model.OrderCommandOutbox{}).Where("messasge_id = ?", messageID).Updates(map[string]any{
		"terminal_at":     &now,
		"terminal_reason": reason,
		"locked_until":    nil,
		"lock_token":      "",
	}).Error
}

func outboxBackoff(attempts int) time.Duration {
	if attempts < 1 {
		attempts = 1
	}
	seconds := 1 << min(attempts-1, 5)
	return time.Duration(seconds) * time.Second
}
