<script lang="ts">
	// 1.94: the side column of Kyce (docs/KYCE.md) – the search over all
	// chats (GET /kyce/chats?q=), then pinned and recent chats, each once,
	// with its date (chats with the same title also with the time) and its
	// menu: rename, pin, delete. A chat that runs says so in words. Titles
	// end after two lines with "…" (data-cut="excerpt"); the tooltip, the
	// window title of the open chat and the rename dialog have them whole.
	import { api } from '../api.ts';
	import Dropdown from '../components/Dropdown.svelte';
	import Icon, { type IconName } from '../components/Icon.svelte';
	import { apiErrorText, t } from '../i18n/index.svelte.ts';
	import {
		chatGroups,
		chatTitle,
		excerpt,
		hitsByChat,
		longDate,
		sharedTitles,
		shortDate,
	} from './logic.ts';
	import type { ChatInfo, SearchHit } from './types.ts';

	let {
		chats,
		failed = false,
		active = '',
		running,
		onopen,
		onrename,
		onpin,
		ondelete,
	}: {
		chats: ChatInfo[] | null;
		/** The list could not be read (the page says why): no "no chats yet". */
		failed?: boolean;
		active?: string;
		/** Chats with a run going on (the live state of the stream). */
		running: Set<string>;
		onopen: (id: string) => void;
		onrename: (chat: ChatInfo) => void;
		onpin: (chat: ChatInfo, pinned: boolean) => void;
		ondelete: (chat: ChatInfo) => void;
	} = $props();

	const groups = $derived(chatGroups(chats ?? []));
	const shared = $derived(sharedTitles(chats ?? []));

	let q = $state(''),
		hits = $state<SearchHit[] | null>(null),
		searching = $state(false),
		searchError = $state('');
	let timer: ReturnType<typeof setTimeout> | undefined;
	let token = 0;
	function typed() {
		clearTimeout(timer);
		const text = q.trim();
		if (!text) {
			hits = null;
			searchError = '';
			return;
		}
		timer = setTimeout(() => void search(text), 250);
	}
	async function search(text: string) {
		const own = ++token;
		searching = true;
		try {
			const v = await api.get<{ hits?: SearchHit[] }>(
				'/kyce/chats?q=' + encodeURIComponent(text) + '&limit=30',
			);
			if (own !== token) return;
			hits = hitsByChat(v?.hits ?? []);
			searchError = '';
		} catch (e) {
			if (own !== token) return;
			hits = [];
			searchError = apiErrorText(e);
		} finally {
			if (own === token) searching = false;
		}
	}
	function clear() {
		q = '';
		hits = null;
		searchError = '';
		token++;
	}

	const kindIcon = (c: ChatInfo): IconName =>
		c.kind === 'scheduled' ? 'clock' : c.kind === 'assist' ? 'home' : 'chat';
	/** The date of a row; chats with the same title also show the time. */
	function dateOf(c: ChatInfo): string {
		const iso = c.updated || c.created;
		return shared.has(chatTitle(c).toLowerCase()) ? longDate(iso) : shortDate(iso);
	}
</script>

