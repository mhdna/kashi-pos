-- Staff on the attendance machine. photo_sha comes from kashi with the
-- salespersons feed ('' = no photo). attendance_machine_staff remembers what
-- this till last put on the machine for each person (attendance_staff.go),
-- so it only writes to the machine when the name, ID or photo changed.
ALTER TABLE salespersons ADD COLUMN photo_sha TEXT NOT NULL DEFAULT '';

CREATE TABLE attendance_machine_staff (
  salesperson_id INTEGER PRIMARY KEY REFERENCES salespersons(id) ON DELETE CASCADE,
  -- "<user id>|<name>|<photo sha>" last written successfully.
  pushed TEXT NOT NULL DEFAULT '',
  -- The machine's UserID last written, to find the person when kashi changes it.
  device_user_id TEXT NOT NULL DEFAULT '',
  -- The last failed attempt: what it tried to write, why it failed and when
  -- (RFC 3339). The same thing is retried after a pause; a change in kashi
  -- is tried at once.
  tried TEXT NOT NULL DEFAULT '',
  error TEXT NOT NULL DEFAULT '',
  tried_at TEXT NOT NULL DEFAULT ''
);
