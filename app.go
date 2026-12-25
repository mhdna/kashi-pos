package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"
	_ "modernc.org/sqlite"

	"kashi-pos/db/migrations"
	db "kashi-pos/db/sqlc"
	"kashi-pos/internal/money"
)

var supportedSocialPlatforms = []string{"facebook", "tiktok", "instagram", "threads", "youtube"}

var errDatabaseMissing = errors.New("database not found")

//go:embed db/kashi.db
var embeddedDB []byte

type App struct {
	ctx   context.Context
	store *db.Store
	// pendingProductsCSV holds the rows PreviewProductsCSV found, until
	// ImportPendingProductsCSV writes them.
	csvMu              sync.Mutex
	pendingProductsCSV []productCSVRow
	conn               *sql.DB
	dbPath             string
	admin              *adminServer
	shiftUpload        *shiftUploadServer
	startupErr         error

	attendanceProbe     attendanceProbe
	attendanceProbeStop chan struct{}
	attendancePush      *attendancePushServer
	attendancePushStop  chan struct{}
	attendanceKick      chan struct{}
	// Staff written to the attendance machine (attendance_staff.go).
	attendanceStaffKick        chan struct{}
	attendanceStaffStop        chan struct{}
	attendanceStaffMu          sync.Mutex
	machineUsers               machineUsersCache
	doorCam                    doorCamera
	attendanceFaces            attendanceFaces
	attendanceFaceBaseOverride string
	attendanceStaffClock       func() time.Time
	// The access log sent to kashi (attendance_access_log.go).
	accessLogKick chan struct{}
	accessLogStop chan struct{}
	accessLogMu   sync.Mutex
	accessLogGate accessLogLoginGate
	// attendanceSyncMu serializes SyncAttendance: the attendance page, the
	// fallback poll and the device's push can all trigger one at once.
	attendanceSyncMu sync.Mutex
	ready            chan struct{}

	// unknownSessionRef is the picture session of the cart being paid (see
	// unknown_items.go), guarded by unknownMu.
	unknownMu         sync.Mutex
	unknownSessionRef string
	// unknownDone is how many units the till last saw finished; central holds a
	// status call until that number changes.
	unknownDone int
	// unknownCompleteRef is the session central last said had every picture,
	// for unknownCompleteUnits units: checkout trusts it when central can't be
	// reached at that moment, since pictures already taken don't go away.
	unknownCompleteRef   string
	unknownCompleteUnits int64

	pinMu             sync.Mutex
	failedPINAttempts int
	pinLockedUntil    time.Time
	pinLockoutLevel   int
	// currentRole is the role of whoever last signed in on the login screen
	// ("admin" or "cashier"), guarded by pinMu. This is a single-session
	// desktop till, so one role at a time is enough; it backs
	// currentUserIsAdmin for server-side gating of admin-only actions
	// (branch management) that previously relied on the frontend alone.
	currentRole string
	// virtual is the separate screen's own sign-in (live_virtual_call.go),
	// guarded by pinMu. It never touches currentRole or the lockout above.
	virtual virtualAuth
	// virtualTableCache is the separate screen's method table, built once.
	virtualTableMu    sync.Mutex
	virtualTableCache map[string]virtualEntry

	syncWorkerStop chan struct{}
	// syncWorkerKick lets a checkout wake the sync worker immediately after
	// committing a new outbox entry, instead of waiting up to
	// syncWorkerInterval for the next tick -- see kickSyncWorker in
	// sync_worker.go. Buffered so a kick from the checkout path never blocks
	// on the worker goroutine, and nil until startSyncWorker runs, which
	// kickSyncWorker's nil-safe select handles the same way an unconfigured
	// install already tolerates a no-op sync worker.
	syncWorkerKick chan struct{}
	wsClientStop   chan struct{}
	// liveStream is the live view of this till (live_view.go), built by live().
	liveStream *liveView
	// liveVirtual is the separate screen's session (live_view.go), built by liveV().
	liveVirtual *liveView
	liveVOnce   sync.Once
	liveOnce    sync.Once
	// wsClientKick ends a live push session whose central URL/code/key just
	// changed, so runWSClientLoop redials the new target now instead of
	// staying bound to the old server until it drops or the process
	// restarts. Same buffered, nil-safe, coalescing contract as
	// syncWorkerKick -- see kickWSClient in sync_ws.go.
	wsClientKick chan struct{}
	// wsWork is what central's pushes have asked runWSWorker to do and it
	// hasn't started yet, guarded by wsWorkMu; wsWorkKick wakes the worker
	// (same buffered, nil-safe, coalescing contract as wsClientKick). See
	// queueWSWork in sync_ws.go.
	wsWorkMu   sync.Mutex
	wsWork     wsWork
	wsWorkKick chan struct{}
	// syncPullMu serializes the pull pass so the 15s tick (sync_worker.go)
	// and the WebSocket's connect-time catch-up / per-delta fetches
	// (sync_ws.go) can't run their apply transactions concurrently and
	// stack up SQLite write-lock contention against foreground reads (the
	// Settings page load being the visible victim). Nothing is lost by
	// serializing: cursors are per-entity and monotonic, so whichever pull
	// runs first advances them and the other finds nothing new to fetch.
	syncPullMu sync.Mutex
	// commandsMu: one pass over central's commands at a time.
	commandsMu sync.Mutex
	// What the last pull applied, under syncPullMu; see sync_report.go.
	lastPullApplied int64
	syncReport      syncReporter
	// The sale on screen as central sees it, and central's overrides (live_cart.go).
	liveCart liveCartState
	// fullCheckAttemptAt is when the completeness check last started
	// (sync_full_check.go), successful or not -- guarded by syncPullMu. It
	// keeps a check that keeps failing from rerunning every pull tick.
	fullCheckAttemptAt time.Time
	// resyncMu guards ResyncAll so two full "sync everything" passes can't
	// overlap (each one clears cursors and re-arms outbox rows -- running two
	// at once would double-queue and thrash).
	resyncMu sync.Mutex
	// resyncActive tells the 15s sync tick to stand down while ResyncAll is
	// running: SQLite allows one writer, and the tick's outbox drain / pull
	// apply racing ResyncAll's hundreds of small write transactions is what
	// produces "database is locked (517)". ResyncAll additionally holds
	// syncPullMu for its whole run, which blocks the WS client's pulls too.
	resyncActive atomic.Bool
	// pushLink is whether central is reachable, as the push loop last saw it
	// -- see sync_push_link.go.
	pushLink pushLink
	// pushMu keeps the live push loop and a close-shift flush
	// (FlushSyncOutbox) from sending the same rows at once: the flush holds
	// it for its whole run, the push loop only TryLocks.
	pushMu sync.Mutex
	// syncFlushCancel is the running flush's cancel (nil when none runs),
	// guarded by syncFlushMu -- see CancelSyncFlush.
	syncFlushMu     sync.Mutex
	syncFlushCancel context.CancelFunc
	// closeShiftSyncBypass is the shift id a manager let close with uploads
	// still pending (0 = none); consumed by that close -- see
	// BypassCloseShiftSyncGate.
	closeShiftSyncBypass atomic.Int64
	// wsPushesAll is true while a WebSocket session is open to a central that
	// said (in its "hello") that it pushes every change to synced data. The
	// pull loop then only polls as a slow backstop -- see runPullTick.
	wsPushesAll atomic.Bool
	// salespersonIDsNextTry is when to retry the one-time report of past
	// sales' salespersons (unix seconds; sync_salesperson_ids.go).
	salespersonIDsNextTry atomic.Int64
	// kashiQuickAccess: the live session's central supports central Quick
	// Access (its hello lists "quick_access") -- see sync_quick_access.go.
	kashiQuickAccess atomic.Bool
	// lastFullPullAt / lastTargetsPullAt: when runPullTick last ran those
	// steps. Only the pull loop goroutine touches them.
	lastFullPullAt    time.Time
	lastTargetsPullAt time.Time
	lastClockCheckAt  time.Time
	// clock is the last clock check's result -- see clock.go.
	clockMu sync.Mutex
	clock   ClockStatus
	// settingsReport is the last settings report central accepted -- see
	// pushSettings.
	settingsReport settingsReport
	// backgroundWG lets shutdown wait for the sync worker and WS client
	// goroutines to actually exit, not just signal them to — otherwise a
	// goroutine can still be mid-tick (touching the SQLite file, e.g.
	// recreating -wal/-shm journal files) after shutdown returns, which
	// raced with test cleanup deleting the database's temp directory.
	backgroundWG sync.WaitGroup

	// photoCache keeps central's photos on disk, encrypted (photo_cache.go);
	// opened on first use. photoWG tracks its background checks and
	// photoRechecks the copies being checked. onPhotosChanged replaces the
	// "record_photos_changed" event in tests.
	photoCache      *photoCache
	photoCacheOnce  sync.Once
	photoWG         sync.WaitGroup
	photoRechecks   sync.Map
	onPhotosChanged func(ref string)
	// updater is the remote-update state -- see updater.go.
	updater appUpdater
}

