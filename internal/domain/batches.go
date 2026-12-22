package domain

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"zenvosoft.com/dye-house-recipe-system/internal/platform/audit"
	"zenvosoft.com/dye-house-recipe-system/internal/platform/fault"
	"zenvosoft.com/dye-house-recipe-system/internal/platform/store"
)

func round2(v float64) float64 { return math.Round(v*100) / 100 }
func round3(v float64) float64 { return math.Round(v*1000) / 1000 }
func round6(v float64) float64 { return math.Round(v*1e6) / 1e6 }

// baseGrams is the weight of a material at 100 % strength.
//
//	% owf: kg x % x 10       (dyes also x machine factor)
//	g/L:   kg x ratio x g/L
func baseGrams(b Batch, amount float64, unit string, factor float64) float64 {
	if unit == PerLitre {
		return round3(b.Litres() * amount)
	}
	return round3(b.Kg * amount * 10 * factor / 100)
}

// forStrength turns a weight at 100 % into the weight of a lot. A stronger
// lot needs less.
func forStrength(base, strength float64) float64 {
	if strength <= 0 {
		return 0
	}
	return round3(base * 100 / strength)
}

// checkLoad compares weight and liquor with the machine and the recipe.
func (s *Service) checkLoad(tx *store.Tx, b Batch, m Machine, r Recipe) error {
	switch {
	case b.Kg < m.KgMin || b.Kg > m.KgMax:
		return fault.Invalid("kg", "%s takes %s to %s kg.", m.Code, Num(m.KgMin), Num(m.KgMax))
	case b.Litres() < m.LMin || b.Litres() > m.LMax:
		return fault.Invalid("ratio", "%s L of liquor do not fit. %s takes %s to %s L.", Num(b.Litres()), m.Code, Num(m.LMin), Num(m.LMax))
	}
	if change := math.Abs(b.Ratio-r.Ratio) / r.Ratio * 100; change > s.rules(tx).LiquorTol {
		return fault.Invalid("ratio", "The recipe was approved at 1:%s. This is %s %% different; the shade would not repeat.", Num(r.Ratio), Num(change))
	}
	return nil
}

// PlanBatch creates a dye lot with its weighing list from the approved recipe.
func (s *Service) PlanBatch(actor string, b Batch) (int64, error) {
	err := s.db.Update(func(tx *store.Tx) error {
		if _, dup := s.batches.First(tx, func(x Batch) bool { return same(x.Code, b.Code) }); dup {
			return fault.Invalid("code", "Dye lot %s already exists.", b.Code)
		}
		sh, err := s.shades.Get(tx, b.ShadeID)
		if err != nil || !sh.Active {
			return fault.Invalid("shade_id", "Choose a shade from the list.")
		}
		r, ok := s.approvedRecipe(tx, sh.ID)
		if !ok {
			return fault.Invalid("shade_id", "Shade %s has no approved recipe.", sh.Number)
		}
		m, err := s.machines.Get(tx, b.MachineID)
		if err != nil || !m.Active {
			return fault.Invalid("machine_id", "Choose a machine from the list.")
		}
		if b.Ratio == 0 {
			b.Ratio = r.Ratio
		}
		if err := s.checkLoad(tx, b, m, r); err != nil {
			return err
		}
		b.RecipeID, b.State = r.ID, Weighing
		if err := s.batches.Insert(tx, &b); err != nil {
			return err
		}
		if err := s.fillItems(tx, b, m); err != nil {
			return err
		}
		return s.log.Add(tx, actor, "planned", "dye lot", b.ID, fmt.Sprintf("%s: %s version %d, %s kg, 1:%s on %s", b.Code, sh.Number, r.No, Num(b.Kg), Num(b.Ratio), m.Code))
	})
	return b.ID, err
}

func (s *Service) tolerance(tx *store.Tx, m Material) float64 {
	if r := s.rules(tx); m.IsDye() {
		return r.DyeTol
	} else {
		return r.AuxTol
	}
}

