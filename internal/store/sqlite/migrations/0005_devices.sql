-- Paired browsers and phones. Only a hash of each token is kept.
CREATE TABLE devices (
    id           TEXT PRIMARY KEY,
    name         TEXT NOT NULL,
    kind         TEXT NOT NULL CHECK (kind IN ('browser','phone')),
    token_hash   TEXT NOT NULL UNIQUE,
    created_at   INTEGER NOT NULL,
    last_seen_at INTEGER
) STRICT;

-- Time on the phone has no words worth searching.
DROP TRIGGER find_event_i;
CREATE TRIGGER find_event_i AFTER INSERT ON activity_events WHEN NEW.kind NOT IN ('app_used','phone_used','phone_pickups','phone_pause') BEGIN
    INSERT INTO search_docs(kind, ref, at, project_id, title) VALUES (
        CASE NEW.kind WHEN 'commit' THEN 'commit' WHEN 'file_changed' THEN 'file' WHEN 'page_read' THEN 'page' WHEN 'calendar' THEN 'event' ELSE NEW.source END,
        NEW.id, NEW.occurred_at, NEW.project_id, NEW.title);
END;
