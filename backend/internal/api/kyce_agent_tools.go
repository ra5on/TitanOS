package api

// The tools of a run of Kyce (docs/KYCE.md "Werkzeuge"): the tools of the
// specification (memory, skills, chat search, schedules, delegate) on the
// account's own data in the area agent, the tools of the layer of TitanOS
// (kyceLayerTools) with the administrator's ceiling and the person's
// choice, and notify. What the rights put at never is not offered at all;
// ask waits for the person's approval card in TitanOS. After foreign
// content (mail, web, files, earlier chats) the run is tainted: from then
// on every action with an effect asks, and skills are not written.

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/activity"
	"github.com/ra5on/TitanOS/backend/internal/agent"
	"github.com/ra5on/TitanOS/backend/internal/auth"
	"github.com/ra5on/TitanOS/backend/internal/kyce"
	"github.com/ra5on/TitanOS/backend/internal/notify"
)

// kyceGroupNames say what a group of tools holds (tools_load).
var kyceGroupNames = map[string]string{
	"files":       "Dateien auf dem NAS: auflisten, suchen, lesen, schreiben, verschieben",
	"mail":        "Mail: lesen, suchen, Entwürfe, senden, verschieben",
	"calendar":    "Kalender: Termine lesen, suchen, anlegen, ändern, einladen",
	"contacts":    "Kontakte: suchen, anlegen, ändern",
	"reminders":   "Erinnerungen: Aufgaben lesen, anlegen, erledigen",
	"notes":       "Notizen: suchen, lesen, anlegen, ändern",
	"web":         "Internet: Websuche, Seiten lesen, Recherche, Wetter, Fußball",
	"help":        "Handbuch von TitanOS",
	"home":        "Home Assistant: Geräte, Zustände, Schalten",
	"nas.view":    "Zustand des NAS: Speicher, Sicherungen, Netzwerk, Container, Protokolle",
	"nas.control": "Das NAS steuern: Container, VMs, Sicherungen, Updates, Neustart",
}

// kyceForeignAreas give foreign content: reading them taints the run.
var kyceForeignAreas = setOf("files", "mail", "calendar", "contacts", "reminders", "notes", "web")

// kyceBox is the toolbox of one run.
type kyceBox struct {
	s     *Server
	u     auth.User
	rs    *kyceRunState
	kind  string // chat, scheduled, assist, sub
	store *kyce.Store
	emit  func(kyce.Event)
	// tools are the tools of the layer the rights allow, by name; groups
	// their names per area.
	tools  map[string]*personalModelTool
	groups map[string][]string
	loaded map[string]bool
	all    bool
	// project of the run's chat ("" none): the default of the tools
	// project and schedule.
	project string
	// tainted, kept in the run state (shared with sub-agents).
}

func (s *Server) kyceToolbox(u auth.User, rs *kyceRunState, kind string, store *kyce.Store, emit func(kyce.Event)) *kyceBox {
	b := &kyceBox{s: s, u: u, rs: rs, kind: kind, store: store, emit: emit, tools: map[string]*personalModelTool{}, groups: map[string][]string{}, loaded: map[string]bool{}}
	// The tools of Home Assistant's MCP server for connections set to MCP
	// (kyce_hamcp.go) stand beside those of the layer.
	listCtx, cancel := context.WithTimeout(context.Background(), kyceHAMCPList)
	defer cancel()
	for _, t := range append(s.personalModelTools(u), s.kyceHAMCPTools(listCtx, u)...) {
		if !kyceLayerTools[t.Name] && !strings.HasPrefix(t.Name, kyceHAMCPPrefix) || !s.kyceToolAllowed(u, t) {
			continue
		}
		area := kyceAreaOfCap(t.Cap)
		b.tools[t.Name] = t
		b.groups[area] = append(b.groups[area], t.Name)
	}
	b.all = len(b.tools) <= kyceAllTools
	return b
}

func (b *kyceBox) tainted() bool {
	b.rs.mu.Lock()
	defer b.rs.mu.Unlock()
	return b.rs.tainted
}

