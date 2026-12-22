package domain

import (
	"sort"
	"strings"
	"time"

	"zenvosoft.com/dye-house-recipe-system/internal/platform/store"
)

// BatchRow is a dye lot in a list.
type BatchRow struct {
	Batch   Batch
	Shade   Shade
	Machine Machine
	M       Measurement
	Has     bool
	Items   int
	Done    int
}

func (s *Service) batchRow(tx *store.Tx, b Batch) (BatchRow, error) {
	r := BatchRow{Batch: b}
	var err error
	if r.Shade, err = s.shades.Get(tx, b.ShadeID); err != nil {
		return r, err
	}
	if r.Machine, err = s.machines.Get(tx, b.MachineID); err != nil {
		return r, err
	}
	r.M, r.Has = s.lastMeasure(tx, b.ID)
	for _, i := range s.items.List(tx, func(i Item) bool { return i.BatchID == b.ID && i.Round == b.Round }) {
		r.Items++
		if i.Done() {
			r.Done++
		}
	}
	return r, nil
}

// Batches lists dye lots, newest first. State "open" means not finished.
func (s *Service) Batches(search, state string) (out []BatchRow, err error) {
	search = strings.ToLower(search)
	err = s.db.View(func(tx *store.Tx) error {
		list := s.batches.List(tx, func(b Batch) bool { return state == "" || b.State == state || (state == "open" && b.Open()) })
		for i := len(list) - 1; i >= 0; i-- {
			r, err := s.batchRow(tx, list[i])
			if err != nil {
				return err
			}
			if strings.Contains(strings.ToLower(r.Batch.Code+" "+r.Batch.Order+" "+r.Shade.Label()+" "+r.Shade.Customer), search) {
				out = append(out, r)
			}
		}
		return nil
	})
	return out, err
}

// BatchID finds a dye lot by its number.
func (s *Service) BatchID(code string) (id int64, err error) {
	err = s.db.View(func(tx *store.Tx) error {
		b, ok := s.batches.First(tx, func(b Batch) bool { return b.Code == code })
		if !ok {
			return store.ErrNotFound
		}
		id = b.ID
		return nil
	})
	return id, err
}

// Usage is the consumption of a material.
type Usage struct {
	Material Material
	Kg       float64
	Cost     float64
	AddKg    float64 // of Kg, weighed for corrections
}

// ShadeResult is a shade with its results in a period.
type ShadeResult struct {
	Shade  Shade
	Lots   int
	Right  int
	Mean   float64 // average difference to the standard
	Repeat Repeat
}

// RightRate is the share of right-first-time lots in %.
func (r ShadeResult) RightRate() float64 { return percent(r.Right, r.Lots) }

func percent(n, of int) float64 {
	if of == 0 {
		return 0
	}
	return float64(n) / float64(of) * 100
}

// Report covers dye lots decided in a period.
type Report struct {
	Rows     []BatchRow
	Released int
	Rejected int
	Right    int
	Adds     int // correction rounds
	Accepted int // released out of tolerance
	Kg       float64
	Water    float64 // litres of dye liquor
	Cost     float64
	AddCost  float64
	Shades   []ShadeResult
	Usage    []Usage
}

// Decided is the number of dye lots in the report.
func (r Report) Decided() int { return r.Released + r.Rejected }

// RightRate is the share of right-first-time lots in %.
func (r Report) RightRate() float64 { return percent(r.Right, r.Decided()) }

// CostPerKg is the average material cost.
func (r Report) CostPerKg() float64 {
	if r.Kg == 0 {
		return 0
	}
	return r.Cost / r.Kg
}