// fillItems writes the weighing list of the first round.
func (s *Service) fillItems(tx *store.Tx, b Batch, m Machine) error {
	for _, old := range s.items.List(tx, func(i Item) bool { return i.BatchID == b.ID && i.Round == 0 }) {
		if err := s.items.Delete(tx, old.ID); err != nil {
			return err
		}
	}
	for _, l := range s.lines.List(tx, func(l Line) bool { return l.RecipeID == b.RecipeID }) {
		mat, err := s.materials.Get(tx, l.MaterialID)
		if err != nil {
			return err
		}
		factor := 100.0
		if mat.IsDye() {
			factor = m.Factor
		}
		if err := s.items.Insert(tx, &Item{BatchID: b.ID, MaterialID: mat.ID, Dose: l.Dose, Amount: l.Amount, Unit: l.Unit, Base: baseGrams(b, l.Amount, l.Unit, factor), Tol: s.tolerance(tx, mat)}); err != nil {
			return err
		}
	}
	return nil
}

// ReplanBatch changes load, liquor or machine before anything was weighed.
func (s *Service) ReplanBatch(actor string, id int64, machineID int64, kg, ratio float64, order, rolls string) error {
	return s.db.Update(func(tx *store.Tx) error {
		b, err := s.batches.Get(tx, id)
		if err != nil {
			return err
		}
		if b.State != Weighing || b.Round > 0 {
			return fault.Invalid("", "Dye lot %s has already been dyed.", b.Code)
		}
		if _, any := s.items.First(tx, func(i Item) bool { return i.BatchID == id && i.Done() }); any && (kg != b.Kg || ratio != b.Ratio || machineID != b.MachineID) {
			return fault.Invalid("kg", "Something is already weighed. Undo the weighings before you change the load.")
		}
		m, err := s.machines.Get(tx, machineID)
		if err != nil || !m.Active {
			return fault.Invalid("machine_id", "Choose a machine from the list.")
		}
		r, err := s.recipes.Get(tx, b.RecipeID)
		if err != nil {
			return err
		}
		changed := kg != b.Kg || ratio != b.Ratio || machineID != b.MachineID
		b.MachineID, b.Kg, b.Ratio, b.Order, b.Rolls = machineID, kg, ratio, order, rolls
		if err := s.checkLoad(tx, b, m, r); err != nil {
			return err
		}
		if err := s.batches.Update(tx, &b); err != nil {
			return err
		}
		if changed {
			if err := s.fillItems(tx, b, m); err != nil {
				return err
			}
		}
		return s.log.Add(tx, actor, "changed plan", "dye lot", id, fmt.Sprintf("%s kg, 1:%s on %s", Num(kg), Num(ratio), m.Code))
	})
}

// CancelBatch stops a dye lot that was never dyed.
func (s *Service) CancelBatch(actor string, id int64, reason string) error {
	if reason == "" {
		return fault.Invalid("reason", "Give the reason.")
	}
	return s.db.Update(func(tx *store.Tx) error {
		b, err := s.batches.Get(tx, id)
		if err != nil {
			return err
		}
		if b.State != Weighing || b.Round > 0 {
			return fault.Invalid("", "Only a lot that has not been dyed can be cancelled.")
		}
		b.State, b.DecidedBy, b.DecidedAt, b.Decision = Cancelled, actor, time.Now().UTC(), reason
		if err := s.batches.Update(tx, &b); err != nil {
			return err
		}
		return s.log.Add(tx, actor, "cancelled", "dye lot", id, reason)
	})
}

