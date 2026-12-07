package agent

// 114-1 (owner 19 Nov 2026, chat "E Mail Versenden Nicht Möglich" with
// gpt-oss:20b): "Kannst du eine email an … senden" got "Ich kann leider
// keine E-Mails versenden" without a single tool call. With many tools only
// the core areas are offered and mail sits behind tools_load; a model that
// does not load it answers from what it sees. When the person's message is
// plainly about mail, the calendar, reminders or contacts, the runner loads
// that area before the first round, without the model – like "home" for
// questions from Home Assistant. Loading only picks among the tools the
// toolbox offers this account: it opens nothing the rights close. An area
// that is closed for the account (Mail off, no mailbox, reading switched
// off) gets a note with the reason instead, so that the answer names it
// and where to change it rather than promising or refusing blindly.
