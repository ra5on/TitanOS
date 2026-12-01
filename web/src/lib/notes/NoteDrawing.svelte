<script lang="ts">
	import Icon from '#lib/components/Icon.svelte';
	import { t } from '#lib/i18n/index.svelte.ts';
	import DrawingPalette from './DrawingPalette.svelte';
	import { tick } from 'svelte';
	import DrawingGlyph from './DrawingGlyph.svelte';
	import { type SymbolID } from './drawing-library.ts';
	import { type Drawing, type Shape } from './blocks.ts';
	let {
		drawing,
		onremove,
		readOnly,
		onchange,
	}: {
		drawing: Drawing;
		onremove: () => void;
		readOnly: boolean;
		onchange: (value: Drawing) => void;
	} = $props();
	let board: HTMLDivElement;
	let offered = $state(false),
		editing = $state(false),
		palette = $state(false),
		snap = $state(false);
	let placing = $state<SymbolID | null>(null);
	function done() {
		offered = false;
		editing = false;
		palette = false;
		placing = null;
		connecting = false;
		drag = null;
		selected = '';
	}
	function position(n: number) {
		return snap ? Math.round(n / 5) * 5 : n;
	}

	let selected = $state('');

	let connecting = $state(false);
	let drag = $state<{
		id: string;
		initialX: number;
		initialY: number;
		offsetX: number;
		offsetY: number;
		x: number;
		y: number;
		pointer: number;
	} | null>(null);
	const shown = $derived(
		drawing.nodes.map((n) => (drag?.id === n.id ? { ...n, x: drag.x, y: drag.y } : n)),
	);
	const byID = $derived(new Map(shown.map((n) => [n.id, n])));
	const current = $derived(byID.get(selected));
	const connections = $derived(drawing.edges.map(([from, to]) => [byID.get(from)!, byID.get(to)!]));
	function clamp(value: number, margin: number) {
		return Math.min(100 - margin, Math.max(margin, value));
	}
	function updateNode(
		id: string,
		patch: Partial<Pick<Shape, 'x' | 'y' | 'label' | 'rotation' | 'scale'>>,
	) {
		if (!readOnly)
			onchange({
				...drawing,
				nodes: drawing.nodes.map((n) => (n.id === id ? { ...n, ...patch } : n)),
			});
	}
	function add(symbol: SymbolID, x: number, y: number) {
		if (readOnly || drawing.nodes.length >= 100) return;
		const id = Array.from(crypto.getRandomValues(new Uint8Array(8)), (b) =>
			b.toString(16).padStart(2, '0'),
		).join('');
		onchange({
			...drawing,
			nodes: [
				...drawing.nodes,
				{
					id,
					symbol,
					label: t(`notes.draw.symbol.${symbol}`),
					x: clamp(position(x), 10),
					y: clamp(position(y), 12),
				},
			],
		});
		selected = id;
		placing = null;
		connecting = false;
	}
	function choose(id: string) {
		if (connecting && selected && selected !== id && !readOnly) {
			if (
				!drawing.edges.some(
					([a, b]) => (a === selected && b === id) || (a === id && b === selected),
				) &&
				drawing.edges.length < 200
			)
				onchange({ ...drawing, edges: [...drawing.edges, [selected, id]] });
			connecting = false;
		}
		selected = id;
	}
	function begin(e: PointerEvent, n: Shape) {
		if (readOnly || !editing || placing || connecting || e.button !== 0) return;
		selected = n.id;
		const rect = board.getBoundingClientRect();
		drag = {
			id: n.id,
			initialX: e.clientX,
			initialY: e.clientY,
			offsetX: n.x - ((e.clientX - rect.x) * 100) / rect.width,
			offsetY: n.y - ((e.clientY - rect.y) * 100) / rect.height,
			x: n.x,
			y: n.y,
			pointer: e.pointerId,
		};
		(e.currentTarget as HTMLElement).setPointerCapture(e.pointerId);
	}
	function move(e: PointerEvent) {
		if (!drag || drag.pointer !== e.pointerId) return;
		const rect = board.getBoundingClientRect();
		drag.x = clamp(
			((e.clientX - rect.x) * 100) / rect.width + drag.offsetX,
			Math.min(45, (34 * 100) / rect.width),
		);
		drag.y = clamp(
			((e.clientY - rect.y) * 100) / rect.height + drag.offsetY,
			Math.min(45, (28 * 100) / rect.height),
		);
	}
	function finish(e: PointerEvent) {
		if (!drag || e.pointerId !== drag.pointer) return;
		const last = drag;
		drag = null;
		if (Math.hypot(e.clientX - last.initialX, e.clientY - last.initialY) > 2)
			updateNode(last.id, { x: clamp(position(last.x), 8), y: clamp(position(last.y), 10) });
	}
	function key(e: KeyboardEvent, n: Shape) {
		const offsets: Record<string, [number, number]> = {
			ArrowLeft: [-2, 0],
			ArrowRight: [2, 0],
			ArrowUp: [0, -2],
			ArrowDown: [0, 2],
		};
		const offset = offsets[e.key];
		if (!offset || readOnly) return;
		e.preventDefault();
		selected = n.id;
		updateNode(n.id, { x: clamp(n.x + offset[0], 12), y: clamp(n.y + offset[1], 14) });
	}
	function remove() {
		if (!current || readOnly) return;
		onchange({
			...drawing,
			nodes: drawing.nodes.filter((n) => n.id !== selected),
			edges: drawing.edges.filter((e) => !e.includes(selected)),
		});
		selected = '';
		connecting = false;
	}
