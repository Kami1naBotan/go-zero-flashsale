package logic

import (
	"context"
	"encoding/json"
	"flashsale/pkg/faultinjection"
	"flashsale/pkg/messaging"
	"flashsale/services/seckill/rpc/internal/model"
	"flashsale/services/seckill/rpc/internal/svc"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func newDomainEvent(eventType, aggregateType, aggregateID string, aggregateVersion int, data any) (messaging.DomainEvent, error) {
	body, err := json.Marshal(data)
	if err != nil {
		return messaging.DomainEvent{}, err
	}

	return messaging.DomainEvent{
		EventID:       newID(),
		EventType:     eventType,
		AggregateType: aggregateType,
		AggregateID:   aggregateID,
		OccurredAt:    time.Now(),
		Version:       aggregateVersion,
		Data:          body,
	}, nil
}

func appendDomainEvent(tx *gorm.DB, event messaging.DomainEvent) error {
	payload, err := json.Marshal(event)
	if err != nil {
		return err
	}

	return tx.Create(&model.EventOutbox{
		EventID:          event.EventID,
		EventType:        event.EventType,
		AggregateType:    event.AggregateType,
		AggregateID:      event.AggregateID,
		AggregateVersion: event.Version,
		Payload:          string(payload),
		CreateTime:       time.Now(),
	}).Error
}

func DispatchDomainEvents(ctx context.Context, s *svc.ServiceContext) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()

	for {
		dispatchDomainEventBatch(ctx, s)

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func dispatchDomainEventBatch(ctx context.Context, s *svc.ServiceContext) {
	token := newID()
	now := time.Now()
	lockedUntil := now.Add(30 * time.Second)

	var rows []model.EventOutbox
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
			Where("published_at IS NULL AND"+
				"(locked_until IS NULL OR locked_until < ?)AND"+
				"(next_attempt_at IS NULL OR next_attempt_at <= ?)",
				now,
				now,
			).Order("created_at").Limit(100).Find(&rows).Error; err != nil {
			return err
		}

		if len(rows) == 0 {
			return nil
		}

		ids := make([]string, 0, len(rows))
		for _, row := range rows {
			ids = append(ids, row.EventID)
		}

		return tx.Model(&model.EventOutbox{}).Where("event_id IN ?", ids).Updates(map[string]any{
			"lock_token":   token,
			"locked_until": lockedUntil,
		}).Error
	})
	if err != nil || len(rows) == 0 {
		return
	}

	for _, row := range rows {
		var olderUnpublished int64
		if err := s.DB.WithContext(ctx).Model(&model.EventOutbox{}).
			Where("aggregate_type = ? AND aggregate_id = ? AND aggregate_version < ? AND published_at IS NULL",
				row.AggregateType, row.AggregateID, row.AggregateVersion).
			Count(&olderUnpublished).Error; err != nil {
			markEventPublishFailure(ctx, s, row, token, err.Error())
			continue
		}
		if olderUnpublished > 0 {
			_ = s.DB.WithContext(ctx).Model(&model.EventOutbox{}).Where("event_id = ? AND lock_token = ?", row.EventID, token).
				Updates(map[string]any{
					"locked_until": nil,
					"lock_token":   "",
				}).Error
			continue
		}

		var event messaging.DomainEvent
		if err := json.Unmarshal([]byte(row.Payload), &event); err != nil ||
			event.EventID != row.EventID ||
			event.EventType != row.EventType ||
			event.AggregateID != row.AggregateID ||
			event.Version != row.AggregateVersion {
			markEventPublishFailure(
				ctx,
				s,
				row,
				token,
				"invalid event outbox payload",
			)
			continue
		}

		publishCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
		err := s.Kafka.PublishEvent(publishCtx, event)
		cancel()
		if err != nil {
			markEventPublishFailure(
				ctx,
				s,
				row,
				token,
				err.Error(),
			)
			continue
		}

		hit, faultErr := s.Faults.Hit(ctx, faultinjection.PointEventAfterPublishBeforeMark)
		if faultErr != nil {
			markEventPublishFailure(ctx, s, row, token, faultErr.Error())
			continue
		}
		if hit {
			markEventPublishFailure(ctx, s, row, token, faultinjection.Error(faultinjection.PointEventAfterPublishBeforeMark).Error())
			continue
		}

		publishedAt := time.Now()
		_ = s.DB.WithContext(ctx).Model(&model.EventOutbox{}).
			Where("event_id = ? AND lock_token = ?", row.EventID, token).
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

func markEventPublishFailure(ctx context.Context, s *svc.ServiceContext, row model.EventOutbox, token, message string) {
	attempts := row.Attempts + 1
	next := time.Now().Add(outboxBackoff(attempts))

	if len(message) > 1000 {
		message = message[:1000]
	}

	_ = s.DB.WithContext(ctx).Model(&model.EventOutbox{}).
		Where("event_id = ? AND lock_token = ?", row.EventID, token).
		Updates(map[string]any{
			"attempts":        attempts,
			"next_attempt_at": &next,
			"locked_until":    nil,
			"lock_token":      "",
			"last_error":      message,
		}).Error
}
