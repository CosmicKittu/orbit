-- Full-text search over everything worth finding again, kept current by triggers.

CREATE TABLE search_docs (
    id         INTEGER PRIMARY KEY,
    kind       TEXT NOT NULL,     -- project | milestone | task | idea | thought | commit | file | page | github | event | problem | focus
    ref        TEXT NOT NULL,     -- id of the row it came from
    at         INTEGER NOT NULL,
    project_id TEXT,
    title      TEXT NOT NULL,
    body       TEXT NOT NULL DEFAULT '',
    UNIQUE (kind, ref)
) STRICT;
CREATE INDEX search_docs_ref ON search_docs(ref);

CREATE VIRTUAL TABLE search_index USING fts5(title, body, content='search_docs', content_rowid='id',
    tokenize='porter unicode61 remove_diacritics 2', prefix='2 3');
CREATE TRIGGER search_docs_ai AFTER INSERT ON search_docs BEGIN
    INSERT INTO search_index(rowid, title, body) VALUES (NEW.id, NEW.title, NEW.body);
END;
CREATE TRIGGER search_docs_ad AFTER DELETE ON search_docs BEGIN
    INSERT INTO search_index(search_index, rowid, title, body) VALUES ('delete', OLD.id, OLD.title, OLD.body);
END;
CREATE TRIGGER search_docs_au AFTER UPDATE ON search_docs BEGIN
    INSERT INTO search_index(search_index, rowid, title, body) VALUES ('delete', OLD.id, OLD.title, OLD.body);
    INSERT INTO search_index(rowid, title, body) VALUES (NEW.id, NEW.title, NEW.body);
END;

CREATE TRIGGER find_project_i AFTER INSERT ON projects BEGIN
    INSERT INTO search_docs(kind, ref, at, project_id, title, body) VALUES ('project', NEW.id, NEW.created_at, NEW.id, NEW.name,
        concat_ws(' ', NEW.why, NEW.problem, NEW.learn, NEW.outcome, NEW.done_when, NEW.objective));
END;
CREATE TRIGGER find_project_u AFTER UPDATE ON projects BEGIN
    UPDATE search_docs SET title = NEW.name, body = concat_ws(' ', NEW.why, NEW.problem, NEW.learn, NEW.outcome, NEW.done_when, NEW.objective)
        WHERE kind = 'project' AND ref = NEW.id;
END;
CREATE TRIGGER find_project_d AFTER DELETE ON projects BEGIN DELETE FROM search_docs WHERE ref = OLD.id; END;

CREATE TRIGGER find_milestone_i AFTER INSERT ON milestones BEGIN
    INSERT INTO search_docs(kind, ref, at, project_id, title) VALUES ('milestone', NEW.id, NEW.created_at, NEW.project_id, NEW.title);
END;
CREATE TRIGGER find_milestone_u AFTER UPDATE ON milestones BEGIN
    UPDATE search_docs SET title = NEW.title, at = COALESCE(NEW.completed_at, NEW.created_at) WHERE kind = 'milestone' AND ref = NEW.id;
END;
CREATE TRIGGER find_milestone_d AFTER DELETE ON milestones BEGIN DELETE FROM search_docs WHERE ref = OLD.id; END;

CREATE TRIGGER find_task_i AFTER INSERT ON tasks BEGIN
    INSERT INTO search_docs(kind, ref, at, project_id, title, body) VALUES ('task', NEW.id, NEW.created_at, NEW.project_id, NEW.title, concat_ws(' ', NEW.starting_step, NEW.notes));
END;
CREATE TRIGGER find_task_u AFTER UPDATE ON tasks BEGIN
    UPDATE search_docs SET title = NEW.title, body = concat_ws(' ', NEW.starting_step, NEW.notes), project_id = NEW.project_id,
        at = COALESCE(NEW.completed_at, NEW.created_at) WHERE kind = 'task' AND ref = NEW.id;
END;
CREATE TRIGGER find_task_d AFTER DELETE ON tasks BEGIN DELETE FROM search_docs WHERE ref = OLD.id; END;

CREATE TRIGGER find_idea_i AFTER INSERT ON ideas BEGIN
    INSERT INTO search_docs(kind, ref, at, project_id, title, body) VALUES ('idea', NEW.id, NEW.created_at, NEW.project_id, NEW.title, NEW.notes);
END;
CREATE TRIGGER find_idea_u AFTER UPDATE ON ideas BEGIN
    UPDATE search_docs SET title = NEW.title, body = NEW.notes, project_id = NEW.project_id WHERE kind = 'idea' AND ref = NEW.id;
