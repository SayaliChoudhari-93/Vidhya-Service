--liquibase formatted sql
-- Learning: a school buys the Premium package itself.
--
-- Why: until now only the platform admin switched a school's Premium
-- package on. Now the principal orders it for 1, 2 or 3 years, pays the
-- company by UPI and gives the payment reference; the platform admin checks
-- the money arrived and approves. Every school pays the platform's price
-- list (by default Rs. 20,000 / 40,000 / 50,000 for 1 / 2 / 3 years) unless
-- the platform admin gives it its own prices (a concession, for example for
-- a government school). Approval extends school_premium_packages.premium_until (after
-- the current end, when the package is still on); the package then ends by
-- itself after that day.

--changeset vidhya:048a-premium-package-prices
-- The platform's price list of the Premium package, in paise: one row.
CREATE TABLE IF NOT EXISTS premium_package_price_list (
    id              VARCHAR(20)  PRIMARY KEY,
    price_1y_paise  INTEGER      NOT NULL DEFAULT 2000000,
    price_2y_paise  INTEGER      NOT NULL DEFAULT 4000000,
    price_3y_paise  INTEGER      NOT NULL DEFAULT 5000000,
    updated_by      VARCHAR(64)  REFERENCES users (id) ON DELETE SET NULL,
    updated_at      TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    CONSTRAINT ck_package_price_list_id CHECK (id = 'platform'),
    CONSTRAINT ck_package_price_list CHECK (price_1y_paise BETWEEN 100 AND 100000000
        AND price_2y_paise BETWEEN 100 AND 200000000 AND price_3y_paise BETWEEN 100 AND 300000000)
);
INSERT INTO premium_package_price_list (id) VALUES ('platform') ON CONFLICT (id) DO NOTHING;
-- A school's own prices (a concession), set by the platform admin only.
-- A NULL price: that plan costs the price list's amount.
CREATE TABLE IF NOT EXISTS school_package_prices (
    school_id       VARCHAR(64)  PRIMARY KEY REFERENCES schools (id) ON DELETE CASCADE,
    price_1y_paise  INTEGER,
    price_2y_paise  INTEGER,
    price_3y_paise  INTEGER,
    reason          VARCHAR(400) NOT NULL DEFAULT '',
    updated_by      VARCHAR(64)  REFERENCES users (id) ON DELETE SET NULL,
    updated_at      TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    CONSTRAINT ck_school_package_prices CHECK ((price_1y_paise IS NULL OR price_1y_paise BETWEEN 100 AND 100000000)
        AND (price_2y_paise IS NULL OR price_2y_paise BETWEEN 100 AND 200000000)
        AND (price_3y_paise IS NULL OR price_3y_paise BETWEEN 100 AND 300000000))
);
--rollback DROP TABLE IF EXISTS school_package_prices;
--rollback DROP TABLE IF EXISTS premium_package_price_list;

--changeset vidhya:048b-premium-package-orders
-- A school's order for the Premium package. The amount is fixed when it is
-- ordered (the school's price for that plan then); list_price_paise is the
-- price list's amount then, to show a concession. A school has at most one open
-- order (waiting for payment or approval). A payment reference is used once.
CREATE TABLE IF NOT EXISTS premium_package_orders (
    id                    VARCHAR(64)  PRIMARY KEY,
    school_id             VARCHAR(64)  NOT NULL REFERENCES schools (id) ON DELETE CASCADE,
    years                 INTEGER      NOT NULL,
    amount_paise          INTEGER      NOT NULL,
    list_price_paise      INTEGER      NOT NULL,
    status                VARCHAR(20)  NOT NULL DEFAULT 'AWAITING_PAYMENT',
    note                  VARCHAR(400) NOT NULL DEFAULT '',
    ordered_by            VARCHAR(64)  REFERENCES users (id) ON DELETE SET NULL,
    payment_mode          VARCHAR(20),
    payment_ref           VARCHAR(60),
    payment_submitted_at  TIMESTAMPTZ,
    payment_submitted_by  VARCHAR(64)  REFERENCES users (id) ON DELETE SET NULL,
    decided_by            VARCHAR(64)  REFERENCES users (id) ON DELETE SET NULL,
    decided_at            TIMESTAMPTZ,
    reason                VARCHAR(400) NOT NULL DEFAULT '',
    starts_on             DATE,
    ends_on               DATE,
    created_at            TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at            TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    CONSTRAINT ck_package_order_status CHECK (status IN ('AWAITING_PAYMENT', 'PAYMENT_SUBMITTED', 'APPROVED', 'REJECTED', 'CANCELLED')),
    CONSTRAINT ck_package_order_years CHECK (years BETWEEN 1 AND 3),
    CONSTRAINT ck_package_order_amount CHECK (amount_paise BETWEEN 100 AND 300000000),
    CONSTRAINT ck_package_order_mode CHECK (payment_mode IS NULL OR payment_mode IN ('UPI', 'ONLINE', 'DEMO')),
    CONSTRAINT ck_package_order_payment CHECK (status NOT IN ('PAYMENT_SUBMITTED', 'APPROVED') OR payment_ref IS NOT NULL),
    CONSTRAINT ck_package_order_dates CHECK (status <> 'APPROVED' OR (starts_on IS NOT NULL AND ends_on IS NOT NULL AND ends_on >= starts_on))
);
CREATE UNIQUE INDEX IF NOT EXISTS uq_package_order_ref ON premium_package_orders (payment_ref) WHERE payment_ref IS NOT NULL;
CREATE UNIQUE INDEX IF NOT EXISTS uq_package_order_open ON premium_package_orders (school_id) WHERE status IN ('AWAITING_PAYMENT', 'PAYMENT_SUBMITTED');
CREATE INDEX IF NOT EXISTS idx_package_orders_status ON premium_package_orders (status, updated_at);
--rollback DROP TABLE IF EXISTS premium_package_orders;
