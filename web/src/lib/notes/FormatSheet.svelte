<script lang="ts" module>
	export const formats = [
		{ id: 'heading', key: 'notes.heading', mark: '# ' },
		{ id: 'subheading', key: 'notes.format.subheading', mark: '## ' },
		{ id: 'bold', key: 'notes.bold', mark: '**' },
		{ id: 'italic', key: 'notes.format.italic', mark: '*' },
		{ id: 'strike', key: 'notes.format.strike', mark: '~~' },
		{ id: 'quote', key: 'notes.format.quote', mark: '> ' },
		{ id: 'bullets', key: 'notes.format.bullets', mark: '- ' },
		{ id: 'numbered', key: 'notes.format.numbered', mark: '1. ' },
	] as const;
	export type Format = (typeof formats)[number];
</script>

<script lang="ts">
	import Dialog from '#lib/components/Dialog.svelte';
	import { t } from '#lib/i18n/index.svelte.ts';
	import { textFonts, textSizes, type TextFont } from './editing.ts';
	let {
		onapply,
		ontype,
		onclose,
	}: {
		onapply: (f: Format) => void;
		ontype: (font: TextFont, size: number) => void;
		onclose: () => void;
	} = $props();
	let font = $state<TextFont>('system'),
		size = $state(16);
</script>

<Dialog title={t('notes.format.title')} dismiss {onclose}>
	<div class="type-row">
		<label
			>{t('notes.type.font')}<select class="field" bind:value={font}
				>{#each textFonts as f}<option value={f}>{t(`notes.type.${f}`)}</option>{/each}</select
			></label
		>
		<label
			>{t('notes.type.size')}<select class="field" bind:value={size}
				>{#each textSizes as px}<option value={px}>{px} px</option>{/each}</select
			></label
		>
		<button class="btn" type="button" onclick={() => ontype(font, size)}
			>{t('notes.type.apply')}</button
		>
	</div>
	<div class="format-grid">
		{#each formats as f (f.id)}
			<button type="button" data-style={f.id} onclick={() => onapply(f)}>{t(f.key)}</button>
		{/each}
	</div>
	<button type="button" class="btn close" onclick={onclose}>{t('common.close')}</button>
</Dialog>

<style>
	.type-row {
		display: flex;
		align-items: end;
		gap: 8px;
		flex-wrap: wrap;
		margin-bottom: 12px;
	}
	.type-row label {
		display: grid;
		gap: 3px;
	}
	.type-row :is(select, button) {
		min-height: 44px;
	}

	.format-grid {
		display: grid;
		grid-template-columns: repeat(2, minmax(0, 1fr));
		gap: 5px;
		padding: 5px;
		background: var(--chip);
		border-radius: 18px;
	}
	.format-grid button {
		border: 1px solid var(--border);
		border-radius: 13px;
		min-height: 48px;
		padding: 6px 10px;
		background: var(--surface);
		color: var(--text);
		font: inherit;
		text-align: start;
		cursor: pointer;
		overflow-wrap: anywhere;
	}
	.format-grid button:hover,
	.format-grid button:focus-visible {
		outline: 2px solid var(--accent);
		outline-offset: -2px;
	}
	.format-grid [data-style='heading'] {
		font-size: 1.15em;
		font-weight: 720;
	}
	.format-grid [data-style='subheading'],
	.format-grid [data-style='bold'] {
		font-weight: 680;
	}
	.format-grid [data-style='italic'] {
		font-style: italic;
	}
	.format-grid [data-style='strike'] {
		text-decoration: line-through;
	}
	.close {
		margin-top: 12px;
		width: 100%;
		min-height: 44px;
	}
</style>
