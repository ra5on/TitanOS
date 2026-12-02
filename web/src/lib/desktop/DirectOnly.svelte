<script lang="ts">
	// 1.71: an app that opens only directly (Nod, `onlyDirect`) and was not
	// reached under its own name. The remote view cannot show it, so this
	// says why and offers a tab of its own and another try.
	import Icon from '../components/Icon.svelte';
	import { t } from '../i18n/index.svelte.ts';

	let { title, onretry, onopentab }: { title: string; onretry: () => void; onopentab: () => void } =
		$props();
</script>

<div class="only" role="status">
	<Icon name="monitor" size={36} />
	<h3>{t('desktop.direct.only.title')}</h3>
	<p>{t('desktop.direct.only.text', { app: title })}</p>
	<div class="actions">
		<button type="button" class="btn btn-primary" onclick={onopentab}
			>{t('desktop.window.openTab')}</button
		>
		<button type="button" class="btn" onclick={onretry}>{t('common.retry')}</button>
	</div>
</div>

<style>
	.only {
		position: absolute;
		inset: 0;
		display: flex;
		flex-direction: column;
		align-items: center;
		justify-content: center;
		gap: var(--space-3);
		padding: 30px;
		text-align: center;
		background: var(--bg);
		color: var(--text);
	}
	.only :global(svg) {
		color: var(--muted);
	}
	h3 {
		margin: 0;
	}
	p {
		margin: 0;
		max-width: 480px;
		color: var(--muted);
		line-height: 1.5;
	}
	.actions {
		display: flex;
		flex-wrap: wrap;
		justify-content: center;
		gap: var(--space-2-5);
	}
</style>
