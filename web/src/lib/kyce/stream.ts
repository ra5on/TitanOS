// 1.94: GET /kyce/events – what the account's runs do while Kyce is open
// (docs/KYCE.md "Zustand und Strom"). Read with fetch like the stream of
// T-Mail (same cookies and paths as every request). A lost stream is opened
// again after a growing pause (1 s … 30 s); after a gap the page reads the
// chats anew (`resync`), because events of the gap are gone.
import { apiFetch } from '../api.ts';
import type { Run, Step } from './types.ts';

export type KyceEvent =
	| { type: 'ready'; running: Run[] }
	| { type: 'run'; chat: string; run: string; message: string; kind: string }
	| { type: 'round'; chat: string; run: string }
	| { type: 'delta'; chat: string; run: string; content: string; thinking: string }
	| { type: 'step' | 'result'; chat: string; run: string; step: Step; index: number }
	| { type: 'approval'; chat: string; run: string; step: Step }
	| { type: 'done'; chat: string; run: string; message: string; status: string; error: string }
	| { type: 'resync' };

const str = (v: unknown) => (typeof v === 'string' ? v : '');

function step(v: unknown): Step | null {
	if (!v || typeof v !== 'object') return null;
	const s = v as Record<string, unknown>;
	if (!str(s.name)) return null;
	return {
		name: str(s.name),
		args: s.args,
		state: str(s.state) || 'running',
		...(str(s.result) ? { result: str(s.result) } : {}),
		...(str(s.summary) ? { summary: str(s.summary) } : {}),
		...(str(s.approval) ? { approval: str(s.approval) } : {}),
		...(s.foreign === true ? { foreign: true } : {}),
	};
}

function run(v: unknown): Run | null {
	if (!v || typeof v !== 'object') return null;
	const r = v as Record<string, unknown>;
	if (!str(r.run) || !str(r.chat)) return null;
	return {
		run: str(r.run),
		chat: str(r.chat),
		kind: str(r.kind),
		started: str(r.started),
		content: str(r.content),
		thinking: str(r.thinking),
		steps: Array.isArray(r.steps) ? r.steps.map(step).filter((s): s is Step => !!s) : [],
		foreign: r.foreign === true,
	};
}

/** One block of the stream ("event: …", "data: …"); null for keep-alives and unknown events. */
export function parseKyceBlock(block: string): KyceEvent | null {
	let type = 'message';
	const data: string[] = [];
	for (const line of block.split(/\r?\n/)) {
		if (!line || line.startsWith(':')) continue;
		const at = line.indexOf(':');
		const field = at < 0 ? line : line.slice(0, at);
		const value = at < 0 ? '' : line.slice(at + 1).replace(/^ /, '');
		if (field === 'event') type = value;
		else if (field === 'data') data.push(value);
	}
	if (!data.length) return null;
	let raw: Record<string, unknown>;
	try {
		raw = JSON.parse(data.join('\n'));
	} catch {
		return null;
	}
	if (!raw || typeof raw !== 'object') return null;
	if (type === 'resync') return { type };
	if (type === 'ready') {
		const list = Array.isArray(raw.running) ? raw.running : [];
		return { type, running: list.map(run).filter((r): r is Run => !!r) };
	}
	const chat = str(raw.chat),
		runId = str(raw.run);
	if (!chat || !runId) return null;
	// titand leaves out empty strings and the index 0 (omitempty).
	const index =
		Number.isInteger(raw.index) && (raw.index as number) >= 0 ? (raw.index as number) : 0;
	switch (type) {
		case 'run':
			return { type, chat, run: runId, message: str(raw.message), kind: str(raw.kind) || 'chat' };
		case 'round':
			return { type, chat, run: runId };
		case 'delta':
			return {
				type,
				chat,
				run: runId,
				content: str(raw.content),
				thinking: str(raw.thinking),
			};
		case 'step':
		case 'result':
		case 'approval': {
			const s = step(raw.step);
			if (!s) return null;
			if (type === 'approval') return { type, chat, run: runId, step: s };
			return { type, chat, run: runId, step: s, index };
		}
		case 'done':
			return {
				type,
				chat,
				run: runId,
				message: str(raw.message),
				status: str(raw.status) || 'done',
				error: str(raw.error),
			};
	}
	return null;
}

/** Splits what arrived into whole blocks; the rest waits for more. */
export function splitBlocks(buffer: string): { blocks: string[]; rest: string } {
	const blocks: string[] = [];
	let cut: number;
	while ((cut = buffer.search(/\r?\n\r?\n/)) >= 0) {
		blocks.push(buffer.slice(0, cut));
		buffer = buffer.slice(cut).replace(/^\r?\n\r?\n/, '');
	}
	return { blocks, rest: buffer };
}

/** The pause before the n-th attempt in a row (0 = the first after a loss). */
export function pauseFor(attempt: number): number {
	return Math.min(30_000, 1000 * 2 ** attempt);
}

/** `down`: the stream has been gone for a while (the page says so). */
export type StreamState = { connected: boolean; down: boolean };

/** Follows the stream until the returned function is called. */
export function watchKyce(
	onEvent: (e: KyceEvent) => void,
	state: StreamState = { connected: false, down: false },
): () => void {
	let stopped = false;
	let controller: AbortController | null = null;
	let timer: ReturnType<typeof setTimeout> | undefined;
	let downTimer: ReturnType<typeof setTimeout> | undefined;
	let attempt = 0;
	let hadGap = false;

	function markDown() {
		state.connected = false;
		downTimer ??= setTimeout(() => (state.down = true), 8000);
	}
	function markUp() {
		clearTimeout(downTimer);
		downTimer = undefined;
		state.connected = true;
		state.down = false;
	}

	async function connect() {
		if (stopped || document.visibilityState === 'hidden') return;
		controller = new AbortController();
		const own = controller;
		try {
			const res = await apiFetch('/kyce/events', {
				signal: own.signal,
				headers: { Accept: 'text/event-stream' },
			});
			if (!res.ok || !res.body) throw new Error('no stream');
			markUp();
			if (hadGap) onEvent({ type: 'resync' });
			hadGap = false;
			const opened = Date.now();
			const reader = res.body.pipeThrough(new TextDecoderStream()).getReader();
			let buffer = '';
			for (;;) {
				const { value, done } = await reader.read();
				if (done) break;
				const parts = splitBlocks(buffer + value);
				buffer = parts.rest;
				for (const block of parts.blocks) {
					const e = parseKyceBlock(block);
					if (e) {
						attempt = 0;
						onEvent(e);
					}
				}
			}
			if (Date.now() - opened > 10_000) attempt = 0;
		} catch {
			// Lost, refused or stopped: tried again below unless stopped.
		}
		if (stopped || own.signal.aborted) return;
		hadGap = true;
		markDown();
		timer = setTimeout(() => void connect(), pauseFor(attempt++));
	}

	function visibility() {
		if (document.visibilityState === 'hidden') {
			clearTimeout(timer);
			controller?.abort();
			state.connected = false;
			hadGap = true;
		} else if (!state.connected) {
			clearTimeout(timer);
			attempt = 0;
			void connect();
		}
	}

	document.addEventListener('visibilitychange', visibility);
	void connect();
	return () => {
		stopped = true;
		clearTimeout(timer);
		clearTimeout(downTimer);
		controller?.abort();
		state.connected = false;
		state.down = false;
		document.removeEventListener('visibilitychange', visibility);
	};
}
