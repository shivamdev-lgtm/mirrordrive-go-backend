CREATE TYPE order_status AS ENUM ('created', 'paid', 'failed', 'cancelled', 'refunded', 'completed', 'renewal_pending', 'renewal_failed');

CREATE TABLE IF NOT EXISTS orders (
    id                      UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    pg_order_id             VARCHAR(255) UNIQUE NOT NULL,
    pg_vendor               pg_vendors NOT NULL,
    plan_id                 UUID NOT NULL REFERENCES plans(id) ON DELETE CASCADE,
    user_id                 UUID NOT NULL REFERENCES users(user_id) ON DELETE CASCADE,
    status                  order_status     NOT NULL DEFAULT 'created',
    created_at_utc          TIMESTAMP NOT NULL DEFAULT NOW(),
    updated_at_utc          TIMESTAMP
);