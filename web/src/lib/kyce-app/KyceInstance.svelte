<script lang="ts">
	// The person's own Kyce instance (docs/KYCE-APP.md "Instanz je Konto"):
	// its state, open it while it runs, and the emergency stop. A stop an
	// administrator set stays until an administrator lifts it.
	import { api } from '#lib/api.ts';
	import SettingRow from '#lib/components/settings/SettingRow.svelte';
	import { apiErrorText, t } from '#lib/i18n/index.svelte.ts';
	import { stateLabel, type Instance } from './kyce-app.ts';

	let { onerror }: { onerror: (text: string) => void } = $props();
	let instance = $state<Instance | null>(null),
		loaded = $state(false),
		busy = $state(false);

	function load() {
		api.get<{ instance?: Instance }>('/kyce-app/mine/instance').then(
			(v) => {
				instance = v.instance ?? null;
				loaded = true;
			},
			(e) => onerror(apiErrorText(e, { detail: true })),
		);
	}
	$effect(load);
	async function set(start: boolean) {
		busy = true;
		try {
			instance = (
				await api.post<{ instance: Instance }>('/kyce-app/mine/' + (start ? 'start' : 'stop'), {})
			).instance;
		} catch (e) {
			onerror(apiErrorText(e, { detail: true }));
		} finally {
			busy = false;
		}
	}
</script>

{#if loaded}
	<SettingRow icon="sparkle" title={t('kyceapp.instance.mine')}>
		{#snippet description()}
			<p>
				{instance ? stateLabel(instance) : t('kyceapp.instance.none')}
			</p>
			{#if instance?.stopped === 'admin'}<p>{t('error.kyce_admin_stop')}</p>{/if}
			{#if instance?.error}<p class="notice-error">{instance.error}</p>{/if}
		{/snippet}
		{#if instance}
			<div class="actions">
				{#if instance.url && instance.state === 'running'}
					<a class="btn btn-primary" href={instance.url} target="_blank" rel="noopener"
						>{t('kyceapp.instance.open')}</a
					>
				{/if}
				{#if instance.stopped}
					<button
						type="button"
						class="btn"
						disabled={busy || instance.stopped === 'admin'}
						onclick={() => void set(true)}>{t('kyceapp.instance.start')}</button
					>
				{:else}
					<button type="button" class="btn btn-warn" disabled={busy} onclick={() => void set(false)}
						>{t('kyceapp.instance.stop')}</button
					>
				{/if}
			</div>
		{/if}
	</SettingRow>
{/if}

<style>
	.actions {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
	}
</style>
