<script lang="ts">
	// 1.94: the window of the built-in Kyce (docs/KYCE.md "Oberfläche"), a
	// program like Mail: the shared ColumnFrame with the chats in the side
	// column ("Neuer Chat" on top, the settings at its foot) and the open
	// chat or a settings page as the content. On the phone and in a narrow
	// window one level at a time, kept in the address (lib/kyce/levels.ts);
	// every level has its way back. Live over GET /kyce/events: the answer
	// streams in, steps and approval cards appear as they come.
	import { onMount, untrack } from 'svelte';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import ColumnFrame, { type FrameLevel } from '#lib/components/ColumnFrame.svelte';
	import { compactView } from '#lib/components/compact.svelte.ts';
	import Dialog from '#lib/components/Dialog.svelte';
	import Dropdown from '#lib/components/Dropdown.svelte';
	import Icon from '#lib/components/Icon.svelte';
	import PageHead from '#lib/components/PageHead.svelte';
	import { phoneView } from '#lib/desktop/mode.svelte.ts';
	import { apiErrorText, t } from '#lib/i18n/index.svelte.ts';
	import ChatList from '#lib/kyce/ChatList.svelte';
	import ChatView from '#lib/kyce/ChatView.svelte';
	import { kyceHref, kycePlace, type KycePlace } from '#lib/kyce/levels.ts';
	import {
		chatTitle,
		itemLabel,
		questionWithContext,
		readContext,
		type OpenContext,
	} from '#lib/kyce/logic.ts';
	import KyceSettings from '#lib/kyce/settings/KyceSettings.svelte';
	import {
		deleteChat,
		kyce,
		openChat,
		pinChat,
		renameChat,
		send,
		setStopped,
		startKyce,
		stopChat,
	} from '#lib/kyce/store.svelte.ts';
	import type { ChatInfo } from '#lib/kyce/types.ts';
	import Confirm from '#lib/nvr/Confirm.svelte';

	const place = $derived<KycePlace>(kycePlace(page.url));
	const compact = $derived(compactView());
	const phone = $derived(phoneView());
	const columns = $derived(!compact);
	const level = $derived<FrameLevel>(place.view === 'list' ? 'side' : 'content');
	const chatId = $derived(place.view === 'chat' ? place.chat : '');

	onMount(() => startKyce());

	$effect(() => {
		const id = chatId;
		untrack(() => void openChat(id));
	});

	// What another program handed over (?ctx=…): chips above the field, sent
	// with the first question; ?send=1 sends its text at once.
	let ctx = $state<OpenContext | null>(null);
	let draft = $state('');
	let sendError = $state('');
	let ctxRaw = '';
	$effect(() => {
		const raw = page.url.searchParams.get('ctx') ?? '';
		if (raw === ctxRaw) return;
		ctxRaw = raw;
		const next = readContext(raw);
		untrack(() => {
			ctx = next;
			if (next?.text) draft = next.text;
			if (next && page.url.searchParams.get('send') === '1' && next.text) void sendText(next.text);
		});
	});

	const running = $derived(new Set(Object.keys(kyce.live)));
	const live = $derived(chatId ? kyce.live[chatId] : undefined);
	const blocked = $derived.by(() => {
		const s = kyce.state;
		if (!s) return '';
		if (s.adminStopped) return t('kyce.blocked.admin');
		if (s.stopped) return t('kyce.blocked.stopped');
		if (!s.models?.text?.name) return t('kyce.blocked.noModel');
		return '';
	});

	let sending = false;
	async function sendText(text: string): Promise<boolean> {
		if (sending) return false;
		sending = true;
		sendError = '';
		try {
			const id = await send(questionWithContext(text, ctx), chatId);
			ctx = null;
			draft = '';
			if (id && id !== chatId)
				await goto(kyceHref({ view: 'chat', chat: id }), {
					replaceState: place.view === 'new',
				});
			return true;
		} catch (e) {
			sendError = apiErrorText(e);
			return false;
		} finally {
			sending = false;
		}
	}
	async function stop() {
		if (!chatId) return;
		try {
			await stopChat(chatId);
		} catch (e) {
			sendError = apiErrorText(e);
		}
	}

	// Rename and delete ask in a dialog; pin at once.
	let renaming = $state<{ chat: ChatInfo; title: string } | null>(null),
		deleting = $state<ChatInfo | null>(null),
		busy = $state(false),
		dialogError = $state(''),
		listError = $state('');
	async function doRename(e: SubmitEvent) {
		e.preventDefault();
		if (!renaming) return;
		busy = true;
		dialogError = '';
		try {
			await renameChat(renaming.chat.id, renaming.title.trim());
			renaming = null;
		} catch (err) {
			dialogError = apiErrorText(err);
		} finally {
			busy = false;
		}
	}
	async function doDelete() {
		if (!deleting) return;
		busy = true;
		dialogError = '';
		const id = deleting.id;
		try {
			await deleteChat(id);
			deleting = null;
			if (chatId === id) await goto(kyceHref({ view: compact ? 'list' : 'new' }));
		} catch (err) {
			dialogError = apiErrorText(err);
		} finally {
			busy = false;
		}
	}
	async function doPin(c: ChatInfo, pinned: boolean) {
		listError = '';
		try {
			await pinChat(c.id, pinned);
		} catch (err) {
			listError = apiErrorText(err);
		}
	}

	const openInfo = $derived.by((): ChatInfo | null => {
		const known = kyce.chats?.find((c) => c.id === chatId);
		if (known) return known;
		if (kyce.chat?.id !== chatId) return null;
		const { messages: _messages, live: _live, summary: _summary, ...info } = kyce.chat;
		return info;
	});
	const sectionTitle = (s: string) => t(('kyce.settings.' + s) as 'kyce.settings.memory');
	const title = $derived(
		place.view === 'settings'
			? place.section === 'home'
				? t('kyce.settings.title')
				: sectionTitle(place.section)
			: place.view === 'chat'
				? chatTitle(openInfo)
				: t('desktop.app.kyce'),
	);
	const path = $derived(
		place.view === 'settings'
			? place.section === 'home'
				? [{ label: t('desktop.app.kyce'), href: '/kyce' }]
				: [
						{ label: t('desktop.app.kyce'), href: '/kyce' },
						{ label: t('kyce.settings.title'), href: '/kyce?settings=home' },
					]
			: undefined,
	);
	// The way back of the content's bar: settings always, a chat in the narrow view.
	const back = $derived.by((): { href: string; label: string } | null => {
		if (place.view === 'settings')
			return place.section === 'home'
				? {
						href: chatId ? kyceHref({ view: 'chat', chat: chatId }) : '/kyce',
						label: t('kyce.back.chats'),
					}
				: { href: '/kyce?settings=home', label: t('kyce.back.settings') };
		if (!columns && !phone && place.view !== 'list')
			return { href: '/kyce', label: t('kyce.back.chats') };
		return null;
	});
	const openRunning = $derived(!!live || !!openInfo?.running);
