-- The attendance machine's access log (every face, card or PIN at the door,
-- staff and visitors, allowed or refused) with its camera snapshot, sent on
-- to kashi (attendance_access_log.go).
--
-- akuvox_panel_password is the machine's web panel admin password, needed
-- to read the log. Like akuvox_password it never leaves this till.
-- access_log_last_id / _date: the newest log entry already read, so each
-- pass reads only what is new.
ALTER TABLE attendance_config ADD COLUMN akuvox_panel_password TEXT NOT NULL DEFAULT '';
ALTER TABLE attendance_config ADD COLUMN access_log_last_id INTEGER NOT NULL DEFAULT 0;
ALTER TABLE attendance_config ADD COLUMN access_log_last_date TEXT NOT NULL DEFAULT '';

-- Entries read from the machine and waiting to reach kashi (an offline till
-- sends them later). A row is dropped a few days after both it and its
-- picture were sent.
CREATE TABLE attendance_access_log_outbox (
  device_entry_id INTEGER PRIMARY KEY,
  device_user_id TEXT NOT NULL DEFAULT '',
  name TEXT NOT NULL DEFAULT '',
  method INTEGER NOT NULL DEFAULT 0,
  door TEXT NOT NULL DEFAULT '',
  status INTEGER NOT NULL DEFAULT 0,
  happened_at TEXT NOT NULL,            -- machine's local time, "YYYY-MM-DD HH:MM:SS"
  picture_name TEXT NOT NULL DEFAULT '',
  picture BLOB,
  -- '' not fetched yet, 'fetched', 'missing' (the machine has none),
  -- 'failed' (gave up after a few tries).
  picture_state TEXT NOT NULL DEFAULT '',
  picture_tries INTEGER NOT NULL DEFAULT 0,
  sent_at TEXT NOT NULL DEFAULT '',
  picture_sent_at TEXT NOT NULL DEFAULT '',
  last_error TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
);
