<script lang="ts">
	// 1.94: Kyce's state for the person – the emergency stop of the account
	// (PUT /kyce/stop: ends every run and keeps Kyce, its schedules and Home
	// Assistant still until switched on again) as one plain button with its
	// state in words, the NAS-wide stop of an administrator, and the models
	// the administrator chose (read only).
	import SettingGroup from '../../components/settings/SettingGroup.svelte';
	import SettingRow from '../../components/settings/SettingRow.svelte';
	import { formatNumber } from '../../format.ts';
	import { apiErrorText, t, tOr } from '../../i18n/index.svelte.ts';
	import { session } from '../../session.svelte.ts';
	import { kyce, setStopped } from '../store.svelte.ts';
	import type { ModelChoice } from '../types.ts';

	const admin = $derived(['owner', 'admin'].includes(session.data?.user?.role ?? ''));
	const cur = $derived(kyce.state);
	let busy = $state(false),
		error = $state('');

	async function toggle(stopped: boolean) {
		busy = true;
		error = '';
		try {
			await setStopped(stopped);
		} catch (e) {
			error = apiErrorText(e);
		} finally {
			busy = false;
		}
	}
	function modelText(m: ModelChoice | undefined): string {
		if (!m?.name) return t('kyce.model.none');
		const parts = [m.name];
		if (m.context) parts.push(t('kyce.model.context', { n: formatNumber(m.context) }));
		if (m.think)
			parts.push(t('kyce.model.think', { level: tOr('kyceapp.think.' + m.think, m.think) }));
		return parts.join(' · ');
	}
</script>

{#if kyce.stateError}<p class="notice-error" role="alert">{kyce.stateError}</p>{/if}
{#if !cur && !kyce.stateError}<p class="muted" role="status">{t('common.loading')}</p>{/if}
{#if cur}
	<SettingGroup id="kyce-stop" title={t('kyce.stop.title')} desc={t('kyce.stop.intro')}>
		<div class="stop" class:off={cur.stopped}>
			<p class="state" role="status">
				<span class="mark" aria-hidden="true"></span>
				<strong>{cur.stopped ? t('kyce.stop.isStopped') : t('kyce.stop.isOn')}</strong>
			</p>
			<p class="muted">{cur.stopped ? t('kyce.stop.stoppedText') : t('kyce.stop.onText')}</p>
			{#if error}<p class="notice-error" role="alert">{error}</p>{/if}
			<div>
				{#if cur.stopped}
					<button
						type="button"
						class="btn btn-primary"
						disabled={busy || cur.off}
						onclick={() => void toggle(false)}>{t('kyce.stop.resume')}</button
					>
				{:else}
					<button
						type="button"
						class="btn btn-danger"
						disabled={busy || cur.off}
						onclick={() => void toggle(true)}>{t('kyce.stop.stop')}</button
					>
				{/if}
			</div>
		</div>
		{#if cur.off}
			<p class="notice-warn">{t('kyce.blocked.off')}</p>
		{/if}
		{#if cur.adminStopped}
			<p class="notice-warn">{t('kyce.stop.adminStopped')}</p>
		{/if}
		{#if admin}
			<SettingRow
				icon="gear"
				title={t('kyce.stop.nas')}
				desc={cur.adminStopped ? t('kyce.stop.nasStopped') : t('kyce.stop.nasOn')}
				href="/settings/kyce#kyce-nas-stop"
			/>
		{/if}
	</SettingGroup>

	<SettingGroup id="kyce-model" title={t('kyce.model.title')} desc={t('kyce.model.intro')}>
		<SettingRow icon="chip" title={t('kyceapp.model.text')} summary={modelText(cur.models?.text)} />
		<SettingRow
			icon="image"
			title={t('kyceapp.model.image')}
			summary={modelText(cur.models?.image)}
		/>
		{#if admin}
			<SettingRow icon="gear" title={t('kyce.model.change')} href="/settings/kyce#kyce-models" />
		{/if}
	</SettingGroup>
{/if}

<style>
	.stop {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
		padding: var(--space-3);
		border: 1px solid var(--border);
		border-radius: var(--radius-tile);
		background: var(--surface);
		margin-bottom: var(--space-2);
	}
	.stop p {
		margin: 0;
		overflow-wrap: break-word;
	}
	.state {
		display: flex;
		align-items: center;
		gap: var(--space-2);
	}
	.mark {
		flex: none;
		width: 12px;
		height: 12px;
		border-radius: 50%;
		background: var(--status-ok);
	}
	.off .mark {
		border-radius: 2px;
		background: var(--status-error);
	}
</style>
