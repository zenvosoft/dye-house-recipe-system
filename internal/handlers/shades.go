package handlers

import (
	"fmt"
	"strings"

	"zenvosoft.com/dye-house-recipe-system/internal/domain"
	"zenvosoft.com/dye-house-recipe-system/internal/platform/web"
)

var formulas = []web.Option{
	{Value: domain.CMC21, Label: "CMC (2:1)"},
	{Value: domain.DE2000, Label: "CIEDE2000"},
	{Value: domain.DE76, Label: "CIELAB distance"},
}

const usualConditions = "D65, 10°, SCI"

func (s *server) shadeList(c *web.Ctx) error {
	q := c.Query("q")
	list, err := s.svc.Shades(q, false)
	if err != nil {
		return err
	}
	d := struct {
		Q     string
		Rows  []domain.ShadeRow
		Pager web.Pager
	}{Q: q}
	d.Rows, d.Pager = web.Paginate(c, list, 25)
	return c.Render("shades", "Shades and recipes", d)
}

type shadeForm struct {
	F        *web.Form
	Formulas []web.Option
	New      bool
}

func (s *server) shadeNew(c *web.Ctx) error {
	f := web.NewForm(map[string]string{"formula": domain.CMC21, "tolerance": "1", "conditions": usualConditions})
	return c.Render("shade_form", "Add shade", shadeForm{f, formulas, true})
}

func (s *server) shadeEdit(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	v, err := s.svc.ShadeDetail(id)
	if err != nil {
		return err
	}
	x := v.Shade
	n := web.FormatFloat
	f := web.NewForm(map[string]string{"number": x.Number, "name": x.Name, "customer": x.Customer, "substrate": x.Substrate, "l": n(x.Std.L), "a": n(x.Std.A), "b": n(x.Std.B),
		"conditions": x.Conditions, "formula": x.Formula, "tolerance": n(x.Tolerance), "notes": x.Notes, "active": web.Checked(x.Active)})
	return c.Render("shade_form", "Edit shade", shadeForm{f, formulas, false})
}

func (s *server) shadeSave(c *web.Ctx) error {
	id, err := editID(c)
	if err != nil {
		return err
	}
	f := c.Form()
	x := domain.Shade{
		Number: f.Text("number", "Shade number", 40, true), Name: f.Text("name", "Name", 80, true), Customer: f.Text("customer", "Customer", 80, false),
		Substrate: f.Text("substrate", "Substrate", 80, true), Std: readLab(f, ""), Conditions: f.Text("conditions", "Measuring conditions", 60, true),
		Formula: f.Choice("formula", "Formula", formulas, true), Tolerance: f.Float("tolerance", "Tolerance", 0.05, 10, true),
		Notes: f.Text("notes", "Notes", 1000, false), Active: f.Bool("active"),
	}
	x.ID = id
	if f.OK() {
		saved, err := s.svc.SaveShade(c.Actor(), x)
		if err == nil {
			return c.Redirect(path("shades", saved), "ok", "Shade saved.")
		}
		if !f.Absorb(err) {
			return err
		}
	}
	return c.RenderInvalid("shade_form", "Shade", shadeForm{f, formulas, id == 0})
}

func (s *server) importForm(c *web.Ctx) error {
	return c.Render("shade_import", "Import shades", shadeForm{F: web.NewForm(map[string]string{"formula": domain.CMC21, "conditions": usualConditions}), Formulas: formulas})
}

func (s *server) importSave(c *web.Ctx) error {
	f := c.Form()
	formula := f.Choice("formula", "Formula", formulas, true)
	conditions := f.Text("conditions", "Measuring conditions", 60, true)
	text := f.Get("text")
	if text == "" {
		if raw, err := c.Upload("file"); err == nil && len(strings.TrimSpace(string(raw))) > 0 {
			text = string(raw)
		} else {
			f.Fail("text", "Choose a file or paste the rows.")
		}
	}
	if f.OK() {
		n, err := s.svc.ImportShades(c.Actor(), text, conditions, formula)
		if err == nil {
			return c.Redirect("/shades", "ok", fmt.Sprintf("%d shade(s) imported.", n))
		}
		if !f.Absorb(err) {
			return err
		}
	}
	return c.RenderInvalid("shade_import", "Import shades", shadeForm{F: f, Formulas: formulas})
}

