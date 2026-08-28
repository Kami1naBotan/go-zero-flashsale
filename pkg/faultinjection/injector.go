package faultinjection

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/redis/go-redis/v9"
)

const (
	PointSubmitAfterReserveBeforeOutbox = "submit_after_reserve_before_outbox"
	PointCommandAfterPublishBeforeMark  = "command_after_publish_before_mark"
	PointOrderAfterInboxBeforeBusiness  = "order_after_inbox_before_business"
	PointOrderAfterCommitBeforeAck      = "order_after_commit_before_ack"
	PointEventAfterPublishBeforeMark    = "event_after_publish_before_mark"
	PointPaymentAfterUpdateBeforeEvent  = "payment_after_update_before_event"
)

var consumeFaultScript = redis.NewScript(`
local raw = redis.call('GET', KEYS[1])
if not raw then
	return 0
end
local remaining = tonumber(raw)
if not remaining or remaining <= 0 then
	redis.call('DEL', KEYS[1])
	return 0
end
if remaining == 1 then
	redis.call('DEL', KEYS[1])
else
	redis.call('DECR', KEYS[1])
end
return 1
`)

type Injector struct {
	rdb     *redis.Client
	enabled bool
	prefix  string
}

func New(rdb *redis.Client, enabled bool, prefix string) *Injector {
	prefix = strings.TrimSpace(prefix)
	if prefix == "" {
		prefix = "flashsale:fault:"
	}
	if !strings.HasSuffix(prefix, ":") {
		prefix += ":"
	}

	return &Injector{
		rdb:     rdb,
		enabled: enabled,
		prefix:  prefix,
	}
}

func (i *Injector) Enabled() bool {
	return i != nil && i.enabled && i.rdb != nil
}

func (i *Injector) Key(point string) string {
	if i == nil {
		return ""
	}
	return i.prefix + strings.TrimSpace(point)
}

func (i *Injector) Hit(ctx context.Context, point string) (bool, error) {
	if !i.Enabled() {
		return false, nil
	}
	point = strings.TrimSpace(point)
	if point == "" {
		return false, errors.New("fault injection point is empty")
	}

	value, err := consumeFaultScript.Run(ctx, i.rdb, []string{i.Key(point)}).Int()
	if err != nil {
		return false, fmt.Errorf("consume fault point %s: %w", point, err)
	}

	return value == 1, nil
}

type InjectedError struct {
	Point string
}

func (e *InjectedError) Error() string {
	return fmt.Sprintf("fault injected at %s", e.Point)
}

func Error(point string) error {
	return &InjectedError{Point: strings.TrimSpace(point)}
}

func IsInjected(err error) bool {
	var injected *InjectedError
	return errors.As(err, &injected)
}
