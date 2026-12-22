package domain

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"zenvosoft.com/dye-house-recipe-system/internal/platform/audit"
	"zenvosoft.com/dye-house-recipe-system/internal/platform/fault"
	"zenvosoft.com/dye-house-recipe-system/internal/platform/store"
)

// Service is the entry point to all operations.
type Service struct {
	db        *store.DB
	log       *audit.Log
	settings  *store.Table[Settings, *Settings]
	materials *store.Table[Material, *Material]
	stock     *store.Table[StockLot, *StockLot]
	machines  *store.Table[Machine, *Machine]
	programs  *store.Table[Program, *Program]
	shades    *store.Table[Shade, *Shade]
	recipes   *store.Table[Recipe, *Recipe]
	lines     *store.Table[Line, *Line]
	dips      *store.Table[Dip, *Dip]
	batches   *store.Table[Batch, *Batch]
	items     *store.Table[Item, *Item]
	measures  *store.Table[Measurement, *Measurement]
}

// New registers the tables.
func New(db *store.DB, log *audit.Log) *Service {
	return &Service{
		db: db, log: log,
		settings:  store.NewTable[Settings](db, "settings"),
		materials: store.NewTable[Material](db, "materials"),
		stock:     store.NewTable[StockLot](db, "stock_lots"),
		machines:  store.NewTable[Machine](db, "machines"),
		programs:  store.NewTable[Program](db, "programs"),
		shades:    store.NewTable[Shade](db, "shades"),
		recipes:   store.NewTable[Recipe](db, "recipes"),
		lines:     store.NewTable[Line](db, "recipe_lines"),
		dips:      store.NewTable[Dip](db, "lab_dips"),
		batches:   store.NewTable[Batch](db, "dye_lots"),
		items:     store.NewTable[Item](db, "items"),
		measures:  store.NewTable[Measurement](db, "measurements"),
	}
}

func (s *Service) rules(tx *store.Tx) Settings {
	if v, ok := s.settings.First(tx, nil); ok {
		return v
	}
	return defaults()
}

// Settings returns the settings.
func (s *Service) Settings() (v Settings, err error) {
	err = s.db.View(func(tx *store.Tx) error { v = s.rules(tx); return nil })
	return v, err
}

// SaveSettings replaces the settings.
func (s *Service) SaveSettings(actor string, v Settings) error {
	if v.DarkL >= v.LightL {
		return fault.Invalid("light_l", "The limit for light shades must be above the limit for dark shades.")
	}
	return s.db.Update(func(tx *store.Tx) error {
		old, exists := s.settings.First(tx, nil)
		var err error
		if exists {
			v.Meta = old.Meta
			err = s.settings.Update(tx, &v)
		} else {
			err = s.settings.Insert(tx, &v)
		}
		if err != nil {
			return err
		}
		return s.log.Add(tx, actor, "changed", "settings", v.ID, fmt.Sprintf("Dark below %s, light above %s, unlevel %s, %d places, weighing %s and %s %%", Num(v.DarkL), Num(v.LightL), Num(v.Unlevel), v.Places, Num(v.DyeTol), Num(v.AuxTol)))
	})
}

// SaveMaterial adds a material when m.ID is zero and changes it otherwise.
func (s *Service) SaveMaterial(actor string, m Material) (int64, error) {
	if m.Kind == Dye && m.Class == "" {
		return 0, fault.Invalid("class", "Choose the class of the dye.")
	}
	if m.Kind == Auxiliary {
		m.Class = ""
	}
	err := s.db.Update(func(tx *store.Tx) error {
		if _, dup := s.materials.First(tx, func(x Material) bool { return x.ID != m.ID && same(x.Code, m.Code) }); dup {
			return fault.Invalid("code", "Material %s already exists.", m.Code)
		}
		action := "changed"
		var err error
		if m.ID == 0 {
			action, m.Active = "created", true
			err = s.materials.Insert(tx, &m)
		} else {
			old, gerr := s.materials.Get(tx, m.ID)
			if gerr != nil {
				return gerr
			}
			if old.Kind != m.Kind {
				if _, used := s.lines.First(tx, func(l Line) bool { return l.MaterialID == m.ID }); used {
					return fault.Invalid("kind", "Recipes use this material. Its kind cannot change.")
				}
			}
			m.Meta = old.Meta
			err = s.materials.Update(tx, &m)
		}
		if err != nil {
			return err
		}
		return s.log.Add(tx, actor, action, "material", m.ID, fmt.Sprintf("%s, %s per kg", m.Label(), Num(m.Price)))
	})
	return m.ID, err
}

