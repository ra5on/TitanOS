package agent

import (
	"time"
)

// The system prompt tells the model who it works for, how it works and
// what it knows about this NAS right now. It is short on purpose: a small
// local model loses rules in a long prompt, and every token costs context.

// PromptInput is what the prompt is built from.
type PromptInput struct {
	Host    string
	Version string
	// Instruction is the owner's instruction for every chat; Personal the
	// account's own. Both come from people, not from content.
	Instruction string
	Personal    string
	// Map is the short NAS map with descriptions (built by package api).
	Map      string
	Account  string
	Admin    bool
	Language string
	Now      time.Time
	// Snapshot is a short state report of the NAS (built by package api).
	Snapshot  string
	Locations []Location
	Project   *Project
	Memories  []Memory
	Skills    []Skill
	// Web: web tools are offered.
	Web bool
	// Missing are the areas without tools for this account now (a service
	// switched off, no right; 1.10).
	Missing []string
	// Origin of the chat: "schedule", "event", "homeassistant", "panel"
	// (the panel in Mail, Kontakte or Kalender, 1.13) or "".
	Origin string
	// Context is one line about what is open in the program of the panel
	// (1.13): a reference made by the server, never content.
	Context string
	// Autonomy of the chat: "" (start right away), "plan" or "ask".
	Autonomy string
	// Folder: the account has its folder in the share KI-Agent (root
	// share/KI-Agent); Notes are the person's own notes and guides there.
	Folder bool
	Notes  []string
}

