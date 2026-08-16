package quota_test

import (
	"errors"
	"testing"

	"tuili/internal/errs"
	"tuili/internal/quota"
	"tuili/internal/seed"
	"tuili/internal/store"
)

// newQuota builds a quota service on the demo data set, with nothing billed yet.
func newQuota(t *testing.T) (*quota.Service, *store.Store) {
	t.Helper()
	st := store.New(seed.Now())
	if err := seed.Load(st); err != nil {
		t.Fatalf("load the demo data set: %v", err)
	}
	return quota.New(st), st
}

// billed builds a quota service with what the books already show billed.
func billed(t *testing.T) (*quota.Service, *store.Store) {
	t.Helper()
	service, st := newQuota(t)
	service.LoadFromBooks()
	return service, st
}

func TestFreshServiceHasSpentNothing(t *testing.T) {
	service, _ := newQuota(t)

	for _, id := range []string{"T-001", "T-002", "T-003", seed.SmallTenantID} {
		if got := service.Spent(id); got != 0 {
			t.Errorf("%s has spent %d token(s) on a fresh service", id, got)
		}
		if got := service.Refused(id); got != 0 {
			t.Errorf("%s has been refused %d time(s) on a fresh service", id, got)
		}
	}
}

func TestLoadFromBooksAddsUpWhatWasServed(t *testing.T) {
	service, _ := billed(t)

	want := map[string]int{
		"T-001":            8896,
		"T-002":            3396,
		"T-003":            6432,
		seed.SmallTenantID: 1444,
	}
	for id, tokens := range want {
		if got := service.Spent(id); got != tokens {
			t.Errorf("%s has spent %d token(s), want %d", id, got, tokens)
		}
	}
	if got := service.Refused(seed.SmallTenantID); got != 1 {
		t.Errorf("%s has been refused %d time(s), want 1", seed.SmallTenantID, got)
	}
}

func TestChargeAddsUp(t *testing.T) {
	service, _ := newQuota(t)

	if err := service.Charge("T-001", 100); err != nil {
		t.Fatalf("charge 100: %v", err)
	}
	if err := service.Charge("T-001", 250); err != nil {
		t.Fatalf("charge 250: %v", err)
	}
	if got := service.Spent("T-001"); got != 350 {
		t.Errorf("T-001 has spent %d token(s), want 350", got)
	}
	if got := service.Spent("T-002"); got != 0 {
		t.Errorf("charging T-001 moved T-002 to %d token(s)", got)
	}
}

func TestCheckGuardsTheAllowance(t *testing.T) {
	service, st := newQuota(t)

	tenant, err := st.Tenant(seed.SmallTenantID)
	if err != nil {
		t.Fatalf("read %s: %v", seed.SmallTenantID, err)
	}

	// Right up to the allowance is fine.
	if err := service.Check(tenant.ID, tenant.TokenAllowance); err != nil {
		t.Errorf("the whole allowance was refused: %v", err)
	}
	// One over is not.
	if err := service.Check(tenant.ID, tenant.TokenAllowance+1); !errors.Is(err, errs.QuotaSpent) {
		t.Errorf("one token over the allowance reported %v", err)
	}

	// And once some has been spent, the room left shrinks.
	if err := service.Charge(tenant.ID, tenant.TokenAllowance-10); err != nil {
		t.Fatalf("charge nearly everything: %v", err)
	}
	if err := service.Check(tenant.ID, 10); err != nil {
		t.Errorf("the last ten token(s) were refused: %v", err)
	}
	if err := service.Check(tenant.ID, 11); !errors.Is(err, errs.QuotaSpent) {
		t.Errorf("eleven token(s) against ten left reported %v", err)
	}
}

func TestChargeBeyondTheAllowanceIsRefused(t *testing.T) {
	service, st := newQuota(t)

	tenant, err := st.Tenant(seed.SmallTenantID)
	if err != nil {
		t.Fatalf("read %s: %v", seed.SmallTenantID, err)
	}
	if err := service.Charge(tenant.ID, tenant.TokenAllowance+1); !errors.Is(err, errs.QuotaSpent) {
		t.Errorf("charging over the allowance reported %v", err)
	}
	if got := service.Spent(tenant.ID); got != 0 {
		t.Errorf("a refused charge still billed %d token(s)", got)
	}
}

func TestRefusals(t *testing.T) {
	service, _ := newQuota(t)

	if err := service.Check("T-999", 10); !errors.Is(err, errs.TenantNotFound) {
		t.Errorf("checking a tenant nobody signed up reported %v", err)
	}
	if err := service.Charge("T-999", 10); !errors.Is(err, errs.TenantNotFound) {
		t.Errorf("charging a tenant nobody signed up reported %v", err)
	}
	if err := service.Check("T-001", -10); !errors.Is(err, errs.BadRequest) {
		t.Errorf("checking -10 token(s) reported %v", err)
	}
	if err := service.Charge("T-001", -10); !errors.Is(err, errs.BadRequest) {
		t.Errorf("charging -10 token(s) reported %v", err)
	}

	// Nothing at all is a no-op rather than a refusal.
	if err := service.Check("T-001", 0); err != nil {
		t.Errorf("checking no tokens reported %v", err)
	}
	if err := service.Charge("T-001", 0); err != nil {
		t.Errorf("charging no tokens reported %v", err)
	}
	if got := service.Spent("T-001"); got != 0 {
		t.Errorf("charging no tokens billed %d", got)
	}
}

