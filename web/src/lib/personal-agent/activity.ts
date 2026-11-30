import { t, tOr, type MessageKey } from '../i18n/index.svelte.ts';
import type { Capability, Job } from './api.ts';
import { jobOutput, stepTool } from './sources.ts';

// 1.50 (PLAN §136, owner 29.11.2026: "So mehr Bewegungen da drin in
// verschiedenen Formen, Richtungen, drehen, zusammenlaufen … da kann man ja
// noch viel mehr spielen"; draft approved: "Genauso habe ich mir das
// vorgestellt"). Eight figures of the three dots, one per kind of
// activity; the steps of a job with names instead of "Schritt 2 von 4";
// the tick only where something was really done.

export type Figure = 'wave' | 'orbit' | 'gather' | 'write' | 'spin' | 'swap' | 'signal' | 'breathe';
export const figures: Figure[] = [
	'wave',
	'orbit',
	'gather',
	'write',
	'spin',
	'swap',
	'signal',
	'breathe',
];

const reads = /(\.search|\.read|\.inbox|\.free|\.watch|^web\.|^docs\.|^attachment\.)/;

/** The figure of a capability or a tool of the model; Welle otherwise. */
export function figureFor(tool: string): Figure {
	const id = tool.replace(/_/g, '.');
	if (id === 'nas.network.ping' || id === 'nas.network.speedtest' || /^(ping|speedtest)$/.test(id))
		return 'signal';
	// Connecting: devices of Home Assistant, starting containers and VMs.
	if (
		id.startsWith('nas.home.') ||
		/^nas\.(docker|vms)\.change$/.test(id) ||
		/^(ha|container|app|vm|lxc)\.(call|undo|action)$/.test(id)
	)
		return 'signal';
	if (id === 'nas.files.change') return 'write';
	if (/^nas\.[a-z]+\.change$/.test(id)) return 'spin';
	if (id === 'office.table' || /excel|sheet|table/.test(id)) return 'swap';
	if (/^office\.(compare|pdf-merge|copy|region)/.test(id) || id === 'mail.summarize')
		return 'gather';
	if (
		/^nas\.(storage|system|updates|backups|docker|vms|network|accounts|plugins|shares)\.read$/.test(
			id,
		) ||
		id === 'backup.status' ||
		id === 'office.inspect' ||
		/^(storage|disk|system|update|backup|docker|vm|lxc|hardware|ups|network|firewall|logs|notifications|nas)\./.test(
			id,
		)
	)
		return 'spin';
	if (
		/\.(create|update|draft|new|reply|send|contact|invite|edit|write)$/.test(id) ||
		/^office\.(document|deck)/.test(id) ||
		/^(file\.write|document\.edit|folder\.create|mail\.draft|mail\.send|calendar\.create|tasks\.create|contacts\.create)$/.test(
			id,
		)
	)
		return 'write';
	if (reads.test(id) || /^(files|file|mail|calendar|contacts|tasks|web|docs)\./.test(id))
		return 'orbit';
	return 'wave';
}

/** What the figure of a job shows now: the tool inside a running answer
 * first, then the step of its workflow; waiting breathes. */
export function jobFigure(j: Job): Figure {
	if (j.status === 'waiting') return 'breathe';
	const inside = j.activity?.tool;
	if (inside && j.activity?.stage !== 'done') return figureFor(inside);
	if (inside && j.activity?.stage === 'done') return 'gather';
	return figureFor(stepTool(j));
}

/** The word under the figure ("Denkt nach …"). */
export function figureWord(figure: Figure, tool = ''): string {
	if (figure === 'signal' && /home|^ha[._]/.test(tool)) return t('pa.fig.connect');
	return t(('pa.fig.' + figure) as MessageKey);
}

// ---------- the tick ----------

/**
 * Whether a finished job really did something (PLAN §136 "Nur bei
 * erledigten Aufträgen"): a step of a capability with an effect (a file,
 * an event, a mail, a setting …) has its receipt. An answer, a reading, a
 * ping or a speed test never; a cancelled or declined job neither.
 */
export function didAct(j: Job, caps: Capability[]): boolean {
	if (j.status !== 'done') return false;
	const acting = new Set(caps.filter((c) => c.change).map((c) => c.id));
	const receipts = j.receipts ?? [];
	if (receipts.length) return receipts.some((r) => acting.has(r.tool));
	// Without receipts (an older answer): the job's own capability.
	return acting.has(stepTool(j)) && !!jobOutput(j);
}

// ---------- named steps ----------

export type StepState = 'done' | 'now' | 'next';
export type NamedStep = { name: string; state: StepState; detail?: string };

const s = (key: string) => tOr('pa.step.' + key, key);

