CREATE DATABASE IF NOT EXISTS flashsale CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci;
USE flashsale;

-- Local development bootstrap accounts. Change or remove them for any shared environment.
CREATE TABLE IF NOT EXISTS admin_users (
  id BIGINT PRIMARY KEY AUTO_INCREMENT,
  username VARCHAR(64) NOT NULL UNIQUE,
  password_hash VARCHAR(255) NOT NULL,
  description VARCHAR(255) NULL,
  status INT NOT NULL DEFAULT 1,
  created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  CONSTRAINT chk_admin_users_status CHECK (status IN (0,1))
) ENGINE=InnoDB;

INSERT INTO admin_users(username,password_hash,description,status) VALUES
('admin','$2y$10$WLZfdvsQSzzlSUPuOptiSegq3nhhgbIRyGoAJhmaehgdECCsmCjvW','Local development administrator',1)
ON DUPLICATE KEY UPDATE username=VALUES(username);

CREATE TABLE IF NOT EXISTS users (
  id BIGINT PRIMARY KEY AUTO_INCREMENT,
  email VARCHAR(255) NOT NULL UNIQUE,
  password_hash VARCHAR(255) NOT NULL,
  description VARCHAR(255) NULL,
  status INT NOT NULL DEFAULT 1,
  created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  INDEX idx_users_status(status),
  CONSTRAINT chk_users_status CHECK (status IN (0,1))
) ENGINE=InnoDB;

INSERT INTO users(email,password_hash,description,status) VALUES
('demo@example.com','$2y$10$qnYcEhuCGGWoYC/ABXppZOcX/SDeCFF1j5DTJYFcp0P.SDoEsCLoK','Local development user',1)
ON DUPLICATE KEY UPDATE email=VALUES(email);

CREATE TABLE IF NOT EXISTS products (
  id BIGINT PRIMARY KEY AUTO_INCREMENT,
  name VARCHAR(255) NOT NULL,
  price DECIMAL(11,2) NOT NULL DEFAULT 0,
  stock_quantity INT NOT NULL DEFAULT 0,
  unit VARCHAR(32) NOT NULL DEFAULT '',
  image_url VARCHAR(512) NOT NULL DEFAULT '',
  description TEXT NULL,
  created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  INDEX idx_products_created_at(created_at),
  CONSTRAINT chk_products_price CHECK (price >= 0),
  CONSTRAINT chk_products_stock_quantity CHECK (stock_quantity >= 0)
) ENGINE=InnoDB;

INSERT INTO products(id,name,price,stock_quantity,unit,image_url,description) VALUES
(1,'Mechanical Keyboard',599.00,100,'piece','','Development seed product'),
(2,'Portable SSD 1TB',699.00,80,'piece','','Development seed product')
ON DUPLICATE KEY UPDATE name=VALUES(name);

CREATE TABLE IF NOT EXISTS flash_sales (
  id BIGINT PRIMARY KEY AUTO_INCREMENT,
  name VARCHAR(255) NOT NULL,
  price DECIMAL(11,2) NOT NULL DEFAULT 0,
  stock_quantity INT NOT NULL DEFAULT 0,
  product_id BIGINT NOT NULL,
  start_time DATETIME NOT NULL,
  end_time DATETIME NOT NULL,
  status INT NOT NULL DEFAULT 0,
  created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  INDEX idx_flash_sales_window(status,start_time,end_time),
  INDEX idx_flash_sales_product(product_id),
  CONSTRAINT fk_flash_sales_product FOREIGN KEY(product_id) REFERENCES products(id),
  CONSTRAINT chk_flash_sales_price CHECK (price >= 0),
  CONSTRAINT chk_flash_sales_stock_quantity CHECK (stock_quantity >= 0),
  CONSTRAINT chk_flash_sales_time CHECK (end_time > start_time),
  CONSTRAINT chk_flash_sales_status CHECK (status IN (0,1))
) ENGINE=InnoDB;

INSERT INTO flash_sales(id,name,price,stock_quantity,product_id,start_time,end_time,status) VALUES
(1,'Keyboard Flash Sale',399.00,20,1,DATE_SUB(NOW(), INTERVAL 1 HOUR),DATE_ADD(NOW(), INTERVAL 7 DAY),0)
ON DUPLICATE KEY UPDATE name=VALUES(name);

