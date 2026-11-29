-- A session has at most one grant, bound to the holder's controller record.
CREATE TABLE aman_forced_fmp (
    session_id INTEGER PRIMARY KEY REFERENCES sessions(id) ON DELETE CASCADE,
    airport VARCHAR NOT NULL,
    callsign VARCHAR NOT NULL,
    cid VARCHAR NOT NULL,
    granted_at TIMESTAMPTZ NOT NULL,
    controller_id INTEGER NOT NULL,
    fmp_frequencies TEXT[] NOT NULL
);

-- Match the MHz/Hz forms understood by the application. Truncate extra
-- decimals and use the same three-decimal MHz representation as the config.
CREATE FUNCTION aman_normalize_frequency(frequency TEXT) RETURNS TEXT
LANGUAGE sql IMMUTABLE STRICT AS $$
    SELECT CASE
        WHEN value ~ '^[+]?[0-9]+[.][[:space:]]*[0-9]*$'
            THEN to_char(trunc(regexp_replace(value, '[[:space:]]', '', 'g')::numeric, 3), 'FM999999999999990.000')
        WHEN value ~ '^[+]?[0-9]+$'
            THEN to_char(trunc(value::numeric / 1000000, 3), 'FM999999999999990.000')
    END
    FROM (SELECT regexp_replace(frequency, '^[[:space:]]+|[[:space:]]+$', '', 'g') AS value) AS input;
$$;

CREATE FUNCTION revoke_aman_forced_fmp_on_controller_presence() RETURNS TRIGGER
LANGUAGE plpgsql AS $$
DECLARE
    affected_session INTEGER;
BEGIN
    IF TG_OP = 'UPDATE' THEN
        IF (OLD.position, OLD.observer, OLD.cid) IS NOT DISTINCT FROM (NEW.position, NEW.observer, NEW.cid) THEN
            RETURN NULL;
        END IF;
    END IF;
    IF TG_OP = 'DELETE' THEN
        affected_session := OLD.session;
    ELSE
        affected_session := NEW.session;
    END IF;

    -- Serialize with grant creation. A committed controller presence change
    -- and the revocation of any affected grant are visible together.
    PERFORM 1 FROM sessions WHERE id = affected_session FOR NO KEY UPDATE;
    IF NOT FOUND THEN
        -- The session cascade already deletes its grants.
        RETURN NULL;
    END IF;

    IF TG_OP = 'DELETE' THEN
        DELETE FROM aman_forced_fmp WHERE session_id = affected_session AND controller_id = OLD.id;
    ELSE
        DELETE FROM aman_forced_fmp
        WHERE session_id = affected_session
          AND ((controller_id = NEW.id AND (NEW.observer OR NEW.cid IS DISTINCT FROM cid))
              OR (NOT NEW.observer AND aman_normalize_frequency(NEW.position) = ANY(fmp_frequencies)));
    END IF;
    RETURN NULL;
END;
$$;

CREATE TRIGGER aman_forced_fmp_controller_presence
AFTER INSERT OR UPDATE OF position, observer, cid OR DELETE ON controllers
FOR EACH ROW EXECUTE FUNCTION revoke_aman_forced_fmp_on_controller_presence();
