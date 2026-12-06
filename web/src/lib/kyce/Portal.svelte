<script lang="ts">
	// 1.88: one Kyce. With a paired phone the window shows the phone's Kyce
	// (agents, figure, settings, contact rules) with every conversation of
	// TitanOS and the phone together; there is nothing to choose. A job goes
	// where it can be done: NAS tools on TitanOS, phone actions and messenger
	// conversations to the phone (queued while it is offline).
	import { onMount } from 'svelte';
	import { api, ApiError } from '#lib/api.ts';
	import { apiErrorText, i18n } from '#lib/i18n/index.svelte.ts';
	import { nasRead } from './nas.ts';
	import Devices from './Devices.svelte';

	import { createJob, changeJob, requestId, type State } from '../personal-agent/api.ts';
	import {
		conversation,
		fromJob,
		phoneThread,
		pendingTurns,
		targetsPhone,
		phonePrompt,
		threads,
		type Args,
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
		peer = $state<Peer>(),
		notice = $state(''),
		panel = $state(''),
		ready = $state(false);
	let turns: Turn[] = [],
		digest = '',
		thread = '',
		nonce = '',
		previous = '',
		busy = false,
		submitted = false,
		ticks = 0;
	const localApp = location.hostname === 'agent.invalid';
	const standalone = location.hostname === 'kyce-nas.invalid';
	const de = $derived(i18n.locale === 'de');
	const tr = (g: string, e: string) => (de ? g : e);
	// The phone this account uses: the one online, else the first paired.
	const phone = $derived(devices.find((d) => d.online) ?? devices[0]);
	const online = $derived(!!phone?.online);
	const path = (id: string) => '/kyce/queue/' + encodeURIComponent(id);
	const post = (v: Args) =>
		frame?.contentWindow?.postMessage({ kyce: true, ...v }, location.origin);
	const error = (e: unknown) =>
		e instanceof ApiError ? apiErrorText(e) : String(e instanceof Error ? e.message : e);
	const agentId = () => String(peer?.state.prefs.current || peer?.state.agents[0]?.id || 'nas');
	async function load() {
		if (busy || document.hidden) return;
		busy = true;
		try {
			if (!standalone) devices = await api.get<Phone[]>('/kyce/devices');
			if (devices.length || standalone) {
				const chats = await api.post<{ digest: string; turns?: Turn[] }>('/kyce/chats', {
					known: digest,
				});
				digest = chats.digest;
				if (chats.turns) turns = chats.turns;
			} else {
				turns = [];
				digest = '';
			}
			const id = phone?.id;
			if (id) {
				const now = await api.post<Peer>(path(id), {}).catch(() => undefined);
				if (id === phone?.id) peer = now;
			} else peer = undefined;
		} catch (e) {
			notice = error(e);
		} finally {
			busy = false;
			ready = true;
		}
	}
	async function queue(id: string, method: string, args: Args, token = requestId()) {
		const p = await api.post<Peer>(path(id), {});
		if (!p.caps[method === 'prefs' ? 'rules' : 'write'])
			throw Error(
				tr(
					'Bitte Kyce auf dem Handy aktualisieren: Diese Version nimmt noch keine Aufträge von TitanOS an.',
					'Please update Kyce on the phone: this version does not accept jobs from TitanOS yet.',
				),
			);
		const payload = { ...args };
		if (method === 'submit' && !p.state.agents.some((a) => a.id === payload.owner))
			payload.owner = p.state.prefs.current || p.state.agents[0].id;
		const now = await api.post<Peer>(path(id), {
			grant: p.grant,
			method,
			args: payload,
			id: token,
		});
		if (id === phone?.id) peer = now;
		notice = '';
		return token;
	}
	// Live calls to the phone; while it is offline the last saved state answers.
	async function mobile(id: string, method: string, a: Args) {
		if (!peer) throw Error(tr('Handy noch nicht eingerichtet.', 'Phone not set up yet.'));
		if (method === 'approve' || method === 'prefs') {
			const token = await queue(id, method, a);
			if (method === 'prefs') {
				for (let i = 0; i < 12 && online && phone?.id === id; i++) {
					await new Promise((r) => setTimeout(r, 650));
					const now = await api.post<Peer>(path(id), {});
					peer = now;
					const r = now.receipts?.find((x) => x.id === token);
					if (r?.error) throw Error(r.error);
					if (r) return r.value;
				}
				// Saved on TitanOS: the phone takes it over as soon as it is back.
				Object.assign(peer.state.prefs, a);
				return { rev: peer.state.prefs._rev };
			}
			return true;
		}
		if (!online) {
			if (method === 'state') return peer.state;
			if (method === 'capabilities') return peer.caps;
			if (['jobs', 'waiting', 'projects', 'memories', 'docs', 'plans'].includes(method)) return [];
			if (method === 'nudge') return null;
			throw Error(
				tr(
					'Dafür muss das Handy erreichbar sein. Aufträge und Einstellungen werden übergeben, sobald es wieder online ist.',
					'The phone must be reachable for this. Jobs and settings are handed over once it is back online.',
				),
			);
		}
		const reply = await api.post<Reply>('/kyce/devices/' + encodeURIComponent(id), {
			method,
			args: a,
		});
		if (reply.error) throw Error(reply.error);
		return reply.value;
	}
	async function nasJob(q: string) {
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
	}
	async function submit(a: Args) {
		if (submitted) throw Error(tr('Der Auftrag wird bereits übergeben.', 'Already handing over.'));
		submitted = true;
		try {
			const q = String(a.question);
			const id = phone?.id;
			// A conversation of the phone (a messenger conversation included)
			// continues on the phone, as does anything for the phone itself.
			if (id && (phoneThread(turns, thread) || targetsPhone(q))) {
				const destination = thread || requestId();
				thread = destination;
				const key = JSON.stringify([destination, q]);
				if (!nonce || previous !== key) {
					nonce = requestId();
					previous = key;
				}
				const token = await queue(id, 'submit', {
					question: phoneThread(turns, destination) ? q : phonePrompt(q),
					thread: destination,
					owner: a.owner,
				});
				nonce = '';
				return token;
			}
			return await nasJob(q);
		} finally {
			submitted = false;
		}
	}
	const own = <T extends { owner?: string }>(list: T[]) =>
		list.map((x) => ({ ...x, owner: agentId() }));
	async function unified(id: string, method: string, a: Args) {
		const offset = Number(a.offset) || 0;
		switch (method) {
			case 'thread':
				thread = String(a.value ?? thread);
				return thread;
			case 'threads':
				return own(threads(snapshot, turns, String(a.query || ''), offset));
			case 'conversation': {
				const all = [
					...pendingTurns(peer, turns, online, tr),
					...conversation(snapshot, turns),
				].sort((x, y) => y.time - x.time || String(y.id).localeCompare(String(x.id)));
				return own(all.filter((j) => j.thread === a.thread).slice(offset, offset + 45));
			}
			case 'jobs': {
				const mine = own(snapshot.jobs.slice().reverse().map(fromJob));
				const there = online ? ((await mobile(id, method, a).catch(() => [])) as Args[]) : [];
				return [...mine, ...there].slice(offset, offset + 45);
			}
			case 'job': {
				const j = snapshot.jobs.find((j) => j.id === a.id);
				return j ? { ...fromJob(j), owner: agentId() } : mobile(id, method, a);
			}
			case 'cancel':
				if (snapshot.jobs.some((j) => j.id === a.id)) {
					await changeJob(String(a.id), 'cancel');
					refresh();
					return true;
				}
				return mobile(id, method, a);
			case 'approve':
				if (snapshot.jobs.some((j) => j.id === a.id)) {
					advanced = true;
					tools({ section: 'job', id: a.id });
					return true;
				}
				return mobile(id, method, a);
			case 'submit':
				return submit(a);
			case 'tools':
				advanced = true;
				tools(a);
				return true;
			case 'openNAS':
				return true;
		}
		return mobile(id, method, a);
	}
	async function nas(method: string, a: Args) {
		switch (method) {
			case 'thread':
				thread = String(a.value ?? thread);
				return thread;
			case 'submit':
				if (submitted) throw Error('Der Auftrag wird bereits übergeben.');
				submitted = true;
				try {
					return await nasJob(String(a.question));
				} finally {
					submitted = false;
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
		return nasRead(method, a, snapshot, turns, peer?.state, model);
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
				id = phone?.id;
			const { n, method, args } = e.data;
			try {
				const value = id && peer ? await unified(id, method, args) : await nas(method, args);
				if (source === frame?.contentWindow)
					post({
						n,
						value: JSON.parse(JSON.stringify(value ?? null)),
						thread: method === 'submit' ? thread : undefined,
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
			if (!advanced) post({ tick: true, state: ticks % 4 === 0 });
		}, 2500);
		return () => {
			clearInterval(timer);
			window.removeEventListener('message', receive);
		};
	});
	async function withdraw(c: { id: string }, method = 'withdraw') {
		if (!phone) return;
		try {
			peer = await api.post<Peer>(path(phone.id), { method, id: c.id });
		} catch (e) {
			notice = error(e);
		}
	}
	// The iframe starts again only when a phone is paired or the last one is gone.
	const mode = $derived(phone && peer ? 'phone' : 'nas');
</script>

<Devices
	{snapshot}
	{phone}
	{peer}
	{online}
	{notice}
	{load}
	{withdraw}
	{refresh}
	{tr}
	{localApp}
	{standalone}
	bind:advanced
	bind:panel
/>
{#if !deviceOnly && ready}
	{#key mode}
		<iframe
			class="kyframe"
			hidden={advanced}
			title="Kyce"
			bind:this={frame}
			src={'/kyce/index.html#' + mode}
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
