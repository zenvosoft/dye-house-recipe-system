package handlers

import (
	"math"
	"net/http"
	"strings"

	"zenvosoft.com/dye-house-recipe-system/internal/domain"
	"zenvosoft.com/dye-house-recipe-system/internal/platform/fault"
	"zenvosoft.com/dye-house-recipe-system/internal/platform/web"
)

func (s *server) apiShades(c *web.Ctx) error {
	list, err := s.svc.Shades(c.Query("q"), false)
	if err != nil {
		return err
	}
	type item struct {
		Number    string     `json:"number"`
		Name      string     `json:"name"`
		Customer  string     `json:"customer,omitempty"`
		Substrate string     `json:"substrate"`
		Standard  domain.Lab `json:"standard"`
		Formula   string     `json:"formula"`
		Tolerance float64    `json:"tolerance"`
		Version   int        `json:"approved_version,omitempty"`
		Lots      int        `json:"dye_lots"`
	}
	out := make([]item, 0, len(list))
	for _, r := range list {
		x := r.Shade
		out = append(out, item{x.Number, x.Name, x.Customer, x.Substrate, x.Std, x.Formula, x.Tolerance, r.Approved.No, r.Lots})
	}
	return c.JSON(http.StatusOK, map[string]any{"shades": out})
}

type apiLot struct {
	Lot      string  `json:"lot"`
	Strength float64 `json:"strength"`
	Grams    float64 `json:"grams"`
	LeftKg   float64 `json:"left_kg"`
}

type apiItem struct {
	Material string   `json:"material"`
	Stage    int      `json:"dosing_stage"`
	Round    int      `json:"round"`
	Weighed  bool     `json:"weighed"`
	Lot      string   `json:"lot,omitempty"`
	Actual   float64  `json:"grams_weighed,omitempty"`
	Tol      float64  `json:"tolerance_pct"`
	Lots     []apiLot `json:"lots,omitempty"`
}

type apiBatch struct {
	Code    string    `json:"dye_lot"`
	State   string    `json:"state"`
	Shade   string    `json:"shade"`
	Version int       `json:"recipe_version"`
	Program string    `json:"program"`
	Machine string    `json:"machine"`
	Kg      float64   `json:"kg"`
	Litres  float64   `json:"litres"`
	Round   int       `json:"round"`
	DE      *float64  `json:"difference,omitempty"`
	Words   string    `json:"direction,omitempty"`
	Spread  *float64  `json:"spread,omitempty"`
	Pass    *bool     `json:"in_tolerance,omitempty"`
	Items   []apiItem `json:"materials"`
}

func (s *server) find(c *web.Ctx) (domain.BatchView, error) {
	id, err := s.svc.BatchID(c.R.PathValue("code"))
	if err != nil {
		return domain.BatchView{}, err
	}
	return s.svc.BatchDetail(id)
}

// apiBatch gives a dispenser everything it needs to weigh: for each material
// the usable stock lots, each with the weight for its strength.
func (s *server) apiBatch(c *web.Ctx) error {
	v, err := s.find(c)
	if err != nil {
		return err
	}
	b := v.Batch
	out := apiBatch{Code: b.Code, State: b.State, Shade: v.Shade.Number, Version: v.Recipe.No, Program: v.Program.Code, Machine: v.Machine.Code, Kg: b.Kg, Litres: b.Litres(), Round: b.Round, Items: []apiItem{}}
	if v.HasLast {
		de, sp, ok := math.Round(v.Last.DE*100)/100, math.Round(v.Last.Spread*100)/100, v.Last.Pass()
		out.DE, out.Spread, out.Pass, out.Words = &de, &sp, &ok, v.Last.Words
	}
	for _, r := range v.Items {
		it := apiItem{Material: r.Material.Code, Stage: r.Item.Dose, Round: r.Item.Round, Weighed: r.Item.Done(), Lot: r.Lot.Lot, Actual: r.Item.Actual, Tol: r.Item.Tol}
		for _, l := range r.Choices {
			it.Lots = append(it.Lots, apiLot{l.Lot.Lot, l.Lot.Strength, l.Want, l.Lot.Left})
		}
		out.Items = append(out.Items, it)
	}
	return c.JSON(http.StatusOK, out)
}

func (s *server) apiWeigh(c *web.Ctx) error {
	v, err := s.find(c)
	if err != nil {
		return err
	}
	var in struct {
		Material string  `json:"material"`
		Lot      string  `json:"lot"`
		Grams    float64 `json:"grams"`
		Stage    int     `json:"dosing_stage"`
	}
	if err := c.ReadJSON(&in); err != nil {
		return err
	}
	if in.Grams <= 0 {
		return fault.Invalid("grams", "grams must be above zero.")
	}
	for _, r := range v.Items {
		if !strings.EqualFold(r.Material.Code, in.Material) || r.Item.Round != v.Batch.Round || (in.Stage != 0 && r.Item.Dose != in.Stage) || r.Item.Done() {
			continue
		}
		for _, l := range r.Choices {
			if strings.EqualFold(l.Lot.Lot, in.Lot) {
				it, err := s.svc.Weigh(c.Actor(), r.Item.ID, l.Lot.ID, in.Grams)
				if err != nil {
					return err
				}
				return c.JSON(http.StatusOK, map[string]any{"material": r.Material.Code, "lot": l.Lot.Lot, "grams_wanted": it.Want, "grams_weighed": it.Actual, "materials_left": v.ToWeigh - 1})
			}
		}
		return fault.Invalid("lot", "Lot %q of %s cannot be weighed now.", in.Lot, r.Material.Code)
	}
	return fault.Invalid("material", "%q is not waiting to be weighed for %s.", in.Material, v.Batch.Code)
}

func (s *server) apiMeasure(c *web.Ctx) error {
	v, err := s.find(c)
	if err != nil {
		return err
	}
	var in struct {
		Places []domain.Lab `json:"places"`
	}
	if err := c.ReadJSON(&in); err != nil {
		return err
	}
	if len(in.Places) > maxPlaces {
		return fault.Invalid("places", "Send at most %d places.", maxPlaces)
	}
	if _, err := s.svc.Measure(c.Actor(), v.Batch.ID, in.Places); err != nil {
		return err
	}
	return s.apiBatch(c)
}
