-- 001: ledger book schema (architecture spec §5).

-- orders — order state recorded/updated by the Ledger API.

CREATE TABLE IF NOT EXISTS orders (
    client_order_id VARCHAR(128) NOT NULL,
    account_id VARCHAR(128) NOT NULL,
    strategy_id VARCHAR(128) NOT NULL,
    ib_order_id BIGINT NULL,
    symbol VARCHAR(32) NOT NULL,
    side ENUM('BUY','SELL') NOT NULL,
    order_type VARCHAR(32) NOT NULL,
    qty DECIMAL(20,6) NOT NULL,
    limit_price DECIMAL(20,6) NULL,
    tif VARCHAR(16) NOT NULL,
    status ENUM('PENDING','SUBMITTED','PARTIAL','FILLED','CANCELLED','REJECTED') NOT NULL,
    error_msg TEXT NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (client_order_id),
    KEY idx_orders_account_created (account_id, created_at),
    KEY idx_orders_account_strategy (account_id, strategy_id),
    KEY idx_orders_status (status)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

-- fills — one execution event per row, idempotent on exec_id.

CREATE TABLE IF NOT EXISTS fills (
    exec_id VARCHAR(128) NOT NULL,
    client_order_id VARCHAR(128) NOT NULL,
    account_id VARCHAR(128) NOT NULL,
    symbol VARCHAR(32) NOT NULL,
    side ENUM('BUY','SELL') NOT NULL,
    qty DECIMAL(20,6) NOT NULL,
    price DECIMAL(20,6) NOT NULL,
    commission DECIMAL(20,6) NOT NULL DEFAULT 0,
    filled_at DATETIME(3) NOT NULL,
    PRIMARY KEY (exec_id),
    KEY idx_fills_order (client_order_id),
    KEY idx_fills_account_filled (account_id, filled_at),
    CONSTRAINT fk_fills_order FOREIGN KEY (client_order_id) REFERENCES orders (client_order_id) ON DELETE RESTRICT ON UPDATE RESTRICT
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

-- positions — latest broker position snapshot per (account, symbol).

CREATE TABLE IF NOT EXISTS positions (
    account_id VARCHAR(128) NOT NULL,
    symbol VARCHAR(32) NOT NULL,
    qty DECIMAL(20,6) NOT NULL,
    avg_cost DECIMAL(20,6) NOT NULL,
    market_price DECIMAL(20,6) NULL,
    unrealized_pnl DECIMAL(20,6) NOT NULL DEFAULT 0,
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (account_id, symbol)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

-- account_snapshots — periodic account equity and PnL snapshots.

CREATE TABLE IF NOT EXISTS account_snapshots (
    id CHAR(26) NOT NULL,
    account_id VARCHAR(128) NOT NULL,
    net_liq DECIMAL(20,6) NOT NULL,
    buying_power DECIMAL(20,6) NOT NULL,
    realized_pnl DECIMAL(20,6) NOT NULL DEFAULT 0,
    unrealized_pnl DECIMAL(20,6) NOT NULL DEFAULT 0,
    captured_at DATETIME(3) NOT NULL,
    PRIMARY KEY (id),
    KEY idx_account_snapshots_account_captured (account_id, captured_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
