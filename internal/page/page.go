// Package page cuts a long listing into the pages the console asks for.
//
// The last page of a listing is usually shorter than the ones before it. A page is
// therefore sized to what is really left rather than to the page size, because a
// buffer made at the full size and only partly copied into keeps zero valued rows
// on the end, and those look to the console like real rows with empty fields.
package page

import (
	"tuili/internal/errs"
	"tuili/internal/model"
)

// The limits the console is held to.
const (
	// DefaultSize is how many rows a page holds when the caller asks for none.
	DefaultSize = 5
	// MaxSize is the largest page the console may ask for.
	MaxSize = 100
)

// Ask is what the console asked for.
type Ask struct {
	// Number is which page, counted from one.
	Number int `json:"number"`
	// Size is how many rows the page holds.
	Size int `json:"size"`
}

// Normalise fills in what the console left out and refuses what it cannot have.
func (a Ask) Normalise() (Ask, error) {
	out := a
	if out.Number == 0 {
		out.Number = 1
	}
	if out.Size == 0 {
		out.Size = DefaultSize
	}
	if out.Number < 1 {
		return Ask{}, errs.New(errs.CodeBadRequest, "page %d is before the first one", a.Number)
	}
	if out.Size < 1 || out.Size > MaxSize {
		return Ask{}, errs.New(errs.CodeBadRequest, "a page of %d row(s) is out of range", a.Size)
	}
	return out, nil
}

// Offset returns how many rows come before the page.
func (a Ask) Offset() int {
	return (a.Number - 1) * a.Size
}

// Meta is what the console needs to draw the pager.
type Meta struct {
	// Number is which page this is.
	Number int `json:"number"`
	// Size is how many rows a full page holds.
	Size int `json:"size"`
	// Rows is how many rows this page really holds.
	Rows int `json:"rows"`
	// Total is how many rows the whole listing holds.
	Total int `json:"total"`
	// Pages is how many pages the listing comes to.
	Pages int `json:"pages"`
	// First reports whether this is the first page.
	First bool `json:"first"`
	// Last reports whether this is the last page.
	Last bool `json:"last"`
	// Partial reports whether this page holds fewer rows than a full one.
	Partial bool `json:"partial"`
}

// metaOf works out the pager of one page.
func metaOf(ask Ask, rows, total int) Meta {
	pages := total / ask.Size
	if total%ask.Size != 0 {
		pages++
	}
	return Meta{
		Number:  ask.Number,
		Size:    ask.Size,
		Rows:    rows,
		Total:   total,
		Pages:   pages,
		First:   ask.Number == 1,
		Last:    ask.Number >= pages,
		Partial: rows < ask.Size,
	}
}

// span works out which rows of a listing a page covers.
//
// It hands back the offset of the first row and how many rows are really there,
// which on the last page is fewer than the page size and on a page past the end is
// none at all.
func span(ask Ask, total int) (int, int) {
	offset := ask.Offset()
	if offset >= total {
		return total, 0
	}
	rows := total - offset
	if rows > ask.Size {
		rows = ask.Size
	}
	return offset, rows
}

// Requests is one page of requests.
type Requests struct {
	Meta Meta `json:"meta"`
	// Items are the rows of the page.
	Items []model.Request `json:"items"`
}

// OfRequests cuts a listing of requests into one page.
//
// The page is made exactly as long as the rows really there, so the console never
// sees a zero valued row on the end of the last page.
func OfRequests(ask Ask, all []model.Request) (Requests, error) {
	settled, err := ask.Normalise()
	if err != nil {
		return Requests{}, err
	}

	offset, rows := span(settled, len(all))
	items := make([]model.Request, rows)
	copy(items, all[offset:offset+rows])

	return Requests{Meta: metaOf(settled, rows, len(all)), Items: items}, nil
}

// Versions is one page of published versions.
type Versions struct {
	Meta Meta `json:"meta"`
	// Items are the rows of the page.
	Items []model.Version `json:"items"`
}

// OfVersions cuts a listing of versions into one page.
func OfVersions(ask Ask, all []model.Version) (Versions, error) {
	settled, err := ask.Normalise()
	if err != nil {
		return Versions{}, err
	}

	offset, rows := span(settled, len(all))
	items := make([]model.Version, rows)
	copy(items, all[offset:offset+rows])

	return Versions{Meta: metaOf(settled, rows, len(all)), Items: items}, nil
}

// Nodes is one page of serving nodes.
type Nodes struct {
	Meta Meta `json:"meta"`
	// Items are the rows of the page.
	Items []model.Node `json:"items"`
}

// OfNodes cuts a listing of nodes into one page.
func OfNodes(ask Ask, all []model.Node) (Nodes, error) {
	settled, err := ask.Normalise()
	if err != nil {
		return Nodes{}, err
	}

	offset, rows := span(settled, len(all))
	items := make([]model.Node, rows)
	copy(items, all[offset:offset+rows])

	return Nodes{Meta: metaOf(settled, rows, len(all)), Items: items}, nil
}

// Walk hands every page of a listing of requests to a visitor, first page first.
func Walk(size int, all []model.Request, visit func(Requests) error) error {
	ask, err := Ask{Number: 1, Size: size}.Normalise()
	if err != nil {
		return err
	}
	for {
		one, err := OfRequests(ask, all)
		if err != nil {
			return err
		}
		if len(one.Items) == 0 && ask.Number > 1 {
			return nil
		}
		if err := visit(one); err != nil {
			return err
		}
		if one.Meta.Last {
			return nil
		}
		ask.Number++
	}
}

// Blanks counts the rows of a page that carry no identifier at all.
//
// A page cut to the right length never has any; it is the console's way of telling
// a real row from a leftover.
func Blanks(items []model.Request) int {
	blanks := 0
	for _, item := range items {
		if item.ID == "" {
			blanks++
		}
	}
	return blanks
}
