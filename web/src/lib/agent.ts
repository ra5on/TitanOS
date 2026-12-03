import type { IconName } from '#lib/components/Icon.svelte';
// The KI-Agent (PLAN 44): types of the API, the event stream of a running
// chat and small helpers the page and the settings share. No runes here,
// so the helpers can be tested with node --test.

import { apiFetch } from './api.ts';

export type Mode = 'allow' | 'ask' | 'deny';
export type Preset = 'read' | 'standard' | 'all';

export type ToolCall = { function: { name: string; arguments: unknown } };

export type Entry = {
	id: string;
	at: string;
	role: 'user' | 'assistant' | 'tool' | 'note';
	content?: string;
	thinking?: string;
	calls?: ToolCall[];
	tool?: string;
	args?: unknown;
	result?: string;
	ok?: boolean;
	level?: string;
	summary?: string;
	durationMs?: number;
	choices?: string[];
	sources?: { title?: string; url: string }[];
	files?: { root: string; path: string; size?: number }[];
	note?: string;
	stats?: { promptTokens: number; outputTokens: number };
	/** Kind of a tool step: read, create, change or agent (PLAN 55). */
	kind?: string;
	/** 1.13: what a tool made in the mode "Nur Vorschläge" (DraftCard). */
	draft?: AgentDraft;
	/** 1.13: what was open in the program of the panel (a reference). */
	context?: AgentContext;
};

/** 1.13: a draft of the agent for the editor of a program (agent.Draft). */
export type AgentDraft = {
	app: 'mail' | 'calendar' | 'contacts' | 'tasks' | string;
	kind: string;
	fields: Record<string, unknown>;
};

/** 1.13: what is open in Mail, Kontakte or Kalender (agent.ChatContext). */
export type AgentContext =
	| { app: 'mail'; mail: { a: string; f: string; uid: number } }
	| { app: 'contacts'; card: { book: string; id: string } }
	| { app: 'calendar'; date?: string; event?: { cal: string; id: string; occurrence?: string } };

/** A point of the plan the agent keeps for a task (plan_update, PLAN 55). */
export type PlanStep = { text: string; done?: boolean };

export type Pending = {
	id: string;
	tool: string;
	args: unknown;
	level: string;
	summary: string;
	area?: string;
	/** read, create, change or agent. */
	kind?: string;
	/** 1.15: why the step asks beyond its rights ("pim", "outside"). */
	why?: string;
	at: string;
};

export type ChatState = 'idle' | 'running' | 'waiting' | 'interrupted' | 'error';

export type Chat = {
	id: string;
	title: string;
	/** 1.07: the person named the chat / the model wrote its title; while
	 *  "titling" the model writes it and the page asks again. */
	titleOwn?: boolean;
	titleMade?: boolean;
	titling?: boolean;
	project?: string;
	pinned?: boolean;
	/** PLAN 72: in the Archiv, not in the list. */
	archived?: boolean;
	created: string;
	updated: string;
	model?: string;
	think?: string;
	/** Model and think are the chat's own choice (1.05); without the mark
	 *  they are the copy of the default that pages up to 1.04 sent, and the
	 *  chat follows the settings. */
	modelOwn?: boolean;
	thinkOwn?: boolean;
	/** How the chat works: left out starts right away, "plan" or "ask". */
	autonomy?: string;
	origin?: string;
	state: ChatState;
	error?: string;
	pending?: Pending | null;
	tainted?: boolean;
	/** The plan of the current task (PLAN 55). */
	plan?: PlanStep[];
	/** Tool areas loaded in this chat (tools_load). */
	areas?: string[];
	entries: Entry[];
};

export type ChatInfo = Omit<
	Chat,
	'entries' | 'model' | 'think' | 'modelOwn' | 'thinkOwn' | 'pending' | 'tainted' | 'plan' | 'areas'
> & {
	preview?: string;
	/** Changed since the person last looked, on any device (PLAN 48). */
	unread?: boolean;
	/** Another account wrote it, in a shared project (read-only, PLAN 51). */
	author?: string;
};

export type Project = {
	id: string;
	name: string;
	icon?: string;
	color?: string;
	instructions?: string;
	location?: string;
	created: string;
	/** Accounts that share the project; owner is set for a shared one. */
	members?: string[];
	owner?: string;
};

export type Memory = {
	id: string;
	text: string;
	project?: string;
	chat?: string;
	at: string;
	untrusted?: boolean;
	/** PLAN 90-4: groups it on the page; pinned ones never fade; last day it was used. */
	topic?: string;
	pinned?: boolean;
	used?: string;
};

/** The state of the NAS on the start page (GET /agent/home, PLAN 90-4). */
export type HomeState = {
	at: string;
	volumes: { name: string; state: string; mounted: boolean; percent: number; daysLeft?: number }[];
	backups?: { jobs: number; failing: number; running: number; lastOK?: string };
	apps?: { running: number; stopped: number };
};

/** The pages of the agent beside the chat (PLAN 90-4). */
export const AGENT_VIEWS = ['chat', 'planned', 'memory', 'knowledge', 'settings'] as const;
export type AgentView = (typeof AGENT_VIEWS)[number];

export type Skill = {
	id: string;
	name: string;
	when: string;
	steps: string;
	builtIn?: boolean;
	disabled?: boolean;
	untrusted?: boolean;
	updated: string;
	/** A built-in skill in German (1.14); name, when and steps above are English. */
	de?: { name: string; when: string; steps: string };
};

/** 1.14 (owner 19 Nov 2026: "Skills sind auf Englisch"): a skill in the
 * language of the page – the German text of a built-in one on a German
 * page, otherwise as it is. Own skills stay as the person wrote them. */