// plotDot is a dye lot in the a*b* plot, in pixels.
type plotDot struct {
	X, Y float64
	Tip  string
	Last bool
}

type shadePage struct {
	domain.ShadeView
	Dots []plotDot
	Zoom string // half width of the plot in CIELAB units
}

// newPlot places the dye lots around the standard. x is the difference in
// a*, y the difference in b*, both to the same scale.
func newPlot(v domain.ShadeView) shadePage {
	p := shadePage{ShadeView: v}
	reach := 1.0
	for _, r := range v.Lots {
		if r.Has {
			reach = max(reach, abs(r.Diff.DA)*1.1, abs(r.Diff.DB)*1.1)
		}
	}
	p.Zoom = fmt.Sprintf("%.1f", reach)
	for _, r := range v.Lots {
		if r.Has {
			p.Dots = append(p.Dots, plotDot{X: 130 + r.Diff.DA/reach*110, Y: 130 - r.Diff.DB/reach*110, Tip: fmt.Sprintf("%s: Δa* %+.2f, Δb* %+.2f, ΔL* %+.2f", r.Batch.Code, r.Diff.DA, r.Diff.DB, r.Diff.DL)})
		}
	}
	if n := len(p.Dots); n > 0 {
		p.Dots[n-1].Last = true
	}
	return p
}

func abs(v float64) float64 { return max(v, -v) }

func (s *server) shadeShow(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	v, err := s.svc.ShadeDetail(id)
	if err != nil {
		return err
	}
	return c.Render("shade", v.Shade.Label(), newPlot(v))
}

type recipeForm struct {
	F        *web.Form
	Shade    domain.Shade
	Programs []web.Option
	Copies   []web.Option
}

func (s *server) recipeForm(c *web.Ctx, f *web.Form) (recipeForm, error) {
	d := recipeForm{F: f}
	id, err := c.PathID()
	if err != nil {
		return d, err
	}
	v, err := s.svc.ShadeDetail(id)
	if err != nil {
		return d, err
	}
	d.Shade = v.Shade
	for _, r := range v.Recipes {
		d.Copies = append(d.Copies, web.Option{Value: web.IDString(r.ID), Label: fmt.Sprintf("Version %d, %s", r.No, r.State)})
	}
	programs, err := s.svc.Programs(true)
	if err != nil {
		return d, err
	}
	for _, p := range programs {
		d.Programs = append(d.Programs, web.Option{Value: web.IDString(p.ID), Label: p.Label()})
	}
	return d, nil
}

func (s *server) recipeNew(c *web.Ctx) error {
	d, err := s.recipeForm(c, web.NewForm(nil))
	if err != nil {
		return err
	}
	return c.Render("recipe_new", "Add recipe version", d)
}

func (s *server) recipeAdd(c *web.Ctx) error {
	d, err := s.recipeForm(c, c.Form())
	if err != nil {
		return err
	}
	f := d.F
	r := domain.Recipe{ShadeID: d.Shade.ID, ProgramID: f.ID("program_id", "Program", true), Ratio: f.Float("ratio", "Liquor ratio", 1, 100, true), Reason: f.Text("reason", "Reason", 200, true)}
	from := f.ID("copy_from", "Copy from", false)
	if f.OK() {
		id, err := s.svc.AddRecipe(c.Actor(), r, from)
		if err == nil {
			return c.Redirect(path("recipes", id), "ok", "Draft version added.")
		}
		if !f.Absorb(err) {
			return err
		}
	}
	return c.RenderInvalid("recipe_new", "Add recipe version", d)
}

func (s *server) recipeShow(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	v, err := s.svc.RecipeDetail(id)
	if err != nil {
		return err
	}
	return c.Render("recipe", fmt.Sprintf("%s version %d", v.Shade.Number, v.Recipe.No), v)
}

type lineForm struct {
	F         *web.Form
	Recipe    int64
	New       bool
	Materials []web.Option
	Units     []web.Option
}

