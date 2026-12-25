# Fixed bugs

One entry per bug fixed in kashi-pos, newest first: what went wrong, why,
and what changed. Add an entry in the same change as the fix (see AGENTS.md).

## 2026-12-25: Check Out could save a sale twice, or lose an item just scanned

**Symptom:** (1) a second tap on Check Out while the sale was saving made a second
sale; with receipts off nothing on screen said it was saving. (2) An item scanned
while a sale saved or printed, or while kashi's payment reminder waited, flashed
green and was then cleared with the paid cart, so it could leave unpaid.

**Cause:** nothing marked a checkout as running, and the cart is emptied when the
sale is saved, whatever was added since Check Out was tapped.

**Fix:** one checkout runs at a time and the cart takes no taps while it saves. An
item added meanwhile waits: it goes into the next sale, or back into this cart if
the checkout stopped (`frontend/src/lib/cartGate.ts`, `home.vue`). Tests:
`cartGate.test.ts` (2,000 random runs), `homeCheckout.test.ts`.

**Not covered:** the program dying after the sale is saved but before the screen
hears of it: the cart comes back and could be sold again.

## 2026-12-25: a return sent from kashi could be refunded twice

**Symptom:** one of two units returned from kashi, and the connection dropped
just after: the second unit was refunded too ($20 for a $10 return). The same
could happen to a balance swap.

**Cause:** kashi sends a command until it hears the till ran it, and the till
kept no record of what it had run. A full return was refused the second time
("already returned"), but then kashi showed the good return as failed.

**Fix:** the till writes down each command before running it (`ran_commands`,
migration 160). One that comes again gets the first answer and isn't run
(`runCommandOnce` in `commands.go`). If the till stopped while running one that
may have moved money, it isn't run again and kashi says to check on the till.
Tests: `commands_run_once_test.go`.

## 2026-12-25: "Left" on an account ignored the opening cash or yesterday's sales

**Symptom:** (1) with $100 opening cash and a $5 expense before the first sale,
Balance and the close screen said "Left −$5" instead of $95. (2) In a shift still
open after midnight, Balance said "Left −$20" with $330 in the drawer. Found
before release, in the 2026-12-22 entry below.

**Cause:** the spending came off whatever row the list had: none before the first
sale, and today's sales only on Balance, while the spending is the whole shift's.

**Fix:** what is left is worked out from the whole shift's money, opening cash
included (`shiftMoneyIn` in `shift_account_spend.go`), so it is what closing
expects on both lists. Tests: `TestAccountSpendEdges`, and the randomized one now
starts half its shifts with opening cash.

## 2026-12-25: from 1 January, December's sales couldn't be found by their number

**Symptom:** typing the last 5 digits of a December receipt to exchange it in
January would answer "sales invoice not found" (caught before it happened).
Scanning the receipt worked.

**Cause:** the screen always put the current year on a typed number.

**Fix:** it asks for this year's sale, and last year's only when this year has
none with that number (`findSale` in
`frontend/src/composables/useExchangeDialog.ts`, `lib/exchange.ts`). Tests:
`useExchangeDialog.test.ts` ("a typed 5-digit number"),
`TestExchangeSaleNotFoundWords`.

## 2026-12-24: with custom prices on, no item ever got its deal

**Symptom:** at a branch where custom prices or discounts are on, an item on a
deal ("Buy 2 get 1") was charged its shelf price though nobody had retyped it.

**Cause:** the screen then sends every unit's price and percent, typed or not,
and the till took any price sent as one set by hand, which leaves the deal.

**Fix:** prices equal to the list's are not typed ones (`dropListedPrices` in
`deals.go`, for sales and exchange replacements). Tests:
`TestStandsWithCustomPricesOn`, `TestAnyStandCartAddsUp`.

## 2026-12-24: a return could credit or refuse the wrong unit of a product

**Symptom:** (1) two units of one barcode sold at the same discount as two
options, summer and winter: after returning one, the other was refused as
"already returned". (2) Sold at the same shelf price but different money, the
return credited whichever was sold first. (3) An exchange for one barcode as two
options priced both as the first. (4) In the exchange dialog, tapping the second
colour of a code added one more of the first. (5) A remote return from central
hit the first line at that shelf price.

**Cause:** returns were counted and matched by price and percent only, so every
line that shared them claimed the same returned units; the dialog matched by
code, price and percent, without the barcode.

**Fix:** returned units are shared out over a sale's alike lines
(`returnedByLine`), and a line is named by its barcode and sale option as well
(`exchange.go`, `exchange_validation.go`, `commands.go`, `useExchangeDialog.ts`,
`lib/exchangeReturns.ts`). Tests: `stands_returns_test.go`,
`useExchangeDialog.test.ts`.

## 2026-12-24: a sale imported from central was refunded at the shelf price

**Symptom:** on a till set up again, returning an imported item sold on a deal
or with an invoice discount credited its shelf price.

**Cause:** the import dropped the line's deal and invoice discount.

**Fix:** it stores them (`sync_branch_history.go`; central sends them since the
same date). Test: `TestImportedSaleReturnsWhatWasPaid`.

## 2026-12-24: a reprint left out what the item was sold as

**Symptom:** the receipt said "Lady Jacket (Winter)", its reprint and the
invoice details "Lady Jacket".

**Fix:** both name it (`receiptItemsFromDetails`, `soldItemName`). Test:
`TestReprintNamesTheStand`.

## 2026-12-22: an account didn't show the expenses and loans paid from it

**Symptom:** with $250 in Cash $$ and a $20 expense paid from it, the $20 came
off the shift's net income but the Cash $$ line still said $250, on the Balance
page and at the top of the close-shift screen, right above a count filled in
with $230. Nothing said which account the money had left.

**Cause:** `ListShiftBalances` and `GetCurrentShiftIncomeByAccount` only add up
what came in. Expenses and loans were taken off the expected count
(`computeExpectedShiftTotals`) and the net total, never shown per account.

**Fix:** both lists now also carry what was spent from each account and what is
left (`addSpendToAccountRows` in `shift_account_spend.go`), in the account's own
currency so LL comes off in LL. The Balance page shows a red "Spent −$20.00"
and "Left $230.00" under the account (`AccountSpentRow.vue`); the close-shift
screen shows $230 with "Before: $250.00" and the red minus (`CloseShiftCard.vue`).
An account only spent from gets a line too. The balance itself, the expected
count, the shift receipt and what is synced to kashi are unchanged: they were
already right. Tests: `shift_account_spend_test.go` (left = what closing
expects, randomized), `shiftIncome.test.ts` on the backend's real rows,
`CloseShiftCard.spend.test.ts`, `ShiftIncomeCard.test.ts`,
`MonthlyIncomeCard.test.ts`.

## 2026-12-14: "Price error" and other checkout notices showed at the bottom

**Symptom:** pressing Check Out with a price problem showed "Price error" low
on the screen, half over the Cancel/Note/Hold buttons, instead of in the middle.

**Cause:** home.vue asks for `location="center"`, but the kit's snackbar only
knew top and bottom, and anything not "top" went to the bottom host.

**Fix:** `src/ui/KSnackbar.vue` has a centre host and `src/ui/ui.css` centres it
(`.k-snackbar-host--center`). Covered by `src/ui/KSnackbar.center.test.ts`.

## 2026-12-12: Rama's photo from kashi never reached the attendance machine

**Symptom:** Rama, added in kashi with a clear face photo, was never recognized
at the Centro door; the till retried every 15 minutes in silence.

**Cause:** the till handed the photo over as a `FaceUrl` for the machine to
download. The Centro E16C never downloads it and answers -2 "Only face failed"
(the Dec 10 probe showed it never connected). Staff enrolled at the machine
itself never needed it, so it hadn't been seen.

**Fix:** with the panel password set, the till uploads the face the way the
machine's own panel does (`web/user/edit` with `faceupload=1`, the photo as
multipart `file`) and checks the machine kept a face (`akuvox_panel_face.go`,
`sendAttendanceFace` in `attendance_staff.go`). Tests:
`attendance_staff_panel_test.go`. Rama was fixed by hand first with the same
request (faceID 0 -> 42).

## 2026-12-12: kashi's Access log stayed empty at Centro

**Symptom:** with the panel password saved, kashi's Access log page showed no
door entries, while the till reported a good read and no errors.

**Cause:** the machine sends the entries as `data.accesslogList`; the till only
looked for `data.item`, so every page read as empty (last entry id stayed 0).

