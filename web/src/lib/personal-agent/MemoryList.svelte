<script lang="ts">
	// 1.59 (PLAN §145, owner: "einzelne Gedächtniseinträge"; decision "Liste
	// mit Herkunft"): one row per entry with "von dir" or "vom Agenten" and
	// its date, change in place, delete with a plain question, search and
	// "Hinzufügen". The words of an entry wrap whole, nothing is cut.
	// 1.83 (AP H.1, H.4): pinned entries go into every answer (the others
	// when they fit the question); an entry from foreign content (kept only
	// after the person's approval) says so.
	import { onMount } from 'svelte';
	import Icon from '#lib/components/Icon.svelte';
	import Dialog from '#lib/components/Dialog.svelte';
	import { formatDateTime } from '#lib/format.ts';
	import { apiErrorText, t, type MessageKey } from '#lib/i18n/index.svelte.ts';
	import {
		addMemory,
		changeMemory,
		deleteMemory,
		getMemory,
		pinMemory,
		type MemoryEntry,
	} from './api.ts';
	const m = (key: string, v?: Record<string, string | number>) =>
		t(('pa.mem.' + key) as MessageKey, v);
	let entries = $state<MemoryEntry[] | null>(null);
	let error = $state('');
	let query = $state('');
	let fresh = $state('');
	let editing = $state('');
	let draft = $state('');
	let busy = $state(false);
	let askDelete = $state<MemoryEntry | null>(null);
	onMount(() => {
		void getMemory()
			.then(
				(v) =>
					(entries =
						v.entries ??
						(v.items ?? []).map((text, i) => ({
							id: 'i' + i,
							text,
							from: 'you',
							created: '',
							updated: '',
						}))),
			)
			.catch((e) => (error = apiErrorText(e)));
	});
	const shown = $derived(
		(entries ?? []).filter(
			(e) => !query.trim() || e.text.toLowerCase().includes(query.trim().toLowerCase()),
		),
	);
	async function run(fn: () => Promise<{ entries: MemoryEntry[] }>) {
		busy = true;
		error = '';
		try {
			entries = (await fn()).entries;
			return true;
		} catch (e) {
			error = apiErrorText(e);
			return false;
		} finally {
			busy = false;
		}
	}
	async function add(e: SubmitEvent) {
		e.preventDefault();
		const text = fresh.trim();
		if (text && (await run(() => addMemory(text)))) fresh = '';
	}
	async function save(entry: MemoryEntry) {
		const text = draft.trim();
		if (!text) return;
		if (await run(() => changeMemory(entry.id, text))) editing = '';
	}
	async function remove() {
		const entry = askDelete;
		askDelete = null;
		if (entry) await run(() => deleteMemory(entry.id));
	}
	const source = (e: MemoryEntry) => e.source ?? (e.from === 'agent' ? 'agent' : 'you');
	const when = (e: MemoryEntry) => {
		const at = e.updated || e.created;
		return at && !at.startsWith('0001') ? formatDateTime(new Date(at)) : '';
	};
</script>

<p class="pa-mem-hint">{m('hint')}</p>
<form class="pa-mem-add" onsubmit={add}>
	<input
		class="field"
		bind:value={fresh}
		maxlength="2048"
		placeholder={m('addPlaceholder')}
		aria-label={m('addPlaceholder')}
		data-mem-new
	/>
	<button class="pa-button" type="submit" disabled={busy || !fresh.trim()} data-mem-add
		><Icon name="plus" size={15} />{m('add')}</button
	>
