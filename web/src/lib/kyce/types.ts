// 1.94: the built-in Kyce (docs/KYCE.md "API für die Weboberfläche"): the
// shapes titand answers with. Every field that titand may leave out is
// optional here, so that the views have to say what they show without it.

export type ChatKind = 'chat' | 'scheduled' | 'assist';

export type StepState = 'running' | 'done' | 'failed' | 'refused' | 'asking' | 'denied' | 'expired';

export type Step = {
	name: string;
	args?: unknown;
	state: StepState | string;
	result?: string;
	summary?: string;
	approval?: string;
	foreign?: boolean;
};

export type MessageStatus = 'running' | 'done' | 'stopped' | 'failed' | 'interrupted';

export type Message = {
	id: string;
	role: 'user' | 'assistant' | 'tool' | string;
	time?: string;
	run?: string;
	content?: string;
	thinking?: string;
	status?: MessageStatus | string;
	error?: string;
	tool?: Step;
	foreign?: boolean;
};

export type ChatInfo = {
	id: string;
	title?: string;
	kind?: ChatKind | string;
	created?: string;
	updated?: string;
	messages?: number;
	schedule?: string;
	/** 1.95: the project the chat belongs to. */
	project?: string;
	pinned?: boolean;
	running?: boolean;
};

/** The live state of a run (a chat opened meanwhile, the stream's `ready`). */
export type Run = {
	run: string;
	chat: string;
	kind?: string;
	started?: string;
	content?: string;
	thinking?: string;
	steps?: Step[];
	foreign?: boolean;
};

export type Chat = Omit<ChatInfo, 'messages'> & {
	messages?: Message[];
	summary?: { text?: string; turns?: number };
	live?: Run;
};

export type SearchHit = {
	chat: string;
	title?: string;
	date?: string;
	time?: string;
	question?: string;
	answer?: string;
	foreign?: boolean;
};

export type ModelChoice = { name?: string; context?: number; think?: string };

export type KyceState = {
	stopped?: boolean;
	adminStopped?: boolean;
	/** An administrator switched Kyce off for this account (only they switch it on). */
	off?: boolean;
	ready?: boolean;
	models?: { text?: ModelChoice; image?: ModelChoice; video?: ModelChoice };
	running?: Run[];
	limits?: {
		memory?: number;
		user?: number;
		skills?: number;
		skillChars?: number;
		schedules?: number;
		projects?: number;
		projectItems?: number;
		projectFiles?: number;
		question?: number;
		title?: number;
	};
};

export type MemoryPart = { text?: string; limit?: number; used?: number };
export type MemoryState = { memory?: MemoryPart; user?: MemoryPart };

export type SkillInfo = {
	name: string;
	description?: string;
	version?: string;
	tags?: string[];
	chars?: number;
	created?: string;
	updated?: string;
};
export type Skill = Omit<SkillInfo, 'chars'> & { content?: string };

export type Schedule = {
	id: string;
	title?: string;
	prompt?: string;
	when?: string;
	skills?: string[];
	paused?: boolean;
	created?: string;
	next?: string;
	last?: string;
	lastChat?: string;
	runs?: number;
	error?: string;
	line?: string;
	/** 1.95: the parts of the rhythm (the page writes the words). */
	form?: import('./schedule.ts').WhenForm;
	project?: string;
	projectName?: string;
};

export type ProjectItem = { id: string; text?: string; done?: boolean; at?: string; by?: string };
export type ProjectFile = {
	id: string;
	root?: string;
	path?: string;
	name?: string;
	size?: number;
	added?: string;
};
export type Project = {
	id: string;
	name?: string;
	color?: string;
	notes?: string;
	items?: ProjectItem[];
	files?: ProjectFile[];
	created?: string;
	updated?: string;
	/** Points not done yet, schedules of the project (titand counts them). */
	open?: number;
	schedules?: number;
};

export type Approval = {
	id: string;
	tool?: string;
	summary?: string;
	state?: string;
	created?: string;
	expires?: string;
};

export type TrashEntry = {
	id: string;
	kind?: 'calendar' | 'contacts' | 'tasks' | string;
	summary?: string;
	deleted?: string;
};
