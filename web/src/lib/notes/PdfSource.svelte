<script lang="ts">
	import { untrack } from 'svelte';
	import type { PDFDocumentProxy, RenderTask } from 'pdfjs-dist';
	import workerUrl from 'pdfjs-dist/legacy/build/pdf.worker.min.mjs?url';
	import { t } from '#lib/i18n/index.svelte.ts';
	import type { Attachment } from './api.ts';
	import type { PdfReference, PdfRegion } from './blocks.ts';
	let {
		source,
		files,
		load,
		readOnly,
		onchange,
	}: {
		source: PdfReference;
		files: Attachment[];
		load: (id: string) => Promise<ArrayBuffer>;
		readOnly: boolean;
		onchange: (next: PdfReference) => void;
	} = $props();
	const attachmentID = $derived(source.attachment),
		referencePage = $derived(source.page);
	const attached = $derived(
		files.filter((f) => f.type === 'application/pdf' || f.name.toLowerCase().endsWith('.pdf')),
	);
	let opened = $state(false),
		pdf = $state.raw<PDFDocumentProxy | null>(null),
		loading = $state(false),
		error = $state(false);
	let canvas = $state<HTMLCanvasElement>(),
		surface = $state<HTMLElement>(null!),
		width = $state(0),
		ready = $state(false);
	let drawing = $state<{
		x: number;
		y: number;
		endX: number;
		endY: number;
		pointer: number;
	} | null>(null);
	function region(x: number, y: number, x2: number, y2: number): PdfRegion {
		return { x: Math.min(x, x2), y: Math.min(y, y2), w: Math.abs(x2 - x), h: Math.abs(y2 - y) };
	}
	const mark = $derived(
		drawing ? region(drawing.x, drawing.y, drawing.endX, drawing.endY) : source.region,
	);
	$effect(() => {
		const id = attachmentID,
			show = opened;
		let stopped = false;
		let close: (() => void) | undefined;
		pdf = null;
		error = false;
		loading = false;
		drawing = null;
		if (show && id) {
			loading = true;
			const get = untrack(() => load);
			void Promise.all([import('pdfjs-dist/legacy/build/pdf.mjs'), get(id)])
				.then(async ([lib, data]) => {
					if (stopped) return;
					lib.GlobalWorkerOptions.workerSrc = workerUrl;
					const task = lib.getDocument({
						data: new Uint8Array(data),
						useWasm: false,
						enableXfa: false,
						cMapUrl: '/notes-pdf/cmaps/',
						cMapPacked: true,
						standardFontDataUrl: '/notes-pdf/standard_fonts/',
						wasmUrl: '/notes-pdf/wasm/',
						iccUrl: '/notes-pdf/iccs/',
					});
					close = () => {
						void task.destroy().catch(() => {});
					};
					const doc = await task.promise;
					if (!stopped) pdf = doc;
				})
				.catch(() => {
					if (!stopped) error = true;
				})
				.finally(() => {
					if (!stopped) loading = false;
				});
		}
		return () => {
			stopped = true;
			close?.();
		};
	});
	$effect(() => {
		const doc = pdf,
			element = canvas,
			available = width,
			page = referencePage;
		let stopped = false,
			task: RenderTask | undefined;
		ready = false;
		if (!doc || !element || !available) return;
		error = false;
		void doc
			.getPage(Math.min(page, doc.numPages))
			.then(async (pg) => {
				if (stopped) return;
				const natural = pg.getViewport({ scale: 1 }),
					scale = Math.min(
						(available * Math.min(devicePixelRatio || 1, 2)) / natural.width,
						2200 / Math.max(natural.width, natural.height),
					);
				const vp = pg.getViewport({ scale });
				element.width = Math.ceil(vp.width);
				element.height = Math.ceil(vp.height);
				task = pg.render({ canvas: element, viewport: vp });
				await task.promise;
				if (!stopped) ready = true;
			})
			.catch(() => {
				if (!stopped) error = true;
			});
		return () => {
			stopped = true;
			task?.cancel();
		};
	});
	function pos(e: PointerEvent) {
		const box = surface.getBoundingClientRect();
		return {
			x: Math.max(0, Math.min(1, (e.clientX - box.x) / box.width)),
			y: Math.max(0, Math.min(1, (e.clientY - box.y) / box.height)),
		};
	}
	function begin(e: PointerEvent) {
		if (readOnly || !ready || e.button !== 0) return;
		const p = pos(e);
		drawing = { ...p, endX: p.x, endY: p.y, pointer: e.pointerId };
		(e.currentTarget as HTMLElement).setPointerCapture(e.pointerId);
	}
	function move(e: PointerEvent) {
		if (drawing?.pointer === e.pointerId) {
			const p = pos(e);
			drawing.endX = p.x;
			drawing.endY = p.y;
		}
	}
	function finish(e: PointerEvent) {
		if (drawing?.pointer !== e.pointerId) return;
		move(e);
		const area = mark;
		drawing = null;
		if (area && area.w > 0.005 && area.h > 0.005) onchange({ ...source, region: area });
	}
	function nudge(e: KeyboardEvent) {
		if (readOnly || !ready) return;
		const offsets: Record<string, [number, number]> = {
			ArrowLeft: [-0.02, 0],
			ArrowRight: [0.02, 0],
			ArrowUp: [0, -0.02],
			ArrowDown: [0, 0.02],
		};
		const step = offsets[e.key];
		if (!step) return;
		e.preventDefault();
		const a = source.region ?? { x: 0.2, y: 0.2, w: 0.5, h: 0.1 };
		const next = e.shiftKey
			? {
					...a,
					w: Math.min(1 - a.x, Math.max(0.02, a.w + step[0])),
					h: Math.min(1 - a.y, Math.max(0.02, a.h + step[1])),
				}
			: {
					...a,
					x: Math.max(0, Math.min(1 - a.w, a.x + step[0])),
					y: Math.max(0, Math.min(1 - a.h, a.y + step[1])),
				};
		onchange({ ...source, region: next });
	}
