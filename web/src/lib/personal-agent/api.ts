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
	/** 1.83 (AP E.2): the risk class; none for the rules web.free and change.free. */
	class?: RiskClass;
};
export type Settings = {
	rights: Record<string, Level>;
	notifications?: NoticePrefs;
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
	/** 1.83 (AP E): "Selbstständige Läufe"; missing on accounts of older versions. */
	unattended?: Unattended;
	/** 1.83 (AP F.5, AP K.3): limits per day; missing values are the defaults. */
	limits?: DayLimits;
	/** 1.83 (AP K.5): the emergency stop; set, everything is stopped and paused. */
	kill?: KillState;
};
/** Limits per account and day; mailSends: mails the Agent may propose to send (1–100, default 20).
 * 1.83 (AP K.3): runs without the person (1–1000, 200), tool calls (1–10000, 2000),
 * schedules the Agent creates (1–50, 10). */
export type DayLimits = {
	mailSends?: number;
	runs?: number;
	toolCalls?: number;
	schedules?: number;
};
/** 1.83 (AP K.5): what the emergency stop did. */
export type KillState = {
	at: string;
	by?: 'browser' | 'api';
	wasPaused?: boolean;
	tasks?: string[];
	rules?: string[];
};
export const MAIL_SENDS_DEFAULT = 20;
/** The switches of Einstellungen › Mitteilungen; 1.83 (AP J) adds reminder
 * and alarm (on while missing), showContent (off while missing) and the
 * daily limit of notify_me (0 or missing: 20). */
