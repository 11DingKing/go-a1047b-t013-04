package booking

import (
	"testing"
	"time"

	"arcticexpress/internal/domain"
)

// confirmedBooking drives a battery booking all the way to the confirmed state.
func (e *testEnv) confirmedBooking(t *testing.T, v *domain.Voyage, sl *domain.StorageLocation, owner, container, bl string) *domain.Booking {
	t.Helper()
	b := e.fullDGFlow(t, v, sl, owner, container)
	if _, _, err := e.booking.PayDeposit(b.ID, 5000, "DEP-"+container); err != nil {
		t.Fatalf("pay deposit %s: %v", container, err)
	}
	if _, err := e.booking.BindBill(b.ID, bl, "CONS-"+container); err != nil {
		t.Fatalf("bind bill %s: %v", container, err)
	}
	if _, err := e.booking.CustomsRelease(b.ID); err != nil {
		t.Fatalf("customs release %s: %v", container, err)
	}
	got, err := e.booking.Confirm(b.ID)
	if err != nil {
		t.Fatalf("confirm %s: %v", container, err)
	}
	if got.State != domain.StateConfirmed {
		t.Fatalf("%s state = %s, want confirmed", container, got.State)
	}
	return got
}

// TestRejectedCancelLeavesConfirmedBookingIntact asserts that a cancellation
// the system refuses does not release any of the booking's resources.
func TestRejectedCancelLeavesConfirmedBookingIntact(t *testing.T) {
	e := newTestEnv(t)
	v := e.seedVoyage(t, 2, 2)
	sl := e.seedStorage(t, 2)
	b := e.confirmedBooking(t, v, sl, "OWNER-1", "CNTR-1", "BL-1")

	before, _ := e.voyage.Capacity(v.ID)
	if before.AvailableDG != 1 {
		t.Fatalf("available DG before = %d, want 1", before.AvailableDG)
	}

	if _, err := e.booking.Cancel(b.ID, "late cancellation attempt"); err == nil {
		t.Fatal("cancelling a confirmed booking must be refused")
	}

	got, _ := e.booking.Get(b.ID)
	if got.State != domain.StateConfirmed {
		t.Fatalf("state = %s, want confirmed after the refused cancellation", got.State)
	}
	after, _ := e.voyage.Capacity(v.ID)
	if after.AvailableDG != before.AvailableDG {
		t.Fatalf("available DG = %d, want %d – the confirmed slot must not be released",
			after.AvailableDG, before.AvailableDG)
	}
	slGot, _ := e.storage.Get(sl.ID)
	if slGot.UsedSlots() != 1 {
		t.Fatalf("storage used = %d, want 1 – the DG slot must stay occupied", slGot.UsedSlots())
	}
	dep, err := e.payment.GetByBooking(b.ID)
	if err != nil {
		t.Fatalf("get deposit: %v", err)
	}
	if dep.Status != domain.DepositConfirmed {
		t.Fatalf("deposit status = %s, want confirmed – no refund should have been issued", dep.Status)
	}
	if !got.StorageLocked {
		t.Fatal("storage_locked must stay true after the refused cancellation")
	}
}

// TestRejectedCancelDoesNotPromoteWaitlist asserts a refused cancellation does
// not hand the slot to a queued booking.
func TestRejectedCancelDoesNotPromoteWaitlist(t *testing.T) {
	e := newTestEnv(t)
	v := e.seedVoyage(t, 1, 1)
	sl := e.seedStorage(t, 4)
	confirmed := e.confirmedBooking(t, v, sl, "OWNER-1", "CNTR-1", "BL-1")

	queued := e.fullDGFlow(t, v, sl, "OWNER-2", "CNTR-2")
	gotQueued, _ := e.booking.Get(queued.ID)
	if gotQueued.State != domain.StateWaitlisted {
		t.Fatalf("second booking state = %s, want waitlisted", gotQueued.State)
	}

	if _, err := e.booking.Cancel(confirmed.ID, "late cancellation attempt"); err == nil {
		t.Fatal("cancelling a confirmed booking must be refused")
	}

	stillQueued, _ := e.booking.Get(queued.ID)
	if stillQueued.State != domain.StateWaitlisted {
		t.Fatalf("queued booking state = %s, want waitlisted – no promotion should happen", stillQueued.State)
	}
	report, _ := e.voyage.Capacity(v.ID)
	if report.WaitlistLength != 1 {
		t.Fatalf("waitlist length = %d, want 1", report.WaitlistLength)
	}
	if report.AvailableDG != 0 {
		t.Fatalf("available DG = %d, want 0", report.AvailableDG)
	}
}

