<script lang="ts">
	// 1.80/1.98: an app asks to open a page on this device (Nod's sign-in at
	// Composio, Google, ChatGPT, a link in an answer); opened only by this
	// click (pop-up blockers), never by itself. Remote view and direct
	// window alike.
	import { t } from '../i18n/index.svelte.ts';

	let { url, app, onclose }: { url: string; app: string; onclose: () => void } = $props();
	const host = $derived(new URL(url).host);
</script>

<div
	class="open-ask"
	role="alertdialog"
	aria-label={t('viewer.open.title', { app, host })}
	data-open-ask
>
	<p class="open-title">{t('viewer.open.title', { app, host })}</p>
	<p class="muted small address">{url}</p>
	<p class="muted small">{t('viewer.open.text')}</p>
	<div class="open-actions">
		<button
			type="button"
			class="btn btn-primary"
			onclick={() => {
				window.open(url, '_blank', 'noopener,noreferrer');
				onclose();
			}}>{t('viewer.open.open')}</button
		>
		<button type="button" class="btn" onclick={onclose}>{t('common.cancel')}</button>
	</div>
</div>

<style>
	.open-ask {
		position: absolute;
		left: 50%;
		bottom: calc(18px + env(safe-area-inset-bottom));
		z-index: 4;
		transform: translateX(-50%);
		width: min(420px, calc(100% - 32px));
		max-height: calc(100% - 36px);
		overflow-y: auto;
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
		padding: var(--space-3) var(--space-4);
		border: 1px solid var(--border);
		border-radius: 14px;
		background: var(--surface);
		color: var(--text);
		box-shadow: var(--shadow-menu);
	}
	.open-title {
		margin: 0;
		font-weight: 600;
		overflow-wrap: anywhere;
	}
	.open-ask .muted {
		margin: 0;
	}
	.address {
		overflow-wrap: anywhere;
		font-family: var(--font-mono, monospace);
	}
	.open-actions {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
		justify-content: flex-end;
	}
</style>
