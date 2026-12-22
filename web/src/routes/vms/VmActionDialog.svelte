<script lang="ts" module>
	export type VmDialogKind = 'remove' | 'poweroff' | 'paste' | 'startold';
	export type VmDialogDraft = { deleteDisks: boolean; text: string };
</script>

<script lang="ts">
	// Removing a VM, forcing it off, starting one whose disks may be old, or pasting text into its screen.
	import type { VM } from '#lib/api.ts';
	import Dialog from '#lib/components/Dialog.svelte';
	import { t } from '#lib/i18n/index.svelte.ts';
	import { vmLabel } from '#lib/vm-name.ts';
	import { problem, type Problem } from './vm-page.ts';

	type Props = {
		kind: VmDialogKind;
		vm: VM;
		onclose: () => void;
		/** Does the work; the dialog shows what fails. */
		onsubmit: (draft: VmDialogDraft) => Promise<void>;
	};
	let { kind, vm, onclose, onsubmit }: Props = $props();

	let draft = $state<VmDialogDraft>({ deleteDisks: false, text: '' });
	let busy = $state(false);
	let error = $state<Problem | null>(null);

	// Runs only from the dialog's button, never from Enter in the form.
	async function submit() {
		if (busy) return;
		busy = true;
		error = null;
		try {
			await onsubmit(draft);
		} catch (err) {
			error = problem(err);
		} finally {
			busy = false;
		}
	}
</script>

<Dialog title={t(`vms.dialog.${kind}`, { name: vmLabel(vm) })} locked={busy} {onclose}>
	<form onsubmit={(event) => event.preventDefault()}>
		{#if kind === 'remove'}
			<p class="text">{t('vms.removeText')}</p>
			<label class="check"
				><input type="checkbox" bind:checked={draft.deleteDisks} disabled={busy} /><span
					>{t('vms.deleteDisks')}</span
				></label
			>
			{#if draft.deleteDisks}
				<p class="notice-error">
					{t('vms.deleteDisksWarning', {
						disks:
							vm.disks
								.filter((disk) => !disk.path)
								.map((disk) => disk.file)
								.join(', ') || '–',
					})}
				</p>
			{/if}
		{:else if kind === 'poweroff'}
			<p class="text">{t('vms.poweroffText')}</p>
		{:else if kind === 'startold'}
			<p class="notice-warn">{t('vms.oldDisksWarning')}</p>
		{:else if kind === 'paste'}
			<p class="text" id="vm-paste-text">{t('vms.pasteText')}</p>
			<!-- svelte-ignore a11y_autofocus -->
			<textarea
				class="field mono"
				rows="5"
				bind:value={draft.text}
				spellcheck="false"
				autofocus
				aria-labelledby="vm-paste-text"></textarea>
		{/if}
		{#if error}
			<div class="notice-error" role="alert">
				{error.text}{#if error.detail}<pre>{error.detail}</pre>{/if}
			</div>
		{/if}
		<div class="dialog-actions">
			<button type="button" class="btn" disabled={busy} onclick={onclose}
				>{t('common.cancel')}</button
			>
			<button
				type="button"
				class="btn {kind === 'paste'
					? 'btn-primary'
					: kind === 'remove' && draft.deleteDisks
						? 'btn-danger'
						: 'btn-warn'}"
				disabled={busy}
				onclick={submit}>{t(`vms.submit.${kind}`)}</button
			>
		</div>
	</form>
</Dialog>

<style>
	form {
		display: flex;
		flex-direction: column;
		gap: 14px;
	}
	label {
		display: flex;
		flex-direction: column;
		gap: var(--space-1-5);
		font-size: var(--text-base);
	}
	.check {
		flex-direction: row;
		align-items: center;
		gap: var(--space-2-5);
		font-size: var(--text-md);
	}
	.check span {
		color: var(--text);
	}
	.check input {
		width: 18px;
		height: 18px;
		margin: 0;
	}
	.text {
		font-size: var(--text-md);
	}
	textarea {
		height: auto;
		padding: var(--space-2-5) var(--space-3);
		font-size: var(--text-base);
	}
	pre {
		margin: var(--space-2) 0 0;
		font-family: var(--font-mono);
		font-size: var(--text-sm);
		white-space: pre-wrap;
		word-break: break-word;
	}
</style>
