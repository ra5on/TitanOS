<script lang="ts">
	import { i18n, t } from '#lib/i18n/index.svelte.ts';
	import Icon from '#lib/components/Icon.svelte';
	import PdfSource from './PdfSource.svelte';
	import type { Attachment } from './api.ts';
	import NoteDrawing from './NoteDrawing.svelte';
	import { blockIcons, result, type NoteBlock, type CalcMode, type Slides } from './blocks.ts';
	let {
		block,
		readOnly,
		onchange,
		onremove,
		onwrite,
		onmark,
		files,
		loadPdf,
		marked,
	}: {
		block: NoteBlock;
		readOnly: boolean;
		onchange: (block: NoteBlock) => void;
		onremove: () => void;
		onwrite: () => void;
		onmark: () => void;
		marked: boolean;
		files: Attachment[];
		loadPdf: (id: string) => Promise<ArrayBuffer>;
	} = $props();
	const modes: CalcMode[] = ['free', 'salary', 'expenses', 'budget'];
	const labels = {
		salary: ['hourly', 'hours', 'weeks'],
		expenses: ['home', 'travel', 'other'],
		budget: ['quantity', 'price', 'reserve'],
	} as const;
	const amount = $derived(block.kind === 'calc' ? result(block) : null);
	const formatted = $derived(
		amount === null
			? '—'
			: new Intl.NumberFormat(
					i18n.locale,
					block.kind === 'calc' && block.mode !== 'free'
						? { style: 'currency', currency: 'EUR' }
						: { maximumSignificantDigits: 12 },
				).format(amount),
	);
	let slideIndex = $state(0),
		editingSlide = $state(false);
	const active = $derived(
		block.kind === 'slides' ? Math.min(slideIndex, block.slides.length - 1) : 0,
	);
	function addSlide(b: Slides) {
		if (readOnly || b.slides.length >= 100) return;
		onchange({ ...b, slides: [...b.slides, { title: '', body: '' }] });
		slideIndex = b.slides.length;
		editingSlide = true;
	}
	function editSlide(b: Slides, patch: { title?: string; body?: string }) {
		if (!readOnly)
			onchange({ ...b, slides: b.slides.map((s, i) => (i === active ? { ...s, ...patch } : s)) });
	}
</script>