const (
	maxPINAttempts    = 3
	pinLockoutBase    = 30 * time.Second
	pinLockoutMax     = 30 * time.Minute
	pinLockoutMaxTier = 10
)

// pinLockoutDuration doubles the wait every time the 3-attempt threshold is
// hit again, so restarting the app to dodge a single 30s wait just leads
// into a longer one next time. level is 1-based (first lockout = level 1).
func pinLockoutDuration(level int) time.Duration {
	if level < 1 {
		level = 1
	}
	if level > pinLockoutMaxTier {
		level = pinLockoutMaxTier
	}
	duration := pinLockoutBase * time.Duration(1<<uint(level-1))
	if duration > pinLockoutMax {
		duration = pinLockoutMax
	}
	return duration
}

func NewApp() *App {
	return &App{ready: make(chan struct{})}
}

func (a *App) startup(ctx context.Context) {
	defer close(a.ready)
	a.ctx = ctx

	dbPath, err := applicationDatabasePath()
	if err != nil {
		a.failStartup("resolve database path", err)
		return
	}
	log.Println("database path:", dbPath)
	a.dbPath = dbPath

	if _, err := os.Stat(dbPath); err != nil {
		if os.IsNotExist(err) {
			// An explicit KASHI_DB_PATH is an administrator-provided deployment
			// path, so retain the existing headless/bootstrap behavior for it.
			if os.Getenv("KASHI_DB_PATH") != "" {
				if err := a.openDatabase(dbPath, true); err != nil {
					a.failStartup("open database", err)
				}
				return
			}
			a.startupErr = fmt.Errorf("%w: %s", errDatabaseMissing, dbPath)
			return
		}
		a.failStartup("inspect database", err)
		return
	}
	if err := a.openDatabase(dbPath, false); err != nil {
		a.failStartup("open database", err)
	}
}

// databaseDSN is the connection string every pooled connection to the app
// database opens with.
//
// _txlock=immediate makes BeginTx (so every ExecTx) start with BEGIN
// IMMEDIATE, taking the write lock up front, where busy_timeout waits for
// it. A plain deferred BEGIN takes it only at the first write, and SQLite
// can't wait out that read-to-write upgrade: it fails at once with
// "database is locked" -- (5) while another connection is writing, (517)
// if one committed since this transaction's first read. Checkout reads
// pricing, payments and coupons before it writes, so any sync-worker
// commit landing in that window failed the sale. Read-only transactions
// (sql.TxOptions{ReadOnly: true}) still begin deferred.
//
// synchronous(NORMAL) is the standard pairing with WAL: the database can
// never corrupt, but an OS crash or power loss in the instant after a
// commit can roll that one transaction back. In exchange every commit
// (i.e. every sale) stops doing a full fsync. cache_size is 64 MB of
// page cache (negative = KiB), temp_store(MEMORY) keeps the GROUP BY /
// ORDER BY scratch b-trees off disk, and mmap_size lets reads page the
// file in directly.
func databaseDSN(path string) string {
	return path + "?" + strings.Join([]string{
		"_pragma=journal_mode(WAL)",
		"_pragma=foreign_keys(ON)",
		"_pragma=busy_timeout(5000)",
		"_pragma=synchronous(NORMAL)",
		"_pragma=cache_size(-65536)",
		"_pragma=temp_store(MEMORY)",
		"_pragma=mmap_size(268435456)",
		"_txlock=immediate",
	}, "&")
}

func (a *App) openDatabase(path string, createIfMissing bool) error {
	path = filepath.Clean(path)
	databaseExisted := true
	if _, err := os.Stat(path); err != nil {
		if !createIfMissing || !os.IsNotExist(err) {
			return err
		}
		databaseExisted = false
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			return fmt.Errorf("create database directory: %w", err)
		}
		if err := os.WriteFile(path, embeddedDB, 0600); err != nil {
			return fmt.Errorf("create database: %w", err)
		}
	}

	conn, err := sql.Open("sqlite", databaseDSN(path))
	if err != nil {
		return err
	}
	if err := conn.PingContext(a.ctx); err != nil {
		_ = conn.Close()
		return fmt.Errorf("ping database: %w", err)
	}
	if err := migrations.ApplyMigrations(a.ctx, conn, path, databaseExisted); err != nil {
		_ = conn.Close()
		return fmt.Errorf("migrate database: %w", err)
	}
	refreshPlannerStats(a.ctx, conn)

	a.conn = conn
	a.store = db.NewStore(conn)
	resetPricingCache()
	a.dbPath = path
	a.startupErr = nil
	a.loadPINLockoutState()
	a.seedDefaults()
	if err := a.applyEnvironmentDefaults(); err != nil {
		log.Println("apply environment setting defaults:", err)
	}
	a.applySavedZone()
	if err := a.closeStaleOpenShifts(); err != nil {
		log.Println("close stale open shifts:", err)
	}
	a.startAdminServer()
	a.startShiftUploadServer()
	a.mergeDuplicateSalespersonsLogged(a.ctx)
	a.startSyncWorker()
	a.startWhatsAppRetry()
	a.startWSClient()
	a.startAttendanceProbe()
	a.startAttendancePushServer()
	a.startAttendanceStaffSync()
	a.startAccessLogSync()
	a.startUpdater()
	a.startDeviceWatch()
	return nil
}

// GetDatabaseStatus reports the active path and whether startup needs a database.
func (a *App) GetDatabaseStatus() map[string]interface{} {
	exists := false
	if a.dbPath != "" {
		_, err := os.Stat(a.dbPath)
		exists = err == nil
	}
	return map[string]interface{}{
		"path":    a.dbPath,
		"exists":  exists,
		"missing": errors.Is(a.startupErr, errDatabaseMissing),
	}
}

// ChooseDatabase opens an existing SQLite database selected by the user.
func (a *App) ChooseDatabase() (string, error) {
	path, err := runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{
		Title:   "Choose Central database",
		Filters: []runtime.FileFilter{{DisplayName: "SQLite database", Pattern: "*.db;database"}},
	})
	if err != nil || path == "" {
		return "", err
	}
	if err := a.switchDatabase(path, false); err != nil {
		return "", err
	}
	a.registerOpenDatabaseAsBranch()
	return a.dbPath, nil
}

// CreateDatabase asks for a folder and creates a fresh database there.
func (a *App) CreateDatabase() (string, error) {
	directory, err := runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{
		Title:                "Choose folder for the new Central database",
		CanCreateDirectories: true,
	})
	if err != nil || directory == "" {
		return "", err
	}
	path := filepath.Join(directory, "database")
	if _, err := os.Stat(path); err == nil {
		return "", fmt.Errorf("a database already exists in %s", directory)
	} else if !os.IsNotExist(err) {
		return "", err
	}
	if err := a.switchDatabase(path, true); err != nil {
		return "", err
	}
	a.registerOpenDatabaseAsBranch()
	return a.dbPath, nil
}

// registerOpenDatabaseAsBranch is the compatibility bridge for the manual
// "Choose/Create database" escape hatch: it makes sure a database opened
// that way still lands in the branch registry (keyed by its own settings'
// branch code, if any), so it isn't silently abandoned in favor of the
// registry's active/default branch on the next launch.
func (a *App) registerOpenDatabaseAsBranch() {
	if a.store == nil {
		return
	}
	settings, err := a.store.GetSettings(a.ctx)
	if err != nil || strings.TrimSpace(settings.BranchCode) == "" {
		return
	}
	a.syncBranchRegistryEntry(settings.BranchName, settings.BranchCode)
}

