package page_test

import (
	"testing"

	"tuili/internal/model"
	"tuili/internal/page"
)

// rows builds n requests with identifiers that are never empty.
func rows(n int) []model.Request {
	out := make([]model.Request, 0, n)
	for i := 1; i <= n; i++ {
		out = append(out, model.Request{
			ID:           model.Stamp(model.At(2026, 8, 16, 9, 0)) + "-" + itoa(i),
			TenantID:     "T-001",
			VersionID:    "V-0001",
			PromptTokens: 100 * i,
			ServedTokens: 10 * i,
			State:        model.RequestServed,
		})
	}
	return out
}

// itoa renders a small positive number.
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	digits := make([]byte, 0, 4)
	for ; n > 0; n /= 10 {
		digits = append(digits, byte('0'+n%10))
	}
	for i, j := 0, len(digits)-1; i < j; i, j = i+1, j-1 {
		digits[i], digits[j] = digits[j], digits[i]
	}
	return string(digits)
}

func TestPageTailOfAFullPage(t *testing.T) {
	got, err := page.OfRequests(page.Ask{Number: 1, Size: 4}, rows(12))
	if err != nil {
		t.Fatalf("cut the page: %v", err)
	}
	if len(got.Items) != 4 {
		t.Fatalf("the page holds %d row(s), want 4", len(got.Items))
	}
	if got.Meta.Rows != 4 || got.Meta.Total != 12 || got.Meta.Pages != 3 {
		t.Errorf("the pager = %+v", got.Meta)
	}
	if !got.Meta.First || got.Meta.Last || got.Meta.Partial {
		t.Errorf("the pager = %+v", got.Meta)
	}
	if blanks := page.Blanks(got.Items); blanks != 0 {
		t.Errorf("a full page holds %d blank row(s)", blanks)
	}
}

func TestPageTailOfTheLastShortPage(t *testing.T) {
	// Ten rows in pages of four: the third page has two rows on it and nothing
	// else. A page made at the full size and only partly copied into would keep two
	// zero valued rows on the end.
	got, err := page.OfRequests(page.Ask{Number: 3, Size: 4}, rows(10))
	if err != nil {
		t.Fatalf("cut the page: %v", err)
	}
	if len(got.Items) != 2 {
		t.Fatalf("the last page holds %d row(s), want 2: a short page is cut to what is really left",
			len(got.Items))
	}
	if blanks := page.Blanks(got.Items); blanks != 0 {
		t.Errorf("the last page holds %d blank row(s), want none", blanks)
	}
	for i, item := range got.Items {
		if item.ID == "" {
			t.Errorf("row %d of the last page carries no identifier", i)
		}
	}
	if got.Meta.Rows != 2 {
		t.Errorf("the pager says %d row(s), want 2", got.Meta.Rows)
	}
	if !got.Meta.Partial {
		t.Error("the pager does not call the last page partial")
	}
	if !got.Meta.Last || got.Meta.First {
		t.Errorf("the pager = %+v", got.Meta)
	}
}

func TestPageTailOfEveryShortRemainder(t *testing.T) {
	// Every remainder from one row left over to a full page.
	for left := 1; left <= 4; left++ {
		total := 8 + left
		got, err := page.OfRequests(page.Ask{Number: 3, Size: 4}, rows(total))
		if err != nil {
			t.Fatalf("cut page 3 of %d row(s): %v", total, err)
		}
		if len(got.Items) != left {
			t.Errorf("%d row(s) in total: the last page holds %d row(s), want %d",
				total, len(got.Items), left)
		}
		if blanks := page.Blanks(got.Items); blanks != 0 {
			t.Errorf("%d row(s) in total: the last page holds %d blank row(s)", total, blanks)
		}
		if got.Meta.Rows != left {
			t.Errorf("%d row(s) in total: the pager says %d row(s), want %d",
				total, got.Meta.Rows, left)
		}
		if want := left < 4; got.Meta.Partial != want {
			t.Errorf("%d row(s) in total: Partial = %v, want %v", total, got.Meta.Partial, want)
		}
	}
}

func TestPageTailOfAPagePastTheEnd(t *testing.T) {
	got, err := page.OfRequests(page.Ask{Number: 9, Size: 4}, rows(10))
	if err != nil {
		t.Fatalf("cut a page past the end: %v", err)
	}
	if len(got.Items) != 0 {
		t.Fatalf("a page past the end holds %d row(s), want none", len(got.Items))
	}
	if blanks := page.Blanks(got.Items); blanks != 0 {
		t.Errorf("a page past the end holds %d blank row(s)", blanks)
	}
	if got.Meta.Rows != 0 {
		t.Errorf("the pager says %d row(s), want none", got.Meta.Rows)
	}
}

func TestPageTailOfAnEmptyListing(t *testing.T) {
	got, err := page.OfRequests(page.Ask{Number: 1, Size: 4}, nil)
	if err != nil {
		t.Fatalf("cut an empty listing: %v", err)
	}
	if len(got.Items) != 0 {
		t.Fatalf("an empty listing gave %d row(s)", len(got.Items))
	}
	if got.Meta.Total != 0 || got.Meta.Pages != 0 || got.Meta.Rows != 0 {
		t.Errorf("the pager = %+v", got.Meta)
	}
	if blanks := page.Blanks(got.Items); blanks != 0 {
		t.Errorf("an empty listing gave %d blank row(s)", blanks)
	}
}

