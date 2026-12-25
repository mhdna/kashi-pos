-- Every remote command this till has started, so one that central sends again
-- (its answer was lost) is answered again and never run twice: a return would
-- refund twice. outcome is '' while it runs.
CREATE TABLE ran_commands (
    central_url text not null,
    command_id integer not null,
    outcome text not null default '',
    error text not null default '',
    started_at text not null default (datetime('now')),
    PRIMARY KEY (central_url, command_id)
);