<section class="tool" aria-label={t(`notes.block.${block.kind}`)} data-tool={block.kind}>
	<div class="block-title">
		<Icon name={blockIcons[block.kind]} size={18} /><strong>{t(`notes.block.${block.kind}`)}</strong
		><button
			class="btn mark"
			type="button"
			aria-pressed={marked}
			aria-label={t(marked ? 'notes.quick.unmark' : 'notes.quick.mark')}
			onclick={onmark}><Icon name="star" fill={marked} size={16} /></button
		>
	</div>
	{#if block.kind === 'calc'}
		{@const calc = block}
		<label class="row"
			>{t('notes.block.template')}<select
				class="field"
				disabled={readOnly}
				value={calc.mode}
				onchange={(e) => onchange({ ...calc, mode: e.currentTarget.value as CalcMode })}
			>
				{#each modes as mode}<option value={mode}>{t(`notes.block.mode.${mode}`)}</option>{/each}
			</select></label
		>
		{#if calc.mode === 'free'}
			<label class="expression"
				>{t('notes.block.expression')}<input
					class="field"
					readonly={readOnly}
					maxlength="256"
					placeholder="(3,5 + 2) × 4"
					value={calc.expression}
					oninput={(e) => onchange({ ...calc, expression: e.currentTarget.value })}
					onkeydown={(e) => {
						if (e.key === 'Enter' && !readOnly) {
							e.preventDefault();
							onwrite();
						}
					}}
				/></label
			>
			{#if calc.expression.trim() && amount === null}<small class="muted"
					>{t('notes.block.invalid')}</small
				>{/if}
		{:else}
			{@const mode = calc.mode}
			{#each labels[mode] as name, i}
				<label class="row"
					>{t(`notes.block.field.${name}`)}<input
						class="field numeric"
						type="number"
						step="any"
						min="0"
						readonly={readOnly}
						value={calc.fields[mode][i]}
						onchange={(e) => {
							const n = e.currentTarget.valueAsNumber;
							if (Number.isFinite(n) && n >= 0)
								onchange({
									...calc,
									fields: {
										...calc.fields,
										[mode]: calc.fields[mode].map((v, j) => (j === i ? n : v)),
									},
								});
							else e.currentTarget.value = String(calc.fields[mode][i]);
						}}
					/></label
				>
			{/each}
		{/if}
		<div class="row total">
			<span>{t(calc.mode === 'salary' ? 'notes.block.gross' : 'notes.block.result')}</span><output
				>{formatted}</output
			>
		</div>
	{:else if block.kind === 'pdf'}
		<PdfSource source={block} {files} load={loadPdf} {readOnly} {onchange} />
	{:else if block.kind === 'draw'}
		<NoteDrawing drawing={block} {readOnly} {onchange} />
	{:else}
		{@const slides = block}
		{@const slide = slides.slides[active]}
		{#if editingSlide && !readOnly}
			<label class="expression"
				>{t('notes.block.slideTitle')}<input
					class="field"
					maxlength="200"
					value={slide.title}
					oninput={(e) => editSlide(slides, { title: e.currentTarget.value })}
				/></label
			>
			<label class="expression"
				>{t('notes.block.slideText')}<textarea
					class="field"
					rows="4"
					maxlength="5000"
					value={slide.body}
					oninput={(e) => editSlide(slides, { body: e.currentTarget.value })}></textarea></label
			>
		{:else}
			<div class="slide">
				<h3>{slide.title || t('notes.block.slideTitle')}</h3>
				<p>{slide.body}</p>
			</div>
		{/if}
		<div class="slides-controls">
			<button
				class="btn"
				type="button"
				disabled={active === 0}
				aria-label={t('notes.block.previous')}
				onclick={() => (slideIndex = active - 1)}><Icon name="chevronLeft" size={17} /></button
			>
			<span aria-live="polite">{active + 1} / {slides.slides.length}</span>
			<button
				class="btn"
				type="button"
				disabled={active === slides.slides.length - 1}
				aria-label={t('notes.block.next')}
				onclick={() => (slideIndex = active + 1)}><Icon name="chevronRight" size={17} /></button
			>
			{#if !readOnly}
				<button
					class="btn"
					type="button"
					aria-pressed={editingSlide}
					onclick={() => (editingSlide = !editingSlide)}
					>{t(editingSlide ? 'notes.block.present' : 'notes.block.editSlide')}</button
				>
				<button
					class="btn"
					type="button"
					disabled={slides.slides.length >= 100}
					onclick={() => addSlide(slides)}>{t('notes.block.addSlide')}</button
				>
				{#if editingSlide && slides.slides.length > 1}<button
						type="button"
						class="btn"
						aria-label={t('notes.block.removeSlide')}
						onclick={() => {
							onchange({ ...slides, slides: slides.slides.filter((_, i) => i !== active) });
							slideIndex = Math.max(0, active - 1);
						}}><Icon name="trash" size={16} /></button
					>{/if}
			{/if}
		</div>
	{/if}
	{#if !readOnly}<div class="foot">
			<button class="btn" type="button" onclick={onwrite}
				><Icon name="edit" size={16} />{t('notes.block.write')}</button
			>
			<button class="btn" type="button" onclick={onremove} aria-label={t('notes.block.remove')}
				><Icon name="trash" size={16} /></button
			>
		</div>{/if}
</section>

<style>
	.mark {
		margin-inline-start: auto;
	}

	.tool {
		border-radius: calc(var(--radius-tile) + 3px);
		border: 1px solid var(--srow-line);
		padding: var(--space-3);
		background: var(--srow-bg);
		display: grid;
		gap: 8px;
		max-width: 100%;
		margin: 12px 0;
	}
	.block-title,
	.slides-controls,
	.foot {
		display: flex;
		gap: 8px;
		align-items: center;
		flex-wrap: wrap;
	}
	.block-title :global(svg),
	output {
		color: var(--accent);
	}
	.row {
		display: flex;
		justify-content: space-between;
		align-items: center;
		gap: 8px;
		flex-wrap: wrap;
	}
	.numeric {
		width: 7.5rem;
		max-width: 100%;
	}
	.expression {
		display: grid;
		gap: 4px;
	}
	.tool :is(input, select, button) {
		min-height: 44px;
	}
	.tool .field {
		font: inherit;
		max-width: 100%;
		min-width: 0;
	}
	.total,
	.foot {
		border-top: 1px solid var(--srow-line);
		padding-top: 8px;
	}
	output {
		font-weight: 600;
		font-size: 1.4em;
		font-variant-numeric: tabular-nums;
		overflow-wrap: anywhere;
	}
	.slide {
		min-height: 130px;
		padding: clamp(12px, 3vw, 34px);
		border-radius: var(--radius-ctl);
		background: color-mix(in srgb, var(--accent) 10%, var(--surface));
	}
	.slide h3 {
		margin: 0 0 8px;
		font-size: 1.6em;
	}
	.slide p {
		white-space: pre-wrap;
		overflow-wrap: anywhere;
	}
	.foot button:last-child {
		margin-inline-start: auto;
	}
	@media print {
		.foot,
		.slides-controls {
			display: none;
		}
	}
</style>
