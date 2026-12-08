-- The "please pay" card the till shows after each checkout while kashi has it
-- on for this branch, as JSON (payment_reminder.go); '' is off.
ALTER TABLE settings ADD COLUMN payment_reminder text NOT NULL DEFAULT '';
