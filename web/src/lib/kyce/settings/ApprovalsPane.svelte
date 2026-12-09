<script lang="ts">
	// Approvals waiting for the person and what Kyce deleted (moved from
	// Einstellungen › Kyce in 1.94). A push about an approval opens this
	// pane with the card marked (?approval=<id>).
	import { api } from '../../api.ts';
	import SettingGroup from '../../components/settings/SettingGroup.svelte';
	import { apiErrorText, t, tOr } from '../../i18n/index.svelte.ts';
	import { longDate, when } from '../logic.ts';
	import { formatTime } from '../../format.ts';
	import type { Approval, TrashEntry } from '../types.ts';

	let { wanted = '' }: { wanted?: string } = $props();

	let approvals = $state<Approval[] | null>(null),
		trash = $state<TrashEntry[] | null>(null),
		keepDays = $state(30),
		busy = $state(false),
		error = $state('');

	function loadApprovals() {
		api.get<{ approvals?: Approval[] }>('/kyce-app/approvals').then(
			(v) => (approvals = (v?.approvals ?? []).filter((a) => !!a?.id)),
			(e) => {
				approvals ??= [];
				error = apiErrorText(e);
			},
		);
	}
	function loadTrash() {
		api.get<{ trash?: TrashEntry[]; keepDays?: number }>('/kyce-app/trash').then(
			(v) => {
				trash = (v?.trash ?? []).filter((e) => !!e?.id);
				keepDays = v?.keepDays || 30;
			},
			(e) => {
				trash ??= [];
				error = apiErrorText(e);
			},
		);
	}
	$effect(() => {
		loadApprovals();
		loadTrash();
	});

	async function decide(id: string, approve: boolean) {
		busy = true;
		error = '';
		try {
			await api.post('/kyce-app/approvals/' + encodeURIComponent(id), { approve });
		} catch (e) {
			error = apiErrorText(e);
		} finally {
			busy = false;
			loadApprovals();
		}
	}
	async function restore(id: string) {
		busy = true;
		error = '';
		try {
			await api.post('/kyce-app/trash/' + encodeURIComponent(id) + '/restore', {});
		} catch (e) {
			error = apiErrorText(e);
		} finally {
			busy = false;
			loadTrash();
		}
	}
	const until = (iso: string | undefined) => {
		const d = when(iso);
		return d ? t('kyceapp.expires', { time: formatTime(d) }) : '';
	};
</script>

{#if error}<p class="notice-error" role="alert">{error}</p>{/if}

<SettingGroup id="kyce-approvals" title={t('kyceapp.approvals')} desc={t('kyce.approvals.intro')}>
	{#if approvals === null}
		<p class="muted" role="status">{t('common.loading')}</p>
	{:else if !approvals.length}
		<p class="muted empty">{t('kyceapp.approvals.none')}</p>
	{/if}
	{#each approvals ?? [] as a (a.id)}
		<div class="card" class:wanted={a.id === wanted}>
			<p class="summary">{a.summary || a.tool || t('kyce.approval.title')}</p>
			{#if until(a.expires)}<p class="muted">{until(a.expires)}</p>{/if}
			<div class="actions">
				<button
					type="button"
					class="btn btn-primary"
					disabled={busy}
					onclick={() => void decide(a.id, true)}>{t('kyce.approval.approve')}</button
				>
				<button type="button" class="btn" disabled={busy} onclick={() => void decide(a.id, false)}
					>{t('kyce.approval.deny')}</button
				>
			</div>
		</div>
	{/each}
</SettingGroup>

<SettingGroup
	id="kyce-trash"
	title={t('kyceapp.trash')}
	desc={t('kyceapp.trash.intro', { days: String(keepDays) })}
>
	{#if trash === null}
		<p class="muted" role="status">{t('common.loading')}</p>
	{:else if !trash.length}
		<p class="muted empty">{t('kyceapp.trash.none')}</p>
	{/if}
	{#each trash ?? [] as e (e.id)}
		<div class="card">
			<p class="summary">
				<strong>{tOr('kyceapp.trash.kind.' + (e.kind ?? ''), t('kyce.trash.thing'))}</strong>
				{e.summary ?? ''}
			</p>
			{#if longDate(e.deleted)}<p class="muted">
					{t('kyceapp.trash.deleted', { date: longDate(e.deleted) })}
				</p>{/if}
			<div class="actions">
				<button type="button" class="btn" disabled={busy} onclick={() => void restore(e.id)}
					>{t('kyceapp.trash.restore')}</button
				>
			</div>
		</div>
	{/each}
</SettingGroup>

<style>
	.empty {
		margin: 0;
		padding: var(--space-2) 0;
	}
	.card {
		display: grid;
		gap: var(--space-1);
		padding: var(--space-3) 0;
		border-bottom: 1px solid var(--border);
	}
	.card.wanted {
		outline: 2px solid var(--accent);
		outline-offset: 4px;
		border-radius: var(--radius-small);
	}
	.card p {
		margin: 0;
	}
	.summary {
		white-space: pre-wrap;
		overflow-wrap: anywhere;
	}
	.actions {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
	}
</style>
