-- Focus sessions, practice problems and how much energy there is right now.

CREATE TABLE focus_sessions (
    id              TEXT PRIMARY KEY,
    action_key      TEXT NOT NULL DEFAULT '',  -- the recommendation it came from, or empty
    title           TEXT NOT NULL,
    goal            TEXT NOT NULL DEFAULT '',  -- the full task, when title is only its first step
    project_id      TEXT REFERENCES projects(id) ON DELETE SET NULL,
    planned_minutes INTEGER NOT NULL CHECK (planned_minutes > 0),
    started_at      INTEGER NOT NULL,
    ended_at        INTEGER,
    -- done: finished the thing. stopped: put it down. expired: never ended by
    -- hand, so only the planned time is counted.
    outcome         TEXT CHECK (outcome IN ('done','stopped','expired')),
    next_step       TEXT NOT NULL DEFAULT ''   -- where to pick up, in the user's words
) STRICT;
CREATE INDEX focus_time ON focus_sessions(started_at);
CREATE UNIQUE INDEX focus_one_open ON focus_sessions((1)) WHERE ended_at IS NULL;

CREATE TABLE problems (
    id           TEXT PRIMARY KEY,
    slug         TEXT NOT NULL UNIQUE,
    title        TEXT NOT NULL,
    difficulty   TEXT NOT NULL DEFAULT '' CHECK (difficulty IN ('','easy','medium','hard')),
    topics       TEXT NOT NULL DEFAULT '[]',
    notes        TEXT NOT NULL DEFAULT '',
    review_stage INTEGER NOT NULL DEFAULT 0,
    review_on    TEXT,                        -- next review day, NULL when finished with it
    created_at   INTEGER NOT NULL,
    updated_at   INTEGER NOT NULL
) STRICT;
CREATE INDEX problems_review ON problems(review_on);

CREATE TABLE problem_attempts (
    id          TEXT PRIMARY KEY,
    problem_id  TEXT NOT NULL REFERENCES problems(id) ON DELETE CASCADE,
    at          INTEGER NOT NULL,
    result      TEXT NOT NULL CHECK (result IN ('solved','struggled','failed')),
    source      TEXT NOT NULL,                -- leetcode | manual
    external_id TEXT,                         -- submission id, so a sync never counts twice
    UNIQUE (source, external_id)
) STRICT;
CREATE INDEX attempts_time ON problem_attempts(at);
CREATE INDEX attempts_problem ON problem_attempts(problem_id, at);

CREATE TRIGGER problems_deleted AFTER DELETE ON problems BEGIN
    INSERT OR REPLACE INTO deletions VALUES ('problem', OLD.id, CAST(unixepoch('subsec') * 1000 AS INTEGER));
END;
