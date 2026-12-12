<script lang="ts">
	// 1.94: a chat of Kyce – the questions, the answers with the steps of
	// their run (approval cards inline), the answer streaming in while Kyce
	// writes, and the question field at the bottom. Without a chat the
	// start: a greeting and a few example questions.
	import { tick } from 'svelte';
	import Icon from '../components/Icon.svelte';
	import { t } from '../i18n/index.svelte.ts';
	import PhoneHandoff from './PhoneHandoff.svelte';
	let phoneDraft = $state<{ chat: string; text: string } | null>(null);
	$effect(() => {
		if (phoneDraft && phoneDraft.chat !== (chat?.id ?? '')) phoneDraft = null;
	});
	import Composer from './Composer.svelte';
	import { answerStatusText, longDate, turns, type LiveRun } from './logic.ts';
	import { renderAnswer } from './markdown.ts';
	import StepList from './StepList.svelte';
	import type { Chat } from './types.ts';

	let {
		chat,
		loading = false,
		error = '',
		live,
		blocked = '',
		max,
		draft = $bindable(''),
		context,
		onsend,
		onstop,
	}: {
		/** The open chat; null for a new one. */
		chat: Chat | null;
		loading?: boolean;
		error?: string;
		live?: LiveRun;
		/** Why no question can go out now ('' = it can). */
		blocked?: string;
		max?: number;
		draft?: string;
		/** What came along from another program (chips above the field). */
		context?: import('svelte').Snippet;
		onsend: (text: string) => Promise<boolean>;
		onstop: () => void;
	} = $props();

	const list = $derived(turns(chat?.messages, live));
	const running = $derived(!!live || list.some((x) => x.kind === 'answer' && x.running));
	const canAsk = $derived(!chat || !chat.kind || chat.kind === 'chat');
	const examples = $derived([
		t('kyce.examples.mail'),
		t('kyce.examples.calendar'),
		t('kyce.examples.files'),
		t('kyce.examples.nas'),
	]);

	let composer = $state<Composer>();
	let scroller = $state<HTMLElement>();
	// Follows the answer while it grows, unless the person scrolled up.
	let follow = true;
	function scrolled() {
		const el = scrollParent();
		if (!el) return;
		follow = el.scrollHeight - el.scrollTop - el.clientHeight < 80;
	}
	function scrollParent(): HTMLElement | null {
		let el = scroller?.parentElement ?? null;
		while (el && el !== document.body) {
			const style = getComputedStyle(el);
			if (/(auto|scroll)/.test(style.overflowY) && el.scrollHeight > el.clientHeight) return el;
			el = el.parentElement;
		}
		return (document.scrollingElement as HTMLElement | null) ?? null;
	}
	$effect(() => {
		void list.length;
		void live?.content;
		void live?.steps.length;
		if (!follow) return;
		void tick().then(() => {
			const el = scrollParent();
			if (el) el.scrollTop = el.scrollHeight;
		});
	});
	// A new chat starts at its end with the field ready.
	$effect(() => {
		void chat?.id;
		follow = true;
		void tick().then(() => composer?.focus());
	});
	$effect(() => {
		const el = scrollParent();
		if (!el) return;
		const target = el === document.scrollingElement ? window : el;
		target.addEventListener('scroll', scrolled, { passive: true });
		return () => target.removeEventListener('scroll', scrolled);
	});

	export function focus() {
		composer?.focus();
	}
</script>

