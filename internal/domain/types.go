// Package domain holds the dye house records, rules and calculations.
package domain

import (
	"fmt"
	"math"
	"strings"
	"time"

	"zenvosoft.com/dye-house-recipe-system/internal/platform/store"
)

// Settings apply to the whole dye house.
type Settings struct {
	store.Meta
	Site      string  `json:"site"`
	DarkL     float64 `json:"dark_l"`     // a shade with L* below this soils the machine
	LightL    float64 `json:"light_l"`    // a shade with L* above this needs a clean machine
	Unlevel   float64 `json:"unlevel"`    // largest accepted difference between places
	Places    int     `json:"places"`     // least number of measured places per lot
	DyeTol    float64 `json:"dye_tol"`    // weighing tolerance for dyes, %
	AuxTol    float64 `json:"aux_tol"`    // weighing tolerance for auxiliaries, %
	LiquorTol float64 `json:"liquor_tol"` // accepted change of the liquor ratio against the recipe, %
}

func defaults() Settings {
	return Settings{DarkL: 35, LightL: 65, Unlevel: 0.6, Places: 3, DyeTol: 0.5, AuxTol: 2, LiquorTol: 25}
}

// Material kinds.
const (
	Dye       = "dye"
	Auxiliary = "aux"
)

// DyeClasses are the classes of dye that can be chosen.
var DyeClasses = []string{"Reactive", "Disperse", "Acid", "Direct", "Vat", "Sulphur", "Basic", "Metal complex", "Pigment", "Other"}

// Material is a dye or an auxiliary such as salt, alkali or leveller.
type Material struct {
	store.Meta
	Code   string  `json:"code"`
	Name   string  `json:"name"`
	Kind   string  `json:"kind"`
	Class  string  `json:"class"`
	Price  float64 `json:"price"` // per kg
	Active bool    `json:"active"`
}

// Label names the material in lists.
func (m Material) Label() string { return m.Code + " " + m.Name }

// IsDye reports whether the material is a dye.
func (m Material) IsDye() bool { return m.Kind == Dye }

// Stock lot states.
const (
	LotWaiting = "waiting" // strength not checked
	LotGood    = "approved"
	LotBlocked = "blocked"
)

// StockLot is a delivered lot of a material.
type StockLot struct {
	store.Meta
	MaterialID int64     `json:"material_id"`
	Lot        string    `json:"lot"`
	Strength   float64   `json:"strength"` // % of the laboratory standard
	Received   float64   `json:"received"` // kg
	Left       float64   `json:"left"`     // kg
	Expires    time.Time `json:"expires"`
	State      string    `json:"state"`
	Note       string    `json:"note"`
}

// Usable reports whether the lot may be weighed.
func (l StockLot) Usable(now time.Time) bool {
	return l.State == LotGood && l.Left > 0 && (l.Expires.IsZero() || now.Before(l.Expires.AddDate(0, 0, 1)))
}

// Expired reports whether the last day of use has passed.
func (l StockLot) Expired() bool {
	return !l.Expires.IsZero() && !time.Now().Before(l.Expires.AddDate(0, 0, 1))
}

// Machine is a dyeing machine.
type Machine struct {
	store.Meta
	Code      string    `json:"code"`
	Name      string    `json:"name"`
	KgMin     float64   `json:"kg_min"`
	KgMax     float64   `json:"kg_max"`
	LMin      float64   `json:"l_min"` // liquor
	LMax      float64   `json:"l_max"`
	Factor    float64   `json:"factor"` // dye amount in % of the laboratory recipe
	CleanedAt time.Time `json:"cleaned_at"`
	CleanedBy string    `json:"cleaned_by"`
	Active    bool      `json:"active"`
}

// Label names the machine in lists.
func (m Machine) Label() string { return strings.TrimSpace(m.Code + " " + m.Name) }

// Step is one step of a dyeing program.
type Step struct {
	Name string  `json:"name"`
	Temp float64 `json:"temp"` // °C at the end of the ramp
	Rate float64 `json:"rate"` // °C per minute; zero means at once
	Hold float64 `json:"hold"` // minutes at Temp
	Dose int     `json:"dose"` // dosing stage that is added at the start of the step
}

// Program is a temperature curve with dosing points.
type Program struct {
	store.Meta
	Code   string  `json:"code"`
	Name   string  `json:"name"`
	StartT float64 `json:"start_t"`
	Steps  []Step  `json:"steps"`
	Active bool    `json:"active"`
}

// Label names the program in lists.
func (p Program) Label() string { return p.Code + " " + p.Name }

