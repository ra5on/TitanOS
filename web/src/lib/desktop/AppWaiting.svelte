<script lang="ts">
	// 1.80: what a window (or the page /nod) shows while its app is not there
	// to show: Nod starting, being updated, not answering yet. In words with a
	// symbol, never only a colour; a way to try again where that helps.
	import type { Snippet } from 'svelte';
	import { t } from '../i18n/index.svelte.ts';

	let {
		title,
		text = '',
		busy = true,
		onretry,
		link,
		splash,
	}: {
		title: string;
		text?: string;
		/** A running bar: the app is on its way (not for a final state like "no Nod"). */
		busy?: boolean;
		onretry?: () => void;
		/** A way on, e.g. back to TitanOS from the page /nod. */
		link?: { href: string; label: string };
		splash?: Snippet;
	} = $props();
</script>

<div class="waiting" role="status" aria-live="polite" data-app-waiting>
	{@render splash?.()}
	<h3>{title}</h3>
	{#if busy}<span class="bar" aria-hidden="true"><span></span></span>{/if}
	{#if text}<p>{text}</p>{/if}
	{#if onretry}<button type="button" class="btn" onclick={onretry}>{t('common.retry')}</button>{/if}
	{#if link}<a class="btn" href={link.href}>{link.label}</a>{/if}
</div>

<style>
	.waiting {
		position: absolute;
		inset: 0;
		display: flex;
		flex-direction: column;
		align-items: center;
		justify-content: center;
		gap: var(--space-2-5);
		padding: var(--space-5);
		background: var(--bg);
		color: var(--text);
		text-align: center;
		overflow: auto;
	}
	h3 {
		margin: var(--space-1-5) 0 0;
		font-size: var(--text-lg);
		overflow-wrap: break-word;
		hyphens: auto;
	}
	p {
		max-width: 28rem;
		margin: 0;
		color: var(--muted);
		line-height: 1.5;
		overflow-wrap: break-word;
		hyphens: auto;
	}
	.bar {
		position: relative;
		width: 120px;
		height: 4px;
		border-radius: 2px;
		overflow: hidden;
		background: color-mix(in srgb, var(--text) 14%, transparent);
	}
	.bar span {
		position: absolute;
		inset: 0 auto 0 0;
		width: 40%;
		border-radius: 2px;
		background: var(--accent);
		animation: slide 1.4s ease-in-out infinite;
	}
	@keyframes slide {
		from {
			transform: translateX(-100%);
		}
		to {
			transform: translateX(250%);
		}
	}
	@media (prefers-reduced-motion: reduce) {
		.bar span {
			animation: none;
			width: 100%;
			opacity: 0.5;
		}
	}
</style>