</script>

<div class="board" bind:this={board} role="group" aria-label={t('notes.block.draw')}>
	<svg viewBox="0 0 100 100" preserveAspectRatio="none" aria-hidden="true">
		{#each connections as [a, b]}<line x1={a.x} y1={a.y} x2={b.x} y2={b.y} />{/each}
	</svg>
	{#snippet glyph(n: Shape)}
		<DrawingGlyph symbol={n.symbol} /><span>{n.label}</span>
	{/snippet}
	{#each shown as n (n.id)}
		{#if editing && !readOnly}
			<button
				type="button"
				class="node"
				style:left={n.x + '%'}
				style:top={n.y + '%'}
				style:--rotation={(n.rotation ?? 0) + 'deg'}
				style:--scale={n.scale ?? 1}
				aria-pressed={selected === n.id}
				onpointerdown={(e) => begin(e, n)}
				onpointermove={move}
				onpointerup={finish}
				onpointercancel={() => (drag = null)}
				onkeydown={(e) => key(e, n)}
				onclick={() => choose(n.id)}
				title={n.label}>{@render glyph(n)}</button
			>
		{:else}
			<span
				class="node preview"
				style:left={n.x + '%'}
				style:top={n.y + '%'}
				style:--rotation={(n.rotation ?? 0) + 'deg'}
				style:--scale={n.scale ?? 1}>{@render glyph(n)}</span
			>
		{/if}
	{/each}
	{#if !readOnly && (!editing || placing)}
		<button
			class="surface"
			type="button"
			aria-label={t(placing ? 'notes.draw.place' : 'notes.block.draw')}
			onclick={(e) => {
				if (!placing) {
					offered = true;
					return;
				}
				const r = board.getBoundingClientRect();
				add(
					placing,
					e.detail ? ((e.clientX - r.left) * 100) / r.width : 50,
					e.detail ? ((e.clientY - r.top) * 100) / r.height : 50,
				);
			}}
		></button>
	{/if}
</div>
{#if !readOnly && offered && !editing}
	<button class="btn" type="button" data-edit-drawing onclick={() => (editing = true)}
		>{t('notes.draw.edit')}</button
	>
{/if}
{#if !readOnly && editing}
	<div class="tools">
		<button class="btn" type="button" data-finish-drawing onclick={done}
			>{t('notes.draw.done')}</button
		>
		<button
			class="btn"
			type="button"
			aria-expanded={palette}
			disabled={drawing.nodes.length >= 100}
			onclick={() => {
				palette = !palette;
				placing = null;
			}}>{t('notes.draw.library')}</button
		>
		<button class="btn" type="button" aria-pressed={snap} onclick={() => (snap = !snap)}
			>{t('notes.draw.grid')}</button
		>
		<button class="btn" type="button" onclick={onremove}>{t('notes.block.remove')}</button>

		<button
			type="button"
			class="btn"
			aria-pressed={connecting}
			disabled={!current || drawing.nodes.length < 2}
			onclick={() => (connecting = !connecting)}>{t('notes.block.connect')}</button
		>
		{#if current}<button
				type="button"
				class="btn"
				onclick={remove}
				aria-label={t('notes.block.removeSymbol')}><Icon name="trash" size={16} /></button
			>{/if}
	</div>
	{#if palette}<DrawingPalette
			onclose={() => (palette = false)}
			onpick={(id) => {
				placing = id;
				palette = false;
				connecting = false;
				void tick().then(() => {
					board.scrollIntoView({ block: 'center' });
					board.querySelector<HTMLButtonElement>('.surface')?.focus({ preventScroll: true });
				});
			}}
		/>{/if}
	{#if placing}<p role="status">
			{t('notes.draw.place')} · {t(`notes.draw.symbol.${placing}`)}
		</p>{/if}
	{#if current}
		<label class="rename"
			>{t('notes.draw.rotate')}<input
				type="range"
				min="-180"
				max="180"
				step="5"
				value={current.rotation ?? 0}
				onchange={(e) => updateNode(selected, { rotation: +e.currentTarget.value })}
			/></label
		>
		<label class="rename"
			>{t('notes.draw.size')}<input
				type="range"
				min="0.5"
				max="2"
				step="0.1"
				value={current.scale ?? 1}
				onchange={(e) => updateNode(selected, { scale: +e.currentTarget.value })}
			/></label
		>
	{/if}
	{#if current && connections.some(([a, b]) => a.id === selected || b.id === selected)}
		<details class="edge-list">
			<summary>{t('notes.block.connections')}</summary>
			{#each connections.filter(([a, b]) => a.id === selected || b.id === selected) as [a, b]}
				<button
					type="button"
					class="btn"
					onclick={() =>
						onchange({
							...drawing,
							edges: drawing.edges.filter(([from, to]) => from !== a.id || to !== b.id),
						})}
				>
					<Icon name="close" size={16} />{t('notes.block.disconnect')} · {a.id === selected
						? b.label
						: a.label}
				</button>
			{/each}
		</details>
	{/if}
	{#if connecting}<p class="muted" role="status">{t('notes.block.chooseTarget')}</p>{/if}
	{#if current}<label class="rename"
			>{t('notes.block.label')}<input
				class="field"
				maxlength="160"
				value={current.label}
				onchange={(e) => updateNode(selected, { label: e.currentTarget.value })}
			/></label
		>{/if}
{/if}

<style>
	.surface {
		position: absolute;
		inset: 0;
		width: 100%;
		height: 100%;
		border: 0;
		background: transparent;
		touch-action: pan-y;
		cursor: pointer;
	}
	.node.preview {
		touch-action: pan-y;
		pointer-events: none;
		cursor: default;
	}

	.edge-list summary {
		min-height: 44px;
		align-content: center;
		cursor: pointer;
	}
	.edge-list .btn {
		min-height: 44px;
	}
	.board {
		min-height: 220px;
		position: relative;
		overflow: hidden;
		border: 1px solid var(--srow-line);
		border-radius: var(--radius-ctl);
		background:
			radial-gradient(var(--srow-line) 1px, transparent 1px) 0 0 / 16px 16px,
			var(--panel-bg);
	}
	.board > svg {
		position: absolute;
		inset: 0;
		width: 100%;
		height: 100%;
		pointer-events: none;
	}
	line {
		stroke: var(--accent);
		stroke-width: 2;
		vector-effect: non-scaling-stroke;
	}
	.node {
		position: absolute;
		display: grid;
		place-items: center;
		gap: 2px;
		transform: translate(-50%, -50%) rotate(var(--rotation, 0deg)) scale(var(--scale, 1));
		border: 1px solid var(--accent);
		border-radius: var(--radius-ctl);
		background: var(--surface);
		color: var(--text);
		font: inherit;
		font-size: var(--text-sm);
		width: 68px;
		min-height: 48px;
		line-height: 1.15;
		padding: 6px;
		touch-action: none;
		cursor: grab;
	}
	.node span {
		max-width: 100%;
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
	.node[aria-pressed='true'] {
		outline: 2px solid var(--accent);
		outline-offset: 2px;
	}
	.tools,
	.rename {
		display: flex;
		align-items: center;
		flex-wrap: wrap;
		gap: 6px;
		margin-top: 8px;
	}
	.tools button,
	.rename input {
		min-height: 44px;
	}
	.rename input {
		min-width: 0;
		max-width: 100%;
	}
</style>