// Corner is a point of the temperature curve.
type Corner struct{ Min, Temp float64 }

// Curve returns the corners of the temperature curve. Ramp minutes =
// temperature change / rate.
func (p Program) Curve() []Corner {
	t, at := p.StartT, 0.0
	out := []Corner{{0, t}}
	for _, s := range p.Steps {
		if s.Rate > 0 {
			at += math.Abs(s.Temp-t) / s.Rate
		}
		t = s.Temp
		out = append(out, Corner{at, t})
		if s.Hold > 0 {
			at += s.Hold
			out = append(out, Corner{at, t})
		}
	}
	return out
}

// Minutes is the planned length.
func (p Program) Minutes() float64 {
	c := p.Curve()
	return c[len(c)-1].Min
}

// StepStart returns the minute at which step i begins.
func (p Program) StepStart(i int) float64 {
	q := p
	q.Steps = p.Steps[:i]
	return q.Minutes()
}

// Shade is a colour standard of a customer on one substrate.
type Shade struct {
	store.Meta
	Number     string  `json:"number"`
	Name       string  `json:"name"`
	Customer   string  `json:"customer"`
	Substrate  string  `json:"substrate"`
	Std        Lab     `json:"std"`
	Conditions string  `json:"conditions"` // illuminant, observer, geometry
	Formula    string  `json:"formula"`
	Tolerance  float64 `json:"tolerance"`
	Notes      string  `json:"notes"`
	Active     bool    `json:"active"`
}

// Label names the shade in lists.
func (s Shade) Label() string { return s.Number + " " + s.Name }

// FormulaText is the name of the difference formula.
func (s Shade) FormulaText() string { return FormulaLabel(s.Formula) }

// Recipe states.
const (
	Draft      = "draft"
	Approved   = "approved"
	Superseded = "superseded"
	Withdrawn  = "withdrawn"
)

// Recipe is one version of the recipe of a shade.
type Recipe struct {
	store.Meta
	ShadeID    int64     `json:"shade_id"`
	No         int       `json:"no"`
	State      string    `json:"state"`
	ProgramID  int64     `json:"program_id"`
	Ratio      float64   `json:"ratio"` // litres of liquor per kg
	Reason     string    `json:"reason"`
	CreatedBy  string    `json:"created_by"`
	ApprovedBy string    `json:"approved_by"`
	ApprovedAt time.Time `json:"approved_at"`
}

// Units of a recipe line.
const (
	PerWeight = "owf" // % on weight of fabric
	PerLitre  = "gl"  // g/L of liquor
)

// UnitLabel is the display name of a unit.
func UnitLabel(u string) string {
	if u == PerWeight {
		return "% owf"
	}
	return "g/L"
}

// Line is one material of a recipe.
type Line struct {
	store.Meta
	RecipeID   int64   `json:"recipe_id"`
	MaterialID int64   `json:"material_id"`
	Amount     float64 `json:"amount"`
	Unit       string  `json:"unit"`
	Dose       int     `json:"dose"`
	Effect     Effect  `json:"effect"` // dyes only: colour change for +10 %
}

// UnitText is the display name of the unit.
func (l Line) UnitText() string { return UnitLabel(l.Unit) }

// Dip is a laboratory dyeing of a recipe version.
type Dip struct {
	store.Meta
	RecipeID int64   `json:"recipe_id"`
	Colour   Lab     `json:"colour"`
	DE       float64 `json:"de"`
	Words    string  `json:"words"`
	Pass     bool    `json:"pass"`
	Old      bool    `json:"old"` // the recipe changed afterwards
	Note     string  `json:"note"`
	By       string  `json:"by"`
}

// Dye lot states.
const (
	Weighing  = "weighing"
	Dyeing    = "dyeing"
	Measuring = "measuring"
	Deciding  = "deciding"
	Released  = "released"
	Rejected  = "rejected"
	Cancelled = "cancelled"
)

// StateLabel is the text for a dye lot state.
func StateLabel(s string) string {
	switch s {
	case Weighing:
		return "Weighing"
	case Dyeing:
		return "Dyeing"
	case Measuring:
		return "Waiting for measurement"
	case Deciding:
		return "Waiting for decision"
	case Released:
		return "Released"
	case Rejected:
		return "Rejected"
	case Cancelled:
		return "Cancelled"
	}
	return s
}

