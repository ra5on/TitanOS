<script lang="ts" module>
	import { PHOSPHOR_GLYPHS } from '#lib/components/phosphor.gen.ts';
	// PLAN 61: the filled, two-tone symbols of the desktop's programs, drawn
	// for TitanOS on a 24 px grid. White on a gradient; `c` is the darker
	// colour of the gradient for details.
	// 1.42 (§127): the program symbols are Phosphor's solid forms (MIT,
	// scripts/phosphor-icons.mjs), white on the program's gradient. Only the
	// agent keeps its own core with rings (owner 15 Nov 2026).
	const GLYPHS: Record<string, string> = {
		agent:
			'<circle cx="12" cy="12" r="3.7" fill="#f2915f"/><circle cx="10.8" cy="10.7" r="1.3" fill="#ffd9bf" fill-opacity=".8"/><path d="M12 5.2a6.8 6.8 0 0 1 6.4 4.5M12 18.8a6.8 6.8 0 0 1-6.4-4.5" stroke="#e07a4c" stroke-width="1.9" fill="none" stroke-linecap="round"/><path d="M20.3 12a8.3 8.3 0 0 1-2.4 5.9M3.7 12a8.3 8.3 0 0 1 2.4-5.9" stroke="#e07a4c" stroke-opacity=".6" stroke-width="1" fill="none" stroke-linecap="round"/>',
	};
	export const GRADIENTS: Record<string, [string, string]> = {
		blue: ['#5aa9ff', '#1f6fe0'],
		teal: ['#36d1c4', '#0e8f9a'],
		green: ['#4fd67a', '#1b9a4b'],
		orange: ['#ffb547', '#f07a1a'],
		violet: ['#a78bfa', '#6d3fe0'],
		grey: ['#e8ecf1', '#a4b0bd'],
		dark: ['#4a5563', '#1f2730'],
		red: ['#ff7a7a', '#e0393e'],
		yellow: ['#ffd84d', '#f0a91a'],
		pink: ['#ff8fc7', '#e0479a'],
		ember: ['#2c1f18', '#0d0f14'],
	};
</script>

<script lang="ts">
	import { onMount } from 'svelte';
	import { publicURL } from '#lib/app-links.ts';
	let {
		glyph = '',
		gradient = 'blue',
		image = '',
		name = '',
		size = 56,
	}: { glyph?: string; gradient?: string; image?: string; name?: string; size?: number } = $props();
	let failed = $state('');
	const url = $derived(
		image.startsWith('https://') || image.startsWith('/')
			? image.startsWith('/')
				? image
				: publicURL(image)
			: '',
	);
	// 1.42: no picture icons any more – every program draws its symbol.
	const art = false;
	let today = $state(new Date().getDate());
	const weekday = $derived(
		new Date(new Date().setDate(today)).toLocaleDateString(
			document.documentElement.lang || undefined,
			{ weekday: 'short' },
		),
	);
	onMount(() => {
		if (glyph !== 'calendar') return;
		const update = () => (today = new Date().getDate());
		const timer = setInterval(update, 60000);
		document.addEventListener('visibilitychange', update);
		return () => {
			clearInterval(timer);
			document.removeEventListener('visibilitychange', update);
		};
	});
	const colors = $derived(GRADIENTS[gradient] ?? GRADIENTS.blue);
	const initials = $derived(
		name
			.replace(/[^\p{L}\p{N}]/gu, '')
			.slice(0, 1)
			.toUpperCase() || '?',
	);
</script>

{#if url && failed !== url}
	<span class="icon app" style:width="{size}px" style:height="{size}px" aria-hidden="true">
		<img src={url} alt="" referrerpolicy="no-referrer" onerror={() => (failed = url)} />
	</span>
{:else if art}
	<span
		class="icon artwork"
		style:width="{size}px"
		style:height="{size}px"
		style:background-image={'url("/icons/nordlicht/' +
			glyph +
			(['files', 'store', 'shares'].includes(glyph) ? '.svg' : '.webp') +
			'")'}
		aria-hidden="true"
	>
		{#if glyph === 'calendar'}<span class="date" style:font-size="{size * 0.44}px">{today}</span
			>{/if}
	</span>
{:else}
	<span
		class="icon"
		class:light={gradient === 'grey'}
		style:width="{size}px"
		style:height="{size}px"
		style:--a={colors[0]}
		style:--c={colors[1]}
		aria-hidden="true"
	>
		{#if glyph === 'calendar'}
			<span class="day" style:font-size="{size * 0.17}px">{weekday}</span>
			<span class="num" style:font-size="{size * 0.46}px">{today}</span>
		{:else if GLYPHS[glyph]}
			<svg width={size * 0.58} height={size * 0.58} viewBox="0 0 24 24">{@html GLYPHS[glyph]}</svg>
		{:else if PHOSPHOR_GLYPHS[glyph]}
			<svg width={size * 0.6} height={size * 0.6} viewBox="0 0 256 256" fill="currentColor"
				>{@html PHOSPHOR_GLYPHS[glyph]}</svg
			>
		{:else}
			<b style:font-size="{size * 0.42}px">{initials}</b>
		{/if}
	</span>
{/if}

<style>
	.icon {
		display: inline-grid;
		place-items: center;
		flex: none;
		border-radius: 23%;
		background: linear-gradient(160deg, var(--a), var(--c));
		color: #fff;
		box-shadow:
			0 6px 16px rgb(0 0 0 / 0.28),
			inset 0 1px 0 rgb(255 255 255 / 0.35);
	}
	.artwork {
		position: relative;
		background-size: cover;
		background-position: center;
		box-shadow:
			inset 0 1px rgb(255 255 255 / 0.17),
			0 2px 6px rgb(0 0 0 / 0.18);
	}
	.date {
		position: absolute;
		inset: 39% 8% 13%;
		display: grid;
		place-items: center;
		line-height: 1;
		color: #141517;
		font-family: system-ui, sans-serif;
		font-weight: 750;
		font-variant-numeric: tabular-nums;
	}
	.day,
	.num {
		display: block;
		line-height: 1;
		font-family: system-ui, sans-serif;
		font-variant-numeric: tabular-nums;
	}
	.day {
		margin-bottom: 2%;
		font-weight: 650;
		text-transform: uppercase;
		opacity: 0.9;
	}
	.num {
		font-weight: 300;
	}
	.icon:has(.num) {
		grid-auto-flow: row;
		align-content: center;
	}
	.icon.light {
		color: #2b3440;
	}
	.icon.app {
		background: linear-gradient(160deg, #fff, #e9eef5);
	}
	.icon.app img {
		width: 68%;
		height: 68%;
		object-fit: contain;
	}
	b {
		font-weight: 700;
		line-height: 1;
	}
</style>