// Report calculates the figures of dye lots decided from from up to to.
func (s *Service) Report(from, to time.Time) (r Report, err error) {
	err = s.db.View(func(tx *store.Tx) error {
		by := map[int64]*ShadeResult{}
		lots := map[int64][]LotResult{}
		use := map[int64]*Usage{}
		for _, b := range s.batches.List(tx, func(b Batch) bool {
			return (b.State == Released || b.State == Rejected) && !b.DecidedAt.Before(from) && b.DecidedAt.Before(to)
		}) {
			row, err := s.batchRow(tx, b)
			if err != nil {
				return err
			}
			r.Rows = append(r.Rows, row)
			x := by[b.ShadeID]
			if x == nil {
				x = &ShadeResult{Shade: row.Shade}
				by[b.ShadeID] = x
			}
			x.Lots++
			x.Mean += row.M.DE
			lots[b.ShadeID] = append(lots[b.ShadeID], LotResult{Batch: b, M: row.M, Has: row.Has})
			r.Adds += b.Round
			r.Kg += b.Kg
			r.Water += b.Litres() // corrections are added to the same bath
			if b.State == Rejected {
				r.Rejected++
			} else {
				r.Released++
				switch {
				case !row.M.Pass():
					r.Accepted++
				case b.Round == 0:
					r.Right++
					x.Right++
				}
			}
			for _, i := range s.items.List(tx, func(i Item) bool { return i.BatchID == b.ID && i.Done() }) {
				u := use[i.MaterialID]
				if u == nil {
					m, err := s.materials.Get(tx, i.MaterialID)
					if err != nil {
						return err
					}
					u = &Usage{Material: m}
					use[i.MaterialID] = u
				}
				u.Kg += i.Actual / 1000
				u.Cost += i.Cost()
				r.Cost += i.Cost()
				if i.Round > 0 {
					u.AddKg += i.Actual / 1000
					r.AddCost += i.Cost()
				}
			}
		}
		for id, x := range by {
			x.Mean /= float64(x.Lots)
			x.Repeat = repeat(x.Shade, lots[id])
			r.Shades = append(r.Shades, *x)
		}
		for _, u := range use {
			r.Usage = append(r.Usage, *u)
		}
		return nil
	})
	sort.Slice(r.Shades, func(i, j int) bool { return r.Shades[i].Shade.Number < r.Shades[j].Shade.Number })
	sort.Slice(r.Usage, func(i, j int) bool {
		if r.Usage[i].Cost != r.Usage[j].Cost {
			return r.Usage[i].Cost > r.Usage[j].Cost
		}
		return r.Usage[i].Material.Code < r.Usage[j].Material.Code
	})
	return r, err
}

// Board is the overview of the dye house.
type Board struct {
	Machines []MachineRow
	Open     []BatchRow
	Weighing int
	Running  int
	Measure  int
	Decide   int
	Waiting  int // stock lots without a strength check
	Low      []MaterialRow
}

// Board loads the overview.
func (s *Service) Board() (b Board, err error) {
	if b.Machines, err = s.Machines(true); err != nil {
		return b, err
	}
	if b.Open, err = s.Batches("", "open"); err != nil {
		return b, err
	}
	for _, r := range b.Open {
		switch r.Batch.State {
		case Weighing:
			b.Weighing++
		case Dyeing:
			b.Running++
		case Measuring:
			b.Measure++
		case Deciding:
			b.Decide++
		}
	}
	mats, err := s.Materials("", "")
	if err != nil {
		return b, err
	}
	need, err := s.needed()
	if err != nil {
		return b, err
	}
	for _, m := range mats {
		b.Waiting += m.Waiting
		if n := need[m.Material.ID]; n > m.Left {
			b.Low = append(b.Low, m)
		}
	}
	return b, nil
}

// needed is the weight in kg that open dye lots still have to weigh.
func (s *Service) needed() (map[int64]float64, error) {
	out := map[int64]float64{}
	err := s.db.View(func(tx *store.Tx) error {
		for _, b := range s.batches.List(tx, func(b Batch) bool { return b.State == Weighing }) {
			for _, i := range s.items.List(tx, func(i Item) bool { return i.BatchID == b.ID && !i.Done() }) {
				out[i.MaterialID] += i.Base / 1000
			}
		}
		return nil
	})
	return out, err
}
