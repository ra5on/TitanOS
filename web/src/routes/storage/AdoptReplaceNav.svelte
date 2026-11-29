<script lang="ts">
	// 1.44 (§127): "Übernehmen und Ersetzen" is one entry of the side bar;
	// its two pages lead to each other with these two pills.
	import { page } from '$app/state';
	import { t } from '#lib/i18n/index.svelte.ts';
	const here = $derived(page.url.pathname.replace(/\/$/, ''));
</script>

<nav class="pills" aria-label={t('desktop.side.adoptReplace')}>
	<a href="/storage/import" aria-current={here === '/storage/import' ? 'page' : undefined}
		>{t('ops.import')}</a
	>
	<a href="/storage/replace" aria-current={here === '/storage/replace' ? 'page' : undefined}
		>{t('desktop.side.replace')}</a
	>
</nav>

<style>
	.pills {
		display: inline-flex;
		flex-wrap: wrap;
		align-self: flex-start;
		gap: 2px;
		padding: 3px;
		border-radius: 999px;
		background: var(--ios-fill, var(--chip));
	}
	.pills a {
		padding: var(--space-1-5) var(--space-3);
		border-radius: 999px;
		color: var(--text);
		font-size: var(--text-sm);
		text-decoration: none;
	}
	.pills a[aria-current='page'] {
		background: var(--surface);
		font-weight: 600;
		box-shadow: 0 1px 2px rgb(0 0 0 / 0.3);
	}
	.pills a:focus-visible {
		outline: 2px solid var(--accent);
		outline-offset: 1px;
	}
	@media (max-width: 760px), (pointer: coarse) {
		.pills a {
			min-height: 44px;
			display: inline-flex;
			align-items: center;
		}
	}
</style>
