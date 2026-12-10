<script lang="ts">
	// PLAN 65-3: a page that failed. In a window of the desktop the title bar
	// names it (no big "500" inside the window); elsewhere a calm note with
	// the way back. 1.98: the technical cause stays visible and copyable
	// (status, message, address, time, browser), whole and wrapped – a
	// report "Beim Laden ist ein Fehler aufgetreten" alone did not say which
	// part failed. hooks.client.ts hands the real message of an unexpected
	// error of a load or a navigation in (SvelteKit would say only "Internal
	// Error"). A crash while a page is drawn is caught by SvelteKit's
	// boundary, which hands the thrown error in as the prop `error` and
	// leaves page.status/page.error as they were: that error counts first.
	import { page } from '$app/state';
	import { t } from '#lib/i18n/index.svelte.ts';
	import { pageTitle } from '#lib/page-title.svelte.ts';
	import { windowView } from '#lib/desktop/mode.svelte.ts';

	let { error: caught }: { error?: unknown } = $props();

	/** The thrown error of a page that crashed while drawn, as text. */
	function thrown(value: unknown): string {
		if (value instanceof Error)
			return value.message ? `${value.name}: ${value.message}` : value.name;
		if (value && typeof value === 'object' && 'message' in value)
			return String((value as { message: unknown }).message);
		return value === undefined || value === null ? '' : String(value);
	}
	const crashed = $derived(caught !== undefined && caught !== null);
	// A crash while drawing has no status of its own: it is an unexpected error (500).
	const status = $derived(crashed && page.status < 400 ? 500 : page.status);
	const missing = $derived(status === 404);
	const title = $derived(t(missing ? 'placeholder.title' : 'desktop.error.title'));
	$effect(() => {
		const shown = title;
		pageTitle.value = shown;
		return () => {
			if (pageTitle.value === shown) pageTitle.value = '';
		};
	});

	// The moment the page failed (not when it was copied).
	const when = new Date().toISOString();
	const route = $derived(page.url.pathname + page.url.search);
	const message = $derived((crashed ? thrown(caught) : '') || page.error?.message || '');
	const agent = typeof navigator === 'undefined' ? '' : navigator.userAgent;
	const report = $derived(
		[
			`${t('desktop.error.status')}: ${status}`,
			`${t('desktop.error.message')}: ${message || '–'}`,
			`${t('desktop.error.route')}: ${route}`,
			`${t('desktop.error.time')}: ${when}`,
			`${t('desktop.error.browser')}: ${agent || '–'}`,
		].join('\n'),
	);

	let block = $state<HTMLPreElement | null>(null);
	let copyNote = $state('');

	/** Selects the details, for copying by hand. */
	function selectBlock(): boolean {
		const selection = window.getSelection();
		if (!block || !selection) return false;
		const range = document.createRange();
		range.selectNodeContents(block);
		selection.removeAllRanges();
		selection.addRange(range);
		return true;
	}

	async function copy() {
		copyNote = '';
		// navigator.clipboard is missing over plain http in the home network.
		if (navigator.clipboard?.writeText) {
			try {
				await navigator.clipboard.writeText(report);
				copyNote = t('desktop.error.copied');
				return;
			} catch {
				// Refused (no permission): the way by hand below.
			}
		}
		if (!selectBlock()) return;
		let copied = false;
		try {
			copied = document.execCommand('copy');
		} catch {
			copied = false;
		}
		copyNote = t(copied ? 'desktop.error.copied' : 'desktop.error.selected');
	}
</script>

<section class="tile" role="alert">
	<h1 class:sr-only={windowView()}>{title}</h1>
	<p class="muted">
		{t(missing ? 'placeholder.text' : 'desktop.error.text')}
		<span class="code mono">({status})</span>
	</p>
	<div class="row">
		{#if !missing}
			<button type="button" onclick={() => location.reload()}>{t('ui.retry')}</button>
		{/if}
		<a href="/">{t('desktop.phone.home')}</a>
	</div>
	<div class="details">
		<h2>{t('desktop.error.details')}</h2>
		<pre class="mono" bind:this={block}>{report}</pre>
		<div class="row start">
			<button type="button" class="btn" onclick={copy}>{t('desktop.error.copy')}</button>
			{#if copyNote}<span class="muted" role="status">{copyNote}</span>{/if}
		</div>
	</div>
</section>

<style>
	section {
		margin: var(--space-5);
		padding: 32px;
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
		align-items: center;
		text-align: center;
	}
	h1 {
		font-size: var(--text-xl);
		font-weight: 600;
	}
	h2 {
		font-size: var(--text-sm);
		font-weight: 600;
	}
	.row {
		display: flex;
		gap: var(--space-3);
		align-items: center;
		flex-wrap: wrap;
		justify-content: center;
	}
	.row.start {
		justify-content: flex-start;
	}
	.code {
		overflow-wrap: anywhere;
	}
	.details {
		align-self: stretch;
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
		margin-top: var(--space-3);
		text-align: start;
		min-width: 0;
	}
	pre {
		margin: 0;
		padding: var(--space-3);
		border-radius: 10px;
		background: color-mix(in srgb, currentColor 6%, transparent);
		font-size: var(--text-sm);
		white-space: pre-wrap;
		overflow-wrap: anywhere;
		user-select: text;
	}
	@media (max-width: 480px) {
		section {
			margin: var(--space-3);
			padding: var(--space-4);
		}
	}
</style>