CREATE TABLE IF NOT EXISTS orders (
  id VARCHAR(64) PRIMARY KEY,
  user_email VARCHAR(255) NOT NULL,
  flash_sale_id BIGINT NOT NULL,
  status VARCHAR(32) NOT NULL DEFAULT 'PENDING_PAYMENT',
  amount DECIMAL(11,2) NOT NULL DEFAULT 0,
  created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  paid_at DATETIME NULL,
  version BIGINT NOT NULL DEFAULT 1,
  UNIQUE KEY uk_order_user_flash_sale(user_email,flash_sale_id),
  INDEX idx_orders_flash_sale(flash_sale_id),
  INDEX idx_orders_user_created_at(user_email,created_at),
  CONSTRAINT fk_orders_flash_sale FOREIGN KEY(flash_sale_id) REFERENCES flash_sales(id),
  CONSTRAINT chk_orders_amount CHECK (amount >= 0),
  CONSTRAINT chk_orders_status CHECK (status IN ('PENDING_PAYMENT','PAID','CANCELLED')),
  CONSTRAINT chk_orders_version CHECK (version >= 1)
) ENGINE=InnoDB;

CREATE TABLE IF NOT EXISTS payments (
  id VARCHAR(64) PRIMARY KEY,
  order_id VARCHAR(64) NOT NULL UNIQUE,
  user_email VARCHAR(255) NOT NULL,
  amount DECIMAL(11,2) NOT NULL DEFAULT 0,
  status VARCHAR(32) NOT NULL DEFAULT 'PENDING',
  provider_transaction_id VARCHAR(128) NULL UNIQUE,
  created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  paid_at DATETIME NULL,
  version BIGINT NOT NULL DEFAULT 1,
  INDEX idx_payments_user_created_at(user_email,created_at),
  CONSTRAINT fk_payments_order FOREIGN KEY(order_id) REFERENCES orders(id),
  CONSTRAINT chk_payments_amount CHECK (amount >= 0),
  CONSTRAINT chk_payments_status CHECK (status IN ('PENDING','PAID','FAILED','CANCELLED')),
  CONSTRAINT chk_payments_version CHECK (version >= 1)
) ENGINE=InnoDB;

CREATE TABLE IF NOT EXISTS message_inbox (
  id VARCHAR(128) PRIMARY KEY,
  message_type VARCHAR(64) NOT NULL,
  processed_at DATETIME NOT NULL,
  created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  INDEX idx_message_inbox_created_at(created_at)
) ENGINE=InnoDB;

CREATE TABLE IF NOT EXISTS order_command_outbox (
  message_id VARCHAR(64) PRIMARY KEY,
  user_email VARCHAR(255) NOT NULL,
  flash_sale_id BIGINT NOT NULL,
  idempotency_key VARCHAR(128) NOT NULL,
  payload JSON NOT NULL,
  published_at DATETIME NULL,
  created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  attempts INT NOT NULL DEFAULT 0,
  next_attempt_at DATETIME NULL,
  locked_until DATETIME NULL,
  lock_token VARCHAR(64) NOT NULL DEFAULT '',
  last_error VARCHAR(1024) NOT NULL DEFAULT '',
  terminal_at DATETIME NULL,
  terminal_reason VARCHAR(255) NOT NULL DEFAULT '',
  INDEX idx_order_command_dispatch(published_at,next_attempt_at,locked_until,created_at),
  INDEX idx_order_command_pending(flash_sale_id,terminal_at,message_id),
  INDEX idx_order_command_user_activity(user_email,flash_sale_id),
  UNIQUE KEY uk_order_command_idempotency(user_email,flash_sale_id,idempotency_key),
  CONSTRAINT chk_order_command_attempts CHECK (attempts >= 0)
) ENGINE=InnoDB;

CREATE TABLE IF NOT EXISTS event_outbox (
  event_id VARCHAR(64) PRIMARY KEY,
  event_type VARCHAR(128) NOT NULL,
  aggregate_type VARCHAR(64) NOT NULL,
  aggregate_id VARCHAR(64) NOT NULL,
  aggregate_version INT NOT NULL,
  payload JSON NOT NULL,
  published_at DATETIME NULL,
  created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  attempts INT NOT NULL DEFAULT 0,
  next_attempt_at DATETIME NULL,
  locked_until DATETIME NULL,
  lock_token VARCHAR(64) NOT NULL DEFAULT '',
  last_error VARCHAR(1024) NOT NULL DEFAULT '',
  INDEX idx_event_outbox_dispatch(published_at,next_attempt_at,locked_until,created_at),
  INDEX idx_event_outbox_type(event_type,created_at),
  INDEX idx_event_outbox_aggregate(aggregate_type,aggregate_id),
  UNIQUE KEY uk_event_outbox_aggregate_version(aggregate_type,aggregate_id,aggregate_version),
  CONSTRAINT chk_event_outbox_attempts CHECK (attempts >= 0),
  CONSTRAINT chk_event_outbox_aggregate_version CHECK (aggregate_version >= 1)
) ENGINE=InnoDB;
