<script lang="ts">
	// Disks that came back with old copies (internal/storage btrfs_returned.go):
	// which ones, and the confirmation that the VMs were checked or restored.
	import { api, type ReturnedDisk, type Volume } from '#lib/api.ts';
	import Dialog from '#lib/components/Dialog.svelte';
	import { oldVms } from '#lib/disk-swap.ts';
	import { formatDateTime } from '#lib/format.ts';
	import { apiErrorText, t } from '#lib/i18n/index.svelte.ts';
	import { refreshStorage } from '#lib/storage.svelte.ts';

	type Props = { volume: Volume; canAdminister: boolean };
	let { volume, canAdminister }: Props = $props();

	const disks = $derived(volume.returned ?? []);
	const open = $derived(oldVms(volume));
	/** What the dialog shows; only that is confirmed. */
	let asked = $state<ReturnedDisk[] | null>(null);
	let busy = $state(false);
	let error = $state('');

	/** The disk shown in the dialog that orders its rebuild. */
	let clearing = $state<ReturnedDisk | null>(null);
	const rebuild = $derived(volume.rebuild);
	const canRebuild = $derived(canAdminister && !rebuild && disks.length === 1);

	const time = (at: string) => formatDateTime(new Date(at));
	const label = (d: { id: string; model: string; serial: string }) =>
		[d.model, d.serial, t('storage.rebuild.id', { id: d.id })].filter(Boolean).join(' · ');
	const line = (d: ReturnedDisk) =>
		t(d.checked ? 'storage.old.diskChecked' : 'storage.old.disk', {
			disk: [d.model, d.serial].filter(Boolean).join(' · ') || `#${d.id}`,
			time: time(d.found),
			checked: d.checked ? time(d.checked) : '',
		});

	const path = $derived(`/storage/volumes/${encodeURIComponent(volume.name)}/returned`);

	async function run(action: () => Promise<unknown>) {
		if (busy) return;
		busy = true;
		error = '';
		try {
			await action();
			await refreshStorage();
			asked = clearing = null;
		} catch (err) {
			error = apiErrorText(err);
		}
		busy = false;
	}
	const confirm = () =>
		run(() => api.post(path, { disks: (asked ?? []).map(({ id, found }) => ({ id, found })) }));
	const order = () =>
		run(async () => {
			if (!clearing) return;
			const { id, found } = clearing;
			await api.post(`${path}/rebuild`, { disk: { id, found } });
		});
	const takeBack = () => run(() => api.delete(`${path}/rebuild`));
</script>

{#snippet list(shown: ReturnedDisk[])}
	<ul>
		{#each shown as disk (disk.id + disk.found)}<li>{line(disk)}</li>{/each}
	</ul>
{/snippet}

{#snippet rebuildButton()}
	{#if canRebuild}<button
			type="button"
			class="btn"
			onclick={() => {
				error = '';
				clearing = disks[0];
			}}>{t('storage.rebuild.action')}</button
		>{/if}
{/snippet}

{#if rebuild}
	{@const waiting = rebuild.state === 'asked'}
	<div class="notice-warn note" role="status">
		<strong
			>{t(waiting ? 'storage.rebuild.askedTitle' : 'storage.rebuild.runningTitle', {
				volume: volume.name,
			})}</strong
		>
		<p>{label(rebuild)}</p>
		<p>
			{t(waiting ? 'storage.rebuild.asked' : 'storage.rebuild.running', {
				time: time(rebuild.asked),
			})}
		</p>
		{#if canAdminister && rebuild.state !== 'erased'}<div>
				<button type="button" class="btn" disabled={busy} onclick={takeBack}
					>{t('storage.rebuild.cancel')}</button
				>
			</div>{/if}
		{#if error && !clearing && !asked}<p class="notice-error" role="alert">{error}</p>{/if}
	</div>
{/if}

{#if open}
	<div class="notice-warn note">
		<strong>{t('storage.old.title', { volume: volume.name })}</strong>
		<p>{t(disks.length > 1 ? 'storage.old.noteMany' : 'storage.old.note')}</p>
		{@render list(disks)}
		{#if canAdminister}<div class="actions">
				<button
					type="button"
					class="btn"
					onclick={() => {
						error = '';
						asked = disks;
					}}>{t('storage.old.confirm')}</button
				>
				{@render rebuildButton()}
			</div>{/if}
	</div>
{:else}
	<div class="earlier">
		<span>{t('storage.old.earlier')}</span>
		{@render list(disks)}
		{@render rebuildButton()}
	</div>
{/if}

{#if clearing}
	<Dialog title={t('storage.rebuild.title')} locked={busy} onclose={() => (clearing = null)}>
		<div class="body">
			<p>
				{t('storage.rebuild.disk')}<br /><strong>{label(clearing)}</strong>
			</p>
			<p>{t('storage.rebuild.when')}</p>
			<p class="notice-warn">{t('storage.rebuild.risk')}</p>
			<p>{t('storage.rebuild.vms')}</p>
			{#if error}<p class="notice-error" role="alert">{error}</p>{/if}
			<div class="dialog-actions">
				<button type="button" class="btn" disabled={busy} onclick={() => (clearing = null)}
					>{t('common.cancel')}</button
				>
				<button type="button" class="btn btn-danger" disabled={busy} onclick={order}
					>{t('storage.rebuild.action')}</button
				>
			</div>
		</div>
	</Dialog>
{/if}

{#if asked}
	<Dialog
		title={t('storage.old.confirmTitle', { volume: volume.name })}
		locked={busy}
		onclose={() => (asked = null)}
	>
		<div class="body">
			{@render list(asked)}
			<p>{t('storage.old.confirmText')}</p>
			<p class="notice-warn">{t('storage.old.confirmDisk')}</p>
			{#if error}<p class="notice-error" role="alert">{error}</p>{/if}
			<div class="dialog-actions">
				<button type="button" class="btn" disabled={busy} onclick={() => (asked = null)}
					>{t('common.cancel')}</button
				>
				<button type="button" class="btn btn-warn" disabled={busy} onclick={confirm}
					>{t('storage.old.confirm')}</button
				>
			</div>
		</div>
	</Dialog>
{/if}

<style>
	.note,
	.body {
		display: flex;
		flex-direction: column;
		gap: var(--space-3);
	}
	.actions {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
	}
	ul {
		margin: 0;
		padding-left: 1.2em;
		overflow-wrap: anywhere;
	}
	.earlier {
		font-size: var(--text-base);
		color: var(--muted);
	}
</style>
