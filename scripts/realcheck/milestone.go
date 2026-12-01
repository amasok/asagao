package main

import (
	"fmt"
	"strings"
)

// milestoneConvert records what Asana answers when a task with a start date is turned
// into a milestone without clearing it (#62): a 400, a 200 that drops the start date, or
// a refusal of the conversion; and what asagao does around it: the refusal before the
// outbox (store.UpdateTaskLocal), a conversion queued while the cache did not know the
// start date, and the cache after a pull of a task Asana turned into a milestone.
// Only tasks of the run's project are written.
func (c *Check) milestoneConvert() {
	pre := c.Made.Prefix
	c.group("#62 開始日のあるタスクをマイルストーンに変える")
	if c.p == "" {
		out := c.tool("create_project", "create_project", M{"name": pre, "team": c.team})
		c.p = str(out, "project_gid")
		if c.p == "" {
			c.must("create_project の gid", fmt.Errorf("%v", out))
		}
		c.Made.add(&c.Made.Projects, c.p)
	}

	// Asana itself, on tasks made by POST (the first right after it is made).
	post := func(name string, data M) string {
		data["name"] = pre + "-" + name
		data["projects"] = []string{c.p}
		b, err := c.R.WriteBody(c.ctx, c.Made, "POST", "/tasks", M{"data": data})
		g := str(decode(b), "data", "gid")
		if !gidRE.MatchString(g) {
			c.must("POST "+name, fmt.Errorf("%s %s", errText(err), oneLine(string(b))))
		}
		c.Made.add(&c.Made.Tasks, g)
		return g
	}
	put := func(step, gid string, data M) {
		b, err := c.R.WriteBody(c.ctx, c.Made, "PUT", "/tasks/"+gid, M{"data": data})
		c.Rep.note("Asana: "+step, answerBody(b, err))
		c.reportKind("Asana: "+step+" のあと (GET)", gid, false)
	}
	g := post("MC1", M{"start_on": "2030-06-01", "due_on": "2030-06-10"})
	put("作った直後の開始日+期日のタスクを milestone に", g, M{"resource_subtype": "milestone"})
	g = post("MC2", M{"start_on": "2030-06-01", "due_on": "2030-06-10"})
	c.reportKind("MC2 (作ったあと、変える前)", g, false)
	put("開始日+期日のタスクを milestone に", g, M{"resource_subtype": "milestone"})
	put("開始日と同じ日の start_on を付けたまま milestone に", g, M{"resource_subtype": "milestone", "start_on": "2030-06-01"})
	put("start_on を null にして milestone に", g, M{"resource_subtype": "milestone", "start_on": nil})
	g = post("MC3", M{"due_on": "2030-06-10"})
	put("期日だけのタスクを milestone に", g, M{"resource_subtype": "milestone"})
	g = post("MC4", M{"start_on": "2030-06-01", "due_on": "2030-06-10"})
	put("期日も一緒に変えて milestone に", g, M{"resource_subtype": "milestone", "due_on": "2030-06-12"})

	// asagao: the cache knows the start date, so the conversion is refused before the outbox.
	t := c.createTask(M{"name": pre + "-MC5", "project": c.p, "start_on": "2030-07-01", "due_on": "2030-07-10"})
	c.syncClean("MC5 を作った")
	before := c.outbox()
	out, err := c.R.CLI(c.ctx, "--json", "task", "type", t, "milestone")
	c.Rep.check("開始日のあるタスクを milestone にするのは CLI で断る", err != nil, strings.TrimSpace(oneLine(string(out))+" "+errText(err)))
	var mo M
	err = c.R.Tool(c.ctx, "update_task", M{"gid": t, "resource_subtype": "milestone"}, &mo)
	c.Rep.check("MCP でも断る", err != nil, errText(err)+show(mo))
	c.Rep.check("断った変更は outbox に積まない", len(toDiscard(before, c.outbox(), c.Made.Tasks)) == 0, "")
	c.tool("開始日を外して milestone に (MCP)", "update_task", M{"gid": t, "resource_subtype": "milestone", "start_on": ""})
	c.syncClean("開始日を外して milestone に")
	c.kindIs("開始日を外して milestone にした MC5", t, "milestone", "")

	// asagao: the start date was set in Asana after the last pull, so the cache does not
	// know it when the conversion is queued; the push sends it and Asana answers.
	t = c.createTask(M{"name": pre + "-MC6", "project": c.p, "due_on": "2030-08-10"})
	c.syncClean("MC6 を作った")
	b, aerr := c.R.WriteBody(c.ctx, c.Made, "PUT", "/tasks/"+t, M{"data": M{"start_on": "2030-08-01", "due_on": "2030-08-10"}})
	c.Rep.note("Asana: MC6 に start_on (asagao は知らない)", answer(b, aerr))
	before = c.outbox()
	var seen []string
	if _, err := c.startDrops(&seen); err != nil {
		c.Rep.fail("outbox discarded", err.Error())
	}
	out, err = c.R.CLI(c.ctx, "--json", "task", "type", t, "milestone")
	c.Rep.note("asagao: キャッシュが開始日を知らないまま task type milestone", strings.TrimSpace(oneLine(string(out))+" "+errText(err)))
	c.syncClean("そのあとの sync")
	var ds []M
	_ = c.R.JSON(c.ctx, &ds, "outbox", "discarded", "--limit", "5")
	found := false
	for _, d := range ds {
		found = found || strings.Contains(show(d), t) && strings.Contains(str(d, "reason"), "2030-08-01")
	}
	c.Rep.check("マイルストーンにする変更を、理由付きで送れなかった変更にした", found, show(ds))
	c.startMarkNote("asagao: MC6 のあと", &seen)
	c.kindIs("Asana の開始日が残り、キャッシュも同じ (MC6)", t, "default_task", "2030-08-01")
	c.discardFailed("MC6", before)

	// Turned into a milestone in Asana (as the web app does): what a pull leaves in the cache.
	t = c.createTask(M{"name": pre + "-MC7", "project": c.p, "start_on": "2030-09-01", "due_on": "2030-09-10"})
	c.syncClean("MC7 を作った")
	b, aerr = c.R.WriteBody(c.ctx, c.Made, "PUT", "/tasks/"+t, M{"data": M{"resource_subtype": "milestone"}})
	c.Rep.note("Asana: MC7 を milestone に (開始日はそのまま)", answerBody(b, aerr))
	if aerr != nil {
		b, aerr = c.R.WriteBody(c.ctx, c.Made, "PUT", "/tasks/"+t, M{"data": M{"resource_subtype": "milestone", "start_on": nil}})
		c.Rep.note("Asana: MC7 を milestone に (start_on を null)", answerBody(b, aerr))
	}
	c.syncClean("Asana で milestone にしたあと")
	as, _ := c.asana("/tasks/"+t, "opt_fields=resource_subtype,start_on,due_on")
	c.kindIs("pull したあとのキャッシュが Asana と同じ (MC7)", t, str(as, "resource_subtype"), str(as, "start_on"))
}

