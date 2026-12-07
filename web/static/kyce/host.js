// Same shell as Android. Only the parent owns the NAS session and the
// selected device. No connection, token or executable code in messages.
'use strict';
const nas = location.hash === '#nas';
// 1.89: TitanOS is a desk: Enter sends unless switched off in the settings (chat-turn.js).
window.kyceDesk = true;
// Speicherort and pairing exist only in the TitanOS window, not in the local Agent app.
const hostLinks = new URLSearchParams(location.search).get('links') === '1';
const hostPanel = (section) => api('tools', { section });
// The TitanOS entries of the settings: storage at the model, then the TitanOS section.
function titanSettings(model) {
	const enter = localStorage.getItem('kyce.enter') !== 'off';
	const at =
		model ||
		[...pane.querySelectorAll('.item')].find((b) => b.querySelector('b')?.textContent === 'Modell');
	if (hostLinks && at)
		at.after(
			item('folder', 'Speicherort', 'Wo Kyce auf TitanOS Chats und Wissen ablegt', () =>
				hostPanel('storage'),
			),
		);
	const rows = [
		head('TitanOS'),
		...(hostLinks && !nas
			? [
					item('phone', 'Abgleich mit dem Handy', 'Was gerade an das Handy übergeben wird', () =>
						hostPanel('queue'),
					),
				]
			: []),
		...(hostLinks
			? [
					item('link', 'Handy koppeln', 'Geräte verbinden und Kopplungen verwalten', () =>
						hostPanel('pair'),
					),
				]
			: []),
		// 1.91: which shares Kyce may use and what it may do there.
		item(
			'lock',
			'Was darf Kyce auf TitanOS?',
			'Speicher je Freigabe, Ordner für Dokumente und Rechte',
			() => hostPanel('rights'),
		),
		item('dots', 'TitanOS-Werkzeuge', 'Aufträge, Freigaben, Regeln und Protokoll', () =>
			hostPanel('advanced'),
		),
		item(
			'edit',
			'Mit Enter senden',
			enter ? 'An · Umschalt+Enter für eine neue Zeile' : 'Aus · Enter beginnt eine neue Zeile',
			() => {
				localStorage.setItem('kyce.enter', enter ? 'off' : 'on');
				settings();
			},
		),
	];
	const before = [...pane.querySelectorAll('h3')].find(
		(h) => h.textContent === 'Verbindungen und KI',
	);
	if (before) before.before(...rows);
	else pane.append(...rows);
}
let tickAgain = false,
	tickBusy = false,
	ready = false;
window.Kyce = {
	call(n, method, raw) {
		const args = JSON.parse(raw);
		if (method === 'ready') ready = true;
		if (
			['ready', 'theme', 'widgetFigure', 'visible', 'stop'].includes(method) ||
			(method === 'prefs' && Object.keys(args).every((k) => ['_rev', 'current'].includes(k)))
		) {
			receive({ type: 'reply', value: { n, value: true } });
			return;
		}
		if (method === 'copy') {
			navigator.clipboard.writeText(args.text).then(
				() => receive({ type: 'reply', value: { n, value: true } }),
				() => receive({ type: 'reply', value: { n, error: 'Kopieren nicht möglich' } }),
			);
			return;
		}
		parent.postMessage({ kyce: true, n, method, args }, location.origin);
	},
};
window.addEventListener('message', async (e) => {
	if (e.origin !== location.origin || e.source !== parent || !e.data?.kyce) return;
	if (e.data.people && S) {
		await safe(async () => {
			await sync();
			await peoplePage(await api('capabilities'));
		})();
		return;
	}
	if (e.data.back) {
		receive({ type: 'back' });
		return;
	}
	if (e.data.tick) {
		// 1.89: a new sync result reloads the chat list as well (its signature only knows jobs).
		if (e.data.changed) drawerSignature = '';
		if (!ready || document.hidden) return;
		if (tickBusy) {
			tickAgain ||= !!e.data.changed;
			return;
		}
		tickBusy = true;
		try {
			do {
				tickAgain = false;
				if (!modal.open && !drawer.open && !tab && e.data.state) await sync();
				await refresh();
			} while (tickAgain);
		} catch (e) {
			tell(e.message);
		} finally {
			tickBusy = false;
		}
		return;
	}
	if (e.data.thread) thread = e.data.thread;
	receive({ type: 'reply', value: e.data });
});
if (nas) {
	const openTools = (section, id = '') => api('tools', { section, id, thread, text: entry.value });
	chooseModel = () => openTools('model');
	startVoice = () => openTools('voice');
	attachments = modes = toolsMenu = () => openTools('context');
	// 1.89: a change waiting for approval is decided in Kyce itself; the rest
	// opens with its sources and steps in the TitanOS tools.
	const baseInspect = inspect;
	inspect = async (id) => {
		const j = await api('job', { id }).catch(() => null);
		return j?.status === 'waiting' ? baseInspect(id) : openTools('job', id);
	};
	dropChat = (t) => openTools('history', t.thread);
	agentsPicker = agentsManage = editAgent = () => openTools('settings');
	projectsList = () => openTools('jobs');
	moreMenu = () => openTools('context');
	const baseGo = go;
	go = (n) => (n === 0 || n === 4 ? baseGo(n) : openTools(n === 3 ? 'jobs' : 'settings'));
	// Without a phone the settings are TitanOS's own: model, storage and the tools.
	settings = () => {
		const model = item('model', 'Modell', 'Modell des Agenten auf TitanOS', chooseModel);
		pane.replaceChildren(
			head('Kyce auf TitanOS'),
			model,
			item('lock', 'Agent-Einstellungen', 'Rechte, Regeln, Fähigkeiten und Gedächtnis', () =>
				openTools('settings'),
			),
		);
		titanSettings(model);
	};
	ideasFor = () => [
		['Kalender', 'Welche Termine habe ich heute?'],
		['Kontakte', 'Suche in meinen Kontakten nach '],
		['Mail', 'Zeige meine neuesten E-Mails'],
		['Fotos', 'Suche Fotos im Ordner '],
		['Notiz', 'Erstelle eine Notiz mit '],
	];
	// Every NAS result retains its original source links, preview and token
	// in the account workspace, including approvals for nested jobs.
	const original = renderTurn;
	renderTurn = (el, j) => {
		original(el, j);
		if (!j.mirror && !el.lastChild.querySelector('.nas-detail'))
			el.lastChild.append(btn('Details und Quellen', () => inspect(j.id), 'nas-detail plain'));
	};
}
if (!nas) {
	// 1.88: the phone's Kyce inside TitanOS. "TitanOS" (open the NAS) makes no
	// sense here; the TitanOS tools are in the bar of the window.
	const phoneSettings = settings;
	settings = () => {
		phoneSettings();
		titanSettings();
	};
	const phoneBar = drawBar;
	drawBar = () => {
		phoneBar();
		for (const b of bar.querySelectorAll('button'))
			if (b.textContent.trim() === 'TitanOS') b.remove();
	};
	const fallbackPick = pick;
	pick = async (mode, opts) => {
		if (mode !== 'contact') return fallbackPick(mode, opts);
		const query = prompt('Namen im Adressbuch des Handys suchen');
		if (!query?.trim()) return;
		const hits = await api('contacts', { query });
		if (!hits.length) {
			tell('Kein passender Kontakt');
			return;
		}
		const entries = hits.map((h) => h.name + ' · ' + h.number);
		const which = prompt(
			'Kontakt auswählen · Nummer der Zeile eingeben\n' +
				entries.map((x, i) => i + 1 + '. ' + x).join('\n'),
		);
		return entries[Number(which) - 1];
	};
}