export function skillIn(s: Skill, locale: string): Skill {
	if (!s.builtIn || !s.de || !locale.startsWith('de')) return s;
	return { ...s, name: s.de.name, when: s.de.when, steps: s.de.steps };
}

/** What the morning report contains (PLAN 49), set by each person. */
export type Report = {
	nas?: boolean;
	backups?: boolean;
	today?: boolean;
	home?: boolean;
	extra?: string;
};

export type Schedule = {
	id: string;
	name: string;
	task: string;
	project?: string;
	/** '' a task, 'reminder' only a message, 'morning' the morning report. */
	kind?: '' | 'reminder' | 'morning';
	every:
		| 'once'
		| 'minutes'
		| 'hours'
		| 'days'
		| 'hourly'
		| 'daily'
		| 'weekdays'
		| 'weekly'
		| 'monthly'
		| 'cron'
		| 'trigger';
	at?: string;
	date?: string;
	interval?: number;
	weekdays?: number[];
	cron?: string;
	weekday?: number;
	day?: number;
	report?: Report;
	enabled: boolean;
	lastRun?: string;
	lastOk?: boolean;
	chat?: string;
	trigger?: {
		entity: string;
		state: string;
		/** Thresholds for entities with numbers: fires when the value crosses them. */
		above?: number;
		below?: number;
		for?: number;
		connection?: string;
	} | null;
	button?: boolean;
	/** PLAN 72: may it wake a sleeping disk; empty = as the account chose. */
	wake?: '' | 'wake' | 'ask' | 'never';
	created?: string;
};

/** Whether a planned task still runs: switched on, and a one-off task that
 *  already ran is done. The count beside "Geplant" counts only these (owner
 *  17 Nov 2026: "es sind aber nur 2 aktiv … der Morgenbericht wird
 *  mitgezählt, obwohl der Morgenbericht deaktiviert ist"). */
export function scheduleActive(s: Pick<Schedule, 'enabled' | 'every' | 'lastRun'>): boolean {
	if (!s.enabled) return false;
	const ran = !!s.lastRun && new Date(s.lastRun).getFullYear() >= 2000;
	return !(s.every === 'once' && ran);
}

/** How many planned tasks, reminders and the morning report are active. */
export function activeSchedules(
	list: readonly Pick<Schedule, 'enabled' | 'every' | 'lastRun'>[] | undefined,
): number {
	return (list ?? []).filter(scheduleActive).length;
}

export type Model = {
	name: string;
	/** The owner's own name for the model, shown instead of `name` (0.98). */
	label?: string;
	size: number;
	family?: string;
	parameters?: string;
	capabilities: string[];
	contextLength?: number;
	levels: string[];
	defaultLevel?: string;
};

/** A node of the cluster that asked to use the admin node's model. */
export type AgentShare = { node: string; name: string; allowed: boolean; asked: string };

/** pending/off/unreachable/old/nocluster: why the admin node's model is not usable. */
export type ShareState = 'allowed' | 'pending' | 'off' | 'unreachable' | 'old' | 'nocluster';

/** What the cluster offers on the settings page. */
export type ClusterInfo = {
	member: boolean;
	admin: boolean;
	adminNode?: string;
	state?: ShareState;
};

export type Status = {
	/** The model of the admin node is used, with its state. */
	source?: 'cluster';
	share?: ShareState;
	enabled: boolean;
	allowed: boolean;
	admin: boolean;
	model: string;
	/** The owner's own name for `model`, '' or missing for none (0.98). */
	modelLabel?: string;
	think: string;
	context: number;
	volume: boolean;
	web: boolean;
	reachable?: boolean;
	version?: string;
	error?: string;
	models?: Model[];
	running?: { name: string; contextLength: number; vram: number }[];
	/** Speech input through Whisper is on (PLAN 49). */
	voice?: boolean;
	/** The model that looks at pictures, '' for none. */
	vision?: string;
	/** '' Ollama, 'openai' or 'claude' (0.96). */
	provider?: string;
	/** What the agent reads leaves the home network. */
	cloud?: boolean;
	/** How many chats the account may run at once (1.01; 0 or missing: no limit). */
	maxRuns?: number;
	/** 1.13: the action rights that hold for this account. */
	actions?: {
		effective: Record<string, string>;
		nas: Record<string, string>;
		own: Record<string, string>;
	};
};

export type Location = { name: string; root: string; path: string; note?: string };
export type FolderRule = { root: string; path: string; mode: Mode };

/** Devices of Home Assistant the agent sees: everything, or domains and single ones. */
export type HARelease = {
	all?: boolean;
	domains?: string[];
	/** Kinds only the agent can see (1.09, automations), as the NAS sends them. */
	extraDomains?: string[];
	entities?: string[];
};

