<script lang="ts">
	// PLAN 75-14: an app with its own desktop stream in its window, under its
	// own HTTPS name (like Kasm Workspaces). The enter page of the app proxy
	// says by postMessage that the browser reached the app; no word in time,
	// or no name the browser can reach (IP address, tunnel), and the window
	// takes the remote view (onfallback).
	// 1.80: the enter page asks the app first; "not answering yet" (Nod while
	// it starts) shows a hint and asks again every few seconds instead of
	// taking the remote view or showing the proxy's error.
	import { onDestroy, onMount, type Snippet } from 'svelte';
	import { api } from '../api.ts';
	import { t } from '../i18n/index.svelte.ts';
	import AppWaiting from './AppWaiting.svelte';
	import OpenAsk from './OpenAsk.svelte';
	import { openURL } from './remote.ts';
	import { DIRECT_RETRY_MS, DIRECT_WAIT_MS, directAnswer } from './direct.ts';

	let {
		app,
		title,
		onfallback,
		splash,
		next = '',
	}: {
		app: string;
		title: string;
		/** A page of the app to open after the gate (Kyce: /?ctx=…). */
		next?: string;
		onfallback: () => void;
		splash?: Snippet;
	} = $props();

	let src = $state('');
	let ready = $state(false);
	let waiting = $state(false);
	let origin = '';
	let timer: ReturnType<typeof setTimeout> | undefined;
	let retry: ReturnType<typeof setTimeout> | undefined;
	let gone = false;
	let frame = $state<HTMLIFrameElement>();
	/** 1.98: a page the app asks to open on this device (desktop.js of the
	 * app proxy, when the browser blocked the app's own new tab). */
	let openAsk = $state('');

	function hello(event: MessageEvent) {
		if (!origin || event.origin !== origin) return;
		const data = event.data as { titanos?: unknown; url?: unknown } | null;
		if (data && typeof data === 'object' && data.titanos === 'open') {
			// Only from this window's own frame, only https.
			if (frame && event.source === frame.contentWindow) openAsk = openURL(data.url);
			return;
		}
		const answer = directAnswer(event.data);
		if (!answer) return;
		clearTimeout(timer);
		if (answer === 'ok') {
			ready = true;
			waiting = false;
			return;
		}
		// The name was reached, the app does not answer yet: ask again.
		waiting = true;
		clearTimeout(retry);
		retry = setTimeout(enter, DIRECT_RETRY_MS);
	}

	/** A fresh entry (the token of the last one is used up). */
	function enter() {
		clearTimeout(retry);
		clearTimeout(timer);
		ready = false;
		api
			.post<{ url: string }>(
				`/apps/${encodeURIComponent(app)}/window?direct=1` +
					(next ? '&next=' + encodeURIComponent(next) : ''),
			)
			.then((res) => {
				if (gone) return;
				const url = new URL(res.url);
				if (url.protocol !== 'https:') throw new Error('not https');
				origin = url.origin;
				src = url.href;
				timer = setTimeout(() => {
					if (!ready && !gone) onfallback();
				}, DIRECT_WAIT_MS);
			})
			.catch(() => !gone && onfallback());
	}

	onMount(() => {
		window.addEventListener('message', hello);
		enter();
	});
	onDestroy(() => {
		gone = true;
		window.removeEventListener('message', hello);
		clearTimeout(timer);
		clearTimeout(retry);
	});
</script>

<div class="direct">
	{#if src}
		{#key src}
			<iframe
				bind:this={frame}
				{src}
				{title}
				class:hidden={!ready}
				referrerpolicy="no-referrer"
				allow="clipboard-read; clipboard-write; fullscreen; autoplay; microphone"
			></iframe>
		{/key}
	{/if}
	{#if openAsk}
		<OpenAsk url={openAsk} app={title} onclose={() => (openAsk = '')} />
	{/if}
	{#if waiting && !ready}
		<AppWaiting
			title={t('desktop.direct.waiting', { app: title })}
			text={t('desktop.direct.waitingText', { app: title })}
			onretry={enter}
			{splash}
		/>
	{:else if !ready}
		<div class="splash" role="status" aria-live="polite">
			{@render splash?.()}
			<span class="muted">{t('desktop.direct.starting')}</span>
		</div>
	{/if}
</div>

<style>
	.direct {
		position: absolute;
		inset: 0;
		background: var(--bg);
	}
	iframe {
		width: 100%;
		height: 100%;
		border: 0;
		display: block;
	}
	iframe.hidden {
		visibility: hidden;
	}
	.splash {
		position: absolute;
		inset: 0;
		display: flex;
		flex-direction: column;
		align-items: center;
		justify-content: center;
		gap: var(--space-3);
	}
</style>