<div class="chats">
	<form role="search" class="search" onsubmit={(e) => e.preventDefault()}>
		<label class="field-wrap"
			><Icon name="search" size={17} /><span class="sr-only">{t('kyce.search.label')}</span><input
				class="field"
				type="search"
				placeholder={t('kyce.search.placeholder')}
				bind:value={q}
				oninput={typed}
				onkeydown={(e) => e.key === 'Escape' && clear()}
			/></label
		>
	</form>

	{#if hits !== null || searching}
		<section class="group" aria-labelledby="kyce-hits-title">
			<div class="group-head">
				<h2 class="group-title" id="kyce-hits-title">{t('kyce.search.results')}</h2>
				<button type="button" class="link" onclick={clear}>{t('kyce.search.clear')}</button>
			</div>
			{#if searchError}<p class="notice-error small" role="alert">{searchError}</p>{/if}
			{#if searching && hits === null}
				<p class="muted small" role="status">{t('common.loading')}</p>
			{:else if hits && !hits.length && !searchError}
				<p class="muted small" role="status">{t('kyce.search.none')}</p>
			{/if}
			<ul>
				{#each hits ?? [] as h (h.chat)}
					<li>
						<button
							type="button"
							class="item hit"
							class:on={h.chat === active}
							onclick={() => onopen(h.chat)}
						>
							<span class="text">
								<span class="title" title={chatTitle(h)} data-cut="excerpt">{chatTitle(h)}</span>
								{#if shortDate(h.time || h.date)}<span class="meta"
										>{shortDate(h.time || h.date)}</span
									>{/if}
								{#if excerpt(h.question || h.answer)}<span class="snippet" data-cut="excerpt"
										>{excerpt(h.question || h.answer)}</span
									>{/if}
							</span>
						</button>
					</li>
				{/each}
			</ul>
		</section>
	{:else}
		{#if chats === null}
			<p class="muted small" role="status">{t('common.loading')}</p>
		{:else if !chats.length && !failed}
			<p class="muted small">{t('kyce.list.empty')}</p>
		{/if}
		{#each [{ key: 'pinned', list: groups.pinned }, { key: 'recent', list: groups.recent }] as g (g.key)}
			{#if g.list.length}
				<section class="group" aria-labelledby="kyce-{g.key}-title">
					<h2 class="group-title" id="kyce-{g.key}-title">
						{g.key === 'pinned' ? t('kyce.list.pinned') : t('kyce.list.recent')}
					</h2>
					<ul>
						{#each g.list as c (c.id)}
							{@const busy = running.has(c.id) || !!c.running}
							<li class="line" data-chat={c.id}>
								<button
									type="button"
									class="item"
									class:on={c.id === active}
									aria-current={c.id === active ? 'page' : undefined}
									onclick={() => onopen(c.id)}
								>
									<Icon name={kindIcon(c)} size={17} />
									<span class="text">
										<span class="title" title={chatTitle(c)} data-cut="excerpt">{chatTitle(c)}</span
										>
										<span class="meta">
											{#if dateOf(c)}<span>{dateOf(c)}</span>{/if}
											{#if busy}<span class="running"
													><span class="dot" aria-hidden="true"></span>{t(
														'kyce.list.running',
													)}</span
												>{/if}
										</span>
									</span>
								</button>
								<Dropdown
									label={t('kyce.chat.menu', { title: chatTitle(c) })}
									icon="more"
									align="right"
									buttonClass="row-more"
								>
									{#snippet children(close)}
										<button
											type="button"
											role="menuitem"
											onclick={() => {
												close();
												onrename(c);
											}}>{t('kyce.chat.rename')}</button
										>
										<button
											type="button"
											role="menuitem"
											onclick={() => {
												close();
												onpin(c, !c.pinned);
											}}>{c.pinned ? t('kyce.chat.unpin') : t('kyce.chat.pin')}</button
										>
										<button
											type="button"
											role="menuitem"
											class="danger"
											disabled={busy}
											onclick={() => {
												close();
												ondelete(c);
											}}>{t('kyce.chat.delete')}</button
										>
									{/snippet}
								</Dropdown>
							</li>
						{/each}
					</ul>
				</section>
			{/if}
		{/each}
	{/if}
</div>

<style>
	.chats {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
		min-width: 0;
		padding-bottom: var(--space-2);
	}
	.search {
		margin: 0;
		padding: 0 var(--space-1);
	}
	.field-wrap {
		display: flex;
		align-items: center;
		gap: var(--space-1-5);
		min-height: 38px;
		padding: 0 var(--space-2-5);
		border-radius: 10px;
		background: var(--chip);
		color: var(--muted);
	}
	.field-wrap :global(svg) {
		flex: none;
	}
	.field-wrap .field {
		flex: 1;
		min-width: 0;
		border: 0;
		background: none;
		padding: 0;
		min-height: 38px;
		color: var(--text);
		box-shadow: none;
	}
	.group {
		display: flex;
		flex-direction: column;
		min-width: 0;
	}
	.group-head {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		justify-content: space-between;
		gap: var(--space-1);
	}
	.group-title {
		margin: var(--space-2) var(--space-2-5) var(--space-1);
		font-size: var(--text-xs);
		color: color-mix(in srgb, var(--text) 82%, var(--muted));
		font-weight: 650;
		letter-spacing: 0.015em;
	}
	.link {
		min-height: 32px;
		padding: 0 var(--space-2-5);
		border: 0;
		background: none;
		color: var(--accent);
		font: inherit;
		font-size: var(--text-sm);
		cursor: pointer;
	}
	ul {
		list-style: none;
		margin: 0;
		padding: 0;
		display: flex;
		flex-direction: column;
		gap: 1px;
	}
	.line {
		display: flex;
		align-items: center;
		gap: 2px;
		min-width: 0;
	}
	.item {
		flex: 1 1 auto;
		min-width: 0;
		display: flex;
		align-items: flex-start;
		gap: var(--space-2-5);
		min-height: 44px;
		padding: var(--space-1-5) var(--space-2-5);
		border: 0;
		border-radius: calc(12px * var(--radius-scale, 1));
		background: none;
		color: var(--text);
		font: inherit;
		text-align: left;
		cursor: pointer;
	}
	.item :global(svg) {
		flex: none;
		margin-top: 2px;
		color: var(--muted);
	}
	.item:hover {
		background: color-mix(in srgb, var(--text) 7%, transparent);
	}
	.item.on {
		background: color-mix(in srgb, var(--text) 13%, transparent);
		color: color-mix(in srgb, var(--accent) 65%, var(--text));
		font-weight: 600;
	}
	.item.on :global(svg) {
		color: var(--accent);
	}
	.item:focus-visible {
		outline: 2px solid var(--accent);
		outline-offset: -2px;
	}
	.text {
		display: flex;
		flex-direction: column;
		gap: 1px;
		min-width: 0;
	}
	/* At most two lines with "…" (decision of 09.12.2026); the whole title is
	   in the tooltip, the window title of the open chat and the rename
	   dialog. Long words break anywhere, so nothing sticks out sideways. */
	.title {
		display: -webkit-box;
		-webkit-box-orient: vertical;
		-webkit-line-clamp: 2;
		line-clamp: 2;
		overflow: hidden;
		overflow-wrap: anywhere;
		hyphens: auto;
	}
	.meta {
		display: flex;
		flex-wrap: wrap;
		gap: 0 var(--space-2);
		color: color-mix(in srgb, var(--text) 75%, var(--muted));
		font-size: var(--text-xs);
		font-weight: 400;
	}
	.running {
		display: inline-flex;
		align-items: center;
		gap: 4px;
		color: color-mix(in srgb, var(--accent) 65%, var(--text));
		font-weight: 600;
	}
	.dot {
		width: 7px;
		height: 7px;
		border-radius: 50%;
		background: currentColor;
	}
	.snippet {
		color: color-mix(in srgb, var(--text) 75%, var(--muted));
		font-size: var(--text-xs);
		font-weight: 400;
		overflow-wrap: anywhere;
	}
	.small {
		margin: 0 var(--space-2-5);
		font-size: var(--text-sm);
	}
	.line :global(.row-more) {
		flex: none;
		min-width: 36px;
		min-height: 36px;
		padding: 0;
		border: 0;
		background: none;
		opacity: 0.75;
	}
	.line:hover :global(.row-more),
	.line :global(.row-more:focus-visible) {
		opacity: 1;
	}
	@media (pointer: coarse) {
		.line :global(.row-more) {
			min-width: 44px;
			min-height: 44px;
			opacity: 1;
		}
	}
	[role='menuitem'].danger {
		color: var(--error-text);
	}
</style>
