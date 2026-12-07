<script lang="ts">
	// 1.92 (docs/KYCE-APP.md, owner 07.12.2026): Kyce as an app per account.
	// Every person chooses per area what their Kyce does below the ceiling
	// of the administrator – auto (default: "Agent heißt, er macht es"), ask
	// or never – and approves the changes that wait for them. Administrators
	// also choose the models of the NAS's Ollama app here.
	import { page } from '$app/state';
	import { api } from '#lib/api.ts';
	import Dialog from '#lib/components/Dialog.svelte';
	import PageHead from '#lib/components/PageHead.svelte';
	import Segments from '#lib/components/Segments.svelte';
	import SettingGroup from '#lib/components/settings/SettingGroup.svelte';
	import SettingRow from '#lib/components/settings/SettingRow.svelte';
	import { apiErrorText, t } from '#lib/i18n/index.svelte.ts';
	import KyceInstance from '#lib/kyce-app/KyceInstance.svelte';
	import KyceInstances from '#lib/kyce-app/KyceInstances.svelte';
	import KyceModels from '#lib/kyce-app/KyceModels.svelte';
	import {
		areaLabel,
		emptyModels,
		type Choice,
		type Level,
		type Models,
	} from '#lib/kyce-app/kyce-app.ts';
	import { session } from '#lib/session.svelte.ts';

	type Area = { id: string; ceiling: Level; actions: { id: string; choice: Choice }[] };
	type Approval = { id: string; tool: string; summary: string; created: string; expires: string };
	type TrashEntry = {
		id: string;
		kind: 'calendar' | 'contacts' | 'tasks';
		summary: string;
		deleted: string;
	};
	const admin = $derived(['owner', 'admin'].includes(session.data?.user?.role ?? ''));
	let areas = $state<Area[] | null>(null),
		approvals = $state<Approval[]>([]),
		trash = $state<TrashEntry[]>([]),
		keepDays = $state(30),
		busy = $state(false),
		error = $state('');
	// A push about an approval opens this page with ?approval=<id>.
	const wanted = $derived(page.url.searchParams.get('approval') ?? '');

	function fail(e: unknown) {
		error = apiErrorText(e, { detail: true });
	}
	function loadApprovals() {
		api
			.get<{ approvals: Approval[] }>('/kyce-app/approvals')
			.then((v) => (approvals = v.approvals ?? []), fail);
	}
	// Kyce deletes events, contacts and reminders only into this trash.
	function loadTrash() {
		api.get<{ trash: TrashEntry[]; keepDays: number }>('/kyce-app/trash').then((v) => {
			trash = v.trash ?? [];
			keepDays = v.keepDays || 30;
		}, fail);
	}
	async function restore(id: string) {
		busy = true;
		error = '';
		try {
			await api.post('/kyce-app/trash/' + encodeURIComponent(id) + '/restore', {});
		} catch (e) {
			fail(e);
		} finally {
			busy = false;
			loadTrash();
		}
	}
	let models = $state<Models | null>(null);
	$effect(() => {
		api.get<{ areas: Area[] }>('/kyce-app/mine').then((v) => (areas = v.areas), fail);
		loadApprovals();
		loadTrash();
	});
	$effect(() => {
		if (!admin) return;
		api
			.get<{ models: Models; assist?: string; assistKey?: string; assistPath?: string }>(
				'/kyce-app/settings',
			)
			.then((v) => {
				models = v.models ?? emptyModels();
				assist = v.assist ?? '';
				assistKey = v.assistKey ?? '';
				assistPath = v.assistPath || '/agent-ollama';
			}, fail);
		api
			.get<{ name: string }[]>('/users')
			.then((v) => (accounts = (v ?? []).map((a) => a.name)), fail);
	});
	// Whose Kyce answers Home Assistant's questions ("" none).
	// Home Assistant sends the key as the API key of its Ollama integration;
	// the page shows it only on request.
	let assist = $state(''),
		assistKey = $state(''),
		assistPath = $state('/agent-ollama'),
		showKey = $state(false),
		renewing = $state(false),
		copied = $state(''),
		accounts = $state<string[]>([]);
	const assistAddresses = $derived([
		'http://' + location.hostname + assistPath,
		'https://' + location.host + assistPath,
	]);
	async function saveAssist(next: string, newKey = false) {
		busy = true;
		error = '';
		try {
			const body: { assist: string; newAssistKey?: boolean } = { assist: next };
			if (newKey) body.newAssistKey = true;
			const v = await api.put<{ assist?: string; assistKey?: string }>('/kyce-app/settings', body);
			assist = v.assist ?? '';
			assistKey = v.assistKey ?? '';
			renewing = false;
		} catch (e) {
			fail(e);
		} finally {
			busy = false;
		}
	}
	async function copy(what: string, text: string) {
		try {
			await navigator.clipboard.writeText(text);
		} catch {
			// Plain http in the home network: an invisible field does it.
			const area = document.createElement('textarea');
			area.value = text;
			area.style.position = 'fixed';
			area.style.opacity = '0';
			document.body.appendChild(area);
			area.select();
			document.execCommand('copy');
			area.remove();
		}
		copied = what;
		setTimeout(() => copied === what && (copied = ''), 1800);
	}
	async function saveModels(next: Models) {
		busy = true;
		error = '';
		try {
			models = (await api.put<{ models: Models }>('/kyce-app/settings', { models: next })).models;
		} catch (e) {
			fail(e);
		} finally {
			busy = false;
		}
	}
	async function choose(area: string, action: string, choice: Choice) {
		if (!areas) return;
		busy = true;
		error = '';
		// Every action is sent with its own choice ("mail:send").
		const choices: Record<string, Choice> = {};
		for (const a of areas)
			for (const act of a.actions)
				choices[a.id + ':' + act.id] = a.id === area && act.id === action ? choice : act.choice;
		try {
			areas = (await api.put<{ areas: Area[] }>('/kyce-app/mine', { choices })).areas;
		} catch (e) {
			fail(e);
		} finally {
			busy = false;
		}
	}
	async function decide(id: string, approve: boolean) {
		busy = true;
		error = '';
		try {
			await api.post('/kyce-app/approvals/' + encodeURIComponent(id), { approve });
		} catch (e) {
			fail(e);
		} finally {
			busy = false;
			loadApprovals();
		}
	}
	const choices = $derived<{ value: Choice; label: string }[]>([
		{ value: 'auto', label: t('kyceapp.choice.auto') },
		{ value: 'ask', label: t('kyceapp.choice.ask') },
		{ value: 'never', label: t('kyceapp.choice.never') },
	]);
	const date = (iso: string) =>
		new Date(iso).toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' });
	const time = (iso: string) =>
		new Date(iso).toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit' });