</form>
{#if entries && entries.length > 4}
	<label class="pa-mem-search">
		<Icon name="search" size={16} />
		<input type="search" bind:value={query} placeholder={m('search')} aria-label={m('search')} />
	</label>
{/if}
{#if error}<p class="pa-warning" role="alert">{error}</p>{/if}
{#if !entries}
	<p role="status">{t('common.loading')}</p>
{:else if !entries.length}
	<p class="pa-mem-none">{m('none')}</p>
{:else}
	<ul class="pa-mem-list" data-mem-list>
		{#each shown as e (e.id)}
			<li data-mem-entry={e.from}>
				{#if editing === e.id}
					<textarea
						class="field"
						rows="2"
						bind:value={draft}
						maxlength="2048"
						aria-label={m('edit')}></textarea>
					<div class="pa-mem-actions">
						<button class="pa-button" disabled={busy || !draft.trim()} onclick={() => void save(e)}
							>{t('common.save')}</button
						>
						<button class="pa-button pa-quiet" onclick={() => (editing = '')}
							>{t('common.cancel')}</button
						>
					</div>
				{:else}
					<span class="pa-mem-text">{e.text}</span>
					<span class="pa-mem-meta" data-mem-source={source(e)}
						><Icon
							name={source(e) === 'foreign'
								? 'warning'
								: source(e) === 'agent'
									? 'sparkle'
									: 'person'}
							size={13}
						/>{source(e) === 'foreign'
							? m('fromForeign')
							: source(e) === 'agent'
								? m('fromAgent')
								: m('fromYou')}{#if when(e)}{' · '}{when(e)}{/if}{#if e.pinned}{' · '}<Icon
								name="pin"
								size={13}
							/>{m('pinned')}{/if}</span
					>
					<div class="pa-mem-actions">
						<button
							class="pa-icon"
							title={m(e.pinned ? 'unpin' : 'pin')}
							aria-label={m(e.pinned ? 'unpinOf' : 'pinOf', { text: e.text })}
							aria-pressed={!!e.pinned}
							disabled={busy}
							onclick={() => void run(() => pinMemory(e.id, !e.pinned))}
							data-mem-pin><Icon name="pin" size={16} fill={!!e.pinned} /></button
						>
						<button
							class="pa-icon"
							title={m('edit')}
							aria-label={m('editOf', { text: e.text })}
							onclick={() => ((editing = e.id), (draft = e.text))}
							><Icon name="edit" size={16} /></button
						>
						<button
							class="pa-icon"
							title={m('delete')}
							aria-label={m('deleteOf', { text: e.text })}
							onclick={() => (askDelete = e)}
							data-mem-delete><Icon name="trash" size={16} /></button
						>
					</div>
				{/if}
			</li>
		{/each}
	</ul>
	{#if query && !shown.length}<p class="pa-mem-none">{m('noHits')}</p>{/if}
{/if}

{#if askDelete}
	<Dialog title={m('deleteTitle')} onclose={() => (askDelete = null)}>
		<p>{m('deleteText', { text: askDelete.text })}</p>
		<div class="dialog-actions">
			<button type="button" class="btn" onclick={() => (askDelete = null)}
				>{t('common.cancel')}</button
			>
			<button
				type="button"
				class="btn btn-danger"
				onclick={() => void remove()}
				data-mem-delete-confirm>{m('delete')}</button
			>
		</div>
	</Dialog>
{/if}

<style>
	.pa-mem-hint,
	.pa-mem-none {
		margin: 0 0 8px;
	}
	.pa-mem-add {
		display: flex;
		flex-wrap: wrap;
		gap: 8px;
		margin-bottom: 8px;
	}
	.pa-mem-add input {
		flex: 1 1 14rem;
		min-width: 0;
	}
	.pa-mem-add .pa-button {
		display: inline-flex;
		align-items: center;
		gap: 4px;
	}
	.pa-mem-search {
		display: flex;
		align-items: center;
		gap: 8px;
		margin-bottom: 8px;
		padding: 0 10px;
		min-height: 38px;
		border-radius: 10px;
		background: color-mix(in srgb, var(--pa-text, var(--text)) 9%, transparent);
	}
	.pa-mem-search input {
		flex: 1;
		min-width: 0;
		border: 0;
		background: transparent;
		color: inherit;
		font: inherit;
		outline: none;
	}
	.pa-mem-list {
		list-style: none;
		margin: 0;
		padding: 0;
		display: grid;
		gap: 2px;
		border-radius: 12px;
		overflow: clip;
	}
	.pa-mem-list li {
		display: grid;
		grid-template-columns: minmax(0, 1fr) auto;
		gap: 2px 8px;
		padding: 8px 10px;
		background: color-mix(in srgb, var(--pa-text, var(--text)) 6%, transparent);
	}
	.pa-mem-list li textarea {
		grid-column: 1 / -1;
		width: 100%;
	}
	.pa-mem-text {
		overflow-wrap: break-word;
		min-width: 0;
	}
	.pa-mem-meta {
		grid-column: 1;
		display: inline-flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 4px;
		font-size: 0.85em;
	}
	.pa-mem-actions {
		grid-column: 2;
		grid-row: 1 / span 2;
		display: flex;
		align-items: center;
		gap: 2px;
	}
	.pa-mem-list li textarea + .pa-mem-actions {
		grid-column: 1 / -1;
		grid-row: auto;
	}
</style>
