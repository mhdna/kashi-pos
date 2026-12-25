package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"kashi-pos/db/migrations"
)

// ackCentral is kashi's command queue: a command stays pending until an ack
// gets through, and the first loseAcks of them are lost on the way.
type ackCentral struct {
	*httptest.Server
	mu       sync.Mutex
	pending  []branchCommand
	loseAcks int
	acks     []string
}

func newAckCentral(t *testing.T, loseAcks int, pending ...branchCommand) *ackCentral {
	t.Helper()
	c := &ackCentral{pending: pending, loseAcks: loseAcks}
	c.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c.mu.Lock()
		defer c.mu.Unlock()
		if r.Method == http.MethodGet {
			_ = json.NewEncoder(w).Encode(branchPendingCommandsResponse{Commands: c.pending})
			return
		}
		if c.loseAcks > 0 {
			c.loseAcks--
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		var body struct{ Status, Error string }
		_ = json.NewDecoder(r.Body).Decode(&body)
		c.acks = append(c.acks, strings.TrimSpace(body.Status+" "+body.Error))
		for i, cmd := range c.pending {
			if strings.Contains(r.URL.Path, fmt.Sprintf("/commands/%d/", cmd.ID)) {
				c.pending = append(c.pending[:i:i], c.pending[i+1:]...)
				break
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{})
	}))
	t.Cleanup(c.Close)
	return c
}

func (c *ackCentral) client() *centralClient { return newCentralClient(c.URL, "CT", "key") }

func returnOne(f remoteReturnFixture, id int64) branchCommand {
	payload, _ := json.Marshal(map[string]any{
		"client_ref": f.clientRef, "items": []map[string]any{{"branch_product_id": f.product.ID, "quantity": 1}},
	})
	return branchCommand{ID: id, Type: "remote_return_invoice", Payload: payload}
}

func (f remoteReturnFixture) refunds(t *testing.T) (count, cents int64) {
	t.Helper()
	if err := f.database.QueryRow(`SELECT COUNT(*), COALESCE(SUM(-grand_total), 0) FROM invoices WHERE grand_total < 0`).Scan(&count, &cents); err != nil {
		t.Fatal(err)
	}
	return count, cents
}

// The case found in the review: one of two units returned, the ack lost, and
// the second unit was refunded too when kashi sent the command again.
func TestReturnFromCentralRunsOnceWhenTheAckIsLost(t *testing.T) {
	for _, lost := range []int{0, 1, 3} {
		t.Run(fmt.Sprint("acks lost: ", lost), func(t *testing.T) {
			f := newRemoteReturnFixture(t)
			central := newAckCentral(t, lost, returnOne(f, 41))
			for i := 0; i < lost+2; i++ {
				if i == 1 { // the till was restarted in between
					f.app = &App{ctx: f.app.ctx, store: f.store}
				}
				f.app.runPendingCommandsOnce(context.Background(), central.client())
			}
			if count, cents := f.refunds(t); count != 1 || cents != 1000 {
				t.Fatalf("%d refunds of %d cents, want one of 1000", count, cents)
			}
			if fmt.Sprint(central.acks) != "[success]" {
				t.Fatalf("acks = %v, want one success", central.acks)
			}
		})
	}
}

// Two commands are two returns, even of the same thing.
func TestTwoReturnsFromCentralBothRun(t *testing.T) {
	f := newRemoteReturnFixture(t)
	central := newAckCentral(t, 1, returnOne(f, 41), returnOne(f, 42))
	for i := 0; i < 3; i++ {
		f.app.runPendingCommandsOnce(context.Background(), central.client())
	}
	if count, cents := f.refunds(t); count != 2 || cents != 2000 {
		t.Fatalf("%d refunds of %d cents, want two of 1000", count, cents)
	}
}

// The tick and the push asking at the same moment.
func TestReturnFromCentralRunsOnceWhenTwoPassesOverlap(t *testing.T) {
	f := newRemoteReturnFixture(t)
	central := newAckCentral(t, 2, returnOne(f, 41))
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			f.app.runPendingCommandsOnce(context.Background(), central.client())
		}()
	}
	wg.Wait()
	if count, _ := f.refunds(t); count != 1 {
		t.Fatalf("%d refunds, want 1", count)
	}
}

func TestFailedCommandAnswersTheSameAgain(t *testing.T) {
	f := newRemoteReturnFixture(t)
	bad := branchCommand{ID: 9, Type: "remote_return_invoice", Payload: json.RawMessage(`{"client_ref":"nope"}`)}
	central := newAckCentral(t, 1, bad)
	f.app.runPendingCommandsOnce(context.Background(), central.client())
	f.app.runPendingCommandsOnce(context.Background(), central.client())
	if len(central.acks) != 1 || !strings.HasPrefix(central.acks[0], "failed original invoice not found") {
		t.Fatalf("acks = %v", central.acks)
	}
}

// Killed while running: a return may have been made, so it isn't run again and
// central is told to look; a nudge is simply repeated.
func TestCommandCutShort(t *testing.T) {
	ctx := context.Background()
	f := newRemoteReturnFixture(t)
	till := func(cmd branchCommand) (string, error) {
		if _, err := f.database.Exec(`INSERT INTO ran_commands (central_url, command_id) VALUES ('http://kashi.test', ?)`, cmd.ID); err != nil {
			t.Fatal(err)
		}
		return f.app.runCommandOnce(ctx, "http://kashi.test", cmd)
	}
	if status, err := till(returnOne(f, 41)); status != "failed" || err == nil || !strings.Contains(err.Error(), "check on the till") {
		t.Fatalf("got %q, %v", status, err)
	}
	if count, _ := f.refunds(t); count != 0 {
		t.Fatalf("%d refunds, want none", count)
	}
	if status, err := till(branchCommand{ID: 42, Type: "sync_now"}); status != "success" || err != nil {
		t.Fatalf("got %q, %v", status, err)
	}
}

// Another kashi numbers its commands from 1 too.
func TestCommandIDsBelongToOneCentral(t *testing.T) {
	f := newRemoteReturnFixture(t)
	for _, url := range []string{"http://a.test", "http://b.test"} {
		if status, err := f.app.runCommandOnce(context.Background(), url, returnOne(f, 41)); status != "success" {
			t.Fatalf("%s: %q, %v", url, status, err)
		}
	}
	if count, _ := f.refunds(t); count != 2 {
		t.Fatalf("%d refunds, want 2", count)
	}
}

// A new command type is unsafe to repeat until someone says otherwise.
func TestMoneyCommandsAreNeverRepeatable(t *testing.T) {
	for _, cmdType := range []string{
		"remote_return_invoice", "replace_shift_balance", "edit_return_invoice", "change_invoice_settlement",
		"cancel_record", "repair_deal_sales", "transfer_decision", "merge_salesperson", "something_new",
	} {
		if repeatableCommands[cmdType] {
			t.Errorf("%s must not run twice", cmdType)
		}
	}
}

// A copy of a real till opens with this version:
//
//	KASHI_TILL_COPY=/path/to/copy.db go test . -run TestRealTillCopyUpgrades
func TestRealTillCopyUpgrades(t *testing.T) {
	path := os.Getenv("KASHI_TILL_COPY")
	if path == "" {
		t.Skip("KASHI_TILL_COPY not set")
	}
	database, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	if err := migrations.ApplyMigrations(context.Background(), database, "", false); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := database.QueryRow(`SELECT COUNT(*) FROM ran_commands`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("ran_commands: %d, %v", n, err)
	}
}