func TestNoteRefusal(t *testing.T) {
	service, _ := newQuota(t)

	service.NoteRefusal("T-002")
	service.NoteRefusal("T-002")
	if got := service.Refused("T-002"); got != 2 {
		t.Errorf("T-002 has been refused %d time(s), want 2", got)
	}
	if got := service.Spent("T-002"); got != 0 {
		t.Errorf("noting a refusal billed %d token(s)", got)
	}
}

func TestReset(t *testing.T) {
	service, _ := billed(t)

	if got := service.Spent("T-001"); got == 0 {
		t.Fatal("nothing was billed to reset")
	}
	service.Reset()
	for _, id := range []string{"T-001", "T-002", "T-003", seed.SmallTenantID} {
		if got := service.Spent(id); got != 0 {
			t.Errorf("%s has spent %d token(s) after a reset", id, got)
		}
		if got := service.Refused(id); got != 0 {
			t.Errorf("%s has been refused %d time(s) after a reset", id, got)
		}
	}
}

func TestRows(t *testing.T) {
	service, _ := billed(t)

	rows := service.Rows()
	if len(rows) != 4 {
		t.Fatalf("%d row(s), want 4", len(rows))
	}
	for i := 1; i < len(rows); i++ {
		if rows[i-1].TenantID >= rows[i].TenantID {
			t.Errorf("the rows came back out of order")
		}
	}

	want := []struct {
		id        string
		allowance int
		spent     int
		left      int
		percent   int
		refused   int
	}{
		{"T-001", 200000, 8896, 191104, 4, 0},
		{"T-002", 80000, 3396, 76604, 4, 0},
		{"T-003", 50000, 6432, 43568, 12, 0},
		{"T-004", 4000, 1444, 2556, 36, 1},
	}
	for i, tc := range want {
		row := rows[i]
		if row.TenantID != tc.id {
			t.Errorf("row %d is about %s, want %s", i, row.TenantID, tc.id)
			continue
		}
		if row.Allowance != tc.allowance || row.Spent != tc.spent || row.Left != tc.left {
			t.Errorf("%s = %d allowance / %d spent / %d left, want %d / %d / %d",
				tc.id, row.Allowance, row.Spent, row.Left, tc.allowance, tc.spent, tc.left)
		}
		if row.UsedPercent != tc.percent {
			t.Errorf("%s has used %d%%, want %d%%", tc.id, row.UsedPercent, tc.percent)
		}
		if row.Refused != tc.refused {
			t.Errorf("%s has been refused %d time(s), want %d", tc.id, row.Refused, tc.refused)
		}
		if row.Exhausted {
			t.Errorf("%s counts as exhausted", tc.id)
		}
		if row.Name == "" || row.Tier == "" {
			t.Errorf("%s has no name or tier: %+v", tc.id, row)
		}
	}
}

func TestRowMarksAnExhaustedTenant(t *testing.T) {
	service, st := newQuota(t)

	tenant, err := st.Tenant(seed.SmallTenantID)
	if err != nil {
		t.Fatalf("read %s: %v", seed.SmallTenantID, err)
	}
	if err := service.Charge(tenant.ID, tenant.TokenAllowance); err != nil {
		t.Fatalf("charge the whole allowance: %v", err)
	}

	for _, row := range service.Rows() {
		if row.TenantID != tenant.ID {
			continue
		}
		if !row.Exhausted {
			t.Errorf("%s does not count as exhausted after spending everything", row.TenantID)
		}
		if row.Left != 0 || row.UsedPercent != 100 {
			t.Errorf("%s = %d left / %d%%, want 0 / 100", row.TenantID, row.Left, row.UsedPercent)
		}
	}
	if err := service.Check(tenant.ID, 1); !errors.Is(err, errs.QuotaSpent) {
		t.Errorf("one more token against a spent allowance reported %v", err)
	}
}

func TestTotals(t *testing.T) {
	service, _ := billed(t)

	totals := service.Totals()
	if totals.Tenants != 4 {
		t.Errorf("%d tenant(s), want 4", totals.Tenants)
	}
	if totals.Allowance != 334000 {
		t.Errorf("the allowance adds up to %d token(s), want 334000", totals.Allowance)
	}
	if totals.Spent != 20168 {
		t.Errorf("%d token(s) have been spent, want 20168", totals.Spent)
	}
	if totals.Refused != 1 {
		t.Errorf("%d refusal(s), want 1", totals.Refused)
	}
	if totals.Exhausted != 0 {
		t.Errorf("%d tenant(s) are exhausted, want none", totals.Exhausted)
	}
	if got := totals.UsedPercent(); got != 6 {
		t.Errorf("%d%% of the allowance has been used, want 6%%", got)
	}
}

func TestTotalsOfNothing(t *testing.T) {
	service := quota.New(store.New(seed.Now()))

	totals := service.Totals()
	if totals.Tenants != 0 || totals.Allowance != 0 || totals.Spent != 0 {
		t.Errorf("empty books came back with %+v", totals)
	}
	if got := totals.UsedPercent(); got != 0 {
		t.Errorf("UsedPercent of nothing = %d", got)
	}
	if got := len(service.Rows()); got != 0 {
		t.Errorf("%d row(s) on empty books", got)
	}
}