// MaterialRow is a material with its usable stock.
type MaterialRow struct {
	Material Material
	Left     float64 // kg that may be weighed
	Lots     int
	Waiting  int
}

// Materials lists materials by kind and code.
func (s *Service) Materials(search, kind string) (out []MaterialRow, err error) {
	search = strings.ToLower(search)
	now := time.Now()
	err = s.db.View(func(tx *store.Tx) error {
		for _, m := range s.materials.List(tx, func(m Material) bool {
			return (kind == "" || m.Kind == kind) && strings.Contains(strings.ToLower(m.Label()+" "+m.Class), search)
		}) {
			row := MaterialRow{Material: m}
			for _, l := range s.stock.List(tx, func(l StockLot) bool { return l.MaterialID == m.ID }) {
				if l.Usable(now) {
					row.Left += l.Left
					row.Lots++
				}
				if l.State == LotWaiting {
					row.Waiting++
				}
			}
			out = append(out, row)
		}
		return nil
	})
	sort.SliceStable(out, func(i, j int) bool {
		if a, b := out[i].Material, out[j].Material; a.Kind != b.Kind {
			return a.Kind == Dye
		} else {
			return a.Code < b.Code
		}
	})
	return out, err
}

// MaterialView is a material page.
type MaterialView struct {
	Material Material
	Lots     []StockLot // newest first
	Recipes  []RecipeRow
	History  []audit.Entry
}

// RecipeRow is a recipe with its shade.
type RecipeRow struct {
	Recipe Recipe
	Shade  Shade
	Amount float64
	Unit   string
}

// UnitText is the display name of the unit.
func (r RecipeRow) UnitText() string { return UnitLabel(r.Unit) }

// MaterialDetail loads a material page.
func (s *Service) MaterialDetail(id int64) (v MaterialView, err error) {
	err = s.db.View(func(tx *store.Tx) error {
		if v.Material, err = s.materials.Get(tx, id); err != nil {
			return err
		}
		list := s.stock.List(tx, func(l StockLot) bool { return l.MaterialID == id })
		for i := len(list) - 1; i >= 0; i-- {
			v.Lots = append(v.Lots, list[i])
		}
		for _, l := range s.lines.List(tx, func(l Line) bool { return l.MaterialID == id }) {
			r, err := s.recipes.Get(tx, l.RecipeID)
			if err != nil {
				return err
			}
			if r.State != Approved {
				continue
			}
			sh, err := s.shades.Get(tx, r.ShadeID)
			if err != nil {
				return err
			}
			v.Recipes = append(v.Recipes, RecipeRow{r, sh, l.Amount, l.Unit})
		}
		v.History = s.log.For(tx, "material", id)
		return nil
	})
	return v, err
}

// ReceiveLot adds a delivered lot. It waits until its strength is approved.
func (s *Service) ReceiveLot(actor string, l StockLot) error {
	return s.db.Update(func(tx *store.Tx) error {
		m, err := s.materials.Get(tx, l.MaterialID)
		if err != nil {
			return err
		}
		if !m.Active {
			return fault.Invalid("", "%s is not in use.", m.Code)
		}
		if _, dup := s.stock.First(tx, func(x StockLot) bool { return x.MaterialID == m.ID && same(x.Lot, l.Lot) }); dup {
			return fault.Invalid("lot", "Lot %s of %s already exists.", l.Lot, m.Code)
		}
		l.Left, l.State, l.Strength = l.Received, LotWaiting, 100
		if err := s.stock.Insert(tx, &l); err != nil {
			return err
		}
		return s.log.Add(tx, actor, "received lot", "material", m.ID, fmt.Sprintf("%s, %s kg", l.Lot, trim(l.Received, 3)))
	})
}

