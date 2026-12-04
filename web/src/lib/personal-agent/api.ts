import { api } from '../api.ts';

export type Level = 'never' | 'ask' | 'auto';
export const levels: Level[] = ['never', 'ask', 'auto'];
export type Source = { kind: string; id: string; label?: string; ref?: Record<string, string> };
export type Handoff = { sources: Source[]; tool?: string; prompt?: string };
export type JobRequest = {
	tool: string;
	requestId: string;
	prompt?: string;
	chatId?: string;
	runAt?: string;
	sources?: Source[];
	args?: Record<string, unknown>;
};
export type Preview = { title: string; text?: string; sources?: Source[]; data?: unknown };
export type Result = Preview & { link?: string };
export type JobStatus =
	'planned' | 'running' | 'waiting' | 'paused' | 'done' | 'failed' | 'canceled';
export type Job = {
	currentTool?: string;
	id: string;
	/** The chat.ask job whose model proposed this one (1.45). */
	parent?: string;
	request: JobRequest;
	status: JobStatus;
	phase: string;
	preview?: Preview;
	token?: string;
	result?: Result;
	error?: string;
	created: string;
	updated: string;
	seen: boolean;
	completedSteps?: number;
	totalSteps?: number;
	audit?: { time: string; state: string; tool: string }[];
	receipts?: { step: number; tool: string; title: string; at: string }[];
	/** The tools of the workflow (1.50, named steps); older servers omit it. */
	steps?: string[];
	/** What a running answer does now: a tool, its stage, a detail (1.50). */
	activity?: { tool: string; stage?: string; detail?: string };
};
export type Chat = { id: string; title: string; created: string };
export type Capability = {
	id: string;
	title: string;
	app: string;
	sensitive: boolean;
	effective: Level;
	ceiling: Level;
	/** The personal level while the account chose none (1.45). */
	preferred?: Level;
	reason?: string;
	/** It writes or acts outside the answer: only then the tick (1.50). */
	change?: boolean;
};
export type Settings = {
	rights: Record<string, Level>;
	notifications?: { result: boolean; blocker: boolean; approval: boolean };
	paused: boolean;
	theme: 'system' | 'light' | 'dark';
	motion: 'full' | 'subtle' | 'off';
	dotSize: number;
	colors: Record<string, string>;
	/** 1.54: pages that must agree on a time, a result, a price (1–5, 0 = 2). */
	sources?: number;
	/** 1.54: what the Agent knows about the person. */
	profile?: Profile;
	/** 1.54: Abläufe the person switched off. */
	routinesOff?: Record<string, boolean>;
};
export type Profile = { place?: string; team?: string; language?: '' | 'de' | 'en' };
/** One Ablauf (1.54) in both languages. */
export type Routine = {
	id: string;
	title: string;
	titleEn: string;
	steps: string;
	stepsEn: string;
	on: boolean;
};
export function listRoutines() {
	return api.get<Routine[]>(base + '/routines');
}
/** Thinking level and window of a local model for the whole NAS (1.54). */
export type TuningModel = {
	name: string;
	levels: string[];
	default: string;
	think: string;
	maxContext: number;
	context: number;
	defaultContext: number;
	choices: number[];
	suggest?: number;
	size?: number;
	kvPerToken?: number;
};
export type Tuning = {
	models: TuningModel[];
	gpu?: { name: string; total: number; free: number };
	offline?: boolean;
};
export function getTuning() {
	return api.get<Tuning>(base + '/tuning');
}
export function saveTuning(model: string, think: string, context: number) {
	return api.put<Tuning>(base + '/tuning', { model, think, context });
}
export type State = { chats: Chat[]; jobs: Job[]; capabilities: Capability[]; settings: Settings };
export type Action = 'approve' | 'pause' | 'resume' | 'seen' | 'cancel';
export type Skill = {
	id: string;
	title: string;
	steps: string[];
	trigger: 'manual' | 'schedule' | 'mail';
	runAt?: string;
	sources?: Source[];
	approval: 'ask' | 'inherit';
	builtIn: boolean;
	expected?: string;
	sender?: string;
	pdfName?: string;
	watchState?: 'active' | 'paused' | 'retry' | 'revoked';
	prompt?: string;
	stepArgs?: Record<string, Record<string, unknown>>;
};
export type SkillInput = Omit<Skill, 'builtIn' | 'watchState'>;