func (a *App) switchDatabase(path string, createIfMissing bool) error {
	path, err := filepath.Abs(filepath.Clean(path))
	if err != nil {
		return err
	}
	if a.conn != nil {
		// Same shutdown-before-close ordering as App.shutdown: the sync
		// worker, WS client and attendance goroutines all read a.store on
		// every tick with no nil guard (it's only ever nil for the instant
		// between here and openDatabase reassigning it below), so they must
		// be stopped -- and actually finished via backgroundWG.Wait -- before
		// a.store is cleared, or a tick landing in that window panics on a
		// nil pointer dereference.
		a.stopWSClient()
		a.stopSyncWorker()
		a.stopAttendanceProbe()
		a.stopAttendancePushServer(context.Background())
		a.stopAttendanceStaffSync()
		a.stopAccessLogSync()
		a.stopUpdater()
		a.backgroundWG.Wait()
		// stopWSClient/stopSyncWorker leave their channels set (see
		// stopSyncWorker). Every goroutine has exited by now, so clearing
		// them can't race; if openDatabase below fails before restarting
		// the workers, App.shutdown would otherwise close them again and
		// panic.
		a.wsClientStop = nil
		a.syncWorkerStop = nil
		a.stopAdminServer(context.Background())
		a.stopShiftUploadServer(context.Background())
		_ = a.conn.Close()
		a.conn = nil
		a.store = nil
	}
	if err := a.openDatabase(path, createIfMissing); err != nil {
		a.startupErr = err
		return err
	}
	return nil
}

func (a *App) failStartup(operation string, err error) {
	a.startupErr = fmt.Errorf("%s: %w", operation, err)
	log.Printf("backend startup failed: %v", a.startupErr)
	a.markTrialUnhealthy(a.startupErr)
	if a.conn != nil {
		_ = a.conn.Close()
		a.conn = nil
	}
	a.store = nil
}

// GetStartupError lets the frontend display an actionable failure instead of
// presenting a partially initialized application.
func (a *App) GetStartupError() string {
	if a.startupErr == nil {
		return ""
	}
	return a.startupErr.Error()
}

func (a *App) shutdown(ctx context.Context) {
	// Give Windows back first (taskbar, keys, the window off the top), so a
	// slow close never leaves a black screen nobody can get out of.
	leaveKioskNow()
	// And never hang: whatever is still running after this long, the app
	// ends (SQLite's journal keeps the data safe).
	finished := make(chan struct{})
	defer close(finished)
	go func() {
		select {
		case <-finished:
		case <-time.After(shutdownDeadline):
			log.Printf("shutdown: still closing after %s, ending the app", shutdownDeadline)
			exitApp(0)
		}
	}()
	a.stopWSClient()
	a.stopSyncWorker()
	a.stopAttendanceProbe()
	a.stopAttendancePushServer(ctx)
	a.stopAttendanceStaffSync()
	a.stopAccessLogSync()
	a.stopUpdater()
	// Both signaled to stop above; wait for them to actually finish before
	// touching a.conn below — a goroutine still mid-tick when the
	// connection closes underneath it would either error noisily or (worse,
	// for tests) still be touching the SQLite file on disk after shutdown
	// has returned.
	if !waitTimeout(&a.backgroundWG, backgroundStopWait) {
		log.Printf("shutdown: background work didn't stop within %s; closing anyway", backgroundStopWait)
	}
	a.closePhotoCache()
	a.stopAdminServer(ctx)
	a.stopShiftUploadServer(ctx)
	if a.conn != nil {
		a.conn.Close()
	}
}

// loadPINLockoutState restores the PIN lockout counters from the database so
// a locked-out login can't be reset by restarting the app.
func (a *App) loadPINLockoutState() {
	a.pinMu.Lock()
	defer a.pinMu.Unlock()
	a.failedPINAttempts = 0
	a.pinLockedUntil = time.Time{}
	a.pinLockoutLevel = 0
	if a.conn == nil {
		return
	}
	var failedAttempts, lockoutLevel int
	var lockedUntil string
	err := a.conn.QueryRow(`SELECT failed_attempts, lockout_level, locked_until FROM pin_lockout WHERE id = 1`).Scan(&failedAttempts, &lockoutLevel, &lockedUntil)
	if err != nil {
		if err != sql.ErrNoRows {
			log.Printf("load pin lockout state: %v", err)
		}
		return
	}
	a.failedPINAttempts = failedAttempts
	a.pinLockoutLevel = lockoutLevel
	if lockedUntil != "" {
		if t, err := time.Parse(time.RFC3339, lockedUntil); err == nil {
			a.pinLockedUntil = t
		}
	}
}

// savePINLockoutState persists the current lockout counters. Caller must
// hold pinMu.
func (a *App) savePINLockoutState() {
	if a.conn == nil {
		return
	}
	lockedUntil := ""
	if !a.pinLockedUntil.IsZero() {
		lockedUntil = a.pinLockedUntil.UTC().Format(time.RFC3339)
	}
	_, err := a.conn.Exec(`INSERT INTO pin_lockout(id, failed_attempts, lockout_level, locked_until) VALUES(1, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET failed_attempts=excluded.failed_attempts, lockout_level=excluded.lockout_level, locked_until=excluded.locked_until`,
		a.failedPINAttempts, a.pinLockoutLevel, lockedUntil)
	if err != nil {
		log.Printf("save pin lockout state: %v", err)
	}
}

// unlockPINLockout clears the lockout, for use by the remote admin API when
// a manager needs to unlock a till without waiting. Caller must hold pinMu.
func (a *App) unlockPINLockout() {
	a.failedPINAttempts = 0
	a.pinLockedUntil = time.Time{}
	a.pinLockoutLevel = 0
	a.savePINLockoutState()
}

// GetPINLockoutStatus reports whether the login PIN is currently locked out
// and for how many more seconds, so the login screen can show the countdown
// immediately on load instead of only after a rejected attempt - including
// right after an app restart, since the lockout is persisted.
func (a *App) GetPINLockoutStatus() map[string]interface{} {
	a.pinMu.Lock()
	defer a.pinMu.Unlock()
	remaining := time.Until(a.pinLockedUntil)
	if remaining <= 0 {
		return map[string]interface{}{"locked": false, "retryAfter": 0}
	}
	seconds := int((remaining + time.Second - 1) / time.Second)
	return map[string]interface{}{"locked": true, "retryAfter": seconds}
}

// loginLockRemaining returns a "locked:<seconds>" error while the shared
// login lockout is in effect, or nil. Caller must hold pinMu.
func (a *App) loginLockRemaining(now time.Time) error {
	if now.Before(a.pinLockedUntil) {
		remaining := a.pinLockedUntil.Sub(now)
		seconds := int((remaining + time.Second - 1) / time.Second)
		return fmt.Errorf("locked:%d", seconds)
	}
	return nil
}

// registerFailedLogin records one failed login attempt against the shared
// lockout and returns the error to hand back: "locked:<seconds>" if this
// attempt tripped the lockout, otherwise failMsg. Caller must hold pinMu.
func (a *App) registerFailedLogin(now time.Time, failMsg string) error {
	a.failedPINAttempts++
	if a.failedPINAttempts >= maxPINAttempts {
		a.failedPINAttempts = 0
		a.pinLockoutLevel++
		duration := pinLockoutDuration(a.pinLockoutLevel)
		a.pinLockedUntil = now.Add(duration)
		a.savePINLockoutState()
		return fmt.Errorf("locked:%d", int(duration/time.Second))
	}
	a.savePINLockoutState()
	return fmt.Errorf("%s", failMsg)
}

// registerSuccessfulLogin clears the lockout counters and closes any stale
// open shift. Caller must hold pinMu.
func (a *App) registerSuccessfulLogin() {
	a.failedPINAttempts = 0
	a.pinLockedUntil = time.Time{}
	a.pinLockoutLevel = 0
	a.savePINLockoutState()
	if a.store != nil {
		if err := a.closeStaleOpenShifts(); err != nil {
			log.Printf("close stale open shifts after login: %v", err)
		}
	}
}

// VerifyPIN authenticates the shared cashier PIN used by the touch login
// screen (see auth_credentials). Admins sign in with a password via
// VerifyAdminPassword instead.
func (a *App) VerifyPIN(pin string) (map[string]interface{}, error) {
	a.pinMu.Lock()
	defer a.pinMu.Unlock()

	now := time.Now()
	if err := a.loginLockRemaining(now); err != nil {
		return nil, err
	}

	if pin != a.cashierPIN() {
		return nil, a.registerFailedLogin(now, "invalid PIN")
	}

	a.registerSuccessfulLogin()
	a.currentRole = "cashier"
	return map[string]interface{}{
		"id":       int64(0),
		"username": "cashier",
		"role":     "cashier",
	}, nil
}

