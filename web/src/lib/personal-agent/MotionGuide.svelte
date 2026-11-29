<script lang="ts">
	import { tick, untrack } from 'svelte';
	import AgentDots from './AgentDots.svelte';
	import type { Cue } from './guide.ts';
	let {
		cue,
		mode,
		reduced,
	}: { cue: Cue | null; mode: 'full' | 'subtle' | 'off'; reduced: boolean } = $props();
	let guide = $state<HTMLElement>();
	let showing = $state(false);
	function targetRect(target?: HTMLElement) {
		if (!target) return;
		const rect = target.getBoundingClientRect();
		const sheet = target.closest('.pa-sheet');
		if (!sheet) return rect;
		// Fly translates a sheet on entry. Aim at its final position so the trail
		// meets the source and doesn't extend the scroll area below the window.
		const transform = getComputedStyle(sheet).transform;
		if (transform === 'none') return rect;
		const offset = new DOMMatrixReadOnly(transform);
		return new DOMRect(rect.x - offset.m41, rect.y - offset.m42, rect.width, rect.height);
	}
	function ripple(target: HTMLElement, root: HTMLElement, animations: Animation[]) {
		const box = targetRect(target);
		if (!box) return;
		const origin = root.getBoundingClientRect();
		const own = parseFloat(getComputedStyle(target).borderTopLeftRadius) || 0;
		// A square target gets a soft rounding too, so no corner ever shows.
		const radius = Math.max(own, Math.min(16, box.height / 2));
		const host = document.createElement('span');
		host.className = 'pa-ripple';
		Object.assign(host.style, {
			left: box.left - origin.left + 'px',
			top: box.top - origin.top + 'px',
			width: box.width + 'px',
			height: box.height + 'px',
			borderRadius: radius + 'px',
		});
		const drop = document.createElement('i');
		const size = Math.hypot(box.width, box.height) * 1.1;
		Object.assign(drop.style, { width: size + 'px', height: size + 'px' });
		host.append(drop);
		root.append(host);
		const spread = drop.animate(
			[
				{ transform: 'translate(-50%, -50%) scale(0.05)', opacity: 0.75 },
				{ transform: 'translate(-50%, -50%) scale(1)', opacity: 0 },
			],
			{ duration: 720, easing: 'cubic-bezier(0.2, 0.7, 0.3, 1)' },
		);
		const lift = target.animate(
			[
				{ transform: 'none' },
				{ transform: 'translateY(-1px) scale(1.012)' },
				{ transform: 'none' },
			],
			{ duration: 520, easing: 'ease-out' },
		);
		animations.push(spread, lift);
		spread.finished.then(
			() => host.remove(),
			() => host.remove(),
		);
	}
	$effect(() => {
		const root = guide?.parentElement,
			el = guide,
			current = cue;
		if (!current || !el || !root || mode === 'off' || reduced || !el.animate) {
			showing = false;
			return;
		}
		let cancelled = false;
		const animations: Animation[] = [];
		const subtle = mode === 'subtle';
		async function follow() {
			await tick();
			if (cancelled || !current || !el || !root) return;
			const origin = root.getBoundingClientRect();
			const targets = [...root.querySelectorAll<HTMLElement>('[data-guide]')];
			const points = current.stops
				.map((id) =>
					targetRect(targets.find((n) => n.dataset.guide === id && n.getClientRects().length)),
				)
				.filter((p) => p && p.width && p.height);
			if (!points.length) return;
			const half = el.offsetWidth / 2;
			const frames = points.map((p) => ({
				transform:
					'translate3d(' +
					(p!.left + p!.width / 2 - origin.left - half) +
					'px,' +
					(p!.top + p!.height / 2 - origin.top - half) +
					'px,0)',
			}));
			if (current.origin && !subtle) {
				const frame = {
					transform:
						'translate3d(' +
						(current.origin.x - half) +
						'px,' +
						(current.origin.y - half) +
						'px,0)',
				};
				if (frame.transform !== frames[0].transform) frames.unshift(frame);
			}
			showing = true;
			const final = frames.at(-1)!;
			if (!subtle && frames.length > 1) {
				for (const [i, trail] of [...el.querySelectorAll<HTMLElement>('.trail')].entries()) {
					const delayed = trail.animate(
						[{ opacity: 0 }, { opacity: 0.55 - i * 0.1 }, { opacity: 0 }],
						{ duration: Math.min(1100, points.length * 195), delay: i * 52 },
					);
					animations.push(delayed);
				}
			}
			const flight = el.animate(
				subtle
					? [
							{ ...final, opacity: 0 },
							{ ...final, opacity: 1 },
						]
					: frames.length === 1
						? [
								{ ...final, opacity: 0 },
								{ ...final, opacity: 1 },
							]
						: frames,
				{
					duration: subtle ? 160 : Math.min(1150, Math.max(250, frames.length * 190)),
					easing: 'cubic-bezier(.22,.8,.27,1)',
					fill: 'forwards',
				},
			);
			animations.push(flight);
			try {
				await flight.finished;
				if (cancelled) return;
				if (!subtle) {
					const dest = current.stops.at(-1);
					const target = [...root.querySelectorAll<HTMLElement>('[data-guide]')].find(
						(n) => n.dataset.guide === dest && n.getClientRects().length,
					);
					// 1.42 (owner 28.11.2026: "immer ein Rechteck, was dann aufploppt.
					// Das sieht dann unschön aus"; proposal accepted): no frame. The
					// dot lands and spreads as a soft round light, like a drop in
					// water, inside the target's own rounding; the target lifts a
					// little and the light fades.
					if (target) ripple(target, root, animations);
				}
				if (current.hold) return;
				const fade = el.animate([{ opacity: 1 }, { opacity: 0 }], {
					duration: 200,
					fill: 'forwards',
				});
				animations.push(fade);
				await fade.finished;
				if (!cancelled) showing = false;
			} catch {
				/* navigation replaces a running flight */
			}
		}
		void untrack(follow);
		return () => {
			cancelled = true;
			for (const a of animations) a.cancel();
			showing = false;
		};
	});
