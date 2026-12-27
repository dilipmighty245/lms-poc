CREATE SCHEMA IF NOT EXISTS audit;
CREATE TABLE IF NOT EXISTS audit.events (
  schema_version integer NOT NULL,
  event_id text NOT NULL,
  operation_id text NOT NULL,
  phase text NOT NULL CHECK (phase IN ('intent','outcome')),
  chain_id text NOT NULL,
  tenant_id text,
  seq bigint NOT NULL,
  occurred_at timestamptz NOT NULL,
  actor_type text NOT NULL CHECK (actor_type IN ('anonymous','user','service','device','system')),
  actor_id text,
  action text NOT NULL,
  object_type text NOT NULL,
  object_id text,
  object_version integer,
  subject_id text,
  role_code text,
  scope_kind text,
  scope_id text,
  result text CHECK (result IN ('success','denied','error','partial','unknown','no_op')),
  reason_code text NOT NULL,
  request_id text NOT NULL,
  ip_class text NOT NULL CHECK (ip_class IN ('public','private','loopback','unknown')),
  prev_hash text NOT NULL CHECK (prev_hash ~ '^[0-9a-fA-F]{64}$'),
  hash text NOT NULL CHECK (hash ~ '^[0-9a-fA-F]{64}$'),
  PRIMARY KEY (chain_id, seq),
  UNIQUE (event_id),
  UNIQUE (chain_id, operation_id, phase),
  CHECK ((phase = 'intent' AND result IS NULL) OR (phase = 'outcome' AND result IS NOT NULL))
);
CREATE INDEX IF NOT EXISTS events_chain_occurred_idx ON audit.events (chain_id, occurred_at);
CREATE INDEX IF NOT EXISTS events_unresolved_idx ON audit.events (chain_id, occurred_at) WHERE phase = 'intent';