// VerifyAdminPassword authenticates the admin sign-in password. Shares the
// touch login screen's lockout with VerifyPIN so failed attempts across both
// count together.
func (a *App) VerifyAdminPassword(password string) (map[string]interface{}, error) {
	a.pinMu.Lock()
	defer a.pinMu.Unlock()

	now := time.Now()
	if err := a.loginLockRemaining(now); err != nil {
		return nil, err
	}

	if hashPassword(password) != a.adminPasswordHash() {
		return nil, a.registerFailedLogin(now, "wrong password")
	}

	a.registerSuccessfulLogin()
	a.currentRole = "admin"
	return map[string]interface{}{
		"id":       int64(0),
		"username": "admin",
		"role":     "admin",
	}, nil
}

// currentUserIsAdmin reports whether the last successful login on this
// till's login screen was the admin. Guards branch-management actions
// (CreateBranch, SwitchBranch, SetDefaultBranch) server-side, since those
// were previously gated only by the frontend router.
func (a *App) currentUserIsAdmin() bool {
	a.pinMu.Lock()
	defer a.pinMu.Unlock()
	return a.currentRole == "admin"
}

// caller says who is acting, so a gate never reads a shared "current user"
// that the other screen could change in the middle of a call. The cashier's
// own calls use cashierCaller; the separate screen's use virtualCaller
// (live_virtual_call.go).
type caller struct {
	admin    bool
	signedIn bool
}

// cashierCaller is the till screen's own sign-in, read in one step.
func (a *App) cashierCaller() caller {
	a.pinMu.Lock()
	defer a.pinMu.Unlock()
	return caller{admin: a.currentRole == "admin", signedIn: a.currentRole != ""}
}

// anyoneSignedInThisSession reports whether the login screen has been
// passed yet this run of the app (PIN or admin password). SwitchBranch uses
// this rather than "is a database open" -- a.store is set at startup before
// the login screen ever renders, so that check never actually let the login
// screen's own branch picker through; whether someone at the keyboard has
// already proven who they are is the trust boundary that matters here.
func (a *App) anyoneSignedInThisSession() bool {
	a.pinMu.Lock()
	defer a.pinMu.Unlock()
	return a.currentRole != ""
}

func (a *App) ChangePassword(username, oldPassword, newPassword string) error {
	if a.store == nil {
		return fmt.Errorf("database not initialized")
	}
	user, err := a.store.GetUserByUsername(a.ctx, username)
	if err != nil {
		return fmt.Errorf("user not found")
	}
	if user.PasswordHash != hashPassword(oldPassword) {
		return fmt.Errorf("wrong password")
	}
	_, err = a.store.UpdateUser(a.ctx, db.UpdateUserParams{
		Username:     user.Username,
		PasswordHash: hashPassword(newPassword),
		RoleID:       user.RoleID,
		Active:       user.Active,
		ID:           user.ID,
	})
	return err
}

func (a *App) seedDefaults() {
	if a.store == nil {
		return
	}

	ctx := context.Background()

	roles, err := a.store.ListRoles(ctx)
	if err != nil || len(roles) > 0 {
		return
	}

	adminRole, err := a.store.CreateRole(ctx, db.CreateRoleParams{
		Name:        "admin",
		Description: "Administrator",
	})
	if err != nil {
		log.Println("create admin role:", err)
		return
	}

	cashierRole, err := a.store.CreateRole(ctx, db.CreateRoleParams{
		Name:        "cashier",
		Description: "Cashier",
	})
	if err != nil {
		log.Println("create cashier role:", err)
		return
	}

	_, err = a.store.CreateUser(ctx, db.CreateUserParams{
		Username:     "admin",
		PasswordHash: hashPassword("admin"),
		RoleID:       adminRole.ID,
		Active:       1,
	})
	if err != nil {
		log.Println("create default admin:", err)
		return
	}
	_, err = a.store.CreateUser(ctx, db.CreateUserParams{
		Username:     "user",
		PasswordHash: hashPassword("user"),
		RoleID:       cashierRole.ID,
		Active:       1,
	})
	if err != nil {
		log.Println("create default user:", err)
		return
	}

	log.Println("seeded default roles and admin user")
	_, err = a.store.GetSettings(ctx)
	if err != nil {
		if err := a.store.UpsertSettings(ctx, defaultSettingsParams()); err != nil {
			log.Println("upsert settings:", err)
		}
	}
	// The two internal bookkeeping placeholders are seeded; real payment
	// methods are not. They come from central, and a till that has never synced
	// has none -- which is the point: this till does not get to invent a way
	// of taking money that central knows nothing about.
	a.seedPlaceholderCashboxAccounts()
	a.seedSalespersons()
	a.seedDefaults2()
}

func (a *App) seedSalespersons() {
	existing, _ := a.store.ListSalespersons(context.Background())
	if len(existing) > 0 {
		return
	}
	for _, name := range []string{"Sarah M", "Fatima G", "Ali A", "Zahraa M", "Alex A"} {
		if _, err := a.store.CreateSalesperson(context.Background(), name); err != nil {
			log.Println("seed salesperson:", err)
		}
	}
	log.Println("seeded salespersons")
}

// seedPlaceholderCashboxAccounts creates only the two internal bookkeeping
// placeholders. They are not payment methods -- the client-account and coupon
// settlement paths resolve them by exact name (shifts.go, currencies.go) --
// so central has no concept of them and never sends them, and a till cannot
// function without them.
//
// The real payment methods this used to seed (Cash $$, Cash LBP, Visa, Whish)
// are gone: they now arrive from central like everything else, and a till that
// has not synced yet deliberately has none.
func (a *App) seedPlaceholderCashboxAccounts() {
	existing, _ := a.store.ListCashboxAccounts(context.Background())
	for _, name := range []string{"On Account", "On Coupon"} {
		found := false
		for _, current := range existing {
			if current.Name == name {
				found = true
				break
			}
		}
		if found {
			continue
		}
		if _, err := a.store.CreateCashboxAccount(context.Background(), db.CreateCashboxAccountParams{
			Name:         name,
			CurrencyCode: "USD",
		}); err != nil {
			log.Println("seed placeholder cashbox account:", err)
		}
	}
	log.Println("seeded placeholder cashbox accounts")
}

func hashPassword(pw string) string {
	h := sha256.Sum256([]byte(pw))
	return fmt.Sprintf("%x", h)
}

// WaitUntilReady blocks until backend startup (database open, migrations,
// default seeding) has finished, then returns the startup error (if any) and
// the saved theme in a single round trip. The frontend must use this instead
// of calling GetStartupError/GetTheme directly on mount - those read state
// that startup() populates concurrently, so calling them before startup()
// finishes can race and silently report "ready" with defaults.
func (a *App) WaitUntilReady() map[string]interface{} {
	<-a.ready
	result := map[string]interface{}{
		"error":           a.GetStartupError(),
		"theme":           "light",
		"databaseMissing": errors.Is(a.startupErr, errDatabaseMissing),
	}
	if theme, err := a.GetTheme(); err == nil {
		result["theme"] = theme
	}
	return result
}

// GetAppVersion returns the build-time version string (see appVersion in
// main.go), shown as a small caption under the PIN pad on the login screen.
func (a *App) GetAppVersion() string {
	return appVersion
}

func (a *App) GetTheme() (string, error) {
	if a.store == nil {
		return "light", nil
	}
	settings, err := a.store.GetSettings(a.ctx)
	if err != nil {
		return "light", nil
	}
	return settings.Theme, nil
}

func (a *App) SetTheme(theme string) error {
	if a.store == nil {
		return fmt.Errorf("database not initialized")
	}
	err := a.store.UpdateTheme(a.ctx, theme)
	if err != nil {
		return err
	}
	return nil
}

