<script lang="ts">
	// 1.49 (PLAN 133): "Teilen …" of an own calendar, reminder list or the
	// address book. A sheet (on the phone from below) with the other
	// accounts of this TitanOS as grouped rows; each row its name and the
	// choice "Nicht geteilt" · "Ansehen" · "Ansehen und bearbeiten" (a
	// native select: the long label never cuts, it goes under the name when
	// the row is narrow). "Speichern" puts the list; "Teilen beenden …" asks
	// in a plain confirm dialog (never typing a name). The state is said in
	// words, never only by colour.
	import Dialog from '#lib/components/Dialog.svelte';
	import Icon from '#lib/components/Icon.svelte';
	import { apiErrorText, t } from '#lib/i18n/index.svelte.ts';
	import {
		endShares,
		grantsOf,
		loadGrants,
		loadShareAccounts,
		rightsOf,
		saveGrants,
		type ShareKind,
		type ShareRight,
	} from './share.ts';

	type Props = {
		kind: ShareKind;
		/** The own collection's id and name. */
		id: string;
		name: string;
		onclose: () => void;
		/** The grants changed (the lists reload their marks). */
		onchanged?: (count: number) => void;
	};
	let { kind, id, name, onclose, onchanged }: Props = $props();

	let accounts = $state<string[]>([]);
	let rights = $state<Record<string, ShareRight>>({});
	let stored = $state(0);
	let loading = $state(true);
	let busy = $state(false);
	let error = $state('');
	let saved = $state(false);
	let confirmEnd = $state(false);

	async function load() {
		loading = true;
		error = '';
		try {
			const [list, grants] = await Promise.all([loadShareAccounts(kind), loadGrants(kind, id)]);
			accounts = list;
			rights = rightsOf(list, grants);
			stored = grants.length;
		} catch (err) {
			error = apiErrorText(err);
		} finally {
			loading = false;
		}
	}
	$effect(() => {
		void kind;
		void id;
		void load();
	});

	async function save(e: SubmitEvent) {
		e.preventDefault();
		busy = true;
		error = '';
		saved = false;
		try {
			const grants = await saveGrants(kind, id, grantsOf(rights));
			rights = rightsOf(accounts, grants);
			stored = grants.length;
			saved = true;
			onchanged?.(stored);
		} catch (err) {
			error = apiErrorText(err);
		} finally {
			busy = false;
		}
	}

	async function end() {
		busy = true;
		error = '';
		try {
			await endShares(kind, id);
			rights = rightsOf(accounts, []);
			stored = 0;
			confirmEnd = false;
			onchanged?.(0);
		} catch (err) {
			error = apiErrorText(err);
			confirmEnd = false;
		} finally {
			busy = false;
		}
	}

	const status = $derived(
		stored === 0
			? t('pimshare.status.none')
			: stored === 1
				? t('pimshare.with.one')
				: t('pimshare.with.other', { n: stored }),
	);
	const intro = $derived(
		kind === 'tasks'
			? t('pimshare.intro.tasks')
			: kind === 'contacts'
				? t('pimshare.intro.contacts')
				: kind === 'notes-note'
					? t('notes.shareIntro.note')
					: kind === 'notes-folder'
						? t('notes.shareIntro.folder')
						: t('pimshare.intro.calendar'),
	);
	const rightLabel = (r: ShareRight) =>
		r === 'write' && kind.startsWith('notes-')
			? t('notes.right.write')
			: r === 'write'
				? t('pimshare.right.write')
				: r === 'read'
					? t('pimshare.right.read')
					: t('pimshare.right.none');
</script>

