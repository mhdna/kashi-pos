-- The till reads the attendance machine's whole access log history, not just
-- the last two days (attendance_access_log.go, readOlderAccessEntries).
-- access_log_oldest_id / _date: the oldest entry read so far, so each pass
-- reads further back; 0 before the history read starts.
-- access_log_history_done: the machine has nothing older.
ALTER TABLE attendance_config ADD COLUMN access_log_oldest_id INTEGER NOT NULL DEFAULT 0;
ALTER TABLE attendance_config ADD COLUMN access_log_oldest_date TEXT NOT NULL DEFAULT '';
ALTER TABLE attendance_config ADD COLUMN access_log_history_done INTEGER NOT NULL DEFAULT 0;
