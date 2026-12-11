-- Production PostgreSQL Least-Privilege Role Provisioning
-- Separates schema DDL ownership (btcgateway_migrator) from runtime DML access (btcgateway_app).
-- Run once by a DBA / superuser on a freshly initialized production database before first boot:
--   psql -v app_pass="'<STRONG_RANDOM_APP_PASSWORD>'" -v migrator_pass="'<STRONG_RANDOM_MIGRATOR_PASSWORD>'" -f scripts/init-least-privilege-db.sql
--
-- Usage:
--   1. Run migrations using btcgateway_migrator (or initial owner).
--   2. Point runtime services (api & listener) DATABASE_URL to btcgateway_app.

DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'btcgateway_migrator') THEN
        CREATE ROLE btcgateway_migrator WITH LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT PASSWORD 'CHANGE_BEFORE_EXECUTION';
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'btcgateway_app') THEN
        CREATE ROLE btcgateway_app WITH LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT PASSWORD 'CHANGE_BEFORE_EXECUTION';
    END IF;
END
$$;

REVOKE ALL ON SCHEMA public FROM PUBLIC;
GRANT USAGE ON SCHEMA public TO btcgateway_app;
GRANT ALL ON SCHEMA public TO btcgateway_migrator;

-- Runtime application DML grants (least privilege)
GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO btcgateway_app;
GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA public TO btcgateway_app;

-- Enforce append-only semantics on financial ledger & audit trails even at role level
REVOKE UPDATE, DELETE, TRUNCATE ON TABLE audit_logs FROM btcgateway_app;
REVOKE UPDATE, DELETE, TRUNCATE ON TABLE ledger_entries FROM btcgateway_app;

ALTER DEFAULT PRIVILEGES FOR ROLE btcgateway_migrator IN SCHEMA public
    GRANT SELECT, INSERT, UPDATE ON TABLES TO btcgateway_app;
ALTER DEFAULT PRIVILEGES FOR ROLE btcgateway_migrator IN SCHEMA public
    GRANT USAGE, SELECT ON SEQUENCES TO btcgateway_app;