// Weigh records the weight of one material from one stock lot.
func (s *Service) Weigh(actor string, itemID, lotID int64, grams float64) (Item, error) {
	var it Item
	err := s.db.Update(func(tx *store.Tx) error {
		var err error
		if it, err = s.items.Get(tx, itemID); err != nil {
			return err
		}
		b, err := s.batches.Get(tx, it.BatchID)
		if err != nil {
			return err
		}
		if b.State != Weighing || it.Round != b.Round {
			return fault.Invalid("", "Dye lot %s is not being weighed.", b.Code)
		}
		if it.Done() {
			return fault.Invalid("", "This material is already weighed.")
		}
		m, err := s.materials.Get(tx, it.MaterialID)
		if err != nil {
			return err
		}
		l, err := s.stock.Get(tx, lotID)
		if err != nil || l.MaterialID != it.MaterialID {
			return fault.Invalid("lot_id", "Choose a lot of %s.", m.Code)
		}
		switch {
		case l.State != LotGood:
			return fault.Invalid("lot_id", "Lot %s of %s is not approved.", l.Lot, m.Code)
		case l.Expired():
			return fault.Invalid("lot_id", "Lot %s of %s is past its date.", l.Lot, m.Code)
		}
		want := forStrength(it.Base, l.Strength)
		if diff := math.Abs(grams - want); diff > want*it.Tol/100+0.0005 {
			verb := "Add " + Grams(want-grams)
			if grams > want {
				verb = "Take out " + Grams(grams-want)
			}
			return fault.Invalid("grams", "%s: %s of lot %s is needed, ±%s %%. %s.", m.Code, Grams(want), l.Lot, Num(it.Tol), verb)
		}
		if grams/1000 > l.Left+1e-9 {
			return fault.Invalid("lot_id", "Lot %s has only %s kg left.", l.Lot, trim(l.Left, 3))
		}
		l.Left = round6(l.Left - grams/1000)
		if err := s.stock.Update(tx, &l); err != nil {
			return err
		}
		it.LotID, it.Strength, it.Want, it.Actual, it.Price, it.By, it.At = l.ID, l.Strength, want, grams, m.Price, actor, time.Now().UTC()
		if err := s.items.Update(tx, &it); err != nil {
			return err
		}
		return s.log.Add(tx, actor, "weighed", "dye lot", b.ID, fmt.Sprintf("%s lot %s (%s %%): %s, wanted %s", m.Code, l.Lot, Num(l.Strength), Grams(grams), Grams(want)))
	})
	return it, err
}

// UndoWeigh puts a weighed material back into stock, before the lot starts.
func (s *Service) UndoWeigh(actor string, itemID int64) (int64, error) {
	var batch int64
	err := s.db.Update(func(tx *store.Tx) error {
		it, err := s.items.Get(tx, itemID)
		if err != nil {
			return err
		}
		b, err := s.batches.Get(tx, it.BatchID)
		if err != nil {
			return err
		}
		batch = b.ID
		if b.State != Weighing || it.Round != b.Round || !it.Done() {
			return fault.Invalid("", "This weighing can no longer be undone.")
		}
		l, err := s.stock.Get(tx, it.LotID)
		if err != nil {
			return err
		}
		m, err := s.materials.Get(tx, it.MaterialID)
		if err != nil {
			return err
		}
		l.Left = round6(l.Left + it.Actual/1000)
		if err := s.stock.Update(tx, &l); err != nil {
			return err
		}
		was := it.Actual
		it.LotID, it.Strength, it.Want, it.Actual, it.Price, it.By, it.At = 0, 0, 0, 0, 0, "", time.Time{}
		if err := s.items.Update(tx, &it); err != nil {
			return err
		}
		return s.log.Add(tx, actor, "undid weighing", "dye lot", b.ID, fmt.Sprintf("%s lot %s, %s back to stock", m.Code, l.Lot, Grams(was)))
	})
	return batch, err
}

// StartBatch starts dyeing when everything of the round is weighed and the
// machine is free and clean enough for the shade.
func (s *Service) StartBatch(actor string, id int64) error {
	return s.db.Update(func(tx *store.Tx) error {
		b, err := s.batches.Get(tx, id)
		if err != nil {
			return err
		}
		if b.State != Weighing {
			return fault.Invalid("", "Dye lot %s is not ready to start.", b.Code)
		}
		if n := s.items.Count(tx, func(i Item) bool { return i.BatchID == id && i.Round == b.Round && !i.Done() }); n > 0 {
			return fault.Invalid("", "%d material(s) are not weighed yet.", n)
		}
		m, err := s.machines.Get(tx, b.MachineID)
		if err != nil {
			return err
		}
		if other, busy := s.running(tx, m.ID); busy {
			return fault.Invalid("", "Dye lot %s is still in %s.", other.Code, m.Code)
		}
		sh, err := s.shades.Get(tx, b.ShadeID)
		if err != nil {
			return err
		}
		if dark, ds, dirty := s.soiled(tx, m); dirty && sh.Std.L > s.rules(tx).LightL && dark.ID != b.ID {
			return fault.Invalid("", "%s dyed the dark shade %s (lot %s) and was not cleaned since. A light shade would be stained.", m.Code, ds.Number, dark.Code)
		}
		b.State, b.StartedAt, b.StartedBy, b.EndedAt = Dyeing, time.Now().UTC(), actor, time.Time{}
		if err := s.batches.Update(tx, &b); err != nil {
			return err
		}
		return s.log.Add(tx, actor, "started", "dye lot", id, fmt.Sprintf("Round %d in %s", b.Round, m.Code))
	})
}

