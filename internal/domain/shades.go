package domain

import (
	"encoding/csv"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"zenvosoft.com/dye-house-recipe-system/internal/platform/audit"
	"zenvosoft.com/dye-house-recipe-system/internal/platform/fault"
	"zenvosoft.com/dye-house-recipe-system/internal/platform/store"
)

func checkLab(x Lab) error {
	if x.L < 0 || x.L > 100 {
		return fault.Invalid("l", "L* must be between 0 and 100.")
	}
	if x.A < -128 || x.A > 128 || x.B < -128 || x.B > 128 {
		return fault.Invalid("a", "a* and b* must be between -128 and 128.")
	}
	return nil
}

func (s *Service) approvedRecipe(tx *store.Tx, shadeID int64) (Recipe, bool) {
	return s.recipes.First(tx, func(r Recipe) bool { return r.ShadeID == shadeID && r.State == Approved })
}

// SaveShade adds a shade when x.ID is zero and changes it otherwise.
func (s *Service) SaveShade(actor string, x Shade) (int64, error) {
	if err := checkLab(x.Std); err != nil {
		return 0, err
	}
	err := s.db.Update(func(tx *store.Tx) error {
		if x.ID == 0 {
			return s.insertShade(tx, actor, &x)
		}
		old, err := s.shades.Get(tx, x.ID)
		if err != nil {
			return err
		}
		if err := s.uniqueShade(tx, x); err != nil {
			return err
		}
		if old.Std != x.Std || old.Formula != x.Formula || !same(old.Conditions, x.Conditions) {
			if r, ok := s.approvedRecipe(tx, x.ID); ok {
				return fault.Invalid("l", "Recipe version %d was approved against this standard. Withdraw it before you change the colour, formula or measuring conditions.", r.No)
			}
		}
		x.Meta = old.Meta
		if err := s.shades.Update(tx, &x); err != nil {
			return err
		}
		return s.log.Add(tx, actor, "changed", "shade", x.ID, fmt.Sprintf("%s, %s, tolerance %s", x.Label(), x.Std, Num(x.Tolerance)))
	})
	return x.ID, err
}

func (s *Service) uniqueShade(tx *store.Tx, x Shade) error {
	if _, dup := s.shades.First(tx, func(y Shade) bool {
		return y.ID != x.ID && same(y.Number, x.Number) && same(y.Substrate, x.Substrate)
	}); dup {
		return fault.Invalid("number", "Shade %s on %s already exists.", x.Number, x.Substrate)
	}
	return nil
}

func (s *Service) insertShade(tx *store.Tx, actor string, x *Shade) error {
	if err := s.uniqueShade(tx, *x); err != nil {
		return err
	}
	x.Active = true
	if err := s.shades.Insert(tx, x); err != nil {
		return err
	}
	return s.log.Add(tx, actor, "created", "shade", x.ID, fmt.Sprintf("%s on %s, %s", x.Label(), x.Substrate, x.Std))
}

