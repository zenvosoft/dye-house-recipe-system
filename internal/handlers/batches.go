package handlers

import (
	"fmt"

	"zenvosoft.com/dye-house-recipe-system/internal/domain"
	"zenvosoft.com/dye-house-recipe-system/internal/platform/auth"
	"zenvosoft.com/dye-house-recipe-system/internal/platform/fault"
	"zenvosoft.com/dye-house-recipe-system/internal/platform/web"
)

func (s *server) batchList(c *web.Ctx) error {
	d := struct {
		Q, State string
		States   []web.Option
		Rows     []domain.BatchRow
		Pager    web.Pager
	}{Q: c.Query("q"), State: c.Query("state"), States: []web.Option{{Value: "open", Label: "Not finished"}}}
	for _, x := range []string{domain.Weighing, domain.Dyeing, domain.Measuring, domain.Deciding, domain.Released, domain.Rejected, domain.Cancelled} {
		d.States = append(d.States, web.Option{Value: x, Label: domain.StateLabel(x)})
	}
	list, err := s.svc.Batches(d.Q, d.State)
	if err != nil {
		return err
	}
	d.Rows, d.Pager = web.Paginate(c, list, 25)
	return c.Render("batches", "Dye lots", d)
}

type planForm struct {
	F        *web.Form
	Shades   []web.Option
	Machines []web.Option
	B        domain.Batch
}

func (s *server) planData(f *web.Form) (planForm, error) {
	d := planForm{F: f}
	shades, err := s.svc.Shades("", true)
	if err != nil {
		return d, err
	}
	for _, x := range shades {
		d.Shades = append(d.Shades, web.Option{Value: web.IDString(x.Shade.ID), Label: fmt.Sprintf("%s, %s (1:%s)", x.Shade.Label(), x.Shade.Substrate, domain.Num(x.Approved.Ratio))})
	}
	d.Machines, err = s.machineOptions()
	return d, err
}

func (s *server) machineOptions() ([]web.Option, error) {
	list, err := s.svc.Machines(true)
	if err != nil {
		return nil, err
	}
	var out []web.Option
	for _, m := range list {
		x := m.Machine
		out = append(out, web.Option{Value: web.IDString(x.ID), Label: fmt.Sprintf("%s, %s to %s kg, %s to %s L", x.Label(), domain.Num(x.KgMin), domain.Num(x.KgMax), domain.Num(x.LMin), domain.Num(x.LMax))})
	}
	return out, nil
}

func (s *server) batchNew(c *web.Ctx) error {
	d, err := s.planData(web.NewForm(map[string]string{"shade_id": c.Query("shade")}))
	if err != nil {
		return err
	}
	return c.Render("batch_new", "Plan a dye lot", d)
}

func readLoad(f *web.Form) domain.Batch {
	return domain.Batch{
		MachineID: f.ID("machine_id", "Machine", true),
		Kg:        f.Float("kg", "Dry weight", 0.1, 5000, true),
		Ratio:     f.Float("ratio", "Liquor ratio", 1, 100, false),
		Order:     f.Text("order", "Order", 60, false),
		Rolls:     f.Text("rolls", "Rolls", 200, false),
	}
}

func (s *server) batchPlan(c *web.Ctx) error {
	f := c.Form()
	b := readLoad(f)
	b.Code, b.ShadeID = f.Text("code", "Dye lot number", 40, true), f.ID("shade_id", "Shade", true)
	if f.OK() {
		id, err := s.svc.PlanBatch(c.Actor(), b)
		if err == nil {
			return c.Redirect(path("batches", id), "ok", "Dye lot planned. The weighing list is ready.")
		}
		if !f.Absorb(err) {
			return err
		}
	}
	d, err := s.planData(f)
	if err != nil {
		return err
	}
	return c.RenderInvalid("batch_new", "Plan a dye lot", d)
}

func (s *server) load(c *web.Ctx) (domain.BatchView, error) {
	id, err := c.PathID()
	if err != nil {
		return domain.BatchView{}, err
	}
	return s.svc.BatchDetail(id)
}

func (s *server) batchShow(c *web.Ctx) error {
	v, err := s.load(c)
	if err != nil {
		return err
	}
	return c.Render("batch", "Dye lot "+v.Batch.Code, v)
}

type cardData struct {
	domain.BatchView
	Curve curve
}

func (s *server) batchCard(c *web.Ctx) error {
	v, err := s.load(c)
	if err != nil {
		return err
	}
	return c.Render("card", "Dye ticket "+v.Batch.Code, cardData{v, newCurve(v.Program)})
}

func (s *server) batchEdit(c *web.Ctx) error {
	v, err := s.load(c)
	if err != nil {
		return err
	}
	b := v.Batch
	d := planForm{B: b, F: web.NewForm(map[string]string{"machine_id": web.IDString(b.MachineID), "kg": web.FormatFloat(b.Kg), "ratio": web.FormatFloat(b.Ratio), "order": b.Order, "rolls": b.Rolls})}
	if d.Machines, err = s.machineOptions(); err != nil {
		return err
	}
	return c.Render("batch_edit", "Change "+b.Code, d)
}