// JudgeLot sets strength and state of a lot after the laboratory check.
func (s *Service) JudgeLot(actor string, id int64, strength float64, state, note string) (int64, error) {
	var material int64
	if state == LotBlocked && note == "" {
		return 0, fault.Invalid("note", "Give the reason for blocking the lot.")
	}
	err := s.db.Update(func(tx *store.Tx) error {
		l, err := s.stock.Get(tx, id)
		if err != nil {
			return err
		}
		material = l.MaterialID
		old := l
		l.Strength, l.State, l.Note = strength, state, note
		if err := s.stock.Update(tx, &l); err != nil {
			return err
		}
		return s.log.Add(tx, actor, "judged lot", "material", l.MaterialID, fmt.Sprintf("%s: %s, strength %s %% (was %s, %s %%) %s", l.Lot, state, Num(strength), old.State, Num(old.Strength), note))
	})
	return material, err
}

// CountLot corrects the remaining weight after a stock count.
func (s *Service) CountLot(actor string, id int64, left float64) (int64, error) {
	var material int64
	err := s.db.Update(func(tx *store.Tx) error {
		l, err := s.stock.Get(tx, id)
		if err != nil {
			return err
		}
		material = l.MaterialID
		old := l.Left
		l.Left = left
		if err := s.stock.Update(tx, &l); err != nil {
			return err
		}
		return s.log.Add(tx, actor, "counted lot", "material", l.MaterialID, fmt.Sprintf("%s: %s kg, was %s kg", l.Lot, trim(left, 3), trim(old, 3)))
	})
	return material, err
}

// SaveMachine adds a machine when m.ID is zero and changes it otherwise.
func (s *Service) SaveMachine(actor string, m Machine) error {
	if m.KgMin >= m.KgMax {
		return fault.Invalid("kg_max", "The largest load must be above the smallest.")
	}
	if m.LMin >= m.LMax {
		return fault.Invalid("l_max", "The largest liquor volume must be above the smallest.")
	}
	return s.db.Update(func(tx *store.Tx) error {
		if _, dup := s.machines.First(tx, func(x Machine) bool { return x.ID != m.ID && same(x.Code, m.Code) }); dup {
			return fault.Invalid("code", "Machine %s already exists.", m.Code)
		}
		action := "changed"
		var err error
		if m.ID == 0 {
			action, m.Active = "created", true
			err = s.machines.Insert(tx, &m)
		} else {
			old, gerr := s.machines.Get(tx, m.ID)
			if gerr != nil {
				return gerr
			}
			if !m.Active {
				if b, busy := s.batches.First(tx, func(b Batch) bool { return b.MachineID == m.ID && b.Open() }); busy {
					return fault.Invalid("active", "Dye lot %s is planned on this machine.", b.Code)
				}
			}
			m.Meta, m.CleanedAt, m.CleanedBy = old.Meta, old.CleanedAt, old.CleanedBy
			err = s.machines.Update(tx, &m)
		}
		if err != nil {
			return err
		}
		return s.log.Add(tx, actor, action, "machine", m.ID, fmt.Sprintf("%s, %s to %s kg, dye factor %s %%", m.Label(), Num(m.KgMin), Num(m.KgMax), Num(m.Factor)))
	})
}

// CleanMachine records a boil-out.
func (s *Service) CleanMachine(actor string, id int64) error {
	return s.db.Update(func(tx *store.Tx) error {
		m, err := s.machines.Get(tx, id)
		if err != nil {
			return err
		}
		if b, busy := s.running(tx, id); busy {
			return fault.Invalid("", "Dye lot %s is in %s.", b.Code, m.Code)
		}
		m.CleanedAt, m.CleanedBy = time.Now().UTC(), actor
		if err := s.machines.Update(tx, &m); err != nil {
			return err
		}
		return s.log.Add(tx, actor, "cleaned", "machine", id, m.Label())
	})
}

func (s *Service) running(tx *store.Tx, machineID int64) (Batch, bool) {
	return s.batches.First(tx, func(b Batch) bool { return b.MachineID == machineID && b.State == Dyeing })
}

// soiled returns the last dark lot dyed on a machine since it was cleaned.
func (s *Service) soiled(tx *store.Tx, m Machine) (Batch, Shade, bool) {
	r := s.rules(tx)
	var last Batch
	for _, b := range s.batches.List(tx, func(b Batch) bool { return b.MachineID == m.ID && b.StartedAt.After(m.CleanedAt) }) {
		sh, err := s.shades.Get(tx, b.ShadeID)
		if err == nil && sh.Std.L < r.DarkL && b.StartedAt.After(last.StartedAt) {
			last = b
		}
	}
	if last.ID == 0 {
		return last, Shade{}, false
	}
	sh, _ := s.shades.Get(tx, last.ShadeID)
	return last, sh, true
}

