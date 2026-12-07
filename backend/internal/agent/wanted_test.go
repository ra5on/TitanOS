package agent

import (
	"context"
	"encoding/json"
)

// wantTools offers more than lazyFrom tools: files, docker and, when open,
// mail and calendar; closed areas say why (Explainer).
type wantTools struct {
	kindTools
	mailOpen bool
}

func (p *wantTools) Specs(chat *Chat) []ToolSpec {
	out := p.kindTools.Specs(chat)
	add := func(name, area string) {
		var s ToolSpec
		s.Type = "function"
		s.Function.Name = name
		s.Area, s.Kind = area, KindRead
		out = append(out, s)
	}
	if p.mailOpen {
		add("mail_send", AreaMail)
	}
	add("calendar_list", AreaCalendar)
	return out
}

func (p *wantTools) Missing() map[string]string {
	if p.mailOpen {
		return nil
	}
	return map[string]string{AreaMail: "Mail is not switched on for this account (Benutzer › Konto › Apps) or has no mailbox yet"}
}

func (p *wantTools) Prepare(ctx context.Context, chat *Chat, name string, args json.RawMessage) (Prepared, error) {
	switch name {
	case "mail_send":
		return Prepared{Tool: name, Args: args, Mode: ModeAllow, Kind: KindChange, Area: AreaMail}, nil
	case "calendar_list":
		return Prepared{Tool: name, Args: args, Mode: ModeAllow, Kind: KindRead, Area: AreaCalendar}, nil
	}
	return p.kindTools.Prepare(ctx, chat, name, args)
}

// draftTools: mail_send is a draft ("Nur Vorschläge").
type draftTools struct{ wantTools }

func (d *draftTools) Prepare(ctx context.Context, chat *Chat, name string, args json.RawMessage) (Prepared, error) {
	p, err := d.wantTools.Prepare(ctx, chat, name, args)
	if name == "mail_send" {
		p.Draft = true
	}
	return p, err
}

func (d *draftTools) Execute(ctx context.Context, chat *Chat, p Prepared) (Outcome, error) {
	if p.Draft {
		return Outcome{Text: `{"draft":true}`, Draft: &Draft{App: "mail", Kind: "compose"}}, nil
	}
	return d.wantTools.Execute(ctx, chat, p)
}
