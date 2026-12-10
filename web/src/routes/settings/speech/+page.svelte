<script lang="ts">
	// Settings › Sprache. Since 1.52 (PLAN §138-2, decisions of the owner of
	// 29.11.2026) speech to text and text to speech come from Docker apps of
	// the catalog: one app per direction for the whole NAS (KI-Agent,
	// personal agent, Home Assistant) – Whisper (Wyoming); Piper (Wyoming) or
	// Phonon. TitanOS downloads models and voices with a checksum, enters
	// them into the chosen app and restarts it; the graphics card, the volume
	// of the models, Home Assistant's ports and who may reach them stay here.
	// Until "Zu Apps umziehen" the managed services of 0.84 run on unchanged.
	import { kyceVisible } from '#lib/kyce/visible.ts';
	import PageHead from '#lib/components/PageHead.svelte';
	import Dialog from '#lib/components/Dialog.svelte';
	import Icon, { type IconName } from '#lib/components/Icon.svelte';
	import Segments from '#lib/components/Segments.svelte';
	import SettingGroup from '#lib/components/settings/SettingGroup.svelte';
	import SettingRow from '#lib/components/settings/SettingRow.svelte';
	import { api, apiFetch, responseError } from '#lib/api.ts';
	import { poll } from '#lib/poll.ts';
	import { formatBytes, formatDateTime, formatDecimal } from '#lib/format.ts';
	import { apiErrorText, i18n, t, type MessageKey } from '#lib/i18n/index.svelte.ts';
	import { record, toWav16k } from '#lib/speech-audio.ts';

	type Role = 'stt' | 'tts';
	type Engine = 'whisper' | 'piper' | 'phonon';
	type Settings = {
		enabled: boolean;
		volume: string;
		device: string;
		whisperModel: string;
		language: string;
		voice: string;
		speed: number;
		reach: 'ha' | 'lan';
		agent: boolean;
		sttApp?: string;
		ttsApp?: string;
		phononLanguage?: string;
	};
	type Service = {
		phase: string;
		message?: string;
		pullDone?: number;
		pullTotal?: number;
		port: number;
		listening: boolean;
		portError?: string;
		seen?: { at: string; from: string; ok: boolean };
		version: string;
		source?: 'app' | 'managed';
		app?: string;
		engine?: Engine;
	};
	type App = {
		name: string;
		role: Role;
		engine: Engine;
		running: boolean;
		busy?: boolean;
		problem?: string;
		token?: boolean;
		internet?: boolean;
	};
	type Job = { done: number; total: number; error?: string };
	type Page = {
		settings: Settings;
		status: {
			whisper: Service;
			piper: Service;
			available: boolean;
			apps?: App[];
			appsError?: string;
			migration?: { state: 'running' | 'done' | 'failed'; step?: string; error?: string };
		};
		jobs: Record<string, Job>;
		devices: {
			id: string;
			title: string;
			available: boolean;
			reason?: string;
			memoryUsedBytes?: number;
			memoryTotalBytes?: number;
		}[];
		models: {
			id: string;
			bytes: number;
			vramBytes?: number;
			recommended?: boolean;
			installed: boolean;
		}[];
		voices: {
			id: string;
			name: string;
			language: string;
			languageName: string;
			country: string;
			quality: string;
			speakers: number;
			bytes: number;
			installed: boolean;
		}[];
		voicesError?: string;
		volumes: string[];
		hosts: { kind: string; host: string }[];
	};

	// The apps of the catalog each direction offers, in this order.
	const ENGINES: Record<Role, Engine[]> = { stt: ['whisper'], tts: ['piper', 'phonon'] };
	const CATALOG: Record<Engine, string> = {
		whisper: 'whisper-wyoming',
		piper: 'piper-wyoming',
		phonon: 'phonon',
	};
	const PHONON_LANGUAGES = ['de', 'en', 'fr', 'es', 'pt'];

	let data = $state<Page | null>(null);
	let error = $state('');
	// The error of the last look at the NAS; it goes with the next good answer
	// and never covers the error of a save (Durchsicht 102).
	let loadError = $state('');
	let busy = $state(false);
	let removing = $state<{ kind: 'model' | 'voice'; id: string; title: string } | null>(null);
	let voiceLanguage = $state(i18n.locale === 'de' ? 'de' : 'en');
	let heard = $state('');
	let recorder = $state<{ stop: () => Promise<Blob> } | null>(null);
	let hearing = $state(false);
	let sampling = $state('');
	let copied = $state('');
	let player: HTMLAudioElement | null = null;

	async function load() {
		try {
			const answer = await api.get<Page>('/speech');
			// An answer without the parts the page shows is no answer (the page fell over on it).
			if (!answer?.status?.whisper || !answer.status.piper || !answer.settings || !answer.jobs)
				throw new Error('invalid_response');
			data = answer;
			loadError = '';
		} catch (e) {
			loadError =
				e instanceof Error && e.message === 'invalid_response'
					? t('error.invalid_response')
					: apiErrorText(e);
		}
	}
	// While something moves (a download, an image, a start, the move) the page follows.
	const moving = $derived(
		!!data &&
			(Object.values(data.jobs).some((j) => !j.error) ||
				data.status.migration?.state === 'running' ||
				(data.status.apps ?? []).some((a) => a.busy) ||
				['pulling', 'starting'].includes(data.status.whisper.phase) ||
				['pulling', 'starting'].includes(data.status.piper.phase)),
	);
	// One look at a time, none while the tab is hidden (lib/poll.ts).
	$effect(() => poll(load, { interval: () => (moving ? 2000 : 15000) }));

	async function save(change: Partial<Settings>) {
		if (!data) return;
		busy = true;
		error = '';
		try {
			data.settings = await api.put<Settings>('/speech/settings', { ...data.settings, ...change });
			await load();
		} catch (e) {
			error = apiErrorText(e);
			await load();
		} finally {
			busy = false;
		}
	}
	async function act(fn: () => Promise<unknown>) {
		error = '';
		try {
			await fn();
		} catch (e) {
			error = apiErrorText(e);
		}
		await load();
	}
	const download = (kind: 'model' | 'voice', id: string) =>
		act(() => api.post('/speech/download', { kind, id }));
	const cancel = (kind: 'model' | 'voice', id: string) =>
		act(async () => {
			const res = await apiFetch('/speech/download', {
				method: 'DELETE',
				headers: { 'Content-Type': 'application/json' },
				body: JSON.stringify({ kind, id }),
			});
			if (!res.ok) throw await responseError(res);
		});
	const migrate = () => act(() => api.post('/speech/migrate', {}));

	// ----- a voice's sample, trying the microphone -----
	async function sample(voice: string) {
		player?.pause();
		if (sampling === voice) return (sampling = '');
		sampling = voice;
		error = '';
		try {
			const res = await apiFetch('/speech/say', {
				method: 'POST',
				headers: { 'Content-Type': 'application/json' },
				body: JSON.stringify({
					text: t(voice.startsWith('de') || voice === '' ? 'speech.sampleDe' : 'speech.sampleEn'),
					voice,
				}),
			});
			if (!res.ok) throw await responseError(res);
			const audio = new Audio(URL.createObjectURL(await res.blob()));
			player = audio;
			audio.onended = audio.onerror = () => {
				URL.revokeObjectURL(audio.src);
				if (sampling === voice) sampling = '';
			};
			await audio.play();
		} catch (e) {
			error = apiErrorText(e);
			sampling = '';
		}
	}
	async function listen() {
		error = '';
		if (!recorder) {
			try {
				heard = '';
				recorder = await record();
			} catch {
				error = t('agent.voiceNoMic');
			}
			return;
		}
		const stop = recorder.stop;
		recorder = null;
		hearing = true;
		try {
			const wav = await toWav16k(await stop());
			const res = await apiFetch('/speech/hear', {
				method: 'POST',
				headers: { 'Content-Type': 'audio/wav' },
				body: wav,
			});
			if (!res.ok) throw await responseError(res);
			heard = ((await res.json()) as { text: string }).text || t('speech.heardNothing');
		} catch (e) {
			error = apiErrorText(e);
		} finally {
			hearing = false;
		}
	}
	async function copy(text: string) {
		try {
			await navigator.clipboard.writeText(text);
		} catch {
			const area = document.createElement('textarea');
			area.value = text;
			area.style.position = 'fixed';
			area.style.opacity = '0';
			document.body.appendChild(area);
			area.select();
			document.execCommand('copy');
			area.remove();
		}
		copied = text;
		setTimeout(() => copied === text && (copied = ''), 1800);
	}

	// ----- what the rows say -----
	type Shown = { icon: IconName; text: string; tone: 'ok' | 'warn' | 'error' | 'info' | '' };
	const phaseText = (s: Service) =>
		s.phase === 'error'
			? ['volume', 'docker', 'device'].includes(s.message ?? '')
				? t(`speech.error.${s.message}` as MessageKey)
				: t('speech.phase.error')
			: s.phase === 'pulling' && s.pullTotal
				? t('speech.phase.pullingOf', {
						done: formatBytes(s.pullDone ?? 0),
						total: formatBytes(s.pullTotal),
					})
				: ['missing', 'stopped', 'refused'].includes(s.phase)
					? t(`speech152.phase.${s.phase}` as MessageKey)
					: s.phase === 'model' && s.source === 'app'
						? t('speech152.phase.model')
						: t(`speech.phase.${s.phase}` as MessageKey);
	// The state of a direction: a word and a symbol, never only a colour.
	const upper = (text: string) => text.charAt(0).toLocaleUpperCase(i18n.locale) + text.slice(1);
	const phaseShown = (s: Service): Shown => ({
		text: upper(phaseText(s)),
		icon:
			s.phase === 'running'
				? 'play'
				: ['error', 'refused', 'missing'].includes(s.phase)
					? 'warning'
					: s.phase === 'off' || s.phase === 'stopped'
						? 'pause'
						: 'refresh',
		tone:
			s.phase === 'running'
				? 'ok'
				: ['error', 'refused', 'missing'].includes(s.phase)
					? 'error'
					: s.phase === 'off'
						? ''
						: 'info',
	});
	const appShown = (a: App): Shown =>
		a.busy
			? { icon: 'refresh', text: t('speech152.state.busy'), tone: 'info' }
			: a.problem === 'setup'
				? { icon: 'gear', text: t('speech152.state.setup'), tone: 'info' }
				: a.problem
					? { icon: 'warning', text: t('speech152.state.refused'), tone: 'error' }
					: a.running
						? { icon: 'play', text: t('speech152.state.running'), tone: 'ok' }
						: { icon: 'pause', text: t('speech152.state.stopped'), tone: '' };
	const engineName = (e: Engine) => t(`speech152.engine.${e}` as MessageKey);
	const appsOf = (role: Role) => (data?.status.apps ?? []).filter((a) => a.role === role);
	const missingOf = (role: Role) =>
		ENGINES[role].filter((e) => !appsOf(role).some((a) => a.engine === e));
	const chosenOf = (role: Role) =>
		(role === 'stt' ? data?.settings.sttApp : data?.settings.ttsApp) ?? '';
	const chosenEngine = (role: Role) => appsOf(role).find((a) => a.name === chosenOf(role))?.engine;
	function choose(role: Role, name: string) {
		void save(role === 'stt' ? { sttApp: name } : { ttsApp: name });
	}
	const appDesc = (a: App) => {
		const parts: string[] = [];
		if (a.name !== CATALOG[a.engine]) parts.push(t('speech152.appName', { name: a.name }));
		if (a.problem === 'setup') parts.push(t('speech152.state.setupDesc'));
		else if (a.problem) parts.push(t(`speech152.problem.${a.problem}` as MessageKey));
		parts.push(a.internet ? t('speech152.internet') : t('speech152.offline'));
		if (a.engine === 'phonon') parts.push(t('speech152.phononPorts'));
		return parts.join(' ');
	};
	const languages = $derived(
		[
			...new Map(
				(data?.voices ?? []).map((v) => [v.language.slice(0, 2), v.languageName]),
			).entries(),
		]
			.filter(([, name]) => name)
			.sort((a, b) => a[1].localeCompare(b[1])),
	);
	const shownVoices = $derived(
		(data?.voices ?? []).filter(
			(v) => v.installed || v.language.startsWith(voiceLanguage) || !v.language,
		),
	);
	const sttLanguages = ['auto', 'de', 'en', 'fr', 'es', 'it', 'nl', 'pl', 'pt', 'tr', 'ru', 'uk'];
	const languageName = (code: string) =>
		code === 'auto'
			? t('speech.languageAuto')
			: (new Intl.DisplayNames([i18n.locale], { type: 'language' }).of(code) ?? code);
	const deviceText = (d: Page['devices'][number]) => {
		if (!d.available) return t(d.reason === 'vm' ? 'speech.deviceVM' : 'speech.deviceDriver');
		if (d.memoryTotalBytes && d.memoryUsedBytes !== undefined)
			return t('speech.deviceMemory', {
				used: formatBytes(d.memoryUsedBytes),
				free: formatBytes(Math.max(0, d.memoryTotalBytes - d.memoryUsedBytes)),
				total: formatBytes(d.memoryTotalBytes),
			});
		return t('speech.deviceReady');
	};
	const seenText = (s: Service) =>
		s.portError
			? t('speech.portBusy', { port: s.port })
			: !s.seen
				? t('speech.seenNever')
				: t(s.seen.ok ? 'speech.seenOk' : 'speech.seenRefused', {
						when: formatDateTime(new Date(s.seen.at)),
						from: s.seen.from,
					});
	const qualityText = (q: string) => t(`speech.quality.${q}` as MessageKey);
	const volumeLocked = $derived(
		!!data && (data.settings.enabled || !!data.settings.sttApp || !!data.settings.ttsApp),
	);