// EndBatch records the end of the dyeing.
func (s *Service) EndBatch(actor string, id int64) error {
	return s.db.Update(func(tx *store.Tx) error {
		b, err := s.batches.Get(tx, id)
		if err != nil {
			return err
		}
		if b.State != Dyeing {
			return fault.Invalid("", "Dye lot %s is not in a machine.", b.Code)
		}
		b.State, b.EndedAt = Measuring, time.Now().UTC()
		took := b.EndedAt.Sub(b.StartedAt).Minutes()
		b.Minutes = round2(b.Minutes + took)
		if err := s.batches.Update(tx, &b); err != nil {
			return err
		}
		return s.log.Add(tx, actor, "ended dyeing", "dye lot", id, fmt.Sprintf("%.0f minutes", took))
	})
}

// Measure judges the colour of several places of the dyed and dried fabric.
func (s *Service) Measure(actor string, id int64, places []Lab) (Measurement, error) {
	var m Measurement
	for i, p := range places {
		if err := checkLab(p); err != nil {
			f, _ := fault.As(err)
			return m, fault.Invalid(fmt.Sprintf("l_%d", i+1), "Place %d: %s", i+1, f.Message)
		}
	}
	err := s.db.Update(func(tx *store.Tx) error {
		b, err := s.batches.Get(tx, id)
		if err != nil {
			return err
		}
		if b.State != Measuring && b.State != Deciding {
			return fault.Invalid("", "Dye lot %s is %s and cannot be measured now.", b.Code, strings.ToLower(b.StateText()))
		}
		r := s.rules(tx)
		if len(places) < r.Places {
			return fault.Invalid("l_1", "Measure at least %d places.", r.Places)
		}
		sh, err := s.shades.Get(tx, b.ShadeID)
		if err != nil {
			return err
		}
		mean := average(places)
		d := Compare(sh.Std, mean, sh.Formula)
		m = Measurement{BatchID: id, Round: b.Round, Places: places, Mean: mean, DE: d.DE, Words: d.Words, Spread: spread(places, sh.Formula), By: actor}
		m.InShade, m.Level = within(m.DE, sh.Tolerance), within(m.Spread, r.Unlevel)
		if err := s.measures.Insert(tx, &m); err != nil {
			return err
		}
		b.State = Deciding
		if err := s.batches.Update(tx, &b); err != nil {
			return err
		}
		return s.log.Add(tx, actor, "measured", "dye lot", id, fmt.Sprintf("%s, %s %.2f (%s), spread %.2f", mean, FormulaLabel(sh.Formula), m.DE, m.Words, m.Spread))
	})
	return m, err
}

func (s *Service) lastMeasure(tx *store.Tx, batchID int64) (Measurement, bool) {
	list := s.measures.List(tx, func(m Measurement) bool { return m.BatchID == batchID })
	if len(list) == 0 {
		return Measurement{}, false
	}
	return list[len(list)-1], true
}

func (s *Service) deciding(tx *store.Tx, id int64) (Batch, Measurement, error) {
	b, err := s.batches.Get(tx, id)
	if err != nil {
		return b, Measurement{}, err
	}
	m, ok := s.lastMeasure(tx, id)
	if b.State != Deciding || !ok {
		return b, m, fault.Invalid("", "Dye lot %s is not waiting for a decision.", b.Code)
	}
	return b, m, nil
}