</script>

{#if !readOnly}
	<label
		>{t('notes.pdf.file')}<select
			class="field"
			value={source.attachment}
			onchange={(e) => {
				onchange({ ...source, attachment: e.currentTarget.value, page: 1, region: null });
				opened = !!e.currentTarget.value;
			}}
		>
			<option value="">{t('notes.pdf.choose')}</option>{#each attached as file}<option
					value={file.id}>{file.name}</option
				>{/each}
		</select></label
	>
	{#if !attached.length}<small class="muted">{t('notes.pdf.attachHint')}</small>{/if}
	<label
		>{t('notes.pdf.caption')}<input
			class="field"
			maxlength="400"
			value={source.caption}
			onchange={(e) => onchange({ ...source, caption: e.currentTarget.value })}
		/></label
	>
{:else}
	<strong>{attached.find((f) => f.id === source.attachment)?.name ?? t('notes.pdf.file')}</strong>
	{#if source.caption}<p>{source.caption}</p>{/if}
{/if}
{#if source.attachment}
	<div class="pdfbar">
		<button class="btn" type="button" aria-expanded={opened} onclick={() => (opened = !opened)}
			>{t(opened ? 'common.close' : 'notes.pdf.open')}</button
		>
		{#if opened && !readOnly && pdf}<label
				>{t('notes.pdf.page')}<input
					type="number"
					class="field page"
					min="1"
					max={pdf.numPages}
					value={source.page}
					onchange={(e) => {
						const page = Math.max(
							1,
							Math.min(pdf!.numPages, Math.trunc(e.currentTarget.valueAsNumber) || 1),
						);
						if (page !== source.page) onchange({ ...source, page, region: null });
						e.currentTarget.value = String(page);
					}}
				/></label
			>{:else}<span>{t('notes.pdf.onPage', { page: source.page })}</span>{/if}
	</div>
{/if}
{#if loading}<p class="muted" role="status">{t('common.loading')}</p>{/if}
{#if error}<p class="notice-error" role="alert">{t('notes.pdf.failed')}</p>{/if}
{#if opened && pdf}
	<div bind:clientWidth={width} class="pdf-view">
		<div class="page-box" bind:this={surface}>
			<canvas bind:this={canvas} aria-label={t('notes.pdf.onPage', { page: source.page })}></canvas>
			{#if mark && ready}<span
					class="area"
					style:left={mark.x * 100 + '%'}
					style:top={mark.y * 100 + '%'}
					style:width={mark.w * 100 + '%'}
					style:height={mark.h * 100 + '%'}
				></span>{/if}
			{#if !readOnly}<button
					class="selector"
					type="button"
					aria-label={t('notes.pdf.select')}
					onpointerdown={begin}
					onpointermove={move}
					onpointerup={finish}
					onpointercancel={() => (drawing = null)}
					onkeydown={nudge}
				></button>{/if}
		</div>
	</div>
	{#if !readOnly}<small class="muted">{t('notes.pdf.hint')}</small>{/if}
{/if}

<style>
	label,
	.pdfbar {
		display: flex;
		align-items: center;
		gap: 8px;
		flex-wrap: wrap;
	}
	.field {
		max-width: 100%;
		min-width: 0;
		min-height: 44px;
	}
	.page {
		width: 5em;
	}
	.pdf-view,
	.page-box {
		width: 100%;
		min-width: 0;
	}
	.page-box {
		position: relative;
	}
	canvas {
		display: block;
		width: 100%;
		height: auto;
	}
	.area {
		position: absolute;
		background: color-mix(in srgb, var(--accent) 25%, transparent);
		outline: 2px solid var(--accent);
		pointer-events: none;
	}
	.selector {
		position: absolute;
		inset: 0 !important;
		width: 100%;
		height: 100%;
		padding: 0;
		border: 0;
		background: transparent;
		touch-action: none;
		cursor: crosshair;
	}
</style>