func (b *kyceBox) taint() {
	b.rs.mu.Lock()
	b.rs.tainted = true
	b.rs.mu.Unlock()
}

// groupLines are the groups for the system prompt; none when all tools
// are offered at once.
func (b *kyceBox) groupLines() []string {
	if b.all {
		return nil
	}
	var out []string
	for _, a := range kyceAreas {
		if names := b.groups[a.ID]; len(names) > 0 {
			out = append(out, fmt.Sprintf("%s: %s (%d Werkzeuge)", a.ID, kyceGroupNames[a.ID], len(names)))
		}
	}
	return out
}

// specAllowed: the tool of the specification exists for this run.
func (b *kyceBox) specAllowed(name string) bool {
	if b.kind == "sub" && kyce.NotDelegated[name] {
		return false
	}
	if b.kind == kyce.KindAssist && name == "delegate" {
		return false
	}
	if name == "delegate" {
		return true
	}
	return b.s.kyceChoice(b.u, kyce.AgentArea, kyceActRead) != "never"
}

func (b *kyceBox) Specs() []agent.ToolSpec {
	var out []agent.ToolSpec
	for _, t := range append(kyce.SpecTools(), kyce.ProjectTool()) {
		if b.specAllowed(t.Name) {
			out = append(out, kyce.Spec(t.Name, t.Description, t.Params))
		}
	}
	if b.s.kyceCeiling(b.u, "notify") != kyceNever && b.kind != "sub" {
		out = append(out, kyce.Spec("notify", "Der Person eine kurze Mitteilung aufs Handy und in TitanOS schicken (höchstens 300 Zeichen). Beispiel: {\"text\":\"Die Sicherung ist fertig.\"}",
			map[string]any{"type": "object", "properties": map[string]any{"text": map[string]any{"type": "string"}}, "required": []string{"text"}}))
	}
	if !b.all {
		out = append(out, kyce.Spec("tools_load", "Eine Gruppe von Werkzeugen aus WERKZEUGGRUPPEN laden; danach stehen ihre Werkzeuge zur Verfügung. Beispiel: {\"group\":\"mail\"}",
			map[string]any{"type": "object", "properties": map[string]any{"group": map[string]any{"type": "string"}}, "required": []string{"group"}}))
	}
	var names []string
	for name, t := range b.tools {
		if b.all || b.loaded[kyceAreaOfCap(t.Cap)] {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	for _, name := range names {
		t := b.tools[name]
		out = append(out, kyce.Spec(t.Name, t.Description, t.Params))
	}
	return out
}

func refused(text string) kyce.Step { return kyce.Step{State: "refused", Result: text} }
func failed(err error) kyce.Step    { return kyce.Step{State: "failed", Result: err.Error()} }

func (b *kyceBox) Call(ctx context.Context, name string, args json.RawMessage) kyce.Step {
	if len(args) == 0 || string(args) == "null" {
		args = json.RawMessage("{}")
	}
	switch {
	case name == "tools_load":
		return b.load(args)
	case name == "notify" && b.kind != "sub":
		return b.notify(args)
	case kyce.IsSpecTool(name) || name == "project":
		if !b.specAllowed(name) {
			return refused("Dieses Werkzeug gibt es hier nicht.")
		}
		return b.spec(ctx, name, args)
	}
	t := b.tools[name]
	if t == nil {
		return refused("Unbekanntes oder nicht erlaubtes Werkzeug: " + name + ". Erlaubt ist nur, was in der Werkzeugliste steht.")
	}
	if !t.Change {
		return b.read(ctx, t, args)
	}
	return b.change(ctx, t, args)
}

func (b *kyceBox) load(args json.RawMessage) kyce.Step {
	var in struct {
		Group string `json:"group"`
	}
	_ = json.Unmarshal(args, &in)
	names := b.groups[in.Group]
	if len(names) == 0 {
		return refused("Diese Gruppe gibt es nicht. Gruppen: " + strings.Join(b.groupIDs(), ", "))
	}
	b.loaded[in.Group] = true
	sort.Strings(names)
	return kyce.Step{State: "done", Result: "Geladen: " + in.Group + " (" + strings.Join(names, ", ") + ")."}
}

func (b *kyceBox) groupIDs() []string {
	var out []string
	for _, a := range kyceAreas {
		if len(b.groups[a.ID]) > 0 {
			out = append(out, a.ID)
		}
	}
	return out
}

func (b *kyceBox) notify(args json.RawMessage) kyce.Step {
	if b.s.kyceCeiling(b.u, "notify") == kyceNever {
		return refused("Mitteilungen sind für dieses Konto nicht erlaubt.")
	}
	var in struct {
		Text string `json:"text"`
	}
	_ = json.Unmarshal(args, &in)
	text := personalLimitText(strings.Join(strings.Fields(in.Text), " "), 300)
	if len([]rune(text)) < 3 || b.s.opts.Notify == nil {
		return refused("text fehlt.")
	}
	if !b.s.kyceNotifyAllowed(b.u, time.Now()) {
		return refused("Heute wurden schon so viele Mitteilungen geschickt, wie erlaubt sind.")
	}
	b.s.opts.Notify.NotifyTo(notify.Info, "kyce", "Kyce: "+text, []notify.Target{{User: b.u.Name, Push: true}}, false, notify.About{Ref: "kyce", Link: "/kyce"})
	return kyce.Step{State: "done", Result: "Mitteilung geschickt."}
}

// asks tells whether an action of this run waits for the person: the
// choice says ask, the run is tainted or scheduled and the action has an
// effect.
func (b *kyceBox) asks(choice, act string) bool {
	if choice == "ask" {
		return true
	}
	return act != kyceActRead && (b.tainted() || b.kind == kyce.KindScheduled)
}

// approve asks the person and waits for the decision. The step it returns
// is only used when ok is false.
func (b *kyceBox) approve(ctx context.Context, tool, summary string, args json.RawMessage) (kyce.Step, bool) {
	if b.kind == kyce.KindAssist {
		return refused("Dafür braucht es die Zustimmung der Person in TitanOS; über die Sprachsteuerung geht das nicht. Sag das kurz."), false
	}
	a, ok := b.s.kyceApprovalAsk(b.u, tool, summary, args)
	if !ok {
		return refused("Zu viele offene Freigaben; die Person muss erst die anderen entscheiden."), false
	}
	ch, done := b.s.kyceWait(a.ID)
	defer done()
	step := kyce.Step{Name: tool, Args: args, State: "asking", Summary: summary, Approval: a.ID}
	b.emit(kyce.Event{Type: "approval", Step: &step})
	decided := func(approved bool) (kyce.Step, bool) {
		if !approved {
			return kyce.Step{State: "denied", Summary: summary, Approval: a.ID}, false
		}
		if !b.s.kyceApprovalUse(b.u, a.ID, tool, summary, args) {
			return kyce.Step{State: "expired", Summary: summary, Approval: a.ID, Result: "Die Freigabe gilt nicht mehr."}, false
		}
		return kyce.Step{}, true
	}
	// Decided before the wait began (an open card reused).
	switch b.s.kyceApprovalStateOf(b.u, a.ID) {
	case "approved":
		return decided(true)
	case "denied":
		return decided(false)
	}
	timer := time.NewTimer(time.Until(a.Expires))
	defer timer.Stop()
	select {
	case approved := <-ch:
		return decided(approved)
	case <-timer.C:
		return kyce.Step{State: "expired", Summary: summary, Approval: a.ID, Result: "Die Person hat nicht rechtzeitig entschieden."}, false
	case <-ctx.Done():
		return kyce.Step{State: "expired", Summary: summary, Approval: a.ID, Result: "Abgebrochen."}, false
	}
}

func (b *kyceBox) record(tool, summary string) {
	if a := b.s.core().activity; a != nil {
		a.Record(activity.Entry{User: b.u.Name, Via: activity.ViaKyce, Action: "kyce " + tool, Target: personalLimitText(summary, 200), Status: 200, OK: true})
	}
}

// ---------- the tools of the layer ----------

func (b *kyceBox) read(ctx context.Context, t *personalModelTool, args json.RawMessage) kyce.Step {
	area := kyceAreaOfCap(t.Cap)
	choice := b.s.kyceChoice(b.u, area, kyceActRead)
	if choice == "never" {
		return refused("Nicht erlaubt (Einstellungen › Kyce).")
	}
	if _, err := b.s.kyceShareGate(b.u, t.Name, args); err != nil {
		return refused(err.Error())
	}
	built := b.builtLink(t.Name, args)
	if choice == "ask" || built != "" {
		summary := "Kyce möchte lesen: " + t.Name + " " + personalLimitText(string(args), 200)
		if built != "" {
			summary = "Kyce möchte eine Webadresse öffnen, die weder du noch die Suche genannt haben: " + personalLimitText(built, 300)
		}
		if step, ok := b.approve(ctx, t.Name, summary, args); !ok {
			return step
		}
	}
	ctx, cancel := context.WithTimeout(b.s.kyceCtx(ctx, b.u), 2*time.Minute)
	defer cancel()
	text, err := t.read(ctx, b.u, args)
	if err != nil {
		return b.failedStep(t, args, err, "")
	}
	foreign := kyceForeignAreas[area] || t.Web || t.Foreign
	if foreign {
		b.taint()
	}
	if kyceLinkTools[t.Name] {
		b.knowLinks(text)
	}
	return kyce.Step{State: "done", Result: kyce.Clean(text), Foreign: foreign}
}

func (b *kyceBox) plan(ctx context.Context, t *personalModelTool, args json.RawMessage) (personalPlanned, bool, error) {
	card, err := b.s.kyceShareGate(b.u, t.Name, args)
	if err != nil {
		return personalPlanned{}, false, err
	}
	ctx, cancel := context.WithTimeout(b.s.kyceCtx(ctx, b.u), time.Minute)
	defer cancel()
	planned, err := t.plan(ctx, b.u, "", args)
	if err == nil && planned.Destroy {
		err = fmt.Errorf("das würde endgültig löschen; Kyce verschiebt nur in den Papierkorb")
	}
	return planned, card, err
}

func (b *kyceBox) change(ctx context.Context, t *personalModelTool, args json.RawMessage) kyce.Step {
	area, act := kyceAreaOfCap(t.Cap), kyceToolAction(t)
	if b.s.mcpPIMDenied(b.u, t, area, act) {
		return refused("Nicht erlaubt (Einstellungen › Kyce).")
	}
	planned, card, err := b.plan(ctx, t, args)
	if err != nil {
		return refused(b.serviceError(t, args, err).Error())
	}
	ask := card || b.s.kyceToolAsksFor(b.u, t, planned) || b.asks("", act)
	if ask {
		step, ok := b.approve(ctx, t.Name, planned.Summary, planned.Args)
		if !ok {
			step.Name = t.Name
			return step
		}
		// Planned again from the data now: what changed meanwhile is not
		// what the person approved.
		again, _, err := b.plan(ctx, t, args)
		if err != nil {
			return refused(b.serviceError(t, args, err).Error())
		}
		if again.Summary != planned.Summary || !sameJSON(again.Args, planned.Args) {
			return refused("Das hat sich inzwischen geändert; nicht ausgeführt. Frag die Person erneut.")
		}
		planned = again
	}
	if kyceSendTools[t.Name] && !b.s.kyceDailyAllowed(b.u, "mail", kyceMailDaily, time.Now()) {
		return refused(fmt.Sprintf("Heute wurden schon so viele Mails gesendet, wie Kyce darf (%d).", kyceMailDaily))
	}
	kept, err := b.s.kyceTrashKeep(b.u, t.Name, planned)
	if err != nil {
		return refused(err.Error())
	}
	ctx, cancel := context.WithTimeout(b.s.kyceCtx(ctx, b.u), 2*time.Minute)
	defer cancel()
	text, err := t.do(ctx, b.u, planned)
	if kept != nil {
		kept(err == nil)
	}
	if err != nil {
		return b.failedStep(t, args, err, planned.Summary)
	}
	b.record(t.Name, planned.Summary)
	if t.Foreign {
		// What another program answered: data, and the run is tainted.
		b.taint()
		return kyce.Step{State: "done", Result: kyce.Clean(text), Summary: planned.Summary, Foreign: true}
	}
	return kyce.Step{State: "done", Result: text, Summary: planned.Summary}
}

// failedStep is a tool that failed. The error of a tool of another
// program (Home Assistant's MCP server) can carry its text: it taints the
// run and is cleaned like a result.
func (b *kyceBox) failedStep(t *personalModelTool, args json.RawMessage, err error, summary string) kyce.Step {
	text := b.serviceError(t, args, err).Error()
	if t.Foreign {
		b.taint()
		return kyce.Step{State: "failed", Result: kyce.Clean(text), Summary: summary, Foreign: true}
	}
	return kyce.Step{State: "failed", Result: text, Summary: summary}
}

// serviceError names the service behind a failed tool: a call of Home
// Assistant says which one, the cause and the technical detail (1.97);
// other errors stay as they are.
func (b *kyceBox) serviceError(t *personalModelTool, args json.RawMessage, err error) error {
	if kyceAreaOfCap(t.Cap) != "home" {
		return err
	}
	return kyceHAError(b.s.kyceHAOfArgs(args), err)
}

// ---------- the tools of the specification ----------

// specSummary is the sentence of an approval card for a tool of the area
// agent.
func specSummary(name string, args json.RawMessage) string {
	var a struct {
		Target, Action, Content, Old, Name, ID, When, Title, Prompt string
	}
	_ = json.Unmarshal(args, &a)
	where := "im Gedächtnis"
	if a.Target == "user" {
		where = "im Profil"
	}
	switch name {
	case "memory":
		switch a.Action {
		case "remove":
			return "Kyce möchte " + where + " löschen: „" + personalLimitText(a.Old, 200) + "“"
		case "patch":
			return "Kyce möchte " + where + " ändern: „" + personalLimitText(a.Old, 100) + "“ → „" + personalLimitText(a.Content, 200) + "“"
		}
		return "Kyce möchte sich " + where + " merken: „" + personalLimitText(a.Content, 250) + "“"
	case "skill_manage":
		verb := map[string]string{"create": "anlegen", "patch": "ändern", "delete": "löschen"}[a.Action]
		n := a.Name
		if n == "" {
			if h, err := kyce.ParseSkill(a.Content); err == nil {
				n = h.Name
			}
		}
		return "Kyce möchte den Skill „" + n + "“ " + verb
	case "project":
		return kyce.ProjectSummary(args)
	case "schedule":
		switch a.Action {
		case "create":
			return "Kyce möchte einen Zeitplan anlegen: „" + personalLimitText(a.Title, 80) + "“ · " + a.When + " · " + personalLimitText(a.Prompt, 150)
		case "remove":
			return "Kyce möchte den Zeitplan " + a.ID + " löschen"
		}
		return "Kyce möchte den Zeitplan " + a.ID + " ändern (" + a.Action + ")"
	}
	return "Kyce möchte " + name + " ausführen"
}

func (b *kyceBox) spec(ctx context.Context, name string, args json.RawMessage) kyce.Step {
	if name == "delegate" {
		return b.delegate(ctx, args)
	}
	act := kyce.Act(name, args)
	choice := b.s.kyceChoice(b.u, kyce.AgentArea, act)
	if choice == "never" {
		return refused("Nicht erlaubt (Einstellungen › Kyce › Kyces Gedächtnis, Skills, Zeitpläne und Projekte).")
	}
	tainted := b.tainted()
	// Skills are never written after foreign content: say so at once
	// instead of asking the person first.
	if name == "skill_manage" && tainted && act == kyceActWrite {
		_, err := b.store.SkillManage(args, true, time.Now())
		if err != nil {
			return refused(err.Error())
		}
	}
	if b.asks(choice, act) {
		if step, ok := b.approve(ctx, name, specSummary(name, args), args); !ok {
			return step
		}
	}
	now, zone := time.Now(), b.s.kyceZone()
	var text string
	var err error
	switch name {
	case "memory":
		text, err = b.store.MemoryTool(args)
	case "project":
		text, err = b.store.ProjectToolRun(args, b.project, now)
	case "skill_view":
		text, err = b.store.SkillView(args)
	case "skill_manage":
		text, err = b.store.SkillManage(args, tainted, now)
	case "chat_search":
		var chats []*kyce.Chat
		if chats, err = b.store.AllChats(); err == nil {
			text, err = kyce.SearchTool(chats, args, b.rs.id, zone)
			if err == nil {
				b.taint()
			}
		}
		if err == nil {
			return kyce.Step{State: "done", Result: text, Foreign: true}
		}
	case "schedule":
		text, err = b.store.ScheduleTool(args, b.kind == kyce.KindScheduled, b.project, now, zone, func(x kyce.Schedule) (string, error) {
			started, err := b.s.kyceFire(b.u, x)
			return started.Chat, err
		})
	}
	if err != nil {
		return failed(err)
	}
	if act != kyceActRead {
		b.record(name, specSummary(name, args))
	}
	return kyce.Step{State: "done", Result: text}
}

// delegate runs sub-agents one after another: no history, only their task,
// no memory, skills, schedules or further delegation; only their answers
// come back.
func (b *kyceBox) delegate(ctx context.Context, args json.RawMessage) kyce.Step {
	var in struct {
		ID    string   `json:"id"`
		Task  string   `json:"task"`
		Tasks []string `json:"tasks"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return refused("Argumente nicht lesbar.")
	}
	tasks := in.Tasks
	if strings.TrimSpace(in.Task) != "" {
		tasks = append([]string{in.Task}, tasks...)
	}
	var clean []string
	for _, t := range tasks {
		if t = strings.TrimSpace(t); t != "" {
			clean = append(clean, personalLimitText(t, 4000))
		}
	}
	if len(clean) == 0 || len(clean) > 6 {
		return refused("task oder tasks (1 bis 6) fehlt.")
	}
	model := b.s.kyceModelsFor(b.u).Text
	src := b.s.kyceModels(ctx)
	if src == nil || model.Name == "" {
		return failed(fmt.Errorf("kein Sprachmodell"))
	}
	native := b.s.kyceNative(ctx, src, model.Name)
	var out strings.Builder
	foreign := false
	for i, task := range clean {
		sub := &kyceBox{s: b.s, u: b.u, rs: b.rs, kind: "sub", store: b.store, emit: b.emit, tools: b.tools, groups: b.groups, loaded: map[string]bool{}, all: b.all}
		system := kyce.SystemPrompt(kyce.PromptInput{Person: b.u.Name, Now: time.Now(), Zone: b.s.kyceZone(), Groups: sub.groupLines(), Kind: "sub"})
		res := kyce.Run(ctx, kyce.Config{Model: src, ModelName: model.Name, Context: model.Context, Think: kyceThink(model.Think), System: system, Prompt: task, Tools: sub, Native: native, MaxSteps: 8})
		fmt.Fprintf(&out, "Teilaufgabe %d: %s\n", i+1, task)
		switch {
		case res.Err != nil:
			out.WriteString("Ergebnis: fehlgeschlagen (" + kyceRunError(res.Err) + ")\n\n")
		default:
			out.WriteString("Ergebnis: " + res.Answer + "\n\n")
		}
		for _, st := range res.Steps {
			foreign = foreign || st.Foreign
		}
		if ctx.Err() != nil {
			break
		}
	}
	return kyce.Step{State: "done", Result: strings.TrimSpace(out.String()), Foreign: foreign}
}
