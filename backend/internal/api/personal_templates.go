package api

// 1.83 (AP H.5, H.6): templates of scheduled Agent tasks. A template is a
// prompt with its plan, a repetition, parameters (time, weekday, place),
// an autonomy profile, limits of a run and a note on its risk. Made into a
// task in one step (POST …/tasks/from-template, or by the model with
// schedule_from_template: a card like schedule_create with kind agent).
// The person keeps own templates ("Als Vorlage speichern", at most 50) and
// moves one as JSON (export without secrets, import validated).
//
// Templates are not skills: a skill (personal_skills.go) is a fixed chain
// of jobs the person starts; a template makes a scheduled Agent task that
// the model works on at its times, with the rights of the person.
//
// The autonomy profile is advice only: it never changes a right, the
// section "Selbstständige Läufe" or the task's Allow list (K.6). Watchers
// that need a reaction within minutes (a full volume, a stopped container)
// belong to the monitoring rules of AP G – no model, deduplicated, with
// cooldown. Their templates make a daily report of trends instead and
// name the rule templates that do the minute work; an administrator may
// create those along with the task on the page (never the model: one card
// is one task).

// ---------- checks ----------

// ---------- from a template to a task ----------

// ---------- routes ----------

// ---------- the tool schedule_from_template ----------
