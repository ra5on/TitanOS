package api

// 1.76 (PLAN §150, "eigenständig arbeiten"): a scheduled task can start
// when the NAS reports something – a failed backup, a disk in trouble, a
// container that stopped – instead of at a time. The run is an ordinary
// chat.ask in the task's chat with the message added as its reason; rights
// and cards as always. Only owners and administrators, who see these
// messages in the bell anyway.
