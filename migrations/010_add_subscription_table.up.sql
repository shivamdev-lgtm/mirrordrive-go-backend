CREATE TYPE subscription_status AS ENUM (
    'created', 'authenticated', 'activated',
    'pending', 'completed', 'cancelled',
    'paused', 'halted', 'failed'
);

CREATE TABLE IF NOT EXISTS subscriptions (
    id                 UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    pg_subscription_id VARCHAR(255) UNIQUE NOT NULL,
    pg_vendor          pg_vendors NOT NULL,
    plan_id            UUID NOT NULL REFERENCES plans(id) ON DELETE CASCADE,
    user_id            UUID NOT NULL REFERENCES users(user_id) ON DELETE CASCADE,
    status             subscription_status NOT NULL DEFAULT 'created',
    start_date_utc     TIMESTAMP,
    end_date_utc       TIMESTAMP,
    next_billing_utc   TIMESTAMP,
    created_at_utc     TIMESTAMP NOT NULL DEFAULT NOW(),
    updated_at_utc     TIMESTAMP
);

CREATE TYPE payment_status AS ENUM (
    'created', 'charged', 'failed', 'refund_created', 
    'refund_completed', 'refund_failed'
);

CREATE TABLE IF NOT EXISTS payments (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    subscription_id UUID NOT NULL REFERENCES subscriptions(id) ON DELETE CASCADE,
    pg_payment_id   VARCHAR(255) UNIQUE NOT NULL,
    amount          BIGINT NOT NULL,
    currency        VARCHAR(10) NOT NULL,
    status          payment_status NOT NULL,
    refunded_amount BIGINT DEFAULT 0,
    created_at_utc  TIMESTAMP NOT NULL DEFAULT NOW(),
    updated_at_utc  TIMESTAMP
);

CREATE TABLE IF NOT EXISTS webhook_events (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    pg_event_id   VARCHAR(255) UNIQUE NOT NULL,  -- Webhook event ID
    received_at   TIMESTAMP NOT NULL DEFAULT NOW()
);