// TestRefusedCancelIsRepeatable asserts repeating the refused call keeps the
// state stable rather than eroding it further.
func TestRefusedCancelIsRepeatable(t *testing.T) {
	e := newTestEnv(t)
	v := e.seedVoyage(t, 2, 2)
	sl := e.seedStorage(t, 2)
	b := e.confirmedBooking(t, v, sl, "OWNER-1", "CNTR-1", "BL-1")

	for i := 0; i < 3; i++ {
		if _, err := e.booking.Cancel(b.ID, "attempt"); err == nil {
			t.Fatalf("attempt %d: cancelling a confirmed booking must be refused", i+1)
		}
	}
	report, _ := e.voyage.Capacity(v.ID)
	if report.AvailableDG != 1 {
		t.Fatalf("available DG = %d, want 1", report.AvailableDG)
	}
	dep, _ := e.payment.GetByBooking(b.ID)
	if dep.Status != domain.DepositConfirmed {
		t.Fatalf("deposit status = %s, want confirmed", dep.Status)
	}
}

// TestRejectedPortChangeLeavesDestinationIntact asserts a refused destination
// change leaves the booking untouched.
func TestRejectedPortChangeLeavesDestinationIntact(t *testing.T) {
	e := newTestEnv(t)
	v := e.seedVoyage(t, 2, 2)
	sl := e.seedStorage(t, 2)
	b := e.fullDGFlow(t, v, sl, "OWNER-1", "CNTR-1")

	// Inside the 72 h window the change must be refused.
	e.clock.t = v.DepartureAt.Add(-24 * time.Hour)
	if _, err := e.booking.ChangePort(b.ID, domain.PortGdynia); err == nil {
		t.Fatal("port change inside the window must be refused")
	}
	got, _ := e.booking.Get(b.ID)
	if got.Destination != domain.PortRotterdam {
		t.Fatalf("destination = %s, want Rotterdam after the refused change", got.Destination)
	}
	if got.Cargo.Destination != domain.PortRotterdam {
		t.Fatalf("cargo destination = %s, want Rotterdam", got.Cargo.Destination)
	}
}

// TestSuccessfulCancelStillRollsBack keeps the working cancellation path covered.
func TestSuccessfulCancelStillRollsBack(t *testing.T) {
	e := newTestEnv(t)
	v := e.seedVoyage(t, 2, 2)
	sl := e.seedStorage(t, 2)
	b := e.fullDGFlow(t, v, sl, "OWNER-1", "CNTR-1")
	if _, _, err := e.booking.PayDeposit(b.ID, 5000, "DEP-1"); err != nil {
		t.Fatalf("pay deposit: %v", err)
	}

	cancelled, err := e.booking.Cancel(b.ID, "owner cancelled")
	if err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if cancelled.State != domain.StateCancelled {
		t.Fatalf("state = %s, want cancelled", cancelled.State)
	}
	report, _ := e.voyage.Capacity(v.ID)
	if report.AvailableDG != 2 {
		t.Fatalf("available DG = %d, want 2", report.AvailableDG)
	}
	slGot, _ := e.storage.Get(sl.ID)
	if slGot.UsedSlots() != 0 {
		t.Fatalf("storage used = %d, want 0", slGot.UsedSlots())
	}
	dep, _ := e.payment.GetByBooking(b.ID)
	if dep.Status != domain.DepositRefunded {
		t.Fatalf("deposit status = %s, want refunded", dep.Status)
	}
}
