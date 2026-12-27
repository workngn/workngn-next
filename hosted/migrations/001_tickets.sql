CREATE SCHEMA hosted;

CREATE TABLE hosted.schema_version (
    version integer PRIMARY KEY
);

CREATE TABLE hosted.users (
    id text PRIMARY KEY CHECK (id <> '')
);

CREATE TABLE hosted.sessions (
    id text PRIMARY KEY CHECK (id <> ''),
    user_id text NOT NULL REFERENCES hosted.users(id),
    expires_at timestamptz NOT NULL,
    active boolean NOT NULL DEFAULT false
);

CREATE TABLE hosted.workspaces (
    id text PRIMARY KEY CHECK (id <> '')
);

CREATE TABLE hosted.memberships (
    workspace_id text NOT NULL REFERENCES hosted.workspaces(id),
    user_id text NOT NULL REFERENCES hosted.users(id),
    role text NOT NULL CHECK (role IN ('owner', 'member', 'viewer')),
    active boolean NOT NULL DEFAULT false,
    PRIMARY KEY (workspace_id, user_id)
);

CREATE TABLE hosted.tickets (
    workspace_id text NOT NULL REFERENCES hosted.workspaces(id),
    id text NOT NULL CHECK (id <> ''),
    body text NOT NULL CHECK (octet_length(body) BETWEEN 1 AND 32768),
    PRIMARY KEY (workspace_id, id)
);

INSERT INTO hosted.schema_version VALUES (1);
