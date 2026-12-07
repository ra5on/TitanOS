<script lang="ts">
	// The Kyce side panel of Mail, Calendar and Contacts (1.92): the
	// account's own instance in a frame, opened with what is selected. The
	// chat exists once, in Kyce; TitanOS only says what the person looks at.
	import DirectView from '#lib/desktop/DirectView.svelte';
	import Icon from '#lib/components/Icon.svelte';
	import { t } from '#lib/i18n/index.svelte.ts';
	import { kycePath, myKyce, openKyce, type KyceContext } from './open.ts';
	import type { Instance } from './kyce-app.ts';

	let {
		ctx,
		phone = false,
		onclose,
	}: { ctx: KyceContext; phone?: boolean; onclose: () => void } = $props();
	let inst = $state<Instance | null>(null),
		loaded = $state(false),
		fallback = $state(false);
	$effect(() => {
		myKyce().then((v) => {
			inst = v;
			loaded = true;
		});
	});
	const running = $derived(!!inst?.app && inst.state === 'running');
	const next = $derived(kycePath(ctx));
</script>

<section class="kyce-panel" class:phone aria-label={t('kyceapp.panel.title')}>
	<header>
		<strong><Icon name="sparkle" size={18} /> {t('kyceapp.panel.title')}</strong>
		{#if running}<button
				type="button"
				class="icon"
				title={t('kyceapp.panel.tab')}
				aria-label={t('kyceapp.panel.tab')}
				onclick={() => void openKyce(ctx)}><Icon name="external" size={18} /></button
			>{/if}<button type="button" class="icon" aria-label={t('common.close')} onclick={onclose}
			><Icon name="close" size={18} /></button
		>
	</header>
	<div class="body">
		{#if !loaded}
			<p class="muted">{t('common.loading')}</p>
		{:else if !running}
			<p>{inst ? t('kyceapp.panel.stopped') : t('kyceapp.instance.none')}</p>
			<a class="btn" href="/settings/kyce">{t('kyceapp.title')}</a>
		{:else if fallback}
			<p>{t('kyceapp.panel.noFrame')}</p>
			<button type="button" class="btn btn-primary" onclick={() => void openKyce(ctx)}
				>{t('kyceapp.panel.tab')}</button
			>
		{:else if inst?.app}
			{#key next}
				<DirectView
					app={inst.app}
					title={t('kyceapp.panel.title')}
					{next}
					onfallback={() => (fallback = true)}
				/>
			{/key}
		{/if}
	</div>
</section>

<style>
	.kyce-panel {
		box-sizing: border-box;
		display: flex;
		flex-direction: column;
		height: 100%;
		min-height: 0;
		background: var(--panel);
		color: var(--text);
	}
	.kyce-panel.phone {
		height: 71dvh;
	}
	header {
		display: flex;
		align-items: center;
		gap: 0.25rem;
		padding: 0.5rem 0.5rem 0.5rem 1rem;
	}
	header strong {
		display: flex;
		align-items: center;
		gap: 0.4rem;
		margin-right: auto;
		font-size: 1.15rem;
	}
	.icon {
		width: 2.8rem;
		height: 2.8rem;
		display: grid;
		place-items: center;
		background: transparent;
		border: 0;
		color: inherit;
		border-radius: 0.7rem;
	}
	.body {
		position: relative;
		flex: 1;
		min-height: 0;
		display: flex;
		flex-direction: column;
		align-items: flex-start;
		gap: var(--space-3);
		padding: 0 1rem 1rem;
		overflow-wrap: anywhere;
	}
	.body :global(.direct) {
		position: absolute;
		inset: 0;
	}
</style>
