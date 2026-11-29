<script lang="ts">
	// 1.49 (PLAN 133): a collection another account shared with this one –
	// whose it is, what this account may do there, and "Aus meiner Ansicht
	// entfernen …" behind a plain confirm (nothing of the owner's is
	// deleted; the owner shares it again to bring it back). Name, colour,
	// deleting and sharing stay the owner's.
	import Dialog from '#lib/components/Dialog.svelte';
	import Icon from '#lib/components/Icon.svelte';
	import { apiErrorText, t } from '#lib/i18n/index.svelte.ts';
	import { endShares, type ShareKind } from './share.ts';

	type Props = {
		kind: ShareKind;
		id: string;
		name: string;
		owner: string;
		readOnly: boolean;
		onclose: () => void;
		/** The account left it (the lists reload). */
		onleft: () => void;
	};
	let { kind, id, name, owner, readOnly, onclose, onleft }: Props = $props();

	let busy = $state(false);
	let error = $state('');
	let confirm = $state(false);

	async function leave() {
		busy = true;
		error = '';
		try {
			await endShares(kind, id);
			onleft();
			onclose();
		} catch (err) {
			error = apiErrorText(err);
			confirm = false;
		} finally {
			busy = false;
		}
	}
</script>

{#if confirm}
	<Dialog
		title={t('pimshare.leaveTitle', { name })}
		locked={busy}
		onclose={() => (confirm = false)}
	>
		<p class="text">{t('pimshare.leaveText', { name, owner })}</p>
		<div class="dialog-actions">
			<button type="button" class="btn" disabled={busy} onclick={() => (confirm = false)}
				>{t('common.cancel')}</button
			>
			<button
				type="button"
				class="btn btn-danger"
				disabled={busy}
				onclick={leave}
				data-leave-confirm>{t('pimshare.leaveConfirm')}</button
			>
		</div>
	</Dialog>
{:else}
	<Dialog title={name} locked={busy} {onclose}>
		<div class="info" data-shared-dialog={kind}>
			<p class="who">
				<Icon name="users" size={16} /><span>{t('pimshare.shared.head', { name: owner })}</span>
			</p>
			<p class="text">{readOnly ? t('pimshare.shared.canRead') : t('pimshare.shared.canWrite')}</p>
			<p class="text note">{t('pimshare.shared.ownerOnly', { name: owner })}</p>
			{#if kind === 'contacts'}<p class="text note">{t('pimshare.iphoneBook')}</p>{/if}
		</div>
		{#if error}<p class="notice-error" role="alert">{error}</p>{/if}
		<div class="dialog-actions">
			<button type="button" class="btn" disabled={busy} onclick={onclose}
				>{t('pimshare.close')}</button
			>
			<button
				type="button"
				class="btn btn-danger leave"
				disabled={busy}
				onclick={() => (confirm = true)}
				data-leave>{t('pimshare.leave')}</button
			>
		</div>
	</Dialog>
{/if}

<style>
	.info {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
		margin-bottom: var(--space-3);
	}
	.text,
	.who {
		margin: 0;
		overflow-wrap: break-word;
	}
	.who {
		display: flex;
		align-items: center;
		gap: var(--space-1-5);
		font-weight: 600;
	}
	.note {
		font-size: var(--text-sm);
	}
	.leave {
		margin-right: auto;
	}
</style>