</script>

<PageHead {title} {path} />

{#snippet newChat(folded: boolean)}
	<a
		class="btn btn-primary new"
		class:icon={folded}
		href="/kyce?new=1"
		title={folded ? t('kyce.newChat') : undefined}
		aria-label={folded ? t('kyce.newChat') : undefined}
		><Icon name="newChat" size={16} />{#if !folded}{t('kyce.newChat')}{/if}</a
	>
{/snippet}

{#snippet side()}
	{#if listError}<p class="notice-error small" role="alert">{listError}</p>{/if}
	{#if kyce.listError}<p class="notice-error small" role="alert">{kyce.listError}</p>{/if}
	<ChatList
		chats={kyce.chats}
		active={chatId}
		{running}
		onopen={(id) => void goto(kyceHref({ view: 'chat', chat: id }))}
		onrename={(c) => {
			dialogError = '';
			renaming = { chat: c, title: c.title ?? '' };
		}}
		onpin={(c, pinned) => void doPin(c, pinned)}
		ondelete={(c) => {
			dialogError = '';
			deleting = c;
		}}
	/>
{/snippet}

{#snippet foot(folded: boolean)}
	<a
		class="side-link"
		class:icon={folded}
		class:on={place.view === 'settings'}
		href="/kyce?settings=home"
		title={folded ? t('kyce.settings.title') : undefined}
		aria-label={folded ? t('kyce.settings.title') : undefined}
		aria-current={place.view === 'settings' ? 'page' : undefined}
		><Icon name="gear" size={17} />{#if !folded}<span>{t('kyce.settings.title')}</span>{/if}</a
	>
{/snippet}

{#snippet bar()}
	{#if back}
		<a class="btn back" href={back.href}><Icon name="chevronLeft" size={16} />{back.label}</a>
	{/if}
	<span class="grow"></span>
	{#if place.view === 'chat' && openInfo}
		{#if openRunning}
			<button type="button" class="btn" onclick={() => void stop()}
				><Icon name="stop" size={16} />{t('kyce.composer.stop')}</button
			>
		{/if}
		<Dropdown label={t('kyce.chat.menu', { title: chatTitle(openInfo) })} icon="more" align="right">
			{#snippet children(close)}
				<button
					type="button"
					role="menuitem"
					onclick={() => {
						close();
						dialogError = '';
						renaming = { chat: openInfo, title: openInfo.title ?? '' };
					}}>{t('kyce.chat.rename')}</button
				>
				<button
					type="button"
					role="menuitem"
					onclick={() => {
						close();
						void doPin(openInfo, !openInfo.pinned);
					}}>{openInfo.pinned ? t('kyce.chat.unpin') : t('kyce.chat.pin')}</button
				>
				<button
					type="button"
					role="menuitem"
					disabled={openRunning}
					onclick={() => {
						close();
						dialogError = '';
						deleting = openInfo;
					}}>{t('kyce.chat.delete')}</button
				>
			{/snippet}
		</Dropdown>
	{/if}
{/snippet}

{#snippet notices()}
	{#if kyce.stream.down}
		<p class="notice-warn notice" role="status">{t('kyce.live.down')}</p>
	{/if}
	{#if kyce.stateError}<p class="notice-error notice" role="alert">{kyce.stateError}</p>{/if}
	{#if blocked && place.view !== 'settings'}
		<div class="notice-warn notice blocked" role="status">
			<span>{blocked}</span>
			{#if kyce.state?.stopped && !kyce.state?.adminStopped}
				<button type="button" class="btn" onclick={() => void setStopped(false)}
					>{t('kyce.stop.resume')}</button
				>
			{/if}
		</div>
	{/if}
{/snippet}

{#snippet chips()}
	{#if ctx && ctx.items.length}
		<div class="ctx" role="group" aria-label={t('kyce.ctx.label')}>
			<span class="ctx-title">{t('kyce.ctx.label')}</span>
			<ul>
				{#each ctx.items as item (item.kind + item.id)}
					<li class="chip"><span>{itemLabel(item)}</span></li>
				{/each}
			</ul>
			<button type="button" class="link" onclick={() => (ctx = null)}>{t('kyce.ctx.remove')}</button
			>
		</div>
	{/if}
	{#if sendError}<p class="notice-error send-error" role="alert">{sendError}</p>{/if}
{/snippet}

<ColumnFrame
	storage="titanos.kyce"
	{columns}
	{level}
	class={columns ? 'kyce wide' : 'kyce levels'}
	sideClass="kyce-side"
	contentClass="kyce-content"
	sideWidth={{ min: 200, max: 420, fallback: 270 }}
	contentMin={320}
	sideResizeLabel={t('kyce.resize')}
	action={newChat}
	{side}
	sideFoot={foot}
	{bar}
	notices={kyce.stream.down || kyce.stateError || (blocked && place.view !== 'settings')
		? notices
		: undefined}
>
	{#if place.view === 'settings'}
		<KyceSettings
			section={place.section}
			wanted={page.url.searchParams.get('approval') ?? ''}
			onopenchat={(id) => void goto(kyceHref({ view: 'chat', chat: id }))}
		/>
	{:else}
		<ChatView
			chat={chatId ? (kyce.chat?.id === chatId ? kyce.chat : null) : null}
			loading={!!chatId && !kyce.chat && !kyce.chatError}
			error={chatId ? kyce.chatError : ''}
			{live}
			{blocked}
			max={kyce.state?.limits?.question}
			bind:draft
			context={chips}
			onsend={sendText}
			onstop={() => void stop()}
		/>
	{/if}
</ColumnFrame>

{#if renaming}
	<Dialog title={t('kyce.chat.rename')} locked={busy} onclose={() => (renaming = null)}>
		<form class="rename" onsubmit={doRename}>
			<label>
				<span>{t('kyce.chat.newTitle')}</span>
				<!-- svelte-ignore a11y_autofocus -->
				<input
					class="field"
					bind:value={renaming.title}
					maxlength={kyce.state?.limits?.title ?? 120}
					required
					autofocus
				/>
			</label>
			{#if dialogError}<p class="notice-error" role="alert">{dialogError}</p>{/if}
			<div class="dialog-actions">
				<button type="button" class="btn" disabled={busy} onclick={() => (renaming = null)}
					>{t('common.cancel')}</button
				>
				<button type="submit" class="btn btn-primary" disabled={busy || !renaming.title.trim()}
					>{t('common.save')}</button
				>
			</div>
		</form>
	</Dialog>
{/if}

{#if deleting}
	<Confirm
		title={t('kyce.chat.deleteTitle')}
		text={t('kyce.chat.deleteText', { title: chatTitle(deleting) })}
		confirm={t('common.delete')}
		danger
		{busy}
		error={dialogError}
		onconfirm={() => void doDelete()}
		onclose={() => (deleting = null)}
	/>
{/if}

<style>
	.new {
		display: inline-flex;
		align-items: center;
		justify-content: center;
		gap: var(--space-1-5);
		min-height: 40px;
		text-decoration: none;
	}
	.new.icon {
		width: 44px;
		min-height: 44px;
		padding: 0;
	}
	.side-link {
		display: flex;
		align-items: center;
		gap: var(--space-2-5);
		min-height: 36px;
		padding: var(--space-1-5) var(--space-2-5);
		border-radius: calc(9px * var(--radius-scale, 1));
		color: var(--text);
		text-decoration: none;
	}
	.side-link.icon {
		justify-content: center;
		width: 44px;
		padding: 0;
	}
	.side-link.on {
		background: color-mix(in srgb, var(--text) 13%, transparent);
		font-weight: 600;
	}
	.side-link :global(svg) {
		flex: none;
		color: var(--muted);
	}
	.side-link span {
		min-width: 0;
		overflow-wrap: break-word;
	}
	.side-link:hover {
		background: color-mix(in srgb, var(--text) 7%, transparent);
	}
	.side-link:focus-visible {
		outline: 2px solid var(--accent);
		outline-offset: -2px;
	}
	.back {
		display: inline-flex;
		align-items: center;
		gap: var(--space-1);
		min-height: 36px;
		text-decoration: none;
		overflow-wrap: break-word;
	}
	.grow {
		flex: 1 1 0;
	}
	.notice {
		margin: var(--space-2) var(--space-3);
		overflow-wrap: break-word;
	}
	.blocked {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		justify-content: space-between;
		gap: var(--space-2);
	}
	.small {
		margin: 0 var(--space-1) var(--space-2);
		font-size: var(--text-sm);
	}
	.ctx {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-1) var(--space-2);
		min-width: 0;
	}
	.ctx-title {
		color: var(--muted);
		font-size: var(--text-sm);
	}
	.ctx ul {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-1);
		margin: 0;
		padding: 0;
		list-style: none;
		min-width: 0;
	}
	.ctx .chip {
		max-width: 100%;
		overflow-wrap: anywhere;
	}
	.link {
		min-height: 32px;
		padding: 0 var(--space-1);
		border: 0;
		background: none;
		color: var(--accent);
		font: inherit;
		font-size: var(--text-sm);
		cursor: pointer;
	}
	.send-error {
		margin: 0;
	}
	.rename {
		display: flex;
		flex-direction: column;
		gap: var(--space-3);
	}
	.rename label {
		display: flex;
		flex-direction: column;
		gap: var(--space-1);
	}
	/* The content column: the chat fills it, the field stays at its foot. */
	:global(.kyce.wide .kyce-content) {
		display: flex;
		flex-direction: column;
	}
	:global(.kyce.wide .kyce-content > *) {
		flex: 1 0 auto;
	}
	:global(.kyce.levels) {
		display: flex;
		flex-direction: column;
		min-height: 100%;
	}
	:global(.kyce.levels .kyce-content) {
		flex: 1 0 auto;
		display: flex;
		flex-direction: column;
	}
	@media (max-width: 899px) {
		.new,
		.side-link {
			min-height: 44px;
		}
	}
</style>
