// Package handlers connects the web pages and the API to the domain.
package handlers

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"zenvosoft.com/dye-house-recipe-system/internal/domain"
	"zenvosoft.com/dye-house-recipe-system/internal/platform/auth"
	"zenvosoft.com/dye-house-recipe-system/internal/platform/fault"
	"zenvosoft.com/dye-house-recipe-system/internal/platform/web"
)

type server struct{ svc *domain.Service }

// Register adds every route of the application.
func Register(app *web.App, svc *domain.Service) {
	s := &server{svc: svc}

	app.Page("GET /dashboard", auth.Viewer, s.board)

	app.Page("GET /batches", auth.Viewer, s.batchList)
	app.Page("GET /batches/new", auth.Operator, s.batchNew)
	app.Page("POST /batches/new", auth.Operator, s.batchPlan)
	app.Page("GET /batches/{id}", auth.Viewer, s.batchShow)
	app.Page("GET /batches/{id}/card", auth.Viewer, s.batchCard)
	app.Page("GET /batches/{id}/edit", auth.Operator, s.batchEdit)
	app.Page("POST /batches/{id}/edit", auth.Operator, s.batchReplan)
	app.Page("GET /batches/{id}/weigh", auth.Operator, s.weighForm)
	app.Page("POST /items/{id}/weigh", auth.Operator, s.weighSave)
	app.Page("POST /items/{id}/undo", auth.Operator, s.weighUndo)
	app.Page("POST /batches/{id}/start", auth.Operator, s.batchStart)
	app.Page("POST /batches/{id}/end", auth.Operator, s.batchEnd)
	app.Page("GET /batches/{id}/measure", auth.Operator, s.measureForm)
	app.Page("POST /batches/{id}/measure", auth.Operator, s.measureSave)
	app.Page("POST /batches/{id}/release", auth.Operator, s.batchRelease)
	app.Page("POST /batches/{id}/reject", auth.Supervisor, s.batchReject)
	app.Page("POST /batches/{id}/cancel", auth.Operator, s.batchCancel)
	app.Page("GET /batches/{id}/correct", auth.Supervisor, s.correctForm)
	app.Page("POST /batches/{id}/correct", auth.Supervisor, s.correctSave)
	app.Page("POST /batches/{id}/recipe", auth.Supervisor, s.recipeFromBatch)

	app.Page("GET /shades", auth.Viewer, s.shadeList)
	app.Page("GET /shades/new", auth.Supervisor, s.shadeNew)
	app.Page("POST /shades/new", auth.Supervisor, s.shadeSave)
	app.Page("GET /shades/import", auth.Supervisor, s.importForm)
	app.Page("POST /shades/import", auth.Supervisor, s.importSave)
	app.Page("GET /shades/{id}", auth.Viewer, s.shadeShow)
	app.Page("GET /shades/{id}/edit", auth.Supervisor, s.shadeEdit)
	app.Page("POST /shades/{id}/edit", auth.Supervisor, s.shadeSave)
	app.Page("GET /shades/{id}/recipe", auth.Supervisor, s.recipeNew)
	app.Page("POST /shades/{id}/recipe", auth.Supervisor, s.recipeAdd)
	app.Page("GET /recipes/{id}", auth.Viewer, s.recipeShow)
	app.Page("GET /recipes/{id}/line", auth.Supervisor, s.lineNew)
	app.Page("POST /recipes/{id}/line", auth.Supervisor, s.lineAdd)
	app.Page("GET /lines/{id}/edit", auth.Supervisor, s.lineEdit)
	app.Page("POST /lines/{id}/edit", auth.Supervisor, s.lineSave)
	app.Page("POST /lines/{id}/delete", auth.Supervisor, s.lineDelete)
	app.Page("POST /recipes/{id}/dip", auth.Operator, s.dipAdd)
	app.Page("POST /recipes/{id}/approve", auth.Supervisor, s.recipeApprove)
	app.Page("POST /recipes/{id}/withdraw", auth.Supervisor, s.recipeWithdraw)

	app.Page("GET /materials", auth.Viewer, s.materialList)
	app.Page("GET /materials/new", auth.Supervisor, s.materialNew)
	app.Page("POST /materials/new", auth.Supervisor, s.materialSave)
	app.Page("GET /materials/{id}", auth.Viewer, s.materialShow)
	app.Page("GET /materials/{id}/edit", auth.Supervisor, s.materialEdit)
	app.Page("POST /materials/{id}/edit", auth.Supervisor, s.materialSave)
	app.Page("POST /materials/{id}/lot", auth.Operator, s.lotReceive)
	app.Page("POST /lots/{id}/judge", auth.Supervisor, s.lotJudge)
	app.Page("POST /lots/{id}/count", auth.Supervisor, s.lotCount)

	app.Page("GET /programs", auth.Viewer, s.programList)
	app.Page("GET /programs/new", auth.Supervisor, s.programNew)
	app.Page("POST /programs/new", auth.Supervisor, s.programSave)
	app.Page("GET /programs/{id}", auth.Viewer, s.programShow)
	app.Page("GET /programs/{id}/edit", auth.Supervisor, s.programEdit)
	app.Page("POST /programs/{id}/edit", auth.Supervisor, s.programSave)

	app.Page("GET /machines", auth.Viewer, s.machineList)
	app.Page("GET /machines/new", auth.Supervisor, s.machineNew)
	app.Page("POST /machines/new", auth.Supervisor, s.machineSave)
	app.Page("GET /machines/{id}/edit", auth.Supervisor, s.machineEdit)
	app.Page("POST /machines/{id}/edit", auth.Supervisor, s.machineSave)
	app.Page("POST /machines/{id}/clean", auth.Operator, s.machineClean)

	app.Page("GET /compare", auth.Viewer, s.compare)
	app.Page("GET /reports", auth.Viewer, s.reports)
	app.Page("GET /reports/lots.csv", auth.Viewer, s.reportLots)
	app.Page("GET /reports/usage.csv", auth.Viewer, s.reportUsage)
	app.Page("GET /settings", auth.Supervisor, s.settingsForm)
	app.Page("POST /settings", auth.Supervisor, s.settingsSave)

	app.API("GET /api/v1/shades", auth.Viewer, s.apiShades)
	app.API("GET /api/v1/batches/{code}", auth.Viewer, s.apiBatch)
	app.API("POST /api/v1/batches/{code}/weighings", auth.Operator, s.apiWeigh)
	app.API("POST /api/v1/batches/{code}/measurements", auth.Operator, s.apiMeasure)
}

