<script lang="ts">
	// 1.69 (PLAN §149, owner 01.12.2026: "in der Benutzerverwaltung … User XYZ
	// bekommt ein Nod und dann wird es automatisch für den installiert und
	// freigegeben"): the switch "Eigener Nod" of an account. Switching on asks
	// for the model once (Ollama of this NAS, a model server, or a cloud
	// provider chosen in Nod) and, if needed, to switch the MCP server on;
	// TitanOS does the rest. Switching off asks whether the data go too.
	import { api } from '#lib/api.ts';
	import Dialog from '#lib/components/Dialog.svelte';
	import { apiErrorText, t, type MessageKey } from '#lib/i18n/index.svelte.ts';
	import { session } from '#lib/session.svelte.ts';
	import NodChannel from './NodChannel.svelte';
	import NodDesktop from './NodDesktop.svelte';
	import NodRights from './NodRights.svelte';

	type Model = { kind: 'ollama' | 'url' | 'later'; url?: string; model?: string };
	type Status = {
		state: string;
		error?: string;
		version: string;
		update: boolean;
		memory?: number;
		model: Model;
	};
	type Info = {
		available: boolean;
		ready: boolean;
		version: string;
		mcp: boolean;
		docker?: boolean;
		proxy?: boolean;
		ollama?: { network: string; host: string };
		nod?: Status;
	};

	let { name, locked = false }: { name: string; locked?: boolean } = $props();
	let info = $state<Info | null>(null);
	let error = $state('');
	let busy = $state(false);
	let enabling = $state(false);
	let disabling = $state(false);
	let purge = $state(false);
	let kind = $state<Model['kind']>('later');
	let url = $state('');
	let model = $state('gpt-oss:20b');
	let mcpOn = $state(false);

	// 1.98: titand asks the Ollama server about the model (tools, context).
	type Check = {
		reached: boolean;
		ollama: boolean;
		found: boolean;
		model: string;
		tools?: boolean;
		contextMax?: number;
		contextSet?: number;
		contextLoaded?: number;
		enough?: boolean;
		need: number;
		error?: string;
	};
	let check = $state<Check | null>(null),
		checking = $state(false),
		checkError = $state('');
	$effect(() => {
		// Another server or model: the old answer no longer fits.
		void kind;
		void url;
		void model;
		check = null;
		checkError = '';
	});
	async function checkModel() {
		checking = true;
		checkError = '';
		try {
			check = await api.post<Check>('/nod/model-check', {
				kind,
				url: url.trim(),
				model: model.trim(),
			});
		} catch (err) {
			checkError = apiErrorText(err);
		} finally {
			checking = false;
		}
	}
	const tokens = (n?: number) => (n ? n.toLocaleString() : '');

	const path = $derived(`/users/${encodeURIComponent(name)}/nod`);
	const on = $derived(!!info?.nod);
	const blocked = $derived(
		!info?.ready
			? t('nod169.notReady')
			: info.docker === false
				? t('nod169.noDocker')
				: info.proxy === false
					? t('nod169.noProxy')
					: '',
	);

	async function load() {
		try {
			info = await api.get<Info>(path);
		} catch {
			info = null; // an older NAS or no right: no switch
		}
	}
	$effect(() => {
		void name;
		info = null;
		error = '';
		void load();
	});
	// While something happens the state changes on the NAS: look again.
	$effect(() => {
		const state = info?.nod?.state;
		if (!state || state === 'running' || state === 'failed' || state === 'stopped') return;
		const timer = setTimeout(() => void load(), 3000);
		return () => clearTimeout(timer);
	});

	function ask(checked: boolean, input: HTMLInputElement) {
		// The switch shows the stored state until the dialog decides.
		input.checked = on;
		error = '';
		if (checked) {
			kind = info?.ollama ? 'ollama' : 'later';
			mcpOn = false;
			enabling = true;
		} else {
			purge = false;
			disabling = true;
		}
	}

	async function enable() {
		busy = true;
		error = '';
		try {
			const m: Model = { kind };
			if (kind === 'url') m.url = url.trim();
			if (kind !== 'later' && model.trim()) m.model = model.trim();
			info = await api.put<Info>(path, { enabled: true, model: m, enableMCP: mcpOn });
			enabling = false;
		} catch (err) {
			error = apiErrorText(err);
		} finally {
			busy = false;
		}
	}

	async function disable() {
		busy = true;
		error = '';
		try {
			info = await api.put<Info>(path, { enabled: false, purge });
			disabling = false;
		} catch (err) {
			error = apiErrorText(err);
		} finally {
			busy = false;
		}
	}

	async function retry() {
		busy = true;
		error = '';
		try {
			info = await api.post<Info>(path + '/retry', {});
		} catch (err) {
			error = apiErrorText(err);
		} finally {
			busy = false;
		}
	}

	async function update() {
		busy = true;
		error = '';
		try {
			await api.post('/nod/update', {});
			await load();
		} catch (err) {
			error = apiErrorText(err);
		} finally {
			busy = false;
		}
	}

	function stateLine(s: Status): string {
		const parts = [stateText(s), t('nod169.version', { version: s.version })];
		if (s.memory) parts.push(t('nod169.memory', { mib: Math.round(s.memory / 1048576) }));
		return parts.join(' · ');
	}

	const STEPS = ['pull', 'files', 'gate', 'guard', 'start', 'setup', 'token', 'remove', 'backup'];
	function stepText(step: string): string {
		return STEPS.includes(step) ? t(('nod169.step.' + step) as MessageKey) : step;
	}

	function stateText(s: Status): string {
		if (s.state === 'failed') return t('nod169.state.failed', { step: stepText(s.error ?? '') });
		return t(('nod169.state.' + s.state) as MessageKey);
	}
	// 1.80: a running Nod with something to say (an update not done, a
	// token not renewed).
	const note = $derived(
		info?.nod?.state === 'running' && (info.nod.error === 'backup' || info.nod.error === 'token')
			? t(('nod169.note.' + info.nod.error) as MessageKey)
			: '',
	);