export const base = '/personal-agent';
const esc = encodeURIComponent;
export function agentState() {
	return api.get<State>(base + '/state');
}
export function createJob(input: JobRequest) {
	return api.post<Job>(base + '/jobs', { ...input });
}
export type SearchResult = { chats: Chat[]; jobs: { id: string; chatId: string; title: string }[] };
export function searchAgent(query: string, signal: AbortSignal) {
	return api.get<SearchResult>(base + '/search?q=' + esc(query), signal);
}
/** One job with its result (1.63: the Agent beside a note follows its answer). */
export function getJob(id: string) {
	return api.get<Job>(base + '/jobs/' + esc(id));
}
export function changeJob(id: string, action: Action, token?: string) {
	return api.post<Job>(
		base + '/jobs/' + esc(id) + '/' + action,
		action === 'approve' ? { token } : {},
	);
}
export function saveSettings(settings: Partial<Settings>) {
	return api.put<State>(base + '/settings', settings);
}
export type WebSettings = {
	searx: string;
	/** 1.50: the own LibreSpeed server and the default server of the speed test. */
	speedtest?: string;
	speedtestDefault?: '' | 'cloudflare' | 'own';
};
export function webSettings() {
	return api.get<WebSettings>(base + '/web');
}
export function saveWebSettings(v: Partial<WebSettings>) {
	return api.put<WebSettings>(base + '/web', v);
}
// 1.59 (PLAN §145): the entries of the memory with who wrote them.
export type MemoryEntry = {
	id: string;
	text: string;
	from: 'you' | 'agent';
	created: string;
	updated: string;
};
export function getMemory() {
	return api.get<{ items: string[]; entries?: MemoryEntry[] }>(base + '/memory');
}
export function addMemory(text: string) {
	return api.post<{ entries: MemoryEntry[] }>(base + '/memory/entries', { text });
}
export function changeMemory(id: string, text: string) {
	return api.put<{ entries: MemoryEntry[] }>(base + '/memory/entries/' + encodeURIComponent(id), {
		text,
	});
}
export function deleteMemory(id: string) {
	return api.delete<{ entries: MemoryEntry[] }>(base + '/memory/entries/' + encodeURIComponent(id));
}
export function saveMemory(items: string[]) {
	return api.put<{ items: string[] }>(base + '/memory', { items });
}
export function renameChat(id: string, title: string) {
	return api.put<Chat>(base + '/chats/' + esc(id), { title });
}
export function deleteChat(id: string) {
	return api.delete(base + '/chats/' + esc(id));
}
export function listSkills() {
	return api.get<{ skills: Skill[] }>(base + '/skills');
}
export function addSkill(skill: SkillInput) {
	return api.post(base + '/skills', { ...skill });
}
export function deleteSkill(id: string) {
	return api.delete(base + '/skills/' + esc(id));
}
export function runSkill(id: string, request: Omit<JobRequest, 'tool'>) {
	return api.post<Job>(base + '/skills/' + esc(id) + '/run', { ...request });
}

// UUIDs also work on NAS addresses served over plain HTTP, where randomUUID is absent.
export function requestId() {
	const bytes = crypto.getRandomValues(new Uint8Array(16));
	return Array.from(bytes, (b) => b.toString(16).padStart(2, '0')).join('');
}

/** A scheduled task made by hand (1.55): an instruction at its times. */
export type Repeat = {
	kind: 'once' | 'days' | 'weekdays' | 'monthly' | 'yearly' | 'hours' | 'event';
	every?: number;
	days?: number[];
	times: string[];
	start: string;
	end?: '' | 'never' | 'date' | 'count';
	endDate?: string;
	endCount?: number;
};
export type ReminderDecision = 'done' | '10min' | '1h' | 'tomorrow';
export type TaskAction = 'agent' | 'remind';
export type ReminderRun = {
	due: string;
	status: 'uncertain' | 'missed' | 'cancelled' | 'unavailable' | 'submitted';
	submitted?: string;
	decision?: ReminderDecision;
};
export type Task = {
	id: string;
	title: string;
	prompt: string;
	repeat: Repeat;
	paused?: boolean;
	created: string;
	next?: string;
	last?: string;
	lastJob?: string;
	runs?: number;
	chatId?: string;
	/** 1.76: groups of NAS messages that start a task of kind "event". */
	on?: string[];
	lastEvent?: string;
	action?: TaskAction;
	text?: string;
	lastReminder?: ReminderRun;
	snoozedUntil?: string;
	createdBy?: 'agent' | 'person';
	/** 1.83: when a one-time reminder went off (hidden after 30 days). */
	done?: string;
	/** 1.83: the zone of the NAS the times run in (list only). */
	zone?: string;
};
/** 1.76: the groups of NAS messages a task can start on (owners and administrators). */
export const EVENT_GROUPS = [
	'backup',
	'disks',
	'apps',
	'power',
	'updates',
	'security',
	'usb',
] as const;
export type TaskInput = {
	title: string;
	prompt: string;
	repeat: Repeat;
	paused?: boolean;
	on?: string[];
	action?: TaskAction;
	text?: string;
};
export function listTasks() {
	return api.get<Task[]>(base + '/tasks');
}
export function addTask(t: TaskInput) {
	return api.post<Task>(base + '/tasks', t);
}
export function changeTask(id: string, t: Partial<TaskInput>) {
	return api.put<Task>(base + '/tasks/' + encodeURIComponent(id), t);
}
export function deleteTask(id: string) {
	return api.delete<{ ok: boolean }>(base + '/tasks/' + encodeURIComponent(id));
}
export function runTask(id: string) {
	return api.post<Job>(base + '/tasks/' + encodeURIComponent(id) + '/run', {});
}

export function decideReminder(id: string, due: string, action: ReminderDecision) {
	return api.post<Task>(base + '/tasks/' + encodeURIComponent(id) + '/reminder', { due, action });
}