export type NoticePrefs = {
	result: boolean;
	blocker: boolean;
	approval: boolean;
	reminder?: boolean;
	alarm?: boolean;
	showContent?: boolean;
	daily?: number;
};
/** 1.83 (AP J): what became of one message of the Agent (RAM of titand). */
export type Delivery = {
	id: string;
	at: string;
	kind: 'reminder' | 'alarm' | 'approval' | 'failure' | 'result' | 'message' | 'chat';
	title: string;
	body: string;
	link?: string;
	status: 'pending' | 'sent' | 'partial' | 'failed' | 'gone' | 'no_devices' | 'quiet' | 'bell';
	bell?: boolean;
	devices?: number;
	delivered?: number;
	error?: string;
};
export type NotifyState = {
	deliveries: Delivery[];
	devices: number;
	notifyMe: { used: number; limit: number };
};
export function notifyState() {
	return api.get<NotifyState>(base + '/notify-state');
}
/** 1.83 (AP E.2): the risk classes of capabilities, lowest risk first. */
export const RISK_CLASSES = ['read', 'own_low', 'own_change', 'critical'] as const;
export type RiskClass = (typeof RISK_CLASSES)[number];
export type Unattended = {
	enabled?: boolean;
	classes?: Partial<Record<RiskClass, Level>>;
	foreign?: Partial<Record<RiskClass, Level>>;
	approvalDays?: number;
	maxPending?: number;
	maxPendingAccount?: number;
	resumeAuto?: boolean;
	quietHours?: { from: string; to: string };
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
export type State = {
	chats: Chat[];
	jobs: Job[];
	capabilities: Capability[];
	settings: Settings;
	/** 1.83 (AP J): reminders, alarms, approvals and failures of the last day
	 * the open window shows as a banner until acknowledged. */
	notices?: Delivery[];
};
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
	/** 1.83 (AP F.4): the senders of a mail watch (sender keeps the first) and a subject it must contain. */
	senders?: string[];
	subject?: string;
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
	/** 1.83 (AP H.1): in every answer; the others only when they fit the question. */
	pinned?: boolean;
	/** 1.83 (AP H.4): where the text came from; foreign only with the person's approval. */
	source?: 'you' | 'agent' | 'foreign';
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
export function pinMemory(id: string, pinned: boolean) {
	return api.put<{ entries: MemoryEntry[] }>(base + '/memory/entries/' + encodeURIComponent(id), {
		pinned,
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
	kind: 'once' | 'days' | 'weekdays' | 'monthly' | 'yearly' | 'hours' | 'event' | 'monitor';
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
	status: 'uncertain' | 'missed' | 'cancelled' | 'unavailable' | 'submitted' | 'muted';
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
	/** 1.83 (AP D): derived from the runs. */
	state?: TaskState;
	limits?: TaskLimits;
	failures?: number;
	escalation?: TaskEscalation;
	/** 1.83 (AP E.6): what the task's runs may use after foreign content. */
	allow?: string[];
	/** 1.83 (AP E): the levels of its runs as they apply now (list only). */
	autonomy?: TaskAutonomy;
	/** 1.83 (AP E.12): no new run while approvals of the task are open. */
	waitForApprovals?: boolean;
	/** 1.83 (AP E.3, list only): open approvals, the run they wait in, a run to continue now. */
	approvals?: number;
	approvalsRun?: string;
	resumeRun?: string;
	/** 1.83 (AP F): the template it was made from; the time limit while it sets none (list only). */
	template?: string;
	defaultMinutes?: number;
	/** 1.83 (AP H.2): what the task keeps between its runs, and who wrote it. */
	notes?: string;
	notesSource?: 'you' | 'agent' | 'foreign';
	notesUpdated?: string;
};
export type TaskAutonomy = {
	enabled: boolean;
	classes: Record<RiskClass, Level>;
	foreign: Record<RiskClass, Level>;
	/** Classes that follow "Ändern auch nach fremden Inhalten" after foreign content. */
	fallback?: RiskClass[];
	allow?: string[];
};
export type TaskState = 'idle' | 'running' | 'waiting_approval' | 'failed' | 'paused' | 'done';
export type TaskLimits = {
	minutes?: number;
	rounds?: number;
	calls?: number;
	retries?: number;
	backoff?: number[];
	pauseAfter?: number;
};
export type TaskEscalation = {
	since: string;
	run?: string;
	error?: string;
	paused?: boolean;
	next?: string;
};
export type RunStatus =
	| 'running'
	| 'done'
	| 'failed'
	| 'timeout'
	| 'cancelled'
	| 'skipped'
	| 'waiting_approval'
	| 'paused'
	| 'uncertain';
export type RunTrigger = 'time' | 'event' | 'monitor' | 'manual' | 'resume' | 'retry';
export type RunToolCall = {
	name: string;
	ok: boolean;
	ms: number;
	argsSummary?: string;
	resultSummary?: string;
	foreign?: boolean;
	attempt?: number;
};
export type PlanStep = {
	text: string;
	status: 'todo' | 'doing' | 'done' | 'blocked_approval' | 'skipped';
	dependsOn?: number[];
	/** The approval (a1 …) a step blocked_approval waits for. */
	approval?: string;
};
export type RunRecord = {
	id: string;
	taskId: string;
	trigger: RunTrigger;
	attempt: number;
	queued: string;
	started?: string;
	ended?: string;
	status: RunStatus;
	jobId?: string;
	chatId?: string;
	error?: string;
	pendingApprovals?: string[];
	corrections?: number;
	rounds?: number;
	calls?: number;
	callsFailed?: number;
	toolCalls?: RunToolCall[];
	summary?: string;
	model?: string;
	plan?: PlanStep[];
	limit?: string;
	attempts?: { at: string; error: string }[];
	retryAt?: string;
	resumeOf?: string;
	resumeCount?: number;
	recovered?: number;
	log?: boolean;
	/** 1.83 (AP E.3): the approvals the run queued and its continuation after them. */
	approvals?: string[];
	approvalResume?: number;
	notified?: string;
	resumeDue?: boolean;
	resumedBy?: string;
};
export type RunDetail = RunRecord & {
	entries?: { attempt: number; tool: string; ok: boolean; ms: number; foreign?: boolean }[];
	answer?: string;
	/** 1.83 (AP J): pushes of the run that reached no device. */
	notices?: { at: string; kind: string; status: string; error?: string }[];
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
	limits?: TaskLimits;
	allow?: string[];
	waitForApprovals?: boolean;
	template?: string;
	/** 1.83 (AP H.2): the person's notes; left out, they stay. */
	notes?: string;
};
/** 1.83 (AP H.5): a value a template asks for. */
export type TemplateParam = {
	key: 'time' | 'day' | 'place';
	default?: string;
	empty?: string;
	emptyEn?: string;
};
/** 1.83 (AP H.5, H.6): a template of a scheduled task (built in or the person's own). */
export type TaskTemplate = {
	id: string;
	title: string;
	titleEn?: string;
	about?: string;
	aboutEn?: string;
	prompt: string;
	promptEn?: string;
	plan?: string[];
	planEn?: string[];
	repeat: Repeat;
	on?: string[];
	params?: TemplateParam[];
	autonomy?: 'read' | 'propose' | 'custom';
	limits: TaskLimits;
	risk?: string;
	riskEn?: string;
	needs?: ('mail' | 'admin')[];
	rules?: string[];
	builtin?: boolean;
	own?: boolean;
};
export type TemplateValues = { time?: string; day?: number; place?: string };
export function listTemplates() {
	return api.get<TaskTemplate[]>(base + '/templates');
}
export function taskFromTemplate(input: {
	template: string;
	params?: TemplateValues;
	title?: string;
	lang?: string;
	rules?: boolean;
}) {
	return api.post<{ task: Task; rules?: { id: string }[] }>(base + '/tasks/from-template', input);
}
/** "Als Vorlage speichern": the task's instruction, repetition and limits, never its notes. */
export function saveTaskAsTemplate(task: string) {
	return api.post<TaskTemplate>(base + '/templates', { task });
}
/** Saves the template as a JSON file (without secrets, the server checks). */
export function exportTemplate(id: string) {
	return api.download(base + '/templates/' + encodeURIComponent(id) + '/export', 'vorlage.json', {
		serverName: true,
	});
}
export function importTemplate(doc: Record<string, unknown>) {
	return api.post<TaskTemplate>(base + '/templates/import', doc);
}
export function deleteTemplate(id: string) {
	return api.delete<{ ok: boolean }>(base + '/templates/' + encodeURIComponent(id));
}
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

/** 1.83 (AP D): the runs of a task, newest first, and one with its journal. */
export function listTaskRuns(id: string) {
	return api.get<RunRecord[]>(base + '/tasks/' + encodeURIComponent(id) + '/runs');
}
export function getTaskRun(id: string, run: string) {
	return api.get<RunDetail>(
		base + '/tasks/' + encodeURIComponent(id) + '/runs/' + encodeURIComponent(run),
	);
}
export function cancelTaskRun(id: string, run: string) {
	return api.post<RunRecord>(
		base + '/tasks/' + encodeURIComponent(id) + '/runs/' + encodeURIComponent(run) + '/cancel',
		{},
	);
}
/** "Gesehen": acknowledges a failure or automatic pause of the task. */
export function ackTask(id: string) {
	return api.post<Task>(base + '/tasks/' + encodeURIComponent(id) + '/ack', {});
}

/** 1.83 (AP E.3): an action a run without the person queued for approval –
 * a view on its job (the card's preview and token). */
export type ApprovalState =
	| 'pending'
	| 'approved'
	| 'executing'
	| 'executed'
	| 'failed'
	| 'rejected'
	| 'expired'
	| 'skipped'
	| 'superseded';
export type Approval = {
	id: string;
	ref: string;
	runId: string;
	taskId: string;
	chatId?: string;
	jobId: string;
	tool: string;
	class?: RiskClass;
	title: string;
	summary?: string;
	kind?: 'change' | 'read';
	sensitive?: boolean;
	step?: number;
	after?: string[];
	state: ApprovalState;
	created: string;
	expires: string;
	decided?: string;
	reason?: string;
	result?: string;
	/** The job of the approval, its open predecessors (refs), approvals halted. */
	job?: Job;
	taskTitle?: string;
	waits?: string[];
	halted?: boolean;
};
export function listApprovals(query: { state?: string; run?: string } = {}) {
	const q = new URLSearchParams();
	if (query.state) q.set('state', query.state);
	if (query.run) q.set('run', query.run);
	const s = q.toString();
	return api.get<Approval[]>(base + '/approvals' + (s ? '?' + s : ''));
}
export function decideApproval(
	id: string,
	action: 'approve' | 'reject' | 'requeue' | 'revise',
	body: { token?: string; reason?: string; args?: Record<string, unknown> } = {},
) {
	return api.post<Approval | Job>(
		base + '/approvals/' + encodeURIComponent(id) + '/' + action,
		body,
	);
}
/** "Jetzt fortsetzen": the continuation of a run with approvals. */
export function resumeRun(id: string) {
	return api.post<RunRecord>(base + '/runs/' + encodeURIComponent(id) + '/resume', {});
}

/** 1.83 (AP G): a monitoring rule of an owner or administrator. */
export type MonitorRule = {
	id: string;
	title: string;
	metric: string;
	target?: string;
	attr?: string;
	op: string;
	threshold: number;
	states?: string[];
	days?: number;
	forMinutes?: number;
	severity: 'info' | 'warn' | 'crit';
	cooldown?: number;
	hysteresis?: number;
	quietAllowed?: boolean;
	action?: '' | 'notify' | 'agent_run';
	paused?: boolean;
	pausedUntil?: string;
	maintenance?: { from: string; to: string };
	template?: string;
	created: string;
	updated?: string;
};
export type MonitorRuleInput = Partial<Omit<MonitorRule, 'id' | 'created' | 'updated'>> & {
	template?: string;
	pauseHours?: number;
};
export type MonitorSample = { at: string; value: number };
export type MonitorTarget = {
	target?: string;
	phase: 'ok' | 'pending' | 'firing';
	since?: string;
	known: boolean;
	value: number;
	state?: string;
	text: string;
	held?: string;
	covered?: string;
	flapping?: boolean;
	spark?: MonitorSample[];
};
export type MonitorStatus = 'ok' | 'pending' | 'firing' | 'paused' | 'settle' | 'off' | 'unknown';
export type MonitorRuleView = {
	rule: MonitorRule;
	status: MonitorStatus;
	targets: MonitorTarget[];
};
export type MonitorView = {
	started?: string;
	last?: string;
	settled: boolean;
	series: number;
	rules: MonitorRuleView[];
};
export type MonitorTemplate = {
	id: string;
	title: string;
	titleEn: string;
	suggestion: boolean;
	rule: MonitorRule;
};
export function monitorState(minutes = 60) {
	return api.get<MonitorView>(base + '/monitor/state?minutes=' + minutes);
}
export function monitorTemplates() {
	return api.get<MonitorTemplate[]>(base + '/monitor/templates');
}
export function addMonitorRule(input: MonitorRuleInput) {
	return api.post<MonitorRule>(base + '/monitor/rules', input);
}
export function changeMonitorRule(id: string, input: MonitorRuleInput) {
	return api.put<MonitorRule>(base + '/monitor/rules/' + encodeURIComponent(id), input);
}
export function deleteMonitorRule(id: string) {
	return api.delete<MonitorRule>(base + '/monitor/rules/' + encodeURIComponent(id));
}
export function testMonitorRule(id: string) {
	return api.post<{ sent: boolean; off?: boolean }>(
		base + '/monitor/rules/' + encodeURIComponent(id) + '/test',
		{},
	);
}

// ---------- 1.83 (AP K): limits, emergency stop, audit log ----------

/** One limit with today's use (GET …/usage). */
export type UsageItem = {
	id: 'runs' | 'toolCalls' | 'notify' | 'schedules' | 'mailSends' | 'pendingRun' | 'pendingAccount';
	used: number;
	limit: number;
	default: number;
	min: number;
	max: number;
	per: 'day' | 'run' | 'account';
	/** The counter lives in RAM: a restart of the NAS begins it anew. */
	ram?: boolean;
};
export type Usage = { day: string; items: UsageItem[] };
export function agentUsage() {
	return api.get<Usage>(base + '/usage');
}
export type KillView = {
	kill?: KillState;
	paused: boolean;
	cancelled: number;
	tasks: number;
	rules: number;
};
/** Not-Aus: cancels every run, pauses tasks and rules, halts approvals. */
export function killAgent() {
	return api.post<KillView>(base + '/kill', {});
}
/** Lifts the stop; with all also continues what the stop paused. */
export function resumeAgent(all: boolean) {
	return api.post<KillView>(base + '/kill/resume', { all });
}
export const AUDIT_DECISIONS = [
	'auto',
	'queued',
	'approved',
	'rejected',
	'expired',
	'blocked',
	'error',
] as const;
export const AUDIT_EVENTS = ['injection_suspected', 'kill', 'resume', 'limit', 'lost'] as const;
export type AuditDecision = (typeof AUDIT_DECISIONS)[number];
export type AuditEvent = (typeof AUDIT_EVENTS)[number];
/** One line of the audit log. */
export type AuditEntry = {
	t: string;
	run?: string;
	task?: string;
	trigger?: string;
	tool?: string;
	class?: string;
	decision?: AuditDecision;
	event?: AuditEvent;
	foreign?: string[];
	argsHash?: string;
	summary?: string;
	prevHash: string;
	hash: string;
};
export type AuditPage = {
	entries: AuditEntry[];
	total: number;
	truncated?: boolean;
	tools?: string[];
};
export type AuditFilter = {
	task?: string;
	tool?: string;
	decision?: string;
	from?: string;
	to?: string;
};
export type AuditVerify = {
	status: 'ok' | 'empty' | 'warning' | 'broken';
	problem?:
		| 'changed'
		| 'unreadable'
		| 'missing_or_inserted'
		| 'tail_missing'
		| 'unconfirmed_tail'
		| 'archive_missing';
	file?: 'current' | 'archive';
	line?: number;
	lines: number;
	archived: number;
	residue?: boolean;
	first?: string;
	last?: string;
	checked: string;
};
export function auditQuery(f: AuditFilter, extra: Record<string, string> = {}) {
	const q = new URLSearchParams();
	for (const [k, v] of Object.entries({ ...f, ...extra })) if (v) q.set(k, v);
	const s = q.toString();
	return s ? '?' + s : '';
}
export function auditLog(f: AuditFilter, limit = 200) {
	return api.get<AuditPage>(base + '/audit' + auditQuery(f, { limit: String(limit) }));
}
export function auditVerify() {
	return api.get<AuditVerify>(base + '/audit/verify');
}
/** Saves the export: a JSON file with every filtered entry and the check. */
export function auditExport(f: AuditFilter) {
	return api.download(base + '/audit' + auditQuery(f, { export: '1' }), 'agent-audit.json', {
		serverName: true,
	});
}