</script>

<PageHead title={t('kyceapp.title')}>
	<p class="muted">{t('kyceapp.intro')}</p>
</PageHead>
{#if error}<p class="notice-error" role="alert">{error}</p>{/if}

<SettingGroup id="kyce-instance" title={t('kyceapp.instance.mine')}>
	<KyceInstance onerror={(text) => (error = text)} />
</SettingGroup>

<SettingGroup id="kyce-approvals" title={t('kyceapp.approvals')}>
	{#if approvals.length === 0}
		<p class="muted empty">{t('kyceapp.approvals.none')}</p>
	{/if}
	{#each approvals as a (a.id)}
		<div class="approval" class:wanted={a.id === wanted}>
			<p class="summary">{a.summary}</p>
			<p class="muted">{t('kyceapp.expires', { time: time(a.expires) })}</p>
			<div class="actions">
				<button
					type="button"
					class="btn btn-primary"
					disabled={busy}
					onclick={() => void decide(a.id, true)}>{t('kyceapp.approve')}</button
				>
				<button type="button" class="btn" disabled={busy} onclick={() => void decide(a.id, false)}
					>{t('kyceapp.deny')}</button
				>
			</div>
		</div>
	{/each}
</SettingGroup>

{#if areas}
	<SettingGroup id="kyce-mine" title={t('kyceapp.mine')} desc={t('kyceapp.choice.hint')}>
		{#each areas as a (a.id)}
			<SettingRow icon="sparkle" title={areaLabel(a.id)}>
				{#snippet description()}
					<p>{t(('kyceapp.ceiling.' + a.ceiling) as 'kyceapp.ceiling.read')}</p>
					<div class="actions-wrap">
						<div class="actions-grid">
							{#each a.actions as act (act.id)}
								<span class="act">{t(('kyceapp.action.' + act.id) as 'kyceapp.action.read')}</span>
								<Segments
									compact
									label={areaLabel(a.id) +
										': ' +
										t(('kyceapp.action.' + act.id) as 'kyceapp.action.read')}
									options={choices}
									value={act.choice}
									disabled={busy || a.ceiling === 'never'}
									onchange={(c) => void choose(a.id, act.id, c)}
								/>
							{/each}
						</div>
					</div>
				{/snippet}
			</SettingRow>
		{/each}
	</SettingGroup>
{/if}

<SettingGroup
	id="kyce-trash"
	title={t('kyceapp.trash')}
	desc={t('kyceapp.trash.intro', { days: keepDays })}
>
	{#if trash.length === 0}
		<p class="muted empty">{t('kyceapp.trash.none')}</p>
	{/if}
	{#each trash as e (e.id)}
		<div class="approval">
			<p class="summary">
				<strong>{t(('kyceapp.trash.kind.' + e.kind) as 'kyceapp.trash.kind.calendar')}</strong>
				{e.summary}
			</p>
			<p class="muted">{t('kyceapp.trash.deleted', { date: date(e.deleted) })}</p>
			<div class="actions">
				<button type="button" class="btn" disabled={busy} onclick={() => void restore(e.id)}
					>{t('kyceapp.trash.restore')}</button
				>
			</div>
		</div>
	{/each}
</SettingGroup>

{#if admin}
	<SettingGroup
		id="kyce-instances"
		title={t('kyceapp.instances')}
		desc={t('kyceapp.instances.intro')}
	>
		<KyceInstances onerror={(text) => (error = text)} />
	</SettingGroup>
	<SettingGroup id="kyce-assist" title={t('kyceapp.assist')} desc={t('kyceapp.assist.intro')}>
		<SettingRow icon="home" title={t('kyceapp.assist.account')}>
			<select
				class="field"
				value={assist}
				disabled={busy}
				aria-label={t('kyceapp.assist.account')}
				onchange={(e) => void saveAssist(e.currentTarget.value)}
			>
				<option value="">{t('kyceapp.assist.none')}</option>
				{#each accounts as name (name)}<option value={name}>{name}</option>{/each}
			</select>
		</SettingRow>
		{#if assist}
			<SettingRow
				icon="link"
				title={t('kyceapp.assist.address')}
				desc={t('kyceapp.assist.addressHint')}
			>
				<span class="assist-values">
					{#each assistAddresses as address (address)}<span class="mono">{address}</span>{/each}
				</span>
			</SettingRow>
			<SettingRow icon="key" title={t('kyceapp.assist.key')} desc={t('kyceapp.assist.keyHint')}>
				<span class="assist-values">
					{#if showKey && assistKey}<span class="mono">{assistKey}</span>{/if}
					<span class="assist-buttons">
						<button
							class="btn"
							type="button"
							disabled={!assistKey}
							onclick={() => (showKey = !showKey)}
							>{showKey ? t('kyceapp.assist.hideKey') : t('kyceapp.assist.showKey')}</button
						>
						<button
							class="btn"
							type="button"
							disabled={!assistKey}
							onclick={() => void copy('key', assistKey)}
							>{copied === 'key' ? t('kyceapp.assist.copied') : t('kyceapp.assist.copyKey')}</button
						>
						<button class="btn" type="button" disabled={busy} onclick={() => (renewing = true)}
							>{t('kyceapp.assist.newKey')}</button
						>
					</span>
				</span>
			</SettingRow>
		{/if}
	</SettingGroup>
	{#if renewing}<Dialog
			title={t('kyceapp.assist.newKey')}
			locked={busy}
			onclose={() => (renewing = false)}
			><p>{t('kyceapp.assist.newKeyConfirm')}</p>
			<div class="dialog-actions">
				<button class="btn" disabled={busy} onclick={() => (renewing = false)}
					>{t('common.cancel')}</button
				><button
					class="btn btn-danger"
					disabled={busy}
					onclick={() => void saveAssist(assist, true)}>{t('kyceapp.assist.newKey')}</button
				>
			</div></Dialog
		>{/if}
{/if}

{#if admin && models}
	<SettingGroup id="kyce-models" title={t('kyceapp.models')} desc={t('kyceapp.models.intro')}>
		<KyceModels value={models} disabled={busy} onsave={(m) => void saveModels(m)} />
	</SettingGroup>
{/if}

<style>
	.assist-values {
		display: flex;
		flex-direction: column;
		align-items: flex-end;
		gap: 0.4rem;
		min-width: 0;
	}
	.assist-values .mono {
		overflow-wrap: anywhere;
		text-align: right;
	}
	.assist-buttons {
		display: flex;
		flex-wrap: wrap;
		justify-content: flex-end;
		gap: 0.4rem;
	}
	.empty {
		margin: 0;
		padding: var(--space-2) 0;
	}
	.approval {
		display: grid;
		gap: var(--space-1);
		padding: var(--space-3) 0;
		border-bottom: 1px solid var(--border);
	}
	.approval.wanted {
		outline: 2px solid var(--accent);
		outline-offset: 4px;
		border-radius: var(--radius-sm, 8px);
	}
	.summary {
		margin: 0;
		white-space: pre-wrap;
		overflow-wrap: anywhere;
	}
	.approval .muted {
		margin: 0;
	}
	.actions-grid {
		display: grid;
		grid-template-columns: minmax(6rem, max-content) auto;
		align-items: center;
		gap: var(--space-2) var(--space-3);
		margin-top: var(--space-2);
	}
	.act {
		font-size: var(--text-sm);
	}
	/* Narrow (a phone, a small window): the action above its choice, so
	   that the three choices stay on one line. */
	.actions-wrap {
		container-type: inline-size;
	}
	@container (max-width: 22rem) {
		.actions-grid {
			grid-template-columns: 1fr;
			gap: var(--space-1);
		}
		.actions-grid .act:not(:first-child) {
			margin-top: var(--space-2);
		}
	}
	.actions {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
	}
</style>
