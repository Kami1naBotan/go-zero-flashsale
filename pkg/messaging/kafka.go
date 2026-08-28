package messaging

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/segmentio/kafka-go"
)

type KafkaConfig struct {
	Brokers []string
	Topic   string
	Client  string
}

type DomainEvent struct {
	EventID       string          `json:"event_id"`
	EventType     string          `json:"event_type"`
	AggregateType string          `json:"aggregate_type"`
	AggregateID   string          `json:"aggregate_id"`
	OccurredAt    time.Time       `json:"occurred_at"`
	Version       int             `json:"version"`
	Data          json.RawMessage `json:"data"`
}

type OrderCreatedData struct {
	OrderID   string  `json:"order_id"`
	UserEmail string  `json:"user_email"`
	SeckillID int64   `json:"flash_sale_id"`
	ProductID int64   `json:"product_id"`
	Amount    float64 `json:"amount"`
	Status    string  `json:"status"`
}

type PaymentCreatedData struct {
	PaymentID string  `json:"payment_id"`
	OrderID   string  `json:"order_id"`
	UserEmail string  `json:"user_email"`
	Amount    float64 `json:"amount"`
	Status    string  `json:"status"`
}

type PaymentPaidData struct {
	PaymentID       string    `json:"payment_id"`
	OrderID         string    `json:"order_id"`
	UserEmail       string    `json:"user_email"`
	Amount          float64   `json:"amount"`
	ProviderTradeID string    `json:"provider_transaction_id"`
	PaidAt          time.Time `json:"paid_at"`
}

type KafkaPublisher struct {
	cfg    KafkaConfig
	writer *kafka.Writer
}

func validateKafkaConfig(cfg KafkaConfig) error {
	if len(cfg.Brokers) == 0 || cfg.Topic == "" {
		return errors.New("kafka configuration is incomplete")
	}
	return nil
}

func NewKafkaPublisher(cfg KafkaConfig) (*KafkaPublisher, error) {
	if err := validateKafkaConfig(cfg); err != nil {
		return nil, err
	}

	writer := &kafka.Writer{
		Addr:         kafka.TCP(cfg.Brokers...),
		Topic:        cfg.Topic,
		Balancer:     &kafka.Hash{},
		RequiredAcks: kafka.RequireAll,
		Async:        false,
		BatchTimeout: 10 * time.Millisecond,
		WriteTimeout: 5 * time.Second,
		ReadTimeout:  5 * time.Second,
	}

	return &KafkaPublisher{
		cfg:    cfg,
		writer: writer,
	}, nil
}

func (p *KafkaPublisher) PublishEvent(ctx context.Context, event DomainEvent) error {
	if p == nil || p.writer == nil {
		return errors.New("kafka publisher is nil")
	}
	if event.EventID == "" || event.EventType == "" || event.AggregateID == "" {
		return errors.New("domain event is incomplete")
	}

	body, err := json.Marshal(event)
	if err != nil {
		return err
	}

	message := kafka.Message{
		Key:   []byte(event.AggregateID),
		Value: body,
		Time:  event.OccurredAt,
		Headers: []kafka.Header{
			{Key: "event_id", Value: []byte(event.EventID)},
			{Key: "event_type", Value: []byte(event.EventType)},
			{Key: "aggregate_id", Value: []byte(event.AggregateID)},
		},
	}

	if err := p.writer.WriteMessages(ctx, message); err != nil {
		return fmt.Errorf("kafka publish: %w", err)
	}

	return nil
}

func (p *KafkaPublisher) Close() error {
	if p == nil || p.writer == nil {
		return nil
	}
	return p.writer.Close()
}

type KafkaConsumerConfig struct {
	Brokers  []string
	Topic    string
	GroupID  string
	ClientID string
}

func ConsumeDomainEvents(ctx context.Context, cfg KafkaConsumerConfig, handler func(context.Context, DomainEvent) error) error {
	if len(cfg.Brokers) == 0 || cfg.Topic == "" || cfg.GroupID == "" {
		return errors.New("kafka consumer configuration is incomplete")
	}

	reader := kafka.NewReader(kafka.ReaderConfig{
		Brokers:        cfg.Brokers,
		Topic:          cfg.Topic,
		GroupID:        cfg.GroupID,
		MinBytes:       1,
		MaxBytes:       10e6,
		MaxWait:        time.Second,
		CommitInterval: 0,
	})

	go func() {
		defer reader.Close()

		for ctx.Err() == nil {
			msg, err := reader.FetchMessage(ctx)
			if err != nil {
				if ctx.Err() != nil {
					return
				}
				time.Sleep(time.Second)
				continue
			}

			var event DomainEvent
			if err := json.Unmarshal(msg.Value, &event); err != nil || event.EventID == "" || event.EventType == "" || event.AggregateID == "" {
				_ = reader.CommitMessages(ctx, msg)
				continue
			}

			for ctx.Err() == nil {
				messageCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
				err = handler(messageCtx, event)
				cancel()
				if err == nil {
					break
				}
				time.Sleep(time.Second)
			}
			if ctx.Err() != nil {
				return
			}

			for ctx.Err() == nil {
				if err := reader.CommitMessages(ctx, msg); err == nil {
					break
				}
				if !sleepContext(ctx, time.Second) {
					return
				}
			}
		}
	}()

	return nil
}
