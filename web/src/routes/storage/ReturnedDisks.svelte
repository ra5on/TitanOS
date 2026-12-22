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

	const time = (at: string) => formatDateTime(new Date(at));
	const line = (d: ReturnedDisk) =>
		t(d.checked ? 'storage.old.diskChecked' : 'storage.old.disk', {
			disk: [d.model, d.serial].filter(Boolean).join(' · ') || `#${d.id}`,
			time: time(d.found),
			checked: d.checked ? time(d.checked) : '',
		});

	async function confirm() {
		if (busy || !asked) return;
		busy = true;
		error = '';
		try {
			await api.post(`/storage/volumes/${encodeURIComponent(volume.name)}/returned`, {
				disks: asked.map(({ id, found }) => ({ id, found })),
			});
			await refreshStorage();
			asked = null;
		} catch (err) {
			error = apiErrorText(err);
		}
		busy = false;
	}
</script>

{#snippet list(shown: ReturnedDisk[])}
	<ul>
		{#each shown as disk (disk.id + disk.found)}<li>{line(disk)}</li>{/each}
	</ul>
{/snippet}

{#if open}
	<div class="notice-warn note">
		<strong>{t('storage.old.title', { volume: volume.name })}</strong>
		<p>{t(disks.length > 1 ? 'storage.old.noteMany' : 'storage.old.note')}</p>
		{@render list(disks)}
		{#if canAdminister}<div>
				<button
					type="button"
					class="btn"
					onclick={() => {
						error = '';
						asked = disks;
					}}>{t('storage.old.confirm')}</button
				>
			</div>{/if}
	</div>
{:else}
	<div class="earlier">
		<span>{t('storage.old.earlier')}</span>
		{@render list(disks)}
	</div>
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