func (a *App) GetAppSettings() (map[string]interface{}, error) {
	if a.store == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	settings, err := a.store.GetSettings(a.ctx)
	if err != nil {
		return nil, err
	}
	result := map[string]interface{}{
		"branchName":       settings.BranchName,
		"branchCode":       settings.BranchCode,
		"apiKey":           settings.ApiKey,
		"centralApiUrl":    settings.CentralApiUrl,
		"printerID":        settings.PrinterID,
		"printerSize":      settings.PrinterSize,
		"receiptPrinter":   settings.ReceiptPrinter,
		"screenPort":       settings.ScreenPort,
		"receiptWidth":     settings.ReceiptWidth,
		"receiptHeight":    settings.ReceiptHeight,
		"taxRate":          settings.TaxRate,
		"roundingMode":     settings.RoundingMode,
		"roundingCurrency": a.effectiveRoundingCurrencyCode(settings.RoundingCurrency),
		// Raw, unlike roundingCurrency above: that one falls back to the
		// default currency, which here would be USC -- the accounting cent,
		// never something a cashier should see as a total. An unset value
		// falls back in the Calculator instead, to the USD it was hardcoded
		// to before this was configurable.
		"splitPrimaryCurrency":   settings.SplitPrimaryCurrency,
		"splitPrimaryFirst":      settings.SplitPrimaryFirst != 0,
		"splitPrimaryStep":       settings.SplitPrimaryStep,
		"receiptEnabled":         settings.ReceiptEnabled != 0,
		"salesInventoryId":       settings.SalesInventoryID,
		"exchangeRate":           settings.ExchangeRate,
		"maxOverpaymentCents":    settings.MaxOverpaymentCents,
		"exchangeWindowHours":    settings.ExchangeWindowHours,
		"marketName":             settings.MarketName,
		"marketPhone":            settings.MarketPhone,
		"branchPhone":            settings.BranchPhone,
		"counterNumber":          settings.CounterNumber,
		"registerName":           settings.CounterNumber,
		"marketDescription":      settings.MarketDescription,
		"returnPolicy":           settings.ReturnPolicy,
		"website":                settings.Website,
		"instagram":              settings.Instagram,
		"socialPlatforms":        decodeSocialPlatforms(settings.SocialPlatforms),
		"socialHandles":          decodeSocialHandles(settings.SocialHandles),
		"receiptFont":            settings.ReceiptFont,
		"receiptTitleSize":       settings.ReceiptTitleSize,
		"receiptBodySize":        settings.ReceiptBodySize,
		"receiptBodyFont":        settings.ReceiptBodyFont,
		"receiptCutoff":          settings.ReceiptCutoff != 0,
		"defaultOpeningFloatUsd": settings.DefaultOpeningFloatUsd,
		"defaultOpeningFloatLbp": settings.DefaultOpeningFloatLbp,
	}
	if enabled, flagErr := a.store.GetFeatureFlag(a.ctx, autoCloseStaleShiftsFlag); flagErr == nil {
		result["autoCloseStaleShiftsEnabled"] = enabled != 0
	} else {
		result["autoCloseStaleShiftsEnabled"] = false
	}
	if enabled, flagErr := a.store.GetFeatureFlag(a.ctx, openingFloatEnabledFlag); flagErr == nil {
		result["openingFloatEnabled"] = enabled != 0
	} else {
		result["openingFloatEnabled"] = true
	}
	result["receiptTheme"], result["receiptLayout"] = a.receiptLook()
	result["shiftReportSignatures"] = a.shiftReportSignatures()
	result["shiftReportUppercaseHeader"] = a.shiftReportUppercaseHeader()
	if enabled, flagErr := a.store.GetFeatureFlag(a.ctx, countOpeningCashOnCloseFlag); flagErr == nil {
		result["countOpeningCashOnClose"] = enabled != 0
	} else {
		result["countOpeningCashOnClose"] = true
	}
	if enabled, flagErr := a.store.GetFeatureFlag(a.ctx, customItemDiscountsFlag); flagErr == nil {
		result["customItemDiscountsEnabled"] = enabled != 0
	} else {
		result["customItemDiscountsEnabled"] = false
	}
	if enabled, flagErr := a.store.GetFeatureFlag(a.ctx, customItemPricesFlag); flagErr == nil {
		result["customItemPricesEnabled"] = enabled != 0
	} else {
		result["customItemPricesEnabled"] = false
	}
	if enabled, flagErr := a.store.GetFeatureFlag(a.ctx, perUnitItemPricesFlag); flagErr == nil {
		result["perUnitItemPricesEnabled"] = enabled != 0
	} else {
		result["perUnitItemPricesEnabled"] = false
	}
	if enabled, flagErr := a.store.GetFeatureFlag(a.ctx, priceChangeManualOverrideFlag); flagErr == nil {
		result["priceChangeManualOverrideEnabled"] = enabled != 0
	} else {
		result["priceChangeManualOverrideEnabled"] = false
	}
	if enabled, flagErr := a.store.GetFeatureFlag(a.ctx, invoiceKeyboardModeFlag); flagErr == nil {
		result["invoiceKeyboardModeEnabled"] = enabled != 0
	} else {
		result["invoiceKeyboardModeEnabled"] = false
	}
	if enabled, flagErr := a.store.GetFeatureFlag(a.ctx, clientRequiredFlag); flagErr == nil {
		result["clientRequired"] = enabled != 0
	} else {
		result["clientRequired"] = true
	}
	if enabled, flagErr := a.store.GetFeatureFlag(a.ctx, salespersonPerInvoiceRequiredFlag); flagErr == nil {
		result["salespersonPerInvoiceRequired"] = enabled != 0
	} else {
		result["salespersonPerInvoiceRequired"] = false
	}
	if enabled, flagErr := a.store.GetFeatureFlag(a.ctx, hidePaymentMethodCurrencyFlag); flagErr == nil {
		result["hidePaymentMethodCurrency"] = enabled != 0
	} else {
		result["hidePaymentMethodCurrency"] = false
	}
	if enabled, flagErr := a.store.GetFeatureFlag(a.ctx, autoAppendLbpZerosFlag); flagErr == nil {
		result["autoAppendLbpZeros"] = enabled != 0
	} else {
		result["autoAppendLbpZeros"] = false
	}
	if enabled, flagErr := a.store.GetFeatureFlag(a.ctx, overchangeConfirmationFlag); flagErr == nil {
		result["overchangeConfirmationEnabled"] = enabled != 0
	} else {
		result["overchangeConfirmationEnabled"] = true
	}
	result["closeShiftRequiresSync"] = a.closeShiftRequiresSync()
	result["scanByCodeEnabled"] = a.scanByCodeEnabled()
	result["variantPickRequired"] = a.flagEnabled(a.ctx, variantPickRequiredFlag)
	result["syncVerbose"] = a.flagEnabled(a.ctx, syncVerboseFlag)
	result["productSearchCodeOnly"] = a.flagEnabled(a.ctx, productSearchCodeOnlyFlag)
	result["unknownPicturesAtCheckout"] = a.flagEnabled(a.ctx, unknownPicturesAtCheckoutFlag)
	result["priceEditRestricted"] = a.flagEnabled(a.ctx, priceEditRestrictedFlag)
	result["priceEditCodes"] = a.priceEditCodes()
	result["discountToggleEnabled"] = a.flagEnabled(a.ctx, discountToggleFlag)
	result["discountToggleDefaultOff"] = a.flagEnabled(a.ctx, discountToggleDefaultOffFlag)
	result["dealsStack"] = a.flagEnabled(a.ctx, dealsStackFlag)
	result["tillLanguage"] = a.tillLanguage()
	result["rememberItemDiscounts"] = a.flagEnabled(a.ctx, rememberItemDiscountsFlag)
	result["dealToggleEnabled"] = a.flagEnabled(a.ctx, dealToggleFlag)
	result["invoiceRatingsEnabled"] = a.flagEnabledDefaultOn(a.ctx, invoiceRatingsFlag)
	result["oversellMode"] = settings.OversellMode
	result["unknownProductBarcode"] = a.unknownBarcode()
	result["productSearchHiddenFields"] = a.productSearchHiddenFields()
	result["soundsEnabled"] = a.soundsEnabled()
	result["releaseStuckKeys"] = a.releaseStuckKeys()
	result["attendanceManagerApprovalEnabled"] = a.attendanceManagerApprovalEnabled()
	result["paymentReminder"] = a.paymentReminder()
	if enabled, flagErr := a.store.GetFeatureFlag(a.ctx, productSearchEnabledFlag); flagErr == nil {
		result["productSearchEnabled"] = enabled != 0
	} else {
		result["productSearchEnabled"] = true
	}
	if enabled, flagErr := a.store.GetFeatureFlag(a.ctx, visitorCounterFlag); flagErr == nil {
		result["visitorCounterEnabled"] = enabled != 0
	} else {
		result["visitorCounterEnabled"] = false
	}
	if enabled, flagErr := a.store.GetFeatureFlag(a.ctx, nonAdminMonthNavEnabledFlag); flagErr == nil {
		result["nonAdminMonthNavEnabled"] = enabled != 0
	} else {
		result["nonAdminMonthNavEnabled"] = false
	}
	if config, configErr := a.GetAttendanceConfig(); configErr == nil {
		result["attendance"] = config
	}
	return result, nil
}

