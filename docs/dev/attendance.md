# Attendance

How punches get from the Akuvox door device into the till and on to central,
and the rules that decide which punches count. Code: `attendance.go`,
`attendance_push_server.go`, `attendance_probe.go`, `attendance_recorded.go`.

## Where a punch comes from

The till asks the device; the device never sends punches by itself.

| When the till pulls | What triggers it |
|---|---|
| Right after a punch | The device calls `http://<till>:8789/attendance/ping` ("Action URL" → "Relay Triggered" on the Akuvox). The till waits 0.5 s (the log entry may not exist yet), pulls, and retries once 1.5 s later if nothing new came in. |
| When the till starts | One pull, to catch punches made while it was off (the last person out after closing). |
| Every 60 s while the Attendance page is open | The page's own refresh. |
| Nothing else | There is **no background timer**. If the ping isn't set up on the device and nobody opens the Attendance page, punches wait for the next restart. |

- The ping carries no data and no trust. It only wakes a pull of the device
  the till already polls, and it's refused (403) unless it comes from the
  configured device IP.
- The ping listener address is `0.0.0.0:8789`, overridable with
  `KASHI_ATTENDANCE_PUSH_LISTEN`.
- The red/green attendance dot on the nav rail is a separate, cheap TCP
  connect to the device every second (`attendance_probe.go`). It says nothing
  about whether punches are being imported.
- Pulls are serialized (`attendanceSyncMu`), so the ping, startup and the page
  never import at the same time.

## What a pull asks for

`POST http://<device>/api/doorlog/get`, basic auth with the configured user,
15 s timeout, asking for `Status: Success` punches from **7 days before** the
date to the end of that date (`attendanceLookbackDays`).

- Until v1.1.75 (2026-10-30) it asked for that day only, so a punch made
  while the till was off was never fetched again. Anything older than 7 days
  that was missed then is still missing; nothing back-fills it.
- The code assumes the device may ignore the dates and send its whole
  history newest first. Only the **first 2000** records of the answer are
  looked at.
- Only `Success` punches are used. Failed or denied attempts are ignored.

## Which punches are imported

For each punch, in order:

1. **Device user linked to a salesperson?** The punch's device user ID must
   equal a salesperson's `attendance_user_id`. If not, it's not imported (see
   "Unlinked punches" below).
2. **Deleted or replaced by an approved request before?** The device keeps
   every punch forever and sends it again on every pull. A punch whose device
   event ID and time are in `attendance_event_audit` was taken away by an
   approved change and is skipped. Matched by event ID and time, not device IP,
   because the IP can change.
3. **Duplicate?** Two punches by the same salesperson on the same day closer
   together than the **duplicate interval** (Settings, seconds; 0 = off) are
   one punch. Only the first is kept.
