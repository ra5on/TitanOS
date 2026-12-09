// 1.95: the chat of a Kyce field while it is open. The field reads its chat
// from titand (GET /kyce/chats/{id}, with `live` while a run goes on) and
// reads again while Kyce works – no stream of its own: a window of the
// desktop is a document of its own, and the account has at most six
// streams (docs/KYCE.md), which the Kyce window needs.
import { api } from '../api.ts';
import { apiErrorText } from '../i18n/index.svelte.ts';
import { liveFrom, turns, type Turn } from '../kyce/logic.ts';
import type { Chat } from '../kyce/types.ts';
import { runHelper, type Started } from './helpers.ts';
import type { KyceItem } from './open.ts';

/** How long to wait before the next read: quick at first, then calmer. */
export function pollDelay(round: number): number {
	return round < 20 ? 800 : round < 60 ? 1500 : 3000;
}

/** Whether a chat as read still has a run going on. */
export function chatRunning(c: Chat | null | undefined): boolean {
	if (!c) return false;
	if (c.live?.run) return true;
	const last = [...(c.messages ?? [])].reverse().find((m) => m.role === 'assistant');
	return last?.status === 'running';
}

export class HelperRun {
	chatId = $state('');
	chat = $state<Chat | null>(null);
	error = $state('');
	starting = $state(false);
	/** The run started here and not read yet as ended. */
	pending = $state(false);
	#timer: ReturnType<typeof setTimeout> | undefined;
	#round = 0;
	#gone = false;
	#token = 0;
	#onended: (() => void) | undefined;

	constructor(onended?: () => void) {
		this.#onended = onended;
	}

	readonly running = $derived(this.pending || chatRunning(this.chat));
	readonly turns = $derived<Turn[]>(
		turns(
			this.chat?.messages,
			this.chat?.live?.run ? liveFrom({ ...this.chat.live, chat: this.chatId }) : undefined,
		),
	);

	/** Starts a task; into the field's chat when there is one. */
	async start(
		id: string,
		body: { items: KyceItem[]; text?: string; quote?: string; lang?: string },
	): Promise<boolean> {
		if (this.starting || this.running) return false;
		this.starting = true;
		this.error = '';
		try {
			const s: Started = await runHelper(id, {
				...body,
				...(this.chatId ? { chat: this.chatId } : {}),
			});
			this.#follow(s.chat);
			return true;
		} catch (e) {
			this.error = apiErrorText(e);
			return false;
		} finally {
			this.starting = false;
		}
	}

	/** A question of the person into the field's chat. */
	async ask(text: string): Promise<boolean> {
		if (!this.chatId) return false;
		if (this.starting || this.running) return false;
		this.starting = true;
		this.error = '';
		try {
			await api.post('/kyce/chats/' + encodeURIComponent(this.chatId) + '/messages', { text });
			this.#follow(this.chatId);
			return true;
		} catch (e) {
			this.error = apiErrorText(e);
			return false;
		} finally {
			this.starting = false;
		}
	}

	async stop(): Promise<void> {
		if (!this.chatId) return;
		try {
			await api.post('/kyce/chats/' + encodeURIComponent(this.chatId) + '/stop', {});
		} catch (e) {
			this.error = apiErrorText(e);
		}
		void this.#read(this.#token);
	}

	/** Forgets the chat (another thing selected): the next task starts a new one. */
	reset(): void {
		this.#token++;
		clearTimeout(this.#timer);
		this.chatId = '';
		this.chat = null;
		this.pending = false;
		this.error = '';
	}

	destroy(): void {
		this.#gone = true;
		this.reset();
	}

	#follow(chat: string) {
		if (chat !== this.chatId) this.chat = null;
		this.chatId = chat;
		this.pending = true;
		this.#round = 0;
		clearTimeout(this.#timer);
		void this.#read(++this.#token);
	}

	async #read(token: number) {
		if (this.#gone || token !== this.#token || !this.chatId) return;
		try {
			const c = await api.get<Chat>('/kyce/chats/' + encodeURIComponent(this.chatId));
			if (this.#gone || token !== this.#token) return;
			this.chat = c;
			if (chatRunning(c)) {
				this.pending = false;
				this.#timer = setTimeout(() => void this.#read(token), pollDelay(this.#round++));
				return;
			}
			const wasRunning = this.pending || this.#round > 0;
			this.pending = false;
			if (wasRunning) this.#onended?.();
		} catch (e) {
			if (this.#gone || token !== this.#token) return;
			this.error = apiErrorText(e);
			this.pending = false;
		}
	}
}