{#if confirmEnd}
	<Dialog
		title={t('pimshare.endTitle', { name })}
		locked={busy}
		onclose={() => (confirmEnd = false)}
	>
		<p class="lead">
			{kind.startsWith('notes-') ? t('notes.endText', { name }) : t('pimshare.endText', { name })}
		</p>
		<div class="dialog-actions">
			<button type="button" class="btn" disabled={busy} onclick={() => (confirmEnd = false)}
				>{t('common.cancel')}</button
			>
			<button
				type="button"
				class="btn btn-danger"
				disabled={busy}
				onclick={end}
				data-share-end-confirm>{t('pimshare.endConfirm')}</button
			>
		</div>
	</Dialog>
{:else}
	<Dialog title={t('pimshare.title', { name })} locked={busy} {onclose}>
		<form class="share" onsubmit={save} data-share-sheet={kind}>
			<p class="lead">{intro}</p>
			{#if kind === 'contacts'}<p class="note">{t('pimshare.iphoneBook')}</p>{/if}
			<p class="status" role="status" data-share-status>
				<Icon name="users" size={16} /><span>{status}</span>
			</p>
			<h3 class="gh" id="share-accounts-{kind}">{t('pimshare.accounts')}</h3>
			{#if loading}
				<p class="muted" role="status">{t('common.loading')}</p>
			{:else if !accounts.length && !error}
				<p class="muted">{t('pimshare.noAccounts')}</p>
			{:else}
				<ul class="group" aria-labelledby="share-accounts-{kind}">
					{#each accounts as a (a)}
						<li class="row" data-share-account={a}>
							<span class="who"
								><span class="ic" aria-hidden="true"><Icon name="person" size={18} /></span><span
									class="name">{a}</span
								></span
							>
							<select
								class="field"
								aria-label={t('pimshare.rightOf', { name: a })}
								bind:value={rights[a]}
								disabled={busy}
								onchange={() => (saved = false)}
							>
								{#each ['none', 'read', 'write'] as const as r (r)}
									<option value={r}>{rightLabel(r)}</option>
								{/each}
							</select>
						</li>
					{/each}
				</ul>
				<p class="note">
					{kind.startsWith('notes-') ? t('notes.rightsNote') : t('pimshare.rightsNote')}
				</p>
			{/if}
			{#if error}<p class="notice-error" role="alert">{error}</p>{/if}
			{#if saved}<p class="saved" role="status">{t('pimshare.saved')}</p>{/if}
			<div class="dialog-actions">
				<button type="button" class="btn" disabled={busy} onclick={onclose}
					>{t('pimshare.close')}</button
				>
				{#if stored > 0}
					<button
						type="button"
						class="btn btn-danger end"
						disabled={busy}
						onclick={() => (confirmEnd = true)}
						data-share-end>{t('pimshare.end')}</button
					>
				{/if}
				<button
					type="submit"
					class="btn btn-primary"
					disabled={busy || loading || !accounts.length}
					data-share-save>{t('pimshare.save')}</button
				>
			</div>
		</form>
	</Dialog>
{/if}

<style>
	.share {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
		min-width: 0;
	}
	.lead,
	.note,
	.status,
	.saved {
		margin: 0;
		overflow-wrap: break-word;
	}
	/* On the dialog's glass the muted grey loses its contrast: the notes
	   keep the text colour, smaller. */
	.note {
		color: var(--text);
		font-size: var(--text-sm);
	}
	.status {
		display: flex;
		align-items: center;
		gap: var(--space-1-5);
		font-weight: 600;
	}
	.gh {
		margin: var(--space-2) 0 0;
		color: var(--text);
		font-size: var(--text-sm);
		font-weight: 600;
	}
	.group {
		margin: 0;
		padding: 0;
		list-style: none;
		border-radius: var(--srow-radius, 12px);
		background: var(--srow-bg);
		overflow: clip;
	}
	.row {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		justify-content: space-between;
		gap: var(--space-1) var(--space-3);
		min-height: 52px;
		padding: var(--space-2) var(--space-3);
	}
	.row + .row {
		border-top: 1px solid var(--srow-line);
	}
	.who {
		display: flex;
		align-items: center;
		gap: var(--space-2);
		min-width: 0;
		flex: 1 1 8rem;
	}
	.ic {
		flex: none;
		display: grid;
		place-items: center;
		width: 30px;
		height: 30px;
		border-radius: 8px;
		background: var(--icon-square-blue, var(--accent));
		color: var(--on-icon-square, #fff);
	}
	.name {
		min-width: 0;
		/* An account name breaks only when it does not fit at all (at its
		   hyphens first), never at any letter. */
		overflow-wrap: break-word;
		font-weight: 600;
	}
	.row select {
		flex: 0 1 auto;
		max-width: 100%;
		min-height: 40px;
		/* 1.56 (owner 30.11.2026, "schwarze Balken"): the choice in the glass
		   tone of the dialog, not the page's opaque background. */
		background: color-mix(in srgb, var(--text) 9%, transparent);
		border-color: color-mix(in srgb, var(--text) 14%, transparent);
	}
	.saved {
		color: var(--text);
	}
	.end {
		margin-right: auto;
	}
</style>