// BuiltInSkills come with TitanOS; the person can switch them off. The
// model sees name and "when" in the prompt and reads the steps with
// skill_read (1.10). A tool of an area that is not loaded yet comes with
// tools_load first.
var BuiltInSkills = []Skill{
	{ID: "builtin-service-status", BuiltIn: true, Name: "Status of a service", When: "\"Wie ist der Status von Home Assistant/Plex/…?\", läuft …?",
		Steps: "1. Look for it everywhere: docker_list, vm_list, lxc_list, and for Home Assistant also ha_diagnostics.\n2. Several matches: ask_user which one, offer \"both\".\n3. For each: state, uptime, version and updates, address/ports, last backup, warnings in the logs of the last 24 h (container_logs / logs_search with since 24h).\n4. Answer with a small table and one sentence what you recommend."},
	{ID: "builtin-health", BuiltIn: true, Name: "Health check", When: "Gesundheitscheck, \"ist alles ok?\", regular report",
		Steps: "1. system_status, storage_overview, notifications, backup_status, update_status, disk_tests.\n2. docker_list (stopped or unhealthy containers, updates), vm_list, and ha_diagnostics if Home Assistant is connected.\n3. Report only what needs attention first (failed disks, degraded RAID, overdue backups, volumes over 85 %, high temperatures, stopped apps, updates), then one line \"everything else is fine\". Name what you could not check (agent_access)."},
	{ID: "builtin-slow", BuiltIn: true, Name: "Why is the NAS slow?", When: "\"Warum ist das NAS langsam?\", hängt, Last, seit wann langsam",
		Steps: "1. system_status: CPU load, memory, temperatures now.\n2. storage_overview: a rebuild or check (scrub) running, a disk with errors; disk_tests: a test running.\n3. docker_list and vm_list: who takes the most CPU and memory.\n4. monitoring_history (hours 24, or 168 for \"seit Tagen\"): since when, and whether disk latency or network is high. If it is switched off, say so.\n5. logs_search with minLevel warning and since 6h for errors around that time.\n6. Answer with the likely cause first, then the evidence and one step to fix it."},
	{ID: "builtin-night", BuiltIn: true, Name: "What happened last night?", When: "\"Was war heute Nacht?\", Morgenrückblick, \"was ist passiert?\", seit gestern",
		Steps: "1. The window: since yesterday 22:00 until now (or what the person says), as since/until.\n2. notifications; activity_log with that window; backup_status (did the night jobs run?).\n3. logs_search with minLevel warning and the window.\n4. If offered: ha_logbook (automations that ran, doors) and nvr_events (people and cars at the cameras) for the window.\n5. Report by time, most important first, in a few lines; say what you could not look at (hidden/why, agent_access)."},
	{ID: "builtin-full", BuiltIn: true, Name: "When are the disks full?", When: "\"Wann ist die Platte voll?\", Speicherprognose, wie lange reicht der Platz",
		Steps: "1. storage_overview: size and use of each volume now.\n2. capacity_forecast: growth per day and days until 90 % and full.\n3. Answer per volume with a date (today + days). If the monitoring history is off or too short, say so and where it is switched on (Einstellungen › Monitoring) instead of guessing."},
	{ID: "builtin-wrong", BuiltIn: true, Name: "The person says the answer is wrong", When: "\"Das stimmt nicht\", \"du siehst X nicht\", \"falsch\", Widerspruch",
		Steps: "1. Look at the result your answer came from and call that tool once more (with the same filter).\n2. Read hidden, why, note and total in it; call agent_access for your rights (Home Assistant release, folder rules, services off).\n3. If you may not see it: say exactly that and where the person releases it. If your answer was wrong: say what was wrong and give the right answer.\n4. Never search files for data of an app (Home Assistant, photos, cameras), and do not save the claim with memory_save before you checked it."},
	{ID: "builtin-whats-new", BuiltIn: true, Name: "What is new?", When: "\"Was ist neu?\", Neuerungen, Changelog, was bringt die Version",
		Steps: "1. release_notes (area updates) for the running version, or the version the person names.\n2. Summarise the five most useful changes in plain words, then what is known to be open.\n3. Without notes say so; never make up changes. For a newer version that is not installed: update_status."},
	{ID: "builtin-where", BuiltIn: true, Name: "Where do I set …?", When: "\"Wo stelle ich … ein?\", \"wie richte ich … ein?\", Einstellung finden",
		Steps: "1. docs_search with the German and the English word (e.g. \"Ruhemodus standby\").\n2. docs_read the best section if the hit is short.\n3. Answer with the path in the menu (Einstellungen › …) and the two or three steps; offer to do it if you have a tool for it."},
	{ID: "builtin-access", BuiltIn: true, Name: "What may you do?", When: "\"Was darfst du?\", \"was siehst du nicht?\", Rechte des Agenten",
		Steps: "1. agent_access.\n2. Answer in plain words: what you may do without asking, what asks first, what is forbidden or not available, and where each is changed."},
	{ID: "builtin-find-file", BuiltIn: true, Name: "Find a file", When: "Dokument, Rechnung, Datei suchen",
		Steps: "1. files_search in the likely shares with a few distinctive words (names, years); files_list without root shows the roots.\n2. Open promising hits with file_read to confirm.\n3. List the matches with their place; offer to copy or sort them."},
	{ID: "builtin-photos", BuiltIn: true, Name: "Find photos", When: "Fotos, Bilder vom Urlaub, Bilder von …",
		Steps: "1. photos_search (area photos) with what is in the picture, a person, a place or a time span.\n2. If photos are not available: agent_access says why (no Immich key); say so, then offer files_search with extension images.\n3. Say in a sentence what was found; the chat shows the pictures."},
	{ID: "builtin-document", BuiltIn: true, Name: "Create a document", When: "Word, Excel, PDF, Übersicht, Brief oder Liste erstellen",
		Steps: "1. Collect the facts with tools first.\n2. Decide the place: what the person said, the project location, else your folder of the share KI-Agent – do not ask for it.\n3. file_write: a .docx or .pdf with the body as Markdown (headings, tables), an .xlsx with its sheets and rows (numbers as numbers).\n4. Say where it is."},
	{ID: "builtin-backup", BuiltIn: true, Name: "Backup state", When: "Backup-Stand, \"sind meine Sicherungen ok?\"",
		Steps: "1. backup_status; for problems backup_snapshots and backup_check.\n2. Report per job: target, last success, next run, overdue or failed.\n3. Suggest a fix for failures. Backups of Home Assistant and snapshots of VMs are not in backup_status; say so if asked."},
	{ID: "builtin-cleanup", BuiltIn: true, Name: "Free up space", When: "Speicher aufräumen, Volume voll, was belegt am meisten Platz",
		Steps: "1. storage_overview for the fullest volume.\n2. files_search in its shares with minSize (e.g. 500 MB) and sort size for big files (videos, ISOs, archives).\n3. Show what could go, biggest first, with sizes. Which files go is the person's choice: files_delete (to the trash) what the task or their answer named."},
	{ID: "builtin-research", BuiltIn: true, Name: "Research a topic on the web", When: "Recherche, \"finde heraus\", \"vergleiche\", aktuelle Fakten aus dem Internet",
		Steps: "1. plan_update with the questions to answer.\n2. web_search three to five times with different words (also in English); do not stop at the first hit.\n3. web_read the four to six best pages – prefer the maker's own pages, documentation and tests over shops and forums. Note for each fact where it stands.\n4. Where sources disagree, say so instead of picking one.\n5. Answer with the result first, then the details in short sections or a table, and at the end the list \"Quellen\" with title and address of every page you used. Never name a source you did not read.\n6. For a longer result offer it as a Word document (file_write, .docx)."},
	{ID: "builtin-edit-document", BuiltIn: true, Name: "Change a Word or Excel file", When: "vorhandene .docx oder .xlsx ändern: Zellen, Zeilen, Formeln, Text",
		Steps: "1. file_read the document to see what is in it.\n2. Small changes – set cells, replace exact text – with document_edit; it keeps the layout.\n3. Anything more (insert rows or columns, formulas, sorting, new sheets, tables in Word): file_copy the file into your folder of the share KI-Agent, then code_run with openpyxl or python-docx on /work/<name>, save under a new name, and print what you changed.\n4. file_read the result to check it.\n5. file_copy it next to the original with a clear name (e.g. \"… (bearbeitet)\"); never overwrite the original unless the person said so.\n6. Say what changed and where the file is."},
	{ID: "builtin-pdf", BuiltIn: true, Name: "Merge, split or read PDFs", When: "PDFs zusammenfügen, teilen, Seiten herausnehmen, Text aus einem PDF",
		Steps: "1. file_copy the PDFs into your folder of the share KI-Agent.\n2. code_run with pypdf: PdfWriter to merge or to take pages, PdfReader to read the text of its pages. Print the number of pages of the result.\n3. file_copy the result to where the person wants it (else next to the first PDF).\n4. Say where it is and how many pages it has."},
	{ID: "builtin-summarize", BuiltIn: true, Name: "Summarise a document", When: "Zusammenfassen, \"was steht in …?\"",
		Steps: "1. file_read the document; a long one part by part.\n2. Answer first with the three to five points that matter, then the details by section. Give numbers, dates and names exactly as they stand.\n3. Say what you could not read (a scan without text, missing pages)."},
	{ID: "builtin-table", BuiltIn: true, Name: "Evaluate a table", When: "Excel oder CSV auswerten, Summen, \"wie viel … pro Monat?\"",
		Steps: "1. file_read the .xlsx or .csv to see the columns and some rows.\n2. A small table: calculate from what you read and show how. A big one: file_copy it into your folder of the share KI-Agent and code_run with openpyxl or the csv module; print the figures.\n3. Answer with the figures in a small table and one sentence on what stands out.\n4. Write the result into a new sheet or file only if that was asked."},
	{ID: "builtin-ha-automations", BuiltIn: true, Name: "Automations in Home Assistant", When: "\"Wie viele Automationen?\", welche liefen heute, Automation ein/aus",
		Steps: "1. ha_entities with domain automation: count, state (on/off) and lastTriggered. If hidden/why says they are not released, say so and where (no count).\n2. Which ran in a time: ha_logbook with since/until.\n3. The settings of one: ha_config_read.\n4. Switching one on or off or triggering it: ha_call (TitanOS asks the person first)."},
	{ID: "builtin-ha-automation", BuiltIn: true, Name: "Create or change an automation in Home Assistant", When: "Automation anlegen oder ändern, \"wenn … dann …\", Zeitschaltung, Bewegungsmelder schaltet Licht",
		Steps: "1. ha_entities to find the exact entities for the trigger and the target; never guess an entity id.\n2. To change one: ha_config_read it first and keep what is not to change.\n3. Keep it small: one trigger, conditions only if asked for, the actions.\n4. ha_automation_save with a clear German name; the result holds the previous version if there was one.\n5. ha_state of the automation to confirm it is there and on. Say in two sentences what it does and how to switch it off."},
	{ID: "builtin-disk-swap", BuiltIn: true, Name: "Replace a disk", When: "Platte tauschen, Platte defekt, \"welche Platte muss raus?\"",
		Steps: "1. storage_overview and disk_tests: which disk is failing, its serial and slot, which volume it belongs to.\n2. backup_status: is there a fresh backup? If not, suggest one first.\n3. Explain step by step: power off or hot swap, which serial to pull, where to start the rebuild (Speicher page).\n4. After the swap: storage_overview until the rebuild runs; report progress."},
	{ID: "builtin-raid", BuiltIn: true, Name: "Explain the RAID state", When: "RAID degraded, rebuild, \"ist mein RAID ok?\"",
		Steps: "1. storage_overview for every volume: level, members, state, sync progress, mismatches.\n2. Explain in plain words what the state means and how safe the data is right now.\n3. Name the one next step (wait for the rebuild, replace a disk, run a check)."},
	{ID: "builtin-smart", BuiltIn: true, Name: "Read SMART values", When: "SMART, Plattengesundheit, Plattentemperatur, \"wie alt sind meine Platten?\"",
		Steps: "1. storage_overview: for each disk SMART health, temperature, errors, wear and hours; disk_tests for the self-tests.\n2. Mark what is worrying and what is normal for its age.\n3. Offer disk_test for a disk that looks bad."},
	{ID: "builtin-container-updates", BuiltIn: true, Name: "Check container updates", When: "Updates für Docker/Apps, \"welche Container brauchen ein Update?\"",
		Steps: "1. docker_list: which containers have an update. If the person wants it checked now, docker_check_updates (only looks, changes nothing), then docker_list again.\n2. For each: current and new version; read the release notes with web_read when the internet is allowed.\n3. Say what to install now and why. If the task was to update, do it with app_action or apps_update_all and check docker_list afterwards; if it was only a question, stop at the recommendation."},
	{ID: "builtin-app-setup", BuiltIn: true, Name: "Set up an app from the catalog", When: "\"installier mir …\", neue App, App einrichten",
		Steps: "1. Ask what it is for if unclear; docker_list to see if it already runs.\n2. Explain where it will keep its data (locations_list, shares_list) and which port it gets.\n3. Send the person to Apps › the app to install it there (the agent does not install catalog apps itself); afterwards check it with docker_list and container_logs."},
	{ID: "builtin-logs", BuiltIn: true, Name: "Search logs for errors", When: "Fehler finden, \"warum stürzt … ab?\", Logs",
		Steps: "1. logs_search with the service or error words and since (e.g. 24h); container_logs for apps.\n2. Group repeated lines, show the first and last time.\n3. Explain the likely cause and one fix."},
	{ID: "builtin-vm", BuiltIn: true, Name: "Start or stop a VM safely", When: "VM starten, stoppen, neu starten",
		Steps: "1. vm_list: state and what runs inside (description from nas_map).\n2. vm_action with start, shutdown or reboot as asked; before a stop or reboot say in one sentence what goes offline.\n3. Check vm_list again and report."},
	{ID: "builtin-lxc", BuiltIn: true, Name: "System containers (LXC)", When: "LXC, Systemcontainer",
		Steps: "1. lxc_list: state, address, resources.\n2. Act with lxc_action as asked.\n3. Report the new state."},
	{ID: "builtin-share", BuiltIn: true, Name: "Create a share", When: "neue Freigabe, Ordner fürs Netzwerk",
		Steps: "1. shares_list and storage_overview: name free, which volume has room.\n2. share_create; the account creating it may read and write.\n3. Say how to connect (SMB path) and that further accounts get access under Freigaben › the share."},
	{ID: "builtin-accounts", BuiltIn: true, Name: "Accounts and access", When: "Konten, Rollen, \"wer darf was?\"",
		Steps: "1. accounts_list and shares_list: roles and shares.\n2. Show a small table who may do what.\n3. Role changes and deleting an account: account_action. Rights on a share (\"gib Anna Zugriff\") have no tool: the person sets them under Freigaben › the share. Passwords are set by the person, never by you."},
	{ID: "builtin-network", BuiltIn: true, Name: "Network problems", When: "Netzwerk langsam, nicht erreichbar, DNS",
		Steps: "1. network_status and network_diagnostics.\n2. firewall_status if something is blocked.\n3. Explain the finding and the next step."},
	{ID: "builtin-firewall", BuiltIn: true, Name: "Firewall rules", When: "Firewall, Port freigeben, gesperrt",
		Steps: "1. firewall_status: zones, rules, blocked addresses.\n2. Add the rule with firewall_rule_add or unblock with firewall_unblock as asked, and say in one sentence what is open now.\n3. Never open the admin page to the internet."},
	{ID: "builtin-updates", BuiltIn: true, Name: "System updates", When: "TitanOS-Update, \"gibt es ein Update?\"",
		Steps: "1. update_status: running is the version that runs now (never systemImageBase or fallbackSystems), upToDate, newest; take over its answer sentence, and never call TitanOS up to date when checkError is set or nothing was checked. An old check: update_action check (only looks).\n2. Summarise what changes; check backup_status and that nothing long runs.\n3. If the task was to update: say that it may restart the NAS, then update_action install. If it was only a question, stop at the summary. Apps: see the skill for container updates."},
	{ID: "builtin-power", BuiltIn: true, Name: "Energy and sleep", When: "Strom sparen, Platten schlafen, Ruhemodus",
		Steps: "1. storage_overview (disks, temperatures, which sleep) and ups_status.\n2. What keeps disks awake (running apps, scans): docker_list, logs_search with since 24h.\n3. Where it is set: docs_search \"Ruhemodus Energie\", then name the place (Einstellungen › Energie)."},
	{ID: "builtin-ups", BuiltIn: true, Name: "UPS state", When: "USV, Stromausfall",
		Steps: "1. ups_status: on mains or battery, charge, runtime.\n2. Explain what happens at low battery.\n3. Mention the last outage from notifications."},
	{ID: "builtin-notifications", BuiltIn: true, Name: "Explain notifications", When: "\"was bedeutet die Meldung?\", Meldungen",
		Steps: "1. notifications: the recent ones with time and kind (kept since the last start; older ones: activity_log).\n2. For each: what it means and whether to act.\n3. Start with the most important."},
	{ID: "builtin-snapshots", BuiltIn: true, Name: "Restore from a backup", When: "Datei wiederherstellen, gelöscht, alte Version",
		Steps: "1. backup_snapshots for the job that covers the place; backup_files to find the file.\n2. Show matching versions with date and size.\n3. One clear match: backup_restore_files to a new folder, never over the original. Several versions: ask which one."},
	{ID: "builtin-invoices", BuiltIn: true, Name: "Sort invoices", When: "Rechnungen ablegen, Belege sortieren",
		Steps: "1. files_search for PDFs and scans in the usual inbox folders; document_read to read sender, date, amount.\n2. Propose target folders by sender and year (locations_list).\n3. files_move into those folders; list what moved where. Leave what you could not read where it is and say so."},
	{ID: "builtin-duplicates", BuiltIn: true, Name: "Find duplicate files", When: "doppelte Dateien, Duplikate",
		Steps: "1. files_search in the chosen places (sort size); group by name and size.\n2. Show groups with total size; keep the copy in the most sensible place.\n3. Which copies go is the person's choice unless the task said it; then files_delete (to the trash)."},
	{ID: "builtin-home", BuiltIn: true, Name: "Is everything closed at home?", When: "Fenster/Türen zu, abgeschlossen, Alarmanlage, abends",
		Steps: "1. ha_entities with device_class window,door,garage_door; then domain lock and domain alarm_control_panel.\n2. List only what is open or unlocked, by room. A kind with hidden/why is not released: say you cannot see it, never \"all closed\".\n3. If the task says to close or lock: ha_call for each, then ha_entities again to confirm."},
	{ID: "builtin-energy-ha", BuiltIn: true, Name: "Energy at home", When: "Stromverbrauch heute, PV, Energie in Home Assistant",
		Steps: "1. ha_entities with device_class energy (or search \"energy\") for the energy sensors.\n2. ha_statistics for today and yesterday.\n3. Compare, name the biggest consumers and one tip to save."},
	{ID: "builtin-cameras", BuiltIn: true, Name: "Who was at the door?", When: "Kamera, Klingel, \"wer war da?\", Bewegung am Haus",
		Steps: "1. nvr_events (area nvr) with the camera and the time span (since/until).\n2. Answer with times and what was seen (person, car …). Names only come when the person allowed them; never guess a name. No pictures: point to the NVR app for them."},
	{ID: "builtin-reminder", BuiltIn: true, Name: "Plan a task or reminder", When: "\"erinnere mich …\", \"mach jeden Montag …\", Erinnerung löschen",
		Steps: "1. Understand what, when and how often; ask once if unclear. A device that should switch by itself every time is a Home Assistant automation instead.\n2. schedule_create with the right kind (reminder without the model, task with the model).\n3. Confirm with the next run time; schedule_list shows the others, schedule_delete takes one back."},
	// 114-1 (owner 19 Nov 2026): procedures for Mail, the calendar and contacts.
	{ID: "builtin-mail-write", BuiltIn: true, Name: "Write or send a mail", When: "\"Schreib/schick eine Mail an …\", antworten, weiterleiten",
		Steps: "1. Recipient: the address the person gave, or contacts_search for a name (tools_load contacts first); several matches: ask_user which one; none: ask for the address.\n2. Subject and text: take what the person said and ask with ask_user for what is missing; never invent content. An answer: find the mail with mail_search or mail_list, read it with mail_read and give reply.\n3. mail_send, or mail_draft when the person wants to keep it unsent. If it comes back as a card (\"Nur Vorschläge\"), say so once and stop.\n4. Confirm in one sentence: to whom, the subject, and whether it was sent, saved or waits as a card."},
	{ID: "builtin-event-create", BuiltIn: true, Name: "Enter an appointment", When: "\"Trag mir … ein\", Termin am …, \"blocke mir …\"",
		Steps: "1. Title, day, time and length from the message (\"morgen um 10\" is tomorrow's date; no length: one hour; a whole day without a time: all day). Ask with ask_user only when the day is unclear.\n2. calendar_list for that day: name a clash and ask whether to enter it anyway. \"Wann habe ich Zeit?\" is calendar_free.\n3. calendar_create with title and start (end, place and notes only when known).\n4. Confirm with weekday, date and time, or say that the card waits if it became a draft."},
	{ID: "builtin-contact-find", BuiltIn: true, Name: "Find a contact", When: "Telefonnummer, Adresse oder Mail von …, \"wer ist …\"",
		Steps: "1. contacts_search with the name (a part of it or the company works too).\n2. Several matches: a small table with name and company, and ask which one if the task needs one. None: say so and offer to create it (contacts_create).\n3. Answer with exactly what was asked (number, address, mail), not the whole contact."},
}
