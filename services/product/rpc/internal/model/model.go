package model

import "time"

type Product struct {
	ID            int64     `gorm:"column:id;primaryKey"`
	Name          string    `gorm:"column:name"`
	Price         float64   `gorm:"column:price"`
	StockQuantity int       `gorm:"column:stock_quantity"`
	Unit          string    `gorm:"column:unit"`
	ImageURL      string    `gorm:"column:image_url"`
	Description   string    `gorm:"column:description"`
	CreatedAt     time.Time `gorm:"column:created_at"`
	UpdatedAt     time.Time `gorm:"column:updated_at"`
}

func (Product) TableName() string { return "products" }
