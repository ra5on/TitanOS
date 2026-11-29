<script lang="ts">
	// PLAN 75-19 (style W4, Windows-11 Explorer): the figures of a view in one
	// thin line at the bottom of the window instead of a tile per figure. In a
	// window of the desktop it stays at the window's lower edge; elsewhere it
	// ends the page.
	import type { Snippet } from 'svelte';
	import { inWindow, phoneView } from '#lib/desktop/mode.svelte.ts';

	let { children, label }: { children: Snippet; label?: string } = $props();

	// Pinned to the lower edge in a window. On the phone the line is not
	// shown at all (PLAN 90-5, owner 14.11.2026: the figures at the bottom of
	// the small screen are of no use there and take room from the page).
	const phone = $derived(phoneView());
	const pinned = $derived(inWindow && !phone);
	let bar = $state<HTMLElement>();

	// The page ends above the bar, however many rows its figures take in a
	// narrow window: the last rows of the page are never covered.
	$effect(() => {
		if (!pinned || !bar) return;
		const body = document.body;
		// The bar hangs on the body itself. Left where the page puts it, any
		// box around it with a blur, a transform or a filter (a glass tile)
		// becomes the frame of "fixed", and the bar stands below the list in
		// the middle of the window instead of at its lower edge.
		// 1.47 (owner 29.11.2026): moved there it is no longer where Svelte put
		// it, so leaving the page did not take it away – the bar of
		// "Maschinen" stayed over "Neue Maschine", without its room below the
		// page. A mark keeps its place; leaving puts it back (or removes it).
		const own = bar;
		const mark = document.createComment('statusbar');
		if (own.parentElement !== body) {
			own.before(mark);
			body.appendChild(own);
		}
		const room = () => body.style.setProperty('--statusbar-height', own.offsetHeight + 'px');
		const observer = new ResizeObserver(room);
		observer.observe(own);
		room();
		body.classList.add('has-statusbar');
		return () => {
			observer.disconnect();
			body.classList.remove('has-statusbar');
			body.style.removeProperty('--statusbar-height');
			if (mark.isConnected) mark.replaceWith(own);
			else own.remove();
		};
	});
</script>

{#if !phone}
	<footer class="statusbar" class:pinned bind:this={bar} aria-label={label}>
		{@render children()}
	</footer>
{/if}

<style>
	.statusbar {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		column-gap: var(--space-4);
		row-gap: var(--space-1);
		min-height: 28px;
		margin-top: var(--space-3);
		padding: var(--space-1) var(--space-4);
		border-top: 1px solid var(--border);
		background: color-mix(in srgb, var(--surface) 92%, var(--bg));
		color: var(--muted);
		font-size: var(--text-sm);
	}
	.pinned {
		position: fixed;
		z-index: 20;
		left: 0;
		right: 0;
		bottom: 0;
		margin: 0;
		padding-bottom: calc(var(--space-1) + env(safe-area-inset-bottom, 0px));
	}
	:global(body.has-statusbar) {
		padding-bottom: var(--statusbar-height, 30px);
	}
	.statusbar :global(b) {
		color: var(--text);
		font-weight: 600;
		font-variant-numeric: tabular-nums;
	}
	.statusbar :global(.warn) {
		color: var(--warn, #fbbf24);
	}
	.statusbar :global(.end) {
		margin-left: auto;
	}
	@media (max-width: 560px) {
		.statusbar :global(.end) {
			margin-left: 0;
		}
	}
	.statusbar :global(button) {
		padding: 0 var(--space-1);
		border: 0;
		background: none;
		color: inherit;
		font: inherit;
		cursor: pointer;
	}
</style>