// Release accepts a dye lot. Outside the tolerance only a colour lead may do
// it, with a reason such as the agreement of the customer.
func (s *Service) Release(actor string, lead bool, id int64, reason string) error {
	return s.db.Update(func(tx *store.Tx) error {
		b, m, err := s.deciding(tx, id)
		if err != nil {
			return err
		}
		detail := fmt.Sprintf("Difference %.2f", m.DE)
		if !m.Pass() {
			if !lead {
				return fault.Invalid("", "The lot is out of tolerance. A colour lead has to decide.")
			}
			if reason == "" {
				return fault.Invalid("reason", "The lot is out of tolerance. Give the reason for the release.")
			}
			detail += " out of tolerance: " + reason
		}
		b.State, b.DecidedBy, b.DecidedAt, b.Decision = Released, actor, time.Now().UTC(), reason
		if err := s.batches.Update(tx, &b); err != nil {
			return err
		}
		return s.log.Add(tx, actor, "released", "dye lot", id, detail)
	})
}

// Reject ends a dye lot as unusable for the shade.
func (s *Service) Reject(actor string, id int64, reason string) error {
	if reason == "" {
		return fault.Invalid("reason", "Give the reason and what happens with the fabric.")
	}
	return s.db.Update(func(tx *store.Tx) error {
		b, _, err := s.deciding(tx, id)
		if err != nil {
			return err
		}
		b.State, b.DecidedBy, b.DecidedAt, b.Decision = Rejected, actor, time.Now().UTC(), reason
		if err := s.batches.Update(tx, &b); err != nil {
			return err
		}
		return s.log.Add(tx, actor, "rejected", "dye lot", id, reason)
	})
}

// Add is one material of a correction.
type Add struct {
	MaterialID int64
	Amount     float64 // % owf for dyes, g/L for auxiliaries
}

// Correct sends a dye lot back to the machine with an addition.
func (s *Service) Correct(actor string, id int64, adds []Add) error {
	if len(adds) == 0 {
		return fault.Invalid("", "Enter at least one addition.")
	}
	return s.db.Update(func(tx *store.Tx) error {
		b, _, err := s.deciding(tx, id)
		if err != nil {
			return err
		}
		if b.Round >= 5 {
			return fault.Invalid("", "Five corrections are enough. Release or reject the lot.")
		}
		b.Round++
		var text []string
		used := map[int64]bool{}
		for _, a := range adds {
			m, err := s.materials.Get(tx, a.MaterialID)
			if err != nil || !m.Active {
				return fault.Invalid("extra_id", "Choose an active material.")
			}
			if used[m.ID] {
				return fault.Invalid("extra_id", "%s is entered twice.", m.Code)
			}
			used[m.ID] = true
			unit := PerLitre
			if m.IsDye() {
				unit = PerWeight
				if a.Amount > 5 {
					return fault.Invalid("extra_id", "%s: an addition above 5 %% is not a correction.", m.Code)
				}
			}
			// Additions are bulk amounts, so the machine factor does not apply.
			it := Item{BatchID: id, Round: b.Round, MaterialID: m.ID, Dose: 1, Amount: a.Amount, Unit: unit, Base: baseGrams(b, a.Amount, unit, 100), Tol: s.tolerance(tx, m)}
			if err := s.items.Insert(tx, &it); err != nil {
				return err
			}
			text = append(text, fmt.Sprintf("%s %s %s", m.Code, trim(a.Amount, 4), it.UnitText()))
		}
		b.State = Weighing
		if err := s.batches.Update(tx, &b); err != nil {
			return err
		}
		return s.log.Add(tx, actor, "ordered correction", "dye lot", id, fmt.Sprintf("Round %d: %s", b.Round, strings.Join(text, ", ")))
	})
}

// LotChoice is a stock lot that can be weighed for an item.
type LotChoice struct {
	Lot  StockLot
	Want float64
	Same bool // the lot used for the last released dye lot of the shade
}

// ItemRow is a weighing item with its material and stock.
type ItemRow struct {
	Item     Item
	Material Material
	Lot      StockLot
	Choices  []LotChoice
}

// Change is a difference to the last released dye lot of the shade.
type Change struct{ What, Then, Now string }

// AdviceRow is a dye with its proposed addition.
type AdviceRow struct {
	Material Material
	Recipe   float64 // % owf
	Add      float64 // % owf
	Relative float64 // % of the recipe
	Known    bool
}