</script>

{#snippet state(shown: Shown)}
	<span class="state {shown.tone}"><Icon name={shown.icon} size={14} />{shown.text}</span>
{/snippet}

{#snippet item(
	kind: 'model' | 'voice',
	id: string,
	title: string,
	installed: boolean,
	active: boolean,
)}
	{@const job = data?.jobs[`${kind}/${id}`]}
	{#if job && !job.error}
		<progress
			max={job.total || 1}
			value={job.done}
			aria-label={t('speech.downloading', { name: title })}
		></progress>
		<span class="pct">{job.total ? Math.floor((100 * job.done) / job.total) : 0} %</span>
		<button type="button" class="btn" onclick={() => cancel(kind, id)}>{t('common.cancel')}</button>
	{:else if active}
		<span class="state ok"><Icon name="check" size={14} />{t('speech.active')}</span>
	{:else if installed}
		<button
			type="button"
			class="btn"
			disabled={busy}
			onclick={() => save(kind === 'model' ? { whisperModel: id } : { voice: id })}
			>{t('speech.activate')}</button
		>
		<button
			type="button"
			class="btn icon"
			aria-label={t('speech.removeName', { name: title })}
			title={t('common.delete')}
			onclick={() => (removing = { kind, id, title })}><Icon name="trash" size={16} /></button
		>
	{:else}
		{#if job?.error}<span class="state error" title={job.error}
				><Icon name="warning" size={14} />{t('speech.downloadFailed')}</span
			>{/if}
		<button
			type="button"
			class="btn"
			disabled={!data?.settings.volume}
			onclick={() => download(kind, id)}
			><Icon name="download" size={15} />{job?.error
				? t('common.retry')
				: t('speech.download')}</button
		>
	{/if}
{/snippet}

{#snippet choices(role: Role)}
	{@const s = data!.settings}
	{@const chosen = chosenOf(role)}
	{@const managed = s.enabled && !chosen}
	<div
		class="srow-pass picks"
		role="radiogroup"
		aria-label={t(role === 'stt' ? 'speech152.choiceSTT' : 'speech152.choiceTTS')}
	>
		<label class="srow pick" class:on={!chosen}>
			<input
				class="sr-only"
				type="radio"
				name="speech-{role}"
				checked={!chosen}
				disabled={busy}
				onchange={() => choose(role, '')}
			/>
			<span class="srow-head">
				<span class="srow-ico" style:--ios-tile="#8e8e93" aria-hidden="true"
					><Icon name={managed ? 'box' : 'minus'} size={19} fill /></span
				>
				<span class="srow-text">
					<span class="srow-title">{managed ? t('speech152.managed') : t('speech152.none')}</span>
					<span class="srow-desc"
						>{managed ? t('speech152.managedDesc') : t('speech152.noneDesc')}</span
					>
				</span>
				<span class="srow-ctl">
					{#if managed}{@render state(
							phaseShown(role === 'stt' ? data!.status.whisper : data!.status.piper),
						)}{/if}
					<span class="tick" aria-hidden="true"
						>{#if !chosen}<Icon name="check" size={18} />{/if}</span
					>
				</span>
			</span>
		</label>
		{#each appsOf(role) as a (a.name)}
			<label class="srow pick" class:on={chosen === a.name}>
				<input
					class="sr-only"
					type="radio"
					name="speech-{role}"
					checked={chosen === a.name}
					disabled={busy}
					onchange={() => choose(role, a.name)}
				/>
				<span class="srow-head">
					<span
						class="srow-ico"
						style:--ios-tile={role === 'stt' ? '#ff9f0a' : '#0a84ff'}
						aria-hidden="true"
						><Icon name={role === 'stt' ? 'mic' : 'volume'} size={19} fill /></span
					>
					<span class="srow-text">
						<span class="srow-title">{engineName(a.engine)}</span>
						<span class="srow-desc">{appDesc(a)}</span>
					</span>
					<span class="srow-ctl">
						{@render state(
							chosen === a.name
								? phaseShown(role === 'stt' ? data!.status.whisper : data!.status.piper)
								: appShown(a),
						)}
						<span class="tick" aria-hidden="true"
							>{#if chosen === a.name}<Icon name="check" size={18} />{/if}</span
						>
					</span>
				</span>
			</label>
			{#if a.engine === 'phonon'}
				<div class="srow">
					<div class="srow-head">
						<span class="srow-ico" style:--ios-tile="#ff9f0a" aria-hidden="true"
							><Icon name="key" size={19} fill /></span
						>
						<div class="srow-text">
							<span class="srow-title"
								>{a.token ? t('speech152.tokenOk') : t('speech152.token')}</span
							>
							{#if !a.token}<p class="srow-desc">{t('speech152.tokenDesc')}</p>{/if}
						</div>
						<span class="srow-ctl">
							<a class="btn" href="/docker/apps/{encodeURIComponent(a.name)}"
								><Icon name="external" size={15} />{t('speech152.openApp')}</a
							>
						</span>
					</div>
				</div>
			{/if}
		{/each}
		{#each missingOf(role) as e (e)}
			<div class="srow">
				<div class="srow-head">
					<span class="srow-ico" style:--ios-tile="#8e8e93" aria-hidden="true"
						><Icon name="download" size={19} fill /></span
					>
					<div class="srow-text">
						<span class="srow-title">{t('speech152.notInstalled', { name: engineName(e) })}</span>
						<p class="srow-desc">
							{t('speech152.notInstalledDesc')}
							{e === 'phonon' ? t('speech152.internet') : t('speech152.offline')}
						</p>
					</div>
					<span class="srow-ctl">
						<a class="btn" href="/apps/install/titanos/{CATALOG[e]}"
							><Icon name="plus" size={15} />{t('speech152.install')}</a
						>
					</span>
				</div>
			</div>
		{/each}
	</div>
{/snippet}

<PageHead title={t('speech.title')}>
	<p class="muted">{t('speech152.intro')}</p>
</PageHead>

{#if error || loadError}<div class="notice-error" role="alert">{error || loadError}</div>{/if}

{#if data}
	{@const s = data.settings}
	{@const mig = data.status.migration}
	{#if !data.status.available}
		<p class="notice-warn">{t('speech.unavailable')}</p>
	{/if}
	{#if data.status.appsError}
		<p class="notice-warn">{t('speech152.appsError')}</p>
	{/if}

	{#if s.enabled || mig}
		<SettingGroup title={t('speech152.migrate')}>
			{#if s.enabled}
				<SettingRow
					icon="box"
					title={t('speech152.migrateTitle')}
					desc={t('speech152.migrateDesc')}
				>
					{#snippet control()}
						<button
							type="button"
							class="btn btn-primary"
							disabled={busy || mig?.state === 'running' || !data!.status.available}
							onclick={migrate}>{t('speech152.migrateButton')}</button
						>
					{/snippet}
				</SettingRow>
			{/if}
			{#if mig}
				<div class="srow">
					<div class="srow-head">
						<span
							class="srow-ico"
							style:--ios-tile={mig.state === 'failed' ? '#ff3b30' : '#34c759'}
							aria-hidden="true"
							><Icon
								name={mig.state === 'running'
									? 'refresh'
									: mig.state === 'done'
										? 'check'
										: 'warning'}
								size={19}
								fill
							/></span
						>
						<div class="srow-text">
							<span class="srow-title" role="status"
								>{mig.state === 'running'
									? t(mig.step === 'wait' ? 'speech152.migrate.wait' : 'speech152.migrate.install')
									: mig.state === 'done'
										? t('speech152.migrate.done')
										: t('speech152.migrate.failed', { error: mig.error ?? '' })}</span
							>
						</div>
					</div>
				</div>
			{/if}
			{#if s.enabled}
				<SettingRow
					icon="power"
					title={t('speech152.managedSwitch')}
					desc={t('speech152.managedSwitchDesc')}
					for="speech-on"
				>
					{#snippet control()}
						<input
							id="speech-on"
							type="checkbox"
							class="switch"
							role="switch"
							checked={s.enabled}
							disabled={busy}
							onchange={(e) => save({ enabled: e.currentTarget.checked })}
						/>
					{/snippet}
				</SettingRow>
			{/if}
		</SettingGroup>
	{/if}

	<SettingGroup title={t('speech.stt')} desc={t('speech152.sttGroupDesc')}>
		{@render choices('stt')}
		{#each [data.status.whisper] as svc (svc.port)}
			{#if svc.phase === 'error' && !['volume', 'docker', 'device'].includes(svc.message ?? '')}
				<div class="srow">
					<div class="srow-head">
						<span class="srow-ico" aria-hidden="true"><Icon name="info" size={19} /></span>
						<div class="srow-text">
							<span class="srow-title">{t('speech.errorOf', { service: t('speech.stt') })}</span>
							<pre class="log">{svc.message}</pre>
						</div>
					</div>
				</div>
			{/if}
		{/each}
		{#each data.models as m (m.id)}
			<SettingRow
				icon={s.whisperModel === m.id ? 'check' : 'box'}
				title={m.id}
				desc={`${t(`speech.model.${m.id}` as MessageKey)} · ${formatBytes(m.bytes)}${m.vramBytes ? ' · ' + t('speech.vram', { size: formatBytes(m.vramBytes) }) : ''}`}
			>
				{#snippet badge()}{#if m.recommended}<span class="chip info">{t('speech.recommended')}</span
						>{/if}{/snippet}
				{#snippet control()}{@render item(
						'model',
						m.id,
						m.id,
						m.installed,
						s.whisperModel === m.id,
					)}{/snippet}
			</SettingRow>
		{/each}
		<SettingRow
			icon="globe"
			title={t('speech.language')}
			desc={t('speech.languageDesc')}
			for="speech-lang"
		>
			{#snippet control()}
				<select
					id="speech-lang"
					class="field"
					value={s.language}
					disabled={busy}
					onchange={(e) => save({ language: e.currentTarget.value })}
				>
					{#each sttLanguages as code (code)}<option value={code}>{languageName(code)}</option
						>{/each}
				</select>
			{/snippet}
		</SettingRow>
		<SettingRow
			icon="play"
			title={t('speech.try')}
			desc={heard ? `„${heard}“` : t('speech.tryDesc')}
		>
			{#snippet control()}
				<button
					type="button"
					class="btn"
					disabled={hearing || data!.status.whisper.phase !== 'running'}
					title={data!.status.whisper.phase !== 'running' ? t('speech.needsRunning') : undefined}
					onclick={listen}
					><Icon name={recorder ? 'stop' : 'mic'} size={15} />{hearing
						? t('speech.hearing')
						: recorder
							? t('speech.stop')
							: t('speech.record')}</button
				>
			{/snippet}
		</SettingRow>
	</SettingGroup>

	<SettingGroup title={t('speech.tts')} desc={t('speech152.ttsGroupDesc')}>
		{#snippet tools()}
			{#if languages.length && chosenEngine('tts') !== 'phonon'}
				<select class="field" bind:value={voiceLanguage} aria-label={t('speech.voiceLanguage')}>
					{#each languages as [code, name] (code)}<option value={code}>{name}</option>{/each}
				</select>
			{/if}
		{/snippet}
		{@render choices('tts')}
		{#if chosenEngine('tts') === 'phonon'}
			<SettingRow
				icon="globe"
				title={t('speech152.phononLanguage')}
				desc={t('speech152.phononLanguageDesc')}
				for="speech-phonon-lang"
			>
				{#snippet control()}
					<select
						id="speech-phonon-lang"
						class="field"
						value={s.phononLanguage ?? ''}
						disabled={busy}
						onchange={(e) => save({ phononLanguage: e.currentTarget.value })}
					>
						<option value="">{t('speech152.phononAsApp')}</option>
						{#each PHONON_LANGUAGES as code (code)}<option value={code}>{languageName(code)}</option
							>{/each}
					</select>
				{/snippet}
			</SettingRow>
			<SettingRow icon="play" title={t('speech.try')} desc={t('speech152.phononVoices')}>
				{#snippet control()}
					<button
						type="button"
						class="btn icon"
						aria-pressed={sampling === ''}
						aria-label={t('speech.sample', { name: engineName('phonon') })}
						disabled={data!.status.piper.phase !== 'running'}
						onclick={() => sample('')}><Icon name="play" size={16} /></button
					>
				{/snippet}
			</SettingRow>
		{:else}
			{#if data.voicesError}
				<p class="notice-warn">{t('speech.voicesError')}</p>
			{/if}
			{#each shownVoices as v (v.id)}
				<SettingRow
					icon={s.voice === v.id ? 'check' : 'volume'}
					title={v.quality ? `${v.name} (${qualityText(v.quality)})` : v.id}
					desc={v.languageName
						? `${v.languageName}${v.country ? ` (${v.country})` : ''}${v.speakers > 1 ? ' · ' + t('speech.speakers', { count: v.speakers }) : ''} · ${formatBytes(v.bytes)}`
						: v.id}
				>
					{#snippet control()}
						{#if v.installed}
							<button
								type="button"
								class="btn icon"
								aria-pressed={sampling === v.id}
								aria-label={t('speech.sample', { name: v.name })}
								title={data!.status.piper.phase !== 'running'
									? t('speech.needsRunning')
									: t('speech.sample', { name: v.name })}
								disabled={data!.status.piper.phase !== 'running'}
								onclick={() => sample(v.id)}
								><Icon name={sampling === v.id ? 'stop' : 'play'} size={16} /></button
							>
						{/if}
						{@render item('voice', v.id, v.name, v.installed, s.voice === v.id)}
					{/snippet}
				</SettingRow>
			{:else}
				<p class="muted">{t('speech.noVoices')}</p>
			{/each}
			<SettingRow
				icon="activity"
				title={t('speech.speed')}
				desc={t('speech.speedDesc')}
				for="speech-speed"
			>
				{#snippet control()}
					<input
						id="speech-speed"
						type="range"
						min="0.5"
						max="2"
						step="0.1"
						value={s.speed}
						disabled={busy}
						aria-valuetext={`${formatDecimal(s.speed, 1)}×`}
						onchange={(e) => save({ speed: Number(e.currentTarget.value) })}
					/>
					<span class="pct">{formatDecimal(s.speed, 1)}×</span>
				{/snippet}
			</SettingRow>
		{/if}
	</SettingGroup>

	<SettingGroup title={t('speech152.compute')}>
		<SettingRow
			id="device"
			icon="chip"
			title={t('speech.device')}
			desc={t('speech.deviceDesc')}
			open
		>
			<div class="srow-block">
				<div class="choices" role="radiogroup" aria-label={t('speech.device')}>
					{#each data.devices as d (d.id)}
						<label class="choice" class:off={!d.available}>
							<input
								type="radio"
								name="speech-device"
								value={d.id}
								checked={s.device === d.id}
								disabled={busy || !d.available}
								onchange={() => save({ device: d.id })}
							/>
							<span class="adr"><strong>{d.title}</strong><small>{deviceText(d)}</small></span>
						</label>
					{/each}
					<label class="choice">
						<input
							type="radio"
							name="speech-device"
							value="cpu"
							checked={s.device === 'cpu'}
							disabled={busy}
							onchange={() => save({ device: 'cpu' })}
						/>
						<span class="adr"
							><strong>{t('speech.cpu')}</strong><small
								>{data.devices.length ? t('speech.cpuDesc') : t('speech.cpuOnly')}</small
							></span
						>
					</label>
				</div>
				<p class="muted note">{t('speech152.deviceNote')}</p>
			</div>
		</SettingRow>
		<SettingRow
			icon="disk"
			title={t('speech.volume')}
			desc={volumeLocked ? t('speech152.volumeLocked') : t('speech.volumeDesc')}
			for="speech-volume"
		>
			{#snippet control()}
				<select
					id="speech-volume"
					class="field"
					value={s.volume}
					disabled={busy || volumeLocked}
					onchange={(e) => save({ volume: e.currentTarget.value, whisperModel: '', voice: '' })}
				>
					{#if !s.volume}<option value="">{t('speech.volumeChoose')}</option>{/if}
					{#each data!.volumes as v (v)}<option value={v}>{v}</option>{/each}
					{#if s.volume && !data!.volumes.includes(s.volume)}<option value={s.volume}
							>{s.volume}</option
						>{/if}
				</select>
			{/snippet}
		</SettingRow>
	</SettingGroup>

	<SettingGroup title={t('speech.use')}>
		<SettingRow id="ha" icon="home" title={t('speech.ha')} desc={t('speech.haDesc')} open>
			{#each [{ svc: data.status.whisper, title: t('speech.haStep1'), hint: t('speech.haStep1Hint') }, { svc: data.status.piper, title: t('speech.haStep2'), hint: t('speech.haStep2Hint') }] as step (step.svc.port)}
				<div class="srow-sub">
					<span class="adr">
						<strong>{step.title}</strong>
						<small>{step.hint}</small>
						{#each data.hosts.filter((h) => h.kind === 'lan') as h (h.host)}
							<span class="kv"
								><span>{t('speech.host')}</span><code>{h.host}</code><span>{t('speech.port')}</span
								><code>{step.svc.port}</code></span
							>
						{/each}
						{#if step.svc.source === 'app' && step.svc.engine}<small
								>{t('speech152.haPort', { port: step.svc.port })}: {engineName(
									step.svc.engine,
								)}</small
							>{/if}
						<small>{seenText(step.svc)}</small>
					</span>
					{#each data.hosts.filter((h) => h.kind === 'lan') as h (h.host)}
						<button type="button" class="btn" onclick={() => copy(h.host)}
							><Icon name={copied === h.host ? 'check' : 'copy'} size={15} />{copied === h.host
								? t('agent.copiedShort')
								: t('speech.copyHost')}</button
						>
					{/each}
				</div>
			{/each}
			<div class="srow-sub">
				<span class="adr"
					><strong>{t('speech.haStep3')}</strong><small>{t('speech.haStep3Hint')}</small></span
				>
			</div>
			<div class="srow-sub">
				<span class="adr"
					><strong>{t('speech.otherHosts')}</strong><small
						>{t(
							'speech.otherHostsApp',
						)}{#each data.hosts.filter((h) => h.kind === 'tailscale') as h (h.host)}
							{' '}{t('speech.otherHostsTailscale')} <code>{h.host}</code>{/each}</small
					></span
				>
			</div>
			<div class="srow-sub">
				<span class="adr"
					><strong>{t('speech.reach')}</strong><small>{t('speech.reachDesc')}</small></span
				>
				<Segments
					compact
					label={t('speech.reach')}
					value={s.reach}
					options={[
						{ value: 'ha', label: t('speech.reachHA') },
						{ value: 'lan', label: t('speech.reachLAN') },
					]}
					onchange={(v) => save({ reach: v })}
				/>
			</div>
		</SettingRow>
		{#if kyceVisible}<SettingRow
				icon="sparkle"
				title={t('speech.agent')}
				desc={t('speech.agentDesc')}
				for="speech-agent"
			>
				{#snippet control()}
					<input
						id="speech-agent"
						type="checkbox"
						class="switch"
						role="switch"
						checked={s.agent}
						disabled={busy}
						onchange={(e) => save({ agent: e.currentTarget.checked })}
					/>
				{/snippet}
			</SettingRow>{/if}
	</SettingGroup>
{:else if !error}
	<p class="muted">{t('agent.loading')}</p>
{/if}

{#if removing}
	{@const r = removing}
	<Dialog title={t('speech.removeTitle')} onclose={() => (removing = null)}>
		<p>{t('speech.removeText', { name: r.title })}</p>
		<div class="dialog-actions">
			<button type="button" class="btn" onclick={() => (removing = null)}
				>{t('common.cancel')}</button
			>
			<button
				type="button"
				class="btn btn-danger"
				onclick={() => {
					const path = `/speech/${r.kind}/${encodeURIComponent(r.id)}`;
					removing = null;
					void act(() => api.delete(path));
				}}>{t('common.delete')}</button
			>
		</div>
	</Dialog>
{/if}

<style>
	.btn {
		gap: var(--space-1-5);
	}
	.btn.icon {
		width: 36px;
		padding: 0;
		justify-content: center;
	}
	progress {
		width: 120px;
		accent-color: var(--accent);
	}
	.pct {
		min-width: 3.2rem;
		text-align: right;
	}
	/* The state of an app or a direction: symbol and word, wrapping between words. */
	.state {
		display: inline-flex;
		align-items: center;
		gap: var(--space-1);
		color: var(--muted);
		font-size: var(--text-sm);
		font-weight: 500;
		overflow-wrap: break-word;
		hyphens: manual;
	}
	.state :global(svg) {
		flex: none;
	}
	.state.ok {
		color: var(--ok-text);
	}
	.state.error {
		color: var(--error-text);
	}
	.state.info {
		color: var(--text);
	}
	/* The choice of a direction: rows of the group with a tick (iOS). */
	.pick {
		cursor: pointer;
	}
	.pick:hover {
		background: var(--srow-hover);
	}
	.pick:has(input:focus-visible) {
		outline: 2px solid var(--accent);
		outline-offset: -2px;
	}
	.pick:has(input:disabled) {
		cursor: default;
	}
	.pick .srow-desc {
		display: block;
	}
	.tick {
		display: grid;
		place-items: center;
		width: 22px;
		flex: none;
		color: var(--accent-text, var(--accent));
	}
	code {
		font-family: var(--font-mono, ui-monospace, monospace);
		font-size: 0.9em;
		padding: var(--space-1) var(--space-2);
		border-radius: var(--radius-small, 6px);
		background: var(--chip);
		overflow-wrap: anywhere;
	}
	.adr {
		flex: 1;
		min-width: 0;
		display: flex;
		flex-direction: column;
		align-items: flex-start;
		gap: var(--space-1);
	}
	.adr small,
	.note {
		color: var(--muted);
		font-size: var(--text-sm);
	}
	.kv {
		display: flex;
		align-items: center;
		flex-wrap: wrap;
		gap: var(--space-1-5) var(--space-2);
		color: var(--muted);
		font-size: var(--text-sm);
	}
	.choices {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
	}
	.choice {
		display: flex;
		align-items: flex-start;
		gap: var(--space-2-5);
		min-height: 44px;
		cursor: pointer;
	}
	.choice.off {
		cursor: default;
	}
	.choice input {
		margin-top: var(--space-1);
	}
	.note {
		margin: var(--space-2) 0 0;
	}
	.log {
		margin: var(--space-1) 0 0;
		white-space: pre-wrap;
		overflow-wrap: anywhere;
		font-size: var(--text-sm);
		color: var(--muted);
	}
	@media (max-width: 760px) {
		.btn.icon {
			width: 44px;
			min-height: 44px;
		}
	}
</style>
