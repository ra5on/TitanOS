<script lang="ts">
	import { motifPoints, motifOutline, type Motif } from './guide.ts';
	import type { Figure } from './activity.ts';
	import { css, dotAt, frames, periods, restAt } from './dots.ts';
	let {
		motif = '',
		shape,
		calm = false,
		paused = false,
		phase = { seconds: 0 },
	}: {
		motif?: Motif;
		/** 1.50 (§136): one of the eight figures; without it the orbit and motif. */
		shape?: Figure;
		calm?: boolean;
		paused?: boolean;
		phase?: { seconds: number };
	} = $props();
	let figure = $state<HTMLElement>();
	let moving = false;
	let lastShape: Motif = '';
	// Each dot keeps its identity across the orbit, the outline and the handoff.
	// The browser interpolates transform keyframes. There is no JS frame loop.
	function position(index: number, seconds: number, outline: Motif) {
		const angle = seconds * Math.PI + (index * 2 * Math.PI) / 3;
		const orbit = { x: Math.cos(angle) * 0.64, y: Math.sin(angle) * 0.35 };
		if (!outline) return orbit;
		const p = motifPoints(outline, seconds)[index];
		const blend = Math.min(1, Math.max(0, (1 - Math.cos((seconds * Math.PI) / 2)) * 0.68));
		return { x: orbit.x + (p.x - orbit.x) * blend, y: orbit.y + (p.y - orbit.y) * blend };
	}
	// 1.50 (§136, approved draft): the eight figures. Each dot plays one
	// cycle of its figure as an animation of transform and opacity only; a
	// new figure starts where the dots are and goes over to it softly
	// (450 ms). The clock (phase) runs on: a figure never starts anew after
	// a change of the page, and a paused one stands where it stopped.
	let lastFigure: Figure | undefined;
	let figureMoving = false;
	$effect(() => {
		const el = figure,
			kind = shape,
			still = calm,
			stopped = paused;
		if (!el || !kind) return;
		const elements = [...el.querySelectorAll<HTMLElement>('i')];
		const period = periods[kind],
			offset = phase.seconds,
			start = performance.now();
		const at = (i: number, ms: number) => css(dotAt(kind, i, (ms % period) / period));
		const set = (dot: HTMLElement, v: { transform: string; opacity: string }) => {
			dot.style.transform = v.transform;
			dot.style.opacity = v.opacity;
		};
		if (still || !el.animate) {
			figureMoving = false;
			lastFigure = kind;
			elements.forEach((dot, i) => set(dot, css(restAt(i))));
			return;
		}
		if (stopped) {
			figureMoving = false;
			lastFigure = kind;
			elements.forEach((dot, i) => set(dot, at(i, offset * 1000)));
			return;
		}
		const morph = figureMoving && lastFigure !== kind;
		figureMoving = true;
		lastFigure = kind;
		const soft = 450;
		const played: Animation[] = [];
		elements.forEach((dot, i) => {
			const from = {
				transform: dot.style.transform || css(restAt(i)).transform,
				opacity: dot.style.opacity || '1',
			};
			const cycle = dot.animate(frames(kind, i), {
				duration: period,
				iterations: Infinity,
				easing: 'linear',
			});
			cycle.currentTime = (offset * 1000) % period;
			played.push(cycle);
			if (morph)
				played.push(
					dot.animate([from, at(i, offset * 1000 + soft)], {
						duration: soft,
						easing: 'ease-in-out',
					}),
				);
		});
		return () => {
			phase.seconds = (offset + (performance.now() - start) / 1000) % 600;
			elements.forEach((dot) => {
				const now = getComputedStyle(dot);
				dot.style.transform = now.transform;
				dot.style.opacity = now.opacity;
			});
			played.forEach((a) => a.cancel());
		};
	});
	$effect(() => {
		if (shape) return;
		const el = figure,
			outline = motif,
			still = calm,
			stopped = paused;
		if (!el) return;
		const elements = [...el.querySelectorAll<HTMLElement>('i')];
		const start = performance.now(),
			offset = phase.seconds;
		const transform = (i: number, seconds: number) => {
			const { x, y } = position(i, seconds, outline);
			return 'translate3d(' + x * 235 + '%,' + y * 235 + '%,0)';
		};
		if (still || !el.animate) {
			moving = false;
			elements.forEach((dot, i) => (dot.style.transform = 'translateX(' + (i - 1) * 140 + '%)'));
			return;
		}
		if (stopped) {
			const coast = moving ? 0.09 : 0;
			moving = false;
			const settle = elements.map((dot, i) => {
				const from = transform(i, offset);
				const to = transform(i, offset + coast);
				dot.style.transform = to;
				return coast
					? dot.animate([{ transform: from }, { transform: to }], {
							duration: 180,
							easing: 'ease-out',
						})
					: undefined;
			});
			return () => {
				phase.seconds = (offset + coast * Math.min(1, (performance.now() - start) / 180)) % 4;
				settle.forEach((a) => a?.cancel());
			};
		}
		const duration = 4000;
		const morph = moving && outline !== lastShape;
		moving = true;
		lastShape = outline;
		const transitions: Animation[] = [];
		const animations = elements.map((dot, i) => {
			const keys = Array.from({ length: 81 }, (_, n) => ({
				transform: transform(i, offset + (n * duration) / 80000),
			}));
			const cycle = dot.animate(keys, { duration, iterations: Infinity, easing: 'linear' });
			if (morph)
				transitions.push(
					dot.animate(
						[{ transform: dot.style.transform }, { transform: transform(i, offset + 0.16) }],
						{ duration: 160, easing: 'ease-in-out' },
					),
				);
			return cycle;
		});
		return () => {
			phase.seconds = (offset + (performance.now() - start) / 1000) % 4;
			elements.forEach((dot) => (dot.style.transform = getComputedStyle(dot).transform));
			transitions.forEach((a) => a.cancel());
			animations.forEach((a) => a.cancel());
		};
	});