// BatchView is a dye lot page.
type BatchView struct {
	Batch    Batch
	Shade    Shade
	Recipe   Recipe
	Program  Program
	Machine  Machine
	Items    []ItemRow // all rounds
	ToWeigh  int
	Measures []Measurement // newest first
	Last     Measurement
	HasLast  bool
	Diff     Diff
	Prev     Batch
	HasPrev  bool
	PrevDE   float64 // difference to the last released lot
	HasPDE   bool
	Changes  []Change
	Advice   Advice
	Rows     []AdviceRow
	CanSay   bool // all dyes have known effects
	Cost     float64
	History  []audit.Entry
}

// CostPerKg is the material cost per kg of fabric.
func (v BatchView) CostPerKg() float64 {
	if v.Batch.Kg == 0 {
		return 0
	}
	return v.Cost / v.Batch.Kg
}

// BatchDetail loads a dye lot page.
func (s *Service) BatchDetail(id int64) (v BatchView, err error) {
	err = s.db.View(func(tx *store.Tx) error {
		if v.Batch, err = s.batches.Get(tx, id); err != nil {
			return err
		}
		b := v.Batch
		if v.Shade, err = s.shades.Get(tx, b.ShadeID); err != nil {
			return err
		}
		if v.Recipe, err = s.recipes.Get(tx, b.RecipeID); err != nil {
			return err
		}
		if v.Program, err = s.programs.Get(tx, v.Recipe.ProgramID); err != nil {
			return err
		}
		if v.Machine, err = s.machines.Get(tx, b.MachineID); err != nil {
			return err
		}
		var prevLots map[int64][]int64
		if v.Prev, v.HasPrev = s.previous(tx, b); v.HasPrev {
			prevLots = s.lotsUsed(tx, v.Prev.ID)
		}
		if v.Items, err = s.itemRows(tx, b, prevLots); err != nil {
			return err
		}
		for _, r := range v.Items {
			v.Cost += r.Item.Cost()
			if !r.Item.Done() {
				v.ToWeigh++
			}
		}
		list := s.measures.List(tx, func(m Measurement) bool { return m.BatchID == id })
		for i := len(list) - 1; i >= 0; i-- {
			v.Measures = append(v.Measures, list[i])
		}
		if v.Last, v.HasLast = s.lastMeasure(tx, id); v.HasLast {
			v.Diff = Compare(v.Shade.Std, v.Last.Mean, v.Shade.Formula)
		}
		if v.HasPrev {
			if err := s.compareLots(tx, &v, prevLots); err != nil {
				return err
			}
		}
		if err := s.advice(tx, &v); err != nil {
			return err
		}
		v.History = s.log.For(tx, "dye lot", id)
		return nil
	})
	return v, err
}

// previous is the last released lot of the same shade that was planned earlier.
func (s *Service) previous(tx *store.Tx, b Batch) (Batch, bool) {
	list := s.batches.List(tx, func(x Batch) bool { return x.ShadeID == b.ShadeID && x.State == Released && x.ID < b.ID })
	if len(list) == 0 {
		return Batch{}, false
	}
	return list[len(list)-1], true
}

func (s *Service) lotsUsed(tx *store.Tx, batchID int64) map[int64][]int64 {
	out := map[int64][]int64{}
	for _, i := range s.items.List(tx, func(i Item) bool { return i.BatchID == batchID && i.Done() }) {
		out[i.MaterialID] = append(out[i.MaterialID], i.LotID)
	}
	return out
}

func has(list []int64, id int64) bool {
	for _, x := range list {
		if x == id {
			return true
		}
	}
	return false
}

