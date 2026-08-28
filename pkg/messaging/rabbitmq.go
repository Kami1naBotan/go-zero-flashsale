package messaging

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/rabbitmq/amqp091-go"
)

type RabbitConfig struct {
	URL        string
	Exchange   string
	Queue      string
	RoutingKey string
}

type OrderCommand struct {
	MessageID string    `json:"message_id"`
	OrderID   string    `json:"order_id"`
	SeckillID int32     `json:"flash_sale_id"`
	Email     string    `json:"email"`
	RequestID string    `json:"idempotency_key"`
	CreateAt  time.Time `json:"create_at"`
}

type RabbitPublisher struct {
	cfg      RabbitConfig
	mu       sync.Mutex
	conn     *amqp091.Connection
	ch       *amqp091.Channel
	confirms <-chan amqp091.Confirmation
}

func NewRabbitPublisher(cfg RabbitConfig) *RabbitPublisher {
	return &RabbitPublisher{cfg: cfg}
}

func validateRabbitConfig(cfg RabbitConfig) error {
	if cfg.URL == "" || cfg.Exchange == "" || cfg.Queue == "" || cfg.RoutingKey == "" {
		return errors.New("rabbitmq configuration is incomplete")
	}
	return nil
}

func (p *RabbitPublisher) ensureChannelLocked() error {
	if err := validateRabbitConfig(p.cfg); err != nil {
		return err
	}
	if p.conn != nil && !p.conn.IsClosed() && p.ch != nil && !p.ch.IsClosed() {
		return nil
	}
	p.resetLocked()

	conn, err := amqp091.DialConfig(p.cfg.URL, amqp091.Config{
		Heartbeat: 10 * time.Second,
		Dial:      amqp091.DefaultDial(5 * time.Second),
	})
	if err != nil {
		return fmt.Errorf("rabbitmq dial: %w", err)
	}
	ch, err := conn.Channel()
	if err != nil {
		_ = conn.Close()
		return fmt.Errorf("rabbitmq channel: %w", err)
	}
	if err = declareOrderTopology(ch, p.cfg); err != nil {
		_ = ch.Close()
		_ = conn.Close()
		return fmt.Errorf("rabbitmq topology: %w", err)
	}
	if err = ch.Confirm(false); err != nil {
		_ = ch.Close()
		_ = conn.Close()
		return fmt.Errorf("rabbitmq confirm mode: %w", err)
	}

	p.conn = conn
	p.ch = ch
	p.confirms = ch.NotifyPublish(make(chan amqp091.Confirmation, 1))
	return nil
}

func (p *RabbitPublisher) resetLocked() {
	if p.ch != nil && !p.ch.IsClosed() {
		_ = p.ch.Close()
	}
	if p.conn != nil && !p.conn.IsClosed() {
		_ = p.conn.Close()
	}
	p.ch = nil
	p.conn = nil
	p.confirms = nil
}

func (p *RabbitPublisher) Close() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.resetLocked()
	return nil
}