// MachineRow is a machine with its present state.
type MachineRow struct {
	Machine Machine
	Now     Batch
	Busy    bool
	Shade   Shade
	Percent float64 // of the planned program time
	Dirty   bool
	Dark    Batch
}

// Machines lists machines by code.
func (s *Service) Machines(activeOnly bool) (out []MachineRow, err error) {
	err = s.db.View(func(tx *store.Tx) error {
		for _, m := range s.machines.List(tx, func(m Machine) bool { return !activeOnly || m.Active }) {
			row := MachineRow{Machine: m}
			row.Dark, _, row.Dirty = s.soiled(tx, m)
			if row.Now, row.Busy = s.running(tx, m.ID); row.Busy {
				if row.Shade, err = s.shades.Get(tx, row.Now.ShadeID); err != nil {
					return err
				}
				rec, err := s.recipes.Get(tx, row.Now.RecipeID)
				if err != nil {
					return err
				}
				p, err := s.programs.Get(tx, rec.ProgramID)
				if err != nil {
					return err
				}
				if n := p.Minutes(); n > 0 {
					row.Percent = min(time.Since(row.Now.StartedAt).Minutes()/n*100, 100)
				}
			}
			out = append(out, row)
		}
		return nil
	})
	sort.SliceStable(out, func(i, j int) bool { return out[i].Machine.Code < out[j].Machine.Code })
	return out, err
}

// Machine returns one machine.
func (s *Service) Machine(id int64) (m Machine, err error) {
	err = s.db.View(func(tx *store.Tx) error { m, err = s.machines.Get(tx, id); return err })
	return m, err
}

// SaveProgram adds a program when p.ID is zero and changes it otherwise. A
// program used by an approved recipe is frozen, because it is part of it.
func (s *Service) SaveProgram(actor string, p Program) (int64, error) {
	if len(p.Steps) == 0 {
		return 0, fault.Invalid("step_name_1", "Enter at least one step.")
	}
	seen := map[int]bool{}
	for i, x := range p.Steps {
		if x.Dose > 0 && seen[x.Dose] {
			return 0, fault.Invalid(fmt.Sprintf("step_dose_%d", i+1), "Dosing stage %d is used twice.", x.Dose)
		}
		seen[x.Dose] = true
	}
	err := s.db.Update(func(tx *store.Tx) error {
		if _, dup := s.programs.First(tx, func(x Program) bool { return x.ID != p.ID && same(x.Code, p.Code) }); dup {
			return fault.Invalid("code", "Program %s already exists.", p.Code)
		}
		action := "changed"
		var err error
		if p.ID == 0 {
			action, p.Active = "created", true
			err = s.programs.Insert(tx, &p)
		} else {
			old, gerr := s.programs.Get(tx, p.ID)
			if gerr != nil {
				return gerr
			}
			if _, used := s.recipes.First(tx, func(r Recipe) bool { return r.ProgramID == p.ID && r.State != Draft }); used && !sameCurve(old, p) {
				return fault.Invalid("", "Approved recipes use %s. Its curve cannot change. Add a new program.", old.Code)
			}
			p.Meta = old.Meta
			err = s.programs.Update(tx, &p)
		}
		if err != nil {
			return err
		}
		return s.log.Add(tx, actor, action, "program", p.ID, fmt.Sprintf("%s, %d steps, %s min", p.Label(), len(p.Steps), Num(p.Minutes())))
	})
	return p.ID, err
}

func sameCurve(a, b Program) bool {
	if a.StartT != b.StartT || len(a.Steps) != len(b.Steps) {
		return false
	}
	for i := range a.Steps {
		if a.Steps[i] != b.Steps[i] {
			return false
		}
	}
	return true
}

// Programs lists programs by code.
func (s *Service) Programs(activeOnly bool) (out []Program, err error) {
	err = s.db.View(func(tx *store.Tx) error {
		out = s.programs.List(tx, func(p Program) bool { return !activeOnly || p.Active })
		return nil
	})
	sort.SliceStable(out, func(i, j int) bool { return out[i].Code < out[j].Code })
	return out, err
}

// Program returns one program.
func (s *Service) Program(id int64) (p Program, err error) {
	err = s.db.View(func(tx *store.Tx) error { p, err = s.programs.Get(tx, id); return err })
	return p, err
}