func (s *server) batchReplan(c *web.Ctx) error {
	v, err := s.load(c)
	if err != nil {
		return err
	}
	f := c.Form()
	x := readLoad(f)
	if x.Ratio == 0 {
		f.Fail("ratio", "Liquor ratio is required.")
	}
	if f.OK() {
		err := s.svc.ReplanBatch(c.Actor(), v.Batch.ID, x.MachineID, x.Kg, x.Ratio, x.Order, x.Rolls)
		if err == nil {
			return c.Redirect(path("batches", v.Batch.ID), "ok", "Plan changed.")
		}
		if !f.Absorb(err) {
			return err
		}
	}
	d := planForm{B: v.Batch, F: f}
	if d.Machines, err = s.machineOptions(); err != nil {
		return err
	}
	return c.RenderInvalid("batch_edit", "Change "+v.Batch.Code, d)
}

type weighData struct {
	domain.BatchView
	Failed int64 // item with an error
	Lot    int64
	Grams  string
	Error  string
}

func (s *server) weighForm(c *web.Ctx) error {
	v, err := s.load(c)
	if err != nil {
		return err
	}
	return c.Render("weigh", "Weigh "+v.Batch.Code, weighData{BatchView: v})
}

func (s *server) weighSave(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	f := c.Form()
	batch := f.ID("batch_id", "Dye lot", true)
	lot := f.ID("lot_id", "Stock lot", true)
	grams := f.Float("grams", "Weight", 0.001, 1e7, true)
	var problem string
	if f.OK() {
		it, err := s.svc.Weigh(c.Actor(), id, lot, grams)
		if err == nil {
			return c.Redirect(path("batches", it.BatchID)+"/weigh", "ok", fmt.Sprintf("Weighed %s, error %+.2f %%.", domain.Grams(it.Actual), it.Error()))
		}
		e, ok := fault.As(err)
		if !ok {
			return err
		}
		problem = e.Message
	} else {
		problem = firstError(f).Error()
	}
	v, err := s.svc.BatchDetail(batch)
	if err != nil {
		return err
	}
	f.Fail("grams", problem)
	return c.RenderInvalid("weigh", "Weigh "+v.Batch.Code, weighData{BatchView: v, Failed: id, Lot: lot, Grams: f.Get("grams"), Error: problem})
}

func (s *server) weighUndo(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	batch, err := s.svc.UndoWeigh(c.Actor(), id)
	if err != nil {
		return err
	}
	return c.Redirect(path("batches", batch)+"/weigh", "ok", "Weighing undone. The material is back in stock.")
}

// act runs an action on a dye lot that needs no form.
func (s *server) act(c *web.Ctx, done string, run func(actor string, id int64) error) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	if err := run(c.Actor(), id); err != nil {
		return err
	}
	return c.Redirect(path("batches", id), "ok", done)
}

func (s *server) batchStart(c *web.Ctx) error {
	return s.act(c, "Dyeing started. Select the program on the machine too: this program does not control it.", s.svc.StartBatch)
}

func (s *server) batchEnd(c *web.Ctx) error {
	return s.act(c, "Dyeing ended. Dry and condition the samples, then measure.", s.svc.EndBatch)
}

// reasoned runs an action with a reason from a small form.
func (s *server) reasoned(c *web.Ctx, done string, run func(actor string, id int64, reason string) error) error {
	f := c.Form()
	reason := f.Text("reason", "Reason", 400, false)
	if !f.OK() {
		return firstError(f)
	}
	return s.act(c, done, func(actor string, id int64) error { return run(actor, id, reason) })
}

func (s *server) batchRelease(c *web.Ctx) error {
	return s.reasoned(c, "Dye lot released.", func(actor string, id int64, reason string) error {
		return s.svc.Release(actor, c.User.Can(auth.Supervisor), id, reason)
	})
}

func (s *server) batchReject(c *web.Ctx) error {
	return s.reasoned(c, "Dye lot rejected.", s.svc.Reject)
}

func (s *server) batchCancel(c *web.Ctx) error {
	return s.reasoned(c, "Dye lot cancelled. Material that was already weighed is not put back into stock.", s.svc.CancelBatch)
}

const maxPlaces = 6

type place struct {
	N       int
	L, A, B string
	Problem string
}

type measureData struct {
	domain.BatchView
	F      *web.Form
	Places []place
	Least  int
}