</script>

<span bind:this={guide} class="guide" class:active={showing} aria-hidden="true"
	><i class="trail"></i><i class="trail second"></i><AgentDots
		motif={cue?.motif || ''}
		calm={!showing || mode !== 'full' || reduced || !!cue?.hold}
	/></span
>

<style>
	.guide {
		position: absolute;
		left: 0;
		top: 0;
		display: grid;
		place-items: center;
		width: var(--ag-dot-size, 22px);
		height: var(--ag-dot-size, 22px);
		z-index: 9;
		pointer-events: none;
		visibility: hidden;
		filter: drop-shadow(0 0 5px var(--pa-trail));
		will-change: transform;
	}
	.trail {
		position: absolute;
		width: 42%;
		height: 14%;
		background: var(--pa-trail);
		border-radius: 100%;
		opacity: 0;
		transform: translate(-85%, 25%);
	}
	.trail.second {
		transform: translate(-145%, 25%);
		width: 32%;
	}
	/* The light of a landing dot (ripple): round, inside the target's rounding. */
	:global(.pa-ripple) {
		position: absolute;
		z-index: 8;
		overflow: hidden;
		pointer-events: none;
	}
	:global(.pa-ripple > i) {
		position: absolute;
		left: 50%;
		top: 50%;
		border-radius: 50%;
		background: radial-gradient(
			circle,
			color-mix(in srgb, var(--pa-trail) 88%, transparent) 0,
			color-mix(in srgb, var(--pa-trail) 38%, transparent) 38%,
			transparent 66%
		);
		transform: translate(-50%, -50%) scale(0.05);
		opacity: 0;
	}
	.guide.active {
		visibility: visible;
	}
	@media (prefers-reduced-motion: reduce) {
		.guide {
			display: none;
		}
	}
</style>
