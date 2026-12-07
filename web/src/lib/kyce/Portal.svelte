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
	// 1.89 (owner: "Wenn ich auf TitanOS den Agent öffne, kann er gerade alles
	// aktualisieren"): opening Kyce or coming back to it wakes the phone and
	// fetches what changed there; quick polling only while something runs.
	let seen = '';
	async function load(wake = false) {
		if (busy || document.hidden) return;
		busy = true;
		try {
			if (!standalone) {
				const list = await api.get<Phone[]>('/kyce/devices');
				devices = Array.isArray(list) ? list : [];
			}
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
				const now = await api
					.post<Peer>(path(id), wake ? { refresh: true } : {})
					.catch(() => undefined);
				if (id === phone?.id) peer = now;
			} else peer = undefined;
		} catch (e) {
			notice = error(e);
		} finally {
			busy = false;
			ready = true;
		}
		// Something new arrived: the chat list and the open chat load again.
		const now = digest + '|' + (peer?.updated ?? '');
		if (now !== seen) {
			seen = now;
			if (!advanced) post({ tick: true, state: true, changed: true });
		}
	}
	let woken = 0;
	function wake() {
		if (document.hidden || Date.now() - woken < 4000) return;
		woken = Date.now();
		void load(true);
		// The phone answers the wake-up within seconds: fetch its upload too.
		for (const ms of [3000, 8000]) setTimeout(() => void load(), ms);
	}
	const running = () =>
		!!peer?.pending?.length ||
		submitted ||
		pendingTurns(peer, turns, online, tr).length > 0 ||
		snapshot.jobs.some((j) => j.status === 'planned' || j.status === 'running');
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
			if (id && (ofPhone(thread) || targetsPhone(q))) {
				const destination = thread || requestId();
				thread = destination;
				const key = JSON.stringify([destination, q]);
				if (!nonce || previous !== key) {
					nonce = requestId();
					previous = key;
				}
				const token = await queue(id, 'submit', {
					question: ofPhone(destination) ? q : phonePrompt(q),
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
			case 'threads': {
				const query = String(a.query || '');
				const here = own(
					threads(
						snapshot,
						turns,
						query,
						offset,
						Object.fromEntries(devices.map((d) => [d.id, d.name])),
					),
				);
				// 1.89 (gemeinsame Chatsuche): a search also asks the phone for
				// its chats TitanOS does not have (other agents, older ones).
				if (!query.trim() || !online || offset) return here;
				const there = (await Promise.race([
					mobile(id, 'threads', { query }),
					new Promise((r) => setTimeout(() => r([]), 4000)),
				]).catch(() => [])) as Args[];
				const known = new Set(here.map((t) => t.thread));
				const extra = (Array.isArray(there) ? there : [])
					.filter((t) => !known.has(String(t.thread)) && phoneOnly.add(String(t.thread)))
					.map((t) => ({ ...t, device: t.device || phone?.name }));
				return [...here, ...extra].slice(0, 60);
			}
			case 'conversation': {
				const all = [
					...pendingTurns(peer, turns, online, tr),
					...conversation(snapshot, turns),
				].sort((x, y) => y.time - x.time || String(y.id).localeCompare(String(x.id)));
				const mine = own(all.filter((j) => j.thread === a.thread).slice(offset, offset + 45));
				// 1.89 (Handy-Freigaben in TitanOS): a conversation of the phone
				// comes live from the phone while it is reachable, with its
				// approval cards; decided here, sent there.
				const live = await phoneConversation(id, String(a.thread), offset, String(a.owner || ''));
				// Its mirrored copies give way to the live rows; what still waits for the phone stays.
				return live
					? [...mine.filter((j) => !('mirror' in j) || String(j.id).startsWith('queued-')), ...live]
					: mine;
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
				if (snapshot.jobs.some((j) => j.id === a.id)) return approveNAS(a);
				return mobile(id, method, a);
			case 'submit':
				return submit(a);
			case 'tools':
				return openTools(a);
			case 'openNAS':
				return true;
		}
		return mobile(id, method, a);
	}
	function openLink(url: string) {
		if (url.startsWith('geo:')) {
			const q = decodeURIComponent(url.replace(/^geo:[^?]*\??(q=)?/, ''));
			url = 'https://www.openstreetmap.org/search?query=' + encodeURIComponent(q || url.slice(4));
		}
		if (!/^https:\/\/[^\s]+$/.test(url)) throw Error('Dieser Link lässt sich nicht öffnen.');
		window.open(url, '_blank', 'noopener');
		return true;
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
			case 'approve':
				return approveNAS(a);
			case 'tools':
				return openTools(a);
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
				// Links open here in TitanOS, never on the phone.
				const value =
					method === 'browser' || method === 'geo'
						? openLink(String(args?.url ?? ''))
						: id && peer
							? await unified(id, method, args)
							: await nas(method, args);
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
		wake();
		const back = () => wake();
		document.addEventListener('visibilitychange', back);
		window.addEventListener('focus', back);
		const timer = setInterval(() => {
			if (document.hidden) return;
			ticks++;
			// Something runs here or on the phone: follow it closely. Otherwise
			// only a rare check, in case the phone changed something meanwhile.
			const busyNow = running();
			if (busyNow || ticks % 24 === 0) void load();
			if (busyNow && !advanced) post({ tick: true, state: ticks % 4 === 0 });
		}, 2500);
		return () => {
			clearInterval(timer);
			window.removeEventListener('message', receive);
			document.removeEventListener('visibilitychange', back);
			window.removeEventListener('focus', back);
		};
	});
	// Threads only the phone has (found by a search): they continue there.
	const phoneOnly = new Set<string>();
	const ofPhone = (t: string) => phoneThread(turns, t) || phoneOnly.has(t);
	let liveCache: { key: string; at: number; value?: Args[] } = { key: '', at: 0 };
	async function phoneConversation(id: string, thread: string, offset: number, who: string) {
		if (!online || !thread || !ofPhone(thread)) return undefined;
		const owner = peer?.state.agents.some((x) => x.id === who) ? who : agentId();
		const key = [id, owner, thread, offset, peer?.updated].join('|');
		if (liveCache.key === key && Date.now() - liveCache.at < 5000) return liveCache.value;
		const value = await Promise.race([
			mobile(id, 'conversation', { owner, thread, offset }) as Promise<Args[]>,
			new Promise<undefined>((r) => setTimeout(r, 4000)),
		]).catch(() => undefined);
		const rows =
			Array.isArray(value) && value.length
				? value.map((j) => ({ ...j, device: phone?.name }))
				: undefined;
		liveCache = { key, at: Date.now(), value: rows };
		return rows;
	}
	// 1.89: a NAS change decided in the chat card; an outdated card (the job
	// changed meanwhile) is refused instead of approving something else.
	async function approveNAS(a: Args) {
		const j = snapshot.jobs.find((x) => x.id === a.id);
		if (!j || j.status !== 'waiting' || (a.run && a.run !== j.updated))
			throw Error(
				tr('Der Auftrag hat sich inzwischen geändert.', 'The job has changed meanwhile.'),
			);
		if (a.yes) await changeJob(j.id, 'approve', j.token);
		else await changeJob(j.id, 'cancel');
		refresh();
		return true;
	}
	// 1.89: the former bar entries open from the Kyce settings.
	function openTools(a: Args) {
		const section = String(a.section || '');
		if (['storage', 'pair', 'queue'].includes(section)) {
			panel = section;
			return true;
		}
		advanced = true;
		panel = '';
		if (section !== 'advanced') tools(a);
		return true;
	}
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
			src={'/kyce/index.html' + (localApp || standalone ? '' : '?links=1') + '#' + mode}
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