**Fix:** `listAccessLog` in `akuvox_panel.go` reads `accesslogList`, falling
back to `item`. The fake panel now answers with the real key;
`TestAccessLogReadsCentroMachineReply` parses the reply captured from Centro and
`TestAccessLogOlderFirmwareListKey` keeps the old key working
(`attendance_access_log_reply_test.go`).

## 2026-12-11: Lama showed twice on Centro's Attendance page

**Symptom:** "Lama D" and "Lama D.", both attendance ID 111, each with their
own punches: the machine's on one card, a manager-approved request on the
other. Other staff had the same split under two spellings.

**Cause:** a staff member kashi sends is adopted onto the till's own record
only when the names match exactly. The till had made "Lama D" itself, so
kashi's "Lama D." became a second record with the same attendance ID, and
punches went to one or the other.

**Fix:** `mergeDuplicateSalespersons` (`salesperson_merge.go`) folds a
till-only record into the one kashi record with the same attendance ID:
punches, requests, audit rows, sales and shift closings move over; the
duplicate stays, switched off with no ID. It runs at startup and after every
staff pull. Tests: `salesperson_merge_test.go`.

## 2026-11-22: The till would not open: "UNIQUE constraint failed: schema_migrations.version (1555)"

**Symptom:** after updating, the till showed only a red "open database:
migrate database: migration 000149_invoice_discount_replaces_item_discounts.up.sql
failed: record migration: ... UNIQUE constraint failed" screen and could not
be used or update itself.

**Cause:** two branches each added a migration numbered 000149
(`exchange_openings` and `invoice_discount_replaces_item_discounts`). The
runner applied the first, recorded version 149, then could not record the
second. A till that already had the other 149 (v1.1.187) would skip the
exchange-openings table instead.

