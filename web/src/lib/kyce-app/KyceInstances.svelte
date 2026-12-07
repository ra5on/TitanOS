<script lang="ts">
	// Administrators install, start, stop and remove the Kyce instance of
	// every account. Removing deletes Kyce's data: a plain dialog asks, the
	// page sends the account's name as confirm itself (nobody types it).
	import { api } from '#lib/api.ts';
	import Dialog from '#lib/components/Dialog.svelte';
	import SettingRow from '#lib/components/settings/SettingRow.svelte';
	import { apiErrorText, t } from '#lib/i18n/index.svelte.ts';
	import { stateLabel, type Instance } from './kyce-app.ts';

	let { onerror }: { onerror: (text: string) => void } = $props();
	let accounts = $state<{ name: string; role: string }[]>([]),
		instances = $state<Instance[]>([]),
		ready = $state(true),
		reason = $state(''),
		busy = $state(''),
		removing = $state<string | null>(null);

	const fail = (e: unknown) => onerror(apiErrorText(e, { detail: true }));
	function load() {
		api
			.get<{ instances: Instance[]; ready?: boolean; reason?: string }>('/kyce-app/instances')
			.then((v) => {
				instances = v.instances ?? [];
				ready = v.ready ?? false;
				reason = v.reason ?? '';
			}, fail);
		api.get<{ name: string; role: string }[]>('/users').then((v) => (accounts = v ?? []), fail);
	}
	$effect(load);
	const of = (name: string) => instances.find((i) => i.account === name);
	// Accounts without an instance first by name, then those listed that no
	// longer have an account (removed once Docker runs).
	const rows = $derived([
		...accounts.map((a) => a.name),
		...instances.map((i) => i.account).filter((n) => !accounts.some((a) => a.name === n)),
	]);
	async function act(account: string, action: string) {
		busy = account;
		try {
			await api.post('/kyce-app/instances/' + encodeURIComponent(account), {
				action,
				...(action === 'remove' ? { confirm: account } : {}),
			});
			removing = null;
		} catch (e) {
			fail(e);
		} finally {
			busy = '';
			load();
		}
	}
</script>

{#if !ready && reason}
	<p class="notice-warn" role="status">{t(('error.' + reason) as 'error.kyce_not_ready')}</p>
{/if}
{#each rows as name (name)}
	{@const inst = of(name)}
	<SettingRow icon="users" title={name}>
		{#snippet description()}
			<p>{inst ? stateLabel(inst) : t('kyceapp.instance.notInstalled')}</p>
			{#if inst?.update}<p>{t('kyceapp.instance.updateReady')}</p>{/if}
			{#if inst?.error}<p class="notice-error">{inst.error}</p>{/if}
		{/snippet}
		<div class="actions">
			{#if !inst}
				<button
					type="button"
					class="btn"
					disabled={!!busy || !ready}
					onclick={() => void act(name, 'install')}>{t('kyceapp.instance.install')}</button
				>
			{:else}
				{#if inst.update}
					<button
						type="button"
						class="btn"
						disabled={!!busy || !ready}
						onclick={() => void act(name, 'install')}>{t('kyceapp.instance.update')}</button
					>
				{/if}
				{#if inst.stopped}
					<button
						type="button"
						class="btn"
						disabled={!!busy}
						onclick={() => void act(name, 'start')}>{t('kyceapp.instance.start')}</button
					>
				{:else}
					<button
						type="button"
						class="btn btn-warn"
						disabled={!!busy}
						onclick={() => void act(name, 'stop')}>{t('kyceapp.instance.stop')}</button
					>
				{/if}
				<button
					type="button"
					class="btn btn-danger"
					disabled={!!busy}
					onclick={() => (removing = name)}>{t('kyceapp.instance.remove')}</button
				>
			{/if}
		</div>
	</SettingRow>
{/each}

{#if removing}
	<Dialog title={t('kyceapp.instance.remove')} locked={!!busy} onclose={() => (removing = null)}>
		<p>{t('kyceapp.instance.removeConfirm', { name: removing })}</p>
		<div class="dialog-actions">
			<button class="btn" disabled={!!busy} onclick={() => (removing = null)}
				>{t('common.cancel')}</button
			><button
				class="btn btn-danger"
				disabled={!!busy}
				onclick={() => removing && void act(removing, 'remove')}
				>{t('kyceapp.instance.remove')}</button
			>
		</div>
	</Dialog>
{/if}

<style>
	.actions {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
	}
</style>