// firstError turns the errors of a small form into one message.
func firstError(f *web.Form) error {
	msgs := make([]string, 0, len(f.Errors))
	for _, m := range f.Errors {
		msgs = append(msgs, m)
	}
	sort.Strings(msgs)
	return fault.Invalid("", "%s", strings.Join(msgs, " "))
}

func path(kind string, id int64) string { return fmt.Sprintf("/%s/%d", kind, id) }

func options(list []string) []web.Option {
	out := make([]web.Option, len(list))
	for i, x := range list {
		out[i] = web.Option{Value: x, Label: x}
	}
	return out
}

func blank(v float64) string {
	if v == 0 {
		return ""
	}
	return web.FormatFloat(v)
}

// editID returns the ID of an edit page, or zero on an add page.
func editID(c *web.Ctx) (int64, error) {
	if c.R.PathValue("id") == "" {
		return 0, nil
	}
	return c.PathID()
}

func readLab(f *web.Form, suffix string) domain.Lab {
	return domain.Lab{
		L: f.Float("l"+suffix, "L*", 0, 100, true),
		A: f.Float("a"+suffix, "a*", -128, 128, true),
		B: f.Float("b"+suffix, "b*", -128, 128, true),
	}
}

func (s *server) board(c *web.Ctx) error {
	b, err := s.svc.Board()
	if err != nil {
		return err
	}
	return c.Render("board", "Dye house today", b)
}

type compareData struct {
	F        *web.Form
	Std, Smp domain.Lab
	Results  []domain.Diff
}

// compare is a calculator for two measured colours. It stores nothing.
func (s *server) compare(c *web.Ctx) error {
	names := []string{"l1", "a1", "b1", "l2", "a2", "b2"}
	values, given := map[string]string{}, false
	for _, n := range names {
		values[n] = c.Query(n)
		given = given || values[n] != ""
	}
	d := compareData{F: web.NewForm(values)}
	if !given {
		return c.Render("compare", "Compare colours", d)
	}
	d.Std, d.Smp = readLab(d.F, "1"), readLab(d.F, "2")
	if !d.F.OK() {
		return c.RenderInvalid("compare", "Compare colours", d)
	}
	for _, f := range []string{domain.CMC21, domain.DE2000, domain.DE76} {
		d.Results = append(d.Results, domain.Compare(d.Std, d.Smp, f))
	}
	return c.Render("compare", "Compare colours", d)
}