4. Otherwise it's inserted into `salesperson_attendance_events` (`INSERT OR
   IGNORE`, so re-pulling is harmless) and queued for central.

Surprises:

- **The duplicate interval also deletes existing rows.** Every pull first runs
  `collapseAttendanceDuplicates` over the whole table, so raising the interval
  removes punches that were already imported, not just future ones.
- Every pull also deletes any live device punch that matches an audit copy
  (cleanup for an older build that re-imported removed punches).
- **IN/OUT comes from the device's `Type` field**, not from the order of the
  punches. The till never works out "first punch = in".
- Times are read as the branch's local time (see `docs/dev/data-and-config.md`,
  "Time zones").

## Unlinked punches

A punch by a device user linked to no salesperson (a visitor, or an employee
enrolled twice or under a new number) is **not attendance**, but since
v1.1.75 central is told about it: it's sent once with status `Skipped: unlinked`,
and `attendance_skipped_sent` (migration 000134) remembers which were sent,
since the device returns them on every pull. Central keeps them out of worked
hours and lists them so someone can link the user. Linking the user later
doesn't turn the old skipped punches into attendance by itself.

Only sent when sync is configured.

## Fixing punches: requests and approval

A cashier can't edit a punch. They file a request (`SubmitAttendanceComplaint`):

| Action | Meaning |
|---|---|
| `add` | A punch the device never recorded (forgot to clock, reader missed). |
| `replace` | Change an existing punch's time and/or IN/OUT. |
| `delete` | Remove an existing punch. |

- The request is stored as `pending` and sent to central (`acr-<id>-complaint`).
- It's decided either on the till with the **manager password**
  (`ApproveAttendanceComplaint`), or in central, which sends a
  `review_attendance_request` command. Both run the same code
  (`reviewAttendanceComplaint`).
- Only a `pending` request can be decided; a second decision is refused.
- Approving `replace`/`delete` copies the original punch to
  `attendance_event_audit` and deletes it; `replace`/`add` insert a new punch
  with `device_id = 'manual'`, `event_id = change-request-<id>`, status
  `Approved`. The new punch goes to central like any punch, labelled with who
  approved it.
- `AddAttendanceWithManagerApproval` files an `add` and approves it in one
  step, so it leaves the same trail.
- Manager approval on the till can be turned off per branch
  (`attendance_manager_approval`, on by default, central can push it). When
  off, requests wait for central.
- `CreateManualAttendanceEvent` (the legacy kashi-admin tool) records a punch
  with `device_id = 'admin-manual'` and no request.

So `device_id` tells you where a punch came from: the device IP, `manual`
(approved request) or `admin-manual`.

## The manager password

There is one manager password per till, stored as
`attendance_config.approver_password_hash`. Despite where it lives, it's the
manager password for **everything**: attendance approvals, opening the
Expenses and Loans pages, the Conversion page. An admin login skips it. It
never leaves the till (central has no column for it).

Hashing is plain unsalted SHA-256 (`hashPassword` in `app.go`), the same as
other till passwords.

## Other settings

- `attendance_cashier_history`: lets cashiers see attendance history.
- The device IP, user, password and enabled flag live in `attendance_config`.
  The password never leaves the till; the rest is in the settings report to
  central.
- The "checked in" popup only shows for punches less than 2 minutes old, at
  most 5 at a time, so a catch-up import doesn't flood the screen.

## Duplicate staff records

A till-only staff record (no `remote_id`) with the same attendance ID as exactly one kashi record is folded into it by `mergeDuplicateSalespersons`, at startup and after each staff pull: punches, requests, audit, sales and shift closings move; the duplicate stays, off and without an ID. Two kashi records on one ID are left alone.

## Staff on the machine

Code: `attendance_staff.go`. kashi is where staff are added and edited (Branches, Staff: name, attendance ID, face photo). The till writes them to the Akuvox through its HTTP API, so nobody uses the machine's admin panel.

| Topic | Rule |
| --- | --- |
| When | On start, after a salespersons pull that changed something, and every 2 minutes. Only active people with an attendance ID. |
| What changed | `attendance_machine_staff.pushed` keeps `<id>\|<name>\|<photo sha>` last written; equal means nothing to do. `photo_sha` comes from kashi's salespersons feed. |
| Calls | `GET /api/user/get`, `POST /api/user/add` (answers retcode 1 when saved), `POST /api/user/set` by the machine's row `ID`. |
| Photo | Fetched from kashi (`/branch/salesperson_photos/:remote_id`). **With the panel password** (always at Centro) it is uploaded like the panel's own Directory, User, Edit, Photo: the person's `web/user/get` row sent back unchanged to `web/user/edit?...&FaceStatus=1&faceupload=1` with the photo as multipart `file`, then the row is read again and `faceID > 0` means it was kept (`akuvox_panel_face.go`, `TestAttendanceStaffPanel*`). The panel session shares the access log's lock and wrong-password pause. Without the panel password it is handed over as `FaceUrl` = `http://<till>:8789/attendance/face/<token>.jpg`, served only to the machine's IP for 5 minutes. retcode -2 "Only face failed" = no usable face. |
| First pass | Someone already on the machine under their ID, with no photo in kashi, is adopted as is (not renamed to kashi's spelling). |
| ID change | The same machine row gets the new ID (`device_user_id`). An ID another machine user has is refused, never overwritten. |
| Failures | Saved in `error`/`tried_at`; the same attempt waits 15 minutes, a change in kashi is tried at once. `GetAttendanceMachineStaff` lists them. |
| Reported | Each settings report carries `attendance_staff`: per active person with an ID, `on_machine`, `up_to_date`, `has_photo` and the last write `error` of what kashi has now (`attendanceStaffForReport`, `TestAttendanceStaffReport*`). kashi shows it under each name in Branches, Staff. The till has no log file on Windows, so this is where a failed write shows. |
| Machine users | Every staff pass (2 min) reads `/api/user/get` and the settings report carries `machine_users` (`user_id`, `name`; IDs that aren't 1 to 11 digits left out). kashi's Staff dialog uses it to add people enrolled at the machine itself (`TestMachineUsersReachTheReport`). |
| Never | Deletes users or wipes faces. Inactive staff and a removed photo leave the machine as it is. |
| Punch photos | kashi may take a person's photo from their face punch (`photo_source` = `punch`). The pull stores no `photo_sha` for it, so it is never sent back to the machine (kashi also refuses to serve it to a till). |
| Viewing pictures | A separate avatar-only picture from kashi (`view_photo_sha` in the salespersons feed, migration 158). Synced and fetchable but not shown yet: the Attendance page keeps initials; the branch `staff-view-photos` puts it there in black and white (`StaffAvatar.vue`, `GetSalespersonViewPhoto` in `salesperson_view_photo.go`, fetched from `/branch/salesperson_view_photos/:id?v=<sha>` through the photo cache). Never sent to the machine. |

## Access log to kashi

Code: `akuvox_panel.go`, `attendance_access_log.go`. Every entry at the door (staff, visitors, refused faces) with its camera snapshot goes to kashi's Access log page.

| Topic | Rule |
| --- | --- |
| Needs | The machine's **web panel** admin password, saved in Settings, Attendance machine, or sent write-only by kashi's Branch settings as `akuvox_panel_password` in `update_settings` (empty there keeps it) (`attendance_config.akuvox_panel_password`). Never reported back, logged or shown. Empty = off. |
| Login | `POST /web` login `set` with `rBd3mQ68jfEGo3K3`+password answers `encrypt`; `login` with `admin`+encrypt answers `token`; calls carry `session=<token>&web=1`. One login per pass, logout after. |
| Lockout | 3 wrong passwords lock the panel 3 minutes (retcode -3). A refused password is not tried again for 15 minutes; a new password is tried at once. |
| Reading | `GET /web/accesslog/get?page=N&logstatus=3&starttime&endtime`, 15 a page, newest first (the list is `data.accesslogList`, `data.item` on older firmware), until an id at or below `access_log_last_id`. First run: 2 days back; at most 30 days; a newest id below the last one read means the log was wiped, read again. |
| History | After the new entries, each pass reads older history backwards (migration 157: `access_log_oldest_id`/`_date`, `access_log_history_done`): `starttime=2000-01-01`, `endtime` the oldest day read, ids below the oldest kept, at most 40 pages (`accessLogHistoryPages`), never touching `access_log_last_id`. Done when a page reaches `sum`; a wiped log restarts it. A missing picture of an entry over a day old is given up after one try. `TestAccessLogHistory*`, one randomized. |
| Pictures | `/Image/DoorPicture/<picture>`, tried without the session, then with it. 404 or a non-image answer = not there; asked on 3 passes, then `missing`. |
| When | On start, after a punch is imported (ping), every minute (`accessLogInterval`; a pass with nothing new is one login and one page). |
| Outbox | `attendance_access_log_outbox`: `POST /branch/access_log` (200 a batch, id order), then `PUT /branch/access_log/:id/picture` (multipart `picture`), blob cleared once sent. kashi ignores repeats. A 404 (older kashi) or offline keeps everything; a 4xx on a picture drops just that picture. Sent rows go after 3 days. |
| Status | `GetAttendanceAccessLogStatus`: password set, entries and pictures waiting, last error (shown under the settings card). |
| Report to kashi | The settings report carries `access_log_status` (enabled, panel_password_set, last_entry_id, waiting, pictures_waiting, read_error, send_error, last_read_at, history_done, history_oldest_day) for kashi's Access log page. Never the password; `session=` in error text is hidden. |

## Door camera

Code: `door_camera.go`. kashi's Door camera page can't reach the Akuvox, so the till relays it.

| What | How |
|---|---|
| Start | kashi sends `door_camera_start` over the till's socket while someone watches (at most every 5 s). A relay already running is left alone. |
| Stream | `GET http://<machine>:8080/video.cgi` (the machine's own Live Stream page uses it), MJPEG; whole JPEGs are cut out by their FFD8/FFD9 markers, so the multipart framing doesn't matter. |
| Send | The newest frame, at most every 500 ms, `PUT /branch/door_camera` (image/jpeg). The answer's `keep` false stops it; 30 s without a keep stops it too. |
| Errors | A camera that can't be reached is sent as JSON `{"error"}` and shown on the page. |
| Tests | `TestDoorCameraRelaysUntilKashiSaysStop`, `TestDoorCameraStopsWhenKashiIsSilent`, `TestDoorCameraUnreachableIsReported`, `TestJPEGScannerCutsWholeFrames`. |