</script>

<span
	bind:this={figure}
	class="pa-dots"
	data-motif={shape ? undefined : motif}
	data-figure={shape}
	aria-hidden="true"
	>{#if motif && !shape && !calm && !paused}<svg viewBox="-1 -1 2 2"
			><polyline points={motifOutline(motif)} /></svg
		>{/if}<i></i><i></i><i></i></span
>

<style>
	.pa-dots {
		position: relative;
		flex: none;
		display: inline-grid;
		place-items: center;
		width: clamp(20px, calc(var(--ag-dot-size, 10px) * 2.2), 92px);
		aspect-ratio: 1;
		vertical-align: middle;
	}
	svg {
		position: absolute;
		inset: 0;
		width: 100%;
		height: 100%;
		opacity: 0.28;
		color: var(--pa-dots, var(--accent));
	}
	polyline {
		stroke: currentColor;
		stroke-width: 0.08;
		stroke-linejoin: round;
		fill: none;
	}
	i {
		position: absolute;
		width: 18%;
		aspect-ratio: 1;
		border-radius: 50%;
		background: var(--pa-dots, var(--accent));
	}
	/* As in the draft, some figures give the second and third dot the two
	   colours derived from the accent. */
	[data-figure='orbit'] i:nth-of-type(2),
	[data-figure='gather'] i:nth-of-type(2),
	[data-figure='spin'] i:nth-of-type(2),
	[data-figure='swap'] i:nth-of-type(2) {
		background: var(--pa-trail-2, var(--pa-dots, var(--accent)));
	}
	[data-figure='orbit'] i:nth-of-type(3),
	[data-figure='gather'] i:nth-of-type(3),
	[data-figure='spin'] i:nth-of-type(3),
	[data-figure='swap'] i:nth-of-type(3) {
		background: var(--pa-trail-3, var(--pa-dots, var(--accent)));
	}
</style>