**Fix:** `exchange_openings` is now 000150. `loadMigrations` refuses two
files with one number. `ensureInvoiceDiscountReplacesColumn` (migrations.go)
adds the discount column to a database that recorded 149 for the openings,
so a stuck till opens again after the new build is installed by hand (the
updater can't run while the database fails to open).
`migrations_version_clash_test.go` covers both broken states and the
duplicate-number check.

## 2026-11-21: The "any deal" banner did not print for a deal on the items

**Symptom:** with the Student deal active, the "STUDENT DEAL" banner did
not appear on the receipt.

**Cause:** the banner for "any deal" (`when: "deal"`) printed only when the
invoice itself carried a discount (`InvoiceDiscount.Cents > 0`); a deal that
sits on the items has none.

**Fix:** `bannerRank` also counts a deal on any item. The ribbon is now an
outline (a solid band printed grainy on thermal paper), and central keeps a
global banner style and a per-banner `own_style`. Files: `receipt_banner.go`,
`receipt_texts.go`; tests `receipt_banner_deal_test.go`,
`receipt_banner_ribbon_test.go`.

## 2026-11-19: An exchange with two unknown items was refused

**Symptom:** an exchange selling two "Unknown item" replacements at
different prices ($13.30 and $24.50) showed "send a custom-priced
replacement "UNKNOWN" as a single line" and could not be finished.

**Cause:** `parseExchangeRequest` merges replacement lines of the same
code and barcode into one, and refused to merge lines that carry their own
price. Every unknown item has the code UNKNOWN and its own typed price, so
any exchange with two of them was refused.

**Fix:** only list-priced lines merge; a line with its own price (typed
price, per-unit prices or discounts) stays its own replacement line
(`exchange_validation.go`). Tests: `TestExchangeSellsTwoUnknownItemsAtTheirOwnPrices`
(the reported exchange), `TestExchangeMergesOnlyListPricedLines`, and
`TestExchangeAcceptsAnyCartTheScreenBuilds`, which quotes and checks out
random exchange carts (several unknown items, the same product plain and
priced, any order) and checks what is stored equals the quote
(`exchange_two_unknown_test.go`).

## 2026-11-19: A new customer's receipt printed no referral code (a reprint did)

**Symptom:** a customer added at checkout got a receipt without their
referral code; reprinting it a little later showed the code.

**Cause:** central makes every client's code, and the till only learned it
on the next sync, after the receipt had printed.

**Fix:** the till makes the code itself at the customer's first sale,
offline, prints it and sends it with the client; central keeps it for a
client that push creates, and the till takes central's code from the answer
when there is a clash (`sync_clients.go`, `referrals.go`, `sync_client.go`,
`sync_worker.go`; central `api/branch_client.go`). Tests:
`TestNewCustomerCodeOnFirstReceipt`, central
`TestBranchClientKeepsTillReferralCode`.

## 2026-11-19: An updated till kept the old referral program (owner only)

**Symptom:** Centro's referral program was set to give 15% to both the
customer who shares the code and the new customer who uses it, but the
receipt still said "you get 15% off your next visit" and the new customer
paid full price.

**Cause:** the till pulled the program while it was on 1.1.161, before it
knew who a program rewards. Migration 000146 then added the field with
'owner' as its value, and the till's cursor was already past the program, so
it never fetched it again.

**Fix:** migration 000147 forgets the program's sync cursor, so the next
pull fetches it again (`db/migrations/000147_refetch_referral_program.up.sql`).
On central the program's `updated_at` was touched so tills already updated
re-read it. Test: `TestOldTillRefetchesReferralProgram`.

## 2026-11-19: An Arabic policy line ended with part of the English

**Symptom:** with the exchange policy in English and Arabic, Centro's Arabic policy ended with "Items must be unworn, unused, unwashed..." in English.

**Cause:** to keep the name or code after a label ("الزبون: Maya Haddad"), the Arabic took whatever followed the line's English words. Centro's own policy starts with the default sentence, so the rest of its English was carried over as if it were such a name.

**Fix:** only label lines (customer, salesman, date, the referral code, payments) keep what follows their words; prose such as the policy is the branch's Arabic alone (`arabicLabelLines`, `receipt_arabic.go`). Test: "the reported case: Centro's policy" in `TestArabicWords`.

## 2026-11-19: Close App left a black screen until the PC was restarted

**Symptom:** on a Windows till, Quit → Close App left a black screen; the keyboard did nothing and only restarting the computer helped.

**Cause:** closing first waited, with no time limit, for background work (a sync mid-pull, say) to stop, and only after the app had fully closed did it leave kiosk mode. While it waited, the till's window stayed black and on top of everything, the keyboard hook still swallowed the Windows key, Alt+Tab and Alt+F4, and Explorer (the taskbar) wasn't started again.

**Fix:** `shutdown` leaves kiosk mode before anything else (`leaveKioskNow`), and `leaveKiosk` also takes the window off the top and hides it (`kiosk_windows.go`). The wait for background work is capped at 10s (`waitTimeout`), and a watchdog ends the app if closing takes more than 20s (`app.go`). Tests: `shutdown_test.go`.

## 2026-11-19: Reprints at Centro printed no referral code for older customers

**Symptom:** at Centro, reprinting an older invoice printed no referral code, though the customer has one in kashi. New customers' receipts had theirs.

**Cause:** kashi gave every client a code (its migration 000247) while Centro's till was on 1.1.146, which didn't read codes. The till pulled those rows anyway, stamped their versions and moved its clients cursor past them. After updating to 1.1.153 it had nothing left to pull: neither the incremental pull nor the completeness check (versions matched) fetched the codes.

**Fix:** migration `000145_refetch_referral_codes` forgets the version of every client still without a code and resets the clients cursor, so the next pull checks every client against kashi and fetches just those. Test: `TestOldTillGetsReferralCodesBack` in `referral_codes_refetch_test.go`.

## 2026-11-18: The other currency's total ignored its size and weight

**Symptom:** in the Receipt Designer, making the "LBP equivalent" line bigger or not bold changed nothing on the printed receipt.

**Cause:** the picture receipt drew that line with a fixed size and bold, without reading the line's own settings, unlike the rows above it.

**Fix:** it's drawn as a styled row (`row`) in all three total styles (`receipt_style.go`), so size, weight and now font apply. Test: `TestReceiptEquivalentStyled` in `receipt_fonts_test.go`.

## 2026-11-18: The calculator's cards changed height when one went away

**Symptom:** the payment method cards and the On Account and Coupon cards weren't the same height, and taking a payment method away made the others grow or shrink.

**Cause:** the payment method cards had a fixed 62px height, but On Account and Coupon had none: they stretched with the space around them, and "On Account" wrapped onto two lines.

**Fix:** On Account and Coupon take the same fixed 62px rows and keep their names on one line; the payment cards are pinned with a min and max height too (`frontend/src/components/Calculator.vue`, `frontend/src/components/calculator/CalculatorPaymentMethods.vue`). Tests: "calculator cards keep one height" in `paymentCards.style.test.ts` (happy-dom doesn't lay out, so they read the styles).

## 2026-11-18: The Referral button stayed hidden after central turned referrals on

**Symptom:** after switching referrals on for a branch in kashi, the till's sale screen still had no Referral button, even once the till had the new rules. It only appeared after leaving the sale screen and coming back, or restarting the till.

**Cause:** the button asked whether referrals are on once, when the sale screen opened (and when its own dialog opened, which it can't while hidden). Nothing told it when the till pulled new rules from central.

**Fix:** the button listens for `sync_applied:referral_program`, which the till emits after it applies central's rules, and asks again, so it appears or goes as soon as the rules arrive (`frontend/src/components/ReferralCodeButton.vue`). Tests "appears as soon as central's rules arrive, without leaving the screen" and "stops listening when the screen goes" in `ReferralCodeButton.test.ts`.

## 2026-11-17: The discount sat beside "Rounded" instead of under the total

**Symptom:** on a cash sale with a rounded total and a discount, the card showed Total, then "Rounded" with "Discount −$14" on the same line, to its right, instead of the discount stacked under the total.

**Cause:** the left column of the total card is 48px tall inside its 66px frame. Each chip had 2px of vertical padding and the gaps were 3px, so three chips did not fit one column; the flex column wrapped the last one into a second column beside "Rounded".

**Fix:** the chips lose their vertical padding and the gap drops to 2px, so Total, Rounded and the discounts stack in one column (`frontend/src/components/calculator/CalculatorStatus.vue`). The existing test "stacks the total, Rounded and the discounts down the left side" keeps the order; happy-dom does not lay out CSS, so the wrap itself was checked by reading the box sizes, not by a test.

## 2026-11-17: A refund split over two payment methods was refused

**Symptom:** a return or exchange refunding part in cash and part another way failed with "payment total is too large".

**Cause:** the overflow guard while adding up the payments was `amount > MaxInt64 - paid`; once a first refund line made `paid` negative, `MaxInt64 - paid` itself overflowed to a negative number and every next line looked too large.

**Fix:** `paymentSumOverflows` checks both directions without overflowing, used by checkout and the three payment quotes (`tx_invoice.go`, `invoice_quote.go`; covered by `payment_sum_test.go` and `TestRemoteReturnRefundSplitBetweenMethods`).

## 2026-11-17: Changing an on-account sale's settlement left the debt behind

**Symptom:** a sale moved from On Account to cash with Change settlement still showed as owed on the On Account page, and moving a sale onto On Account again failed.

**Cause:** `SettleInvoicePayments` replaced the payments but never touched the sale's `client_account_entries` row: the old one stayed, and a new On Account payment tried to add a second.

**Fix:** `resettleClientAccount` (`on_account_returns.go`) drops the entry when nothing was paid back, or sets it to the new On Account amount (never under what was paid back) when something was. Covered by `TestChangeSettlementOnAndOffAccount`.

## 2026-11-17: A returned on-account sale stayed owed on the On Account page

**Symptom:** a client's $65.56 sale put On Account was returned (RS/CT/2026/00069), yet the On Account page still counted it, next to their next sale: $131.00 owed instead of $65.44. The till also showed $65.56 cash going out that nobody was given.

**Cause:** a return never touched the client's account: the debt came only from the sale's on-account entry less payments. And a refund could not go to On Account ("on account cannot be used as change"), so the cashier refunded it in cash; a return from kashi of an on-account sale failed outright for the same reason.

**Fix:** a return of a sale still owed On Account takes its refund off the debt first (a negative On Account entry); only what the client had already paid back is refunded in cash or another method (`on_account_returns.go`, `tx_exchange.go`). The balance queries read `client_account_lines`, which nets those refunds off each sale, and paying back is capped at what is left (`client_accounts.go`). Migration 000141 moves past cash refunds of unpaid on-account sales onto the account and gives the cash back to that shift. Covered by `on_account_returns_test.go`.

## 2026-11-17: Two eyes in password fields

**Symptom:** the Manager password field (and other password fields) showed two show-password eyes side by side.

**Cause:** the Windows webview draws its own reveal button inside `type="password"` inputs, on top of the eye the app adds.

**Fix:** a global rule hides the native one (`frontend/src/styles/compact.scss`; covered by `frontend/src/styles/nativeReveal.style.test.ts`).

## 2026-11-15: Discount text ran over the split amounts on the calculator card

**Symptom:** on the calculator's status card, a long discount line ("15% over $150 -$42") or the total sat on top of the split numbers in the middle ("$20 + 450,000 LL"), so the two texts overlapped.

**Cause:** the Total/Rounded/discount block was absolutely positioned over the card with only a 44% width cap, so nothing stopped the centred numbers from growing into it.

**Fix:** the card is a three-column grid (left, middle, an equal right to keep the middle centred); the total and discounts live in the left column and the amounts in the middle, so they can't overlap (`frontend/src/components/calculator/CalculatorStatus.vue`; covered by `CalculatorStatus.style.test.ts`, "status card columns").

## 2026-11-15 · The unknown-items QR code changed, and spun, after a page switch or a hold

**Symptom.** With an unknown item in the cart, leaving the sale screen and
coming back (or holding the sale and restoring it) showed a spinner where
the QR code was, and sometimes a different QR code, so a phone already on
the old link no longer matched the cart.

**Cause.** A new cart had no picture-session id until central answered the
first sync; the till then made one up and the QR strip passed it to the
page only after the answer, and dropped it if the strip had gone away in
the meantime. Leaving the screen during that first call lost the id, so the
next visit opened a new session with a new link. And the QR image lived
only in the strip, so every time the strip was rebuilt it started empty
and spun until central answered again.

**Fix.** `UnknownPicturesCorner.vue` makes the session id itself and tells
the page before asking central, so it is never lost mid-call; each
session's QR code is kept for the app's lifetime (`lib/unknownQrCache.ts`)
and shown at once when the strip comes back. Tests in
`UnknownPicturesCorner.test.ts` (new cart gets its id first, leaving
mid-call keeps it, coming back shows the code with no spinner); they fail
on the old code.

## 2026-11-14 · A salesperson changed in central showed on the till only after changing page

**Symptom.** A salesperson added, renamed, recoloured or switched off in
central (Branches → Staff) didn't appear in the till's salesperson picker
until the cashier left the sale screen and came back.

**Cause.** Central pushed the change and the till applied it within a
second, emitting `sync_applied:salespersons`, but no screen listened for
that event: each loaded the list once, when it opened.

**Fix.** `frontend/src/lib/salespersonsSync.ts` adds `onSalespersonsSynced`,
which reloads on that event and stops listening when the screen closes. It is
used by the sale screen's picker (`InvoiceItems.vue`), `SalespersonsDialog.vue`,
`CloseShiftCard.vue`, and the Attendance, Salespersons and Settings pages.
Covered by `salespersonsSync.test.ts`.

## 2026-11-13 · "No central" flashed red on a few seconds of bad Wi-Fi

**Symptom.** Now and then the nav-rail light turned red, "No central", for a
few seconds and cleared by itself, on a till whose internet and central were
both fine.

**Cause.** The light believed a single failed request. `linkTransport` marks
central "down" on any request that gets no answer within the client's 10 s
timeout, and the screen showed that at once. A short stall on the shop's
connection (measured: TCP connect to Cloudflare taking 2.5 s to over 10 s,
then 0.02 s again) was enough.

**Fix.** `sync_link_status.go`: the tracker still records the failure at
once (the internet probe and push back-off use it), but `snapshot` reports
central, and the internet, as down only once the silence has lasted
`linkDownGrace` (30 s), counted from whichever went silent first; until then
it keeps the last good state, and a timer asks the screen to refetch when the
grace ends. Covered by `TestLinkKashiDownWaitsOutTheGrace`,
`TestLinkKashiDownBeforeAnyAnswerStaysUnknown`,
`TestLinkInternetDownSharesTheOutageStart`, `TestLinkGraceEndAsksForARefetch`,
and `TestLinkGraceGolden`, which writes `frontend/src/lib/testdata/link_grace.json`
for the fixture block in `linkStatus.test.ts`.

## 2026-11-13 · A cart with every unknown item pictured fetched its QR code again

**Symptom.** Once every unknown item in the cart had its picture ("2 of 2
pictured"), logging out and back in, or putting the sale on hold and
restoring it, showed a spinner and fetched the QR code from central again,
though nothing was left to photograph.

**Cause.** The draft and the hold kept the picture session's ref but not
that it had finished, which lived only in memory (`unknownPicturesReadyFor`
in `home.vue`). A remounted `UnknownPicturesCorner` always re-synced the
session with central and kept polling it.

**Fix.** `home.vue` keeps `unknownPicturedFor` (the signature of the cart
that has every picture) in the draft and, through `lib/holdSnapshot.ts`, in a
hold, only together with its session. `UnknownPicturesCorner` gets it as
`picturedFor`: while the cart is still that one it shows "N of N pictured"
with a check instead of the QR and calls nothing, and a live session stops
polling once done. A changed cart syncs as before; checkout skips the
pictures for it as it already did in memory. Covered by
`UnknownPicturesCorner.test.ts`, `holdSnapshot.test.ts`,
`homeUnknownSession.test.ts` and `homeHoldRestore.test.ts`.

## 2026-11-13 · A sale put on hold came back without central's price or its unknown-item pictures

**Symptom.** Putting a sale on hold and bringing it back lost what had been
set on it: a price or discount central set from its live cart went back to
the list price, and an unknown item's pictures were gone, so the phone had to
take them again.

**Cause.** The hold saved the cart's lines but not the sale itself. Central's
overrides belong to one sale's ref (`saleRef`) and live only in the till's
memory. Holding started a new sale with a new ref, which dropped them, and the
restored sale got yet another new ref, so the screen took central's marks off
its lines. The unknown-item picture session (`unknownClientRef`) wasn't held
either, so a new session with no pictures was opened. A sale's lines were also
re-added one by one through `addItem` instead of put back as held. And
central's mark on a line (`remote`) was compared as a JSON string, so after
the backend reordered its keys the same override looked like a change.

**Fix.** The hold snapshot keeps the sale's ref and picture session
(`lib/holdSnapshot.ts` `buildHoldSnapshot`, `heldCart`). `HoldInvoice`
stores central's overrides of that sale with the hold, and the new
`ResumeHoldInvoice` puts them back in force and takes the hold off the list
(`invoice_service.go`, `live_cart.go` `overridesFor`/`resume`). `home.vue`
`onRestoreHold` puts every line back as held, restores the ref and session,
then resumes the hold. `InvoiceItems.vue` compares central's mark field by
field (`sameRemote`). Tests: `hold_resume_test.go` (the whole sale, other
sales' overrides, 300 random holds resumed in any order at the same total, a
golden for the screen), `holdSnapshot.test.ts` (1,000 random carts, one cent
off caught, the golden), `InvoiceItems.holdRestore.test.ts`,
`homeHoldRestore.test.ts`.

## 2026-11-13 · Screens said "Walk-in" for a sale with no client, the picker said "Anonymous"

**Symptom.** The checkout's client picker called a client-less sale
"Anonymous", but the invoices list, the invoice details and the Change Client
dialog said "Walk-in" or "Walk-in customer" (with phone 00000000) for the same
sale. Searching the list for "anonymous" found nothing.

**Cause.** Client-less sales are booked against a seeded pseudo-client stored
as "Walk-in" (phone `00000000`). The list and details showed that stored name
as is, and the frontend fell back to "Walk-in customer".

**Fix.** `clientDisplayName` (`clients.go`) names the walk-in client
"Anonymous" on every screen (`GetInvoiceDetails`, `listInvoicesPage`), and the
customer filter in `db/query/invoice.sql` matches "Anonymous". Rows and details
carry `clientIsWalkIn`, so the Change Client dialog shows plain "Anonymous".
Printed receipts still say "Walk-in": checkout and reprint both go through
`receiptCustomerName` / `receiptCustomerFromDetails`. Covered by
`anonymous_label_test.go`, `invoice_page_test.go` and
`InvoiceChangeDialog.test.ts`.

## 2026-11-13 · A tall blue bar down the sidebar when the visitor count changed

**Symptom.** Pressing the visitor counter's up or down button drew a blue bar over
the whole height of the sidebar, instead of a highlight on the changed digits.

**Cause.** The highlight bar and ring behind and over the digits are positioned
absolutely, against the counter's box (`.flip-number`). A colour edit removed that
box's `position: relative`, so they were placed against the whole sidebar and took
its height.

**Fix.** `FlipNumber.vue` has `position: relative` again; `FlipNumber.test.ts` ("the
box is the highlight's container") fails if it goes missing.

## 2026-11-13 · The visitor counter's flip animation never played

**Symptom.** Tapping the visitor counter's up/down buttons changed the number
with no movement, even after the animation was made to ignore the Settings
switch.

**Cause.** `styles/settings.scss` puts `animation: none !important` (and the
same for transitions) on every element, always, not only when animations are
off. The first fix only reset the duration, so the animation name stayed `none`.

**Fix.** `FlipNumber.vue` sets the whole animation (name, duration, delay,
timing, fill mode) with `!important`, which beats the rule on `*`. Checked in the
built CSS that the scoped keyframe names match. Component behaviour is covered
by `FlipNumber.test.ts`; happy-dom doesn't run CSS animations, so the animation
itself is checked by eye on a till.

## 2026-11-13 · A sale paid with LL change recorded a cent less than its total

**Symptom.** At Centro, SA/CT/2026/03167 was $41.56 but its payments came to
$41.55 ($40 and LL 1.55), so the cloud's day total ($649.99) was a cent above
what the till's shift said it collected ($607.98 + $42 on account). The shift
also showed LL 1,170,000 as $12.98, though at 90,000 that is $13.00.

**Cause.** The customer paid LL 200,000 and got LL 60,000 back, so the till kept
LL 140,000 (156¢). But each LL entry was turned into cents on its own (222¢ and
67¢) and the cents were added (`netPaymentsByAccount`), which gave 155¢. The
backend only ever got cents, so it couldn't add the LL itself.

**Fix.** The calculator sends each LL entry's LL (`amountUnits`), and checkout
and the payment quotes add an account's LL entries up in LL and convert once
(`settleCashEntryCents` in `tx_invoice.go`, `invoice_quote.go`). The calculator
counts paid the same way (`lib/cashPayments.ts`, `components/Calculator.vue`),
so it no longer asks "Confirm change amount" when exactly the right LL is given
back. Payments typed with their LL also snap to the LL grid from that LL, not
from its cents, which could land a note a step off under round down/up.
Sales already stored are not changed. Tests: `cash_payment_netting_test.go`
(this sale, edges, randomized netting, 360 randomized checkouts through quote
and checkout in every rounding mode, and the golden file
`lib/testdata/cash_payment_netting.json`), `lib/cashPayments.test.ts` (same
golden, randomized) and `components/Calculator.test.ts` (sale, exchange and
settlement mode).

## 2026-11-13 · "Round up" added a step to amounts that were already exact

**Symptom.** On a till set to round up, an amount that converted exactly still
went up a step: $100 came to LL 9,010,000 instead of 9,000,000, and LL 90,000
counted as $1.01. No till is known to use round up (the default is half up), so
this was found by a test, not on the shop floor.

**Cause.** `applyRoundingRemainder` (`money.go`), used by every currency
conversion, added one for round up whatever was left over, even nothing.
`roundRatio` and the calculator's own helpers already left exact amounts alone.

**Fix.** Round up adds one only when there is a remainder (`money.go`). Tests:
`money_test.go` (`TestRoundUpLeavesExactAmountsAlone`, and
`TestCurrencyRoundingModesRandomized` over 1,500 amounts in every mode).

## 2026-11-12 · The sync light flipped Updating, Waiting, Sending, Waiting…

**Symptom.** On a till with a big backlog to send (81,979 records) pulling a long
client catch-up, the nav rail's light kept flipping between Updating, Waiting and
Sending, a new word every few seconds.

**Cause.** The light held back only "Synced" for a moment after work stopped
(`shouldHoldBusy`); "Waiting" (records queued, nothing moving this instant) showed
at once, so it flashed in every gap between passes. The hold was also restarted by
any busy state, Waiting included.

**Fix.** Waiting is held like Synced, and only spinning work restarts the hold;
amber and red problems still show at once (`lib/linkStatus.ts`,
`components/SyncIndicator.vue`). Tests: `lib/linkStatus.test.ts` and
`components/SyncIndicator.test.ts` ("a big backlog reads Updating, Sending, not
Waiting in every gap").

## 2026-11-12 · In-place search lost the focus to the barcode field

**Symptom.** Typing a code in the in-place product search, the focus kept jumping
to the barcode field at the top, so the next keys went there instead of the
search.

**Cause.** The sale screen pulls the focus back to the barcode field whenever
nothing "blocks" it, and searching in place blocked it only through the shared
`dialogOpen` flag. Every dialog, menu and number pad on the screen writes that
flag, so one closing set it false mid-search and the barcode field took over.

**Fix.** Whether the barcode field may take the focus is decided in
`lib/barcodeFocus.ts`, and an open in-place search always blocks it, whatever
`dialogOpen` says (`pages/home.vue`, `hasBlockingUi`). Tapping the barcode field
still focuses it. Test: `lib/barcodeFocus.test.ts` ("searching in place keeps the
focus even after a dialog closes").

## 2026-11-12 · In-place search: the code grid still ran behind the keyboard

**Symptom.** Searching in place on the sale screen, the product grid's last rows
(and its "N products" line) sat behind the search keyboard, so they couldn't be
scrolled into view. The 2026-11-11 fixes for this didn't help on a real till.

**Cause.** The results' height comes from home.vue's `.home-search-results`
(`height: calc(100% - keyboard)`), but their root is ProductSearchResults'
`.product-list` (`height: 100%`). Scoped, that one weighs two classes, the same as
home.vue's rule, and the two are in different CSS chunks, so load order decided.
In the built app `.product-list` won and the list was the whole pane tall.

**Fix.** home.vue's rule is now `.home-page .home-right-pane .home-search-results`,
outweighing `.product-list[data-v]` whatever the order (`pages/home.vue`). Test:
`lib/searchResultsCss.test.ts` reads both stylesheets and checks the weights,
counting the scoped attribute.

## 2026-11-12 · The sync light's busy badge never moved on a till

**Symptom.** The new busy badge on the nav rail's sync light stood still on tills,
so "Updating" looked the same as a stuck state.

**Cause.** `styles/settings.scss` kills every animation with `!important`; only
the kit's spinners opt back in, and the badge's animations didn't.

**Fix.** The badge's breathe/drift/spin animations carry `!important` like the
spinners, since they mean "working" (`components/SyncIndicator.vue`); reduced
motion still stops them. `docs/dev/ui-components.md` lists it with the spinners.

## 2026-11-12 · Settings tabs past the edge of the screen couldn't be reached

**Symptom.** On a till whose screen is narrower than the Settings tab bar, the
last tabs ("Cash & shifts" and on) were cut off, and there was no way to scroll to
them.

**Cause.** The kit's `k-tabs` was `overflow: hidden`, so anything past its width
was clipped with no scroll.

**Fix.** `k-tabs` now holds its tabs in a track that scrolls sideways (swipe or
mouse wheel), shows edge arrows while there is more on that side, and brings the
chosen tab into view (`ui/KTabs.vue`, `ui/ui.css`, rules in `ui/tabsScroll.ts`).
Tests: `ui/tabsScroll.test.ts`, `ui/KTabs.test.ts` ("Settings tabs wider than the
screen can be scrolled to").

## 2026-11-12 · Setup screen showed the central API key in plain text

**Symptom.** On a new till's "Set up this branch" screen, the pasted central API
key and server address were readable by anyone looking at the screen.

**Cause.** Both were plain text fields.

**Fix.** The setup screen is now its own component (`components/BranchSetup.vue`)
with the rules in `lib/branchSetup.ts`: the key and the server address are masked
like passwords with an eye to check them, the code is upper-cased as it's typed,
and a line says whether the till will sync, run on its own, or is missing half of
the central pair. Tests: `lib/branchSetup.test.ts`, `components/BranchSetup.test.ts`
("the API key and server address are masked until the eye is tapped").

## 2026-11-12 · The sync light counted 100, 200, 300… and its ring meant nothing

**Symptom.** During a long pull the nav rail's sync light read "Updating ·
Clients · 200 …", then 300, 400 and on, cut off, with a thin ring around a tiny
icon that filled and emptied for no visible reason.

**Cause.** The rail showed the whole work line, including the running "N
changes" count; central never says how many rows are coming, so the number only
climbs. The ring's percentage was the pull's step (entity 3 of 21), not rows.

**Fix.** The rail now shows only the step's name while pulling ("Clients") and
"3 of 12" while sending; the full line stays in the tooltip and the dialog's
"Right now" row (`lib/linkStatus.ts`, `railLine`). Only sending has a real
percentage. The icon sits in a round badge in the state's colour that breathes
while busy and drifts down (Updating) or up (Sending) (`components/SyncIndicator.vue`).
Tests: `lib/linkStatus.test.ts` ("a long clients catch-up never shows a climbing
count"), `components/SyncIndicator.test.ts`.

## 2026-11-11 · Some notifications weren't grey like the rest

**Symptom.** Most notifications were the see-through grey, but some weren't: the
WhatsApp and cash-machine toasts were white, the clients page's was solid, the
clock warning was orange and the update banner blue, and sale errors red.

**Cause.** The grey look lived in a copy-pasted `.app-snackbar` rule on three
pages and in AttendanceToast; every other snackbar fell back to the base look or
painted its own background, and a `color` filled the whole background.

**Fix.** The grey is now the base `.k-snackbar__wrapper` in `ui/ui.css`, and a
`color` only tints the icons and the leading edge; the per-screen copies are gone
and a sale error reads in red on the same grey (`pages/home.vue`). Test:
`ui/snackbarLook.test.ts` (no screen may set a snackbar background again).

## 2026-11-11 · Checkout: "custom item discounts are disabled" on a discounted line

**Symptom.** With custom item discounts off, checking out a cart showed "custom
item discounts are disabled" and the sale didn't go through. It happened when a
line had a discount the cashier didn't type into the discount field: one central
set on the live cart, one from editing the price (discount mode), or a discount
turned off.

**Cause.** Before checkout, `flushChanges` saves every line's discount onto its
product (`UpdateProductDiscount`) when it differs from what the line started
with. It did this for all lines, not just ones whose discount field is editable,
and the backend refuses any save while the setting is off. With the setting on,
the same path silently made central's per-sale discount the product's own.

**Fix.** `persistDiscount` saves only a discount the cashier could type
(`discountEditable`) on a line whose discount isn't turned off; every other
discount stays with this sale (`components/InvoiceItems.vue`). Tests:
`components/InvoiceItems.discountSave.test.ts`.

## 2026-11-11 · Search results: the last rows can't be scrolled into view

**Symptom.** Searching in place (the product list over the sale screen), the
list scrolled to its end but the last row of cards stayed half under the search
bar at the bottom.

**Cause.** The results box (`.home-search-results`) is positioned with `top: 0;
bottom: <keyboard height>`, but the list inside it sets `height: 100%`, and an
explicit height beats `bottom`. So the list was as tall as the whole pane and its
last rows were behind the keyboard, past the end of the scroll. (The first fix
for this, measuring the inset from the real positions, didn't touch that; it is
kept, since it is still the right number.)

**Fix.** `.home-search-results` now gives its height outright:
`calc(100% - var(--home-search-keyboard-height))` (`pages/home.vue`). Tests:
`lib/searchInset.test.ts`.

## 2026-11-11 · Unknown-item QR forgotten after leaving the sale screen

**Symptom.** With an unknown item in the cart and its pictures already taken,
going to another page and back showed a new QR code with "0 of 1 pictured".

**Cause.** The pictures session's ref lived only in memory on the sale
screen, so coming back opened a brand-new session while the draft cart (and
its unknown item) was restored.

**Fix.** The ref now rides in the cart draft (`unknownClientRef` in
`pages/home.vue`), is saved when it changes and restored with the cart; a
finished or cleared sale still forgets it. Test:
`pages/homeUnknownSession.test.ts`.

## 2026-11-10 · The calculator showed the total twice ("$30.00" over "$30")

**Symptom.** On a sale of exactly $30 the calculator's total card read
"$30.00" with "$30" right under it, the same amount twice.

**Cause.** The line under the total is the cash split: whole dollars plus the
rest in LBP ("$30 + LL 45,000"). With nothing left over the LBP half is
dropped, leaving only "$30", which repeats the total above it.

**Fix.** The split line is hidden when it is a single amount in the same
currency as the total shown (`splitRepeatsTotal`, `lib/totalSplit.ts`;
`Calculator.vue` now says which currency the lone half is in, and
`calculator/CalculatorStatus.vue` uses it). It still shows with two halves,
or in the other currency (a lone "LL 450,000" under a USD total, or "$30"
when the total is flipped to LBP). Tests: `lib/totalSplit.test.ts` and
`components/calculator/CalculatorStatus.test.ts`.

## 2026-11-07 · An exchange called a free item's credit "unused" before anything was bought

**Symptom.** With every item of a deal sale returned and nothing bought yet,
the summary under the cart said "Unused free item credit (Buy 1 Get 1): $9.00"
next to "Add $41.00 more in new items", as if the credit were already lost.

**Cause.** The summary showed the deal's forfeited credit whenever there was
any. While the new items don't cover the returned ones, none of it is lost
yet: it is used as soon as new items are added.

**Fix.** The "unused" note shows only once the exchange asks for nothing
more (`exchangeSummaryRows`, `lib/exchangeQuote.ts`). Test: "says what is
missing, and not that a free item's credit is lost, while more is needed" in
`lib/exchangeQuote.test.ts`.

## 2026-11-07 · An exchange asked for more than its lines were short of

**Symptom.** Returning a whole Buy 1 Get 1 sale except one kept free unit
showed the lines as $0, −$15 and −$26 (−$41) but asked "Add $44.00 more in new
items". The free item said "no credit".

**Cause.** What the replacements must cover was what was paid for the returned
units ($44). It left out the $3 the deal charged back, which the lines already
take off. The free unit's note only showed the swap credit used, which is $0
until something is bought.

**Fix.** The replacements must now cover what was paid less what was charged
back: exactly the credit the lines show, so "add $X more" is always what the
lines are short of (`deal_exchange.go`). The quote also sends each free unit's
allowance, and its note reads "Free item · up to $9.00 off new items"
(`exchange_quote_lines.go`, `lib/exchangeQuote.ts`). The backend and the
screen both check the new rules: a shortfall equals the lines' shortfall, a
quote that asks for nothing more is never a refund, and swap credit never
exceeds its allowance. Tests: `TestExchangeQuoteShortfallIsTheLinesShortfall`,
`TestExchangeQuoteFreeUnitAllowance`, the random-exchange test, and
`lib/exchangeQuote.test.ts`.

## 2026-11-07 · The exchange screen's lines didn't add up to its total

**Symptom.** An exchange of a $30 unknown item for a returned $12 Lady Winter
Vizon showed the lines as $30 and −$12, but the total as $24.33, with nothing
on screen to explain the other $6.33.

**Cause.** The cart showed every returned line at its shelf price. Checkout
credits what was paid for it, less any deal saving charged back when the
return breaks the deal (`deal_exchange.go`). The quote only sent the total,
so the screen couldn't show either. The quote and checkout also worked the
total out in two copies of the same code.

**Fix.** `QuoteExchangeTotal` now returns each cart line's own amount (paid,
swap credit, charged back) and a breakdown with net, tax and rounding
(`exchange_quote_lines.go`), and refuses one that doesn't add up. The quote and
checkout share `computeExchangeTotals`. The cart shows each line's amount,
with a note under a returned line explaining its credit, and a summary under
the cart that adds up to "To pay" (`InvoiceItems.vue`, `ExchangeSummary.vue`,
`lib/exchangeQuote.ts`). Tests: `exchange_quote_lines_test.go` (including 1,200
random exchanges, each quoted and checked out), `TestExchangeQuoteGolden`,
`lib/exchangeQuote.test.ts`, `ExchangeSummary.test.ts`.

## 2026-11-07 · Change Salesperson showed the salesperson's number, not their name

**Symptom.** On the invoice list, Change Salesperson opened with a number (the
salesperson's id) in the field instead of their name; for some invoices it never
turned into a name.

**Cause.** The field names its value from the options list, and the list was
empty until `ListSalespersons` answered, so it fell back to the bare id. A
salesperson the list leaves out (attendance-only staff, a till-only leftover once
Central manages the roster) stayed a number for good.

**Fix.** The dialog is now `frontend/src/components/InvoiceChangeDialog.vue`. It
names the invoice's own salesperson from the list row at once, keeps them on offer
even when the roster leaves them out ("Former salesperson" if the name is gone),
and opens with the roster as last loaded (`frontend/src/lib/invoiceEditOptions.ts`).
Tests: `frontend/src/components/InvoiceChangeDialog.test.ts` ("Change Salesperson").

## 2026-11-07 · A remote return of a deal product refused a quantity the sale had

**Symptom.** From central, returning 3 units of a product sold on a deal as 2 paid
and 1 free failed with "requested quantity 3 ... exceeds the original line
quantity 2", and asking for the paid line after the free one failed the same way.

**Cause.** `executeRemoteReturnInvoiceCommand` still assumed a product sits on
one line of a sale (true before `000061_invoice_products_surrogate_key`). It
matched every requested item to the product's first line and capped it there.

**Fix.** Each requested item is spread over all of its product's lines, at the
unit price central now sends with it, and never past what they hold between them
(`commands.go`). Test: `TestExecuteRemoteReturnInvoiceCommand_DealLinesOfOneProduct`.

## 2026-11-07 · Returning a buy-1-get-1 pair failed with "item has already been returned"

**Symptom.** Returning both shoes of a Buy 1 Get 1 sale (remotely from central, or
at the till) failed with "checkout return: item has already been returned",
though nothing had been returned.

**Cause.** A deal sale stores alike units as two lines, one paid and one free.
The return request merges alike items into one quantity of 2, and the check
wanted a single sold line holding all 2, so it found none.

**Fix.** A returned quantity is now taken from as many sold lines as it needs,
the free one first (`exchange_validation.go`, `validateAndPriceExchange`). Test:
`TestDealRefundOfAlikeUnitsSpansThePaidAndFreeLines`.

## 2026-11-06 · Spaces in the scan field flashed "not found" or missed the product

**Symptom.** Pressing Enter on a field holding only spaces cleared it and
flashed the red "not found" feedback. A code or barcode with a stray space
inside ("AB 123") found nothing.

**Cause.** The empty check in the scan handler ran before trimming, and the
lookup only trimmed the ends of the value.

**Fix.** `frontend/src/pages/home.vue` trims first and ignores a blank entry.
`products.go` (`FindProductsForScan`, `lookupForScan`) retries without inner
whitespace when the value as typed matches nothing. Covered by
`TestFindProductsForScan` in `products_test.go`.

## 2026-11-06 · Long Arabic event names lost their beginning, not their end

**Symptom.** On the dashboard's "Coming up" card, a long Arabic event name was
cut with "..." on its left, hiding the start of the name ("...مام علي").

**Cause.** The name sat in a left-to-right box, so the Arabic text was laid out
right-to-left from the box's left edge and the clipped edge was its start.

**Fix.** `dir="auto"` on the name in `frontend/src/components/shifts/EventsCard.vue`
and on the calendar cells in `frontend/src/pages/events.vue`: Arabic names now run
right-to-left and the ellipsis comes at their end. No automated test (visual).

## 2026-11-06 · A turned-off deal chip was much wider than the live one

**Symptom.** On a cart line, turning off a "B1G1 else 30%" deal made its chip
far wider than the chip had been while the deal was on.

**Cause.** The live chip splits the label into two lines ("B1G1" / "else 30%"),
but the "off" chip printed the whole label struck through on one line.

**Fix.** `frontend/src/components/InvoiceItems.vue`: the off chip now uses the
same split (`offDealParts`): short name struck through, then "else 30% · off".

## 2026-11-05 · Shutting down showed "You're about to be signed out"

**Symptom.** After closing a shift and choosing "Yes, shut down", Windows put up
a "You're about to be signed out" notice over the till before turning off.

**Cause.** The till ran `shutdown.exe /s /t 3`, giving itself three seconds to
close cleanly; any delay above 0 makes Windows show that notice.

**Fix.** A hidden helper waits the two seconds instead and then runs
`shutdown /t 0`, which shows nothing (`startPowerCommand` in `kiosk_windows.go`).
Windows-only, so no automated test: try it on a till.

## 2026-11-05 · Payment icons sat right against their names

**Symptom.** On the Shifts page's income card the wallet icon touched "Cash $$"
and "Cash LL", with no space between them. Every list row starting with a round
icon did the same.

**Cause.** When the till's own k-* kit replaced Vuetify, list rows kept a gap
after a plain icon but not after an avatar (the round icon); Vuetify had given
it 16px.

**Fix.** `.k-list-item__prepend > .k-avatar` gets a 16px gap again
(`frontend/src/ui/ui.css`). A row that sets its own gap (attendance) keeps it.

## 2026-11-05 · Rounded dialogs showed a grey square around them

**Symptom.** Dialogs with rounded corners (devices, options) had a grey square
edge around them, so they didn't look rounded.

**Cause.** The dialog's outer box drew the shadow with 4px corners, while the
card inside was rounded far more (`rounded="xl"`); the square shadow showed at
the corners.

**Fix.** The shadow moved from the outer box to what it holds, so it follows the
card's own corners (`frontend/src/ui/ui.css`).

## 2026-11-06 · The updating screen's spinner was an empty ring

**Symptom.** "Updating GB Cloud" showed a bare spinning ring, without the update
icon meant to sit in it. The ring on the Conversion page lost its percentage
the same way.

**Cause.** The till's own spinner (`KProgressCircular`, from the move off
Vuetify) had no slot, so whatever was put inside it was dropped.

**Fix.** It shows its content centred in the ring (`frontend/src/ui/KProgressCircular.vue`,
`ui.css`), and the update icon pulses slowly (`AppUpdateBanner.vue`). Checked by
rendering the updating screen.

## 2026-11-05 · Lebanese numbers starting with 0 showed wrong on the client forms

**Symptom.** 03 927 807 showed as (39) 278-07 on New Client, and on editing a
client. Landlines such as 01 did the same.

**Cause.** The forms cut +961 off the stored number and showed what was left. +961
drops the leading 0, so the formatter split 3927807 in the wrong place. Only the
display was wrong: the number saved correctly.

**Fix.** `localLebanesePhone` puts the 0 back (`frontend/src/lib/phone.ts`, used by
`ClientDialog.vue` and `ClientEditDialog.vue`); covered by `phone.test.ts`.

## 2026-11-05 · Tapping a line's deal chip could open the line's details

**Symptom.** The deal chip sat inside the block that opens a line's details, so
the block lit up with it, and a tap on the chip could open the details too.

**Cause.** The chips were nested inside the details button.

**Fix.** The chips sit beside it (`frontend/src/components/InvoiceItems.vue`).

## 2026-11-05 · AnyDesk's minimized bar showed on top of the till in kiosk mode

**Symptom.** With AnyDesk's session window minimized, its little title bar stayed
in the bottom-left corner, over the till's menu.

**Cause.** Asking Windows not to draw minimized windows (`hideMinimizedWindows`)
didn't cover it.

**Fix.** While kiosk mode is on, a minimized AnyDesk window is hidden, and comes
back when kiosk mode ends (`kiosk_windows.go`). Not yet tried on Windows.

## 2026-11-05 · Changing one row of a list rewrote the whole list on the till

**Symptom.** Adding a rule that changed one product's discount made the till apply
the whole list again, slowly.

**Cause.** A list arrives whole, and the till cleared and refilled it, moving the
pricing version once per row.

**Fix.** Only the rows that differ are written (`sync_pull_lists.go`). Test:
`TestApplySyncedDiscountListTouchesOnlyWhatChanged`.

## 2026-11-05 · Unknown items stayed on Buy 2 Get 1 after a branch changed deal

**Symptom.** With Centro on Buy 1 Get 1, unknown items still made sets of three
among themselves, and their picker still said "B2G1".

**Cause.** The deal they join only looked for a "buy 2 get 1", and the till keeps
deals after their list has gone, so it kept finding the old one. The picker's text
was fixed.

**Fix.** They join the free-units deal the most products are on in the lists in
force, and the picker names it (`unknown_item_deal.go`, `frontend/src/lib/deals.ts`).
Tests: `TestPickUnknownItemDeal`, `TestUnknownItemFollowsTheBranchToANewDeal`.

## 2026-11-05 · A branch moved to another list never got it

**Symptom.** Centro was moved to a new discount list in central, but the till kept
selling on the old one, with no error on screen.

**Cause.** A list central switches off was deleted here. Once it has sales the delete
fails, because `invoice_products` points at it. That rolled back the whole pull, so
the new list was lost too and the cursor never moved.

**Fix.** The list's row stays, switched off and emptied (`sync_pull_lists.go`).
Tests: `TestApplySyncedPriceListEmptiesOnDeactivation`,
`TestUnknownItemFollowsTheBranchToANewDeal`.

## 2026-11-01 · The backspace key on the keypads showed a tiny icon

**Symptom.** The backspace key on the number pad, login PIN pad, return/exchange
pad, on-screen keyboard and phone pad showed a very small ⌫ symbol, hard to see
on a touch screen.

**Cause.** The key's label was the ⌫ text character, so its size depended on
whichever system font supplied the glyph, which draws it small.

**Fix.** All five keys use `mdi-backspace-outline` (already registered in
`lib/icons.ts`) at 20px: `NumberPadMenu.vue`, `LoginForm.vue`,
`ReturnInvoiceMenu.vue`, `InlineKeyboard.vue` and `PhonePad.vue`. No test
covers it (it is a drawing change); the frontend build and tests pass.

## 2026-10-31 · Invoices, Expenses and Loans stopped loading more rows on scroll

**Symptom.** Since the move off Vuetify, scrolling to the bottom of the
Invoices list (and of Expenses and Loans) no longer loaded older rows: the
list stopped at its first page.

**Cause.** The scroll handlers only reacted to scrolling of an element with
Vuetify's table class, `v-table__wrapper`. The new `k-data-table` scrolls a
`k-table__wrapper` instead, so the check never matched and the next page was
never asked for.

**Fix.** Both handlers look for `k-table__wrapper`:
`frontend/src/pages/invoices-list.vue` and
`frontend/src/composables/useInfiniteList.ts` (Expenses, Loans). No other
script or style still refers to a Vuetify class. No automated test: the
frontend has no DOM test setup.

## 2026-10-31 · Branch picker on the login screen shrank to its text

**Symptom.** Since the move off Vuetify, the branch picker above the PIN pad
was only as wide as the branch name, not the 280px it had before.

**Cause.** `KSelect` (and `KAutocomplete`) had two top-level elements: the
field and its dropdown menu. Vue only puts a page's scoped-style marker on a
component with a single root, so the page's `.pin-branch-select { width:
280px }` never matched. Any page's scoped class on a `k-select` or
`k-autocomplete` was ignored the same way.

**Fix.** The menu now sits inside the field (it teleports to the body
anyway, leaving only a hidden marker), so both components have one root and
scoped classes on them apply again. `frontend/src/ui/KSelect.vue`,
`frontend/src/ui/KAutocomplete.vue`. No automated test: the frontend has no
DOM test setup (no `@vue/test-utils`/jsdom).

## 2026-10-31 · Country names in the phone dialog drawn in the flag's colours

**Symptom.** In the client phone dialog (macOS window), the country names
next to the flags were coloured like the flag (green for Iraq, red for
Palestine) and invisible when the flag's colour was white (France, Indonesia,
Saudi Arabia, Switzerland). The selected country in the field at the top was
nearly invisible too. Windows tills were not affected.

**Cause.** WebKit (the macOS webview) lets the colour of a colour-font flag
glyph (the bundled Twemoji flags) leak into the text drawn after it in the
same layer. Hiding the flags, or giving the text another font, made no
difference; isolating the flag's painting did.

**Fix.** `.country-flag` is `contain: paint`, so the flag is painted on its
own and its colour can't carry over (`components/ClientDialog.vue`). Checked
by rendering the dialog in WebKit before and after; there is no automated
test for this.

## 2026-10-31 · Keyboard and scanner typed Windows shortcuts after AnyDesk

**Symptom.** After connecting to a till with AnyDesk from a Mac, the till's
keyboard and scanner stopped working on the whole computer: typing 1 did
Win+1 (opened the first taskbar program), and a scan fired a string of
shortcuts. It lasted after AnyDesk disconnected, until someone pressed the
Windows key on the till. Turning off AnyDesk's "Transmit keyboard
shortcuts" didn't stop it.

**Cause.** AnyDesk sends the Mac's ⌘ as the Windows key. When the Mac keeps
a key's release to itself (⌘+Tab away from the AnyDesk window), the till
hears Win go down but never up, so Windows holds it until a real Win press.
Not kashi-pos's doing, but only the till can notice it.

**Fix.** The device listener, which already sees every key with the device
it came from, tracks which modifiers a keyboard or scanner on the till is
holding. Every second it checks the ones Windows holds, and lets go of any
(Win, Ctrl, Alt, Shift) held by nothing on the till for 3 seconds
(`stuck_keys.go`, `devices_windows.go`). The kiosk keyboard hook lets that
release through (`kiosk_windows.go`). Tests: `TestModifierWatch*` in
`stuck_keys_test.go`.

## 2026-10-30 · Punches made while the till was off could be missed

**Symptom.** An employee's attendance in central had almost only arrival
punches (Ahmad Robaie at Centro: one punch a day all October), while
colleagues on the same device had their exits too.

**Cause.** After a punch the device pings the till, which then asked the
device for that day's punches only, and nothing pulled when the till
started. A punch made while the till was off (leaving after closing) was
never asked for again if the device honours the dates. Not confirmed on the
device itself; the fix is safe either way.

**Fix.** Every pull asks for the past 7 days (already imported punches are
skipped as before) and the till pulls once when it starts
(`attendance.go`, `attendance_push_server.go`). Test:
`TestSyncAttendanceAsksForThePastWeek`.

## 2026-10-30 · In-place product search squeezed the cart to a sliver

**Symptom.** With the sale screen's in-place product search open, the cart
showed only the top of its first line (the name, no code, one price), as
if something hid the rest.

**Cause.** The search keyboard was meant to lie over the bottom of the
screen (`position: absolute` in `home.vue`), but its own component style
(`position: relative` on `.product-search-keyboard`, scoped, so more
specific) won. It stayed in the page's flow and took its height from the
panes above; the cart, the only part that shrinks, was left about 20px.

**Fix.** `home.vue`'s rule is now `.home-page .home-search-keyboard`, which
outranks the component's, so the keyboard lies over the screen and the
cart keeps its full height behind it. Checked in Chrome on the sale screen
by measuring the cart with the search open and closed.

## 2026-10-30 · Product search: tapping beside the field lost its focus

**Symptom.** In the products search dialog, a tap anywhere outside the
search field (beside the keyboard, on the results count, an empty spot)
took the focus off the field, and with it the caret.

**Cause.** Pressing on any part of the dialog is a mousedown, and the
browser moves the focus away from the field on mousedown. Only the
keyboard's keys guarded against it.

**Fix.** `ProductSearchDialog.vue`'s card cancels the mousedown
(`keepSearchFocus`) everywhere but the field itself and the results'
scrollbar, so the field keeps its focus, caret and selection; taps and
clicks still work. Checked by touch and mouse in Chrome.

## 2026-10-30 · Product search: no way to edit the middle of a search by touch

**Symptom.** In the products search dialog, tapping inside the search text
didn't put the caret there (a finger drag only scrolled the text), nothing
could be selected, and the on-screen keys always typed and deleted at the
end, wherever the caret was.

**Cause.** `InlineKeyboard` only appended to or chopped the end of its
value, and pressing a key took the focus off the field, losing its caret.
WebView2's own touch handling of a one-line input doesn't place a caret
or select on a drag.

**Fix.** `InlineKeyboard.vue` takes the field (`input` prop) and types,
deletes and replaces at its caret or selection, keeps it focused, and adds
caret ◀ ▶ and select-all keys. `composables/useTouchSelection.ts` takes
touch over in the search field: tap places the caret, drag selects, double
tap selects all. Its field is `inputmode="none"` so Windows' own touch
keyboard stays away. Tests: `lib/caret.test.ts`; checked by touch in
Chrome.

## 2026-10-30 · Country flags show as letters in the phone dialog on Windows

**Symptom.** On a Windows till, the client phone dialog's country cards and
country picker showed two letters ("LB") instead of the flag emoji again.

**Cause.** The bundled flag font was only registered when
`country-flag-emoji-polyfill`'s canvas check said so: a smiley had to draw
in colour *and* a flag had to fail. Where the till's WebView2 can't draw
colour emoji on a canvas (no colour emoji font, or software rendering),
the check failed, the font was never registered, and Windows fell back to
the letters.

**Fix.** `frontend/src/styles/typography.scss` declares the bundled
Twemoji Country Flags `@font-face` itself, always, limited to the flag
characters; `frontend/src/main.ts` only preloads it. The polyfill package
is removed. macOS now shows the same Twemoji flags as Windows. No
automated test: the frontend tests have no DOM; checked the built CSS.

## 2026-10-30 · "Saved info" popup over the till's fields

**Symptom.** Tapping a field (the cart's quantity box, say) opened a
Windows "Saved info" popup listing old values like "0" on top of the cart.

**Cause.** WebView2, which the till runs in, remembers what was typed into
each field and offers it back. No field asked it not to, and Wails has no
option to turn WebView2's autofill off.

**Fix.** `frontend/src/lib/noAutofill.ts`, called from `main.ts`, marks
every input and textarea `autocomplete="off"`, including ones added later
(dialogs, menus), through a MutationObserver. No automated test: the
frontend tests have no DOM; checked with the build.

## 2026-10-30 · make bump tagged releases that couldn't be published

**Symptom.** `make bump; make publish-all-force` run twice made v1.1.66,
v1.1.67 and v1.1.68, and each publish failed to build, so none shipped.

**Cause.** `make bump` tagged whatever was committed, with no checks, while
`make publish` builds what's on disk, uncommitted work included. Work in
progress that didn't compile yet was in the tree, and a second run bumped
again with nothing new.

**Fix.** `make bump` now refuses, tagging nothing, when there are
uncommitted changes, when nothing was committed since the last release, or
when `go build` fails (`Makefile`). The three unpublished tags were removed.

## 2026-10-30 · Mixed carts got no free item on B2G1

**Symptom.** 1 Kids Boy Jeans (BOC5…) + 2 Kids Girl Jeans (CA…) at $15 on
"Buy 2 get 1 free" came to $33 with nothing free: the boy's at 20% off, the
girl's at 30%.

**Cause.** The outlet codes (CA, EOC5, EF6) were to get 30% on units left
outside a set and everything else 20%, and a deal has one fallback percent,
so they were put on two deals. The till pools units per deal, so the two
kinds never made a set together.

**Fix.** One deal again, with each list row able to carry its own fallback
(`deal_fallback_percent`, central 000216, till 000133). The till pools every
unit on the deal and gives a unit left outside a set its row's fallback
(`unitDiscounts` and `applyDeals` in `deals.go`). Sold lines keep the
fallback they were sold with, so an exchange judges them by it
(`deal_exchange.go`). A till on an older build ignores the new field and
gives the deal's own 20%; it never stacks a discount on the deal. Tests:
`TestDealPoolsUnitsWithTheirOwnFallback`, `TestDealTermsIsRewardUnit`.

## 2026-10-30 · Salespersons shared colours on the picker

**Symptom.** Three salespersons were orange and two pink on the till's
salesperson picker.

**Cause.** central picked each new salesperson's colour at random from 12.
The till shows the colour central sets.

**Fix.** In central (its `docs/FIXED_BUGS.md`): a new salesperson gets the
colour least used in the branch, and the existing duplicates were reassigned.
Nothing changed on the till.

## 2026-10-30 · Payment amount showed "NaN"

**Symptom.** The amount box above the keypad showed "NaN" instead of a
number.

**Cause.** Pressing "." with nothing typed made the entry ".", and the box
showed `Number(entry)`, which is NaN for ".". The same display also dropped
what was being typed after the point ("1.50" showed as "1.5", "12." as "12").

**Fix.** A point typed first starts the entry as "0.", and the box shows the
entry as typed with thousands grouped (`displayValue` and `appendDigit` in
`frontend/src/components/Calculator.vue`).

## 2026-10-30 · Summer/Winter picker said "No discount" on every option

**Symptom.** Scanning a product sold as Summer or Winter showed a
"No discount" chip on each option, which read as if the item had no deal
either, even when it was on B2G1.

**Cause.** The picker showed a chip for every option, "No discount" when
the option had no percent of its own.

**Fix.** The chip shows only when the option has a discount
(`frontend/src/pages/home.vue`).

## 2026-10-30 · Cart showed the wrong price on deal lines split by sale option

**Symptom.** The same product in the cart twice, once as Summer and once as
Winter, on a B2G1 deal: 1 Summer + 3 Winter Kids Girl Jeans at $15 showed
$0 and $25.5, and both chips said "1 free". The right figures are $0 (the
free unit) and $40.5 (two at $15, one at 30% off). The total charged was
always right ($40.50); only the per-line figures were wrong.

**Cause.** The cart takes each line's share of a deal from the till's quote
and matched quote lines to cart lines by barcode alone. Two cart lines of
one product with different sale options share a barcode, so each picked up
the deal's whole discount ($15 free + $4.50 leftover 30%) and took it off
its own price.

**Fix.** Quote lines now carry the sale option the cart sent
(`LineQuote.SaleOption`, kept even when the option no longer counts), and the
cart matches on barcode + sale option (`dealLineKey` in
`frontend/src/lib/deals.ts`). Tests: `TestDealQuoteLinesNameTheirSaleOption`,
`frontend/src/lib/deals.test.ts`.

## 2026-10-30 · Cart line delete button highlight too wide

**Symptom.** Hovering or pressing the trash icon on a cart line showed a wide
pill-shaped highlight that spilled out of its column.

**Cause.** It was a plain text `v-btn`, whose minimum width (about 50px) is
wider than the 36px column it sits in.

**Fix.** It is now an icon button of 32px (`InvoiceItems.vue`), so the
highlight is a circle that fits.