export type Settings = {
	enabled: boolean;
	/** The volume of the agent's data (PLAN 58). */
	volume?: string;
	ollama?: string;
	/** '' this node's own Ollama, 'cluster' the model of the admin node (PLAN 47). */
	source?: '' | 'cluster';
	/** On the admin node: the nodes that asked for its model. */
	shared?: AgentShare[];
	model?: string;
	/** Names of the owner's own for models, shown in the chat (0.98). */
	modelNames?: Record<string, string>;
	think?: string;
	context?: number;
	keepAlive?: string;
	instruction?: string;
	/** An outside provider instead of the Ollama server (0.96); the key
	 *  never comes to the page, keySet says whether one is stored. */
	provider?: { kind?: string; url?: string; key?: string; keySet?: boolean; clearKey?: boolean };
	weeklyReport?: boolean;
	/** Quick commands off: every message goes to the model. */
	quickOff?: boolean;
	maxSteps?: number;
	users?: string[];
	policy: {
		preset: Preset;
		areas?: Record<string, Mode>;
		/** 1.10: modes of areas 1.09 does not know (history, nvr), kept
		 *  apart on the NAS; the page shows them under areas. */
		extraAreas?: Record<string, Mode>;
		tools?: Record<string, Mode>;
		folders?: FolderRule[];
		/** Web tools do not ask again after outside content was read. */
		webFree?: boolean;
		/** 1.11: calendar and contacts have two axes (never under areas). */
		dataRights?: Partial<Record<DataArea, DataRight>>;
		/** 1.13: rights per kind of action (lib/agent-actions.ts); 1.12 drops them. */
		actionRights?: Partial<Record<string, string>>;
	};
	locations?: Location[];
	/** 1.10: nvr_events gives names of known faces and plates. */
	nvrNames?: boolean;
	react?: boolean;
	reactAs?: string;
	skillsOff?: string[];
	homeassistant: {
		/** The agent's own list of released devices (apart from MCP). */
		release?: HARelease;
		// Releases of further Home Assistant connections by their ID.
		releases?: Record<string, HARelease>;
		entities?: Record<string, Mode>;
		notify?: string[];
		assist?: boolean;
		assistAs?: string;
		/** PLAN 91: a key exists (it never comes with the settings). */
		assistKeySet?: boolean;
		/** What a question from Home Assistant may use: deny, read or change per area. */
		assistAreas?: Record<string, string>;
		/** 1.11: calendar and contacts for Home Assistant – deny or read only;
		 *  a field of its own (1.10 refuses unknown keys in assistAreas). */
		assistData?: Record<string, string>;
	};
	/** Speech to text with a Whisper service on the Ollama computer (PLAN 49). */
	voice?: { enabled?: boolean; url?: string; model?: string };
	/** The own web search: the address of a SearXNG (0.92). */
	search?: { url?: string };
	/** Connections to MCP servers (0.93); the token never comes back. */
	mcp?: McpConnection[];
	/** A model of its own for pictures, when the main model sees none. */
	vision?: { enabled?: boolean; model?: string };
	/** Switches off the Btrfs snapshot before changes (PLAN 51). */
	noSnapshots?: boolean;
	/** Time limit of a task in minutes (PLAN 55; 0 is 30). */
	maxMinutes?: number;
	/** Offer every tool at once instead of the core and tools_load. */
	allTools?: boolean;
	/** Switch off the helper for subtasks (task_delegate). */
	noDelegate?: boolean;
	/** Chats one account may run at once, 1 to 4 (1.01; 0 or missing: no limit). */
	maxRuns?: number;
	/** code_run in a sandbox container (PLAN 55, off by default). */
	code?: { enabled?: boolean; timeout?: number; memory?: number };
};

export type ToolView = {
	name: string;
	area: string;
	kind: 'read' | 'create' | 'change';
	dangerous: boolean;
	mode: Mode;
	set: boolean;
};

/** Areas of the settings, in this order (as the backend sends them). */
export const AREAS = [
	'system',
	'files',
	'calendar',
	'contacts',
	'docker',
	'vms',
	'backups',
	'updates',
	'storage',
	'shares',
	'network',
	'accounts',
	'plugins',
	'home',
	'history',
	'nvr',
	'photos',
	'web',
	'code',
] as const;

/** What a run did so far: the first event a page gets when it follows a
 *  run, and again when it was too slow for the events (1.01). Entries are
 *  those the run wrote; the text is what streamed in since its last line. */
export type RunSnapshot = {
	type: 'snapshot';
	entries: Entry[];
	thinking?: string;
	content?: string;
	step?: Entry | null;
	state: ChatState;
	error?: string;
	pending?: Pending | null;
	/** Only when the run changed the plan; left out keeps the chat's. */
	plan?: PlanStep[];
};

/** Events of a running chat (server-sent events). */
export type AgentEvent =
	| RunSnapshot
	| { type: 'thinking'; text: string }
	| { type: 'content'; text: string }
	| { type: 'entry'; entry: Entry }
	| { type: 'step'; step: Entry }
	| { type: 'state'; state: ChatState; error?: string }
	| { type: 'approval'; pending: Pending }
	| { type: 'reset' }
	| { type: 'plan'; plan: PlanStep[] }
	| { type: 'end' };

/**
 * Follows a running chat until it ends. The stream is fetched (not
 * EventSource) so the cluster node and cookies work as for every request.
 */
export async function follow(
	chatId: string,
	onEvent: (e: AgentEvent) => void,
	signal: AbortSignal,
): Promise<void> {
	const res = await apiFetch(`/agent/chats/${encodeURIComponent(chatId)}/events`, {
		signal,
		headers: { Accept: 'text/event-stream' },
	});
	if (!res.ok || !res.body) {
		onEvent({ type: 'end' });
		return;
	}
	const reader = res.body.pipeThrough(new TextDecoderStream()).getReader();
	let buffer = '';
	for (;;) {
		const { value, done } = await reader.read();
		if (done) break;
		buffer += value;
		let cut: number;
		while ((cut = buffer.indexOf('\n\n')) >= 0) {
			const block = buffer.slice(0, cut);
			buffer = buffer.slice(cut + 2);
			const e = parseEvent(block);
			if (e) onEvent(e);
			if (e?.type === 'end') return;
		}
	}
	onEvent({ type: 'end' });
}