func (a *App) SetCustomItemDiscountsEnabled(enabled bool) error {
	if a.store == nil {
		return fmt.Errorf("database not initialized")
	}
	return a.store.SetFeatureFlag(a.ctx, db.SetFeatureFlagParams{
		Key: customItemDiscountsFlag, Enabled: boolInt(enabled),
	})
}

func (a *App) SetCustomItemPricesEnabled(enabled bool) error {
	if a.store == nil {
		return fmt.Errorf("database not initialized")
	}
	return a.store.SetFeatureFlag(a.ctx, db.SetFeatureFlagParams{
		Key: customItemPricesFlag, Enabled: boolInt(enabled),
	})
}

func (a *App) SetPerUnitItemPricesEnabled(enabled bool) error {
	if a.store == nil {
		return fmt.Errorf("database not initialized")
	}
	return a.store.SetFeatureFlag(a.ctx, db.SetFeatureFlagParams{
		Key: perUnitItemPricesFlag, Enabled: boolInt(enabled),
	})
}

// SetPriceChangeManualOverrideEnabled toggles how manual item price/discount
// edits behave. Disabled (the default) is "discount mode": editing a line's
// price or discount recomputes the other from the item's original price, so
// a price change is always expressed as a discount. Enabled is "manual
// override mode": price and discount are edited independently, as they were
// before this setting existed.
func (a *App) SetPriceChangeManualOverrideEnabled(enabled bool) error {
	if a.store == nil {
		return fmt.Errorf("database not initialized")
	}
	return a.store.SetFeatureFlag(a.ctx, db.SetFeatureFlagParams{
		Key: priceChangeManualOverrideFlag, Enabled: boolInt(enabled),
	})
}

// SetInvoiceKeyboardModeEnabled toggles keyboard mode for the current
// invoice's item list. Enabled, clicking a line's qty/discount/price no
// longer opens the number-pad popup - it just focuses the value so digits
// can be typed directly, and arrow keys move focus between fields.
func (a *App) SetInvoiceKeyboardModeEnabled(enabled bool) error {
	if a.store == nil {
		return fmt.Errorf("database not initialized")
	}
	return a.store.SetFeatureFlag(a.ctx, db.SetFeatureFlagParams{
		Key: invoiceKeyboardModeFlag, Enabled: boolInt(enabled),
	})
}

// SetClientRequired toggles whether a client must be explicitly selected
// before checkout. Required (the default) is today's behavior - the
// cashier must use "Prefer not to say" or enter a phone/name. Not required
// lets invoices default to Anonymous automatically, though a phone and
// name can still be entered at any time.
func (a *App) SetClientRequired(required bool) error {
	if a.store == nil {
		return fmt.Errorf("database not initialized")
	}
	return a.store.SetFeatureFlag(a.ctx, db.SetFeatureFlagParams{
		Key: clientRequiredFlag, Enabled: boolInt(required),
	})
}

// SetSalespersonPerInvoiceRequired toggles whether the salesperson
// selection is cleared for every new invoice. Off (the default) carries the
// previous invoice's salesperson forward; on forces the cashier to pick one
// each time.
func (a *App) SetSalespersonPerInvoiceRequired(required bool) error {
	if a.store == nil {
		return fmt.Errorf("database not initialized")
	}
	return a.store.SetFeatureFlag(a.ctx, db.SetFeatureFlagParams{
		Key: salespersonPerInvoiceRequiredFlag, Enabled: boolInt(required),
	})
}

// SetNonAdminMonthNavEnabled toggles whether non-admins can page the
// monthly income chart to a different month. Off (the default) restricts
// that navigation to admins; on lets any cashier browse other months too.
func (a *App) SetNonAdminMonthNavEnabled(enabled bool) error {
	if a.store == nil {
		return fmt.Errorf("database not initialized")
	}
	return a.store.SetFeatureFlag(a.ctx, db.SetFeatureFlagParams{
		Key: nonAdminMonthNavEnabledFlag, Enabled: boolInt(enabled),
	})
}

// SetHidePaymentMethodCurrency toggles whether each payment method's
// currency code is shown as a second line under its name on the checkout
// calculator's payment buttons.
func (a *App) SetHidePaymentMethodCurrency(hide bool) error {
	if a.store == nil {
		return fmt.Errorf("database not initialized")
	}
	return a.store.SetFeatureFlag(a.ctx, db.SetFeatureFlagParams{
		Key: hidePaymentMethodCurrencyFlag, Enabled: boolInt(hide),
	})
}

// SetAutoAppendLbpZerosEnabled toggles whether the checkout calculator
// automatically multiplies a typed amount by 1,000 when it's confirmed
// against an LBP (cash-rounded) payment method, so cashiers can type "50"
// instead of "50000".
func (a *App) SetAutoAppendLbpZerosEnabled(enabled bool) error {
	if a.store == nil {
		return fmt.Errorf("database not initialized")
	}
	return a.store.SetFeatureFlag(a.ctx, db.SetFeatureFlagParams{
		Key: autoAppendLbpZerosFlag, Enabled: boolInt(enabled),
	})
}

// SetOverchangeConfirmationEnabled toggles the checkout calculator's
// "Confirm change amount" dialog, shown when the cashier enters change/refund
// larger than what's owed back. Emits "settings_changed" so an open sale
// screen picks the new state up live.
func (a *App) SetOverchangeConfirmationEnabled(enabled bool) error {
	if a.store == nil {
		return fmt.Errorf("database not initialized")
	}
	if err := a.store.SetFeatureFlag(a.ctx, db.SetFeatureFlagParams{
		Key: overchangeConfirmationFlag, Enabled: boolInt(enabled),
	}); err != nil {
		return err
	}
	a.emitSettingsChanged()
	return nil
}

// SetProductSearchEnabled toggles the product-search (magnifier) button on
// the sale screen. Called both by the local Settings page and by
// executeUpdateSettingsCommand when central pushes the change, so it emits a
// "settings_changed" event either way -- an open sale screen picks the new
// state up live rather than only on its next mount.
func (a *App) SetProductSearchEnabled(enabled bool) error {
	if a.store == nil {
		return fmt.Errorf("database not initialized")
	}
	if err := a.store.SetFeatureFlag(a.ctx, db.SetFeatureFlagParams{
		Key: productSearchEnabledFlag, Enabled: boolInt(enabled),
	}); err != nil {
		return err
	}
	a.emitSettingsChanged()
	return nil
}

// lockablePages are the nav pages an admin can choose to unlock for
// non-admin users. Every page here is locked for non-admins by default
// (missing feature flag = locked); admins always see every page regardless
// of these flags. Pages not in this list (home, invoices-list, shifts,
// settings, etc.) are never gated by this mechanism.
var lockablePages = []string{"clients", "inventory", "products", "transfers", "attendance", "salespersons"}

func pageUnlockFlag(page string) string {
	return "page_unlock_" + page
}

// ListPageUnlocks reports, for each lockable page, whether it has been
// unlocked for non-admin users. Missing/unset means locked.
func (a *App) ListPageUnlocks() (map[string]bool, error) {
	if a.store == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	result := make(map[string]bool, len(lockablePages))
	for _, page := range lockablePages {
		enabled, err := a.store.GetFeatureFlag(a.ctx, pageUnlockFlag(page))
		result[page] = err == nil && enabled != 0
	}
	return result, nil
}