</script>

{#if info?.available}
	<div class="nod-app">
		<label class="app">
			<input
				type="checkbox"
				class="switch"
				role="switch"
				checked={on}
				disabled={busy || (!on && (!!blocked || locked))}
				onchange={(event) => ask(event.currentTarget.checked, event.currentTarget)}
			/>
			<span class="app-icon" aria-hidden="true"
				><img src="/icons/nod.svg" alt="" width="24" height="24" /></span
			>
			<span>{t('nod169.title')}</span>
		</label>
	</div>
	<p class="muted part nod-hint">{t('nod169.hint')}</p>
	{#if info.nod}
		<p class="part nod-state" role="status">
			{stateLine(info.nod)}
		</p>
		{#if note}<p class="part notice-warn nod-note">{note}</p>{/if}
		{#if info.nod.state === 'failed'}
			<p class="part">
				<button class="btn" disabled={busy} onclick={retry}>{t('nod169.retry')}</button>
			</p>
			<p class="muted part">{t('nod169.retryHint')}</p>
		{/if}
		{#if !locked}<NodRights {name} />{/if}
		<!-- 2.01: the desktop app, only for the own account (its key). -->
		{#if !locked && name === session.data?.user?.name}<NodDesktop />{/if}
		<div class="part"><NodChannel onchange={() => void load()} /></div>
		{#if info.nod.update}
			<p class="part">
				<button class="btn" disabled={busy} onclick={update}
					>{t('nod169.update', { version: info.version })}</button
				>
			</p>
			<p class="muted part">{t('nod169.updateHint')}</p>
		{/if}
	{:else if locked}
		<p class="muted part">{t('nod169.locked')}</p>
	{:else if blocked}
		<p class="muted part">{blocked}</p>
	{/if}
	{#if error && !enabling && !disabling}<p class="notice-error part" role="alert">{error}</p>{/if}
{/if}

{#if enabling && info}
	<Dialog
		title={t('nod169.enableTitle', { name })}
		locked={busy}
		onclose={() => (enabling = false)}
	>
		<form
			class="nod-form"
			onsubmit={(e) => {
				e.preventDefault();
				void enable();
			}}
		>
			<fieldset>
				<legend>{t('nod169.model')}</legend>
				{#if info.ollama}
					<label class="choice"
						><input type="radio" name="nod-model" value="ollama" bind:group={kind} />
						<span
							><b>{t('nod169.model.ollama')}</b><small
								>{t('nod169.model.ollamaHint', { host: info.ollama.host })}</small
							></span
						></label
					>
				{/if}
				<label class="choice"
					><input type="radio" name="nod-model" value="url" bind:group={kind} />
					<span><b>{t('nod169.model.url')}</b><small>{t('nod169.model.urlHint')}</small></span
					></label
				>
				<label class="choice"
					><input type="radio" name="nod-model" value="later" bind:group={kind} />
					<span><b>{t('nod169.model.later')}</b><small>{t('nod169.model.laterHint')}</small></span
					></label
				>
			</fieldset>
			{#if kind === 'url'}
				<label class="field-row"
					>{t('nod169.model.urlLabel')}<input
						class="field"
						type="url"
						required
						maxlength="300"
						placeholder="http://192.168.10.5:11434"
						bind:value={url}
					/></label
				>
			{/if}
			{#if kind !== 'later'}
				<label class="field-row"
					>{t('nod169.model.name')}<input
						class="field"
						type="text"
						maxlength="200"
						placeholder={t('nod169.model.namePlaceholder')}
						bind:value={model}
					/></label
				>
			{/if}
			{#if kind !== 'later'}
				<div class="model-check" data-model-check>
					<button
						type="button"
						class="btn"
						disabled={busy || checking || !model.trim() || (kind === 'url' && !url.trim())}
						onclick={() => void checkModel()}>{t('nod198.check.button')}</button
					>
					{#if checking}<p class="muted" role="status">{t('nod198.check.running')}</p>{/if}
					{#if checkError}<p class="notice-error" role="alert">{checkError}</p>{/if}
					{#if check}
						<div role="status" class="check-result">
							{#if !check.reached}
								<p class="notice-error">
									{t('nod198.check.unreached', { error: check.error ?? '' })}
								</p>
							{:else if !check.ollama}
								<p class="notice-warn">{t('nod198.check.notOllama')}</p>
							{:else if !check.found}
								<p class="notice-error">{t('nod198.check.missing', { model: check.model })}</p>
							{:else}
								<p class={check.tools === false ? 'notice-error' : 'notice-ok'}>
									{check.tools === false
										? t('nod198.check.noTools', { model: check.model })
										: t('nod198.check.tools', { model: check.model })}
								</p>
								{#if check.contextMax}<p class="muted">
										{t('nod198.check.contextMax', { tokens: tokens(check.contextMax) })}
									</p>{/if}
								{#if check.enough === true}
									<p class="notice-ok">
										{t('nod198.check.enough', {
											tokens: tokens(check.contextSet || check.contextLoaded),
										})}
									</p>
								{:else}
									<p class="notice-warn" data-context-hint>
										{check.enough === false
											? t('nod198.check.tooSmall', {
													tokens: tokens(
														check.contextSet || check.contextLoaded || check.contextMax,
													),
													need: tokens(check.need),
												})
											: t('nod198.check.unknown', { need: tokens(check.need) })}
									</p>
									<p class="hint">{t('nod198.check.howto')}</p>
									<pre class="env">OLLAMA_CONTEXT_LENGTH=65536</pre>
								{/if}
							{/if}
						</div>
					{/if}
				</div>
			{/if}
			{#if !info.mcp}
				<p class="hint">{t('nod169.mcpOff')}</p>
				<label class="choice"
					><input type="checkbox" bind:checked={mcpOn} /><span>{t('nod169.mcpOn')}</span></label
				>
			{/if}
			<p class="hint">{t('nod169.rights')}</p>
			<p class="hint">{t('nod169.memoryHint')}</p>
			{#if error}<p class="notice-error" role="alert">{error}</p>{/if}
			<div class="dialog-actions">
				<button type="button" class="btn" disabled={busy} onclick={() => (enabling = false)}
					>{t('common.cancel')}</button
				>
				<button type="submit" class="btn btn-primary" disabled={busy || (!info.mcp && !mcpOn)}
					>{t('nod169.enable')}</button
				>
			</div>
		</form>
	</Dialog>
{/if}

{#if disabling}
	<Dialog
		title={t('nod169.disableTitle', { name })}
		locked={busy}
		onclose={() => (disabling = false)}
	>
		<p>{t('nod169.disableText')}</p>
		<label class="choice"
			><input type="checkbox" bind:checked={purge} /><span>{t('nod169.purge')}</span></label
		>
		{#if error}<p class="notice-error" role="alert">{error}</p>{/if}
		<div class="dialog-actions">
			<button type="button" class="btn" disabled={busy} onclick={() => (disabling = false)}
				>{t('common.cancel')}</button
			>
			<button type="button" class="btn btn-danger" disabled={busy} onclick={disable}
				>{purge ? t('nod169.disablePurge') : t('nod169.disable')}</button
			>
		</div>
	</Dialog>
{/if}

<style>
	/* The row of the switch like T-Mail's in AccountDetail.svelte: its
	   styles are scoped there and do not reach this component. */
	.nod-app {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		padding: var(--space-2-5) var(--space-4) 0 calc(var(--space-4) + 30px + var(--space-3));
	}
	.app {
		display: flex;
		align-items: center;
		gap: var(--space-2);
		min-height: 34px;
		cursor: pointer;
	}
	.app-icon {
		display: grid;
		place-items: center;
		flex: none;
		width: 24px;
		height: 24px;
		overflow: hidden;
		border-radius: 6px;
	}
	.app-icon img {
		display: block;
		width: 24px;
		height: 24px;
	}
	p.part {
		margin: 0;
	}
	@media (max-width: 560px) {
		.nod-app {
			padding-left: var(--space-4);
		}
	}
	.nod-form {
		display: grid;
		gap: 12px;
	}
	.nod-form fieldset {
		border: 0;
		margin: 0;
		padding: 0;
		display: grid;
		gap: 8px;
	}
	.nod-form legend {
		padding: 0;
		margin-bottom: 6px;
		font-weight: 600;
	}
	.choice {
		display: flex;
		gap: 10px;
		align-items: flex-start;
	}
	.choice span {
		display: grid;
		gap: 2px;
		overflow-wrap: anywhere;
	}
	.choice small {
		color: var(--muted);
	}
	.field-row {
		display: grid;
		gap: 5px;
	}
	.model-check,
	.check-result {
		display: grid;
		gap: 6px;
		justify-items: start;
	}
	.check-result p {
		margin: 0;
		overflow-wrap: anywhere;
	}
	.env {
		margin: 0;
		padding: 6px 10px;
		border-radius: 8px;
		background: var(--surface-2, var(--surface));
		font-family: var(--font-mono, monospace);
		white-space: pre-wrap;
		overflow-wrap: anywhere;
		user-select: all;
	}
	.nod-state,
	.nod-note {
		overflow-wrap: anywhere;
	}
</style>