/**
 * The entries of a chat with those of a snapshot: the run's entries take
 * their place by id and stand at the end in the run's order (a step that
 * waited is answered before the calls of its round that were not made).
 */
export function mergeEntries(entries: Entry[], from: Entry[]): Entry[] {
	const ids = new Set(from.map((e) => e.id));
	return [...entries.filter((e) => !ids.has(e.id)), ...from];
}

/** Parses one block of a server-sent event stream. */
export function parseEvent(block: string): AgentEvent | null {
	let name = '';
	const data: string[] = [];
	for (const line of block.split('\n')) {
		if (line.startsWith(':')) continue;
		if (line.startsWith('event:')) name = line.slice(6).trim();
		else if (line.startsWith('data:')) data.push(line.slice(5).trimStart());
	}
	if (!name) return null;
	if (name === 'end') return { type: 'end' };
	try {
		const parsed = JSON.parse(data.join('\n'));
		return { ...parsed, type: name } as AgentEvent;
	} catch {
		return null;
	}
}

export type Day = 'today' | 'yesterday' | 'week' | 'older';

/** Which group of the chat list a date falls into. */
export function dayGroup(iso: string, now = new Date()): Day {
	const d = new Date(iso);
	const start = new Date(now.getFullYear(), now.getMonth(), now.getDate()).getTime();
	const t = d.getTime();
	if (t >= start) return 'today';
	if (t >= start - 86400000) return 'yesterday';
	if (t >= start - 6 * 86400000) return 'week';
	return 'older';
}

/** Groups chats by day, pinned ones first, newest first in each group. */
export function groupChats(
	chats: ChatInfo[],
	now = new Date(),
): { key: Day | 'pinned'; chats: ChatInfo[] }[] {
	const order: (Day | 'pinned')[] = ['pinned', 'today', 'yesterday', 'week', 'older'];
	const groups = new Map<Day | 'pinned', ChatInfo[]>();
	const sorted = [...chats].sort((a, b) => b.updated.localeCompare(a.updated));
	for (const c of sorted) {
		const key = c.pinned ? 'pinned' : dayGroup(c.updated, now);
		groups.set(key, [...(groups.get(key) ?? []), c]);
	}
	return order.filter((k) => groups.has(k)).map((key) => ({ key, chats: groups.get(key)! }));
}

/**
 * The steps of one turn, folded together: everything after a user message
 * up to the answer. Shown as one box "n Schritte".
 */
export type Block =
	| { kind: 'user'; entry: Entry }
	| { kind: 'steps'; steps: Entry[]; thinking: string }
	| { kind: 'answer'; entry: Entry }
	| { kind: 'note'; entry: Entry };

export function blocks(entries: Entry[]): Block[] {
	const out: Block[] = [];
	let steps: Entry[] = [];
	let thinking = '';
	const flush = () => {
		if (steps.length || thinking) out.push({ kind: 'steps', steps, thinking });
		steps = [];
		thinking = '';
	};
	for (const e of entries) {
		if (e.role === 'user') {
			flush();
			out.push({ kind: 'user', entry: e });
		} else if (e.role === 'tool') {
			steps.push(e);
		} else if (e.role === 'assistant') {
			if (e.thinking) thinking += (thinking ? '\n\n' : '') + e.thinking;
			if ((e.content ?? '').trim() || e.choices?.length) {
				flush();
				out.push({ kind: 'answer', entry: e });
			}
		} else if (e.role === 'note') {
			// Hints of the runner to the model are no lines for the person.
			if (e.note === 'limitask' || e.note === 'timeask' || e.note === 'badcall') continue;
			if (e.note === 'approved' || e.note === 'declined' || e.note === 'verify') {
				steps.push(e);
				continue;
			}
			flush();
			out.push({ kind: 'note', entry: e });
		}
	}
	flush();
	return out;
}

/** Tools whose steps are written in plain words; others show their name. */
const STEP_WORDS: Record<string, string> = {
	files_list: 'files',
	files_search: 'search',
	file_read: 'read',
	document_read: 'read',
	files_read_text: 'read',
	file_write: 'write',
	files_write_text: 'write',
	files_move: 'move',
	files_organize: 'move',
	file_copy: 'copy',
	files_copy: 'copy',
	files_mkdir: 'folder',
	files_delete: 'delete',
	docker_list: 'docker',
	container_logs: 'logs',
	logs_search: 'logs',
	vm_list: 'vms',
	storage_overview: 'storage',
	shares_list: 'shares',
	my_shares: 'shares',
	system_status: 'system',
	hardware_status: 'hardware',
	backup_status: 'backups',
	notifications: 'notifications',
	web_search: 'web',
	web_read: 'page',
	memory_save: 'memory',
	skill_save: 'skill',
	ask_user: 'ask',
	ha_entities: 'home',
	ha_state: 'home',
	ha_call: 'homeCall',
	ha_history: 'home',
	ha_diagnostics: 'home',
	plan_update: 'plan',
	tools_load: 'toolsLoad',
	task_delegate: 'delegate',
	code_run: 'code',
};

/** The word key of a tool for agent.step.<word>, or '' to show the name. */
export function stepWord(tool: string | undefined): string {
	return (tool && STEP_WORDS[tool]) || '';
}

/** What a running step is about, for the figure of the working dots and its
 *  words (0.94): '' leaves the dots thinking and the step named as it is. */
