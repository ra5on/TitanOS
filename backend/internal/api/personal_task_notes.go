package api

// 1.83 (AP H.2): the notes of a task – what one run leaves for the next
// ("zuletzt gemeldete Absender", "letzter geprüfter Stand"). The model sets
// them with task_note_set, only in a run of the task itself (the task
// comes from the run, never from an argument); the person sees and edits
// them on the page Aufträge. Never a secret. Notes set after foreign
// content keep the source "foreign" and go into the next run with a
// warning. Task.MailSeen (AP F.1) stays the machine state of the mail
// digest and is not mixed into them.
