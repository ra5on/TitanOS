<script lang="ts">
	// 1.92 (docs/KYCE-APP.md, owner 07.12.2026): Kyce as an app per account.
	// Every person chooses per area what their Kyce does below the ceiling
	// of the administrator – auto (default: "Agent heißt, er macht es"), ask
	// or never – and approves the changes that wait for them. Administrators
	// also choose the models of the NAS's Ollama app here.
	import { page } from '$app/state';
	import { api } from '#lib/api.ts';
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
		api.get<{ models: Models; assist?: string }>('/kyce-app/settings').then((v) => {
			models = v.models ?? emptyModels();
			assist = v.assist ?? '';
		}, fail);
		api
			.get<{ name: string }[]>('/users')
			.then((v) => (accounts = (v ?? []).map((a) => a.name)), fail);
	});
	// Whose Kyce answers Home Assistant's questions ("" none).
	let assist = $state(''),
		accounts = $state<string[]>([]);
	async function saveAssist(next: string) {
		busy = true;
		error = '';
		try {
			assist =
				(await api.put<{ assist?: string }>('/kyce-app/settings', { assist: next })).assist ?? '';
		} catch (e) {
			fail(e);
		} finally {
			busy = false;
		}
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
	</SettingGroup>
{/if}

{#if admin && models}
	<SettingGroup id="kyce-models" title={t('kyceapp.models')} desc={t('kyceapp.models.intro')}>
		<KyceModels value={models} disabled={busy} onsave={(m) => void saveModels(m)} />
	</SettingGroup>
{/if}

<style>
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
	.actions {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
	}
</style>
