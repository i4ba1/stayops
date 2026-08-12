CREATE EXTENSION IF NOT EXISTS pgcrypto;

CREATE TABLE property (
  id UUID PRIMARY KEY,
  code TEXT NOT NULL UNIQUE,
  name TEXT NOT NULL,
  timezone TEXT NOT NULL,
  currency CHAR(3) NOT NULL,
  status TEXT NOT NULL CHECK (status IN ('ACTIVE', 'INACTIVE')),
  availability_version BIGINT NOT NULL DEFAULT 1,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE TABLE room_type (
  id UUID PRIMARY KEY,
  property_id UUID NOT NULL REFERENCES property(id),
  code TEXT NOT NULL,
  name TEXT NOT NULL,
  capacity SMALLINT NOT NULL CHECK (capacity > 0),
  status TEXT NOT NULL CHECK (status IN ('ACTIVE', 'INACTIVE')),
  UNIQUE (property_id, code)
);
CREATE TABLE rate_plan (
  id UUID PRIMARY KEY,
  property_id UUID NOT NULL REFERENCES property(id),
  code TEXT NOT NULL,
  name TEXT NOT NULL,
  nightly_rate NUMERIC(12, 2) NOT NULL CHECK (nightly_rate >= 0),
  active BOOLEAN NOT NULL DEFAULT true,
  UNIQUE (property_id, code)
);
CREATE TABLE inventory (
  property_id UUID NOT NULL REFERENCES property(id),
  room_type_id UUID NOT NULL REFERENCES room_type(id),
  inventory_date DATE NOT NULL,
  total INTEGER NOT NULL CHECK (total >= 0),
  reserved INTEGER NOT NULL DEFAULT 0 CHECK (reserved >= 0 AND reserved <= total),
  version BIGINT NOT NULL DEFAULT 1,
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY (property_id, room_type_id, inventory_date)
);
CREATE INDEX ix_inventory_property_date ON inventory (property_id, inventory_date, room_type_id);
CREATE TABLE guest (
  id UUID PRIMARY KEY,
  name TEXT NOT NULL,
  email TEXT NOT NULL UNIQUE,
  phone TEXT NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE TABLE reservation_identity (
  id UUID PRIMARY KEY,
  confirmation_code TEXT NOT NULL UNIQUE,
  created_at TIMESTAMPTZ NOT NULL
);
CREATE TABLE reservation (
  id UUID NOT NULL,
  confirmation_code TEXT NOT NULL,
  property_id UUID NOT NULL REFERENCES property(id),
  guest_id UUID NOT NULL REFERENCES guest(id),
  status TEXT NOT NULL CHECK (status IN ('PENDING', 'CONFIRMED', 'CHECKED_IN', 'CHECKED_OUT', 'CANCELLED', 'FAILED')),
  check_in_date DATE NOT NULL,
  check_out_date DATE NOT NULL,
  currency CHAR(3) NOT NULL,
  total_amount NUMERIC(12, 2) NOT NULL CHECK (total_amount >= 0),
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  CHECK (check_out_date > check_in_date),
  PRIMARY KEY (id, created_at),
  FOREIGN KEY (id) REFERENCES reservation_identity(id)
) PARTITION BY RANGE (created_at);
CREATE TABLE reservation_default PARTITION OF reservation DEFAULT;
CREATE INDEX ix_reservation_property_stay_status ON reservation (property_id, check_in_date, check_out_date, status);
CREATE TABLE reservation_room (
  id UUID PRIMARY KEY,
  reservation_id UUID NOT NULL,
  reservation_created_at TIMESTAMPTZ NOT NULL,
  room_type_id UUID NOT NULL REFERENCES room_type(id),
  rate_plan_id UUID NOT NULL REFERENCES rate_plan(id),
  quantity INTEGER NOT NULL CHECK (quantity > 0),
  nightly_rate NUMERIC(12, 2) NOT NULL CHECK (nightly_rate >= 0),
  FOREIGN KEY (reservation_id, reservation_created_at) REFERENCES reservation(id, created_at)
);
CREATE INDEX ix_reservation_room_reservation ON reservation_room (reservation_id);
CREATE TABLE reservation_event (id UUID PRIMARY KEY, reservation_id UUID NOT NULL, event_type TEXT NOT NULL, occurred_at TIMESTAMPTZ NOT NULL, payload JSONB NOT NULL);
CREATE TABLE idempotency_key (
  key TEXT PRIMARY KEY,
  scope TEXT NOT NULL,
  request_hash BYTEA NOT NULL,
  state TEXT NOT NULL CHECK (state IN ('IN_PROGRESS', 'COMPLETED')),
  response_code INTEGER,
  response_body JSONB,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  expires_at TIMESTAMPTZ NOT NULL
);
CREATE TABLE outbox_event (event_id UUID PRIMARY KEY, event_type TEXT NOT NULL, aggregate_type TEXT NOT NULL, aggregate_id UUID NOT NULL, property_id UUID, occurred_at TIMESTAMPTZ NOT NULL, payload JSONB NOT NULL, status TEXT NOT NULL DEFAULT 'PENDING', created_at TIMESTAMPTZ NOT NULL DEFAULT now());

INSERT INTO property (id, code, name, timezone, currency, status) VALUES ('00000000-0000-0000-0000-000000000001', 'DEMO', 'StayOps Demo Hotel', 'Asia/Jakarta', 'IDR', 'ACTIVE');
INSERT INTO room_type (id, property_id, code, name, capacity, status) VALUES ('00000000-0000-0000-0000-000000000011', '00000000-0000-0000-0000-000000000001', 'DELUXE', 'Deluxe Room', 2, 'ACTIVE');
INSERT INTO rate_plan (id, property_id, code, name, nightly_rate) VALUES ('00000000-0000-0000-0000-000000000021', '00000000-0000-0000-0000-000000000001', 'FLEX', 'Flexible', 750000.00);
INSERT INTO inventory (property_id, room_type_id, inventory_date, total)
SELECT '00000000-0000-0000-0000-000000000001', '00000000-0000-0000-0000-000000000011', day::date, 5
FROM generate_series(current_date, current_date + interval '180 days', interval '1 day') AS day;