// Batch is one dye lot in production.
type Batch struct {
	store.Meta
	Code      string    `json:"code"`
	ShadeID   int64     `json:"shade_id"`
	RecipeID  int64     `json:"recipe_id"`
	MachineID int64     `json:"machine_id"`
	Order     string    `json:"order"`
	Rolls     string    `json:"rolls"`
	Kg        float64   `json:"kg"`
	Ratio     float64   `json:"ratio"`
	State     string    `json:"state"`
	Round     int       `json:"round"` // 0 first dyeing, then corrections
	StartedAt time.Time `json:"started_at"`
	EndedAt   time.Time `json:"ended_at"`
	Minutes   float64   `json:"minutes"` // of all rounds
	StartedBy string    `json:"started_by"`
	DecidedAt time.Time `json:"decided_at"`
	DecidedBy string    `json:"decided_by"`
	Decision  string    `json:"decision"` // reason
}

// Litres is the liquor volume.
func (b Batch) Litres() float64 { return b.Kg * b.Ratio }

// StateText is the text for the state.
func (b Batch) StateText() string { return StateLabel(b.State) }

// Open reports whether the lot is not finished.
func (b Batch) Open() bool {
	return b.State == Weighing || b.State == Dyeing || b.State == Measuring || b.State == Deciding
}

// Item is one material to weigh for a dye lot.
type Item struct {
	store.Meta
	BatchID    int64     `json:"batch_id"`
	Round      int       `json:"round"`
	MaterialID int64     `json:"material_id"`
	Dose       int       `json:"dose"`
	Amount     float64   `json:"amount"` // of the recipe
	Unit       string    `json:"unit"`
	Base       float64   `json:"base"` // g at 100 % strength
	Tol        float64   `json:"tol"`  // %
	LotID      int64     `json:"lot_id"`
	Strength   float64   `json:"strength"`
	Want       float64   `json:"want"` // g for the strength of the lot
	Actual     float64   `json:"actual"`
	Price      float64   `json:"price"`
	By         string    `json:"by"`
	At         time.Time `json:"at"`
}

// Done reports whether the item is weighed.
func (i Item) Done() bool { return i.LotID != 0 }

// UnitText is the display name of the unit.
func (i Item) UnitText() string { return UnitLabel(i.Unit) }

// Cost of the weighed amount.
func (i Item) Cost() float64 { return i.Actual / 1000 * i.Price }

// Error is the weighing error in %.
func (i Item) Error() float64 {
	if i.Want == 0 {
		return 0
	}
	return (i.Actual - i.Want) / i.Want * 100
}

// Measurement is the colour of a dye lot after a round.
type Measurement struct {
	store.Meta
	BatchID int64   `json:"batch_id"`
	Round   int     `json:"round"`
	Places  []Lab   `json:"places"`
	Mean    Lab     `json:"mean"`
	DE      float64 `json:"de"`
	Words   string  `json:"words"`
	Spread  float64 `json:"spread"`
	InShade bool    `json:"in_shade"`
	Level   bool    `json:"level"`
	By      string  `json:"by"`
}

// Pass reports whether shade and levelness are in tolerance.
func (m Measurement) Pass() bool { return m.InShade && m.Level }

// Num prints a number with at most two decimals.
func Num(v float64) string { return trim(v, 2) }

func trim(v float64, digits int) string {
	s := fmt.Sprintf("%.*f", digits, v)
	if strings.Contains(s, ".") {
		s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	}
	if s == "-0" {
		return "0"
	}
	return s
}

// Grams prints a weight with a resolution that suits its size.
func Grams(g float64) string {
	switch {
	case g >= 10000:
		return trim(g/1000, 3) + " kg"
	case g >= 100:
		return trim(g, 1) + " g"
	case g >= 1:
		return trim(g, 2) + " g"
	}
	return trim(g, 3) + " g"
}

func same(a, b string) bool { return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b)) }

func (l Line) AmountText() string      { return trim(l.Amount, 4) }
func (i Item) AmountText() string      { return trim(i.Amount, 4) }
func (r RecipeRow) AmountText() string { return trim(r.Amount, 4) }
func (r AdviceRow) AddText() string    { return trim(r.Add, 4) }
func (r AdviceRow) RecipeText() string { return trim(r.Recipe, 4) }
func (v RecipeView) DepthText() string { return trim(v.Depth, 4) }
func (i Item) BaseText() string        { return Grams(i.Base) }
func (i Item) WantText() string        { return Grams(i.Want) }
func (i Item) ActualText() string      { return Grams(i.Actual) }
func (c LotChoice) WantText() string   { return Grams(c.Want) }
func (c LotChoice) LeftText() string   { return trim(c.Lot.Left, 3) }
