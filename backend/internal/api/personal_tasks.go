package api

// Scheduled tasks of the personal Agent (1.55, PLAN §139, owner
// 29.11.2026: "dass ich geplante Aufgaben manuell erstellen kann. Zum
// Beispiel Titel, die Anweisung und wann er das ausführen soll. An
// bestimmten Tagen, zu bestimmten Uhrzeiten, mit Wiederholungen"). The
// decisions of the round of questions: on the page Aufträge, repetition
// as in the calendar.
//
// A task is not a second engine: at its time the scheduler puts one
// ordinary chat.ask job with the instruction into the queue, in the chat
// of the task. Everything after that – tools, rights, approval cards,
// notices – is the Agent as if the person had typed the instruction then.
// A change at "Nachfragen" waits on its card; nothing runs with more
// rights than the person has.
//
// Runs missed while the NAS was off are caught up once, not one by one.