/** The name of one step of a workflow, by capability, with a fallback
 * per group of capabilities. */
export function stepName(tool: string, caps: Capability[] = []): string {
	const own = tOr('pa.step.cap.' + tool, '');
	if (own) return own;
	const group = tool.split('.')[0];
	const kind = /(\.search|\.read|\.inbox|\.free|\.watch)$/.test(tool)
		? 'read'
		: caps.find((c) => c.id === tool)?.change
			? 'change'
			: 'do';
	return tOr('pa.step.group.' + group + '.' + kind, '') || tOr('pa.step.group.' + kind, kind);
}

// The stages of a tool inside an answer; the last one is "Auswerten".
const inside: Record<string, string[]> = {
	speedtest: ['server', 'download', 'upload', 'evaluate'],
	ping: ['resolve', 'pings', 'evaluate'],
	storage_overview: ['volumes', 'disks', 'evaluate'],
	disk_tests: ['volumes', 'disks', 'evaluate'],
	file_read: ['open', 'read', 'evaluate'],
	document_read: ['open', 'read', 'evaluate'],
	files_search: ['search', 'evaluate'],
	files_list: ['search', 'evaluate'],
	web_search: ['webSearch', 'evaluate'],
	web_read: ['webRead', 'evaluate'],
	weather: ['weather', 'evaluate'],
	football: ['football', 'evaluate'],
	calendar_search: ['calendarRead', 'evaluate'],
	calendar_free: ['calendarRead', 'evaluate'],
	mail_search: ['mailRead', 'evaluate'],
	mail_read: ['mailRead', 'evaluate'],
	mail_list: ['mailRead', 'evaluate'],
	docker_list: ['containers', 'evaluate'],
	system_status: ['system', 'evaluate'],
};
const speedStage: Record<string, number> = { latency: 0, download: 1, upload: 2, done: 3 };

function detailOf(tool: string, detail = ''): string {
	if (tool === 'speedtest') return detail === 'own' ? s('own') : 'Cloudflare';
	return detail;
}

/**
 * The named path of a job. Empty when there is nothing to name (a plain
 * answer in one step): the job shows its figure and word only.
 */
export function namedSteps(j: Job, caps: Capability[] = []): NamedStep[] {
	const terminal = ['done', 'failed', 'canceled'].includes(j.status);
	const a = j.activity;
	if (a?.tool && inside[a.tool] && !terminal) {
		const names = inside[a.tool];
		let now = 0;
		if (a.stage === 'done') now = names.length - 1;
		else if (a.tool === 'speedtest') now = speedStage[a.stage ?? ''] ?? 0;
		else if (names.length > 2) now = 1;
		return names.map((n, i) => ({
			name: s(n),
			state: i < now ? 'done' : i === now ? 'now' : 'next',
			detail: i === now ? detailOf(a.tool, a.detail) || undefined : undefined,
		}));
	}
	const tools = j.steps?.length
		? j.steps
		: j.totalSteps && j.totalSteps > 1
			? Array.from({ length: j.totalSteps }, (_, i) =>
					i < (j.receipts?.length ?? 0)
						? j.receipts![i].tool
						: i === (j.completedSteps ?? 0)
							? stepTool(j)
							: '',
				)
			: [];
	const done = j.status === 'done' ? tools.length : Math.min(tools.length, j.completedSteps ?? 0);
	const out: NamedStep[] = [];
	if (tools.length > 1) {
		tools.forEach((tool, i) => {
			const state: StepState = i < done ? 'done' : i === done && !terminal ? 'now' : 'next';
			if (state === 'now' && j.status === 'waiting')
				out.push({ name: s('approval'), state: 'now' });
			const waits = state === 'now' && j.status === 'waiting';
			out.push({
				name: tool ? stepName(tool, caps) : s('more'),
				state: waits ? 'next' : state,
				detail: state === 'now' && !waits ? detailFor(j) : undefined,
			});
		});
		return out;
	}
	// One step of a capability with an effect: draft, approval, act.
	const tool = stepTool(j);
	const cap = caps.find((c) => c.id === tool);
	if (!cap?.change || j.status === 'failed' || j.status === 'canceled') return [];
	const names = [
		tOr('pa.step.draft.' + tool, '') || s('draft'),
		s('approval'),
		tOr('pa.step.act.' + tool, '') || s('act'),
	];
	const now =
		j.status === 'done' ? 3 : j.status === 'waiting' ? 1 : j.phase === 'executing' ? 2 : 0;
	return names.map((name, i) => ({ name, state: i < now ? 'done' : i === now ? 'now' : 'next' }));
}

function detailFor(j: Job): string | undefined {
	const src = j.request.sources?.[0];
	return src ? src.label || undefined : undefined;
}
