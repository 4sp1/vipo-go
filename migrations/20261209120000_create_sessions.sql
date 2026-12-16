-- +goose Up
CREATE TABLE sessions (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    status INTEGER NOT NULL DEFAULT 0,
    started_at INTEGER,
    duration_ms INTEGER NOT NULL DEFAULT 0,
    pauses TEXT NOT NULL DEFAULT '[]',
    last_change INTEGER
);
INSERT INTO sessions (id) VALUES (1);

-- +goose Down
DROP TABLE sessions;
