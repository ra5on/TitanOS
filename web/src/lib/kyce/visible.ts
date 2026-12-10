// 1.98 (owner 10.12.2026): Kyce is hidden in TitanOS; Kyce for Android and the MCP tools stay.
// Every entry point of Kyce in the web UI (program, home screen, the Kyce
// field in Mail, Kalender, Kontakte and Notizen, Einstellungen › Kyce, the
// Kyce rights under Benutzer, menus, search) asks this constant. The code,
// the routes and the data stay; a direct address such as /settings/kyce
// still opens. `true` brings everything back.
export const kyceVisible: boolean = false;