func (s *server) lineForm(f *web.Form, recipe int64, fresh bool) (lineForm, error) {
	d := lineForm{F: f, Recipe: recipe, New: fresh, Units: []web.Option{{Value: domain.PerWeight, Label: "% on weight of fabric"}, {Value: domain.PerLitre, Label: "g/L of liquor"}}}
	list, err := s.svc.Materials("", "")
	if err != nil {
		return d, err
	}
	for _, m := range list {
		if m.Material.Active {
			d.Materials = append(d.Materials, web.Option{Value: web.IDString(m.Material.ID), Label: m.Material.Label()})
		}
	}
	return d, nil
}

func (s *server) lineNew(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	if _, err := s.svc.RecipeDetail(id); err != nil {
		return err
	}
	d, err := s.lineForm(web.NewForm(map[string]string{"dose": "1", "unit": domain.PerWeight}), id, true)
	if err != nil {
		return err
	}
	return c.Render("line_form", "Add recipe line", d)
}

func (s *server) lineEdit(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	l, _, err := s.svc.Line(id)
	if err != nil {
		return err
	}
	d, err := s.lineForm(web.NewForm(map[string]string{"material_id": web.IDString(l.MaterialID), "amount": web.FormatFloat(l.Amount), "unit": l.Unit, "dose": fmt.Sprint(l.Dose),
		"dl": blank(l.Effect.DL), "da": blank(l.Effect.DA), "db": blank(l.Effect.DB)}), l.RecipeID, false)
	if err != nil {
		return err
	}
	return c.Render("line_form", "Change recipe line", d)
}

func (s *server) lineStore(c *web.Ctx, l domain.Line, fresh bool) error {
	f := c.Form()
	d, err := s.lineForm(f, l.RecipeID, fresh)
	if err != nil {
		return err
	}
	l.MaterialID = f.ID("material_id", "Material", true)
	l.Amount = f.Float("amount", "Amount", 0.0001, 500, true)
	l.Unit = f.Choice("unit", "Unit", d.Units, true)
	l.Dose = int(f.Int("dose", "Dosing stage", 1, 9, true))
	l.Effect = domain.Effect{DL: f.Float("dl", "Effect on L*", -20, 20, false), DA: f.Float("da", "Effect on a*", -20, 20, false), DB: f.Float("db", "Effect on b*", -20, 20, false)}
	if f.OK() {
		recipe, err := s.svc.SaveLine(c.Actor(), l)
		if err == nil {
			return c.Redirect(path("recipes", recipe), "ok", "Line saved.")
		}
		if !f.Absorb(err) {
			return err
		}
	}
	return c.RenderInvalid("line_form", "Recipe line", d)
}

func (s *server) lineAdd(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	return s.lineStore(c, domain.Line{RecipeID: id}, true)
}

func (s *server) lineSave(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	l, _, err := s.svc.Line(id)
	if err != nil {
		return err
	}
	return s.lineStore(c, l, false)
}

func (s *server) lineDelete(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	recipe, err := s.svc.DeleteLine(c.Actor(), id)
	if err != nil {
		return err
	}
	return c.Redirect(path("recipes", recipe), "ok", "Line removed.")
}

func (s *server) dipAdd(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	f := c.Form()
	colour, note := readLab(f, ""), f.Text("note", "Note", 200, false)
	if !f.OK() {
		return firstError(f)
	}
	d, err := s.svc.AddDip(c.Actor(), id, colour, note)
	if err != nil {
		return err
	}
	result := "outside"
	if d.Pass {
		result = "within"
	}
	return c.Redirect(path("recipes", id), "ok", fmt.Sprintf("Laboratory dip saved: difference %.2f, %s. It is %s tolerance.", d.DE, d.Words, result))
}

func (s *server) recipeApprove(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	if err := s.svc.Approve(c.Actor(), id); err != nil {
		return err
	}
	return c.Redirect(path("recipes", id), "ok", "Recipe approved for production.")
}

func (s *server) recipeWithdraw(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	f := c.Form()
	reason := f.Text("reason", "Reason", 200, true)
	if !f.OK() {
		return firstError(f)
	}
	if err := s.svc.Withdraw(c.Actor(), id, reason); err != nil {
		return err
	}
	return c.Redirect(path("recipes", id), "ok", "Version withdrawn.")
}