// ImportShades adds shades from rows: number, name, customer, substrate, L*,
// a*, b*, tolerance. Every row is stored or none.
func (s *Service) ImportShades(actor, raw, conditions, formula string) (int, error) {
	raw = strings.TrimSpace(strings.TrimPrefix(raw, "\ufeff"))
	rd := csv.NewReader(strings.NewReader(raw))
	if first, _, _ := strings.Cut(raw, "\n"); strings.Contains(first, ";") {
		rd.Comma = ';'
	}
	rd.FieldsPerRecord, rd.TrimLeadingSpace = 8, true
	rows, err := rd.ReadAll()
	if err != nil {
		return 0, fault.Invalid("text", "Every row needs 8 columns: %v.", err)
	}
	if len(rows) > 0 && same(rows[0][0], "number") {
		rows = rows[1:]
	}
	if len(rows) == 0 || len(rows) > 2000 {
		return 0, fault.Invalid("text", "The file must have 1 to 2000 shades.")
	}
	err = s.db.Update(func(tx *store.Tx) error {
		for i, r := range rows {
			var v [4]float64
			for k := range v {
				cell := strings.TrimSpace(r[4+k])
				if rd.Comma == ';' {
					cell = strings.ReplaceAll(cell, ",", ".")
				}
				n, err := strconv.ParseFloat(cell, 64)
				if err != nil {
					return fault.Invalid("text", "Shade %d: %q is not a number.", i+1, r[4+k])
				}
				v[k] = n
			}
			x := Shade{Number: strings.TrimSpace(r[0]), Name: strings.TrimSpace(r[1]), Customer: strings.TrimSpace(r[2]), Substrate: strings.TrimSpace(r[3]),
				Std: Lab{v[0], v[1], v[2]}, Tolerance: v[3], Conditions: conditions, Formula: formula}
			if x.Number == "" || x.Name == "" || x.Substrate == "" || !(x.Tolerance > 0 && x.Tolerance <= 10) || len(r[0]) > 40 || len(r[1]) > 80 || len(r[2]) > 80 || len(r[3]) > 80 {
				return fault.Invalid("text", "Shade %d: number, name and substrate are needed, and a tolerance above 0 up to 10.", i+1)
			}
			err := checkLab(x.Std)
			if err == nil {
				err = s.insertShade(tx, actor, &x)
			}
			if f, ok := fault.As(err); ok {
				return fault.Invalid("text", "Shade %d: %s", i+1, f.Message)
			} else if err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return len(rows), nil
}

// ShadeRow is a shade in a list.
type ShadeRow struct {
	Shade    Shade
	Approved Recipe
	Ready    bool
	Lots     int
	LastDE   float64
	HasLast  bool
}

// Shades lists shades by number.
func (s *Service) Shades(search string, readyOnly bool) (out []ShadeRow, err error) {
	search = strings.ToLower(search)
	err = s.db.View(func(tx *store.Tx) error {
		for _, x := range s.shades.List(tx, func(x Shade) bool {
			return strings.Contains(strings.ToLower(x.Label()+" "+x.Customer+" "+x.Substrate), search) && (!readyOnly || x.Active)
		}) {
			row := ShadeRow{Shade: x}
			row.Approved, row.Ready = s.approvedRecipe(tx, x.ID)
			if readyOnly && !row.Ready {
				continue
			}
			for _, b := range s.batches.List(tx, func(b Batch) bool { return b.ShadeID == x.ID && b.State != Cancelled }) {
				row.Lots++
				if m, ok := s.lastMeasure(tx, b.ID); ok {
					row.LastDE, row.HasLast = m.DE, true
				}
			}
			out = append(out, row)
		}
		return nil
	})
	sort.SliceStable(out, func(i, j int) bool { return out[i].Shade.Number < out[j].Shade.Number })
	return out, err
}

// ShadeView is a shade page.
type ShadeView struct {
	Shade   Shade
	Recipes []Recipe // newest first
	Lots    []LotResult
	Repeat  Repeat
	History []audit.Entry
}

// LotResult is a dye lot with its last measurement.
type LotResult struct {
	Batch   Batch
	Machine Machine
	Shade   Shade
	M       Measurement
	Has     bool
	Diff    Diff
}

// Repeat describes how well a shade repeats over its released lots.
type Repeat struct {
	N       int
	Mean    Lab
	Bias    float64 // difference of the mean from the standard
	BiasTxt string
	MCDM    float64 // mean colour difference of the lots from their mean
	Range   float64 // largest difference between two lots
}

// repeat calculates the repeatability of released lots. The mean colour
// difference from the mean (MCDM) shows scatter, the bias shows an offset
// that a new recipe version can remove.
func repeat(sh Shade, list []LotResult) Repeat {
	var colours []Lab
	for _, r := range list {
		if r.Has && r.Batch.State == Released {
			colours = append(colours, r.M.Mean)
		}
	}
	out := Repeat{N: len(colours)}
	if out.N == 0 {
		return out
	}
	out.Mean = average(colours)
	d := Compare(sh.Std, out.Mean, sh.Formula)
	out.Bias, out.BiasTxt = d.DE, d.Words
	for _, c := range colours {
		out.MCDM += Compare(out.Mean, c, sh.Formula).DE / float64(out.N)
	}
	out.Range = spread(colours, sh.Formula)
	return out
}

func (s *Service) lotResults(tx *store.Tx, sh Shade) ([]LotResult, error) {
	var out []LotResult
	for _, b := range s.batches.List(tx, func(b Batch) bool { return b.ShadeID == sh.ID && b.State != Cancelled }) {
		m, err := s.machines.Get(tx, b.MachineID)
		if err != nil {
			return nil, err
		}
		r := LotResult{Batch: b, Machine: m, Shade: sh}
		if r.M, r.Has = s.lastMeasure(tx, b.ID); r.Has {
			r.Diff = Compare(sh.Std, r.M.Mean, sh.Formula)
		}
		out = append(out, r)
	}
	return out, nil
}

// ShadeDetail loads a shade page.
func (s *Service) ShadeDetail(id int64) (v ShadeView, err error) {
	err = s.db.View(func(tx *store.Tx) error {
		if v.Shade, err = s.shades.Get(tx, id); err != nil {
			return err
		}
		v.Recipes = s.recipes.List(tx, func(r Recipe) bool { return r.ShadeID == id })
		sort.SliceStable(v.Recipes, func(i, j int) bool { return v.Recipes[i].No > v.Recipes[j].No })
		if v.Lots, err = s.lotResults(tx, v.Shade); err != nil {
			return err
		}
		v.Repeat = repeat(v.Shade, v.Lots)
		v.History = s.log.For(tx, "shade", id)
		return nil
	})
	return v, err
}

func (s *Service) nextNo(tx *store.Tx, shadeID int64) int {
	no := 1
	for _, r := range s.recipes.List(tx, func(r Recipe) bool { return r.ShadeID == shadeID }) {
		no = max(no, r.No+1)
	}
	return no
}

// AddRecipe adds a draft version and can copy the lines of an earlier one.
func (s *Service) AddRecipe(actor string, r Recipe, copyFrom int64) (int64, error) {
	err := s.db.Update(func(tx *store.Tx) error {
		sh, err := s.shades.Get(tx, r.ShadeID)
		if err != nil {
			return err
		}
		if !sh.Active {
			return fault.Invalid("", "Shade %s is not in use.", sh.Number)
		}
		if p, err := s.programs.Get(tx, r.ProgramID); err != nil || !p.Active {
			return fault.Invalid("program_id", "Choose an active program.")
		}
		r.No, r.State, r.CreatedBy = s.nextNo(tx, sh.ID), Draft, actor
		if err := s.recipes.Insert(tx, &r); err != nil {
			return err
		}
		if copyFrom != 0 {
			src, err := s.recipes.Get(tx, copyFrom)
			if err != nil {
				return fault.Invalid("copy_from", "Choose a version from the list.")
			}
			for _, l := range s.lines.List(tx, func(l Line) bool { return l.RecipeID == src.ID }) {
				l.RecipeID = r.ID
				if err := s.lines.Insert(tx, &l); err != nil {
					return err
				}
			}
		}
		return s.log.Add(tx, actor, "created", "recipe", r.ID, fmt.Sprintf("%s version %d: %s", sh.Number, r.No, r.Reason))
	})
	return r.ID, err
}

// RecipeFromBatch makes a draft version with the amounts that were really
// needed: the recipe plus all corrections of a released dye lot.
func (s *Service) RecipeFromBatch(actor string, batchID int64) (int64, error) {
	var id int64
	err := s.db.Update(func(tx *store.Tx) error {
		b, err := s.batches.Get(tx, batchID)
		if err != nil {
			return err
		}
		if b.State != Released || b.Round == 0 {
			return fault.Invalid("", "Only a released dye lot with a correction gives a new version.")
		}
		old, err := s.recipes.Get(tx, b.RecipeID)
		if err != nil {
			return err
		}
		m, err := s.machines.Get(tx, b.MachineID)
		if err != nil {
			return err
		}
		r := Recipe{ShadeID: b.ShadeID, No: s.nextNo(tx, b.ShadeID), State: Draft, ProgramID: old.ProgramID, Ratio: old.Ratio, CreatedBy: actor, Reason: fmt.Sprintf("Version %d with the corrections of dye lot %s", old.No, b.Code)}
		if err := s.recipes.Insert(tx, &r); err != nil {
			return err
		}
		id = r.ID
		lines := s.lines.List(tx, func(l Line) bool { return l.RecipeID == old.ID })
		for _, it := range s.items.List(tx, func(i Item) bool { return i.BatchID == b.ID && i.Round > 0 && i.Unit == PerWeight }) {
			mat, err := s.materials.Get(tx, it.MaterialID)
			if err != nil {
				return err
			}
			if !mat.IsDye() {
				continue
			}
			// Corrections are bulk amounts; the machine factor turns them
			// back into laboratory amounts.
			add, found := it.Amount*100/m.Factor, false
			for i := range lines {
				if lines[i].MaterialID == it.MaterialID && lines[i].Unit == PerWeight {
					lines[i].Amount += add
					found = true
					break
				}
			}
			if !found {
				lines = append(lines, Line{MaterialID: it.MaterialID, Amount: add, Unit: PerWeight, Dose: it.Dose})
			}
		}
		for _, l := range lines {
			l.RecipeID, l.Amount = r.ID, round6(l.Amount)
			if err := s.lines.Insert(tx, &l); err != nil {
				return err
			}
		}
		return s.log.Add(tx, actor, "created", "recipe", r.ID, r.Reason)
	})
	return id, err
}

func (s *Service) draft(tx *store.Tx, id int64) (Recipe, error) {
	r, err := s.recipes.Get(tx, id)
	if err == nil && r.State != Draft {
		return r, fault.Invalid("", "Version %d is %s and cannot change. Add a new version.", r.No, r.State)
	}
	return r, err
}

// SaveLine adds or changes a line of a draft recipe. A change makes earlier
// laboratory dips worthless, so they no longer count.
func (s *Service) SaveLine(actor string, l Line) (int64, error) {
	err := s.db.Update(func(tx *store.Tx) error {
		if l.ID != 0 {
			old, err := s.lines.Get(tx, l.ID)
			if err != nil {
				return err
			}
			l.Meta, l.RecipeID = old.Meta, old.RecipeID
		}
		r, err := s.draft(tx, l.RecipeID)
		if err != nil {
			return err
		}
		m, err := s.materials.Get(tx, l.MaterialID)
		if err != nil || !m.Active {
			return fault.Invalid("material_id", "Choose an active material.")
		}
		if _, dup := s.lines.First(tx, func(x Line) bool {
			return x.ID != l.ID && x.RecipeID == r.ID && x.MaterialID == m.ID && (m.IsDye() || x.Dose == l.Dose)
		}); dup {
			return fault.Invalid("material_id", "%s is already in this recipe.", m.Code)
		}
		if m.IsDye() {
			if l.Unit != PerWeight {
				return fault.Invalid("unit", "Dyes are given in %% on weight of fabric.")
			}
			if l.Amount > 15 {
				return fault.Invalid("amount", "More than 15 %% of one dye is not plausible.")
			}
		} else {
			l.Effect = Effect{}
		}
		if l.ID == 0 {
			err = s.lines.Insert(tx, &l)
		} else {
			err = s.lines.Update(tx, &l)
		}
		if err != nil {
			return err
		}
		if err := s.spoilDips(tx, r.ID); err != nil {
			return err
		}
		return s.log.Add(tx, actor, "set line", "recipe", r.ID, fmt.Sprintf("%s %s %s, dosing %d", m.Code, trim(l.Amount, 4), l.UnitText(), l.Dose))
	})
	return l.RecipeID, err
}

func (s *Service) spoilDips(tx *store.Tx, recipeID int64) error {
	for _, d := range s.dips.List(tx, func(d Dip) bool { return d.RecipeID == recipeID && d.Pass }) {
		d.Pass, d.Old = false, true
		if err := s.dips.Update(tx, &d); err != nil {
			return err
		}
	}
	return nil
}

// Line returns one recipe line with its recipe.
func (s *Service) Line(id int64) (l Line, r Recipe, err error) {
	err = s.db.View(func(tx *store.Tx) error {
		if l, err = s.lines.Get(tx, id); err != nil {
			return err
		}
		r, err = s.recipes.Get(tx, l.RecipeID)
		return err
	})
	return l, r, err
}

// DeleteLine removes a line from a draft recipe.
func (s *Service) DeleteLine(actor string, id int64) (int64, error) {
	var recipe int64
	err := s.db.Update(func(tx *store.Tx) error {
		l, err := s.lines.Get(tx, id)
		if err != nil {
			return err
		}
		recipe = l.RecipeID
		if _, err := s.draft(tx, recipe); err != nil {
			return err
		}
		m, err := s.materials.Get(tx, l.MaterialID)
		if err != nil {
			return err
		}
		if err := s.lines.Delete(tx, id); err != nil {
			return err
		}
		if err := s.spoilDips(tx, recipe); err != nil {
			return err
		}
		return s.log.Add(tx, actor, "removed line", "recipe", recipe, m.Code)
	})
	return recipe, err
}

// AddDip records the colour of a laboratory dyeing.
func (s *Service) AddDip(actor string, recipeID int64, colour Lab, note string) (Dip, error) {
	d := Dip{RecipeID: recipeID, Colour: colour, Note: note, By: actor}
	if err := checkLab(colour); err != nil {
		return d, err
	}
	err := s.db.Update(func(tx *store.Tx) error {
		r, err := s.draft(tx, recipeID)
		if err != nil {
			return err
		}
		sh, err := s.shades.Get(tx, r.ShadeID)
		if err != nil {
			return err
		}
		if _, ok := s.lines.First(tx, func(l Line) bool { return l.RecipeID == recipeID }); !ok {
			return fault.Invalid("", "Enter the recipe lines before a laboratory dip.")
		}
		x := Compare(sh.Std, colour, sh.Formula)
		d.DE, d.Words, d.Pass = x.DE, x.Words, within(x.DE, sh.Tolerance)
		if err := s.dips.Insert(tx, &d); err != nil {
			return err
		}
		return s.log.Add(tx, actor, "laboratory dip", "recipe", recipeID, fmt.Sprintf("%s, %s %.2f, %s", colour, FormulaLabel(sh.Formula), d.DE, d.Words))
	})
	return d, err
}

// within compares two-decimal values, as they are shown and printed.
func within(de, tolerance float64) bool { return round2(de) <= tolerance }

// Approve releases a draft recipe for production. The version before it is
// superseded; dye lots that are already planned keep it.
func (s *Service) Approve(actor string, id int64) error {
	return s.db.Update(func(tx *store.Tx) error {
		r, err := s.draft(tx, id)
		if err != nil {
			return err
		}
		p, err := s.programs.Get(tx, r.ProgramID)
		if err != nil {
			return err
		}
		doses := map[int]bool{}
		for _, x := range p.Steps {
			doses[x.Dose] = true
		}
		dyes := 0
		for _, l := range s.lines.List(tx, func(l Line) bool { return l.RecipeID == id }) {
			m, err := s.materials.Get(tx, l.MaterialID)
			if err != nil {
				return err
			}
			if m.IsDye() {
				dyes++
			}
			if !doses[l.Dose] {
				return fault.Invalid("", "%s is added at dosing stage %d, but program %s has no such stage.", m.Code, l.Dose, p.Code)
			}
		}
		if dyes == 0 {
			return fault.Invalid("", "The recipe has no dye.")
		}
		list := s.dips.List(tx, func(d Dip) bool { return d.RecipeID == id })
		if len(list) == 0 || !list[len(list)-1].Pass {
			return fault.Invalid("", "The last laboratory dip of this version must be within tolerance.")
		}
		if old, ok := s.approvedRecipe(tx, r.ShadeID); ok {
			old.State = Superseded
			if err := s.recipes.Update(tx, &old); err != nil {
				return err
			}
			if err := s.log.Add(tx, actor, "superseded", "recipe", old.ID, fmt.Sprintf("By version %d", r.No)); err != nil {
				return err
			}
		}
		r.State, r.ApprovedBy, r.ApprovedAt = Approved, actor, time.Now().UTC()
		if err := s.recipes.Update(tx, &r); err != nil {
			return err
		}
		return s.log.Add(tx, actor, "approved", "recipe", id, fmt.Sprintf("Version %d", r.No))
	})
}

// Withdraw stops an approved or draft recipe.
func (s *Service) Withdraw(actor string, id int64, reason string) error {
	if reason == "" {
		return fault.Invalid("reason", "Give the reason.")
	}
	return s.db.Update(func(tx *store.Tx) error {
		r, err := s.recipes.Get(tx, id)
		if err != nil {
			return err
		}
		if r.State != Approved && r.State != Draft {
			return fault.Invalid("", "Version %d is already %s.", r.No, r.State)
		}
		r.State = Withdrawn
		if err := s.recipes.Update(tx, &r); err != nil {
			return err
		}
		return s.log.Add(tx, actor, "withdrawn", "recipe", id, reason)
	})
}

// LineRow is a line with its material and cost.
type LineRow struct {
	Line     Line
	Material Material
	Cost     float64 // per kg of fabric
}

// RecipeView is a recipe page.
type RecipeView struct {
	Recipe  Recipe
	Shade   Shade
	Program Program
	Lines   []LineRow
	Dips    []Dip // newest first
	Depth   float64
	Cost    float64
	Lots    int
	History []audit.Entry
}

func (s *Service) lineRows(tx *store.Tx, r Recipe) ([]LineRow, error) {
	var out []LineRow
	for _, l := range s.lines.List(tx, func(l Line) bool { return l.RecipeID == r.ID }) {
		m, err := s.materials.Get(tx, l.MaterialID)
		if err != nil {
			return nil, err
		}
		grams := l.Amount * 10 // per kg of fabric
		if l.Unit == PerLitre {
			grams = l.Amount * r.Ratio
		}
		out = append(out, LineRow{l, m, grams / 1000 * m.Price})
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Line.Dose != b.Line.Dose {
			return a.Line.Dose < b.Line.Dose
		}
		return a.Material.IsDye() && !b.Material.IsDye()
	})
	return out, nil
}

// RecipeDetail loads a recipe page.
func (s *Service) RecipeDetail(id int64) (v RecipeView, err error) {
	err = s.db.View(func(tx *store.Tx) error {
		if v.Recipe, err = s.recipes.Get(tx, id); err != nil {
			return err
		}
		if v.Shade, err = s.shades.Get(tx, v.Recipe.ShadeID); err != nil {
			return err
		}
		if v.Program, err = s.programs.Get(tx, v.Recipe.ProgramID); err != nil {
			return err
		}
		if v.Lines, err = s.lineRows(tx, v.Recipe); err != nil {
			return err
		}
		for _, l := range v.Lines {
			v.Cost += l.Cost
			if l.Material.IsDye() {
				v.Depth += l.Line.Amount
			}
		}
		list := s.dips.List(tx, func(d Dip) bool { return d.RecipeID == id })
		for i := len(list) - 1; i >= 0; i-- {
			v.Dips = append(v.Dips, list[i])
		}
		v.Lots = s.batches.Count(tx, func(b Batch) bool { return b.RecipeID == id })
		v.History = s.log.For(tx, "recipe", id)
		return nil
	})
	return v, err
}
