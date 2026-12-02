<script lang="ts">
	// 1.71: an app that opens only directly (Nod) full screen on the phone,
	// under its own name like its desktop window; the remote view cannot show
	// it. Not reached (an IP address, a tunnel, no answer in time): a note
	// with a tab of its own and another try.
	import Icon from '../components/Icon.svelte';
	import { t } from '../i18n/index.svelte.ts';
	import DirectOnly from './DirectOnly.svelte';
	import DirectView from './DirectView.svelte';

	let {
		app,
		title,
		onback,
		onopentab,
	}: { app: string; title: string; onback: () => void; onopentab: () => void } = $props();

	let failed = $state(false);
</script>

<div class="phone-direct">
	<header class="phone-head">
		<button type="button" class="icon-btn" onclick={onback} aria-label={t('desktop.phone.home')}
			><Icon name="chevronLeft" size={22} /></button
		>
		<b class="title">{title}</b>
		<span class="fill"></span>
		<button
			type="button"
			class="icon-btn"
			onclick={onopentab}
			aria-label={t('desktop.window.openTab')}
			title={t('desktop.window.openTab')}><Icon name="external" size={19} /></button
		>
	</header>
	<div class="body">
		{#if failed}
			<DirectOnly {title} onretry={() => (failed = false)} {onopentab} />
		{:else}
			<DirectView {app} {title} onfallback={() => (failed = true)} />
		{/if}
	</div>
</div>

<style>
	.phone-direct {
		flex: 1;
		min-width: 0;
		display: flex;
		flex-direction: column;
	}
	.phone-head {
		flex: none;
		display: flex;
		align-items: center;
		gap: var(--space-1);
		min-height: calc(64px + var(--phone-top));
		padding: calc(12px + var(--phone-top)) var(--space-1-5) 0;
		background: var(--header);
		border-bottom: 1px solid var(--border);
		color: var(--text);
		font-size: var(--text-sm);
		user-select: none;
		-webkit-user-select: none;
	}
	.title {
		min-width: 0;
		overflow-wrap: break-word;
		hyphens: auto;
	}
	.fill {
		flex: 1;
	}
	.icon-btn {
		display: grid;
		place-items: center;
		flex: none;
		width: 44px;
		height: 44px;
		border: 0;
		border-radius: 7px;
		background: none;
		color: var(--text);
		cursor: pointer;
	}
	.icon-btn:hover {
		background: color-mix(in srgb, var(--text) 9%, transparent);
	}
	.body {
		position: relative;
		flex: 1;
		min-height: 0;
	}
</style>
