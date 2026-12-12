-- kashi's viewing picture for this person ('' = none): the avatar the
-- Attendance page shows instead of initials. Not the machine's face photo
-- (photo_sha); a viewing picture never goes to the attendance machine.
ALTER TABLE salespersons ADD COLUMN view_photo_sha TEXT NOT NULL DEFAULT '';