// period reads the report dates. The default is the last 30 days and the end
// date is included.
func period(c *web.Ctx) (*web.Form, time.Time, time.Time) {
	f := web.NewForm(map[string]string{"from": c.Query("from"), "to": c.Query("to")})
	if f.Get("from") == "" {
		f.Values.Set("from", web.FormatDate(time.Now().AddDate(0, 0, -29)))
	}
	if f.Get("to") == "" {
		f.Values.Set("to", web.FormatDate(time.Now()))
	}
	from, to := f.Date("from", "From", true), f.Date("to", "To", true)
	if f.OK() && to.Before(from) {
		f.Fail("to", "The end date is before the start date.")
	}
	return f, from, to.AddDate(0, 0, 1)
}

func (s *server) reports(c *web.Ctx) error {
	f, from, to := period(c)
	d := struct {
		F     *web.Form
		R     domain.Report
		Query string
	}{F: f, Query: f.Values.Encode()}
	if !f.OK() {
		return c.RenderInvalid("reports", "Reports", d)
	}
	var err error
	if d.R, err = s.svc.Report(from, to); err != nil {
		return err
	}
	return c.Render("reports", "Reports", d)
}

func (s *server) reportLots(c *web.Ctx) error {
	f, from, to := period(c)
	if !f.OK() {
		return firstError(f)
	}
	r, err := s.svc.Report(from, to)
	if err != nil {
		return err
	}
	rows := make([][]string, len(r.Rows))
	for i, x := range r.Rows {
		b, m := x.Batch, x.M
		n := func(v float64) string { return fmt.Sprintf("%.2f", v) }
		rows[i] = []string{b.Code, x.Shade.Number, x.Shade.Name, x.Shade.Customer, x.Machine.Code, b.Order, n(b.Kg), web.FormatFloat(b.Ratio), fmt.Sprint(b.Round),
			n(b.Minutes), n(m.Mean.L), n(m.Mean.A), n(m.Mean.B), n(m.DE), x.Shade.Formula, n(x.Shade.Tolerance), n(m.Spread), b.StateText(), b.Decision, b.DecidedBy, web.FormatDateTime(b.DecidedAt)}
	}
	return c.CSV("dye-lots.csv", []string{"dye_lot", "shade", "name", "customer", "machine", "order", "kg", "liquor_ratio", "corrections", "minutes",
		"l", "a", "b", "difference", "formula", "tolerance", "spread", "result", "reason", "decided_by", "decided_at"}, rows)
}

func (s *server) reportUsage(c *web.Ctx) error {
	f, from, to := period(c)
	if !f.OK() {
		return firstError(f)
	}
	r, err := s.svc.Report(from, to)
	if err != nil {
		return err
	}
	rows := make([][]string, len(r.Usage))
	for i, u := range r.Usage {
		rows[i] = []string{u.Material.Code, u.Material.Name, fmt.Sprintf("%.3f", u.Kg), fmt.Sprintf("%.3f", u.AddKg), fmt.Sprintf("%.2f", u.Cost)}
	}
	return c.CSV("usage.csv", []string{"material", "name", "kg", "kg_for_corrections", "cost"}, rows)
}

func (s *server) settingsForm(c *web.Ctx) error {
	v, err := s.svc.Settings()
	if err != nil {
		return err
	}
	n := web.FormatFloat
	return c.Render("settings", "Settings", web.NewForm(map[string]string{"site": v.Site, "dark_l": n(v.DarkL), "light_l": n(v.LightL), "unlevel": n(v.Unlevel),
		"places": fmt.Sprint(v.Places), "dye_tol": n(v.DyeTol), "aux_tol": n(v.AuxTol), "liquor_tol": n(v.LiquorTol)}))
}

func (s *server) settingsSave(c *web.Ctx) error {
	f := c.Form()
	v := domain.Settings{
		Site:      f.Text("site", "Dye house", 80, false),
		DarkL:     f.Float("dark_l", "Dark limit", 0, 100, true),
		LightL:    f.Float("light_l", "Light limit", 0, 100, true),
		Unlevel:   f.Float("unlevel", "Unlevelness", 0.05, 10, true),
		Places:    int(f.Int("places", "Places", 1, 6, true)),
		DyeTol:    f.Float("dye_tol", "Tolerance for dyes", 0.01, 10, true),
		AuxTol:    f.Float("aux_tol", "Tolerance for chemicals", 0.01, 20, true),
		LiquorTol: f.Float("liquor_tol", "Change of the liquor ratio", 0, 100, true),
	}
	if f.OK() {
		err := s.svc.SaveSettings(c.Actor(), v)
		if err == nil {
			return c.Redirect("/settings", "ok", "Settings saved.")
		}
		if !f.Absorb(err) {
			return err
		}
	}
	return c.RenderInvalid("settings", "Settings", f)
}