func (s *Service) itemRows(tx *store.Tx, b Batch, prev map[int64][]int64) ([]ItemRow, error) {
	now := time.Now()
	var out []ItemRow
	for _, it := range s.items.List(tx, func(i Item) bool { return i.BatchID == b.ID }) {
		row := ItemRow{Item: it}
		var err error
		if row.Material, err = s.materials.Get(tx, it.MaterialID); err != nil {
			return nil, err
		}
		if it.Done() {
			if row.Lot, err = s.stock.Get(tx, it.LotID); err != nil {
				return nil, err
			}
		} else if b.State == Weighing {
			for _, l := range s.stock.List(tx, func(l StockLot) bool { return l.MaterialID == it.MaterialID && l.Usable(now) }) {
				row.Choices = append(row.Choices, LotChoice{l, forStrength(it.Base, l.Strength), has(prev[it.MaterialID], l.ID)})
			}
			// The lot of the last good batch first, then the one that expires first.
			sort.SliceStable(row.Choices, func(i, j int) bool {
				a, c := row.Choices[i], row.Choices[j]
				if a.Same != c.Same {
					return a.Same
				}
				if a.Lot.Expires.IsZero() != c.Lot.Expires.IsZero() {
					return !a.Lot.Expires.IsZero()
				}
				return a.Lot.Expires.Before(c.Lot.Expires)
			})
		}
		out = append(out, row)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, c := out[i], out[j]
		if a.Item.Round != c.Item.Round {
			return a.Item.Round < c.Item.Round
		}
		if a.Item.Dose != c.Item.Dose {
			return a.Item.Dose < c.Item.Dose
		}
		return a.Material.IsDye() && !c.Material.IsDye()
	})
	return out, nil
}

// compareLots lists everything that is not the same as in the last released
// lot. These are the first places to look when a shade does not repeat.
func (s *Service) compareLots(tx *store.Tx, v *BatchView, prev map[int64][]int64) error {
	p := v.Prev
	add := func(what, then, now string) {
		if then != now {
			v.Changes = append(v.Changes, Change{what, then, now})
		}
	}
	rec, err := s.recipes.Get(tx, p.RecipeID)
	if err != nil {
		return err
	}
	mach, err := s.machines.Get(tx, p.MachineID)
	if err != nil {
		return err
	}
	add("Recipe version", fmt.Sprint(rec.No), fmt.Sprint(v.Recipe.No))
	add("Machine", mach.Code, v.Machine.Code)
	add("Liquor ratio", "1:"+Num(p.Ratio), "1:"+Num(v.Batch.Ratio))
	if fill, was := v.Batch.Kg/v.Machine.KgMax*100, p.Kg/mach.KgMax*100; math.Abs(fill-was) > 15 {
		add("Load of the machine", Num(was)+" %", Num(fill)+" %")
	}
	for _, r := range v.Items {
		if r.Item.Round > 0 || !r.Item.Done() || has(prev[r.Material.ID], r.Item.LotID) {
			continue
		}
		then := "not used"
		if ids := prev[r.Material.ID]; len(ids) > 0 {
			l, err := s.stock.Get(tx, ids[0])
			if err != nil {
				return err
			}
			then = fmt.Sprintf("lot %s, %s %%", l.Lot, Num(l.Strength))
		}
		add(r.Material.Label(), then, fmt.Sprintf("lot %s, %s %%", r.Lot.Lot, Num(r.Item.Strength)))
	}
	if m, ok := s.lastMeasure(tx, p.ID); ok && v.HasLast {
		v.PrevDE, v.HasPDE = Compare(m.Mean, v.Last.Mean, v.Shade.Formula).DE, true
	}
	return nil
}

// advice proposes a shade addition from the effects measured in the
// laboratory.
func (s *Service) advice(tx *store.Tx, v *BatchView) error {
	if v.Batch.State != Deciding || !v.HasLast {
		return nil
	}
	lines, err := s.lineRows(tx, v.Recipe)
	if err != nil {
		return err
	}
	var effects []Effect
	v.CanSay = true
	for _, l := range lines {
		if !l.Material.IsDye() {
			continue
		}
		v.Rows = append(v.Rows, AdviceRow{Material: l.Material, Recipe: l.Line.Amount, Known: l.Line.Effect.known()})
		effects = append(effects, l.Line.Effect)
		v.CanSay = v.CanSay && l.Line.Effect.known()
	}
	if v.CanSay = v.CanSay && len(effects) > 0 && len(effects) <= 5; !v.CanSay {
		return nil
	}
	v.Advice = advise(v.Shade.Std, v.Last.Mean, effects, v.Shade.Formula)
	for i := range v.Rows {
		v.Rows[i].Relative = v.Advice.Steps[i]
		// The recipe is a laboratory amount, the addition is a bulk amount.
		v.Rows[i].Add = round6(math.Round(v.Rows[i].Recipe*v.Machine.Factor*v.Advice.Steps[i]) / 1e4)
	}
	return nil
}