func (s *server) measureData(v domain.BatchView, f *web.Form) (measureData, error) {
	d := measureData{BatchView: v, F: f}
	set, err := s.svc.Settings()
	if err != nil {
		return d, err
	}
	d.Least = set.Places
	for n := 1; n <= maxPlaces; n++ {
		p := place{N: n}
		for name, dst := range map[string]*string{"l": &p.L, "a": &p.A, "b": &p.B} {
			key := fmt.Sprintf("%s_%d", name, n)
			*dst = f.Get(key)
			if m := f.Errors[key]; m != "" {
				p.Problem = m
			}
		}
		d.Places = append(d.Places, p)
	}
	return d, nil
}

func (s *server) measureForm(c *web.Ctx) error {
	v, err := s.load(c)
	if err != nil {
		return err
	}
	d, err := s.measureData(v, web.NewForm(nil))
	if err != nil {
		return err
	}
	return c.Render("measure", "Measure "+v.Batch.Code, d)
}

func (s *server) measureSave(c *web.Ctx) error {
	v, err := s.load(c)
	if err != nil {
		return err
	}
	f := c.Form()
	var places []domain.Lab
	for n := 1; n <= maxPlaces; n++ {
		suffix := fmt.Sprintf("_%d", n)
		if f.Get("l"+suffix)+f.Get("a"+suffix)+f.Get("b"+suffix) != "" {
			places = append(places, readLab(f, suffix))
		}
	}
	if f.OK() {
		m, err := s.svc.Measure(c.Actor(), v.Batch.ID, places)
		if err == nil {
			text := fmt.Sprintf("%s %.2f, %s. Spread between places %.2f.", v.Shade.FormulaText(), m.DE, m.Words, m.Spread)
			if m.Pass() {
				return c.Redirect(path("batches", v.Batch.ID), "ok", "In tolerance: "+text)
			}
			return c.Redirect(path("batches", v.Batch.ID), "ok", "Measurement saved. Out of tolerance: "+text)
		}
		if !f.Absorb(err) {
			return err
		}
	}
	d, err := s.measureData(v, f)
	if err != nil {
		return err
	}
	return c.RenderInvalid("measure", "Measure "+v.Batch.Code, d)
}

type correctData struct {
	domain.BatchView
	F     *web.Form
	Extra []web.Option
}

func (s *server) correctData(c *web.Ctx, f *web.Form) (correctData, error) {
	v, err := s.load(c)
	d := correctData{BatchView: v, F: f}
	if err != nil {
		return d, err
	}
	known := map[int64]bool{}
	for _, r := range v.Rows {
		known[r.Material.ID] = true
	}
	list, err := s.svc.Materials("", "")
	if err != nil {
		return d, err
	}
	for _, m := range list {
		if m.Material.Active && !known[m.Material.ID] {
			unit := "g/L"
			if m.Material.IsDye() {
				unit = "% owf"
			}
			d.Extra = append(d.Extra, web.Option{Value: web.IDString(m.Material.ID), Label: m.Material.Label() + ", " + unit})
		}
	}
	return d, nil
}

func (s *server) correctForm(c *web.Ctx) error {
	d, err := s.correctData(c, web.NewForm(nil))
	if err != nil {
		return err
	}
	if d.CanSay && d.Advice.Possible {
		for _, r := range d.Rows {
			if r.Add > 0 {
				d.F.Values.Set(fmt.Sprintf("add_%d", r.Material.ID), web.FormatFloat(r.Add))
			}
		}
	}
	return c.Render("correct", "Correct "+d.Batch.Code, d)
}

func (s *server) correctSave(c *web.Ctx) error {
	d, err := s.correctData(c, c.Form())
	if err != nil {
		return err
	}
	f := d.F
	var adds []domain.Add
	for _, r := range d.Rows {
		if v := f.Float(fmt.Sprintf("add_%d", r.Material.ID), r.Material.Code, 0, 15, false); v > 0 {
			adds = append(adds, domain.Add{MaterialID: r.Material.ID, Amount: v})
		}
	}
	extra := f.ID("extra_id", "Other material", false)
	if v := f.Float("extra", "Amount of the other material", 0, 200, false); extra != 0 && v > 0 {
		adds = append(adds, domain.Add{MaterialID: extra, Amount: v})
	} else if extra != 0 || v > 0 {
		f.Fail("extra", "Choose the other material and enter its amount.")
	}
	if f.OK() {
		err := s.svc.Correct(c.Actor(), d.Batch.ID, adds)
		if err == nil {
			return c.Redirect(path("batches", d.Batch.ID), "ok", "Correction ordered. Weigh the additions.")
		}
		if !f.Absorb(err) {
			return err
		}
	}
	return c.RenderInvalid("correct", "Correct "+d.Batch.Code, d)
}

func (s *server) recipeFromBatch(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	recipe, err := s.svc.RecipeFromBatch(c.Actor(), id)
	if err != nil {
		return err
	}
	return c.Redirect(path("recipes", recipe), "ok", "Draft version made from this dye lot. Confirm it with a laboratory dip before approval.")
}