// reportKind records a task's type and dates in Asana (and in the cache with cache).
func (c *Check) reportKind(name, gid string, cache bool) {
	as, err := c.asana("/tasks/"+gid, "opt_fields=resource_subtype,start_on,due_on")
	s := fmt.Sprintf("Asana resource_subtype=%v start_on=%v due_on=%v", get(as, "resource_subtype"), get(as, "start_on"), get(as, "due_on"))
	if err != nil {
		s = "Asana: " + errText(err)
	}
	if cache {
		ca := c.cacheTask(gid)
		s += fmt.Sprintf(" / キャッシュ resource_subtype=%v start_on=%v due_on=%v", get(ca, "resource_subtype"), get(ca, "start_on"), get(ca, "due_on"))
	}
	c.Rep.note(name, s)
}

// kindIs checks a task's type and start date in Asana and in the cache.
func (c *Check) kindIs(name, gid, subtype, start string) {
	as, err := c.asana("/tasks/"+gid, "opt_fields=resource_subtype,start_on")
	ca := c.cacheTask(gid)
	ok1, d1 := same("resource_subtype", str(ca, "resource_subtype"), str(as, "resource_subtype"), subtype)
	ok2, d2 := same("start_on", str(ca, "start_on"), str(as, "start_on"), start)
	c.Rep.check(name, err == nil && ok1 && ok2, strings.TrimSpace(errText(err)+" "+d1+" "+d2))
}
