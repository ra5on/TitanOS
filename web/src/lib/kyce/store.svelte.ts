// 1.94: the state of the Kyce window – the account's Kyce (ready, stopped,
// model), the chat list, the open chat and the runs that go on – and what
// the window does with it. One stream per page (watchKyce) keeps it live;
// after a gap everything is read anew.
import { api } from '../api.ts';
import { apiErrorText } from '../i18n/index.svelte.ts';
import { applyEvent, liveFrom, runEnded, uniqueChats, type LiveRun } from './logic.ts';
import { watchKyce, type KyceEvent, type StreamState } from './stream.ts';
import type { Chat, ChatInfo, KyceState } from './types.ts';

export const kyce = $state({
	state: null as KyceState | null,
	stateError: '',
	chats: null as ChatInfo[] | null,
	listError: '',
	/** The open chat (null while it loads or none is open). */
	chat: null as Chat | null,
	chatId: '',
	chatError: '',
	/** Runs going on, by chat. */
	live: {} as Record<string, LiveRun>,
	stream: { connected: false, down: false } as StreamState,
});

const path = (id: string) => '/kyce/chats/' + encodeURIComponent(id);

export async function loadState(): Promise<void> {
	try {
		kyce.state = await api.get<KyceState>('/kyce/state');
		kyce.stateError = '';
	} catch (e) {
		kyce.stateError = apiErrorText(e);
	}
}

export async function loadChats(): Promise<void> {
	try {
		const v = await api.get<{ chats?: ChatInfo[] }>('/kyce/chats');
		kyce.chats = uniqueChats(v?.chats ?? []);
		kyce.listError = '';
	} catch (e) {
		kyce.listError = apiErrorText(e);
		kyce.chats ??= [];
	}
}

let chatToken = 0;
/** Opens a chat ('' closes it); reads it from titand. */
export async function openChat(id: string): Promise<void> {
	const token = ++chatToken;
	if (id !== kyce.chatId) kyce.chat = null;
	kyce.chatId = id;
	kyce.chatError = '';
	if (!id) return;
	try {
		const c = await api.get<Chat>(path(id));
		if (token !== chatToken) return;
		kyce.chat = c;
		// A run that goes on: its state so far (the stream brings the rest).
		if (c.live?.run) {
			const had = kyce.live[id];
			if (!had || had.run !== c.live.run) kyce.live[id] = liveFrom({ ...c.live, chat: id });
		} else if (kyce.live[id] && runEnded(c, kyce.live[id])) {
			// The run ended before its start was known here (a quick failure:
			// `done` came before the answer to the POST); titand's chat is right.
			delete kyce.live[id];
		}
	} catch (e) {
		if (token !== chatToken) return;
		kyce.chat = null;
		kyce.chatError = apiErrorText(e);
	}
}

/**
 * Sends a question: into the open chat, or a new chat (of the project, if
 * one is given). Returns the chat's id.
 */
export async function send(text: string, chatId: string, project = ''): Promise<string> {
	const reply = chatId
		? await api.post<{ chat: string; run: string; message: string }>(path(chatId) + '/messages', {
				text,
			})
		: await api.post<{ chat: string; run: string; message: string }>('/kyce/chats', {
				text,
				...(project ? { project } : {}),
			});
	const id = reply?.chat || chatId;
	if (id && reply?.run)
		applyEvent(kyce.live, {
			type: 'run',
			chat: id,
			run: reply.run,
			message: reply.message ?? '',
			kind: 'chat',
		});
	void loadChats();
	if (id && id === kyce.chatId) await openChat(id);
	return id;
}

export async function stopChat(id: string): Promise<void> {
	await api.post(path(id) + '/stop', {});
}

export async function renameChat(id: string, title: string): Promise<void> {
	await api.patch(path(id), { title });
	await loadChats();
	if (kyce.chatId === id) await openChat(id);
}

export async function pinChat(id: string, pinned: boolean): Promise<void> {
	await api.patch(path(id), { pinned });
	await loadChats();
}

export async function deleteChat(id: string): Promise<void> {
	await api.delete(path(id));
	kyce.chats = (kyce.chats ?? []).filter((c) => c.id !== id);
	if (kyce.chatId === id) {
		kyce.chat = null;
		kyce.chatId = '';
	}
}

export async function setStopped(stopped: boolean): Promise<void> {
	await api.put('/kyce/stop', { stopped });
	await loadState();
}

/** What an event of the stream changes. */
export function handleEvent(e: KyceEvent): void {
	const follow = applyEvent(kyce.live, e);
	if (e.type === 'ready' && kyce.chats)
		kyce.chats = kyce.chats.map((c) => ({ ...c, running: !!kyce.live[c.id] }));
	if (follow.all) {
		void loadState();
		void loadChats();
		if (kyce.chatId) void openChat(kyce.chatId);
		return;
	}
	if (follow.list) {
		const known = kyce.chats?.some((c) => 'chat' in e && c.id === e.chat);
		if (e.type === 'run' && known && kyce.chats)
			kyce.chats = kyce.chats.map((c) => (c.id === e.chat ? { ...c, running: true } : c));
		else if (e.type !== 'ready' && e.type !== 'done') void loadChats();
	}
	if (follow.chat && follow.chat === kyce.chatId) {
		// A run began (the question is in the chat now) or ended (the answer is).
		const has =
			e.type === 'run' && kyce.chat?.messages?.some((m) => m.id === e.message && e.message);
		if (!has) void openChat(follow.chat);
	}
	if (e.type === 'done') {
		if (kyce.chats)
			kyce.chats = kyce.chats.map((c) => (c.id === e.chat ? { ...c, running: false } : c));
		void loadChats();
	}
}

/** Starts the stream and the first reads; the returned function ends them. */
export function startKyce(): () => void {
	void loadState();
	void loadChats();
	return watchKyce(handleEvent, kyce.stream);
}