func (p *RabbitPublisher) PublishOrder(ctx context.Context, cmd OrderCommand) error {
	body, err := json.Marshal(cmd)
	if err != nil {
		return err
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	if err = p.ensureChannelLocked(); err != nil {
		return err
	}

	err = p.ch.PublishWithContext(ctx, p.cfg.Exchange, p.cfg.RoutingKey, false, false, amqp091.Publishing{
		ContentType: "application/json",
		MessageId:   cmd.MessageID,
		Timestamp:   time.Now(),
		Body:        body,
	})
	if err != nil {
		p.resetLocked()
		return fmt.Errorf("rabbitmq publish: %w", err)
	}

	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	select {
	case c, ok := <-p.confirms:
		if !ok {
			p.resetLocked()
			return errors.New("rabbitmq publisher confirm channel closed")
		}
		if !c.Ack {
			return errors.New("rabbitmq publish not acknowledged")
		}
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		p.resetLocked()
		return errors.New("rabbitmq publish confirm timeout")
	}
}

func declareOrderTopology(ch *amqp091.Channel, cfg RabbitConfig) error {
	dlx := cfg.Exchange + ".dlx"
	if err := ch.ExchangeDeclare(cfg.Exchange, amqp091.ExchangeDirect, true, false, false, false, nil); err != nil {
		return err
	}
	if err := ch.ExchangeDeclare(dlx, amqp091.ExchangeDirect, true, false, false, false, nil); err != nil {
		return err
	}
	if _, err := ch.QueueDeclare(cfg.Queue+".dead", true, false, false, false, amqp091.Table{"x-queue-type": "quorum"}); err != nil {
		return err
	}
	if err := ch.QueueBind(cfg.Queue+".dead", cfg.RoutingKey, dlx, false, nil); err != nil {
		return err
	}
	args := amqp091.Table{
		"x-queue-type":           "quorum",
		"x-dead-letter-exchange": dlx,
		"x-delivery-limit":       int32(10),
	}
	if _, err := ch.QueueDeclare(cfg.Queue, true, false, false, false, args); err != nil {
		return err
	}
	return ch.QueueBind(cfg.Queue, cfg.RoutingKey, cfg.Exchange, false, nil)
}

func ConsumeOrders(ctx context.Context, cfg RabbitConfig, consumer string, handler func(context.Context, OrderCommand) error) error {
	if err := validateRabbitConfig(cfg); err != nil {
		return err
	}
	go consumeLoop(ctx, cfg, cfg.Queue, consumer, handler)
	return nil
}

func ConsumeDeadOrders(ctx context.Context, cfg RabbitConfig, consumer string, handler func(context.Context, OrderCommand) error) error {
	if err := validateRabbitConfig(cfg); err != nil {
		return err
	}
	go consumeLoop(ctx, cfg, cfg.Queue+".dead", consumer, handler)
	return nil
}

func consumeLoop(ctx context.Context, cfg RabbitConfig, queue, consumer string, handler func(context.Context, OrderCommand) error) {
	backoff := time.Second
	for ctx.Err() == nil {
		conn, ch, deliveries, err := openConsumer(cfg, queue, consumer)
		if err != nil {
			if !sleepContext(ctx, backoff) {
				return
			}
			if backoff < 30*time.Second {
				backoff *= 2
				if backoff > 30*time.Second {
					backoff = 30 * time.Second
				}
			}
			continue
		}
		backoff = time.Second

		consume := true
		for consume && ctx.Err() == nil {
			select {
			case <-ctx.Done():
				consume = false
			case d, ok := <-deliveries:
				if !ok {
					consume = false
					break
				}
				var cmd OrderCommand
				if err := json.Unmarshal(d.Body, &cmd); err != nil || cmd.MessageID == "" || cmd.SeckillID <= 0 || cmd.Email == "" {
					_ = d.Nack(false, false)
					continue
				}
				msgCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
				err := handler(msgCtx, cmd)
				cancel()
				if err != nil {
					_ = d.Nack(false, true)
				} else {
					_ = d.Ack(false)
				}
			}
		}
		if ch != nil && !ch.IsClosed() {
			_ = ch.Close()
		}
		if conn != nil && !conn.IsClosed() {
			_ = conn.Close()
		}
		if !sleepContext(ctx, backoff) {
			return
		}
	}
}

func openConsumer(cfg RabbitConfig, queue, consumer string) (*amqp091.Connection, *amqp091.Channel, <-chan amqp091.Delivery, error) {
	conn, err := amqp091.DialConfig(cfg.URL, amqp091.Config{
		Heartbeat: 10 * time.Second,
		Dial:      amqp091.DefaultDial(5 * time.Second),
	})
	if err != nil {
		return nil, nil, nil, err
	}
	ch, err := conn.Channel()
	if err != nil {
		_ = conn.Close()
		return nil, nil, nil, err
	}
	cleanup := func() {
		_ = ch.Close()
		_ = conn.Close()
	}
	if err := declareOrderTopology(ch, cfg); err != nil {
		cleanup()
		return nil, nil, nil, err
	}
	if err = ch.Qos(16, 0, false); err != nil {
		cleanup()
		return nil, nil, nil, err
	}
	deliveries, err := ch.Consume(queue, consumer, false, false, false, false, nil)
	if err != nil {
		cleanup()
		return nil, nil, nil, err
	}
	return conn, ch, deliveries, nil
}

func sleepContext(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}