END;
CREATE TRIGGER find_idea_d AFTER DELETE ON ideas BEGIN DELETE FROM search_docs WHERE ref = OLD.id; END;

CREATE TRIGGER find_capture_i AFTER INSERT ON captures BEGIN
    INSERT INTO search_docs(kind, ref, at, title) VALUES ('thought', NEW.id, NEW.created_at, NEW.body);
END;
CREATE TRIGGER find_capture_d AFTER DELETE ON captures BEGIN DELETE FROM search_docs WHERE ref = OLD.id; END;

-- App usage has no words worth searching, so it is left out.
CREATE TRIGGER find_event_i AFTER INSERT ON activity_events WHEN NEW.kind <> 'app_used' BEGIN
    INSERT INTO search_docs(kind, ref, at, project_id, title) VALUES (
        CASE NEW.kind WHEN 'commit' THEN 'commit' WHEN 'file_changed' THEN 'file' WHEN 'page_read' THEN 'page' WHEN 'calendar' THEN 'event' ELSE NEW.source END,
        NEW.id, NEW.occurred_at, NEW.project_id, NEW.title);
END;
-- Scans rewrite known events often. Only a real change touches the index.
CREATE TRIGGER find_event_u AFTER UPDATE ON activity_events
    WHEN NEW.kind <> 'app_used' AND (NEW.title IS NOT OLD.title OR NEW.project_id IS NOT OLD.project_id OR NEW.occurred_at IS NOT OLD.occurred_at) BEGIN
    UPDATE search_docs SET title = NEW.title, project_id = NEW.project_id, at = NEW.occurred_at WHERE ref = NEW.id;
END;
CREATE TRIGGER find_event_d AFTER DELETE ON activity_events BEGIN DELETE FROM search_docs WHERE ref = OLD.id; END;

CREATE TRIGGER find_problem_i AFTER INSERT ON problems BEGIN
    INSERT INTO search_docs(kind, ref, at, title, body) VALUES ('problem', NEW.id, NEW.created_at, NEW.title, concat_ws(' ', NEW.topics, NEW.notes));
END;
CREATE TRIGGER find_problem_u AFTER UPDATE ON problems BEGIN
    UPDATE search_docs SET title = NEW.title, body = concat_ws(' ', NEW.topics, NEW.notes) WHERE kind = 'problem' AND ref = NEW.id;
END;
CREATE TRIGGER find_attempt_i AFTER INSERT ON problem_attempts BEGIN
    UPDATE search_docs SET at = (SELECT MAX(at) FROM problem_attempts WHERE problem_id = NEW.problem_id) WHERE kind = 'problem' AND ref = NEW.problem_id;
END;
CREATE TRIGGER find_problem_d AFTER DELETE ON problems BEGIN DELETE FROM search_docs WHERE ref = OLD.id; END;

CREATE TRIGGER find_focus_u AFTER UPDATE ON focus_sessions WHEN NEW.ended_at IS NOT NULL BEGIN
    INSERT INTO search_docs(kind, ref, at, project_id, title, body) VALUES ('focus', NEW.id, NEW.started_at, NEW.project_id, NEW.title, NEW.next_step)
        ON CONFLICT (kind, ref) DO UPDATE SET title = excluded.title, body = excluded.body;
END;
CREATE TRIGGER find_focus_d AFTER DELETE ON focus_sessions BEGIN DELETE FROM search_docs WHERE ref = OLD.id; END;

-- What is already there.
INSERT INTO search_docs(kind, ref, at, project_id, title, body)
    SELECT 'project', id, created_at, id, name, concat_ws(' ', why, problem, learn, outcome, done_when, objective) FROM projects
    UNION ALL SELECT 'milestone', id, COALESCE(completed_at, created_at), project_id, title, '' FROM milestones
    UNION ALL SELECT 'task', id, COALESCE(completed_at, created_at), project_id, title, concat_ws(' ', starting_step, notes) FROM tasks
    UNION ALL SELECT 'idea', id, created_at, project_id, title, notes FROM ideas
    UNION ALL SELECT 'thought', id, created_at, NULL, body, '' FROM captures
    UNION ALL SELECT CASE kind WHEN 'commit' THEN 'commit' ELSE 'file' END, id, occurred_at, project_id, title, '' FROM activity_events
    UNION ALL SELECT 'problem', id, COALESCE((SELECT MAX(at) FROM problem_attempts a WHERE a.problem_id = problems.id), created_at), NULL, title, concat_ws(' ', topics, notes) FROM problems
    UNION ALL SELECT 'focus', id, started_at, project_id, title, next_step FROM focus_sessions WHERE ended_at IS NOT NULL;