// SetPageUnlocked unlocks or re-locks one page for non-admin users. Called
// both by the local Settings page and by executeUpdateSettingsCommand when
// Central pushes the change, so it emits "settings_changed" either way -- an
// open nav drawer / router re-reads the locks live rather than only on the
// next app start (usePageUnlocks.ts listens for it).
func (a *App) SetPageUnlocked(page string, unlocked bool) error {
	if a.store == nil {
		return fmt.Errorf("database not initialized")
	}
	found := false
	for _, p := range lockablePages {
		if p == page {
			found = true
			break
		}
	}
	if !found {
		return fmt.Errorf("unknown page %q", page)
	}
	if err := a.store.SetFeatureFlag(a.ctx, db.SetFeatureFlagParams{
		Key: pageUnlockFlag(page), Enabled: boolInt(unlocked),
	}); err != nil {
		return err
	}
	a.emitSettingsChanged()
	return nil
}

func (a *App) UpdateReceiptSettings(marketName, marketPhone, branchPhone, marketDescription, returnPolicy, website, instagram, socialPlatformsJSON, socialHandlesJSON, registerName, receiptFont, bodyFont string, titleSize, bodySize float64, cutoff bool) error {
	if a.store == nil {
		return fmt.Errorf("database not initialized")
	}
	current, err := a.store.GetSettings(a.ctx)
	if err != nil {
		return err
	}
	if titleSize < 8 || titleSize > 40 {
		titleSize = 21
	}
	if bodySize < 6 || bodySize > 24 {
		bodySize = 11
	}
	if receiptFont == "" {
		receiptFont = "Belleza"
	}
	if bodyFont == "" {
		bodyFont = "Printer Font A"
	}
	socialPlatforms, err := normalizeSocialPlatforms(socialPlatformsJSON)
	if err != nil {
		return err
	}
	socialHandles, err := normalizeSocialHandles(socialHandlesJSON, socialPlatforms)
	if err != nil {
		return err
	}
	socialPlatformsJSON, err = marshalJSONString(socialPlatforms)
	if err != nil {
		return err
	}
	socialHandlesJSON, err = marshalJSONString(socialHandles)
	if err != nil {
		return err
	}
	return a.store.UpdateSettings(a.ctx, db.UpdateSettingsParams{
		BranchName: current.BranchName, BranchCode: current.BranchCode, ApiKey: current.ApiKey, PrinterID: current.PrinterID,
		PrinterSize: current.PrinterSize, ReceiptPrinter: current.ReceiptPrinter, ScreenPort: current.ScreenPort,
		ReceiptWidth: current.ReceiptWidth, ReceiptHeight: current.ReceiptHeight, Theme: current.Theme, TaxRate: current.TaxRate,
		RoundingMode: current.RoundingMode, RoundingCurrency: current.RoundingCurrency, ReceiptEnabled: current.ReceiptEnabled, SalesInventoryID: current.SalesInventoryID,
		ExchangeRate: current.ExchangeRate, MaxOverpaymentCents: current.MaxOverpaymentCents, ExchangeWindowHours: current.ExchangeWindowHours, MarketName: marketName, MarketPhone: marketPhone, BranchPhone: branchPhone, MarketDescription: marketDescription,
		ReturnPolicy: returnPolicy, Website: website, Instagram: instagram, SocialPlatforms: socialPlatformsJSON, SocialHandles: socialHandlesJSON, ReceiptFont: receiptFont, ReceiptTitleSize: titleSize,
		ReceiptBodySize: bodySize, ReceiptCutoff: boolInt(cutoff), ReceiptBodyFont: bodyFont, CounterNumber: strings.TrimSpace(registerName),
	})
}

func (a *App) UpdateSettings(branchName, branchCode, apiKey, printerID, printerSize, receiptPrinter, screenPort string, receiptWidth, receiptHeight int64, taxRate float64, roundingMode, roundingCurrency string, receiptEnabled bool, salesInventoryID, exchangeRate, maxOverpaymentCents int64) error {
	if a.store == nil {
		return fmt.Errorf("database not initialized")
	}
	current, err := a.store.GetSettings(a.ctx)
	if err != nil {
		return err
	}
	if math.IsNaN(taxRate) || math.IsInf(taxRate, 0) || taxRate < 0 || taxRate > 1 {
		return fmt.Errorf("tax rate must be between 0 and 1")
	}
	if roundingMode, err = money.NormalizeRoundingMode(roundingMode); err != nil {
		return err
	}
	roundingCurrencyRow, err := resolveCurrency(a.ctx, a.store.Queries, roundingCurrency)
	if err != nil || !roundingCurrencyRow.IsActive {
		return fmt.Errorf("rounding currency %q is not a known, active currency", roundingCurrency)
	}
	roundingCurrency = roundingCurrencyRow.Code
	if exchangeRate <= 0 {
		return fmt.Errorf("exchange rate must be greater than zero")
	}
	if maxOverpaymentCents < 0 {
		return fmt.Errorf("maximum overpayment cannot be negative")
	}
	if branchCode, err = normalizeBranchCode(branchCode); err != nil {
		return err
	}
	if salesInventoryID > 0 {
		if _, err := a.store.GetInventoryByID(a.ctx, salesInventoryID); err != nil {
			return fmt.Errorf("sales inventory: %w", err)
		}
	}
	if err := a.store.UpdateSettings(a.ctx, db.UpdateSettingsParams{
		BranchName:       branchName,
		BranchCode:       branchCode,
		ApiKey:           apiKey,
		PrinterID:        printerID,
		PrinterSize:      printerSize,
		ReceiptPrinter:   receiptPrinter,
		ScreenPort:       screenPort,
		ReceiptWidth:     receiptWidth,
		ReceiptHeight:    receiptHeight,
		Theme:            current.Theme,
		TaxRate:          taxRate,
		RoundingMode:     roundingMode,
		RoundingCurrency: roundingCurrency,
		ReceiptEnabled:   boolInt(receiptEnabled),
		SalesInventoryID: salesInventoryID,
		ExchangeRate:     exchangeRate, MaxOverpaymentCents: maxOverpaymentCents, ExchangeWindowHours: current.ExchangeWindowHours,
		MarketName: current.MarketName, MarketPhone: current.MarketPhone, MarketDescription: current.MarketDescription,
		ReturnPolicy: current.ReturnPolicy, Website: current.Website, Instagram: current.Instagram, SocialPlatforms: current.SocialPlatforms, SocialHandles: current.SocialHandles, ReceiptFont: current.ReceiptFont,
		ReceiptTitleSize: current.ReceiptTitleSize, ReceiptBodySize: current.ReceiptBodySize, ReceiptCutoff: current.ReceiptCutoff,
		ReceiptBodyFont: current.ReceiptBodyFont, BranchPhone: current.BranchPhone, CounterNumber: current.CounterNumber,
	}); err != nil {
		return err
	}

	// The branch code / key are half the central credential (the URL is the
	// other half, set via UpdateCentralAPIURL). If either just changed, a
	// live push session is authenticating as the wrong branch -- drop it and
	// switch the poll worker over now instead of on their next tick.
	if current.BranchCode != branchCode || current.ApiKey != apiKey {
		a.kickSyncWorker()
		a.kickWSClient()
	}
	a.syncBranchRegistryEntry(branchName, branchCode)
	return nil
}

// UpdateCentralAPIURL sets the base URL of the central server this branch
// syncs to (e.g. "http://localhost:8080"). Empty disables sync entirely —
// the outbox worker and WebSocket client both check for this before
// running (see sync_client.go's centralClient.enabled()).
func (a *App) UpdateCentralAPIURL(centralApiUrl string) error {
	if a.store == nil {
		return fmt.Errorf("database not initialized")
	}
	centralApiUrl = normalizeCentralAPIURL(centralApiUrl)
	// GetSettings may legitimately have no row yet on a fresh install; the
	// zero value's empty CentralApiUrl still gives the right "changed?"
	// answer against a non-empty new URL.
	previous, _ := a.store.GetSettings(a.ctx)
	if err := a.store.UpdateCentralAPIURL(a.ctx, centralApiUrl); err != nil {
		return err
	}
	if previous.CentralApiUrl != centralApiUrl {
		// Move both sync paths onto the new target now, rather than waiting
		// for the worker's next 15s tick and the push socket's config
		// recheck.
		a.kickSyncWorker()
		a.kickWSClient()
	}
	return nil
}

