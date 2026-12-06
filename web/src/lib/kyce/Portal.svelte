<script lang="ts">
	import { onMount } from 'svelte';
	import { api, ApiError } from '#lib/api.ts';
	import { apiErrorText, i18n } from '#lib/i18n/index.svelte.ts';
	import { nasRead } from './nas.ts';
	import Devices from './Devices.svelte';

	import { createJob, changeJob, requestId, type State } from '../personal-agent/api.ts';
	import {
		targetsPhone,
		phonePrompt,
		type Args,
		type Call,
		type Peer,
		type Phone,
		type Reply,
		type Turn,
	} from './records.ts';
	let {
		snapshot,
		advanced = $bindable(),
		tools,
		refresh,
		model,
		deviceOnly = false,
	}: {
		snapshot: State;
		advanced: boolean;
		tools: (a: Args) => void;
		refresh: () => void;
		model: string;
		deviceOnly?: boolean;
	} = $props();
	let frame = $state<HTMLIFrameElement>(),
		devices = $state<Phone[]>([]),
		selected = $state(''),
		peer = $state<Peer>(),
		notice = $state(''),
		panel = $state(''),
		deadline = $state(''),
		hold = $state(false),
		extra = $state<string[]>([]);
	let turns: Turn[] = [],
		digest = '',
		thread = '',
		nonce = '',
		previous = '',
		busy = false,
		submitted = false,
		ticks = 0;
	let look: Peer['state'] | undefined;
	let phoneThread = '';
	const localApp = location.hostname === 'agent.invalid';
	const standalone = location.hostname === 'kyce-nas.invalid';
	const de = $derived(i18n.locale === 'de');
	const tr = (g: string, e: string) => (de ? g : e);
	const online = $derived(devices.find((d) => d.id === selected)?.online);
	const path = (id: string) => '/kyce/queue/' + encodeURIComponent(id);
	const post = (v: Args) =>
		frame?.contentWindow?.postMessage({ kyce: true, ...v }, location.origin);
	const error = (e: unknown) =>
		e instanceof ApiError ? apiErrorText(e) : String(e instanceof Error ? e.message : e);
	async function load() {
		if (busy || document.hidden) return;
		busy = true;
		try {
			if (!standalone) devices = await api.get<Phone[]>('/kyce/devices');
			if (selected) {
				const id = selected,
					now = await api.post<Peer>(path(id), {});
				if (id === selected) peer = now;
			} else if (devices.length || standalone) {
				const chats = await api.post<{ digest: string; turns?: Turn[] }>('/kyce/chats', {
					known: digest,
				});
				digest = chats.digest;
				if (chats.turns) turns = chats.turns;
				if (devices.length === 1) {
					look = (await api.post<Peer>(path(devices[0].id), {}).catch(() => undefined))?.state;
				} else look = undefined;
			} else {
				turns = [];
				look = undefined;
				digest = '';
			}
		} catch (e) {
			if (selected) {
				notice = error(e);
				peer = undefined;
			}
		} finally {
			busy = false;
		}
	}
	async function choose(id: string, destination = '') {
		panel = '';
		advanced = false;
		notice = '';
		peer = undefined;
		extra = [];
		selected = id;
		phoneThread = destination;
		if (id) {
			try {
				const p = await api.post<Peer>(path(id), {});
				if (selected === id) peer = p;
			} catch {
				notice = tr(
					'Bitte in Kyce auf diesem Handy unter Verbindungen den Fernzugriff einschalten.',
					'Enable remote access in Kyce on this phone.',
				);
			}
		} else await load();
	}
	async function queue(id: string, method: string, args: Args, token = requestId()) {
		const p = await api.post<Peer>(path(id), {});
		if (!p.caps[method === 'prefs' ? 'rules' : 'write'])
			throw Error('Diese Funktion ist am Handy gesperrt.');
		const payload = { ...args };
		if (method === 'submit' && !p.state.agents.some((a) => a.id === payload.owner))
			payload.owner = p.state.prefs.current || p.state.agents[0].id;
		const expires = method === 'submit' && deadline ? Date.parse(deadline) : 0;
		const now = await api.post<Peer>(path(id), {
			grant: p.grant,
			hold: method === 'submit' && hold,
			method,
			args: payload,
			id: token,
			expires,
		});
		if (id === selected) peer = now;
		panel = 'queue';
		notice = '';
		return token;
	}
	async function sendPhones(ids: string[], a: Args) {
		if (
			ids.length > 1 &&
			!confirm(
				'Auf jedem dieser Geräte separat ausführen? Nachrichten können von mehreren Konten versendet werden.\n' +
					ids.map((id) => devices.find((d) => d.id === id)?.name).join(', ') +
					'\n' +
					a.question,
			)
		)
			throw Error('Abgebrochen.');
		const signature = JSON.stringify([ids, a]);
		if (!nonce || signature !== previous) {
			nonce = requestId();
			previous = signature;
		}
		const token = nonce;
		for (const id of ids) await queue(id, 'submit', a, token);
		nonce = '';
		deadline = '';
		hold = false;
		return token;
	}
	async function mobile(id: string, method: string, a: Args) {
		if (!peer) throw Error('Handy noch nicht eingerichtet.');
		if (method === 'thread' && phoneThread) {
			const t = phoneThread;
			phoneThread = '';
			return a.value ?? t;
		}
		if (method === 'submit') return sendPhones([id, ...extra], a);
		if (method === 'approve' || method === 'prefs') {
			const token = await queue(id, method, a);
			if (method === 'prefs') {
				for (let i = 0; i < 12 && online && selected === id; i++) {
					await new Promise((r) => setTimeout(r, 650));
					const now = await api.post<Peer>(path(id), {});
					if (id !== selected) break;
					peer = now;
					const r = now.receipts?.find((x) => x.id === token);
					if (r?.error) throw Error(r.error);
					if (r) return r.value;
				}
				throw Error('Wartet auf das Handy. Die bestätigte Fassung steht unter Abgleich.');
			}
			return true;
		}
		if (!online) {
			if (method === 'state') return peer.state;
			if (method === 'capabilities') return peer.caps;
			if (method === 'thread') return a.value ?? requestId();
			if (['threads', 'jobs', 'conversation', 'waiting'].includes(method)) return [];
			if (method === 'nudge') return null;
			throw Error('Dafür muss das Handy erreichbar sein.');
		}
		const reply = await api.post<Reply>('/kyce/devices/' + encodeURIComponent(id), {
			method,
			args: a,
		});
		if (reply.error) throw Error(reply.error);
		return reply.value;
	}
	async function nas(method: string, a: Args) {
		switch (method) {
			case 'thread':
				thread = String(a.value ?? thread);
				return thread;
			case 'submit': {
				if (submitted) throw Error('Der Auftrag wird bereits übergeben.');
				submitted = true;
				try {
					const q = String(a.question);
					if (targetsPhone(q) && !standalone && devices.length) {
						if (devices.length !== 1) throw Error('Bitte oben das gewünschte Handy auswählen.');
						const id = devices[0].id;
						const destination = thread || requestId();
						const token = await sendPhones([id], {
							question: phonePrompt(q),
							thread: destination,
						});
						await choose(id, destination);
						panel = 'queue';
						return token;
					}
					const chatId =
						snapshot.chats.some((c) => c.id === thread) || turns.some((t) => t.thread === thread)
							? thread
							: undefined;
					const key = JSON.stringify([thread, q]);
					if (!nonce || previous !== key) {
						nonce = requestId();
						previous = key;
					}
					const job = await createJob({ requestId: nonce, prompt: q, chatId, tool: 'chat.ask' });
					nonce = '';
					thread = job.request.chatId || '';
					refresh();
					return job.id;
				} finally {
					submitted = false;
				}
			}
			case 'cancel':
				await changeJob(String(a.id), 'cancel');
				refresh();
				return true;
			case 'tools':
				advanced = true;
				tools(a);
				return true;
			case 'nudge':
				return null;
			case 'projects':
				return [];
			case 'prefs':
				return true;
		}
		return nasRead(method, a, snapshot, turns, look, model);
	}
	onMount(() => {
		const receive = async (e: MessageEvent) => {
			if (
				e.source !== frame?.contentWindow ||
				e.origin !== location.origin ||
				!e.data?.kyce ||
				!Number.isSafeInteger(e.data.n)
			)
				return;
			const source = frame?.contentWindow,
				target = selected;
			const { n, method, args } = e.data;
			try {
				const value = target ? await mobile(target, method, args) : await nas(method, args);
				if (source === frame?.contentWindow && selected === target)
					post({
						n,
						value: JSON.parse(JSON.stringify(value ?? null)),
						thread: !target && method === 'submit' ? thread : undefined,
					});
			} catch (e) {
				if (source === frame?.contentWindow) post({ n, error: error(e) });
			}
		};
		window.addEventListener('message', receive);
		void load();
		const timer = setInterval(() => {
			if (document.hidden) return;
			ticks++;
			if (ticks % 3 === 0 || peer?.pending?.length) void load();
			if (!advanced && (!selected || online)) post({ tick: true, state: ticks % 4 === 0 });
		}, 2500);
		return () => {
			clearInterval(timer);
			window.removeEventListener('message', receive);
		};
	});
	async function withdraw(c: Call, method = 'withdraw') {
		try {
			peer = await api.post<Peer>(path(selected), { method, id: c.id });
		} catch (e) {
			notice = error(e);
		}
	}
	async function retry(c: Call) {
		try {
			await queue(selected, 'prefs', { ...c.args, _rev: peer?.state.prefs._rev || '' });
		} catch (e) {
			notice = error(e);
		}
	}
</script>

<Devices
	{snapshot}
	{devices}
	{peer}
	{online}
	{selected}
	{notice}
	{choose}
	{load}
	{retry}
	{withdraw}
	{refresh}
	{post}
	{tr}
	{localApp}
	{standalone}
	bind:advanced
	bind:panel
	bind:deadline
	bind:extra
	bind:hold
/>
{#if !deviceOnly && (!selected || peer)}
	{#key selected}
		<iframe
			class="kyframe"
			hidden={advanced}
			title="Kyce"
			bind:this={frame}
			src={'/kyce/index.html#' + (selected ? 'phone' : 'nas')}
		></iframe>
	{/key}
{/if}

<style>
	.kyframe {
		flex: 1;
		min-height: 0;
		width: 100%;
		border: 0;
		background: var(--bg);
	}
	.kyframe[hidden] {
		display: none;
	}
</style>
