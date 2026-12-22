-- Journal, decisions, AI use, and when a project last changed state.

ALTER TABLE projects ADD COLUMN state_changed_at INTEGER;
UPDATE projects SET state_changed_at = COALESCE(completed_at, created_at);
CREATE TRIGGER project_state_i AFTER INSERT ON projects WHEN NEW.state_changed_at IS NULL BEGIN
    UPDATE projects SET state_changed_at = NEW.created_at WHERE id = NEW.id;
END;
CREATE TRIGGER project_state_u AFTER UPDATE OF state ON projects WHEN NEW.state <> OLD.state BEGIN
    UPDATE projects SET state_changed_at = NEW.updated_at WHERE id = NEW.id;
END;

-- One entry per day. facts are counted by Orbit, note is written by the user,
-- and reflection is written by an AI service. They are never mixed.
CREATE TABLE journal (
    day           TEXT PRIMARY KEY,           -- YYYY-MM-DD
    facts         TEXT NOT NULL,              -- JSON
    note          TEXT NOT NULL DEFAULT '',
    reflection    TEXT NOT NULL DEFAULT '',
    reflection_by TEXT NOT NULL DEFAULT '',   -- provider and model
    created_at    INTEGER NOT NULL,
    updated_at    INTEGER NOT NULL
) STRICT;

CREATE TABLE decisions (
    id         TEXT PRIMARY KEY,
    project_id TEXT REFERENCES projects(id) ON DELETE SET NULL,
    title      TEXT NOT NULL CHECK (length(trim(title)) > 0),   -- what was decided
    why        TEXT NOT NULL DEFAULT '',
    options    TEXT NOT NULL DEFAULT '',      -- what else was considered
    revisit_on TEXT,
    outcome    TEXT NOT NULL DEFAULT '',      -- how it turned out
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
) STRICT;
CREATE TRIGGER decisions_deleted AFTER DELETE ON decisions BEGIN
    INSERT OR REPLACE INTO deletions VALUES ('decision', OLD.id, CAST(unixepoch('subsec') * 1000 AS INTEGER));
    DELETE FROM search_docs WHERE ref = OLD.id;
END;
CREATE TRIGGER find_decision_i AFTER INSERT ON decisions BEGIN
    INSERT INTO search_docs(kind, ref, at, project_id, title, body) VALUES ('decision', NEW.id, NEW.created_at, NEW.project_id, NEW.title, concat_ws(' ', NEW.why, NEW.options, NEW.outcome));
END;
CREATE TRIGGER find_decision_u AFTER UPDATE ON decisions BEGIN
    UPDATE search_docs SET title = NEW.title, project_id = NEW.project_id, body = concat_ws(' ', NEW.why, NEW.options, NEW.outcome) WHERE kind = 'decision' AND ref = NEW.id;
END;
-- Only the user's own words are searchable; the facts are already in the index.
CREATE TRIGGER find_journal_u AFTER UPDATE OF note ON journal BEGIN
    DELETE FROM search_docs WHERE kind = 'journal' AND ref = NEW.day;
    INSERT INTO search_docs(kind, ref, at, title) SELECT 'journal', NEW.day, NEW.updated_at, NEW.note WHERE NEW.note <> '';
END;

-- Every request to an AI service, with exactly what was sent. It limits daily
-- use, answers repeated requests from here, and lets the user look back.
CREATE TABLE ai_requests (
    id         TEXT PRIMARY KEY,
    at         INTEGER NOT NULL,
    provider   TEXT NOT NULL,
    model      TEXT NOT NULL,
    purpose    TEXT NOT NULL,
    hash       TEXT NOT NULL,
    sent       TEXT NOT NULL,
    answer     TEXT NOT NULL DEFAULT '',
    error      TEXT NOT NULL DEFAULT '',
    tokens     INTEGER NOT NULL DEFAULT 0
) STRICT;
CREATE INDEX ai_requests_at ON ai_requests(at);
CREATE INDEX ai_requests_hash ON ai_requests(hash);
