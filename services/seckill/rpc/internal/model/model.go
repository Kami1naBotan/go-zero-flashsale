package model

import "time"

type Seckill struct {
	ID         int64     `gorm:"column:id;primaryKey"`
	Name       string    `gorm:"column:name"`
	Price      float64   `gorm:"column:price"`
	Num        int       `gorm:"column:stock_quantity"`
	ProductID  int64     `gorm:"column:product_id;index"`
	StartTime  time.Time `gorm:"column:start_time"`
	EndTime    time.Time `gorm:"column:end_time"`
	Status     int       `gorm:"column:status"`
	CreateTime time.Time `gorm:"column:created_at"`
}

func (Seckill) TableName() string { return "flash_sales" }

type Order struct {
	ID         string     `gorm:"column:id;primaryKey;size:64"`
	UserEmail  string     `gorm:"column:user_email;size:255;uniqueIndex:uk_order_user_flash_sale,priority:1"`
	SeckillID  int64      `gorm:"column:flash_sale_id;uniqueIndex:uk_order_user_flash_sale,priority:2;index"`
	Status     string     `gorm:"column:status"`
	Amount     float64    `gorm:"column:amount"`
	CreateTime time.Time  `gorm:"column:created_at"`
	PaidTime   *time.Time `gorm:"column:paid_at"`
	Version    int64      `gorm:"column:version"`
}

func (Order) TableName() string { return "orders" }

type Payment struct {
	ID              string     `gorm:"column:id;primaryKey;size:64"`
	OrderID         string     `gorm:"column:order_id;uniqueIndex"`
	UserEmail       string     `gorm:"column:user_email;size:255;index"`
	Amount          float64    `gorm:"column:amount"`
	Status          string     `gorm:"column:status"`
	ProviderTradeID *string    `gorm:"column:provider_transaction_id;uniqueIndex"`
	CreateTime      time.Time  `gorm:"column:created_at"`
	PaidTime        *time.Time `gorm:"column:paid_at"`
	Version         int64      `gorm:"column:version"`
}

func (Payment) TableName() string { return "payments" }

type MessageInbox struct {
	ID          string    `gorm:"column:id;primaryKey;size:128"`
	MessageType string    `gorm:"column:message_type;size:64"`
	ProcessedAt time.Time `gorm:"column:processed_at"`
	CreateTime  time.Time `gorm:"column:created_at"`
}

func (MessageInbox) TableName() string { return "message_inbox" }

type OrderCommandOutbox struct {
	MessageID      string     `gorm:"column:message_id;primaryKey;size:64"`
	UserEmail      string     `gorm:"column:user_email;size:255;index;uniqueIndex:uk_order_user_command_request,priority:1"`
	SeckillID      int64      `gorm:"column:flash_sale_id;index;uniqueIndex:uk_order_user_command_request,priority:2"`
	RequestID      string     `gorm:"column:idempotency_key;size:128;uniqueIndex:uk_order_user_command_request,priority:3"`
	Payload        string     `gorm:"column:payload;type:json"`
	PublishedAt    *time.Time `gorm:"column:published_at"`
	CreateTime     time.Time  `gorm:"column:created_at"`
	Attempts       int        `gorm:"column:attempts"`
	NextAttemptAt  *time.Time `gorm:"column:next_attempt_at"`
	LockedUntil    *time.Time `gorm:"column:locked_until"`
	LockToken      string     `gorm:"column:lock_token;size:64"`
	LastError      string     `gorm:"column:last_error;size:1024"`
	TerminalAt     *time.Time `gorm:"column:terminal_at"`
	TerminalReason string     `gorm:"column:terminal_reason;size:255"`
}

func (OrderCommandOutbox) TableName() string { return "order_command_outbox" }

type EventOutbox struct {
	EventID          string     `gorm:"column:event_id;primaryKey;size:64"`
	EventType        string     `gorm:"column:event_type;size:128;index"`
	AggregateType    string     `gorm:"column:aggregate_type;size:64"`
	AggregateID      string     `gorm:"column:aggregate_id;size:64;index"`
	AggregateVersion int        `gorm:"column:aggregate_version"`
	Payload          string     `gorm:"column:payload;type:json"`
	PublishedAt      *time.Time `gorm:"column:published_at"`
	CreateTime       time.Time  `gorm:"column:created_at"`
	Attempts         int        `gorm:"column:attempts"`
	NextAttemptAt    *time.Time `gorm:"column:next_attempt_at"`
	LockedUntil      *time.Time `gorm:"column:locked_until"`
	LockToken        string     `gorm:"column:lock_token;size:64"`
	LastError        string     `gorm:"column:last_error;size:1024"`
}

func (EventOutbox) TableName() string { return "event_outbox" }
