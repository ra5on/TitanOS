<script lang="ts">
	import { t } from '#lib/i18n/index.svelte.ts';
	import { session } from '#lib/session.svelte.ts';
	import Dialog from '#lib/components/Dialog.svelte';
	import { fitSheet } from './fit-sheet.ts';
	import DrawingGlyph from './DrawingGlyph.svelte';
	import Icon from '#lib/components/Icon.svelte';
	import { library, groups, symbolIDs, type SymbolID } from './drawing-library.ts';
	let { onpick, onclose }: { onpick: (id: SymbolID) => void; onclose: () => void } = $props();
	let query = $state('');
	let group = $state<string>('all');
	const key = $derived('titanos.notes.symbols.' + (session.data?.user?.name ?? ''));
	let favorites = $state<SymbolID[]>([]),
		recent = $state<SymbolID[]>([]);
	$effect(() => {
		const accountKey = key;
		try {
			const stored = JSON.parse(localStorage.getItem(accountKey) ?? '{}');
			const read = (items: unknown) =>
				Array.isArray(items) ? symbolIDs.filter((id) => items.includes(id)) : [];
			favorites = read(stored.favorites);
			recent = Array.isArray(stored.recent)
				? stored.recent.filter((id: SymbolID) => symbolIDs.includes(id)).slice(0, 12)
				: [];
		} catch {
			favorites = [];
			recent = [];
		}
	});
	function persist() {
		try {
			localStorage.setItem(key, JSON.stringify({ favorites, recent }));
		} catch {
			/* private browsing */
		}
	}
	function pick(id: SymbolID) {
		recent = [id, ...recent.filter((item) => item !== id)].slice(0, 12);
		persist();
		onpick(id);
	}
	const fold = (s: string) => s.normalize('NFD').replace(/\p{M}/gu, '').toLowerCase().trim();
	const matches = $derived(
		(group === 'recent'
			? recent
			: group === 'favorites'
				? favorites
				: symbolIDs.filter((id) => group === 'all' || library[id].group === group)
		).filter((id) => fold(library[id].search).includes(fold(query))),
	);
</script>

<Dialog title={t('notes.draw.library')} {onclose} dismiss>
	<div class="library" use:fitSheet aria-label={t('notes.draw.library')}>
		<input
			class="field"
			type="search"
			bind:value={query}
			aria-label={t('notes.draw.search')}
			placeholder={t('notes.draw.search')}
		/>
		<div class="categories">
			{#each ['all', 'favorites', 'recent', ...groups] as g}
				<button class="btn" type="button" aria-pressed={group === g} onclick={() => (group = g)}
					>{g === 'all'
						? t('notes.draw.all')
						: g === 'favorites' || g === 'recent'
							? t(`notes.draw.${g}`)
							: t(`notes.draw.group.${g as (typeof groups)[number]}`)}</button
				>
			{/each}
		</div>
		<div class="tiles">
			{#each matches as id}
				<div class="tile-row">
					<button type="button" class="pick" data-symbol={id} onclick={() => pick(id)}>
						<DrawingGlyph symbol={id} />{t(`notes.draw.symbol.${id}`)}
					</button>
					<button
						type="button"
						class="star"
						aria-label={t('notes.draw.favorites') + ' · ' + t(`notes.draw.symbol.${id}`)}
						aria-pressed={favorites.includes(id)}
						onclick={() => {
							favorites = favorites.includes(id)
								? favorites.filter((v) => v !== id)
								: [...favorites, id];
							persist();
						}}><Icon name="star" size={16} fill={favorites.includes(id)} /></button
					>
				</div>
			{:else}<p>{t('notes.draw.empty')}</p>{/each}
		</div>
		<button class="btn close" data-library-done onclick={onclose}>{t('notes.draw.done')}</button>
	</div>
</Dialog>

<style>
	:global(dialog:has(.library)) {
		overflow: hidden;
		min-height: 0;
	}
	.library .close {
		min-height: 44px;
	}
	.library {
		grid-template-rows: auto auto minmax(0, 1fr) auto;
		min-height: 0;
		max-height: min(65dvh, calc(var(--notes-visual-height, 100dvh) - 96px));
	}
	.library input {
		min-height: 44px;
	}

	.library {
		display: grid;
		gap: 8px;
		min-width: 0;
		margin-block: 8px;
	}
	.categories {
		display: flex;
		gap: 4px;
		overflow-x: auto;
	}
	.categories .btn {
		flex: none;
	}
	button[aria-pressed='true'] {
		color: var(--accent-text, var(--accent));
		background: var(--chip);
	}
	.tiles {
		display: grid;
		grid-template-columns: repeat(auto-fit, minmax(min(126px, 100%), 1fr));
		gap: 5px;
		max-height: 23rem;
		overflow: auto;
		overscroll-behavior: contain;
	}
	.tile-row {
		display: flex;
		align-items: center;
		border: 1px solid var(--srow-line);
		border-radius: var(--radius-ctl);
		min-width: 0;
	}
	.pick,
	.star {
		color: inherit;
		background: transparent;
		border: 0;
		font: inherit;
		min-height: 44px;
		cursor: pointer;
	}
	.pick {
		display: grid;
		justify-items: start;
		text-align: start;
		gap: 4px;
		padding: 8px;
		flex: 1;
		min-width: 0;
	}
	.star {
		width: 44px;
	}
</style>
