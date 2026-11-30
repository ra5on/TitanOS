<script lang="ts">
	import { inlineNote, rich } from './markdown.ts';
	import { t } from '#lib/i18n/index.svelte.ts';
	import Icon from '#lib/components/Icon.svelte';
	import ActionMenu from './ActionMenu.svelte';
	import { cellsIn, editCell, changeTable, type TableAction } from './document.ts';
	let {
		noteId,
		value,
		compact,
		onchange,
		readonly = false,
		onposition,
	}: {
		noteId: string;
		value: string;
		compact: boolean;
		readonly?: boolean;
		onchange: (s: string) => void;
		onposition: (pos: number, field: HTMLInputElement) => void;
	} = $props();
	const rows = $derived(value.split('\n'));
	const width = $derived(cellsIn(rows[0]).length);
	let active = $state({ row: 0, col: 0 }),
		menu = $state<{ x: number; y: number } | null>(null);
	let buffer = $state<{ row: number; col: number; value: string } | null>(null);
	function open(e: MouseEvent) {
		e.preventDefault();
		const r = (e.currentTarget as HTMLElement).getBoundingClientRect();
		menu = { x: r.left, y: r.bottom };
	}
	function apply(action: TableAction) {
		menu = null;
		onchange(changeTable(value, active.row, active.col, action));
		active = { row: 0, col: 0 };
	}
</script>

<div class="table-wrap">
	<div class="scroll">
		<table>
			<tbody>
				{#each rows as row, i}
					{#if i !== 1}<tr>
							{#each Array(width) as _, j}
								{@const cell = cellsIn(row)[j]?.value ?? ''}
								{@const formatted = rich(cell)}
								<svelte:element this={i === 0 ? 'th' : 'td'} class:formatted>
									<input
										data-doc-cell
										aria-label={t('notes.doc.cell', { row: i === 0 ? 1 : i, col: j + 1 })}
										{readonly}
										value={buffer?.row === i && buffer.col === j && buffer.value.trim() === cell
											? buffer.value
											: cell}
										onblur={() => (buffer = null)}
										onfocus={(e) => {
											active = { row: i, col: j };
											buffer = { row: i, col: j, value: cell };
											onposition(
												rows.slice(0, i).reduce((n, s) => n + s.length + 1, 0) +
													(cellsIn(row)[j]?.start ?? row.length),
												e.currentTarget,
											);
										}}
										oninput={(e) => {
											const typed = e.currentTarget.value;
											buffer = { row: i, col: j, value: typed };
											onchange(editCell(value, i, j, typed.trim()));
										}}
										oncontextmenu={(e) => {
											if (!readonly) {
												active = { row: i, col: j };
												open(e);
											}
										}}
									/>
									{#if formatted}<span class="rendered">{@html inlineNote(cell, noteId)}</span>{/if}
								</svelte:element>
							{/each}
						</tr>{/if}
				{/each}
			</tbody>
		</table>
	</div>
	{#if !readonly}<button
			class="actions"
			type="button"
			aria-label={t('notes.doc.tableActions')}
			aria-haspopup="menu"
			onclick={open}><Icon name="more" size={18} /></button
		>{/if}
</div>
{#if menu}<ActionMenu
		label={t('notes.doc.tableActions')}
		{compact}
		{...menu}
		onclose={() => (menu = null)}
	>
		{#each ['rowAdd', 'rowRemove', 'colAdd', 'colRemove'] as const as action}
			<button
				role="menuitem"
				disabled={(action === 'rowRemove' && active.row < 2) ||
					(action === 'colRemove' && width <= 1)}
				onclick={() => apply(action)}>{t(`notes.doc.${action}`)}</button
			>
		{/each}
	</ActionMenu>{/if}

<style>
	td,
	th {
		position: relative;
	}
	.rendered {
		position: absolute;
		inset: 0;
		align-content: center;
		padding: 8px;
		pointer-events: none;
		overflow: hidden;
	}
	.rendered :global(a) {
		pointer-events: auto;
	}
	.formatted:not(:focus-within) input {
		color: transparent;
	}
	.formatted:focus-within .rendered {
		display: none;
	}
	.table-wrap {
		display: flex;
		align-items: flex-start;
		max-width: 100%;
		margin-block: 8px;
		min-width: 0;
	}
	.scroll {
		min-width: 0;
		max-width: 100%;
		overflow-x: auto;
		border: 1px solid var(--srow-line);
		border-radius: var(--radius-ctl);
		overscroll-behavior-x: contain;
	}
	table {
		border-collapse: collapse;
		min-width: 100%;
	}
	td,
	th {
		padding: 0;
		border: 1px solid var(--srow-line);
	}
	th {
		background: var(--chip);
	}
	input {
		display: block;
		color: inherit;
		background: transparent;
		border: 0;
		font: inherit;
		width: 100%;
		min-width: 7rem;
		max-width: 24rem;
		padding: 8px;
		min-height: 44px;
	}
	.actions {
		background: transparent;
		color: inherit;
		border: 0;
		width: 44px;
		height: 44px;
		flex: none;
		cursor: pointer;
	}
</style>
