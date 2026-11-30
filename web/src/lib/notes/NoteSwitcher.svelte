<script lang="ts">
	import Dialog from '#lib/components/Dialog.svelte';
	import Icon, { type IconName } from '#lib/components/Icon.svelte';
	import { t, type MessageKey } from '#lib/i18n/index.svelte.ts';
	import type { Folder, Note } from './api.ts';

	let {
		notes,
		folders,
		onopen,
		onclose,
	}: {
		notes: Note[];
		folders: Folder[];
		onopen: (id: string) => void;
		onclose: () => void;
	} = $props();
	const filters = [
		{ id: 'all', label: 'notes.switch.all' },
		{ id: 'pinned', label: 'notes.pinnedGroup' },
		{ id: 'files', label: 'notes.attachments' },
		{ id: 'templates', label: 'notes.switch.templates' },
	] as const satisfies readonly { id: string; label: MessageKey }[];
	let filter = $state<(typeof filters)[number]['id']>('all');
	let query = $state('');
	let limit = $state(24);
	let input: HTMLInputElement;
	let results: HTMLUListElement;
	const folderNames = $derived(new Map(folders.map((f) => [f.id, f.name])));
	const words = $derived(query.trim().toLocaleLowerCase().split(/\s+/).filter(Boolean));
	const matches = $derived.by(() =>
		notes
			.filter((n) => {
				if (
					(filter === 'pinned' && !n.pinned) ||
					(filter === 'files' && !n.attachments.length) ||
					(filter === 'templates' && !n.template)
				)
					return false;
				const fields = [
					n.title || t('notes.untitled'),
					folderNames.get(n.folder ?? ''),
					...(n.locked ? [] : (n.tags ?? [])).map((tag) => '#' + tag),
				]
					.filter(Boolean)
					.join(' ')
					.toLocaleLowerCase();
				return words.every((word) => fields.includes(word));
			})
			.sort((a, b) => b.updated.localeCompare(a.updated)),
	);
	function symbol(n: Note): IconName {
		if (n.locked) return 'lock';
		if (n.template) return 'star';
		if (n.pinned) return 'pin';
		return 'note';
	}
	function arrows(e: KeyboardEvent) {
		if (e.isComposing || !['ArrowDown', 'ArrowUp'].includes(e.key)) return;
		const rows = Array.from(results?.querySelectorAll<HTMLButtonElement>('button') ?? []);
		const current = rows.indexOf(e.target as HTMLButtonElement);
		if (!rows.length || (current < 0 && e.target !== input)) return;
		e.preventDefault();
		if (e.key === 'ArrowUp' && current <= 0) input.focus();
		else rows[Math.min(rows.length - 1, current + (e.key === 'ArrowDown' ? 1 : -1))]?.focus();
	}
</script>

<Dialog title={t('notes.switch.title')} dismiss {onclose}>
	<!-- svelte-ignore a11y_no_static_element_interactions -- bubbles only from the search input and result buttons -->
	<div class="switcher" onkeydown={arrows}>
		<label class="lookup">
			<Icon name="search" size={19} />
			<!-- svelte-ignore a11y_autofocus -- focus the sole search field when explicitly opened -->
			<input
				autofocus
				type="search"
				bind:this={input}
				bind:value={query}
				oninput={() => (limit = 24)}
				placeholder={t('notes.switch.search')}
				aria-label={t('notes.switch.search')}
				onkeydown={(e) => {
					if (e.key === 'Enter' && !e.isComposing && matches[0]) {
						e.preventDefault();
						onopen(matches[0].id);
					}
				}}
				data-switch-query
			/>
		</label>
		<div class="filters" role="group" aria-label={t('notes.switch.filters')}>
			{#each filters as f (f.id)}
				<button
					type="button"
					aria-pressed={filter === f.id}
					data-switch-filter={f.id}
					onclick={() => {
						filter = f.id;
						limit = 24;
					}}>{t(f.label)}</button
				>
			{/each}
		</div>
		<p class="matches" role="status">
			{t(matches.length === 1 ? 'notes.hits.one' : 'notes.hits.other', { n: matches.length })}
		</p>
		<ul bind:this={results}>
			{#each matches.slice(0, limit) as n (n.id)}
				<li>
					<button type="button" onclick={() => onopen(n.id)} data-switch-note={n.id}>
						<span class="itemicon"><Icon name={symbol(n)} size={20} /></span>
						<span class="info"
							><strong>{n.title || t('notes.untitled')}</strong>
							{#if n.folder && folderNames.has(n.folder)}<small>{folderNames.get(n.folder)}</small
								>{:else if n.sharedBy}<small>{t('notes.sharedBy', { name: n.sharedBy })}</small
								>{/if}
						</span><Icon name="chevronRight" size={15} />
					</button>
				</li>
			{/each}
		</ul>
		{#if matches.length > limit}<button type="button" class="btn" onclick={() => (limit += 24)}
				>{t('notes.switch.more')}</button
			>{/if}
		<button type="button" class="btn close" onclick={onclose}>{t('common.close')}</button>
	</div>
</Dialog>

<style>
	.switcher {
		display: grid;
		gap: 10px;
		min-width: 0;
	}
	.lookup {
		display: flex;
		align-items: center;
		gap: 10px;
		padding: 0 12px;
		border-radius: 14px;
		background: var(--chip);
		color: var(--muted);
		border: 1px solid var(--border);
	}
	.lookup:focus-within {
		outline: 2px solid var(--accent);
		outline-offset: 1px;
	}
	.lookup input {
		flex: 1;
		min-width: 0;
		border: 0;
		background: transparent;
		color: var(--text);
		min-height: 44px;
		padding: 0;
		font: inherit;
		outline: none;
		box-shadow: none;
	}
	.filters {
		display: flex;
		flex-wrap: wrap;
		gap: 4px;
	}
	.filters button {
		border: 1px solid var(--border);
		border-radius: 999px;
		background: var(--surface);
		color: var(--text);
		padding: 4px 10px;
		font: inherit;
		font-size: var(--text-sm);
		min-height: 34px;
		cursor: pointer;
	}
	.filters button[aria-pressed='true'] {
		color: var(--accent-text, var(--text));
		background: var(--chip);
		border-color: var(--accent);
		font-weight: 650;
	}
	.matches,
	.info small {
		margin: 0;
		color: var(--muted);
		font-size: var(--text-sm);
	}
	ul {
		list-style: none;
		margin: 0;
		padding: 0;
		border-radius: 16px;
		overflow: auto;
		max-height: min(42dvh, 380px);
		overscroll-behavior: contain;
		background: var(--chip);
	}
	li + li {
		border-top: 1px solid var(--border);
	}
	li button {
		display: flex;
		align-items: center;
		width: 100%;
		gap: 12px;
		min-height: 52px;
		padding: 7px 12px;
		border: 0;
		background: transparent;
		color: var(--text);
		text-align: start;
		font: inherit;
		cursor: pointer;
	}
	li button:focus-visible,
	li button:hover {
		background: var(--surface);
		outline: 2px solid var(--accent);
		outline-offset: -3px;
		border-radius: 10px;
	}
	.itemicon {
		color: var(--accent-text, var(--accent));
		display: flex;
	}
	.info {
		display: grid;
		flex: 1;
		min-width: 0;
		overflow-wrap: anywhere;
	}
	.info strong {
		font-weight: 600;
	}
	.close {
		min-height: 44px;
	}
	@media (pointer: coarse), (max-width: 619px) {
		.filters button {
			min-height: 44px;
		}
	}
	@media (max-height: 440px) {
		ul {
			max-height: 36dvh;
		}
	}
</style>
