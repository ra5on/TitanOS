<script lang="ts">
	// 1.94: the question field of Kyce. Enter sends, Shift+Enter starts a new
	// line (not while an input method composes). The field is never disabled
	// while a question goes out – a disabled field loses the focus – so the
	// focus stays in it after sending; only sending twice is held back.
	// While Kyce answers, "Stoppen" stands next to it.
	import { tick } from 'svelte';
	import Icon from '../components/Icon.svelte';
	import { t } from '../i18n/index.svelte.ts';

	let {
		value = $bindable(''),
		running = false,
		blocked = '',
		max = 32768,
		onsend,
		onstop,
	}: {
		value?: string;
		/** Kyce answers in this chat: sending waits, "Stoppen" is shown. */
		running?: boolean;
		/** Why nothing can be sent now ('' = it can). */
		blocked?: string;
		/** Longest question in bytes (titand's limit). */
		max?: number;
		/** Sends; true when the question went out (the field is emptied). */
		onsend: (text: string) => Promise<boolean>;
		onstop?: () => void;
	} = $props();

	let field = $state<HTMLTextAreaElement>();
	let sending = $state(false);
	const size = $derived(new TextEncoder().encode(value).length);
	const tooLong = $derived(size > max);
	const canSend = $derived(!!value.trim() && !sending && !running && !blocked && !tooLong);

	export function focus() {
		field?.focus();
	}

	async function submit() {
		if (!canSend) return;
		sending = true;
		const text = value.trim();
		try {
			if (await onsend(text)) value = '';
		} finally {
			sending = false;
			await tick();
			fit();
			field?.focus();
		}
	}

	function keydown(e: KeyboardEvent) {
		if (e.key !== 'Enter' || e.shiftKey || e.isComposing || e.keyCode === 229) return;
		e.preventDefault();
		void submit();
	}

	// The field grows with its text up to a third of the window, then scrolls.
	function fit() {
		if (!field) return;
		field.style.height = 'auto';
		field.style.height = Math.min(field.scrollHeight, Math.max(120, innerHeight / 3)) + 'px';
	}
	$effect(() => {
		void value;
		fit();
	});
</script>

<form
	class="composer"
	onsubmit={(e) => {
		e.preventDefault();
		void submit();
	}}
>
	<label class="sr-only" for="kyce-question">{t('kyce.composer.label')}</label>
	<div class="box">
		<textarea
			id="kyce-question"
			bind:this={field}
			bind:value
			rows="1"
			placeholder={t('kyce.composer.placeholder')}
			aria-describedby="kyce-composer-hint"
			aria-invalid={tooLong || undefined}
			onkeydown={keydown}></textarea>
		{#if running && onstop}
			<button type="button" class="btn stop" onclick={onstop}
				><Icon name="stop" size={16} />{t('kyce.composer.stop')}</button
			>
		{:else}
			<button
				type="submit"
				class="btn btn-primary send"
				aria-disabled={!canSend}
				aria-label={t('kyce.composer.send')}
				title={t('kyce.composer.send')}><Icon name="send" size={18} /></button
			>
		{/if}
	</div>
	<p class="hint" id="kyce-composer-hint">
		{#if tooLong}<span class="warn">{t('kyce.composer.tooLong')}</span>
		{:else if blocked}<span>{blocked}</span>
		{:else if running}<span>{t('kyce.composer.running')}</span>
		{:else}<span
				>{t('kyce.composer.keys', {
					enter: t('shortcuts.enter'),
					shift: t('kyce.key.shift'),
				})}</span
			>{/if}
	</p>
</form>

<style>
	.composer {
		display: flex;
		flex-direction: column;
		gap: var(--space-1);
		margin: 0;
		min-width: 0;
	}
	.box {
		display: flex;
		align-items: flex-end;
		gap: var(--space-2);
		min-width: 0;
		padding: var(--space-1-5);
		border: 1px solid var(--border);
		border-radius: calc(14px * var(--radius-scale, 1));
		background: var(--surface);
	}
	.box:focus-within {
		border-color: var(--accent);
		box-shadow: 0 0 0 1px var(--accent);
	}
	textarea {
		flex: 1 1 auto;
		min-width: 0;
		min-height: 40px;
		max-height: 40vh;
		resize: none;
		margin: 0;
		padding: var(--space-2) var(--space-2);
		border: 0;
		background: none;
		color: var(--text);
		font: inherit;
		font-size: var(--text-md);
		line-height: 1.4;
		outline: none;
		overflow-wrap: anywhere;
	}
	.send {
		flex: none;
		display: grid;
		place-items: center;
		width: 40px;
		min-height: 40px;
		padding: 0;
	}
	.send[aria-disabled='true'] {
		opacity: 0.5;
		cursor: default;
	}
	.stop {
		flex: none;
		display: inline-flex;
		align-items: center;
		gap: var(--space-1-5);
		min-height: 40px;
	}
	.hint {
		margin: 0 var(--space-1);
		color: var(--muted);
		font-size: var(--text-xs);
		overflow-wrap: break-word;
	}
	.warn {
		color: var(--error-text);
	}
	@media (pointer: coarse) {
		.send,
		.stop {
			min-height: 44px;
		}
		.send {
			width: 44px;
		}
	}
</style>