export type BusyKind = '' | 'web' | 'files' | 'write' | 'home' | 'switch' | 'code' | 'system';
export function busyKind(tool: string | undefined): BusyKind {
	if (!tool) return '';
	if (tool === 'web_search' || tool === 'web_read') return 'web';
	if (tool === 'code_run') return 'code';
	if (tool === 'ha_call' || tool === 'ha_automation_save') return 'switch';
	if (tool.startsWith('ha_')) return 'home';
	if (
		/^(file_write|files_write_text|document_(create|edit|write)|memory_save|skill_save)$/.test(tool)
	)
		return 'write';
	if (/^(files?_|document_)/.test(tool)) return 'files';
	// The NAS itself: its state, disks, containers, machines, logs (0.100).
	if (
		/^(docker_|container_|app_|vm_|lxc_|storage_|system_|hardware_|backup_|logs_|shares_|updates?_|plugins?_|network_)/.test(
			tool,
		)
	)
		return 'system';
	return '';
}

/** A short text of the arguments of a step (root and path, query, name). */
export function stepDetail(args: unknown): string {
	if (!args || typeof args !== 'object') return '';
	const a = args as Record<string, unknown>;
	const s = (k: string) => (typeof a[k] === 'string' ? (a[k] as string) : '');
	const where = [s('root'), s('path')]
		.filter(Boolean)
		.join(' › ')
		.replace(/^share\//, '');
	const parts = [where, s('query'), s('url'), s('name'), s('entity_id'), s('vm'), s('container')];
	const text = parts.filter(Boolean).join(' · ');
	// Shown whole (never cut off); the step's row wraps.
	return text;
}

/** Whether a step failed (its result starts with "Error:"). */
export function stepFailed(e: Entry): boolean {
	return e.role === 'tool' && !e.ok && (e.result ?? '').startsWith('Error:');
}

/** German/English labels of known thinking levels; unknown ones stay as they are. */
const LEVELS: Record<string, { de: string; en: string }> = {
	off: { de: 'Aus', en: 'Off' },
	on: { de: 'An', en: 'On' },
	minimal: { de: 'Minimal', en: 'Minimal' },
	low: { de: 'Niedrig', en: 'Low' },
	medium: { de: 'Mittel', en: 'Medium' },
	high: { de: 'Hoch', en: 'High' },
	xhigh: { de: 'Sehr hoch', en: 'Extra high' },
	max: { de: 'Maximal', en: 'Max' },
};

export function levelLabel(level: string, locale: 'de' | 'en'): string {
	return LEVELS[level]?.[locale] ?? level;
}

/** Calendar and contacts (1.11): two axes instead of single tools. */
export const DATA_AREAS = ['calendar', 'contacts'] as const;
export type DataArea = (typeof DATA_AREAS)[number];
/** Reading is allow or deny, writing (create, change, delete) allow, ask or deny. */
export type DataRight = { read: Mode; write: Mode };

export const isDataArea = (area: string): area is DataArea =>
	(DATA_AREAS as readonly string[]).includes(area);

/** What a preset gives calendar and contacts (policy.go presetDataMode):
 *  reading always, writing asks in the standard preset. */
export function presetDataMode(preset: Preset | string, kind: string): Mode {
	if (kind === 'read') return 'allow';
	if (preset === 'all') return 'allow';
	if (preset === 'read') return 'deny';
	return 'ask';
}

/** The two axes of calendar or contacts as they apply now. */
export function dataRight(policy: Settings['policy'], area: DataArea): DataRight {
	const own = policy.dataRights?.[area];
	return {
		read: own?.read ?? presetDataMode(policy.preset, 'read'),
		write: own?.write ?? presetDataMode(policy.preset, 'change'),
	};
}

/** The mode of a tool under a policy, like the backend decides (policy.go). */
export function toolMode(
	policy: Settings['policy'],
	tool: { name: string; area: string; kind: string },
): Mode {
	// Single tool settings do not count for calendar and contacts.
	if (isDataArea(tool.area)) {
		const r = dataRight(policy, tool.area);
		return tool.kind === 'read' ? r.read : r.write;
	}
	const set = policy.tools?.[tool.name];
	if (set) return set;
	const area = policy.areas?.[tool.area];
	if (area) return area;
	switch (policy.preset) {
		case 'all':
			return 'allow';
		case 'read':
			return tool.kind === 'read' ? 'allow' : 'deny';
	}
	return tool.kind === 'read' || tool.kind === 'create' ? 'allow' : 'ask';
}

/** The mode an area shows: its own, one shared by all its tools, or "mixed". */
export function areaMode(
	policy: Settings['policy'],
	area: string,
	tools: { name: string; area: string; kind: string }[],
): Mode | 'mixed' {
	const own = policy.areas?.[area];
	const modes = new Set(tools.filter((t) => t.area === area).map((t) => toolMode(policy, t)));
	if (own && modes.size <= 1) return own;
	if (modes.size === 1) return [...modes][0];
	return modes.size === 0 ? (own ?? 'allow') : 'mixed';
}

/** Whether the policy is one of the quick choices, untouched. */
export function presetOf(policy: Settings['policy']): Preset | 'custom' {
	const touched =
		Object.keys(policy.areas ?? {}).length > 0 ||
		Object.keys(policy.tools ?? {}).length > 0 ||
		Object.keys(policy.dataRights ?? {}).length > 0 ||
		Object.keys(policy.actionRights ?? {}).length > 0;
	return touched ? 'custom' : policy.preset;
}

/** Bytes as GB with one decimal (TitanOS shows GB, not GiB). */
export function gb(bytes: number): string {
	return (bytes / 1e9).toFixed(1).replace('.', ',') + ' GB';
}

/** Context length as "32k". */
export function tokens(n: number): string {
	if (!n) return '';
	return n >= 1024 ? `${Math.round(n / 1024)}k` : String(n);
}

/**
 * The app settings of the agent (PLAN 53), per account on the NAS; device
 * things stay in this browser. Since 0.64 the agent has no look of its own
 * (PLAN 68): colors come from the TitanOS theme. Stored values of the old
 * look (accent, style, background, glass, glassLevel, glow) are ignored.
 */
export type Swipe = 'pin' | 'archive' | 'delete' | 'menu' | 'none';
export type DotMode = 'both' | 'magnet' | 'braid' | 'titan';
export type Look = {
	dotMode: DotMode;
	trail: boolean;
	trailSeconds: number;
	textShine: boolean;
	typing: boolean;
	vibrate: boolean;
	calm: boolean;
	/** Read new answers aloud by themselves (PLAN 51); off: a button at each answer. */
	read: boolean;
	// PLAN 53: the agent app, kept per account on the NAS.
	fontSize: 's' | 'm' | 'l';
	compact: boolean;
	start: 'new' | 'last' | 'overview';
	suggestions: boolean;
	steps: boolean;
	keepAwake: boolean;
	gestures: boolean;
	edge: boolean;
	pull: boolean;
	swipeLeft: Swipe;
	swipeRight: Swipe;
	motion: 'full' | 'reduced' | 'off';
	rate: number;
	mic: 'tap' | 'hold';
	/** Colour of the working dots, "#rrggbb"; empty: the agent's orange
	 *  (owner 16 Nov 2026: "die Farbe für die Punkte und den Text aussuchen"). */
	dotColor: string;
	/** Colour of the text beside the dots, "#rrggbb"; empty: the theme's grey. */
	textColor: string;
	/** Size of the working dots' figure (owner 17 Nov 2026: "Größe der
	 *  Punkte anpassen … die sind für mich viel zu groß"); see DOT_SIZES. */
	dotSize: DotSize;
	/** Width of the chat on the desktop (1.07, owner 17 Nov 2026: "dass der
	 *  wirklich die volle Breite nimmt"): the whole main area ("full", the
	 *  default) or a reading width of about 760 px ("read"). A stored look
	 *  without it, or with an unknown value, is "full"; older versions
	 *  ignore the field. The phone always uses its whole width. */
	chatWidth: ChatWidth;
};

export type ChatWidth = 'full' | 'read';

export type DotSize = 's' | 'm' | 'l';
/** The width of the working figure in px per size; the dots grow with it.
 *  "m" is the default since 1.05 (before, the figure was always 26 px). */
export const DOT_SIZES: Record<DotSize, number> = { s: 14, m: 18, l: 26 };

/** Where the agent page keeps this browser's copy of the look. */
export const LOOK_KEY = 'titanos.agent.look';

/** Settings that belong to the device, not the account. */
export const DEVICE_LOOK: readonly (keyof Look)[] = ['vibrate', 'keepAwake', 'fontSize'];

export const defaultLook = (): Look => ({
	dotMode: 'both',
	trail: true,
	trailSeconds: 4.8,
	textShine: true,
	typing: true,
	vibrate: true,
	calm: false,
	read: false,
	fontSize: 'm',
	compact: false,
	start: 'new',
	suggestions: true,
	steps: false,
	keepAwake: true,
	gestures: true,
	edge: true,
	pull: true,
	swipeLeft: 'delete',
	swipeRight: 'pin',
	motion: 'full',
	rate: 1,
	mic: 'tap',
	dotColor: '',
	textColor: '',
	dotSize: 'm',
	chatWidth: 'full',
});

export function sanitizeLook(v: unknown): Look {
	const d = defaultLook();
	if (!v || typeof v !== 'object') return d;
	const o = v as Record<string, unknown>;
	const pick = <T extends string>(x: unknown, list: readonly T[], def: T): T =>
		list.includes(x as T) ? (x as T) : def;
	const bool = (x: unknown, def: boolean) => (typeof x === 'boolean' ? x : def);
	const color = (x: unknown) =>
		typeof x === 'string' && /^#[0-9a-f]{6}$/i.test(x) ? x.toLowerCase() : '';
	const num = (x: unknown, min: number, max: number, def: number) =>
		typeof x === 'number' && Number.isFinite(x) ? Math.min(max, Math.max(min, x)) : def;
	return {
		dotMode: pick(o.dotMode, ['both', 'magnet', 'braid', 'titan'], d.dotMode),
		trail: bool(o.trail, d.trail),
		trailSeconds: o.trailSeconds === 3.2 ? 3.2 : 4.8,
		textShine: bool(o.textShine, d.textShine),
		typing: bool(o.typing, d.typing),
		vibrate: bool(o.vibrate, d.vibrate),
		calm: bool(o.calm, d.calm),
		read: bool(o.read, d.read),
		fontSize: pick(o.fontSize, ['s', 'm', 'l'], d.fontSize),
		compact: bool(o.compact, d.compact),
		start: pick(o.start, ['new', 'last', 'overview'], d.start),
		suggestions: bool(o.suggestions, d.suggestions),
		steps: bool(o.steps, d.steps),
		keepAwake: bool(o.keepAwake, d.keepAwake),
		gestures: bool(o.gestures, d.gestures),
		edge: bool(o.edge, d.edge),
		pull: bool(o.pull, d.pull),
		swipeLeft: pick(o.swipeLeft, SWIPES, d.swipeLeft),
		swipeRight: pick(o.swipeRight, SWIPES, d.swipeRight),
		motion: pick(o.motion, ['full', 'reduced', 'off'], d.motion),
		rate: num(o.rate, 0.5, 2, d.rate),
		mic: pick(o.mic, ['tap', 'hold'], d.mic),
		dotColor: color(o.dotColor),
		textColor: color(o.textColor),
		dotSize: pick(o.dotSize, ['s', 'm', 'l'], d.dotSize),
		chatWidth: pick(o.chatWidth, ['full', 'read'], d.chatWidth),
	};
}

export const SWIPES: readonly Swipe[] = ['pin', 'archive', 'delete', 'menu', 'none'];

/** The part of a look that is saved for the account on the NAS. */
export function accountLook(look: Look): Partial<Look> {
	return Object.fromEntries(
		Object.entries(look).filter(([k]) => !DEVICE_LOOK.includes(k as keyof Look)),
	) as Partial<Look>;
}

/** A suggestion on the start page: a tile that fills the input. */
export type Suggestion = {
	title: string;
	sub: string;
	text: string;
	/** PLAN 53: why it fits now, its symbol and color. */
	tag?: string;
	tone?: 'warn' | 'info' | 'ok';
	icon?: IconName;
	color?: string;
};
/** A warning of the NAS the agent could look into (GET /agent/suggestions). */
export type NasHint = {
	kind: string;
	subject?: string;
	title: string;
	severity: string;
	time: string;
};

// PLAN 53: initiative, memory care and personality of an account (GET/PUT /agent/initiative).
export type Initiative = {
	level: 'quiet' | 'hints' | 'suggest' | 'act';
	reflect: boolean;
	reflectAt: string;
	confirm: boolean;
	morningNote: boolean;
	watch: boolean;
	forecast: boolean;
	events: ('usb' | 'update')[];
	wake: 'wake' | 'ask' | 'never';
	search: { root: string; path: string }[];
	quietFrom: string;
	quietTo: string;
	gpuMinutes: number;
	weekly: boolean;
	memoryAuto: boolean;
	conflicts: boolean;
	fadeMonths: number;
	learnSkills: boolean;
	length: 'short' | 'normal' | 'long';
	tone: 'casual' | 'plain';
	name: string;
	icon: string;
};

export const defaultInitiative = (): Initiative => ({
	level: 'suggest',
	reflect: true,
	reflectAt: '03:30',
	confirm: true,
	morningNote: true,
	watch: true,
	forecast: true,
	events: ['usb', 'update'],
	wake: 'wake',
	search: [],
	quietFrom: '22:00',
	quietTo: '07:00',
	gpuMinutes: 30,
	weekly: true,
	memoryAuto: true,
	conflicts: true,
	fadeMonths: 6,
	learnSkills: true,
	length: 'normal',
	tone: 'casual',
	name: '',
	icon: '',
});

export function sanitizeInitiative(v: unknown): Initiative {
	const d = defaultInitiative();
	if (!v || typeof v !== 'object') return d;
	const o = v as Record<string, unknown>;
	const pick = <T extends string>(x: unknown, list: readonly T[], def: T): T =>
		list.includes(x as T) ? (x as T) : def;
	const bool = (x: unknown, def: boolean) => (typeof x === 'boolean' ? x : def);
	const clock = (x: unknown, def: string) =>
		typeof x === 'string' && /^([01]\d|2[0-3]):[0-5]\d$/.test(x) ? x : def;
	const num = (x: unknown, lo: number, hi: number, def: number) =>
		typeof x === 'number' && Number.isFinite(x) ? Math.min(hi, Math.max(lo, Math.round(x))) : def;
	const events = Array.isArray(o.events)
		? (o.events.filter((e) => ['usb', 'update'].includes(e)) as Initiative['events'])
		: d.events;
	const search = Array.isArray(o.search)
		? o.search
				.filter(
					(s) => s && typeof s === 'object' && typeof (s as { root?: unknown }).root === 'string',
				)
				.map((s) => ({
					root: (s as { root: string }).root,
					path: String((s as { path?: unknown }).path ?? ''),
				}))
		: [];
	return {
		level: pick(o.level, ['quiet', 'hints', 'suggest', 'act'], d.level),
		reflect: bool(o.reflect, d.reflect),
		reflectAt: clock(o.reflectAt, d.reflectAt),
		confirm: bool(o.confirm, d.confirm),
		morningNote: bool(o.morningNote, d.morningNote),
		watch: bool(o.watch, d.watch),
		forecast: bool(o.forecast, d.forecast),
		events,
		wake: pick(o.wake, ['wake', 'ask', 'never'], d.wake),
		search,
		quietFrom: clock(o.quietFrom, d.quietFrom),
		quietTo: clock(o.quietTo, d.quietTo),
		gpuMinutes: num(o.gpuMinutes, 5, 120, d.gpuMinutes),
		weekly: bool(o.weekly, d.weekly),
		memoryAuto: bool(o.memoryAuto, d.memoryAuto),
		conflicts: bool(o.conflicts, d.conflicts),
		fadeMonths: num(o.fadeMonths, 0, 24, d.fadeMonths),
		learnSkills: bool(o.learnSkills, d.learnSkills),
		length: pick(o.length, ['short', 'normal', 'long'], d.length),
		tone: pick(o.tone, ['casual', 'plain'], d.tone),
		name: typeof o.name === 'string' ? o.name.slice(0, 24) : '',
		icon: typeof o.icon === 'string' ? [...o.icon].slice(0, 4).join('') : '',
	};
}

/** A suggestion of the agent waiting for a yes or no (GET /agent/inbox). */
export type InboxItem = {
	id: string;
	kind: 'memory' | 'conflict' | 'fade' | 'skill' | 'forecast' | 'alert' | 'deadline';
	title: string;
	body?: string;
	data?: Record<string, string>;
	created: string;
};

/**
 * The small line under the composer (PLAN 68): where the model runs and
 * what leaves the network, only as far as this page knows it. `ollama` is
 * the server address (only owners and administrators read it, '' else),
 * `here` the host name the page was loaded from.
 */
export function whereLine(o: {
	cluster: boolean;
	web: boolean;
	ollama: string;
	here: string;
}): { key: string; params?: Record<string, string> }[] {
	let host = '';
	try {
		host = o.ollama ? new URL(o.ollama).hostname.replace(/^\[|\]$/g, '').toLowerCase() : '';
	} catch {
		host = '';
	}
	const local =
		!!host &&
		(host === 'localhost' ||
			host === '::1' ||
			host.startsWith('127.') ||
			host === o.here.toLowerCase());
	const lan =
		local ||
		/^(10\.|192\.168\.|172\.(1[6-9]|2\d|3[01])\.|169\.254\.|fe80:|f[cd][0-9a-f]{2}:)/.test(host) ||
		host.endsWith('.local') ||
		(!!host && !host.includes('.') && !host.includes(':'));
	const out: { key: string; params?: Record<string, string> }[] = [];
	if (o.cluster) out.push({ key: 'agent.whereCluster' });
	else if (!host) out.push({ key: 'agent.whereOwn' });
	else if (local) out.push({ key: 'agent.whereLocal' });
	else out.push({ key: 'agent.whereHost', params: { host } });
	if (o.web) out.push({ key: 'agent.whereWeb' });
	else if (!o.cluster && lan) out.push({ key: 'agent.whereStays' });
	else out.push({ key: 'agent.whereChats' });
	return out;
}

/** Action cards with a plain-language title (agent.ask.<card>, PLAN 68). */
export const ASK_CARDS = [
	'vm.start',
	'vm.shutdown',
	'vm.reboot',
	'vm.poweroff',
	'vm.update',
	'vm.remove',
	'vm.purge',
	'container.start',
	'container.stop',
	'container.restart',
	'lxc.start',
	'lxc.stop',
	'lxc.restart',
	'lxc.kill',
	'app.update',
	'app.remove',
	'app.purge',
	'apps.updateAll',
	'file.write',
	'file.replace',
	'file.edit',
	'file.rename',
	'file.delete',
	'file.trash',
	'files.delete',
	'files.move',
	'files.organize',
	'files.restore',
	'folder.create',
	'share.create',
	'share.delete',
	'volume.check',
	'volume.stopCheck',
	'volume.delete',
	'backup.run',
	'backup.stop',
	'power.reboot',
	'power.poweroff',
	'update.install',
	'update.rollback',
	'account.delete',
	'plugin.enable',
	'plugin.disable',
	'plugin.remove',
	'plugin.update',
] as const;

/**
 * The plain-language title of a step waiting for approval ("VM „HAOS“
 * aktualisieren"): from the action card the backend names in the summary
 * ("vm.update (name=HAOS)"), else from the tool and its action. null when
 * there is no translation; the page then shows the summary as it is.
 */
export function approvalTitle(p: Pick<Pending, 'tool' | 'args' | 'summary'>): {
	key: (typeof ASK_CARDS)[number];
	name: string;
} | null {
	const m = /^([a-zA-Z]+\.[a-zA-Z]+)(?: \((.*)\))?$/.exec((p.summary ?? '').trim());
	const params: Record<string, string> = {};
	let card = '';
	if (m) {
		card = m[1];
		for (const [, k, v] of (m[2] ?? '').matchAll(/(\w+)=(.*?)(?=, \w+=|$)/g)) params[k] = v;
	}
	const args =
		p.args && typeof p.args === 'object'
			? (p.args as Record<string, unknown>)
			: ({} as Record<string, unknown>);
	if (!(ASK_CARDS as readonly string[]).includes(card)) {
		const action = typeof args.action === 'string' ? args.action : '';
		const base = p.tool.replace(/_action$/, '');
		card = action ? `${base}.${action}` : p.tool.replace('_', '.');
		if (card === 'vm.remove_with_disks') card = 'vm.purge';
		if (card === 'app.remove_with_data') card = 'app.purge';
	}
	if (!(ASK_CARDS as readonly string[]).includes(card)) return null;
	// The thing the action is about, as the cards of the catalog name it
	// (catalog_actions.go: mostly name; file.rename from; files path).
	const pick = (o: Record<string, unknown>) => {
		for (const k of [
			'name',
			'vm',
			'container',
			'app',
			'account',
			'volume',
			'share',
			'job',
			'from',
			'path',
		])
			if (typeof o[k] === 'string' && o[k])
				return (o[k] as string).split('/').filter(Boolean).pop() ?? '';
		return '';
	};
	const name = pick(params) || pick(args);
	const nameless = [
		'apps.updateAll',
		'files.move',
		'files.organize',
		'power.reboot',
		'power.poweroff',
		'update.install',
		'update.rollback',
	];
	if (!name && !nameless.includes(card)) return null;
	return { key: card as (typeof ASK_CARDS)[number], name };
}

/** A connection of the agent to an MCP server. */
export type McpConnection = {
	id?: string;
	name: string;
	url: string;
	/** Only sent when the person typed a new one. */
	token?: string;
	tokenSet?: boolean;
	clearToken?: boolean;
	enabled?: boolean;
};

/** The name a model is shown by: the owner's own name for it, else its real one. */
export function modelShown(models: Model[] | undefined, name: string): string {
	return (models ?? []).find((m) => m.name === name)?.label || name;
}