func TestPageTailOfTheDefaultSize(t *testing.T) {
	got, err := page.OfRequests(page.Ask{}, rows(7))
	if err != nil {
		t.Fatalf("cut the default page: %v", err)
	}
	if got.Meta.Size != page.DefaultSize || got.Meta.Number != 1 {
		t.Fatalf("the pager = %+v", got.Meta)
	}
	if len(got.Items) != page.DefaultSize {
		t.Errorf("the first page holds %d row(s), want %d", len(got.Items), page.DefaultSize)
	}

	last, err := page.OfRequests(page.Ask{Number: 2}, rows(7))
	if err != nil {
		t.Fatalf("cut the last default page: %v", err)
	}
	if len(last.Items) != 2 {
		t.Errorf("the last default page holds %d row(s), want 2", len(last.Items))
	}
	if blanks := page.Blanks(last.Items); blanks != 0 {
		t.Errorf("the last default page holds %d blank row(s)", blanks)
	}
}

func TestPageTailOfVersionsAndNodes(t *testing.T) {
	// The same cut is made for the other two listings, so they get the same check.
	versions := make([]model.Version, 0, 6)
	for i := 1; i <= 6; i++ {
		versions = append(versions, model.Version{ID: "V-000" + itoa(i), Tag: "v" + itoa(i)})
	}
	gotVersions, err := page.OfVersions(page.Ask{Number: 2, Size: 4}, versions)
	if err != nil {
		t.Fatalf("cut the versions: %v", err)
	}
	if len(gotVersions.Items) != 2 {
		t.Errorf("the last version page holds %d row(s), want 2", len(gotVersions.Items))
	}
	for i, item := range gotVersions.Items {
		if item.ID == "" {
			t.Errorf("version row %d carries no identifier", i)
		}
	}

	nodes := make([]model.Node, 0, 6)
	for i := 1; i <= 6; i++ {
		nodes = append(nodes, model.Node{ID: "N-0" + itoa(i), Name: "node" + itoa(i)})
	}
	gotNodes, err := page.OfNodes(page.Ask{Number: 2, Size: 4}, nodes)
	if err != nil {
		t.Fatalf("cut the nodes: %v", err)
	}
	if len(gotNodes.Items) != 2 {
		t.Errorf("the last node page holds %d row(s), want 2", len(gotNodes.Items))
	}
	for i, item := range gotNodes.Items {
		if item.ID == "" {
			t.Errorf("node row %d carries no identifier", i)
		}
	}
}

func TestPageTailWalkVisitsEveryRowOnce(t *testing.T) {
	all := rows(10)

	seen := make([]string, 0, len(all))
	pages := 0
	err := page.Walk(4, all, func(one page.Requests) error {
		pages++
		for _, item := range one.Items {
			if item.ID == "" {
				t.Errorf("page %d handed over a blank row", one.Meta.Number)
				continue
			}
			seen = append(seen, item.ID)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk the pages: %v", err)
	}
	if pages != 3 {
		t.Errorf("the walk went through %d page(s), want 3", pages)
	}
	if len(seen) != len(all) {
		t.Fatalf("the walk handed over %d row(s), want %d", len(seen), len(all))
	}
	for i, id := range seen {
		if id != all[i].ID {
			t.Errorf("row %d of the walk is %q, want %q", i, id, all[i].ID)
		}
	}
}

func TestPageTailRowsAddUpAcrossPages(t *testing.T) {
	all := rows(10)

	total := 0
	for number := 1; ; number++ {
		got, err := page.OfRequests(page.Ask{Number: number, Size: 4}, all)
		if err != nil {
			t.Fatalf("cut page %d: %v", number, err)
		}
		if len(got.Items) != got.Meta.Rows {
			t.Errorf("page %d holds %d row(s) but the pager says %d",
				number, len(got.Items), got.Meta.Rows)
		}
		total += len(got.Items)
		if got.Meta.Last {
			break
		}
	}
	if total != len(all) {
		t.Errorf("the pages add up to %d row(s), want %d", total, len(all))
	}
}

func TestPageTailRefusals(t *testing.T) {
	cases := []page.Ask{
		{Number: -1, Size: 4},
		{Number: 1, Size: -1},
		{Number: 1, Size: page.MaxSize + 1},
	}
	for _, ask := range cases {
		if _, err := page.OfRequests(ask, rows(4)); err == nil {
			t.Errorf("%+v was accepted", ask)
		}
		if _, err := page.OfVersions(ask, nil); err == nil {
			t.Errorf("%+v was accepted for versions", ask)
		}
		if _, err := page.OfNodes(ask, nil); err == nil {
			t.Errorf("%+v was accepted for nodes", ask)
		}
	}
	if err := page.Walk(-1, rows(4), func(page.Requests) error { return nil }); err == nil {
		t.Error("a walk of pages of -1 row(s) was accepted")
	}
}
