<script lang="ts">
	// 1.94: the Kyce panel of Mail, Calendar, Contacts and Notizen. It shows
	// what is selected and takes a question about it; "Fragen" opens Kyce's
	// window with both and sends the question there, "In Kyce öffnen" only
	// opens it. The chat exists once, in Kyce; the program only says what the
	// person looks at.
	import Icon from '#lib/components/Icon.svelte';
	import { t } from '#lib/i18n/index.svelte.ts';
	import { itemLabel } from '#lib/kyce/logic.ts';
	import { openKyce, type KyceContext } from './open.ts';

	let {
		ctx,
		phone = false,
		onclose,
	}: { ctx: KyceContext; phone?: boolean; onclose: () => void } = $props();

	let question = $state('');
	// A quote handed over (a passage of a note) starts the question – only
	// when the quote itself changes, not on every new context object.
	let quoted = '';
	$effect(() => {
		const text = ctx.text ?? '';
		if (text === quoted) return;
		quoted = text;
		question = text;
	});
	function ask(send: boolean) {
		const text = question.trim();
		void openKyce({ ...ctx, ...(text ? { text } : { text: undefined }) }, send && !!text);
	}
	function keydown(e: KeyboardEvent) {
		if (e.key !== 'Enter' || e.shiftKey || e.isComposing) return;
		e.preventDefault();
		if (question.trim()) ask(true);
	}
</script>

<section class="kyce-panel" class:phone aria-label={t('kyceapp.panel.title')}>
	<header>
		<strong><Icon name="sparkle" size={18} />{t('kyceapp.panel.title')}</strong>
		<button type="button" class="icon" aria-label={t('common.close')} onclick={onclose}
			><Icon name="close" size={18} /></button
		>
	</header>
	<div class="body">
		{#if ctx.items.length}
			<p class="muted">{t('kyceapp.panel.about')}</p>
			<ul class="items">
				{#each ctx.items as item (item.kind + item.id)}
					<li class="chip">{itemLabel(item)}</li>
				{/each}
			</ul>
		{:else}
			<p class="muted">{t('kyceapp.panel.nothing')}</p>
		{/if}
		<label class="sr-only" for="kyce-panel-question">{t('kyce.composer.label')}</label>
		<textarea
			id="kyce-panel-question"
			class="field"
			rows="4"
			placeholder={t('kyceapp.panel.placeholder')}
			bind:value={question}
			onkeydown={keydown}></textarea>
		<div class="actions">
			<button
				type="button"
				class="btn btn-primary"
				disabled={!question.trim()}
				onclick={() => ask(true)}><Icon name="send" size={16} />{t('kyceapp.panel.ask')}</button
			>
			<button type="button" class="btn" onclick={() => ask(false)}
				><Icon name="external" size={16} />{t('kyceapp.panel.open')}</button
			>
		</div>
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
		height: auto;
		max-height: 71dvh;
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
		flex: 1;
		min-height: 0;
		overflow-y: auto;
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
		padding: 0 1rem 1rem;
	}
	.body p {
		margin: 0;
		overflow-wrap: break-word;
	}
	.items {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-1);
		margin: 0;
		padding: 0;
		list-style: none;
	}
	.items .chip {
		max-width: 100%;
		overflow-wrap: anywhere;
	}
	textarea {
		width: 100%;
		box-sizing: border-box;
		resize: vertical;
		overflow-wrap: anywhere;
	}
	.actions {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
	}
	.actions .btn {
		display: inline-flex;
		align-items: center;
		gap: var(--space-1-5);
	}
</style>