// normalizeCentralAPIURL defaults a bare host (e.g. "cloud.example.com",
// typed without a scheme) to https://. Every central request is built as
// baseURL+path with no scheme fallback of its own (see centralClient in
// sync_client.go) -- a missing scheme doesn't error loudly, it just makes
// every single central call fail, which looks like "sync does nothing" with
// no obvious cause.
//
// An https:// address with no path also gets /api: the deployed central sits
// behind Caddy, which only routes /api/* to the server, so
// "https://cloud.example.com" would send every call to the web UI instead.
// An explicit http:// (a local dev server talking straight to central's Go
// server, which has no /api prefix) and any URL that already has a path are
// left as typed.
func normalizeCentralAPIURL(raw string) string {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
	if trimmed == "" {
		return trimmed
	}
	if strings.HasPrefix(trimmed, "http://") {
		return trimmed
	}
	if !strings.HasPrefix(trimmed, "https://") {
		trimmed = "https://" + trimmed
	}
	if !strings.Contains(strings.TrimPrefix(trimmed, "https://"), "/") {
		trimmed += "/api"
	}
	return trimmed
}

// SetSplitDisplay configures the till's two-currency total: which currency
// leads it and whether it is shown first. An empty code means "unset", which
// the Calculator reads as USD -- what the primary half was hardcoded to
// before this became configurable.
// primaryStep is the split's own denomination -- 0 falls back to
// primaryCurrency's cash_rounding_unit, same as before this existed.
func (a *App) SetSplitDisplay(primaryCurrency string, primaryFirst bool, primaryStep int64) error {
	if a.store == nil {
		return fmt.Errorf("database not initialized")
	}
	if primaryStep < 0 {
		return fmt.Errorf("split primary step cannot be negative")
	}
	if err := a.store.UpdateSplitDisplay(a.ctx, db.UpdateSplitDisplayParams{
		SplitPrimaryCurrency: primaryCurrency,
		SplitPrimaryFirst:    boolToInt64(primaryFirst),
		SplitPrimaryStep:     primaryStep,
	}); err != nil {
		return err
	}
	a.emitSettingsChanged()
	return nil
}

func (a *App) SetExchangeWindowHours(hours int64) error {
	if a.store == nil {
		return fmt.Errorf("database not initialized")
	}
	if hours < 0 {
		return fmt.Errorf("exchange window cannot be negative")
	}
	current, err := a.store.GetSettings(a.ctx)
	if err != nil {
		return err
	}
	return a.store.UpdateSettings(a.ctx, db.UpdateSettingsParams{
		BranchName:       current.BranchName,
		BranchCode:       current.BranchCode,
		ApiKey:           current.ApiKey,
		PrinterID:        current.PrinterID,
		PrinterSize:      current.PrinterSize,
		ReceiptPrinter:   current.ReceiptPrinter,
		ScreenPort:       current.ScreenPort,
		ReceiptWidth:     current.ReceiptWidth,
		ReceiptHeight:    current.ReceiptHeight,
		Theme:            current.Theme,
		TaxRate:          current.TaxRate,
		RoundingMode:     current.RoundingMode,
		RoundingCurrency: current.RoundingCurrency,
		ReceiptEnabled:   current.ReceiptEnabled,
		SalesInventoryID: current.SalesInventoryID,
		ExchangeRate:     current.ExchangeRate, MaxOverpaymentCents: current.MaxOverpaymentCents, ExchangeWindowHours: hours,
		MarketName: current.MarketName, MarketPhone: current.MarketPhone, MarketDescription: current.MarketDescription,
		ReturnPolicy: current.ReturnPolicy, Website: current.Website, Instagram: current.Instagram, SocialPlatforms: current.SocialPlatforms, SocialHandles: current.SocialHandles, ReceiptFont: current.ReceiptFont,
		ReceiptTitleSize: current.ReceiptTitleSize, ReceiptBodySize: current.ReceiptBodySize, ReceiptCutoff: current.ReceiptCutoff,
		ReceiptBodyFont: current.ReceiptBodyFont, BranchPhone: current.BranchPhone, CounterNumber: current.CounterNumber,
	})
}

func boolInt(value bool) int64 {
	if value {
		return 1
	}
	return 0
}

func marshalJSONString(value any) (string, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func decodeSocialPlatforms(raw string) []string {
	var values []string
	if err := json.Unmarshal([]byte(raw), &values); err != nil {
		return nil
	}
	return normalizePlatformSlice(values)
}

func decodeSocialHandles(raw string) map[string]string {
	var values map[string]string
	if err := json.Unmarshal([]byte(raw), &values); err != nil || values == nil {
		return map[string]string{}
	}
	out := map[string]string{}
	for _, platform := range supportedSocialPlatforms {
		if handle := strings.TrimSpace(values[platform]); handle != "" {
			out[platform] = handle
		}
	}
	return out
}

func normalizeSocialPlatforms(raw string) ([]string, error) {
	var values []string
	if err := json.Unmarshal([]byte(raw), &values); err != nil {
		return nil, fmt.Errorf("invalid social platform selection")
	}
	return normalizePlatformSlice(values), nil
}

func normalizeSocialHandles(raw string, platforms []string) (map[string]string, error) {
	var values map[string]string
	if err := json.Unmarshal([]byte(raw), &values); err != nil {
		return nil, fmt.Errorf("invalid social handles")
	}
	out := map[string]string{}
	for _, platform := range platforms {
		handle := strings.TrimSpace(values[platform])
		if handle != "" {
			out[platform] = handle
		}
	}
	return out, nil
}

func normalizePlatformSlice(values []string) []string {
	allowed := map[string]struct{}{}
	for _, platform := range supportedSocialPlatforms {
		allowed[platform] = struct{}{}
	}
	out := make([]string, 0, len(values))
	seen := map[string]struct{}{}
	for _, value := range values {
		value = strings.ToLower(strings.TrimSpace(value))
		if _, ok := allowed[value]; !ok {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	return out
}

func (a *App) seedDefaults2() {
	ctx := context.Background()

	shifts, _ := a.store.ListShifts(ctx)
	if len(shifts) == 0 {
		if _, err := a.store.CreateShift(ctx, db.CreateShiftParams{}); err != nil {
			log.Println("seed shift:", err)
		}
		log.Println("seeded default shift")
	}

	inventories, _ := a.store.ListInventories(ctx)
	if len(inventories) == 0 {
		if _, err := a.store.CreateInventory(ctx, "Default"); err != nil {
			log.Println("seed inventory:", err)
		}
		log.Println("seeded default inventory")
	}

	clients, _ := a.store.ListClients(ctx)
	if len(clients) == 0 {
		if _, err := a.store.CreateClient(ctx, db.CreateClientParams{
			Name:               "Walk-in",
			Phone:              "00000000",
			TotalLoyaltyPoints: 0,
			ValidLoyaltyPoints: 0,
		}); err != nil {
			log.Println("seed client:", err)
		}
		log.Println("seeded walk-in client")
	}
}

// refreshPlannerStats re-analyzes every table whose query-planner statistics
// are out of date. Plain "PRAGMA optimize" on a fresh connection only looks
// at tables that connection already queried (none, at open), so a till kept
// the stats from when its tables were empty: clients counted as 1 row with
// 130k in it, and SQLite chose plans that walked every client. 0x10000 makes
// it check every table; 0x02 runs ANALYZE where needed. It only re-analyzes
// tables that changed a lot (about 200 ms on a 42 MB till the first time,
// about 1 ms after that) and uses SQLite's analysis_limit, so it stays fast.
func refreshPlannerStats(ctx context.Context, conn *sql.DB) {
	start := time.Now()
	if _, err := conn.ExecContext(ctx, "PRAGMA optimize=0x10002"); err != nil {
		log.Printf("PRAGMA optimize failed (non-fatal): %v", err)
		return
	}
	if took := time.Since(start); took > 50*time.Millisecond {
		log.Printf("refreshed query planner stats in %v", took)
	}
}

// How long closing waits for background work (a sync mid-pull), and how long
// it may take in all before the app ends regardless.
var (
	backgroundStopWait = 10 * time.Second
	shutdownDeadline   = 20 * time.Second
)

// leaveKioskNow and exitApp are leaveKiosk and os.Exit; tests replace them.
var (
	leaveKioskNow = leaveKiosk
	exitApp       = os.Exit
)

// waitTimeout waits for wg, at most d; false when it gave up.
func waitTimeout(wg *sync.WaitGroup, d time.Duration) bool {
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return true
	case <-time.After(d):
		return false
	}
}
