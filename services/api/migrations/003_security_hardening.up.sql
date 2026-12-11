-- Migration 003: Database Immutability Triggers for Audit Logs & Financial Ledger Entries
-- Enforces append-only guarantees on audit_logs and ledger_entries at the PostgreSQL layer.

CREATE OR REPLACE FUNCTION prevent_audit_logs_mutation()
RETURNS TRIGGER
LANGUAGE plpgsql
AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        RAISE EXCEPTION 'audit_logs rows are immutable and cannot be deleted';
    END IF;

    IF TG_OP = 'UPDATE' THEN
        -- Allow PostgreSQL FK ON DELETE SET NULL on user_id / merchant_id only
        IF NEW.id IS DISTINCT FROM OLD.id
           OR NEW.network IS DISTINCT FROM OLD.network
           OR NEW.actor_type IS DISTINCT FROM OLD.actor_type
           OR NEW.actor_id IS DISTINCT FROM OLD.actor_id
           OR NEW.action IS DISTINCT FROM OLD.action
           OR NEW.resource_type IS DISTINCT FROM OLD.resource_type
           OR NEW.resource_id IS DISTINCT FROM OLD.resource_id
           OR NEW.ip_address IS DISTINCT FROM OLD.ip_address
           OR NEW.user_agent IS DISTINCT FROM OLD.user_agent
           OR NEW.metadata IS DISTINCT FROM OLD.metadata
           OR NEW.created_at IS DISTINCT FROM OLD.created_at
           OR (NEW.user_id IS DISTINCT FROM OLD.user_id AND NEW.user_id IS NOT NULL)
           OR (NEW.merchant_id IS DISTINCT FROM OLD.merchant_id AND NEW.merchant_id IS NOT NULL) THEN
            RAISE EXCEPTION 'audit_logs rows are append-only and cannot be modified';
        END IF;
        RETURN NEW;
    END IF;

    RETURN NULL;
END;
$$;

DROP TRIGGER IF EXISTS trg_audit_logs_immutable ON audit_logs;
CREATE TRIGGER trg_audit_logs_immutable
    BEFORE UPDATE OR DELETE ON audit_logs
    FOR EACH ROW
    EXECUTE FUNCTION prevent_audit_logs_mutation();

CREATE OR REPLACE FUNCTION prevent_ledger_entries_mutation()
RETURNS TRIGGER
LANGUAGE plpgsql
AS $$
BEGIN
    RAISE EXCEPTION 'ledger_entries rows are append-only and immutable (operation: %)', TG_OP;
END;
$$;

DROP TRIGGER IF EXISTS trg_ledger_entries_immutable ON ledger_entries;
CREATE TRIGGER trg_ledger_entries_immutable
    BEFORE UPDATE OR DELETE ON ledger_entries
    FOR EACH ROW
    EXECUTE FUNCTION prevent_ledger_entries_mutation();