<div class="chat" bind:this={scroller}>
	<div class="messages" aria-live="polite" aria-busy={running}>
		{#if error}
			<p class="notice-error" role="alert">{error}</p>
		{:else if loading && !chat}
			<p class="muted" role="status">{t('common.loading')}</p>
		{:else if !chat}
			<div class="start">
				<h2 class="hello">{t('kyce.start.title')}</h2>
				<p class="muted">{t('kyce.start.text')}</p>
				<ul class="examples" aria-label={t('kyce.examples.label')}>
					{#each examples as ex (ex)}
						<li>
							<button
								type="button"
								class="example"
								onclick={() => {
									draft = ex;
									composer?.focus();
								}}><Icon name="sparkle" size={15} /><span>{ex}</span></button
							>
						</li>
					{/each}
				</ul>
			</div>
		{:else}
			{#if chat.summary?.text}
				<details class="summary">
					<summary>{t('kyce.chat.summary')}</summary>
					<div class="answer">{@html renderAnswer(chat.summary.text)}</div>
				</details>
			{/if}
			{#if !list.length}
				<p class="muted">{t('kyce.chat.empty')}</p>
			{/if}
			{#each list as turn (turn.message.id)}
				{#if turn.kind === 'user'}
					<div class="q-row">
						<div class="question">
							<p>{turn.message.content ?? ''}</p>
							{#if longDate(turn.message.time)}<span class="time"
									>{longDate(turn.message.time)}</span
								>{/if}
						</div>
					</div>
				{:else}
					{@const status = answerStatusText(turn.message.status)}
					<article class="a-row" aria-label={t('kyce.chat.answer')}>
						<StepList steps={turn.steps} live={turn.running} />
						{#if turn.content}
							<div class="answer">{@html renderAnswer(turn.content)}</div>
						{:else if turn.running}
							<p class="thinking" role="status">
								<span class="pulse" aria-hidden="true"></span>{t('kyce.chat.working')}
							</p>
						{/if}
						{#if turn.thinking && !turn.running}
							<details class="thought">
								<summary>{t('kyce.chat.thinking')}</summary>
								<p>{turn.thinking}</p>
							</details>
						{/if}
						{#if status || turn.message.error}
							<p
								class={turn.message.status === 'stopped' ? 'notice-warn' : 'notice-error'}
								role="status"
							>
								{#if status}<strong>{status}</strong>{/if}
								{#if turn.message.error}<span>{turn.message.error}</span>{/if}
							</p>
						{/if}
						{#if turn.message.foreign}
							<p class="foreign muted">
								<Icon name="info" size={14} />{t('kyce.chat.foreign')}
							</p>
						{/if}
					</article>
				{/if}
			{/each}
		{/if}
	</div>

	<div class="bottom">
		{#if canAsk}
			{#if context}{@render context()}{/if}
			{#if phoneDraft !== null}
				<button class="btn" onclick={() => (phoneDraft = null)}>{t('phone.kyce.back')}</button>
				<PhoneHandoff initialText={phoneDraft.text} />
			{:else}
				<button class="btn" onclick={() => (phoneDraft = { chat: chat?.id ?? '', text: draft })}
					>{t('phone.kyce.continue')}</button
				>
			{/if}
			<Composer
				bind:this={composer}
				bind:value={draft}
				{running}
				{blocked}
				{max}
				{onsend}
				{onstop}
			/>
		{:else}
			<p class="notice-info">
				{chat?.kind === 'scheduled' ? t('kyce.chat.scheduledNote') : t('kyce.chat.assistNote')}
			</p>
			{#if running}
				<button type="button" class="btn" onclick={onstop}
					><Icon name="stop" size={16} />{t('kyce.composer.stop')}</button
				>
			{/if}
		{/if}
	</div>
</div>

<style>
	.chat {
		display: flex;
		flex-direction: column;
		min-height: 100%;
		min-width: 0;
	}
	.messages {
		flex: 1 1 auto;
		display: flex;
		flex-direction: column;
		gap: var(--space-4);
		width: 100%;
		max-width: 52rem;
		margin: 0 auto;
		padding: var(--space-4) var(--space-4) var(--space-3);
		box-sizing: border-box;
		min-width: 0;
	}
	.bottom {
		position: sticky;
		bottom: 0;
		z-index: 2;
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
		width: 100%;
		max-width: 52rem;
		margin: 0 auto;
		padding: var(--space-2) var(--space-4) var(--space-3);
		box-sizing: border-box;
		background: linear-gradient(to bottom, transparent, var(--bg) 18%);
	}
	.notice-info {
		margin: 0;
		color: var(--muted);
		font-size: var(--text-sm);
		overflow-wrap: break-word;
	}
	.start {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
		margin: auto 0;
		padding: var(--space-4) 0;
	}
	.hello {
		margin: 0;
		font-size: var(--text-xl);
		overflow-wrap: break-word;
	}
	.start p {
		margin: 0;
		overflow-wrap: break-word;
	}
	.examples {
		list-style: none;
		margin: var(--space-2) 0 0;
		padding: 0;
		display: grid;
		grid-template-columns: repeat(auto-fill, minmax(min(100%, 15rem), 1fr));
		gap: var(--space-2);
	}
	.example {
		display: flex;
		align-items: flex-start;
		gap: var(--space-2);
		width: 100%;
		height: 100%;
		min-height: 44px;
		padding: var(--space-2-5) var(--space-3);
		border: 1px solid var(--border);
		border-radius: var(--radius-tile);
		background: var(--surface);
		color: var(--text);
		font: inherit;
		text-align: left;
		cursor: pointer;
		overflow-wrap: break-word;
	}
	.example :global(svg) {
		flex: none;
		margin-top: 3px;
		color: var(--accent);
	}
	.example:hover {
		border-color: color-mix(in srgb, var(--accent) 50%, var(--border));
	}
	.example:focus-visible {
		outline: 2px solid var(--accent);
		outline-offset: 2px;
	}
	.q-row {
		display: flex;
		justify-content: flex-end;
		min-width: 0;
	}
	.question {
		display: flex;
		flex-direction: column;
		align-items: flex-end;
		gap: 2px;
		max-width: min(85%, 40rem);
		min-width: 0;
		padding: var(--space-2) var(--space-3);
		border-radius: calc(16px * var(--radius-scale, 1));
		background: color-mix(in srgb, var(--accent) 14%, var(--surface));
	}
	.question p {
		margin: 0;
		white-space: pre-wrap;
		overflow-wrap: anywhere;
		align-self: stretch;
	}
	.time {
		color: color-mix(in srgb, var(--text) 70%, var(--muted));
		font-size: var(--text-xs);
	}
	.a-row {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
		min-width: 0;
	}
	.answer {
		min-width: 0;
		line-height: 1.55;
		overflow-wrap: anywhere;
	}
	.answer :global(:is(p, ul, ol, pre, table, blockquote, h1, h2, h3, h4)) {
		margin: 0 0 var(--space-2);
	}
	.answer :global(:is(h1, h2, h3, h4)) {
		font-size: var(--text-md);
	}
	.answer :global(> :last-child) {
		margin-bottom: 0;
	}
	.answer :global(a) {
		color: var(--accent);
		overflow-wrap: anywhere;
	}
	.answer :global(code) {
		font-family: var(--font-mono);
		font-size: 0.92em;
		overflow-wrap: anywhere;
	}
	.answer :global(:not(pre) > code) {
		padding: 0 0.25em;
		border-radius: 4px;
		background: var(--chip);
	}
	.answer :global(pre) {
		padding: var(--space-2) var(--space-3);
		border-radius: var(--radius-small);
		background: var(--chip);
		white-space: pre-wrap;
		overflow-wrap: anywhere;
	}
	.answer :global(table) {
		width: 100%;
		table-layout: fixed;
		border-collapse: collapse;
		font-size: var(--text-sm);
	}
	.answer :global(:is(th, td)) {
		padding: var(--space-1) var(--space-2);
		border-bottom: 1px solid var(--border);
		text-align: left;
		vertical-align: top;
		overflow-wrap: anywhere;
	}
	.answer :global(blockquote) {
		padding-left: var(--space-3);
		border-left: 3px solid var(--border);
		color: color-mix(in srgb, var(--text) 85%, var(--muted));
	}
	.answer :global(img) {
		max-width: 100%;
	}
	.thinking {
		display: flex;
		align-items: center;
		gap: var(--space-2);
		margin: 0;
		color: var(--muted);
	}
	.pulse {
		width: 9px;
		height: 9px;
		border-radius: 50%;
		background: var(--accent);
		animation: pulse 1.2s ease-in-out infinite;
	}
	@keyframes pulse {
		50% {
			opacity: 0.3;
		}
	}
	@media (prefers-reduced-motion: reduce) {
		.pulse {
			animation: none;
		}
	}
	.thought summary,
	.summary summary {
		cursor: pointer;
		color: var(--muted);
		font-size: var(--text-sm);
		min-height: 32px;
	}
	.thought p {
		margin: var(--space-1) 0 0;
		color: color-mix(in srgb, var(--text) 80%, var(--muted));
		font-size: var(--text-sm);
		white-space: pre-wrap;
		overflow-wrap: anywhere;
	}
	.summary {
		padding: var(--space-2) var(--space-3);
		border: 1px dashed var(--border);
		border-radius: var(--radius-tile);
	}
	.a-row :is(.notice-error, .notice-warn) {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-1) var(--space-2);
		margin: 0;
		overflow-wrap: break-word;
	}
	.foreign {
		display: flex;
		align-items: center;
		gap: var(--space-1);
		margin: 0;
		font-size: var(--text-xs);
	}
	@media (max-width: 619px) {
		.messages,
		.bottom {
			padding-inline: var(--space-3);
		}
	}
</style>
